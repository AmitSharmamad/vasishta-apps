// Package tests runs the whole app over HTTP for each test: the API, the test controls, an address
// that takes webhooks, and a reader of the topics. It needs the database and the broker:
//
//	docker compose -f tests/compose.yaml up --wait
//
// All tests share the three topics, so none of them runs beside another.
package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl/scram"

	"hearth/src/store"
	"hearth/src/web"
)

// Made up for the tests alone, as in compose.yaml.
const (
	database       = "postgres://hearth:hearth-test-owner@127.0.0.1:4511/"
	kafka          = "127.0.0.1:4611"
	writerPassword = "hearth-test-writer"
	readerPassword = "hearth-test-reader"
	key            = "hearth-test-key"
)

// The devices of the small home.
const (
	thermostat = "dv_1"
	window     = "dv_2"
	light      = "dv_3"
	lock       = "dv_4"
	sensor     = "dv_5"
	washing    = "dv_6"
	meter      = "dv_7"
)

// record is any JSON object. A number in it is a float64.
type record = map[string]any

// small is a home with one device of each kind that begins now, on Monday 22 March 2027 at 09:00 in
// Berlin. The thermostat and the window are in one room.
func small(acts ...record) record {
	return record{
		"start": "2027-03-22T09:00:00+01:00", "now": "2027-03-22T09:00:00+01:00", "name": "Small flat",
		"electricity": record{"supplier": "Power", "customer": "1", "monthly_cents": 1000, "cents_per_kwh": 30},
		"devices": []record{
			{"name": "Thermostat", "room": "Room", "kind": "thermostat", "battery": 80, "temperature": 20, "target": 20, "humidity": 50},
			{"name": "Window", "room": "Room", "kind": "window_contact", "battery": 80},
			{"name": "Light", "room": "Room", "kind": "light", "on": false, "brightness": 50},
			{"name": "Lock", "room": "Hall", "kind": "lock", "battery": 80, "locked": true},
			{"name": "Sensor", "room": "Hall", "kind": "water_sensor", "battery": 80},
			{"name": "Washing machine", "room": "Hall", "kind": "washing_machine"},
			{"name": "Meter", "room": "Hall", "kind": "meter", "energy_wh": 1000},
		},
		"days": []int{}, "acts": append([]record{}, acts...),
	}
}

// again is how soon a failed delivery is tried again here, instead of 10 and 60 seconds.
var again = []time.Duration{50 * time.Millisecond, 100 * time.Millisecond}

// app is a running home. api and controls are the addresses of its two ports.
type app struct {
	t        *testing.T
	api      string
	controls string
	stop     func()
}

// start runs a small home in a database of its own until the test ends.
func start(t *testing.T) *app {
	t.Helper()
	return open(t, newDatabase(t), small())
}

// newDatabase makes an empty one and gives its address.
func newDatabase(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	name := fmt.Sprintf("test_%d", time.Now().UnixNano())
	run := func(text string) {
		main, err := pgx.Connect(ctx, database+"hearth")
		if err != nil {
			t.Fatalf("start the database and the broker first, see the top of app_test.go: %v", err)
		}
		defer main.Close(ctx)
		if _, err := main.Exec(ctx, text); err != nil {
			t.Fatal(err)
		}
	}
	run("CREATE DATABASE " + name)
	t.Cleanup(func() { run("DROP DATABASE " + name + " WITH (FORCE)") })
	return database + name
}

// open runs a home on a database, which keeps its state after stop, so that it can be opened again.
// The data is used only when the database is new.
func open(t *testing.T, address string, data any) *app {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	kept, err := store.Open(ctx, store.Settings{
		Database: address,
		Broker:   store.Broker{Address: kafka, Password: writerPassword, ReaderPassword: readerPassword},
		Data:     asJSON(t, data),
		Again:    again,
	})
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	ran := make(chan struct{})
	go func() { kept.Run(ctx); close(ran) }()
	api, controls := httptest.NewServer(web.API(kept, key)), httptest.NewServer(web.Controls(kept))
	stop := sync.OnceFunc(func() {
		api.Close()
		controls.Close()
		cancel()
		<-ran
		kept.Close()
	})
	t.Cleanup(stop)
	return &app{t, api.URL, controls.URL, stop}
}

func asJSON(t *testing.T, value any) []byte {
	t.Helper()
	text, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// send makes one request with the key. A nil body sends none, a string is sent as it is, and anything
// else as JSON.
func (a *app) send(method, address string, body any) (int, record) {
	a.t.Helper()
	return a.sendWith(key, method, address, body)
}

func (a *app) sendWith(key, method, address string, body any) (int, record) {
	a.t.Helper()
	var text []byte
	switch given := body.(type) {
	case nil:
	case string:
		text = []byte(given)
	default:
		text = asJSON(a.t, given)
	}
	request, err := http.NewRequest(method, address, bytes.NewReader(text))
	if err != nil {
		a.t.Fatal(err)
	}
	if key != "" {
		request.Header.Set("X-Hearth-Key", key)
	}
	answer, err := http.DefaultClient.Do(request)
	if err != nil {
		a.t.Fatal(err)
	}
	defer answer.Body.Close()
	got, err := io.ReadAll(answer.Body)
	if err != nil {
		a.t.Fatal(err)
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
	return a.works(method, a.api+path, body)
}

// control makes a request to the test controls that must work.
func (a *app) control(method, path string, body any) record {
	a.t.Helper()
	return a.works(method, a.controls+path, body)
}

func (a *app) works(method, address string, body any) record {
	a.t.Helper()
	status, answer := a.send(method, address, body)
	if status >= 300 {
		a.t.Fatalf("%s %s answered %d: %v", method, address, status, answer)
	}
	return answer
}

// refused makes an API request that must be turned down with this status and code.
func (a *app) refused(status int, code, method, path string, body any) {
	a.t.Helper()
	a.turnedDown(status, code, method, a.api+path, body)
}

// refusedControl is the same for the test controls.
func (a *app) refusedControl(status int, code, method, path string, body any) {
	a.t.Helper()
	a.turnedDown(status, code, method, a.controls+path, body)
}

func (a *app) turnedDown(status int, code, method, address string, body any) {
	a.t.Helper()
	got, answer := a.send(method, address, body)
	fault, _ := answer["error"].(record)
	if got != status || fault["code"] != code {
		a.t.Fatalf("%s %s answered %d %v, not %d %s", method, address, got, answer, status, code)
	}
}

// reset loads the small home, with these acts played after its beginning.
func (a *app) reset(acts ...record) {
	a.t.Helper()
	a.control("POST", "/reset", small(acts...))
}

// forward moves the app's time to a time like 2027-03-22T09:30:00+01:00.
func (a *app) forward(to string) {
	a.t.Helper()
	a.control("PUT", "/time", record{"now": to})
}

// happen makes something happen at a device and gives the device as the API shows it then.
func (a *app) happen(name, device string) record {
	a.t.Helper()
	return a.control("POST", "/happen", record{"name": name, "device": device})["device"].(record)
}

// command asks a device to do something and gives the command.
func (a *app) command(device, action string, values record) record {
	a.t.Helper()
	body := record{"action": action}
	for name, value := range values {
		body[name] = value
	}
	return a.call("POST", "/devices/"+device+"/commands", body)
}

// state is what a device last reported.
func (a *app) state(device string) record {
	a.t.Helper()
	return a.call("GET", "/devices/"+device, nil)["state"].(record)
}

func (a *app) changes() []record { return list(a.control("GET", "/changes", nil), "changes") }

// events, alerts and commands list one page, newest first; the query is like "?type=opened", or empty.
func (a *app) events(query string) []record {
	return list(a.call("GET", "/events"+query, nil), "events")
}
func (a *app) alerts(query string) []record {
	return list(a.call("GET", "/alerts"+query, nil), "alerts")
}
func (a *app) commands(query string) []record {
	return list(a.call("GET", "/commands"+query, nil), "commands")
}

// list is a list of objects inside an answer.
func list(answer record, name string) []record {
	found := []record{}
	items, _ := answer[name].([]any)
	for _, one := range items {
		found = append(found, one.(record))
	}
	return found
}

// pick is one field of each.
func pick(records []record, field string) []any {
	found := []any{}
	for _, one := range records {
		found = append(found, one[field])
	}
	return found
}

// expect compares two values by the JSON they make.
func expect(t *testing.T, got, want any) {
	t.Helper()
	plain := func(value any) any {
		var read any
		if err := json.Unmarshal(asJSON(t, value), &read); err != nil {
			t.Fatal(err)
		}
		return read
	}
	if !reflect.DeepEqual(plain(got), plain(want)) {
		t.Fatalf("\ngot  %s\nwant %s", asJSON(t, got), asJSON(t, want))
	}
}

// reader is an ordinary Kafka client signed in as the user who can only read.
func reader(t *testing.T, more ...kgo.Opt) *kgo.Client {
	t.Helper()
	signIn := scram.Auth{User: store.Reader, Pass: readerPassword}.AsSha256Mechanism()
	made, err := kgo.NewClient(append(more, kgo.SeedBrokers(kafka), kgo.SASL(signIn))...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(made.Close)
	return made
}

// published is one record of a topic as a reader gets it.
type published struct {
	offset int64
	key    string
	at     time.Time
	value  record
}

// topic reads all that a topic holds now.
func topic(t *testing.T, name string) []published {
	t.Helper()
	ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	client := reader(t, kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{name: {0: kgo.NewOffset().AtStart()}}))
	ends, err := kadm.NewClient(client).ListEndOffsets(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	end := ends[name][0]
	if end.Err != nil {
		t.Fatal(end.Err)
	}
	found := []published{}
	for int64(len(found)) < end.Offset {
		got := client.PollFetches(ctx)
		if err := got.Err(); err != nil {
			t.Fatal(err)
		}
		got.EachRecord(func(one *kgo.Record) { found = append(found, read(t, one)) })
	}
	return found
}

func read(t *testing.T, one *kgo.Record) published {
	t.Helper()
	var value record
	if err := json.Unmarshal(one.Value, &value); err != nil {
		t.Fatal(err)
	}
	return published{one.Offset, string(one.Key), one.Timestamp, value}
}

// delivery is one webhook request as it came in.
type delivery struct {
	signature, event, id, text string
	body                       record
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
		text, err := io.ReadAll(sent.Body)
		var body record
		if err != nil || json.Unmarshal(text, &body) != nil {
			t.Errorf("a delivery is not JSON: %s", text)
		}
		r.lock.Lock()
		defer r.lock.Unlock()
		head := sent.Header
		r.got = append(r.got, delivery{
			head.Get("X-Hearth-Signature"), head.Get("X-Hearth-Event"), head.Get("X-Hearth-Delivery"), string(text), body,
		})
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
