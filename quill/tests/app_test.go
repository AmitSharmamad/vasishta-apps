// End to end: the app in this process, against MySQL and ClickHouse from tests/compose.yaml.
//
//	docker compose -f tests/compose.yaml up --wait
//	go test ./tests
package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	_ "github.com/go-sql-driver/mysql"

	"quill/src/app"
)

var (
	// flaky stands between the app and ClickHouse, and fails writes when a test asks it to.
	flaky    *proxy
	world    *app.World
	api      *httptest.Server
	controls *httptest.Server
	data     []byte
)

func setting(name, otherwise string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return otherwise
}

func settings() app.Settings {
	return app.Settings{
		MySQL:              setting("QUILL_MYSQL", "quill:quill-test-owner@tcp(127.0.0.1:4514)/quill"),
		ClickHouse:         flaky.URL,
		ClickHouseUser:     "quill",
		ClickHousePassword: "quill-test-writer",
		Data:               data,
	}
}

func TestMain(m *testing.M) {
	var err error
	if data, err = os.ReadFile("../data/quill.json"); err != nil {
		panic(err)
	}
	flaky = between(setting("QUILL_CLICKHOUSE", "http://127.0.0.1:4614"))
	if world, err = app.Open(context.Background(), settings()); err != nil {
		fmt.Println("start the databases first: docker compose -f tests/compose.yaml up --wait;", err)
		os.Exit(1)
	}
	ctx, stop := context.WithCancel(context.Background())
	go world.Run(ctx)
	api = httptest.NewServer(app.API(world, []string{"null"}))
	controls = httptest.NewServer(app.Controls(world))
	code := m.Run()
	stop()
	api.Close()
	controls.Close()
	world.Close()
	os.Exit(code)
}

// answer is a status and a decoded body.
type answer struct {
	status int
	body   map[string]any
	header http.Header
}

func (a answer) get(path string) any {
	var v any = a.body
	for _, key := range strings.Split(path, ".") {
		switch now := v.(type) {
		case map[string]any:
			v = now[key]
		case []any:
			var i int
			fmt.Sscan(key, &i)
			if i >= len(now) {
				return nil
			}
			v = now[i]
		default:
			return nil
		}
	}
	return v
}

func (a answer) num(path string) float64 { f, _ := a.get(path).(float64); return f }
func (a answer) str(path string) string  { s, _ := a.get(path).(string); return s }
func (a answer) list(path string) []any  { l, _ := a.get(path).([]any); return l }

func send(t *testing.T, base, method, path, token string, body any) answer {
	t.Helper()
	var r io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		r = strings.NewReader(b)
	default:
		text, _ := json.Marshal(b)
		r = bytes.NewReader(text)
	}
	req, _ := http.NewRequest(method, base+path, r)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	got, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer got.Body.Close()
	a := answer{status: got.StatusCode, header: got.Header}
	text, _ := io.ReadAll(got.Body)
	if len(text) > 0 {
		if err := json.Unmarshal(text, &a.body); err != nil {
			t.Fatalf("%s %s: not JSON: %s", method, path, text)
		}
	}
	return a
}

// must sends and wants a status.
func must(t *testing.T, want int, base, method, path, token string, body any) answer {
	t.Helper()
	a := send(t, base, method, path, token, body)
	if a.status != want {
		t.Fatalf("%s %s: %d, want %d: %v", method, path, a.status, want, a.body)
	}
	return a
}

// fresh resets, stops the clock, and gives a token that may trade.
func fresh(t *testing.T) string {
	t.Helper()
	must(t, 200, controls.URL, "POST", "/reset", "", nil)
	must(t, 200, controls.URL, "PUT", "/clock", "", map[string]any{"running": false})
	return token(t, "quill-test-client", "quill-test-secret", "read trade")
}

func token(t *testing.T, id, secret, scope string) string {
	t.Helper()
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {id}, "client_secret": {secret}, "scope": {scope}}
	got, err := http.PostForm(api.URL+"/oauth/token", form)
	if err != nil {
		t.Fatal(err)
	}
	defer got.Body.Close()
	var b map[string]any
	json.NewDecoder(got.Body).Decode(&b)
	if got.StatusCode != 200 {
		t.Fatalf("token: %d %v", got.StatusCode, b)
	}
	return b["access_token"].(string)
}

// to moves the app's time to a Berlin time on a day of March 2027 or later.
func to(t *testing.T, when string) {
	t.Helper()
	must(t, 200, controls.URL, "PUT", "/time", "", map[string]any{"now": when})
}

// price is a stock's price now, in cents.
func price(t *testing.T, tok, symbol string) int64 {
	t.Helper()
	all := must(t, 200, api.URL, "GET", "/stocks", tok, nil)
	for _, s := range all.list("stocks") {
		if s.(map[string]any)["symbol"] == symbol {
			return cents(s.(map[string]any)["price"].(float64))
		}
	}
	t.Fatalf("no %s", symbol)
	return 0
}

func cents(euros float64) int64 {
	if euros < 0 {
		return int64(euros*100 - 0.5)
	}
	return int64(euros*100 + 0.5)
}

func happen(t *testing.T, body map[string]any) {
	t.Helper()
	must(t, 200, controls.URL, "POST", "/happen", "", body)
}

func changes(t *testing.T) []any {
	t.Helper()
	return must(t, 200, controls.URL, "GET", "/changes", "", nil).list("changes")
}

func fee(value int64) int64 { return 100 + (value+500)/1000 }

// sendForm asks for a token with a form and gives the status.
func sendForm(t *testing.T, form string) int {
	t.Helper()
	got, err := http.Post(api.URL+"/oauth/token", "application/x-www-form-urlencoded", strings.NewReader(form))
	if err != nil {
		t.Fatal(err)
	}
	got.Body.Close()
	return got.StatusCode
}
