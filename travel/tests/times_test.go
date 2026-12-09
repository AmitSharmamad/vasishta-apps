package tests

import (
	"net/http"
	"testing"
)

// A flight closes 60 minutes before it leaves: SL 1 leaves at 07:00Z on 7 April.
func TestRule01And03AFlightClosesAtItsSecond(t *testing.T) {
	a := start(t)
	a.forward("2027-04-07T05:59:59Z")
	offer := a.oneWay("light", "SL 1", "2027-04-07", 1)
	booked := a.book(offer, "card", ann)
	a.forward("2027-04-07T06:00:00Z")
	a.mustRefuse("closed", http.MethodPost, "/bookings", a.order(offer, "card", ben))
	same(t, "still offered", numbers(a.flights("BER", "LIS", "2027-04-07", "", 1)), []string{"SL 3", "SL 3", "SL 3"})
	a.mustRefuse("closed", http.MethodPost, "/change-searches", moving(booked["id"], "out", "2027-04-08"))
	a.mustRefuse("closed", http.MethodPost, "/bookings/SKY-10001/cancel", nil)
	same(t, "if cancelled now", a.get(booked["id"])["if_cancelled_now"], nil)
}

func TestRule03ADelayedFlightIsOpenAgainUntilItsNewTime(t *testing.T) {
	a := start(t)
	a.forward("2027-04-07T06:15:00Z")
	a.happen("flight_delayed", Object{"flight": "SL 1", "day": "2027-04-07", "minutes": 30})
	a.forward("2027-04-07T06:29:59Z")
	offer := a.oneWay("flex", "SL 1", "2027-04-07", 1)
	a.book(offer, "card", ann)
	a.forward("2027-04-07T06:30:00Z")
	a.mustRefuse("closed", http.MethodPost, "/bookings", a.order(offer, "card", ben))
}

func TestRule03ACancelledFlightCannotBeBooked(t *testing.T) {
	a := start(t)
	offer := a.oneWay("light", "SL 1", "2027-04-07", 1)
	a.happen("flight_cancelled", Object{"flight": "SL 1", "day": "2027-04-07"})
	a.mustRefuse("closed", http.MethodPost, "/bookings", a.order(offer, "card", ann))
	same(t, "still offered", numbers(a.flights("BER", "LIS", "2027-04-07", "", 1)), []string{"SL 3", "SL 3", "SL 3"})
}

// The clocks change in Europe on 28 March, and between the two ends of a flight in that night.
func TestRule02DepartureIsLocalAndArrivalFollows(t *testing.T) {
	a := start(t)
	night := flight("SL 5", "BER", "LIS", "23:30", 220, 4000)
	a.reset(Object{"flights": append(small()["flights"].([]Object), night)})
	for _, one := range []struct{ number, day, departs, departsUTC, arrives, arrivesUTC string }{
		{"SL 1", "2027-03-27", "2027-03-27T09:00:00", "2027-03-27T08:00:00Z", "2027-03-27T11:40:00", "2027-03-27T11:40:00Z"},
		{"SL 1", "2027-03-28", "2027-03-28T09:00:00", "2027-03-28T07:00:00Z", "2027-03-28T11:40:00", "2027-03-28T10:40:00Z"},
		{"SL 5", "2027-03-27", "2027-03-27T23:30:00", "2027-03-27T22:30:00Z", "2027-03-28T03:10:00", "2027-03-28T02:10:00Z"},
		{"SL 21", "2027-03-27", "2027-03-27T11:00:00", "2027-03-27T10:00:00Z", "2027-03-27T15:00:00", "2027-03-27T19:00:00Z"},
		{"SL 21", "2027-03-28", "2027-03-28T11:00:00", "2027-03-28T09:00:00Z", "2027-03-28T14:00:00", "2027-03-28T18:00:00Z"},
		{"SL 22", "2027-03-27", "2027-03-27T18:00:00", "2027-03-27T22:00:00Z", "2027-03-28T08:00:00", "2027-03-28T06:00:00Z"},
	} {
		leg := dig(t, a.oneWay("light", one.number, one.day, 1), "flights", 0)
		got := []any{dig(t, leg, "departs"), dig(t, leg, "departs_utc"), dig(t, leg, "arrives"), dig(t, leg, "arrives_utc")}
		same(t, one.number+" on "+one.day, got, []string{one.departs, one.departsUTC, one.arrives, one.arrivesUTC})
	}
}

func TestADelayMovesTheTimesButNotTheDay(t *testing.T) {
	a := start(t)
	a.book(a.oneWay("light", "SL 3", "2027-04-07", 1), "card", ann)
	a.happen("flight_delayed", Object{"flight": "SL 3", "day": "2027-04-07", "minutes": 1440})
	leg := dig(t, a.get("SKY-10001"), "flights", 0)
	got := []any{dig(t, leg, "day"), dig(t, leg, "departs"), dig(t, leg, "arrives_utc"), dig(t, leg, "delay_minutes"), dig(t, leg, "status")}
	same(t, "a day late", got, []any{"2027-04-07", "2027-04-08T17:00:00", "2027-04-08T18:40:00Z", 1440, "delayed"})
}

// 18:00 on the first day in Lisbon is 17:00Z in April.
func TestRule01And04AStayClosesAtItsSecond(t *testing.T) {
	a := start(t)
	a.forward("2027-04-07T16:59:59Z")
	offer := a.pick(a.rooms("2027-04-07", "2027-04-08", 2), "free_cancel", "sol", "double")
	a.book(offer, "card", ann)
	a.forward("2027-04-07T17:00:00Z")
	a.mustRefuse("closed", http.MethodPost, "/bookings", a.order(offer, "card", ben))
	same(t, "rooms offered", len(a.rooms("2027-04-07", "2027-04-08", 2)), 0)
	a.mustRefuse("closed", http.MethodPost, "/bookings/SKY-10001/cancel", nil)
	a.mustRefuse("closed", http.MethodPost, "/change-searches", staying("SKY-10001", "2027-04-08", "2027-04-09"))
	same(t, "if cancelled now", a.get("SKY-10001")["if_cancelled_now"], nil)
}

// Midnight in Berlin is 23:00Z in March, in Lisbon 00:00Z and in New York 04:00Z.
func TestRule05TodayIsTheDayInTheCity(t *testing.T) {
	trip := func(from, to, day string) Object { return Object{"from": from, "to": to, "day": day, "passengers": 1} }
	stay := Object{"city": "Lisbon", "check_in": "2027-03-22", "check_out": "2027-03-23", "guests": 1}
	for _, one := range []struct {
		midnight, path string
		asked          Object
	}{
		{"2027-03-22T23:00:00Z", "/flight-searches", trip("BER", "JFK", "2027-03-22")},
		{"2027-03-23T00:00:00Z", "/hotel-searches", stay},
		{"2027-03-23T04:00:00Z", "/flight-searches", trip("JFK", "BER", "2027-03-22")},
	} {
		a := start(t)
		a.forward(secondBefore(t, one.midnight))
		same(t, "offers late in the evening", len(a.offers(one.path, one.asked)), 0)
		a.forward(one.midnight)
		a.mustRefuse("bad_day", http.MethodPost, one.path, one.asked)
	}
}

// The flight home leaves from New York, so its today is New York's.
func TestRule05TodayOfAChangeIsWhereThatFlightLeaves(t *testing.T) {
	a := start(t)
	a.book(a.roundTrip("flex", "SL 21", "2027-04-07", "SL 22", "2027-04-09", 1), "card", ann)
	a.forward("2027-03-23T03:59:59Z")
	a.mustRefuse("bad_day", http.MethodPost, "/change-searches", moving("SKY-10001", "out", "2027-03-22"))
	same(t, "offers", len(a.offers("/change-searches", moving("SKY-10001", "home", "2027-03-22"))), 0)
	a.forward("2027-03-23T04:00:00Z")
	a.mustRefuse("bad_day", http.MethodPost, "/change-searches", moving("SKY-10001", "home", "2027-03-22"))
}
