// Package tests runs the whole app over HTTP for each test: the API, the test controls, and an
// address that takes webhooks.
package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"clock/src/store"
	"clock/src/web"
)

// record is any JSON object. A number in it is a float64.
type record = map[string]any

// small is a clock with nothing in it, on Monday 22 March 2027 at 09:00 in Berlin.
func small() record {
	return record{"now": record{"local": "2027-03-22T09:00:00", "time_zone": "Europe/Berlin"}, "acts": []any{}}
}

// again is how soon a failed delivery is tried again here, instead of 10 and 60 seconds.
var again = []time.Duration{50 * time.Millisecond, 100 * time.Millisecond}

// fataler is a test or one case of a random test.
type fataler interface {
	Helper()
	Fatalf(format string, args ...any)
}

// app is a running clock. api and controls are the addresses of its two ports.
type app struct {
	t        fataler
	api      string
	controls string
	stop     func()
}

// start runs a clock on a new file until the test ends.
func start(t *testing.T) *app {
	t.Helper()
	return open(t, filepath.Join(t.TempDir(), "clock.db"), small())
}

// open runs a clock on a file, which keeps its state after stop, so that it can be opened again.
// The data is used only when the file is new.
func open(t *testing.T, file string, data any) *app {
	t.Helper()
	text, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	kept, err := store.Open(file, text, again)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	sent := make(chan struct{})
	go func() { kept.Send(ctx); close(sent) }()
	api, controls := httptest.NewServer(web.API(kept)), httptest.NewServer(web.Controls(kept))
	stop := sync.OnceFunc(func() {
		api.Close()
		controls.Close()
		cancel()
		<-sent
		if err := kept.Close(); err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(stop)
	return &app{t, api.URL, controls.URL, stop}
}

// with is the same running clock, with failures told to one case of a random test.
func (a *app) with(t fataler) *app { return &app{t, a.api, a.controls, a.stop} }

// send makes one request. A nil body sends none, a string is sent as it is, and anything else as JSON.
func (a *app) send(method, address string, body any) (int, record) {
	a.t.Helper()
	var text []byte
	switch given := body.(type) {
	case nil:
	case string:
		text = []byte(given)
	default:
		made, err := json.Marshal(given)
		if err != nil {
			a.t.Fatalf("%v", err)
		}
		text = made
	}
	request, err := http.NewRequest(method, address, bytes.NewReader(text))
	if err != nil {
		a.t.Fatalf("%v", err)
	}
	answer, err := http.DefaultClient.Do(request)
	if err != nil {
		a.t.Fatalf("%v", err)
	}
	defer answer.Body.Close()
	got, err := io.ReadAll(answer.Body)
	if err != nil {
		a.t.Fatalf("%v", err)
	}
	var read record
	if len(got) > 0 {
		if err := json.Unmarshal(got, &read); err != nil {
			a.t.Fatalf("%s %s answered %s", method, address, got)
		}
	}
	return answer.StatusCode, read
}

// call makes an API request that must work.
func (a *app) call(method, path string, body any) record {
	a.t.Helper()
	status, answer := a.send(method, a.api+path, body)
	if status >= 300 {
		a.t.Fatalf("%s %s answered %d: %v", method, path, status, answer)
	}
	return answer
}

// refused makes an API request that must be turned down with this status and code.
func (a *app) refused(status int, code, method, path string, body any) {
	a.t.Helper()
	got, answer := a.send(method, a.api+path, body)
	fault, _ := answer["error"].(record)
	if got != status || fault["code"] != code {
		a.t.Fatalf("%s %s answered %d %v, not %d %s", method, path, got, answer, status, code)
	}
}

// control makes a request to the test controls that must work.
func (a *app) control(method, path string, body any) record {
	a.t.Helper()
	status, answer := a.send(method, a.controls+path, body)
	if status >= 300 {
		a.t.Fatalf("%s %s answered %d: %v", method, path, status, answer)
	}
	return answer
}

// reset loads the small clock, with these acts played before its now.
func (a *app) reset(acts ...record) {
	a.t.Helper()
	data := small()
	data["acts"] = append([]record{}, acts...)
	a.control("POST", "/reset", data)
}

// forward moves the app's time to a UTC time like 2027-03-23T05:45:00Z.
func (a *app) forward(to string) {
	a.t.Helper()
	a.control("PUT", "/time", record{"now": to})
}

func (a *app) happen(name string, fields record) record {
	a.t.Helper()
	body := record{"name": name}
	for field, value := range fields {
		body[field] = value
	}
	return a.control("POST", "/happen", body)
}

func (a *app) changes() []record { return list(a.control("GET", "/changes", nil), "changes") }

// rings lists one page of rings; the query is like "?state=ringing", or empty.
func (a *app) rings(query string) []record { return list(a.call("GET", "/rings"+query, nil), "rings") }

// list is a list of objects inside an answer.
func list(answer record, name string) []record {
	found := []record{}
	items, _ := answer[name].([]any)
	for _, one := range items {
		found = append(found, one.(record))
	}
	return found
}

// delivery is one webhook request as it came in.
type delivery struct {
	token, event, id string
	body             record
}

// receiver is an address that takes webhooks and answers with the statuses given, one a request,
// and then always with 200.
type receiver struct {
	url      string
	lock     sync.Mutex
	statuses []int
	got      []delivery
}

func receive(t *testing.T, statuses ...int) *receiver {
	t.Helper()
	r := &receiver{statuses: statuses}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, sent *http.Request) {
		var body record
		if err := json.NewDecoder(sent.Body).Decode(&body); err != nil {
			t.Errorf("a delivery is not JSON: %v", err)
		}
		r.lock.Lock()
		defer r.lock.Unlock()
		head := sent.Header
		r.got = append(r.got, delivery{head.Get("X-Clock-Token"), head.Get("X-Clock-Event"), head.Get("X-Clock-Delivery"), body})
		if len(r.statuses) > 0 {
			w.WriteHeader(r.statuses[0])
			r.statuses = r.statuses[1:]
		}
	}))
	t.Cleanup(server.Close)
	r.url = server.URL
	return r
}

// wait gives the deliveries once there are this many, and fails if they do not come.
func (r *receiver) wait(t *testing.T, count int) []delivery {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		r.lock.Lock()
		got := append([]delivery{}, r.got...)
		r.lock.Unlock()
		if len(got) >= count {
			return got
		}
	}
	t.Fatalf("%d deliveries did not come", count)
	return nil
}
