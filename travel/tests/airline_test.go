package tests

import (
	"fmt"
	"net/http"
	"testing"
)

func (a *App) delay(number, day string, minutes int) {
	a.t.Helper()
	a.happen("flight_delayed", Object{"flight": number, "day": day, "minutes": minutes})
}

func (a *App) ground(number, day string) {
	a.t.Helper()
	a.happen("flight_cancelled", Object{"flight": number, "day": day})
}

func TestRule43And45TheDelayThatGivesRights(t *testing.T) {
	for fare, normal := range map[string]int{"light": 0, "standard": 6000 + 5000, "flex": 20000 + 19000} {
		a := start(t)
		trip := a.book(a.roundTrip(fare, "SL 1", "2027-04-07", "SL 2", "2027-04-09", 1), "card", ann)
		a.delay("SL 2", "2027-04-09", 179)
		same(t, fare+" 179 minutes late", cost(t, a.get("SKY-10001")["if_cancelled_now"]), -normal)
		a.delay("SL 2", "2027-04-09", 180)
		same(t, fare+" 180 minutes late", cost(t, a.get("SKY-10001")["if_cancelled_now"]), -trip["total_cents"].(float64))
		same(t, "paid", a.cancel("SKY-10001")["paid_cents"], 0)
	}
}

// SL 3 at 8000 in light is changed to SL 1 at 10000, two people. Standard and flex have the same difference.
func TestRule44ADisruptedFlightIsChangedWithoutAFee(t *testing.T) {
	for _, fare := range []string{"light", "standard", "flex"} {
		for _, one := range []struct {
			day   string
			each  int
			moves bool
		}{{"2027-04-12", 2000, true}, {"2027-04-13", 0, false}, {"2027-04-27", 0, false}, {"2027-04-28", 2000, true}} {
			t.Run(fare+" "+one.day, func(t *testing.T) {
				a := start(t)
				before := a.book(a.oneWay(fare, "SL 3", "2027-04-20", 2), "card", ann, ben)
				a.delay("SL 3", "2027-04-20", 180)
				offer := a.newFlight("SKY-10001", "out", "SL 1", one.day)
				same(t, "offered", []any{cost(t, offer["change"]), dig(t, offer, "change", "fee_cents")}, []int{2 * one.each, 0})
				after := a.change("SKY-10001", offer)
				same(t, "paid", after["paid_cents"].(float64)-before["paid_cents"].(float64), 2*one.each)
				same(t, "price", after["total_cents"], before["total_cents"].(float64)+float64(2*one.each))
			})
		}
	}
}

// SL 1 is changed to the cheaper SL 3. Beyond 7 days the difference comes back, but not in light.
func TestRule44ACheaperFlightAfterADisruption(t *testing.T) {
	for _, one := range []struct {
		fare, day   string
		back, price int
	}{
		{"light", "2027-04-27", 0, 10000}, {"standard", "2027-04-27", 0, 12000}, {"flex", "2027-04-27", 0, 20000},
		{"light", "2027-04-28", 0, 8000}, {"standard", "2027-04-28", 2000, 10000}, {"flex", "2027-04-28", 2000, 18000},
	} {
		t.Run(one.fare+" "+one.day, func(t *testing.T) {
			a := start(t)
			a.book(a.oneWay(one.fare, "SL 1", "2027-04-20", 1), "card", ann)
			a.ground("SL 1", "2027-04-20")
			offer := a.newFlight("SKY-10001", "out", "SL 3", one.day)
			same(t, "offered", cost(t, offer["change"]), -one.back)
			same(t, "price", a.change("SKY-10001", offer)["total_cents"], one.price)
		})
	}
}

// The booking kept 8000 for a flight of 10000. The next change is a normal one, from 8000.
func TestRule44TheOldPriceStaysForTheNextChange(t *testing.T) {
	a := start(t)
	a.book(a.oneWay("light", "SL 3", "2027-04-07", 1), "card", ann)
	a.ground("SL 3", "2027-04-07")
	a.change("SKY-10001", a.newFlight("SKY-10001", "out", "SL 1", "2027-04-08"))
	next := a.newFlight("SKY-10001", "out", "SL 1", "2027-04-09")
	same(t, "the next change", cost(t, next["change"]), 7500+2000)
}

func TestRule44TheOtherFlightKeepsItsFee(t *testing.T) {
	a := start(t)
	a.book(a.roundTrip("light", "SL 1", "2027-04-07", "SL 2", "2027-04-09", 1), "card", ann)
	a.ground("SL 1", "2027-04-07")
	same(t, "home", cost(t, a.newFlight("SKY-10001", "home", "SL 2", "2027-04-10")["change"]), 7500)
	same(t, "out", cost(t, a.newFlight("SKY-10001", "out", "SL 1", "2027-04-08")["change"]), 0)
}

func TestRule44AFlightUnderThreeHoursLateHasItsFee(t *testing.T) {
	a := start(t)
	a.book(a.oneWay("standard", "SL 1", "2027-04-07", 1), "card", ann)
	a.delay("SL 1", "2027-04-07", 179)
	same(t, "cost", cost(t, a.newFlight("SKY-10001", "out", "SL 1", "2027-04-08")["change"]), 4000)
}

// SL 1 leaves at 07:00Z. Delayed by 180 minutes it leaves at 10:00Z and closes at 09:00Z.
func TestRule45And46TheRightEndsWhenTheDelayedFlightCloses(t *testing.T) {
	a := start(t)
	a.book(a.roundTrip("light", "SL 1", "2027-04-07", "SL 2", "2027-04-09", 1), "card", ann)
	a.delay("SL 1", "2027-04-07", 180)
	a.forward("2027-04-07T08:59:59Z")
	same(t, "a second before", cost(t, a.get("SKY-10001")["if_cancelled_now"]), -19000)
	same(t, "a change", cost(t, a.newFlight("SKY-10001", "out", "SL 1", "2027-04-08")["change"]), 0)
	a.forward("2027-04-07T09:00:00Z")
	same(t, "at the moment", cost(t, a.get("SKY-10001")["if_cancelled_now"]), 0)
	a.mustRefuse("closed", http.MethodPost, "/change-searches", moving("SKY-10001", "out", "2027-04-08"))
}

func TestRule45OnlyOpenFlightsAreGivenBack(t *testing.T) {
	a := start(t)
	offer := a.roundTrip("light", "SL 1", "2027-04-07", "SL 2", "2027-04-09", 1)
	a.book(offer, "card", ann)
	a.forward("2027-04-07T06:00:00Z")
	a.delay("SL 2", "2027-04-09", 200)
	same(t, "out has closed", paid(a.cancel("SKY-10001")), []string{"charge 19000 booking", "refund 9000 cancellation"})

	b := start(t)
	b.book(b.roundTrip("light", "SL 1", "2027-04-07", "SL 2", "2027-04-09", 1), "card", ann)
	b.ground("SL 1", "2027-04-07")
	b.forward("2027-04-09T12:00:00Z")
	same(t, "home has closed, out was cancelled", paid(b.cancel("SKY-10001")), []string{"charge 19000 booking", "refund 10000 cancellation"})
}

func TestRule45FeesAndDifferencesDoNotComeBack(t *testing.T) {
	a := start(t)
	a.book(a.oneWay("light", "SL 1", "2027-04-07", 1), "card", ann)
	a.change("SKY-10001", a.newFlight("SKY-10001", "out", "SL 3", "2027-04-08"))
	a.ground("SL 3", "2027-04-08")
	same(t, "payments", paid(a.cancel("SKY-10001")), []string{"charge 10000 booking", "charge 7500 change", "refund 8000 cancellation"})
}

func TestRule46ACancelledFlightNeverCloses(t *testing.T) {
	a := start(t)
	a.book(a.oneWay("light", "SL 1", "2027-04-07", 1), "card", ann)
	a.ground("SL 1", "2027-04-07")
	a.forward("2027-06-20T08:00:00Z")
	same(t, "if cancelled now", cost(t, a.get("SKY-10001")["if_cancelled_now"]), -10000)
	offer := a.newFlight("SKY-10001", "out", "SL 3", "2027-06-21")
	same(t, "beyond 7 days in light", cost(t, offer["change"]), 0)
	same(t, "price", a.change("SKY-10001", offer)["total_cents"], 8000)
}

func TestRule47ACancelledFlightEndsAHoldAndADelayDoesNot(t *testing.T) {
	a := start(t)
	a.book(a.roundTrip("light", "SL 1", "2027-03-23", "SL 2", "2027-03-25", 1), "hold", ann)
	same(t, "held until", a.get("SKY-10001")["held_until_utc"], "2027-03-23T07:00:00Z")
	a.delay("SL 1", "2027-03-23", 300)
	same(t, "after a delay", []any{a.get("SKY-10001")["status"], a.get("SKY-10001")["held_until_utc"]}, []string{"held", "2027-03-23T07:00:00Z"})
	same(t, "seats taken", a.oneWay("light", "SL 1", "2027-03-23", 1)["left"], 2)
	a.forward("2027-03-22T09:00:00Z")
	a.ground("SL 2", "2027-03-25")
	ended := a.get("SKY-10001")
	same(t, "status", ended["status"], "expired")
	same(t, "history", ended["history"], []Object{
		{"at": "2027-03-22T08:00:00Z", "what": "held", "about": ""},
		{"at": "2027-03-22T08:00:00Z", "what": "flight_delayed", "about": "SL 1 on 2027-03-23 by 300 minutes"},
		{"at": "2027-03-22T09:00:00Z", "what": "flight_cancelled", "about": "SL 2 on 2027-03-25"},
		{"at": "2027-03-22T09:00:00Z", "what": "expired", "about": ""},
	})
	same(t, "seats taken", a.oneWay("light", "SL 1", "2027-03-23", 1)["left"], 3)
	a.mustRefuse("hold_expired", http.MethodPost, "/bookings/SKY-10001/confirm", Object{"payment": "card"})
}

// Only held and confirmed bookings that have the flight now get the airline's lines.
func TestHistoryTheAirlinesLinesGoToBookingsWithTheFlight(t *testing.T) {
	a := start(t)
	offer := a.oneWay("flex", "SL 1", "2027-04-07", 1)
	a.book(offer, "card", ann)
	a.book(offer, "card", ann)
	a.book(offer, "hold", ann)
	a.cancel("SKY-10001")
	a.change("SKY-10002", a.newFlight("SKY-10002", "out", "SL 3", "2027-04-07"))
	a.delay("SL 1", "2027-04-07", 95)
	a.delay("SL 3", "2027-04-08", 95)
	for id, want := range map[string][]string{
		"SKY-10001": {"confirmed", "cancelled"}, "SKY-10002": {"confirmed", "changed"}, "SKY-10003": {"held", "flight_delayed"},
	} {
		same(t, id, whats(a.get(id)), want)
	}
	same(t, "about", dig(t, a.get("SKY-10003"), "history", 1, "about"), "SL 1 on 2027-04-07 by 95 minutes")
}

// SL 1 leaves at 07:00Z on 7 April.
func TestHappenAFlightThatHasLeftIsLeftAlone(t *testing.T) {
	for _, name := range []string{"flight_delayed", "flight_cancelled"} {
		fields := func(minutes int) Object {
			one := Object{"flight": "SL 1", "day": "2027-04-07"}
			if name == "flight_delayed" {
				one["minutes"] = minutes
			}
			return one
		}
		a, b := start(t), start(t)
		a.forward("2027-04-07T06:59:59Z")
		a.happen(name, fields(10))
		b.forward("2027-04-07T07:00:00Z")
		b.mustNotHappen("closed", name, fields(10))
	}
	a := start(t)
	a.delay("SL 1", "2027-04-07", 10)
	a.forward("2027-04-07T07:09:59Z")
	a.delay("SL 1", "2027-04-07", 20)
	a.forward("2027-04-07T07:20:00Z")
	a.mustNotHappen("closed", "flight_cancelled", Object{"flight": "SL 1", "day": "2027-04-07"})
	a.ground("SL 3", "2027-04-07")
	a.mustNotHappen("closed", "flight_cancelled", Object{"flight": "SL 3", "day": "2027-04-07"})
	a.mustNotHappen("closed", "flight_delayed", Object{"flight": "SL 3", "day": "2027-04-07", "minutes": 60})
}

func TestHappenADelayIsLongerThanTheLast(t *testing.T) {
	a := start(t)
	late := func(minutes int) Object { return Object{"flight": "SL 1", "day": "2027-04-07", "minutes": minutes} }
	for _, minutes := range []int{0, -5, 1441} {
		a.mustNotHappen("malformed", "flight_delayed", late(minutes))
	}
	a.happen("flight_delayed", late(1))
	a.happen("flight_delayed", late(60))
	a.mustNotHappen("malformed", "flight_delayed", late(60))
	a.mustNotHappen("malformed", "flight_delayed", late(59))
	a.happen("flight_delayed", late(1440))
}

func TestHappenSeatsAreSoldToOthers(t *testing.T) {
	a := start(t)
	seats := func(count int) Object { return Object{"flight": "SL 1", "day": "2027-04-07", "seats": count} }
	a.book(a.oneWay("light", "SL 1", "2027-04-07", 1), "hold", ann)
	a.mustNotHappen("malformed", "seats_sold", seats(0))
	a.mustNotHappen("sold_out", "seats_sold", seats(3))
	a.happen("seats_sold", seats(2))
	a.mustNotHappen("sold_out", "seats_sold", seats(1))
	a.cancel("SKY-10001")
	a.forward("2027-04-07T05:59:59Z")
	a.happen("seats_sold", seats(1))
	a.forward("2027-04-07T06:00:00Z")
	a.mustNotHappen("closed", "seats_sold", seats(1))
	a.ground("SL 3", "2027-04-07")
	a.mustNotHappen("closed", "seats_sold", Object{"flight": "SL 3", "day": "2027-04-07", "seats": 1})
}

func TestHappenAHotelIsFullAndTheUsersRoomsStay(t *testing.T) {
	a := start(t)
	nights := Object{"hotel": "sol", "check_in": "2027-04-07", "check_out": "2027-04-09"}
	a.book(a.pick(a.rooms("2027-04-08", "2027-04-09", 2), "free_cancel", "sol", "double"), "at_hotel", ann)
	a.happen("hotel_full", Object{"hotel": "sol", "check_in": "2027-04-07", "check_out": "2027-04-08"})
	a.happen("hotel_full", nights)
	a.mustNotHappen("sold_out", "hotel_full", nights)
	same(t, "the user's", a.get("SKY-10001")["status"], "confirmed")
	for _, day := range [][2]string{{"2027-04-07", "2027-04-08"}, {"2027-04-08", "2027-04-09"}} {
		for _, one := range a.rooms(day[0], day[1], 1) {
			same(t, fmt.Sprint("hotel on ", day[0]), dig(t, one, "stay", "hotel", "id"), "mar")
		}
	}
	a.cancel("SKY-10001")
	same(t, "left after cancelling", a.pick(a.rooms("2027-04-08", "2027-04-09", 2), "prepaid", "sol", "double")["left"], 1)
}

func TestHappenUnknownNamesAndFields(t *testing.T) {
	a := start(t)
	a.mustNotHappen("malformed", "earthquake", nil)
	a.mustNotHappen("malformed", "flight_cancelled", Object{"flight": "SL 1", "day": "2027-04-07", "why": "snow"})
	a.mustNotHappen("malformed", "flight_cancelled", Object{"flight": "SL 1"})
}
