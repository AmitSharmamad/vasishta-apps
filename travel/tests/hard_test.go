package tests

import (
	"fmt"
	"net/http"
	"sync"
	"testing"

	"skylark/src/app"
)

// Twenty people want the last three seats at once: three get one.
func TestASeatIsNeverSoldTwiceAtTheSameTime(t *testing.T) {
	a := start(t)
	offer := a.pick(a.flights("BER", "LIS", "2027-04-07", "", 1), "light", "SL 1")
	statuses := make(chan int, 20)
	var all sync.WaitGroup
	for count := range 20 {
		order := a.order(offer, "card", fmt.Sprintf("Traveller %d", count))
		request, body := a.request(http.MethodPost, "/bookings", order)
		a.sign(request, body)
		all.Add(1)
		go func() {
			defer all.Done()
			answer, err := http.DefaultClient.Do(request)
			if err != nil {
				t.Error(err)
				return
			}
			statuses <- answer.StatusCode
			if err := answer.Body.Close(); err != nil {
				t.Error(err)
			}
		}()
	}
	all.Wait()
	close(statuses)
	got := map[int]int{}
	for status := range statuses {
		got[status]++
	}
	if got[http.StatusCreated] != 3 || got[http.StatusConflict] != 17 {
		t.Fatal(got)
	}
}

// What each fare costs for two people on SL 1 and SL 2, worked out by hand from the rules.
func TestTheFareDecidesTheFee(t *testing.T) {
	for _, one := range []struct {
		fare                  string
		refund, dearer, lower float64
	}{
		// Out 10000 or 8000 and home 9000 or 7000 in light; standard is 2000 more, flex 10000 more.
		{"light", 0, 2 * 7500, 2 * (7500 + 2000)},
		{"standard", 2 * (6000 + 5000), 2 * (4000 - 2000), 2 * (4000 + 2000)},
		{"flex", 2 * (20000 + 19000), -2 * 2000, 2 * 2000},
	} {
		a := start(t)
		trip := a.book(a.pick(a.flights("BER", "LIS", "2027-04-07", "2027-04-09", 2), one.fare, "SL 1", "SL 2"), "card", ann, ben)
		if refund := trip["if_cancelled_now"].(Object)["refund_cents"]; refund != one.refund {
			t.Errorf("%s gives back %v, not %v", one.fare, refund, one.refund)
		}
		for _, change := range []struct {
			flight string
			cost   float64
		}{{"SL 3", one.dearer}, {"SL 1", one.lower}} {
			asked := Object{"booking_id": trip["id"], "direction": "out", "day": "2027-04-08"}
			offer := a.pick(a.offers("/change-searches", asked), one.fare, change.flight)
			cost := offer["change"].(Object)
			if moved := cost["charge_cents"].(float64) - cost["refund_cents"].(float64); moved != change.cost {
				t.Errorf("%s to %s costs %v, not %v", one.fare, change.flight, moved, change.cost)
			}
			a.good(http.MethodPost, "/bookings/SKY-10001/change", Object{"offer_id": offer["id"], "request_id": change.flight})
		}
	}
}

// Three hours late, a light fare is refunded in full or changed for nothing within seven days.
func TestADisruptedFlightIsFreeToChangeOrCancel(t *testing.T) {
	a := start(t)
	a.book(a.pick(a.flights("BER", "LIS", "2027-04-07", "", 1), "light", "SL 3"), "card", ann)
	changes := func(day string) float64 {
		asked := Object{"booking_id": "SKY-10001", "direction": "out", "day": day}
		return a.pick(a.offers("/change-searches", asked), "light", "SL 1")["change"].(Object)["charge_cents"].(float64)
	}
	a.happen("flight_delayed", Object{"flight": "SL 3", "day": "2027-04-07", "minutes": 179})
	if late := changes("2027-04-14"); late != 7500+2000 {
		t.Error(late)
	}
	a.happen("flight_delayed", Object{"flight": "SL 3", "day": "2027-04-07", "minutes": 180})
	if week, more := changes("2027-04-14"), changes("2027-04-15"); week != 0 || more != 2000 {
		t.Error(week, more)
	}
	a.happen("flight_cancelled", Object{"flight": "SL 3", "day": "2027-04-07"})
	a.forward("2027-04-20T08:00:00Z")
	if gone := a.good(http.MethodPost, "/bookings/SKY-10001/cancel", nil); gone["paid_cents"] != 0.0 {
		t.Error(gone)
	}
}

// Deliveries are held, let go in another order, repeated, and sent with a false proof.
func TestWebhooksOutOfOrderTwiceAndFalse(t *testing.T) {
	a, box := start(t), inbox(t)
	a.good(http.MethodPost, "/webhooks", Object{"url": box.URL, "secret": "a-long-secret", "events": []string{"flight.delayed"}})
	a.book(a.pick(a.flights("BER", "LIS", "2027-04-07", "", 1), "light", "SL 1"), "card", ann)
	a.happen("webhook_delay", nil)
	for minutes := 10; minutes <= 30; minutes += 10 {
		a.happen("flight_delayed", Object{"flight": "SL 1", "day": "2027-04-07", "minutes": minutes})
	}
	a.happen("webhook_delay", Object{"release": []string{"del_3", "del_1"}})
	a.settled()
	a.happen("webhook_repeat", nil)
	a.happen("webhook_false", nil)
	ids := []string{}
	got := box.wait(t, 5)
	for _, one := range got {
		ids = append(ids, one.Header.Get("X-Skylark-Delivery"))
	}
	if fmt.Sprint(ids) != "[del_3 del_1 del_2 del_2 del_4]" {
		t.Error(ids)
	}
	if got[4].Header.Get("X-Skylark-Signature") == app.Proof("a-long-secret", a.clock.Now(), got[4].Raw) {
		t.Error("the false delivery has a true proof")
	}
}
