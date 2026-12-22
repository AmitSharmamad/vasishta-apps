package tests

import (
	"net/http"
	"strings"
	"testing"
)

func TestErrorOrderOfNewBookings(t *testing.T) {
	a := start(t)
	booked := a.book(a.oneWay("light", "SL 3", "2027-04-07", 1), "card", ann)
	gone, full := a.oneWay("light", "SL 1", "2027-04-07", 2), a.oneWay("light", "SL 1", "2027-04-08", 2)
	change := a.newFlight(booked["id"], "out", "SL 3", "2027-04-09")
	a.happen("seats_sold", Object{"flight": "SL 1", "day": "2027-04-07", "seats": 3})
	a.ground("SL 1", "2027-04-07")
	a.happen("seats_sold", Object{"flight": "SL 1", "day": "2027-04-08", "seats": 3})
	ask := func(code, id string, offer Object, payment string, travellers ...string) {
		t.Helper()
		body := a.order(offer, payment, travellers...)
		if id != "" {
			body["request_id"] = id
		}
		a.mustRefuse(code, http.MethodPost, "/bookings", body)
	}
	ask("request_id_used", "test-1", Object{"id": "offer_9_9"}, "at_hotel", " ")
	ask("not_found", "", Object{"id": "offer_9_9"}, "at_hotel", " ")
	ask("wrong_offer", "", change, "at_hotel", " ")
	ask("bad_travellers", "", gone, "at_hotel", " ")
	ask("bad_payment", "", gone, "at_hotel", ann, ben)
	ask("closed", "", gone, "card", ann, ben)
	ask("sold_out", "", full, "card", ann, ben)
	a.forward("2027-03-22T08:30:00Z")
	ask("offer_expired", "", change, "at_hotel", " ")
	ask("offer_expired", "", gone, "at_hotel", " ")
}

func TestErrorOrderOfChanges(t *testing.T) {
	a := start(t)
	a.forward("2027-04-07T05:30:00Z")
	offer, plain := a.oneWay("flex", "SL 1", "2027-04-07", 1), a.oneWay("flex", "SL 3", "2027-04-08", 1)
	a.book(offer, "card", ann)
	a.book(offer, "card", ben)
	a.book(offer, "card", ben)
	mine, others := a.newFlight("SKY-10001", "out", "SL 3", "2027-04-08"), a.newFlight("SKY-10002", "out", "SL 3", "2027-04-08")
	a.cancel("SKY-10003")
	a.happen("seats_sold", Object{"flight": "SL 3", "day": "2027-04-08", "seats": 3})
	ask := func(code, booking string, offer Object) {
		t.Helper()
		a.mustRefuse(code, http.MethodPost, "/bookings/"+booking+"/change", a.changeTo(offer))
	}
	nothing := Object{"id": "offer_9_9"}
	ask("not_found", "SKY-10009", nothing)
	ask("already_cancelled", "SKY-10003", nothing)
	ask("not_found", "SKY-10001", nothing)
	ask("wrong_offer", "SKY-10001", others)
	ask("wrong_offer", "SKY-10001", plain)
	ask("sold_out", "SKY-10001", mine)
	a.forward("2027-04-07T05:59:59Z")
	ask("sold_out", "SKY-10001", mine)
	a.forward("2027-04-07T06:00:00Z")
	ask("wrong_offer", "SKY-10001", others)
	ask("offer_expired", "SKY-10001", mine)
}

// The old flight has closed and the new one is full.
func TestErrorOrderClosedComesBeforeSoldOut(t *testing.T) {
	a := start(t)
	a.book(a.oneWay("flex", "SL 1", "2027-04-07", 1), "card", ann)
	a.forward("2027-04-07T05:40:00Z")
	offer := a.newFlight("SKY-10001", "out", "SL 3", "2027-04-08")
	a.happen("seats_sold", Object{"flight": "SL 3", "day": "2027-04-08", "seats": 3})
	a.forward("2027-04-07T06:00:00Z")
	a.mustRefuse("closed", http.MethodPost, "/bookings/SKY-10001/change", a.changeTo(offer))
}

func TestErrorOrderOfChangeSearchesConfirmAndCancel(t *testing.T) {
	a := start(t)
	offer := a.oneWay("flex", "SL 1", "2027-04-07", 1)
	a.book(offer, "card", ann)
	a.book(offer, "hold", ann)
	a.book(offer, "card", ann)
	a.cancel("SKY-10001")
	wrong := func(id string) Object { return Object{"booking_id": id, "check_in": "2027-02-30"} }
	a.mustRefuse("not_found", http.MethodPost, "/change-searches", wrong("SKY-10009"))
	a.mustRefuse("already_cancelled", http.MethodPost, "/change-searches", wrong("SKY-10001"))
	a.mustRefuse("not_confirmed", http.MethodPost, "/change-searches", wrong("SKY-10002"))
	a.mustRefuse("not_held", http.MethodPost, "/bookings/SKY-10003/confirm", Object{"payment": "at_hotel"})
	a.forward("2027-04-08T08:00:00Z")
	a.mustRefuse("hold_expired", http.MethodPost, "/change-searches", wrong("SKY-10002"))
	a.mustRefuse("wrong_kind", http.MethodPost, "/change-searches", wrong("SKY-10003"))
	for id, code := range map[string]string{"SKY-10001": "already_cancelled", "SKY-10002": "hold_expired", "SKY-10009": "not_found"} {
		a.mustRefuse(code, http.MethodPost, "/bookings/"+id+"/confirm", Object{"payment": "at_hotel"})
		a.mustRefuse(code, http.MethodPost, "/bookings/"+id+"/cancel", nil)
	}
	a.mustRefuse("closed", http.MethodPost, "/bookings/SKY-10003/cancel", nil)
}

// Sign-in, then the path, then the shape, then whether the thing is there.
func TestErrorOrderBeforeTheOperation(t *testing.T) {
	a := start(t)
	for _, one := range []struct{ method, path string }{
		{http.MethodGet, "/nowhere"}, {http.MethodPut, "/bookings"}, {http.MethodPost, "/bookings"}, {http.MethodGet, "/bookings/SKY-1"},
	} {
		request, _ := a.request(one.method, one.path, nil)
		a.isRefusal(a.send(request), "not_signed_in")
	}
	a.mustRefuse("not_found", http.MethodPost, "/nowhere", []int{1})
	a.mustRefuse("not_found", http.MethodGet, "/nowhere?colour=red", nil)
	for _, one := range []struct{ method, path string }{
		{http.MethodPut, "/bookings"}, {http.MethodDelete, "/bookings/SKY-10001"}, {http.MethodGet, "/flight-searches"},
		{http.MethodGet, "/bookings/SKY-10001/cancel"}, {http.MethodPatch, "/webhooks/wh_1"}, {http.MethodGet, "/webhooks"},
		{http.MethodPost, "/openapi.json"},
	} {
		same(t, one.path, a.call(one.method, one.path, nil).Status, http.StatusMethodNotAllowed)
		a.mustRefuse("malformed", one.method, one.path, nil)
	}
	a.mustRefuse("malformed", http.MethodPost, "/bookings/SKY-9/confirm", Object{"payment": "gold"})
	a.mustRefuse("malformed", http.MethodPost, "/change-searches", Object{"booking_id": "SKY-9", "direction": "up"})
	for _, path := range []string{"/bookings/SKY-9", "/bookings/nothing", "/searches/search_9", "/searches/offer_1_1"} {
		a.mustRefuse("not_found", http.MethodGet, path, nil)
	}
	a.mustRefuse("not_found", http.MethodDelete, "/webhooks/wh_9", nil)
}

// The sign-in is checked first, however large the body is.
func TestErrorOrderALargeUnsignedBody(t *testing.T) {
	a := start(t)
	request, _ := a.request(http.MethodPost, "/bookings", Object{"offer_id": strings.Repeat("x", 2<<20)})
	a.isRefusal(a.send(request), "not_signed_in")
}

func TestAnErrorSaysWhatIsWrong(t *testing.T) {
	a := start(t)
	reply := a.call(http.MethodGet, "/bookings/SKY-9", nil)
	failure := dig(t, reply.Body, "error").(Object)
	if message, isText := failure["message"].(string); !isText || message == "" || len(failure) != 3 || failure["details"] == nil {
		t.Error(reply.Body)
	}
	places := a.mustRefuse("bad_place", http.MethodPost, "/hotel-searches",
		Object{"city": "Atlantis", "check_in": "2027-04-07", "check_out": "2027-04-08", "guests": 1})
	same(t, "places", len(places["places"].([]any)), 5)
}

// A city can have hotels and no airport.
func TestBadPlaceListsACityWithNoAirport(t *testing.T) {
	a := start(t)
	a.reset(Object{"cities": append(small()["cities"].([]Object), Object{"name": "Oslo", "time_zone": "Europe/Oslo"})})
	places := a.mustRefuse("bad_place", http.MethodPost, "/hotel-searches",
		Object{"city": "Atlantis", "check_in": "2027-04-07", "check_out": "2027-04-08", "guests": 1})
	same(t, "places", []any{len(places["places"].([]any)), strings.Contains(string(text(t, places)), "\"Oslo\"")}, []any{6, true})
}
