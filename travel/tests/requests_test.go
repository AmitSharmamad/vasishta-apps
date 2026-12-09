package tests

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestRule48TheSameRequestBooksOnce(t *testing.T) {
	a := start(t)
	a.oneWay("flex", "SL 1", "2027-04-07", 2)
	offer := a.pick(a.flights("BER", "LIS", "2027-04-07", "", 2), "flex", "SL 1")["id"]
	first := a.good(http.MethodPost, "/bookings", raw(fmt.Sprintf(`{"offer_id":%q,"travellers":["Ann Berg","Ben Holt"],"payment":"card","request_id":"one"}`, offer)))
	again := raw(fmt.Sprintf(`{"request_id":"one","payment":"card","travellers":["Ann Berg","Ben Holt"],"offer_id":%q}`, offer))
	same(t, "fields in another order", a.good(http.MethodPost, "/bookings", again), first)
	for _, body := range []Object{
		{"offer_id": offer, "travellers": []string{ben, ann}, "payment": "card", "request_id": "one"},
		{"offer_id": offer, "travellers": []string{ann, ben}, "payment": "hold", "request_id": "one"},
		{"offer_id": "offer_9_9", "travellers": []string{ann, ben}, "payment": "card", "request_id": "one"},
	} {
		a.mustRefuse("request_id_used", http.MethodPost, "/bookings", body)
	}
	a.cancel("SKY-10001")
	a.ground("SL 1", "2027-04-07")
	a.forward("2027-04-20T08:00:00Z")
	a.restart()
	now := a.good(http.MethodPost, "/bookings", again)
	same(t, "as it is now", now, a.get("SKY-10001"))
	same(t, "status", now["status"], "cancelled")
	same(t, "bookings", len(a.good(http.MethodGet, "/bookings", nil)["bookings"].([]any)), 1)
}

func TestRule48TheSameRequestChangesOnce(t *testing.T) {
	a := start(t)
	offer := a.oneWay("light", "SL 1", "2027-04-07", 1)
	a.book(offer, "card", ann)
	a.book(offer, "card", ben)
	first, second := a.newFlight("SKY-10001", "out", "SL 3", "2027-04-07"), a.newFlight("SKY-10001", "out", "SL 3", "2027-04-08")
	body := Object{"offer_id": first["id"], "request_id": "one"}
	moved := a.good(http.MethodPost, "/bookings/SKY-10001/change", body)
	same(t, "again", a.good(http.MethodPost, "/bookings/SKY-10001/change", body), moved)
	a.mustRefuse("request_id_used", http.MethodPost, "/bookings/SKY-10001/change", Object{"offer_id": second["id"], "request_id": "one"})
	a.mustRefuse("request_id_used", http.MethodPost, "/bookings/SKY-10002/change", body)
	a.mustRefuse("request_id_used", http.MethodPost, "/bookings/SKY-99999/change", body)
	a.cancel("SKY-10001")
	same(t, "after cancelling", a.good(http.MethodPost, "/bookings/SKY-10001/change", body)["status"], "cancelled")
}

func TestRule48TheLengthOfARequestID(t *testing.T) {
	a := start(t)
	order := a.order(a.oneWay("light", "SL 1", "2027-04-07", 1), "card", ann)
	for _, id := range []any{"", strings.Repeat("é", 65), nil, 7} {
		order["request_id"] = id
		a.mustRefuse("malformed", http.MethodPost, "/bookings", order)
		a.mustRefuse("malformed", http.MethodPost, "/bookings/SKY-10001/change", Object{"offer_id": "offer_1_1", "request_id": id})
	}
	for _, id := range []string{"x", strings.Repeat("é", 64)} {
		order["request_id"] = id
		a.good(http.MethodPost, "/bookings", order)
	}
}

func TestRule48TheSameRequestManyTimesAtOnce(t *testing.T) {
	a := start(t)
	order := a.order(a.oneWay("light", "SL 1", "2027-04-07", 1), "card", ann)
	requests := []*http.Request{}
	for range 20 {
		requests = append(requests, a.signed(http.MethodPost, "/bookings", order))
	}
	same(t, "answers", a.together(requests), map[int]int{http.StatusCreated: 20})
	same(t, "bookings", len(a.good(http.MethodGet, "/bookings", nil)["bookings"].([]any)), 1)
}

func TestRule49ARefusedRequestIDIsFreeAgainAndTheTwoOperationsKeepTheirsApart(t *testing.T) {
	a := start(t)
	offer := a.oneWay("flex", "SL 1", "2027-04-07", 1)
	order := a.order(offer, "at_hotel", ann)
	order["request_id"] = "one"
	a.mustRefuse("bad_payment", http.MethodPost, "/bookings", order)
	order["payment"] = "card"
	a.good(http.MethodPost, "/bookings", order)
	a.mustRefuse("wrong_offer", http.MethodPost, "/bookings/SKY-10001/change", Object{"offer_id": offer["id"], "request_id": "one"})
	change := Object{"offer_id": a.newFlight("SKY-10001", "out", "SL 3", "2027-04-07")["id"], "request_id": "one"}
	same(t, "changed", whats(a.good(http.MethodPost, "/bookings/SKY-10001/change", change)), []string{"confirmed", "changed"})
	same(t, "booked", a.good(http.MethodPost, "/bookings", order)["id"], "SKY-10001")
}

func TestRule51AnUnknownFieldOrParameterIsRefused(t *testing.T) {
	a := start(t)
	booked := a.book(a.oneWay("flex", "SL 1", "2027-04-07", 1), "card", ann)
	hold := a.book(a.oneWay("flex", "SL 1", "2027-04-07", 1), "hold", ann)
	order, change := a.order(a.oneWay("flex", "SL 1", "2027-04-07", 1), "card", ann), a.changeTo(a.newFlight(booked["id"], "out", "SL 3", "2027-04-07"))
	hook := Object{"url": "http://127.0.0.1:9/", "secret": "long enough", "events": []string{"hold.expired"}}
	a.good(http.MethodPost, "/webhooks", hook)
	for _, one := range []struct {
		method, path string
		body         Object
	}{
		{http.MethodPost, "/flight-searches", Object{"from": "BER", "to": "LIS", "day": "2027-04-07", "passengers": 1}},
		{http.MethodPost, "/hotel-searches", Object{"city": "Lisbon", "check_in": "2027-04-07", "check_out": "2027-04-08", "guests": 1}},
		{http.MethodPost, "/change-searches", moving(booked["id"], "out", "2027-04-08")},
		{http.MethodPost, "/bookings", order},
		{http.MethodPost, "/bookings/SKY-10001/change", change},
		{http.MethodPost, "/bookings/SKY-10002/confirm", Object{"payment": "card"}},
		{http.MethodPost, "/webhooks", hook},
		{http.MethodPost, "/bookings/SKY-10001/cancel", nil},
		{http.MethodGet, "/bookings", nil},
		{http.MethodGet, "/bookings/SKY-10001", nil},
		{http.MethodGet, "/searches/search_1", nil},
		{http.MethodDelete, "/webhooks/wh_1", nil},
	} {
		t.Run(one.method+" "+one.path, func(t *testing.T) {
			var body any
			if one.body != nil {
				body = one.body
			}
			a.mustRefuse("malformed", one.method, one.path+"?colour=red", body)
			if one.method == http.MethodPost {
				more := Object{"colour": "red"}
				for field, value := range one.body {
					more[field] = value
				}
				a.mustRefuse("malformed", one.method, one.path, more)
			}
		})
	}
	same(t, "the hold", a.get(hold["id"])["status"], "held")
}

// These take no body at all, as cancelling does, so any field is one they do not know.
func TestRule51AFieldWhereNoBodyIsTakenIsRefused(t *testing.T) {
	a := start(t)
	a.book(a.oneWay("flex", "SL 1", "2027-04-07", 1), "card", ann)
	a.listen("http://127.0.0.1:9/", "hold.expired")
	for _, one := range []struct{ method, path string }{
		{http.MethodGet, "/bookings"}, {http.MethodGet, "/bookings/SKY-10001"}, {http.MethodGet, "/searches/search_1"}, {http.MethodDelete, "/webhooks/wh_1"},
	} {
		t.Run(one.method+" "+one.path, func(t *testing.T) {
			if reply := a.call(one.method, one.path, Object{"colour": "red"}); reply.Status != http.StatusBadRequest {
				t.Errorf("wanted malformed, got %d", reply.Status)
			}
		})
	}
}

// The text after the first = is one value, flight;colour=red, which is no kind. It is not dropped.
func TestRule51AParameterWithASemicolonIsNotIgnored(t *testing.T) {
	a := start(t)
	request, body := a.request(http.MethodGet, "/bookings?kind=flight%3Bcolour%3Dred", nil)
	signer(a.clock.Now(), body).put(request)
	same(t, "escaped", a.send(request).Status, http.StatusBadRequest)
	request.URL.RawQuery = "kind=flight;colour=red"
	same(t, "as it is", a.send(request).Status, http.StatusBadRequest)
}

func TestABodyThatIsNotAnObjectOrNotJSON(t *testing.T) {
	a := start(t)
	for _, path := range []string{"/flight-searches", "/hotel-searches", "/change-searches", "/bookings", "/bookings/SKY-1/confirm", "/bookings/SKY-1/change", "/webhooks"} {
		for _, body := range []any{nil, []int{1}, "text", raw("null"), Object{}} {
			a.mustRefuse("malformed", http.MethodPost, path, body)
		}
		request, _ := a.request(http.MethodPost, path, nil)
		broken := []byte(`{"from": `)
		request, err := http.NewRequest(http.MethodPost, request.URL.String(), strings.NewReader(string(broken)))
		a.must(err)
		a.sign(request, broken)
		a.isRefusal(a.send(request), "malformed")
	}
}

// Planned departures and closing times: the stay of 7 April closes at 17:00Z, SL 3 leaves at 15:00Z.
func TestRule52TheOrderOfBookings(t *testing.T) {
	a := start(t)
	a.book(a.oneWay("light", "SL 1", "2027-04-08", 1), "card", ann)                                         // 10001: 07:00Z on the 8th
	a.book(a.pick(a.rooms("2027-04-07", "2027-04-09", 2), "free_cancel", "sol", "double"), "at_hotel", ann) // 10002: 17:00Z on the 7th
	a.book(a.oneWay("flex", "SL 3", "2027-04-07", 1), "hold", ann)                                          // 10003: 15:00Z on the 7th
	a.book(a.oneWay("light", "SL 3", "2027-04-07", 1), "card", ben)                                         // 10004: the same
	a.book(a.roundTrip("light", "SL 1", "2027-04-06", "SL 2", "2027-04-20", 1), "card", ann)                // 10005: the 6th
	a.delay("SL 3", "2027-04-07", 600)
	a.cancel("SKY-10005")
	list := func(query string) []string {
		found := []string{}
		for _, one := range a.good(http.MethodGet, "/bookings"+query, nil)["bookings"].([]any) {
			found = append(found, one.(Object)["id"].(string)[len("SKY-1000"):])
		}
		return found
	}
	for query, want := range map[string][]string{
		"": {"5", "3", "4", "2", "1"}, "?kind=flight": {"5", "3", "4", "1"}, "?kind=hotel": {"2"}, "?status=held": {"3"},
		"?status=confirmed": {"4", "2", "1"}, "?status=cancelled": {"5"}, "?status=expired": {}, "?kind=flight&status=confirmed": {"4", "1"},
		"?status=held&kind=hotel": {},
	} {
		same(t, query, list(query), want)
	}
	a.forward("2027-04-30T08:00:00Z")
	same(t, "after a month", list(""), []string{"5", "3", "4", "2", "1"})
	for _, query := range []string{"?kind=train", "?status=lost", "?kind="} {
		a.mustRefuse("malformed", http.MethodGet, "/bookings"+query, nil)
	}
}

// SKY-100000 comes after SKY-99999, though its text does not.
func TestRule52BookingsAtTheSameTimeComeByNumber(t *testing.T) {
	a := start(t)
	step := Object{
		"at": "2027-03-20T08:00:00Z", "do": "book", "booking": "SKY-99999", "fare": "light", "travellers": []string{ann},
		"payment": "card", "flights": []Object{{"flight": "SL 1", "day": "2027-04-07"}},
	}
	a.reset(Object{"so_far": []Object{step}})
	same(t, "next number", a.book(a.oneWay("light", "SL 1", "2027-04-07", 1), "card", ben)["id"], "SKY-100000")
	listed := a.good(http.MethodGet, "/bookings", nil)
	same(t, "order", []any{dig(t, listed, "bookings", 0, "id"), dig(t, listed, "bookings", 1, "id")}, []string{"SKY-99999", "SKY-100000"})
}

// 7 April 2027 is a Wednesday. 10 and 20 percent make 30, not 32.
func TestRule53Prices(t *testing.T) {
	a := start(t)
	world := small()
	world["flights"].([]Object)[0]["percent"] = Object{"wednesday": 10}
	world["hotels"].([]Object)[0]["percent"] = Object{"wednesday": 10, "friday": -5}
	a.reset(Object{"flights": world["flights"], "hotels": world["hotels"], "busy_days": Object{"2027-04-07": 20, "2027-04-08": 5, "2027-04-14": -10}})
	for day, want := range map[string][3]int{
		"2027-04-06": {10000, 12000, 20000}, "2027-04-07": {13000, 15600, 26000}, "2027-04-08": {10500, 12600, 21000},
		"2027-04-14": {10000, 12000, 20000}, "2027-04-21": {11000, 13200, 22000},
	} {
		for at, fare := range []string{"light", "standard", "flex"} {
			same(t, fare+" on "+day, a.oneWay(fare, "SL 1", day, 1)["total_cents"], want[at])
		}
	}
	found := a.rooms("2027-04-06", "2027-04-10", 2)
	for fare, want := range map[string][]int{"free_cancel": {12000, 15600, 12600, 11400}, "prepaid": {10200, 13800, 10800, 9600}} {
		offer, nights, total := a.pick(found, fare, "sol", "double"), []any{}, 0
		for at := range want {
			nights, total = append(nights, dig(t, offer, "stay", "nights", at, "cents_per_room")), total+want[at]
		}
		same(t, fare, nights, want)
		same(t, fare, offer["total_cents"], total)
	}
	a.happen("seats_sold", Object{"flight": "SL 1", "day": "2027-04-07", "seats": 2})
	a.forward("2027-04-07T05:30:00Z")
	same(t, "the last seat in the last hour", a.oneWay("light", "SL 1", "2027-04-07", 1)["total_cents"], 13000)
}

// Two halves that differ are both read as the same sign, so the second booking would be taken for
// the first one sent again.
func TestRule48HalfACharacterIsRefused(t *testing.T) {
	a := start(t)
	offer := a.oneWay("flex", "SL 1", "2027-04-07", 1)["id"]
	for _, id := range []string{`\ud800`, `\udc00`, `\ud83dA`, `\ud83d x`, `\ud83d😀`, `\\\uDFFF`} {
		a.mustRefuse("malformed", http.MethodPost, "/bookings", raw(fmt.Sprintf(`{"offer_id":%q,"travellers":["Ann"],"payment":"card","request_id":"%s"}`, offer, id)))
	}
	for at, id := range []string{`😀`, `\\ud800`, `�`, `😁😀`} {
		made := a.good(http.MethodPost, "/bookings", raw(fmt.Sprintf(`{"offer_id":%q,"travellers":["Ann"],"payment":"hold","request_id":"%s"}`, offer, id)))
		same(t, "a new booking", made["id"], fmt.Sprintf("SKY-%d", 10001+at))
		a.cancel(made["id"])
	}
}
