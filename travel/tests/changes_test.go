package tests

import (
	"fmt"
	"net/http"
	"testing"
)

// cheap starts with two more flights: SL 5 is 4000 and SL 7 is 8000 in standard, where SL 1 is 12000.
func cheap(t testing.TB) *App {
	t.Helper()
	a := start(t)
	a.reset(Object{"flights": append(small()["flights"].([]Object),
		flight("SL 5", "BER", "LIS", "12:00", 220, 2000), flight("SL 7", "BER", "LIS", "13:00", 220, 6000))})
	return a
}

func TestRule28AChangeSearchForAFlight(t *testing.T) {
	a := start(t)
	a.book(a.oneWay("standard", "SL 11", "2027-04-07", 2), "card", ann, ben)
	a.mustRefuse("wrong_kind", http.MethodPost, "/change-searches", moving("SKY-10001", "home", "2027-04-08"))
	a.mustRefuse("bad_day", http.MethodPost, "/change-searches", moving("SKY-10001", "out", "2027-03-21"))
	a.mustRefuse("bad_day", http.MethodPost, "/change-searches", moving("SKY-10001", "out", "2027-04-31"))
	found := a.offers("/change-searches", moving("SKY-10001", "out", "2027-04-07"))
	same(t, "another airport of the city, without its own flight", numbers(found), []string{"SL 13"})
	same(t, "fare and people", []any{found[0]["fare"], found[0]["passengers"]}, []any{"standard", 2})
	same(t, "another day", numbers(a.offers("/change-searches", moving("SKY-10001", "out", "2027-04-08"))), []string{"SL 13", "SL 11"})
	a.happen("seats_sold", Object{"flight": "SL 13", "day": "2027-04-08", "seats": 2})
	a.happen("flight_cancelled", Object{"flight": "SL 11", "day": "2027-04-08"})
	same(t, "one seat for two, and one cancelled", a.offers("/change-searches", moving("SKY-10001", "out", "2027-04-08")), []Object{})
	same(t, "today, where both close at this second", len(a.offers("/change-searches", moving("SKY-10001", "out", "2027-03-22"))), 0)
}

func TestRule28TheFieldsFitTheBooking(t *testing.T) {
	a := start(t)
	a.book(a.oneWay("flex", "SL 1", "2027-04-07", 1), "card", ann)
	a.book(a.pick(a.rooms("2027-04-07", "2027-04-09", 2), "prepaid", "sol", "double"), "card", ann)
	for _, body := range []Object{
		staying("SKY-10001", "2027-04-08", "2027-04-09"), {"booking_id": "SKY-10001"}, {"booking_id": "SKY-10001", "direction": "out"},
		{"booking_id": "SKY-10001", "day": "2027-04-08"},
		{"booking_id": "SKY-10001", "direction": "out", "day": "2027-04-08", "check_in": "2027-04-08"},
		moving("SKY-10002", "out", "2027-04-08"), {"booking_id": "SKY-10002", "check_in": "2027-04-08"}, {"booking_id": "SKY-10002"},
	} {
		t.Run(fmt.Sprint(body), func(*testing.T) { a.mustRefuse("wrong_kind", http.MethodPost, "/change-searches", body) })
	}
	a.mustRefuse("malformed", http.MethodPost, "/change-searches", moving("SKY-10001", "back", "2027-04-08"))
	a.mustRefuse("not_found", http.MethodPost, "/change-searches", moving("SKY-10009", "out", "2027-04-08"))
}

// Home is SL 2 on 7 April at 13:00Z. SL 1 arrives before it that day and SL 3 after it.
func TestRule29AChangeKeepsTheTripInOrder(t *testing.T) {
	a := start(t)
	a.book(a.roundTrip("light", "SL 1", "2027-04-06", "SL 2", "2027-04-07", 1), "card", ann)
	out := func(day string) []string {
		return numbers(a.offers("/change-searches", moving("SKY-10001", "out", day)))
	}
	same(t, "out the same day", out("2027-04-07"), []string{"SL 1"})
	same(t, "out the day after", out("2027-04-08"), []string{})
	same(t, "home before out", len(a.offers("/change-searches", moving("SKY-10001", "home", "2027-04-05"))), 0)
	same(t, "home on the day out", len(a.offers("/change-searches", moving("SKY-10001", "home", "2027-04-06"))), 2)
	a.happen("flight_delayed", Object{"flight": "SL 2", "day": "2027-04-07", "minutes": 341})
	same(t, "home is late enough", out("2027-04-07"), []string{"SL 3", "SL 1"})
	a.happen("flight_cancelled", Object{"flight": "SL 2", "day": "2027-04-07"})
	same(t, "home is cancelled", len(out("2027-04-20")), 2)
}

func TestRule30TwoChangesAreTwoFees(t *testing.T) {
	a := start(t)
	a.book(a.roundTrip("light", "SL 1", "2027-04-07", "SL 2", "2027-04-09", 2), "card", ann, ben)
	a.change("SKY-10001", a.newFlight("SKY-10001", "out", "SL 1", "2027-04-08"))
	moved := a.change("SKY-10001", a.newFlight("SKY-10001", "home", "SL 2", "2027-04-10"))
	same(t, "payments", paid(moved), []string{"charge 38000 booking", "charge 15000 change", "charge 15000 change"})
	same(t, "total without fees", moved["total_cents"], 38000)
	same(t, "history", []any{dig(t, moved, "history", 1, "about"), dig(t, moved, "history", 2, "about")},
		[]string{"SL 1 on 2027-04-07 to SL 1 on 2027-04-08", "SL 2 on 2027-04-09 to SL 2 on 2027-04-10"})
}

// From SL 1, for two people. Worked out from the table of fares and rule 31.
func TestRule31And32And42WhatAChangeCosts(t *testing.T) {
	for _, one := range []struct {
		fare, from, to string
		each, price    int
	}{
		{"light", "SL 1", "SL 5", 7500, 2000},
		{"light", "SL 5", "SL 1", 7500 + 8000, 10000},
		{"standard", "SL 1", "SL 3", 4000 - 2000, 10000},
		{"standard", "SL 1", "SL 7", 0, 8000},
		{"standard", "SL 1", "SL 5", 4000 - 8000, 4000},
		{"standard", "SL 5", "SL 1", 4000 + 8000, 12000},
		{"flex", "SL 1", "SL 5", -8000, 12000},
		{"flex", "SL 5", "SL 1", 8000, 20000},
	} {
		t.Run(fmt.Sprint(one.fare, " ", one.from, " to ", one.to), func(t *testing.T) {
			a := cheap(t)
			before := a.book(a.oneWay(one.fare, one.from, "2027-04-07", 2), "card", ann, ben)
			offer := a.newFlight("SKY-10001", "out", one.to, "2027-04-09")
			same(t, "offered", cost(t, offer["change"]), 2*one.each)
			after := a.change("SKY-10001", offer)
			same(t, "paid", after["paid_cents"].(float64)-before["paid_cents"].(float64), 2*one.each)
			payments := paid(before)
			if one.each > 0 {
				payments = append(payments, fmt.Sprintf("charge %d change", 2*one.each))
			} else if one.each < 0 {
				payments = append(payments, fmt.Sprintf("refund %d change", -2*one.each))
			}
			same(t, "payments", paid(after), payments)
			same(t, "price", []any{dig(t, after, "flights", 0, "cents_per_person"), after["total_cents"]}, []int{one.price, 2 * one.price})
		})
	}
}

// Light went down to 2000 with nothing back. Going up again costs the whole way.
func TestRule32TheNextChangeStartsFromTheNewPrice(t *testing.T) {
	a := cheap(t)
	a.book(a.oneWay("light", "SL 1", "2027-04-07", 1), "card", ann)
	a.change("SKY-10001", a.newFlight("SKY-10001", "out", "SL 5", "2027-04-07"))
	last := a.change("SKY-10001", a.newFlight("SKY-10001", "out", "SL 1", "2027-04-07"))
	same(t, "payments", paid(last), []string{"charge 10000 booking", "charge 7500 change", "charge 15500 change"})
}

func TestRule32FeesNeverComeBack(t *testing.T) {
	a := start(t)
	a.book(a.oneWay("standard", "SL 1", "2027-04-07", 1), "card", ann)
	a.change("SKY-10001", a.newFlight("SKY-10001", "out", "SL 1", "2027-04-08"))
	same(t, "payments", paid(a.cancel("SKY-10001")), []string{"charge 12000 booking", "charge 4000 change", "refund 6000 cancellation"})
}

// SL 1 closes at 06:00Z on 7 April. The flight home can still be changed.
func TestRule33AClosedFlightCannotBeChanged(t *testing.T) {
	a := start(t)
	a.book(a.roundTrip("flex", "SL 1", "2027-04-07", "SL 2", "2027-04-09", 1), "card", ann)
	a.forward("2027-04-07T05:59:59Z")
	body := a.changeTo(a.newFlight("SKY-10001", "out", "SL 3", "2027-04-07"))
	a.forward("2027-04-07T06:00:00Z")
	a.mustRefuse("closed", http.MethodPost, "/bookings/SKY-10001/change", body)
	a.mustRefuse("closed", http.MethodPost, "/change-searches", moving("SKY-10001", "out", "2027-04-01"))
	a.forward("2027-04-08T08:00:00Z")
	a.mustRefuse("closed", http.MethodPost, "/change-searches", moving("SKY-10001", "out", "2027-04-09"))
	a.change("SKY-10001", a.newFlight("SKY-10001", "home", "SL 4", "2027-04-08"))
}

func TestTheNewFlightCanCloseSellOutOrBeCancelled(t *testing.T) {
	a := start(t)
	a.book(a.oneWay("flex", "SL 3", "2027-04-07", 2), "card", ann, ben)
	a.forward("2027-04-07T05:50:00Z")
	closing, full, cancelled := a.newFlight("SKY-10001", "out", "SL 1", "2027-04-07"), a.newFlight("SKY-10001", "out", "SL 1", "2027-04-08"), a.newFlight("SKY-10001", "out", "SL 1", "2027-04-09")
	a.forward("2027-04-07T06:00:00Z")
	a.happen("seats_sold", Object{"flight": "SL 1", "day": "2027-04-08", "seats": 2})
	a.happen("flight_cancelled", Object{"flight": "SL 1", "day": "2027-04-09"})
	a.mustRefuse("closed", http.MethodPost, "/bookings/SKY-10001/change", a.changeTo(closing))
	a.mustRefuse("closed", http.MethodPost, "/bookings/SKY-10001/change", a.changeTo(cancelled))
	same(t, "left", a.mustRefuse("sold_out", http.MethodPost, "/bookings/SKY-10001/change", a.changeTo(full))["left"], 1)
}

func TestAChangeFreesTheOldSeats(t *testing.T) {
	a := start(t)
	a.book(a.oneWay("flex", "SL 1", "2027-04-07", 3), "card", names(3)...)
	a.change("SKY-10001", a.newFlight("SKY-10001", "out", "SL 3", "2027-04-07"))
	found := a.flights("BER", "LIS", "2027-04-07", "", 1)
	same(t, "offered", numbers(found), []string{"SL 1", "SL 1", "SL 1"})
	same(t, "left", found[0]["left"], 3)
}

func TestRule34AChangeSearchForAStay(t *testing.T) {
	a := start(t)
	twoRooms := a.offers("/hotel-searches", Object{"city": "Lisbon", "check_in": "2027-04-07", "check_out": "2027-04-09", "guests": 3, "rooms": 2})
	a.book(a.pick(twoRooms, "free_cancel", "sol", "double"), "card", ann)
	for _, days := range [][2]string{
		{"2027-04-07", "2027-04-09"}, {"2027-04-07", "2027-04-07"}, {"2027-04-08", "2027-04-07"}, {"2027-03-21", "2027-04-07"},
		{"2027-04-07", "2027-05-06"}, {"2027-04-31", "2027-05-06"},
	} {
		a.mustRefuse("bad_day", http.MethodPost, "/change-searches", staying("SKY-10001", days[0], days[1]))
	}
	same(t, "28 nights", len(a.offers("/change-searches", staying("SKY-10001", "2027-04-07", "2027-05-05"))), 1)
	found := a.offers("/change-searches", staying("SKY-10001", "2027-04-08", "2027-04-11"))
	same(t, "offers", len(found), 1)
	stay := found[0]["stay"]
	same(t, "the same but for the days", []any{found[0]["fare"], dig(t, stay, "hotel", "id"), dig(t, stay, "room"), dig(t, stay, "rooms"), dig(t, stay, "guests")},
		[]any{"free_cancel", "sol", "double", 2, 3})
	a.happen("hotel_full", Object{"hotel": "sol", "check_in": "2027-04-10", "check_out": "2027-04-11"})
	same(t, "full on the last night", a.offers("/change-searches", staying("SKY-10001", "2027-04-08", "2027-04-11")), []Object{})
	same(t, "out on that day", len(a.offers("/change-searches", staying("SKY-10001", "2027-04-08", "2027-04-10"))), 1)
}

// Two rooms at 120, and 8 April is 10 percent more. Free until 17:00Z on 5 April.
func TestRule35WhatMovingAStayCosts(t *testing.T) {
	const before, free, over = 2 * (12000 + 13200), "2027-04-05T16:59:59Z", "2027-04-05T17:00:00Z"
	for _, one := range []struct {
		payment, at, checkIn, checkOut string
		payments                       []string
		due                            int
	}{
		{"card", free, "2027-04-07", "2027-04-10", []string{"charge 50400 booking", "charge 24000 change"}, 0},
		{"card", free, "2027-04-08", "2027-04-09", []string{"charge 50400 booking", "refund 24000 change"}, 0},
		{"card", over, "2027-04-07", "2027-04-10", []string{"charge 50400 booking", "charge 48000 change"}, 0},
		{"card", over, "2027-04-08", "2027-04-09", []string{"charge 50400 booking"}, 0},
		{"card", over, "2027-04-09", "2027-04-10", []string{"charge 50400 booking", "refund 2400 change"}, 0},
		{"at_hotel", free, "2027-04-07", "2027-04-10", []string{}, before + 24000},
		{"at_hotel", free, "2027-04-09", "2027-04-10", []string{}, 24000},
		{"at_hotel", over, "2027-04-07", "2027-04-10", []string{"charge 24000 change"}, before + 24000},
		{"at_hotel", over, "2027-04-09", "2027-04-10", []string{"charge 24000 change"}, 24000},
	} {
		t.Run(fmt.Sprint(one.payment, one.at, one.checkIn, one.checkOut), func(t *testing.T) {
			a := start(t)
			a.reset(Object{"busy_days": Object{"2027-04-08": 10}})
			rooms := a.offers("/hotel-searches", Object{"city": "Lisbon", "check_in": "2027-04-07", "check_out": "2027-04-09", "guests": 2, "rooms": 2})
			a.book(a.pick(rooms, "free_cancel", "sol", "double"), one.payment, ann)
			a.forward(one.at)
			moved := a.change("SKY-10001", a.offers("/change-searches", staying("SKY-10001", one.checkIn, one.checkOut))[0])
			same(t, "payments", paid(moved), one.payments)
			same(t, "due", moved["due_at_hotel_cents"], one.due)
			same(t, "about", dig(t, moved, "history", 1, "about"), "2027-04-07 to 2027-04-09 became "+one.checkIn+" to "+one.checkOut)
		})
	}
}

// The fee of the old stay is paid, and the new stay has a free time of its own.
func TestRule35TheNewStayHasItsOwnFreeTime(t *testing.T) {
	a := start(t)
	a.book(a.pick(a.rooms("2027-04-07", "2027-04-09", 2), "free_cancel", "sol", "double"), "card", ann)
	a.forward("2027-04-06T08:00:00Z")
	moved := a.change("SKY-10001", a.offers("/change-searches", staying("SKY-10001", "2027-04-10", "2027-04-12"))[0])
	same(t, "free until", dig(t, moved, "stay", "free_to_cancel_until"), "2027-04-08T18:00:00")
	same(t, "payments", paid(a.cancel("SKY-10001")), []string{"charge 24000 booking", "charge 12000 change", "refund 24000 cancellation"})
}

func TestRule36APrepaidOrClosedStayCannotBeChanged(t *testing.T) {
	a := start(t)
	a.book(a.pick(a.rooms("2027-04-07", "2027-04-09", 2), "prepaid", "sol", "double"), "card", ann)
	a.book(a.pick(a.rooms("2027-04-07", "2027-04-09", 2), "free_cancel", "sol", "double"), "card", ann)
	a.mustRefuse("not_changeable", http.MethodPost, "/change-searches", staying("SKY-10001", "2027-04-08", "2027-04-10"))
	a.forward("2027-04-07T16:59:59Z")
	body := a.changeTo(a.offers("/change-searches", staying("SKY-10002", "2027-04-07", "2027-04-10"))[0])
	a.forward("2027-04-07T17:00:00Z")
	a.mustRefuse("closed", http.MethodPost, "/bookings/SKY-10002/change", body)
	a.mustRefuse("closed", http.MethodPost, "/change-searches", staying("SKY-10002", "2027-04-01", "2027-04-10"))
	a.mustRefuse("not_changeable", http.MethodPost, "/change-searches", staying("SKY-10001", "2027-04-01", "2027-04-10"))
}

// The search said free. The free time ended before the change was made.
func TestRule37TheFeeIsThatOfTheMomentOfTheChange(t *testing.T) {
	a := start(t)
	a.book(a.pick(a.rooms("2027-04-07", "2027-04-09", 2), "free_cancel", "sol", "double"), "card", ann)
	a.forward("2027-04-05T16:50:00Z")
	offer := a.offers("/change-searches", staying("SKY-10001", "2027-04-07", "2027-04-10"))[0]
	same(t, "offered", cost(t, offer["change"]), 12000)
	a.forward("2027-04-05T17:00:00Z")
	same(t, "payments", paid(a.change("SKY-10001", offer)), []string{"charge 24000 booking", "charge 24000 change"})
}

// The search had a fee. The airline then delayed the old flight by three hours.
func TestRule37ADelayAfterTheSearchMakesTheChangeFree(t *testing.T) {
	a := start(t)
	a.book(a.oneWay("light", "SL 3", "2027-04-07", 1), "card", ann)
	offer := a.newFlight("SKY-10001", "out", "SL 1", "2027-04-08")
	same(t, "offered", cost(t, offer["change"]), 9500)
	a.happen("flight_delayed", Object{"flight": "SL 3", "day": "2027-04-07", "minutes": 180})
	moved := a.change("SKY-10001", offer)
	same(t, "payments", paid(moved), []string{"charge 8000 booking"})
	same(t, "the old price", moved["total_cents"], 8000)
}

func TestRule38AChangeEndsTheOffersFromBeforeIt(t *testing.T) {
	a := start(t)
	a.book(a.roundTrip("flex", "SL 1", "2027-04-07", "SL 2", "2027-04-09", 1), "card", ann)
	a.book(a.oneWay("flex", "SL 1", "2027-04-07", 1), "card", ben)
	home, out := a.newFlight("SKY-10001", "home", "SL 4", "2027-04-09"), a.newFlight("SKY-10001", "out", "SL 3", "2027-04-07")
	other := a.newFlight("SKY-10002", "out", "SL 3", "2027-04-07")
	a.change("SKY-10001", out)
	a.mustRefuse("offer_expired", http.MethodPost, "/bookings/SKY-10001/change", a.changeTo(home))
	a.mustRefuse("offer_expired", http.MethodPost, "/bookings/SKY-10001/change", a.changeTo(out))
	a.change("SKY-10002", other)
	a.change("SKY-10001", a.newFlight("SKY-10001", "home", "SL 4", "2027-04-09"))
}
