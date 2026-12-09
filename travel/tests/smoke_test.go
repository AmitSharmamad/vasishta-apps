package tests

import (
	"net/http"
	"reflect"
	"testing"
	"time"

	"skylark/src/app"
)

// The app stands up: a search takes its time, and what it finds is held, confirmed and cancelled.
func TestATripIsFoundHeldPaidAndCancelled(t *testing.T) {
	a := start(t)
	asked := Object{"from": "berlin", "to": "LIS", "day": "2027-04-07", "return_day": "2027-04-09", "passengers": 2}
	started := a.call(http.MethodPost, "/flight-searches", asked)
	if started.Status != http.StatusAccepted || started.Body["status"] != "running" {
		t.Fatal(started)
	}
	a.clock.Move(1999 * time.Millisecond)
	if early := a.good(http.MethodGet, "/searches/search_1", nil); early["status"] != "running" {
		t.Fatal(early)
	}
	a.clock.Move(time.Millisecond)
	done := a.good(http.MethodGet, "/searches/search_1", nil)
	if offers := done["offers"].([]any); done["status"] != "done" || len(offers) != 2*2*3 {
		t.Fatal(done)
	}

	offer := a.pick(a.flights("Berlin", "Lisbon", "2027-04-07", "2027-04-09", 2), "standard", "SL 1", "SL 2")
	held := a.book(offer, "hold", ann, ben)
	if held["id"] != "SKY-10001" || held["held_until_utc"] != "2027-03-23T08:00:00Z" || held["paid_cents"] != 0.0 {
		t.Fatal(held)
	}
	paid := a.good(http.MethodPost, "/bookings/SKY-10001/confirm", Object{"payment": "card"})
	if paid["status"] != "confirmed" || paid["paid_cents"] != 2*(12000.0+11000) {
		t.Fatal(paid)
	}
	a.restart()
	if again := a.good(http.MethodGet, "/bookings/SKY-10001", nil); !reflect.DeepEqual(again, paid) {
		t.Fatal(again)
	}
	gone := a.good(http.MethodPost, "/bookings/SKY-10001/cancel", nil)
	if gone["status"] != "cancelled" || gone["paid_cents"] != 4*6000.0 {
		t.Fatal(gone)
	}
	if changes := a.changes(); len(changes) != 1 || changes[0].(Object)["change"] != "added" {
		t.Fatal(changes)
	}
}

func TestAnUnsignedRequestIsRefused(t *testing.T) {
	a := start(t)
	request, _ := a.request(http.MethodGet, "/bookings", nil)
	if reply := a.send(request); reply.Status != http.StatusUnauthorized {
		t.Fatal(reply)
	}
}

// A stay is paid at the hotel, moved and lost to nobody; a delayed flight and an ended hold are told.
func TestAStayIsMovedAndTheAirlineIsHeard(t *testing.T) {
	a := start(t)
	a.reset(Object{"busy_days": Object{"2027-04-08": 10}})
	stay := a.book(a.pick(a.rooms("2027-04-07", "2027-04-09", 2), "free_cancel", "sol", "double"), "at_hotel", ann)
	if stay["due_at_hotel_cents"] != 12000.0+13200 || stay["paid_cents"] != 0.0 {
		t.Fatal(stay)
	}
	if until := stay["stay"].(Object)["free_to_cancel_until"]; until != "2027-04-05T18:00:00" {
		t.Fatal(until)
	}
	a.happen("hotel_full", Object{"hotel": "sol", "check_in": "2027-04-07", "check_out": "2027-04-09"})
	longer := Object{"booking_id": stay["id"], "check_in": "2027-04-07", "check_out": "2027-04-10"}
	offer := a.offers("/change-searches", longer)[0]
	change := Object{"offer_id": offer["id"], "request_id": "longer"}
	moved := a.good(http.MethodPost, "/bookings/SKY-10001/change", change)
	if moved["due_at_hotel_cents"] != 12000.0+13200+12000 {
		t.Fatal(moved)
	}
	if again := a.good(http.MethodPost, "/bookings/SKY-10001/change", change); !reflect.DeepEqual(again, moved) {
		t.Fatal(again)
	}
	a.refused("wrong_offer", http.MethodPost, "/bookings", a.order(offer, "card", ann))

	box := inbox(t)
	hook := Object{"url": box.URL, "secret": "a-long-secret", "events": []string{"flight.delayed", "hold.expired"}}
	a.good(http.MethodPost, "/webhooks", hook)
	a.book(a.pick(a.flights("BER", "LIS", "2027-04-07", "", 1), "light", "SL 1"), "hold", ann)
	box.answer(http.StatusInternalServerError)
	a.happen("flight_delayed", Object{"flight": "SL 1", "day": "2027-04-07", "minutes": 95})
	box.wait(t, 1)
	box.answer(http.StatusOK)
	told := box.wait(t, 2)
	if first, second := told[0], told[1]; string(first.Raw) != string(second.Raw) || first.Body["type"] != "flight.delayed" {
		t.Fatal(first.Body)
	}
	if late := told[0].Body["flight"].(Object)["departs"]; late != "2027-04-07T10:35:00" {
		t.Fatal(late)
	}
	if proof := app.Proof("a-long-secret", a.clock.Now(), told[0].Raw); told[0].Header.Get("X-Skylark-Signature") != proof {
		t.Fatal(proof)
	}
	a.forward("2027-03-23T08:00:00Z")
	if last := box.wait(t, 3)[2].Body; last["type"] != "hold.expired" || last["booking"].(Object)["status"] != "expired" {
		t.Fatal(last)
	}
}

func TestTheDateOfAnAnswerIsTheAppsOwnTime(t *testing.T) {
	answer, err := http.Get(start(t).api.URL + "/bookings")
	if err != nil {
		t.Fatal(err)
	}
	defer answer.Body.Close()
	if got := answer.Header.Values("Date"); !reflect.DeepEqual(got, []string{"Mon, 22 Mar 2027 08:00:00 GMT"}) {
		t.Fatal(got)
	}
}
