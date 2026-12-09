// Package tests calls the whole app from outside, over HTTP, as the agent and the test controls do.
package tests

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/signer/v4"

	"skylark/src/app"
)

// Object is a JSON object. Numbers in it are float64, as Go reads them.
type Object = map[string]any

const (
	keyID  = "test-key"
	secret = "test-secret"
	ann    = "Ann Berg"
	ben    = "Ben Holt"
)

var everyDay = []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}

// flight is a pattern that runs every day from March to June 2027, with 3 seats. Its price is the
// same on every day: cents in light, 2000 more in standard and 10000 more in flex.
func flight(number, from, to, departs string, minutes, cents int) Object {
	return Object{
		"flight": number, "from": from, "to": to, "departs": departs, "minutes": minutes,
		"weekdays": everyDay, "first_day": "2027-03-01", "last_day": "2027-06-30", "seats": 3, "sold": []int{0},
		"cents": Object{"light": cents, "standard": cents + 2000, "flex": cents + 10000},
	}
}

// room is a type of room with none sold.
func room(kind string, sleeps, count, cents int) Object {
	return Object{"type": kind, "sleeps": sleeps, "breakfast": false, "count": count, "cents": cents, "sold": []int{0}}
}

// small is a world to test in. It is Monday 22 March 2027, 09:00 in Berlin, and nothing is booked.
func small() Object {
	return Object{
		"now": Object{"local": "2027-03-22T09:00:00", "time_zone": "Europe/Berlin"}, "user": "ann@test.example",
		"cities": []Object{
			{"name": "Berlin", "time_zone": "Europe/Berlin"}, {"name": "Lisbon", "time_zone": "Europe/Lisbon"},
			{"name": "London", "time_zone": "Europe/London"}, {"name": "New York", "time_zone": "America/New_York"},
		},
		"airports": []Object{
			{"code": "BER", "name": "Berlin Brandenburg", "city": "Berlin"}, {"code": "LIS", "name": "Lisbon", "city": "Lisbon"},
			{"code": "LHR", "name": "Heathrow", "city": "London"}, {"code": "LGW", "name": "Gatwick", "city": "London"},
			{"code": "JFK", "name": "Kennedy", "city": "New York"},
		},
		"flights": []Object{
			flight("SL 1", "BER", "LIS", "09:00", 220, 10000), flight("SL 3", "BER", "LIS", "17:00", 220, 8000),
			flight("SL 2", "LIS", "BER", "14:00", 220, 9000), flight("SL 4", "LIS", "BER", "21:00", 220, 7000),
			flight("SL 11", "BER", "LHR", "10:00", 115, 6000), flight("SL 13", "BER", "LGW", "10:00", 115, 5000),
			flight("SL 21", "BER", "JFK", "11:00", 540, 30000), flight("SL 22", "JFK", "BER", "18:00", 480, 30000),
		},
		"hotels": []Object{
			{
				"id": "sol", "name": "Hotel Sol", "city": "Lisbon", "address": "Rua 1", "stars": 3, "free_days": 2,
				"rooms": []Object{room("single", 1, 1, 8000), room("double", 2, 2, 12000)},
			},
			{
				"id": "mar", "name": "Hotel Mar", "city": "Lisbon", "address": "Rua 2", "stars": 4, "free_days": 0,
				"rooms": []Object{room("double", 2, 3, 16000)},
			},
		},
	}
}

// Clock is the real clock's stand-in, moved by hand: for signatures, searches and webhook times.
type Clock struct {
	lock sync.Mutex
	at   time.Time
}

// Now is the time it shows.
func (c *Clock) Now() time.Time {
	c.lock.Lock()
	defer c.lock.Unlock()
	return c.at
}

// Move moves it, back too.
func (c *Clock) Move(by time.Duration) {
	c.lock.Lock()
	defer c.lock.Unlock()
	c.at = c.at.Add(by)
}

// App is a running app. Every test starts its own.
type App struct {
	t             testing.TB
	clock         *Clock
	options       app.Options
	file          *app.File
	api, controls *httptest.Server
	travel        *app.App
	requests      int
}

// Reply is an answer: its status and its JSON.
type Reply struct {
	Status int
	Body   Object
}

// start runs the app with the small world. Failed deliveries are tried again after 50 and 100 ms.
func start(t testing.TB) *App {
	t.Helper()
	clock := &Clock{at: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)}
	a := &App{t: t, clock: clock, options: app.Options{
		File: filepath.Join(t.TempDir(), "travel.db"), Data: text(t, small()), KeyID: keyID, Secret: secret,
		Real: clock.Now, Again: []time.Duration{50 * time.Millisecond, 100 * time.Millisecond}, NewID: counted(),
	}}
	a.run()
	t.Cleanup(a.stop)
	answer, err := http.Get(a.api.URL + "/openapi.json")
	a.must(err)
	body, err := io.ReadAll(answer.Body)
	a.must(err)
	a.file, err = app.Read(body)
	a.must(err)
	return a
}

// counted names deliveries del_1, del_2 and so on, for tests that name them. The real app's ids are
// random: app.RandomID.
func counted() func() string {
	count := 0
	return func() string {
		count++
		return fmt.Sprintf("del_%d", count)
	}
}

func (a *App) run() {
	a.t.Helper()
	travel, err := app.New(a.options)
	a.must(err)
	a.travel, a.api, a.controls = travel, httptest.NewServer(travel.API), httptest.NewServer(travel.Controls)
}

func (a *App) stop() {
	a.api.Close()
	a.controls.Close()
	a.must(a.travel.Close())
}

// restart stops the app and starts it again on the same file.
func (a *App) restart() {
	a.t.Helper()
	a.stop()
	a.run()
}

func (a *App) must(err error) {
	a.t.Helper()
	if err != nil {
		a.t.Fatal(err)
	}
}

func text(t testing.TB, value any) []byte {
	t.Helper()
	body, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// request builds a request to the API that is not signed yet. A nil body sends none.
func (a *App) request(method, path string, body any) (*http.Request, []byte) {
	a.t.Helper()
	var sent []byte
	if body != nil {
		sent = text(a.t, body)
	}
	request, err := http.NewRequest(method, a.api.URL+path, bytes.NewReader(sent))
	a.must(err)
	request.Header.Set("Content-Type", "application/json")
	return request, sent
}

// sign uses the signer of AWS's own library, not the app's code.
func (a *App) sign(request *http.Request, body []byte) {
	a.t.Helper()
	sum := sha256.Sum256(body)
	key := aws.Credentials{AccessKeyID: keyID, SecretAccessKey: secret}
	a.must(v4.NewSigner().SignHTTP(context.Background(), key, request, hex.EncodeToString(sum[:]), "skylark", "eu-1", a.clock.Now()))
}

func (a *App) send(request *http.Request) Reply {
	a.t.Helper()
	answer, err := http.DefaultClient.Do(request)
	a.must(err)
	body, err := io.ReadAll(answer.Body)
	a.must(err)
	a.must(answer.Body.Close())
	reply := Reply{Status: answer.StatusCode}
	if len(body) > 0 {
		a.must(json.Unmarshal(body, &reply.Body))
	}
	return reply
}

// call makes a signed call to the API, and fails the test if the answer is not as the API file says.
func (a *App) call(method, path string, body any) Reply {
	a.t.Helper()
	request, sent := a.request(method, path, body)
	a.sign(request, sent)
	reply := a.send(request)
	a.described(method, request.URL.Path, reply)
	return reply
}

func (a *App) described(method, path string, reply Reply) {
	a.t.Helper()
	for template, operations := range a.file.Paths {
		operation := operations[strings.ToLower(method)]
		if operation == nil || !matches(template, path) {
			continue
		}
		promised := operation.Responses[fmt.Sprint(reply.Status)]
		if promised == nil {
			a.t.Fatalf("%s %s gives %d, which the API file does not have: %v", method, path, reply.Status, reply.Body)
		}
		if reply.Body == nil {
			return
		}
		if faults := a.file.Faults(text(a.t, reply.Body), promised.Schema()); len(faults) > 0 {
			a.t.Fatalf("%s %s is not as the API file says: %v", method, path, faults)
		}
	}
}

func matches(template, path string) bool {
	want, have := strings.Split(template, "/"), strings.Split(path, "/")
	if len(want) != len(have) {
		return false
	}
	for at, part := range want {
		if part != have[at] && !strings.HasPrefix(part, "{") {
			return false
		}
	}
	return true
}

// good makes a call that must succeed.
func (a *App) good(method, path string, body any) Object {
	a.t.Helper()
	reply := a.call(method, path, body)
	if reply.Status >= 300 {
		a.t.Fatalf("%s %s: %d %v", method, path, reply.Status, reply.Body)
	}
	return reply.Body
}

// refused makes a call that must fail with this code and change nothing. It gives the details.
func (a *App) refused(code, method, path string, body any) Object {
	a.t.Helper()
	before := text(a.t, a.changes())
	reply := a.call(method, path, body)
	found, _ := reply.Body["error"].(Object)
	if reply.Status < 400 || found["code"] != code {
		a.t.Fatalf("%s %s: wanted %s, got %d %v", method, path, code, reply.Status, reply.Body)
	}
	if after := text(a.t, a.changes()); !bytes.Equal(before, after) {
		a.t.Fatalf("a refused request changed the data: %s", after)
	}
	return found["details"].(Object)
}

// control calls the second port.
func (a *App) control(method, path string, body any) Reply {
	a.t.Helper()
	var sent []byte
	if body != nil {
		sent = text(a.t, body)
	}
	request, err := http.NewRequest(method, a.controls.URL+path, bytes.NewReader(sent))
	a.must(err)
	return a.send(request)
}

func (a *App) controlled(method, path string, body any) Object {
	a.t.Helper()
	reply := a.control(method, path, body)
	if reply.Status != http.StatusOK {
		a.t.Fatalf("%s %s: %d %v", method, path, reply.Status, reply.Body)
	}
	return reply.Body
}

// reset loads the small world with these parts replaced, such as Object{"flights": ...}.
func (a *App) reset(changes Object) {
	a.t.Helper()
	data := small()
	maps.Copy(data, changes)
	a.controlled(http.MethodPost, "/reset", data)
}

// forward moves the app's own clock to a time in UTC, like 2027-03-23T08:00:00Z.
func (a *App) forward(to string) {
	a.t.Helper()
	a.controlled(http.MethodPut, "/time", Object{"now": to})
}

// happen makes something happen from outside, which must work.
func (a *App) happen(name string, fields Object) {
	a.t.Helper()
	body := Object{"name": name}
	maps.Copy(body, fields)
	a.controlled(http.MethodPost, "/happen", body)
}

func (a *App) changes() []any {
	a.t.Helper()
	return a.controlled(http.MethodGet, "/changes", nil)["changes"].([]any)
}

// offers starts a search, waits the two seconds on the stand-in clock and gives its offers.
func (a *App) offers(path string, body Object) []Object {
	a.t.Helper()
	id := a.good(http.MethodPost, path, body)["id"].(string)
	a.clock.Move(2 * time.Second)
	found := []Object{}
	for _, one := range a.good(http.MethodGet, "/searches/"+id, nil)["offers"].([]any) {
		found = append(found, one.(Object))
	}
	return found
}

// flights are the offers for one way, or for a return trip when back is not empty.
func (a *App) flights(from, to, day, back string, passengers int) []Object {
	a.t.Helper()
	body := Object{"from": from, "to": to, "day": day, "passengers": passengers}
	if back != "" {
		body["return_day"] = back
	}
	return a.offers("/flight-searches", body)
}

// rooms are the offers for one room in Lisbon.
func (a *App) rooms(checkIn, checkOut string, guests int) []Object {
	a.t.Helper()
	return a.offers("/hotel-searches", Object{"city": "Lisbon", "check_in": checkIn, "check_out": checkOut, "guests": guests})
}

// pick is the first offer with this fare and these flights, or this hotel and type of room.
func (a *App) pick(offers []Object, fare string, names ...string) Object {
	a.t.Helper()
	for _, one := range offers {
		found := []string{}
		for _, part := range one["flights"].([]any) {
			found = append(found, part.(Object)["flight"].(string))
		}
		if stay, isStay := one["stay"].(Object); isStay {
			found = append(found, stay["hotel"].(Object)["id"].(string), stay["room"].(string))
		}
		if one["fare"] == fare && strings.Join(found, ",") == strings.Join(names, ",") {
			return one
		}
	}
	a.t.Fatalf("no offer %s %v among %d", fare, names, len(offers))
	return nil
}

// order is the body that books an offer, with a request id of its own.
func (a *App) order(offer Object, payment string, travellers ...string) Object {
	a.requests++
	return Object{
		"offer_id": offer["id"], "travellers": travellers, "payment": payment, "request_id": fmt.Sprintf("test-%d", a.requests),
	}
}

// book books an offer, which must work.
func (a *App) book(offer Object, payment string, travellers ...string) Object {
	a.t.Helper()
	return a.good(http.MethodPost, "/bookings", a.order(offer, payment, travellers...))
}

// settled waits until no delivery is on its way, and gives them all as GET /deliveries has them.
func (a *App) settled() []Object {
	a.t.Helper()
	for range 200 {
		waiting, found := 0, []Object{}
		for _, one := range a.controlled(http.MethodGet, "/deliveries", nil)["deliveries"].([]any) {
			found = append(found, one.(Object))
			if found[len(found)-1]["state"] == "waiting" {
				waiting++
			}
		}
		if waiting == 0 {
			return found
		}
		time.Sleep(10 * time.Millisecond)
	}
	a.t.Fatal("a delivery is still on its way")
	return nil
}

// Delivery is what a webhook's address received.
type Delivery struct {
	Header http.Header
	Raw    []byte
	Body   Object
}

// Inbox is an address for webhooks. It answers with the status set, 200 at first.
type Inbox struct {
	URL    string
	lock   sync.Mutex
	status int
	got    []Delivery
}

func inbox(t testing.TB) *Inbox {
	box := &Inbox{status: http.StatusOK}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		one := Delivery{Header: r.Header}
		var err error
		if one.Raw, err = io.ReadAll(r.Body); err == nil {
			err = json.Unmarshal(one.Raw, &one.Body)
		}
		if err != nil {
			t.Error(err)
		}
		box.lock.Lock()
		defer box.lock.Unlock()
		box.got = append(box.got, one)
		w.WriteHeader(box.status)
	}))
	t.Cleanup(server.Close)
	box.URL = server.URL
	return box
}

// answer sets the status that the next deliveries get.
func (b *Inbox) answer(status int) {
	b.lock.Lock()
	defer b.lock.Unlock()
	b.status = status
}

// wait gives the deliveries once there are this many, and fails after two seconds.
func (b *Inbox) wait(t testing.TB, count int) []Delivery {
	t.Helper()
	for range 200 {
		b.lock.Lock()
		got := append([]Delivery{}, b.got...)
		b.lock.Unlock()
		if len(got) >= count {
			return got
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("fewer than %d deliveries came", count)
	return nil
}
