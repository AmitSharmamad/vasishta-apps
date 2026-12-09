package tests

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

func TestRule06AnOfferIsNothingUntilTheSearchIsDone(t *testing.T) {
	a := start(t)
	asked := Object{"from": "BER", "to": "LIS", "day": "2027-04-07", "passengers": 1}
	started := a.call(http.MethodPost, "/flight-searches", asked)
	same(t, "the answer", []any{started.Status, started.Body["id"], started.Body["status"], started.Body["offers"]},
		[]any{202, "search_1", "running", []any{}})
	order := a.order(Object{"id": "offer_1_1"}, "card", ann)
	a.clock.Move(1999 * time.Millisecond)
	same(t, "offers while running", a.good(http.MethodGet, "/searches/search_1", nil)["offers"], []any{})
	if early := a.call(http.MethodPost, "/bookings", order); early.Status < 400 {
		t.Error("an offer of a running search was booked", early.Body)
	}
	same(t, "bookings", a.good(http.MethodGet, "/bookings", nil)["bookings"], []any{})
	a.clock.Move(time.Millisecond)
	a.good(http.MethodPost, "/bookings", order)
}

// The two seconds are of real time: the app's own clock does not bring the offers.
func TestRule06TheAppsOwnClockDoesNotFinishASearch(t *testing.T) {
	a := start(t)
	a.good(http.MethodPost, "/flight-searches", Object{"from": "BER", "to": "LIS", "day": "2027-04-07", "passengers": 1})
	a.forward("2027-03-22T08:10:00Z")
	same(t, "status", a.good(http.MethodGet, "/searches/search_1", nil)["status"], "running")
}

func TestRule07OffersNeverChange(t *testing.T) {
	a := start(t)
	a.flights("BER", "LIS", "2027-04-07", "", 1)
	a.rooms("2027-04-07", "2027-04-08", 1)
	read := func() []Object {
		return []Object{a.good(http.MethodGet, "/searches/search_1", nil), a.good(http.MethodGet, "/searches/search_2", nil)}
	}
	before := read()
	a.happen("seats_sold", Object{"flight": "SL 1", "day": "2027-04-07", "seats": 3})
	a.happen("flight_delayed", Object{"flight": "SL 3", "day": "2027-04-07", "minutes": 30})
	a.happen("hotel_full", Object{"hotel": "sol", "check_in": "2027-04-07", "check_out": "2027-04-08"})
	same(t, "after sales and a delay", read(), before)
	a.happen("flight_cancelled", Object{"flight": "SL 3", "day": "2027-04-07"})
	a.forward("2027-05-07T08:00:00Z")
	same(t, "a month later", read(), before)
	a.restart()
	same(t, "after a restart", read(), before)
}

// A search that runs while something happens shows what was there when it started.
func TestRule07OffersAreWorkedOutAtTheStart(t *testing.T) {
	a := start(t)
	a.good(http.MethodPost, "/flight-searches", Object{"from": "BER", "to": "LIS", "day": "2027-04-07", "passengers": 1})
	a.happen("seats_sold", Object{"flight": "SL 1", "day": "2027-04-07", "seats": 3})
	a.clock.Move(2 * time.Second)
	same(t, "offers", len(a.good(http.MethodGet, "/searches/search_1", nil)["offers"].([]any)), 6)
}

func TestRule08And22OffersRunOutAfterThirtyMinutes(t *testing.T) {
	a := start(t)
	offer := a.oneWay("light", "SL 1", "2027-04-07", 1)
	same(t, "end", a.good(http.MethodGet, "/searches/search_1", nil)["offers_run_out_at"], "2027-03-22T08:30:00Z")
	a.clock.Move(48 * time.Hour)
	a.forward("2027-03-22T08:29:59Z")
	a.book(offer, "card", ann)
	a.forward("2027-03-22T08:30:00Z")
	a.mustRefuse("offer_expired", http.MethodPost, "/bookings", a.order(offer, "card", ann))
	same(t, "offers still read", len(a.good(http.MethodGet, "/searches/search_1", nil)["offers"].([]any)), 6)
}

func TestRule08ChangeOffersRunOutToo(t *testing.T) {
	for _, late := range []bool{false, true} {
		a := start(t)
		a.book(a.oneWay("light", "SL 1", "2027-04-07", 1), "card", ann)
		body := a.changeTo(a.newFlight("SKY-10001", "out", "SL 3", "2027-04-08"))
		if late {
			a.forward("2027-03-22T08:30:00Z")
			a.mustRefuse("offer_expired", http.MethodPost, "/bookings/SKY-10001/change", body)
			continue
		}
		a.forward("2027-03-22T08:29:59Z")
		a.good(http.MethodPost, "/bookings/SKY-10001/change", body)
	}
}

func TestRule09TheFieldsOfAFlightSearch(t *testing.T) {
	a := start(t)
	ask := func(from, to, day string, back any, passengers any) Object {
		return Object{"from": from, "to": to, "day": day, "return_day": back, "passengers": passengers}
	}
	for _, one := range []struct {
		code string
		body Object
	}{
		{"malformed", ask("BER", "LIS", "2027-04-07", nil, 0)},
		{"malformed", ask("BER", "LIS", "2027-04-07", nil, 10)},
		{"malformed", ask("BER", "LIS", "2027-04-07", nil, 1.5)},
		{"malformed", ask("BER", "LIS", "2027-04-07", nil, "1")},
		{"malformed", Object{"from": "BER", "to": "LIS", "day": "2027-04-07"}},
		{"malformed", Object{"from": "BER", "to": "LIS", "passengers": 1}},
		{"bad_place", ask("Atlantis", "LIS", "2027-04-07", nil, 1)},
		{"bad_place", ask("BER", "XXX", "2027-04-07", nil, 1)},
		{"bad_place", ask("LHR", "LGW", "2027-04-07", nil, 1)},
		{"bad_place", ask("London", "lhr", "2027-04-07", nil, 1)},
		{"bad_place", ask("BER", "Atlantis", "2027-02-30", nil, 1)},
		{"bad_day", ask("BER", "LIS", "2027-03-21", nil, 1)},
		{"bad_day", ask("BER", "LIS", "2027-02-30", nil, 1)},
		{"bad_day", ask("BER", "LIS", "2027-04-07", "2027-04-06", 1)},
		{"bad_day", ask("BER", "LIS", "2027-04-07", "2027-04-31", 1)},
	} {
		t.Run(fmt.Sprint(one.code, one.body), func(t *testing.T) { a.mustRefuse(one.code, http.MethodPost, "/flight-searches", one.body) })
	}
	a.good(http.MethodPost, "/flight-searches", ask("BER", "LIS", "2027-03-22", "2027-03-22", 9))
}

func TestRule09ACityIsAllItsAirportsAndCapitalsDoNotMatter(t *testing.T) {
	a := start(t)
	for to, want := range map[string][]string{"LONDON": {"SL 13", "SL 11"}, "lhr": {"SL 11"}, "Lgw": {"SL 13"}} {
		found := []string{}
		for _, one := range a.flights("bErLiN", to, "2027-04-07", "", 1) {
			if one["fare"] == "light" {
				found = append(found, dig(t, one, "flights", 0, "flight").(string))
			}
		}
		same(t, to, found, want)
	}
	same(t, "new york", len(a.flights("ber", "new york", "2027-04-07", "", 1)), 3)
}

// There is no flight from London to Lisbon, and Berlin is not used in between.
func TestRule09And15OnlyDirectFlightsAndNothingFoundIsNoError(t *testing.T) {
	a := start(t)
	same(t, "offers", a.flights("LIS", "JFK", "2027-04-07", "", 1), []Object{})
	same(t, "after the last day", a.flights("BER", "LIS", "2027-07-01", "", 1), []Object{})
	same(t, "on the last day", len(a.flights("BER", "LIS", "2027-06-30", "", 1)), 6)
	done := a.good(http.MethodGet, "/searches/search_1", nil)
	same(t, "status", done["status"], "done")
}

func TestRule10ASeatForEveryPassenger(t *testing.T) {
	a := start(t)
	same(t, "three seats for three", len(a.flights("BER", "LIS", "2027-04-07", "", 3)), 6)
	same(t, "three seats for four", len(a.flights("BER", "LIS", "2027-04-07", "", 4)), 0)
	a.happen("seats_sold", Object{"flight": "SL 1", "day": "2027-04-07", "seats": 1})
	same(t, "SL 1 has two", numbers(a.flights("BER", "LIS", "2027-04-07", "", 3)), []string{"SL 3", "SL 3", "SL 3"})
	same(t, "left", a.oneWay("flex", "SL 1", "2027-04-07", 2)["left"], 2)
	a.happen("seats_sold", Object{"flight": "SL 4", "day": "2027-04-09", "seats": 2})
	for _, one := range a.flights("BER", "LIS", "2027-04-07", "2027-04-09", 2) {
		same(t, "flight home", dig(t, one, "flights", 1, "flight"), "SL 2")
	}
}

// SL 3 arrives at 18:40Z and SL 4 leaves at 20:00Z on the same day: 80 minutes between them.
func TestRule10HomeLeavesAfterOutHasArrived(t *testing.T) {
	a := start(t)
	pairs := func() map[string]bool {
		found := map[string]bool{}
		for _, one := range a.flights("BER", "LIS", "2027-04-07", "2027-04-07", 1) {
			found[fmt.Sprintf("%v %v", dig(t, one, "flights", 0, "flight"), dig(t, one, "flights", 1, "flight"))] = true
		}
		return found
	}
	same(t, "on time", pairs(), map[string]bool{"SL 1 SL 2": true, "SL 1 SL 4": true, "SL 3 SL 4": true})
	a.happen("flight_delayed", Object{"flight": "SL 3", "day": "2027-04-07", "minutes": 79})
	same(t, "a minute to spare", pairs()["SL 3 SL 4"], true)
	a.happen("flight_delayed", Object{"flight": "SL 3", "day": "2027-04-07", "minutes": 80})
	same(t, "at the same moment", pairs()["SL 3 SL 4"], false)
	a.happen("flight_delayed", Object{"flight": "SL 4", "day": "2027-04-07", "minutes": 1})
	same(t, "home is late too", pairs()["SL 3 SL 4"], true)
}

func TestRule11AReturnTripIsOneBooking(t *testing.T) {
	a := start(t)
	offer := a.roundTrip("standard", "SL 1", "2027-04-07", "SL 2", "2027-04-09", 2)
	same(t, "price", offer["total_cents"], 2*(12000+11000))
	trip := a.book(offer, "card", ann, ben)
	same(t, "out", []any{dig(t, trip, "flights", 0, "direction"), dig(t, trip, "flights", 0, "cents_per_person")}, []any{"out", 12000})
	same(t, "home", []any{dig(t, trip, "flights", 1, "direction"), dig(t, trip, "flights", 1, "cents_per_person")}, []any{"home", 11000})
	same(t, "bookings", len(a.good(http.MethodGet, "/bookings", nil)["bookings"].([]any)), 1)
	same(t, "payments", paid(trip), []string{"charge 46000 booking"})
}

func TestRule12TheFieldsOfAHotelSearch(t *testing.T) {
	a := start(t)
	ask := func(city, checkIn, checkOut string, guests, rooms any) Object {
		return Object{"city": city, "check_in": checkIn, "check_out": checkOut, "guests": guests, "rooms": rooms}
	}
	for _, one := range []struct {
		code string
		body Object
	}{
		{"malformed", ask("Lisbon", "2027-04-07", "2027-04-08", 0, nil)},
		{"malformed", ask("Lisbon", "2027-04-07", "2027-04-08", 10, nil)},
		{"malformed", ask("Lisbon", "2027-04-07", "2027-04-08", 9, 0)},
		{"malformed", ask("Lisbon", "2027-04-07", "2027-04-08", 9, 10)},
		{"bad_place", ask("Atlantis", "2027-04-07", "2027-04-07", 1, 2)},
		{"bad_day", ask("Lisbon", "2027-04-07", "2027-04-07", 1, 2)},
		{"bad_day", ask("Lisbon", "2027-04-07", "2027-04-06", 1, nil)},
		{"bad_day", ask("Lisbon", "2027-03-21", "2027-03-23", 1, nil)},
		{"bad_day", ask("Lisbon", "2027-04-01", "2027-04-30", 1, nil)},
		{"bad_day", ask("Lisbon", "2027-04-07", "2027-04-31", 1, nil)},
		{"bad_guests", ask("Lisbon", "2027-04-07", "2027-04-08", 1, 2)},
	} {
		t.Run(fmt.Sprint(one.code, one.body), func(t *testing.T) { a.mustRefuse(one.code, http.MethodPost, "/hotel-searches", one.body) })
	}
	same(t, "28 nights", len(a.offers("/hotel-searches", ask("lis", "2027-04-01", "2027-04-29", 1, nil))), 6)
	same(t, "9 guests in 9 rooms", len(a.offers("/hotel-searches", ask("LISBON", "2027-03-22", "2027-03-23", 9, 9))), 0)
}

// Sol has one single and two doubles, Mar three doubles. Each comes in two fares.
func TestRule13TheRoomsSleepEverybodyAndAreFree(t *testing.T) {
	a := start(t)
	count := func(checkIn, checkOut string, guests, rooms int) int {
		return len(a.offers("/hotel-searches", Object{"city": "Lisbon", "check_in": checkIn, "check_out": checkOut, "guests": guests, "rooms": rooms}))
	}
	for _, one := range [][3]int{{1, 1, 6}, {2, 1, 4}, {3, 1, 0}, {2, 2, 4}, {4, 2, 4}, {5, 2, 0}, {3, 3, 2}, {6, 3, 2}, {7, 3, 0}, {4, 4, 0}} {
		same(t, fmt.Sprintf("%d guests in %d rooms", one[0], one[1]), count("2027-04-07", "2027-04-10", one[0], one[1]), one[2])
	}
	a.happen("hotel_full", Object{"hotel": "sol", "check_in": "2027-04-08", "check_out": "2027-04-09"})
	same(t, "full in the middle", count("2027-04-07", "2027-04-10", 2, 1), 2)
	same(t, "out on the full day", count("2027-04-07", "2027-04-08", 2, 1), 4)
	same(t, "in on the full day", count("2027-04-08", "2027-04-09", 2, 1), 2)
	same(t, "in after it", count("2027-04-09", "2027-04-10", 2, 1), 4)
}

func TestRule13TheLeastFreeNightCounts(t *testing.T) {
	a := start(t)
	a.book(a.pick(a.rooms("2027-04-08", "2027-04-09", 2), "prepaid", "sol", "double"), "card", ann)
	same(t, "left", a.pick(a.rooms("2027-04-07", "2027-04-10", 2), "free_cancel", "sol", "double")["left"], 1)
	same(t, "left the night before", a.pick(a.rooms("2027-04-07", "2027-04-08", 2), "free_cancel", "sol", "double")["left"], 2)
}

func TestRule14FlightsWithTheSamePrice(t *testing.T) {
	a := start(t)
	equal := func(number, from, to, departs string) Object {
		one := flight(number, from, to, departs, 100, 5000)
		one["cents"] = Object{"light": 5000, "standard": 5000, "flex": 5000}
		return one
	}
	a.reset(Object{"flights": []Object{
		equal("SL 37", "BER", "LIS", "12:00"), equal("SL 35", "BER", "LIS", "12:00"), equal("SL 39", "BER", "LIS", "08:00"),
		equal("SL 36", "LIS", "BER", "20:00"), equal("SL 34", "LIS", "BER", "20:00"), equal("SL 38", "LIS", "BER", "18:00"),
	}})
	found, want := []string{}, []string{}
	for _, one := range a.flights("BER", "LIS", "2027-04-07", "2027-04-07", 1) {
		found = append(found, fmt.Sprint(dig(t, one, "flights", 0, "flight"), dig(t, one, "flights", 1, "flight"), one["fare"]))
	}
	// Departure out, departure home, number out, number home, fare.
	for _, pair := range [][2]string{
		{"SL 39", "SL 38"}, {"SL 39", "SL 34"}, {"SL 39", "SL 36"},
		{"SL 35", "SL 38"}, {"SL 37", "SL 38"},
		{"SL 35", "SL 34"}, {"SL 35", "SL 36"}, {"SL 37", "SL 34"}, {"SL 37", "SL 36"},
	} {
		for _, fare := range []string{"light", "standard", "flex"} {
			want = append(want, fmt.Sprint(pair[0], pair[1], fare))
		}
	}
	same(t, "order", found, want)
}

// 100 euros prepaid are 85, as much as another room that can be cancelled.
func TestRule14RoomsWithTheSamePrice(t *testing.T) {
	a := start(t)
	hotel := func(id, name string, rooms ...Object) Object {
		return Object{"id": id, "name": name, "city": "Lisbon", "address": "Rua 3", "stars": 3, "free_days": 1, "rooms": rooms}
	}
	a.reset(Object{"hotels": []Object{
		hotel("b", "Twin", room("double", 2, 1, 10000)), hotel("a", "Twin", room("double", 2, 1, 10000)),
		hotel("c", "Alfa", room("suite", 2, 1, 8500), room("double", 2, 1, 10000), room("attic", 2, 1, 10000)),
	}})
	found := []string{}
	for _, one := range a.rooms("2027-04-07", "2027-04-08", 2) {
		found = append(found, fmt.Sprintf("%v %v %v %v", dig(t, one, "stay", "hotel", "id"), dig(t, one, "stay", "room"), one["fare"], one["total_cents"]))
	}
	same(t, "order", found, []string{
		"c suite prepaid 7225", "c attic prepaid 8500", "c double prepaid 8500", "c suite free_cancel 8500", "a double prepaid 8500", "b double prepaid 8500",
		"c attic free_cancel 10000", "c double free_cancel 10000", "a double free_cancel 10000", "b double free_cancel 10000",
	})
}
