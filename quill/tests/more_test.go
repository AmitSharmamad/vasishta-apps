package tests

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"quill/src/app"
)

func TestWebhooksAreSignedAndTriedAgain(t *testing.T) {
	tok := fresh(t)
	var mu sync.Mutex
	var got []string
	var sigs []string
	fails := 1
	hook := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		got, sigs = append(got, string(body)), append(sigs, r.Header.Get("Quill-Signature"))
		if strings.Contains(string(body), "alert.went_off") && fails > 0 {
			fails--
			rw.WriteHeader(500)
		}
	}))
	defer hook.Close()
	h := must(t, 201, api.URL, "POST", "/webhooks", tok, map[string]any{"url": hook.URL + "/quill"})
	secret := h.str("secret")
	must(t, 400, api.URL, "POST", "/webhooks", tok, map[string]any{"url": "ftp://x"})
	to(t, "2027-03-22T10:00:00+01:00")
	must(t, 201, api.URL, "POST", "/accounts/depot/orders", tok, map[string]any{"side": "sell", "type": "market", "symbol": "PLMK.QX", "shares": 2, "client_order_id": "sell-two"})
	must(t, 201, api.URL, "POST", "/alerts", tok, map[string]any{"symbol": "PLMK.QX", "below": 135})
	happen(t, map[string]any{"name": "price", "symbol": "PLMK.QX", "price": 131})
	to(t, "2027-03-22T10:00:01+01:00")
	wait := time.Now().Add(25 * time.Second)
	for {
		d := must(t, 200, controls.URL, "GET", "/deliveries", "", nil).list("deliveries")
		states := map[string]string{}
		for _, x := range d {
			m := x.(map[string]any)
			states[m["type"].(string)] = m["state"].(string)
		}
		if states["order.filled"] == "delivered" && states["alert.went_off"] == "delivered" {
			break
		}
		if time.Now().After(wait) {
			t.Fatalf("deliveries: %v", d)
		}
		time.Sleep(300 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 3 {
		t.Fatalf("%d sent: %v", len(got), got)
	}
	for i, body := range got {
		parts := map[string]string{}
		for _, kv := range strings.Split(sigs[i], ",") {
			k, v, _ := strings.Cut(kv, "=")
			parts[k] = v
		}
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(parts["t"] + "." + body))
		if hex.EncodeToString(mac.Sum(nil)) != parts["v1"] {
			t.Fatalf("signature %q does not fit %s", sigs[i], body)
		}
		var e map[string]any
		json.Unmarshal([]byte(body), &e)
		if e["id"] == nil || e["at"] != "2027-03-22T10:00:01+01:00" || e["data"] == nil {
			t.Fatal(body)
		}
	}
}

// events reads server-sent events until n prices have come, or the time is up.
func events(t *testing.T, r io.Reader, n int) (ids []string, kinds []string) {
	t.Helper()
	lines := bufio.NewScanner(r)
	for lines.Scan() && len(ids) < n {
		line := lines.Text()
		if v, ok := strings.CutPrefix(line, "id: "); ok {
			ids = append(ids, v)
		}
		if v, ok := strings.CutPrefix(line, "event: "); ok {
			kinds = append(kinds, v)
		}
	}
	return ids, kinds
}

func TestStream(t *testing.T) {
	tok := fresh(t)
	to(t, "2027-03-22T10:00:00+01:00")
	// Unknown stock, no token, a ticket once.
	if a := send(t, api.URL, "GET", "/stream?symbols=NONE.QX", tok, nil); a.status != 404 {
		t.Fatal(a.status)
	}
	if a := send(t, api.URL, "GET", "/stream", "", nil); a.status != 401 {
		t.Fatal(a.status)
	}
	ticket := must(t, 201, api.URL, "POST", "/stream/tickets", tok, nil).str("ticket")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", api.URL+"/stream?symbols=QRVN.QX,TSLF.QX&ticket="+ticket, nil)
	req.Header.Set("Origin", "null")
	req.Header.Set("Last-Event-ID", "1805705700") // 09:55:00
	got, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer got.Body.Close()
	if got.Header.Get("Content-Type") != "text/event-stream" || got.Header.Get("Access-Control-Allow-Origin") != "null" {
		t.Fatal(got.Header)
	}
	moved := make(chan bool)
	go func() {
		time.Sleep(300 * time.Millisecond)
		must(t, 200, controls.URL, "PUT", "/time", "", map[string]any{"now": "2027-03-22T10:00:03+01:00"})
		close(moved)
	}()
	ids, _ := events(t, got.Body, 303)
	<-moved
	if len(ids) != 303 || ids[0] != "1805705701" || ids[302] != "1805706003" {
		t.Fatalf("%d ids, first %v last %v", len(ids), ids[:1], ids[len(ids)-1:])
	}
	for i := 1; i < len(ids); i++ {
		if ids[i] <= ids[i-1] {
			t.Fatalf("ids out of order at %d: %s %s", i, ids[i-1], ids[i])
		}
	}
	if a := send(t, api.URL, "GET", "/stream?ticket="+ticket, "", nil); a.status != 401 {
		t.Fatalf("a ticket used twice: %d", a.status)
	}
}

func TestSamePricesAfterARestart(t *testing.T) {
	tok := fresh(t)
	happen(t, map[string]any{"name": "price", "symbol": "FNWM.QX", "price": 12.5})
	to(t, "2027-03-23T11:00:00+01:00")
	one := must(t, 200, api.URL, "GET", "/stocks", tok, nil).list("stocks")
	// The same seed and happenings give the same prices, in another world on the same databases.
	again, err := app.Open(context.Background(), settings())
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	other := httptest.NewServer(app.API(again, []string{"null"}))
	defer other.Close()
	two := must(t, 200, other.URL, "GET", "/stocks", tok, nil).list("stocks")
	a, _ := json.Marshal(one)
	b, _ := json.Marshal(two)
	if string(a) != string(b) {
		t.Fatalf("before:\n%s\nafter:\n%s", a, b)
	}
	// And a reset walks the same way again, and leaves the token.
	fresh(t)
	happen(t, map[string]any{"name": "price", "symbol": "FNWM.QX", "price": 12.5})
	to(t, "2027-03-23T11:00:00+01:00")
	three, _ := json.Marshal(must(t, 200, api.URL, "GET", "/stocks", tok, nil).list("stocks"))
	if string(three) != string(a) {
		t.Fatalf("a reset walked another way:\n%s\n%s", a, three)
	}
}

func TestErrorsAndLists(t *testing.T) {
	tok := fresh(t)
	cases := []struct {
		method, path string
		body         any
		status       int
		code         string
	}{
		{"GET", "/nothing", nil, 404, "not_found"},
		{"GET", "/accounts/savings", nil, 404, "not_found"},
		{"GET", "/stocks?sort=name", nil, 400, "malformed"},
		{"GET", "/stocks/QRVN.QX/candles?per=hour&from=2027-03-01T00:00:00Z&to=2027-03-02T00:00:00Z", nil, 400, "malformed"},
		{"GET", "/stocks/QRVN.QX/candles?per=minute&from=2026-01-01T00:00:00Z&to=2026-01-02T00:00:00Z", nil, 422, "bad_range"},
		{"GET", "/stocks/QRVN.QX/candles?per=day&from=2027-03-02T00:00:00Z&to=2027-03-01T00:00:00Z", nil, 422, "bad_range"},
		{"GET", "/stocks/NONE.QX/candles?per=day&from=2027-03-01T00:00:00Z&to=2027-03-02T00:00:00Z", nil, 404, "not_found"},
		{"POST", "/accounts/depot/orders", map[string]any{"side": "buy", "type": "stop", "symbol": "QRVN.QX", "shares": 1, "limit": 1, "client_order_id": "s"}, 400, "malformed"},
		{"POST", "/accounts/depot/orders", map[string]any{"side": "buy", "type": "market", "symbol": "QRVN.QX", "shares": 1.5, "client_order_id": "s"}, 400, "malformed"},
		{"POST", "/accounts/depot/orders", map[string]any{"side": "buy", "type": "limit", "symbol": "QRVN.QX", "shares": 1, "limit": 1.234, "client_order_id": "s"}, 400, "malformed"},
		{"POST", "/accounts/depot/orders", map[string]any{"side": "buy", "type": "market", "symbol": "QRVN.QX", "shares": 1, "client_order_id": "s", "extra": 1}, 400, "malformed"},
		{"POST", "/accounts/depot/orders", map[string]any{"side": "buy", "type": "market", "symbol": "NONE.QX", "shares": 1, "client_order_id": "s"}, 404, "not_found"},
		{"GET", "/accounts/depot/orders?status=done", nil, 400, "malformed"},
		{"GET", "/accounts/depot/activity?page=0", nil, 400, "malformed"},
		{"POST", "/alerts", map[string]any{"symbol": "GLDW.QX", "below": 1.234}, 400, "malformed"},
		{"POST", "/alerts", map[string]any{"symbol": "GLDW.QX", "above": -1}, 400, "malformed"},
	}
	for _, c := range cases {
		a := send(t, api.URL, c.method, c.path, tok, c.body)
		if a.status != c.status || a.str("error.code") != c.code || a.str("error.message") == "" || a.get("error.details") == nil {
			t.Errorf("%s %s: %d %v", c.method, c.path, a.status, a.body)
		}
	}
	// Dates are the app's time.
	a := send(t, api.URL, "GET", "/market", tok, nil)
	if a.header.Get("Date") != "Mon, 22 Mar 2027 08:00:00 GMT" {
		t.Fatal(a.header.Get("Date"))
	}
	// Fifty to a page.
	for i := range 51 {
		must(t, 201, api.URL, "POST", "/accounts/paper/orders", tok, map[string]any{"side": "buy", "type": "limit", "symbol": "PMBT.QX", "shares": 1, "limit": 1, "client_order_id": "page-" + string(rune('A'+i/26)) + string(rune('a'+i%26))})
	}
	p1 := must(t, 200, api.URL, "GET", "/accounts/paper/orders", tok, nil)
	p2 := must(t, 200, api.URL, "GET", "/accounts/paper/orders?page=2", tok, nil)
	if len(p1.list("orders")) != 50 || p1.get("more") != true || len(p2.list("orders")) != 1 || p2.get("more") != false {
		t.Fatal(len(p1.list("orders")), p1.get("more"), len(p2.list("orders")))
	}
	// The minute candles of a day.
	day := must(t, 200, api.URL, "GET", "/stocks/QRVN.QX/candles?per=minute&from=2027-03-19T09:00:00%2B01:00&to=2027-03-19T17:29:00%2B01:00", tok, nil).list("candles")
	if len(day) != 510 {
		t.Fatalf("%d minutes on 19 March", len(day))
	}
	days := must(t, 200, api.URL, "GET", "/stocks/QRVN.QX/candles?per=day&from=2025-03-01T00:00:00%2B01:00&to=2027-03-21T00:00:00%2B01:00", tok, nil).list("candles")
	if len(days) != 504 {
		t.Fatalf("%d days of history", len(days))
	}
	if last := days[503].(map[string]any); last["close"] != 84.1 {
		t.Fatal(last)
	}
}

func TestOpenAPI(t *testing.T) {
	got, err := http.Get(api.URL + "/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	defer got.Body.Close()
	var doc struct {
		Paths map[string]map[string]any `json:"paths"`
	}
	if err := json.NewDecoder(got.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	want := []string{"GET /market", "GET /stocks", "GET /stocks/{symbol}/candles", "POST /stream/tickets",
		"GET /accounts/{account}", "GET /accounts/{account}/positions", "POST /accounts/{account}/orders", "GET /accounts/{account}/orders",
		"DELETE /orders/{id}", "GET /accounts/{account}/activity", "POST /accounts/paper/reset", "GET /alerts", "POST /alerts",
		"DELETE /alerts/{id}", "POST /webhooks", "DELETE /webhooks/{id}"}
	n := 0
	for _, ops := range doc.Paths {
		n += len(ops)
	}
	for _, w := range want {
		method, path, _ := strings.Cut(w, " ")
		if doc.Paths[path][strings.ToLower(method)] == nil {
			t.Errorf("openapi.json lacks %s", w)
		}
	}
	if n != len(want) {
		t.Errorf("openapi.json has %d operations, want %d", n, len(want))
	}
}
