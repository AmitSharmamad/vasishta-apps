package tests

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestRule16HeldAndConfirmedTakeSeatsCancelledAndExpiredDoNot(t *testing.T) {
	a := start(t)
	left := func() any {
		for _, one := range a.flights("BER", "LIS", "2027-04-07", "", 1) {
			if dig(t, one, "flights", 0, "flight") == "SL 1" {
				return one["left"]
			}
		}
		return 0
	}
	a.book(a.oneWay("light", "SL 1", "2027-04-07", 1), "card", ann)
	same(t, "one confirmed", left(), 2)
	a.book(a.oneWay("flex", "SL 1", "2027-04-07", 2), "hold", ann, ben)
	same(t, "two held", left(), 0)
	a.cancel("SKY-10001")
	same(t, "one cancelled", left(), 1)
	a.forward("2027-03-23T07:59:59Z")
	same(t, "a second before the hold ends", left(), 1)
	a.forward("2027-03-23T08:00:00Z")
	same(t, "the hold has ended", left(), 3)
}

func TestRule16HeldAndConfirmedTakeRooms(t *testing.T) {
	a := start(t)
	left := func() any { return a.pick(a.rooms("2027-04-07", "2027-04-09", 2), "prepaid", "mar", "double")["left"] }
	a.book(a.pick(a.rooms("2027-04-08", "2027-04-10", 2), "free_cancel", "mar", "double"), "at_hotel", ann)
	a.book(a.pick(a.rooms("2027-04-06", "2027-04-08", 2), "prepaid", "mar", "double"), "hold", ben)
	same(t, "one each night", left(), 2)
	a.cancel("SKY-10001")
	same(t, "one held on the first night", left(), 2)
	a.forward("2027-03-23T08:00:00Z")
	same(t, "all free", left(), 3)
}

func TestRule17FaresShareSeatsAndRooms(t *testing.T) {
	a := start(t)
	flex, light := a.oneWay("flex", "SL 1", "2027-04-07", 1), a.oneWay("light", "SL 1", "2027-04-07", 3)
	a.book(flex, "card", ann)
	same(t, "left", a.mustRefuse("sold_out", http.MethodPost, "/bookings", a.order(light, "card", names(3)...))["left"], 2)
	free, prepaid := a.pick(a.rooms("2027-04-07", "2027-04-08", 1), "free_cancel", "sol", "single"), a.pick(a.rooms("2027-04-07", "2027-04-08", 1), "prepaid", "sol", "single")
	a.book(free, "at_hotel", ann)
	same(t, "left", a.mustRefuse("sold_out", http.MethodPost, "/bookings", a.order(prepaid, "card", ann))["left"], 0)
}

// The seat home is gone, so the seat out is not taken either.
func TestRule18AReturnTripIsSoldWholeOrNotAtAll(t *testing.T) {
	a := start(t)
	offer := a.roundTrip("light", "SL 1", "2027-04-07", "SL 2", "2027-04-09", 2)
	a.happen("seats_sold", Object{"flight": "SL 2", "day": "2027-04-09", "seats": 2})
	same(t, "left", a.mustRefuse("sold_out", http.MethodPost, "/bookings", a.order(offer, "card", ann, ben))["left"], 1)
	same(t, "seats out", a.oneWay("light", "SL 1", "2027-04-07", 1)["left"], 3)
}

func TestRule19AnOfferCanBeUsedAgain(t *testing.T) {
	a := start(t)
	offer := a.oneWay("light", "SL 1", "2027-04-07", 1)
	for _, id := range []string{"SKY-10001", "SKY-10002", "SKY-10003"} {
		same(t, "id", a.book(offer, "card", ann)["id"], id)
	}
	a.mustRefuse("sold_out", http.MethodPost, "/bookings", a.order(offer, "card", ann))
}

func TestRule20Travellers(t *testing.T) {
	a := start(t)
	two := a.oneWay("light", "SL 1", "2027-04-07", 2)
	room := a.pick(a.rooms("2027-04-07", "2027-04-08", 2), "free_cancel", "sol", "double")
	for _, one := range []struct {
		code       string
		offer      Object
		travellers []string
	}{
		{"bad_travellers", two, []string{ann}},
		{"bad_travellers", two, []string{ann, ben, "Cleo Marsh"}},
		{"bad_travellers", two, []string{ann, "   "}},
		{"bad_travellers", two, []string{ann, ann}},
		{"bad_travellers", two, []string{ann, "  ANN berg "}},
		{"bad_travellers", room, []string{ann, ben, "Cleo Marsh"}},
		{"bad_travellers", room, []string{"\t"}},
		{"bad_travellers", room, []string{ben, " ben holt"}},
		{"malformed", room, []string{}},
		{"malformed", two, []string{ann, ""}},
		{"malformed", two, []string{ann, strings.Repeat("é", 101)}},
	} {
		t.Run(fmt.Sprint(one.travellers), func(t *testing.T) {
			a.mustRefuse(one.code, http.MethodPost, "/bookings", a.order(one.offer, "card", one.travellers...))
		})
	}
	a.book(two, "card", "É", strings.Repeat("é", 100))
	a.book(room, "card", ann)
	a.book(room, "card", ann, ben)
}

func TestRule21WhatIsChargedAndWhen(t *testing.T) {
	a := start(t)
	flights := a.oneWay("flex", "SL 1", "2027-04-07", 1)
	free := a.pick(a.rooms("2027-04-07", "2027-04-09", 2), "free_cancel", "mar", "double")
	prepaid := a.pick(a.rooms("2027-04-07", "2027-04-09", 2), "prepaid", "mar", "double")
	a.mustRefuse("bad_payment", http.MethodPost, "/bookings", a.order(flights, "at_hotel", ann))
	a.mustRefuse("bad_payment", http.MethodPost, "/bookings", a.order(prepaid, "at_hotel", ann))
	a.mustRefuse("malformed", http.MethodPost, "/bookings", a.order(free, "cash", ann))
	for _, one := range []struct {
		offer            Object
		payment          string
		status, recorded any
		charged          []string
		paid, due        int
	}{
		{flights, "card", "confirmed", "card", []string{"charge 20000 booking"}, 20000, 0},
		{prepaid, "card", "confirmed", "card", []string{"charge 27200 booking"}, 27200, 0},
		{free, "at_hotel", "confirmed", "at_hotel", []string{}, 0, 32000},
		{free, "hold", "held", nil, []string{}, 0, 0},
	} {
		booking := a.book(one.offer, one.payment, ann)
		got := []any{booking["status"], booking["payment"], paid(booking), booking["paid_cents"], booking["due_at_hotel_cents"]}
		same(t, one.payment, got, []any{one.status, one.recorded, one.charged, one.paid, one.due})
	}
}

func TestRule24AHoldLastsADayOrUntilItCloses(t *testing.T) {
	a := start(t)
	for _, one := range []struct {
		what  string
		offer Object
		until string
	}{
		{"a day", a.oneWay("light", "SL 1", "2027-04-07", 1), "2027-03-23T08:00:00Z"},
		{"the flight closes sooner", a.oneWay("light", "SL 1", "2027-03-23", 1), "2027-03-23T07:00:00Z"},
		{"the flight out decides", a.roundTrip("light", "SL 3", "2027-03-22", "SL 2", "2027-03-25", 1), "2027-03-22T15:00:00Z"},
		{"the stay closes sooner", a.pick(a.rooms("2027-03-22", "2027-03-23", 2), "prepaid", "sol", "double"), "2027-03-22T18:00:00Z"},
		{"the stay closes later", a.pick(a.rooms("2027-03-23", "2027-03-24", 2), "prepaid", "sol", "double"), "2027-03-23T08:00:00Z"},
	} {
		same(t, one.what, a.book(one.offer, "hold", ann)["held_until_utc"], one.until)
	}
}

func TestRule25AHoldIsPaidAtItsOwnPrice(t *testing.T) {
	a := start(t)
	a.book(a.oneWay("standard", "SL 1", "2027-04-07", 2), "hold", ann, ben)
	a.book(a.pick(a.rooms("2027-04-07", "2027-04-09", 2), "free_cancel", "sol", "double"), "hold", ann)
	a.book(a.pick(a.rooms("2027-04-07", "2027-04-09", 2), "prepaid", "sol", "double"), "hold", ann)
	a.forward("2027-03-23T07:59:59Z")
	a.mustRefuse("bad_payment", http.MethodPost, "/bookings/SKY-10001/confirm", Object{"payment": "at_hotel"})
	a.mustRefuse("bad_payment", http.MethodPost, "/bookings/SKY-10003/confirm", Object{"payment": "at_hotel"})
	a.mustRefuse("malformed", http.MethodPost, "/bookings/SKY-10001/confirm", Object{"payment": "hold"})
	for _, one := range []struct {
		id, payment string
		paid, due   int
	}{{"SKY-10001", "card", 24000, 0}, {"SKY-10002", "at_hotel", 0, 24000}, {"SKY-10003", "card", 20400, 0}} {
		booking := a.good(http.MethodPost, "/bookings/"+one.id+"/confirm", Object{"payment": one.payment})
		same(t, one.id, []any{booking["status"], booking["payment"], booking["paid_cents"], booking["due_at_hotel_cents"], whats(booking)},
			[]any{"confirmed", one.payment, one.paid, one.due, []string{"held", "confirmed"}})
		a.mustRefuse("not_held", http.MethodPost, "/bookings/"+one.id+"/confirm", Object{"payment": "card"})
	}
	a.forward("2027-03-25T08:00:00Z")
	same(t, "a paid hold does not end", a.get("SKY-10001")["status"], "confirmed")
}

func TestRule26AHoldEndsAtItsSecond(t *testing.T) {
	a := start(t)
	a.book(a.oneWay("flex", "SL 1", "2027-04-07", 1), "hold", ann)
	a.forward("2027-03-23T08:00:00Z")
	ended := a.get("SKY-10001")
	same(t, "the ended hold", []any{ended["status"], ended["payment"], ended["payments"], ended["if_cancelled_now"], ended["held_until_utc"]},
		[]any{"expired", nil, []any{}, nil, "2027-03-23T08:00:00Z"})
	a.mustRefuse("hold_expired", http.MethodPost, "/bookings/SKY-10001/confirm", Object{"payment": "card"})
	a.mustRefuse("hold_expired", http.MethodPost, "/bookings/SKY-10001/cancel", nil)
	a.mustRefuse("hold_expired", http.MethodPost, "/change-searches", moving("SKY-10001", "out", "2027-04-08"))
	a.mustRefuse("hold_expired", http.MethodPost, "/bookings/SKY-10001/change", Object{"offer_id": "offer_9_9", "request_id": "x"})
}

// The clock jumps over the end, and the history still has the moment itself.
func TestRule26TheHistoryHasTheMomentTheHoldEnded(t *testing.T) {
	a := start(t)
	a.book(a.oneWay("flex", "SL 1", "2027-04-07", 1), "hold", ann)
	a.forward("2027-03-29T12:34:56Z")
	same(t, "history", a.get("SKY-10001")["history"], []Object{
		{"at": "2027-03-22T08:00:00Z", "what": "held", "about": ""}, {"at": "2027-03-23T08:00:00Z", "what": "expired", "about": ""},
	})
}

func TestRule27CancellingAHoldIsFreeAndItCannotBeChanged(t *testing.T) {
	a := start(t)
	a.book(a.oneWay("light", "SL 1", "2027-04-07", 1), "hold", ann)
	// Its free time was yesterday.
	a.book(a.pick(a.rooms("2027-03-23", "2027-03-24", 2), "free_cancel", "sol", "double"), "hold", ann)
	a.book(a.pick(a.rooms("2027-04-07", "2027-04-09", 2), "prepaid", "sol", "double"), "hold", ann)
	a.mustRefuse("not_confirmed", http.MethodPost, "/change-searches", moving("SKY-10001", "out", "2027-04-08"))
	a.mustRefuse("not_confirmed", http.MethodPost, "/change-searches", staying("SKY-10002", "2027-04-08", "2027-04-09"))
	a.mustRefuse("not_confirmed", http.MethodPost, "/bookings/SKY-10001/change", Object{"offer_id": "offer_9_9", "request_id": "x"})
	for _, id := range []string{"SKY-10001", "SKY-10002", "SKY-10003"} {
		same(t, "cost", cost(t, a.get(id)["if_cancelled_now"]), 0)
		gone := a.cancel(id)
		same(t, id, []any{gone["status"], gone["payments"], gone["payment"], whats(gone)}, []any{"cancelled", []any{}, nil, []string{"held", "cancelled"}})
		a.mustRefuse("already_cancelled", http.MethodPost, "/bookings/"+id+"/cancel", nil)
		a.mustRefuse("already_cancelled", http.MethodPost, "/bookings/"+id+"/confirm", Object{"payment": "card"})
	}
	a.forward("2027-03-25T08:00:00Z")
	same(t, "a cancelled hold does not end again", whats(a.get("SKY-10001")), []string{"held", "cancelled"})
}

func TestBookingNumbersGoOnAfterARefusal(t *testing.T) {
	a := start(t)
	offer := a.oneWay("light", "SL 1", "2027-04-07", 1)
	a.book(offer, "card", ann)
	a.mustRefuse("bad_payment", http.MethodPost, "/bookings", a.order(offer, "at_hotel", ann))
	next := a.book(offer, "card", ann)
	same(t, "ids", []any{next["id"], dig(t, next, "payments", 0, "id")}, []any{"SKY-10002", "pay_2"})
}

// Two people ask to change to, and five to book, the same last seat and room.
func TestTheLastSeatAndRoomAreSoldOnce(t *testing.T) {
	a := start(t)
	requests := []*http.Request{}
	for at := range 2 {
		id := a.book(a.oneWay("light", "SL 3", "2027-04-07", 1), "card", names(2)[at])["id"]
		requests = append(requests, a.signed(http.MethodPost, fmt.Sprintf("/bookings/%v/change", id), a.changeTo(a.newFlight(id, "out", "SL 1", "2027-04-07"))))
	}
	offer := a.oneWay("flex", "SL 1", "2027-04-07", 1)
	a.happen("seats_sold", Object{"flight": "SL 1", "day": "2027-04-07", "seats": 2})
	for _, name := range names(5) {
		requests = append(requests, a.signed(http.MethodPost, "/bookings", a.order(offer, "hold", name)))
	}
	got := a.together(requests)
	same(t, "refused", got[http.StatusConflict], 6)

	single := a.pick(a.rooms("2027-04-07", "2027-04-09", 1), "free_cancel", "sol", "single")
	later := a.pick(a.rooms("2027-04-08", "2027-04-10", 1), "prepaid", "sol", "single")
	requests = nil
	for _, name := range names(8) {
		requests = append(requests, a.signed(http.MethodPost, "/bookings", a.order(single, "hold", name)), a.signed(http.MethodPost, "/bookings", a.order(later, "card", name)))
	}
	same(t, "one night shared by all", a.together(requests), map[int]int{http.StatusCreated: 1, http.StatusConflict: 15})
}

func TestCancellingManyTimesAtOnceRefundsOnce(t *testing.T) {
	a := start(t)
	a.book(a.oneWay("flex", "SL 1", "2027-04-07", 1), "card", ann)
	a.book(a.oneWay("flex", "SL 1", "2027-04-07", 1), "hold", ben)
	cancels, confirms := []*http.Request{}, []*http.Request{}
	for range 10 {
		cancels = append(cancels, a.signed(http.MethodPost, "/bookings/SKY-10001/cancel", nil))
		confirms = append(confirms, a.signed(http.MethodPost, "/bookings/SKY-10002/confirm", Object{"payment": "card"}))
	}
	once := map[int]int{http.StatusOK: 1, http.StatusConflict: 9}
	same(t, "cancelled", a.together(cancels), once)
	same(t, "confirmed", a.together(confirms), once)
	same(t, "payments", [][]string{paid(a.get("SKY-10001")), paid(a.get("SKY-10002"))},
		[][]string{{"charge 20000 booking", "refund 20000 cancellation"}, {"charge 20000 booking"}})
}
