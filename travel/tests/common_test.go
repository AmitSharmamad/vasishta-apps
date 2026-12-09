package tests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"
)

// statuses is the table of errors in RULES.md.
var statuses = map[string][]int{
	"malformed": {400, 405}, "not_signed_in": {401}, "not_found": {404},
	"request_id_used": {409}, "offer_expired": {409}, "sold_out": {409}, "closed": {409},
	"not_held": {409}, "not_confirmed": {409}, "already_cancelled": {409}, "hold_expired": {409},
	"bad_place": {422}, "bad_day": {422}, "bad_guests": {422}, "bad_travellers": {422},
	"bad_payment": {422}, "wrong_offer": {422}, "wrong_kind": {422}, "not_changeable": {422},
}

// routes are the cities of each flight of the small world, and of those that tests add to it.
var routes = map[string][2]string{
	"SL 1": {"Berlin", "Lisbon"}, "SL 3": {"Berlin", "Lisbon"}, "SL 5": {"Berlin", "Lisbon"}, "SL 7": {"Berlin", "Lisbon"},
	"SL 2": {"Lisbon", "Berlin"}, "SL 4": {"Lisbon", "Berlin"},
	"SL 11": {"Berlin", "London"}, "SL 13": {"Berlin", "London"}, "SL 21": {"Berlin", "New York"}, "SL 22": {"New York", "Berlin"},
}

// same compares two values by their JSON, so that 5 and 5.0 are equal.
func same(t testing.TB, what string, got, want any) {
	t.Helper()
	if have, need := text(t, got), text(t, want); !bytes.Equal(have, need) {
		t.Errorf("%s: got %s, wanted %s", what, have, need)
	}
}

// dig follows names and positions into JSON.
func dig(t testing.TB, value any, path ...any) any {
	t.Helper()
	for _, step := range path {
		switch at := step.(type) {
		case string:
			object, isObject := value.(Object)
			if !isObject {
				t.Fatalf("nothing at %v of %v", step, path)
			}
			value = object[at]
		case int:
			list, isList := value.([]any)
			if !isList || at >= len(list) {
				t.Fatalf("nothing at %v of %v", step, path)
			}
			value = list[at]
		}
	}
	return value
}

// mustRefuse checks the code, its status, and that nothing changed. It gives the details.
func (a *App) mustRefuse(code, method, path string, body any) Object {
	a.t.Helper()
	before := a.state()
	reply := a.call(method, path, body)
	a.isRefusal(reply, code)
	if after := a.state(); after != before {
		a.t.Errorf("%s %s was refused but changed %s to %s", method, path, before, after)
	}
	details, _ := dig(a.t, reply.Body, "error", "details").(Object)
	return details
}

func (a *App) isRefusal(reply Reply, code string) {
	a.t.Helper()
	found, _ := reply.Body["error"].(Object)
	if found == nil || found["code"] != code {
		a.t.Fatalf("wanted %s, got %d %v", code, reply.Status, reply.Body)
	}
	for _, status := range statuses[code] {
		if status == reply.Status {
			return
		}
	}
	a.t.Errorf("%s came with the status %d", code, reply.Status)
}

// mustNotHappen is mustRefuse for POST /happen.
func (a *App) mustNotHappen(code, name string, fields Object) {
	a.t.Helper()
	body := Object{"name": name}
	for field, value := range fields {
		body[field] = value
	}
	before := a.state()
	a.isRefusal(a.control(http.MethodPost, "/happen", body), code)
	same(a.t, "the data after a refused happening", a.state(), before)
}

// state is all there is to see: the changes, the bookings and the app's time.
func (a *App) state() string {
	a.t.Helper()
	return string(text(a.t, []any{a.controlled(http.MethodGet, "/changes", nil), a.good(http.MethodGet, "/bookings", nil), a.controlled(http.MethodGet, "/health", nil)}))
}

func (a *App) get(id any) Object {
	a.t.Helper()
	return a.good(http.MethodGet, fmt.Sprintf("/bookings/%v", id), nil)
}

// oneWay is the offer for one flight.
func (a *App) oneWay(fare, number, day string, passengers int) Object {
	a.t.Helper()
	return a.pick(a.flights(routes[number][0], routes[number][1], day, "", passengers), fare, number)
}

// roundTrip is the offer for a flight out and one home.
func (a *App) roundTrip(fare, out, day, home, back string, passengers int) Object {
	a.t.Helper()
	return a.pick(a.flights(routes[out][0], routes[out][1], day, back, passengers), fare, out, home)
}

func names(count int) []string {
	all := []string{ann, ben, "Cleo Marsh", "Dan Frost", "Eva Lind", "Finn Moor", "Gus Hale", "Hana Reed", "Ivo Stern"}
	return all[:count]
}

func moving(id any, direction, day string) Object {
	return Object{"booking_id": id, "direction": direction, "day": day}
}

func staying(id any, checkIn, checkOut string) Object {
	return Object{"booking_id": id, "check_in": checkIn, "check_out": checkOut}
}

// numbers are the flights offered, by the one that is out or the only one.
func numbers(offers []Object) []string {
	found := []string{}
	for _, one := range offers {
		found = append(found, one["flights"].([]any)[0].(Object)["flight"].(string))
	}
	return found
}

// newFlight is the offer of a change search that moves the flight in this direction to this one.
func (a *App) newFlight(id any, direction, number, day string) Object {
	a.t.Helper()
	for _, one := range a.offers("/change-searches", moving(id, direction, day)) {
		for _, part := range one["flights"].([]any) {
			if leg := part.(Object); leg["direction"] == direction && leg["flight"] == number && leg["day"] == day {
				return one
			}
		}
	}
	a.t.Fatalf("no change of %v to %s on %s", id, number, day)
	return nil
}

func (a *App) changeTo(offer Object) Object {
	a.requests++
	return Object{"offer_id": offer["id"], "request_id": fmt.Sprintf("change-%d", a.requests)}
}

// change uses an offer from a change search, which must work.
func (a *App) change(id any, offer Object) Object {
	a.t.Helper()
	return a.good(http.MethodPost, fmt.Sprintf("/bookings/%v/change", id), a.changeTo(offer))
}

func (a *App) cancel(id any) Object {
	a.t.Helper()
	return a.good(http.MethodPost, fmt.Sprintf("/bookings/%v/cancel", id), nil)
}

// cost is what an offer's change or a booking's cancelling takes from the card, below zero for a refund.
func cost(t testing.TB, of any) float64 {
	t.Helper()
	return dig(t, of, "charge_cents").(float64) - dig(t, of, "refund_cents").(float64)
}

// paid are the payments without their ids and times: "charge 5000 booking".
func paid(booking Object) []string {
	found := []string{}
	for _, one := range booking["payments"].([]any) {
		payment := one.(Object)
		found = append(found, fmt.Sprintf("%v %v %v", payment["kind"], payment["cents"], payment["for"]))
	}
	return found
}

// whats are the kinds of lines in the history.
func whats(booking Object) []string {
	found := []string{}
	for _, one := range booking["history"].([]any) {
		found = append(found, one.(Object)["what"].(string))
	}
	return found
}

// together sends signed requests at the same moment and gives how often each status came.
func (a *App) together(requests []*http.Request) map[int]int {
	a.t.Helper()
	got := make([]int, len(requests))
	var all sync.WaitGroup
	for at, request := range requests {
		all.Add(1)
		go func() {
			defer all.Done()
			answer, err := http.DefaultClient.Do(request)
			if err != nil {
				a.t.Error(err)
				return
			}
			got[at] = answer.StatusCode
			if _, err := io.Copy(io.Discard, answer.Body); err != nil {
				a.t.Error(err)
			}
			if err := answer.Body.Close(); err != nil {
				a.t.Error(err)
			}
		}()
	}
	all.Wait()
	counts := map[int]int{}
	for _, status := range got {
		counts[status]++
	}
	return counts
}

// signed is a request ready to send.
func (a *App) signed(method, path string, body any) *http.Request {
	a.t.Helper()
	request, sent := a.request(method, path, body)
	a.sign(request, sent)
	return request
}

// raw is a body sent in exactly this order of fields.
func raw(body string) json.RawMessage { return json.RawMessage(body) }

// secondBefore is one second before a time, both like 2027-03-23T08:00:00Z.
func secondBefore(t testing.TB, at string) string {
	t.Helper()
	moment, err := time.Parse(time.RFC3339, at)
	if err != nil {
		t.Fatal(err)
	}
	return moment.Add(-time.Second).Format(time.RFC3339)
}
