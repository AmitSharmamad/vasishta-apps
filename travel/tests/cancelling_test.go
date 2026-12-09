package tests

import (
	"fmt"
	"net/http"
	"testing"
)

// Out is 10000 in light, home 9000; standard is 2000 more, flex 10000 more. Two people.
func TestRule39WhatCancellingAFlightGivesBack(t *testing.T) {
	const outOpen, outClosed, allOpen, allClosed = "2027-04-07T05:59:59Z", "2027-04-07T06:00:00Z", "2027-04-09T11:59:59Z", "2027-04-09T12:00:00Z"
	for _, one := range []struct {
		fare, at string
		each     int
	}{
		{"light", outOpen, 0}, {"light", outClosed, 0},
		{"standard", outOpen, 6000 + 5000}, {"standard", outClosed, 5000}, {"standard", allOpen, 5000},
		{"flex", outOpen, 20000 + 19000}, {"flex", outClosed, 19000}, {"flex", allOpen, 19000},
		{"light", allClosed, -1}, {"flex", allClosed, -1},
	} {
		t.Run(one.fare+" "+one.at, func(t *testing.T) {
			a := start(t)
			trip := a.book(a.roundTrip(one.fare, "SL 1", "2027-04-07", "SL 2", "2027-04-09", 2), "card", ann, ben)
			a.forward(one.at)
			if one.each < 0 {
				a.mustRefuse("closed", http.MethodPost, "/bookings/SKY-10001/cancel", nil)
				same(t, "if cancelled now", a.get("SKY-10001")["if_cancelled_now"], nil)
				return
			}
			same(t, "if cancelled now", cost(t, a.get("SKY-10001")["if_cancelled_now"]), -2*one.each)
			gone := a.cancel("SKY-10001")
			payments := paid(trip)
			if one.each > 0 {
				payments = append(payments, fmt.Sprintf("refund %d cancellation", 2*one.each))
			}
			same(t, "payments", paid(gone), payments)
			same(t, "cancelled", []any{gone["status"], gone["if_cancelled_now"], gone["paid_cents"]},
				[]any{"cancelled", nil, trip["paid_cents"].(float64) - float64(2*one.each)})
		})
	}
}

// SL 5 costs 4000, less than the fee of 6000. That takes nothing from the flight home.
func TestRule39TheRefundOfAFlightIsNeverBelowZero(t *testing.T) {
	a := cheap(t)
	a.book(a.roundTrip("standard", "SL 5", "2027-04-07", "SL 2", "2027-04-09", 1), "card", ann)
	a.book(a.oneWay("standard", "SL 5", "2027-04-07", 1), "card", ann)
	same(t, "both ways", paid(a.cancel("SKY-10001")), []string{"charge 15000 booking", "refund 5000 cancellation"})
	same(t, "one way", paid(a.cancel("SKY-10002")), []string{"charge 4000 booking"})
}

func TestRule40TheFreeTimeIsLocal(t *testing.T) {
	a := start(t)
	inn := Object{
		"id": "pier", "name": "Pier", "city": "New York", "address": "Dock 1", "stars": 3, "free_days": 1,
		"rooms": []Object{room("double", 2, 2, 10000)},
	}
	a.reset(Object{"hotels": append(small()["hotels"].([]Object), inn)})
	for _, one := range []struct{ city, hotel, checkIn, checkOut, local, utc string }{
		{"New York", "pier", "2027-04-07", "2027-04-08", "2027-04-06T18:00:00", "2027-04-06T22:00:00Z"},
		{"Lisbon", "sol", "2027-03-29", "2027-03-30", "2027-03-27T18:00:00", "2027-03-27T18:00:00Z"},
		{"Lisbon", "sol", "2027-03-30", "2027-03-31", "2027-03-28T18:00:00", "2027-03-28T17:00:00Z"},
		{"Lisbon", "mar", "2027-04-07", "2027-04-08", "2027-04-07T18:00:00", "2027-04-07T17:00:00Z"},
	} {
		found := a.offers("/hotel-searches", Object{"city": one.city, "check_in": one.checkIn, "check_out": one.checkOut, "guests": 2})
		stay := a.pick(found, "free_cancel", one.hotel, "double")["stay"]
		same(t, one.hotel+" "+one.checkIn, []any{dig(t, stay, "free_to_cancel_until"), dig(t, stay, "free_to_cancel_until_utc")}, []string{one.local, one.utc})
		same(t, "prepaid", dig(t, a.pick(found, "prepaid", one.hotel, "double"), "stay", "free_to_cancel_until"), nil)
	}
	newYork := a.offers("/hotel-searches", Object{"city": "JFK", "check_in": "2027-04-07", "check_out": "2027-04-09", "guests": 2})
	a.book(a.pick(newYork, "free_cancel", "pier", "double"), "card", ann)
	a.forward("2027-04-06T21:59:59Z")
	same(t, "a second before", cost(t, a.get("SKY-10001")["if_cancelled_now"]), -20000)
	a.forward("2027-04-06T22:00:00Z")
	same(t, "at the moment", cost(t, a.get("SKY-10001")["if_cancelled_now"]), -10000)
}

// Two rooms for two nights. The first night is 120 and the second 10 percent more.
func TestRule40And41And42WhatCancellingAStayCosts(t *testing.T) {
	const free, over = "2027-04-05T16:59:59Z", "2027-04-05T17:00:00Z"
	for _, one := range []struct {
		fare, payment, at string
		payments          []string
	}{
		{"free_cancel", "card", free, []string{"charge 50400 booking", "refund 50400 cancellation"}},
		{"free_cancel", "card", over, []string{"charge 50400 booking", "refund 26400 cancellation"}},
		{"free_cancel", "at_hotel", free, []string{}},
		{"free_cancel", "at_hotel", over, []string{"charge 24000 cancellation"}},
		{"prepaid", "card", free, []string{"charge 43200 booking"}},
		{"prepaid", "card", over, []string{"charge 43200 booking"}},
	} {
		t.Run(fmt.Sprint(one.fare, one.payment, one.at), func(t *testing.T) {
			a := start(t)
			a.reset(Object{"busy_days": Object{"2027-04-08": 10}})
			rooms := a.offers("/hotel-searches", Object{"city": "Lisbon", "check_in": "2027-04-07", "check_out": "2027-04-09", "guests": 2, "rooms": 2})
			a.book(a.pick(rooms, one.fare, "sol", "double"), one.payment, ann)
			a.forward(one.at)
			now := cost(t, a.get("SKY-10001")["if_cancelled_now"])
			before := a.get("SKY-10001")["paid_cents"].(float64)
			gone := a.cancel("SKY-10001")
			same(t, "payments", paid(gone), one.payments)
			same(t, "as it said before", gone["paid_cents"].(float64)-before, now)
			same(t, "due", gone["due_at_hotel_cents"], 0)
		})
	}
}

// Check-in is tomorrow and the free time was yesterday. One night costs the whole price.
func TestRule40AStayBookedLateWasNeverFree(t *testing.T) {
	a := start(t)
	offer := a.pick(a.rooms("2027-03-23", "2027-03-24", 2), "free_cancel", "sol", "double")
	a.book(offer, "card", ann)
	a.book(offer, "at_hotel", ann)
	same(t, "card", paid(a.cancel("SKY-10001")), []string{"charge 12000 booking"})
	same(t, "at the hotel", paid(a.cancel("SKY-10002")), []string{"charge 12000 cancellation"})
}

// With no days before check-in, it is free until the stay closes.
func TestRule40And41FreeUntilTheStayCloses(t *testing.T) {
	a := start(t)
	a.book(a.pick(a.rooms("2027-04-07", "2027-04-09", 2), "free_cancel", "mar", "double"), "card", ann)
	a.forward("2027-04-07T16:59:59Z")
	same(t, "cost", cost(t, a.get("SKY-10001")["if_cancelled_now"]), -32000)
	a.forward("2027-04-07T17:00:00Z")
	a.mustRefuse("closed", http.MethodPost, "/bookings/SKY-10001/cancel", nil)
}
