package tests

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"skylark/src/app"
)

func TestAHoldShowsWhenTheAirlineEndedIt(t *testing.T) {
	a := start(t)
	a.book(a.oneWay("light", "SL 1", "2027-04-07", 1), "hold", ann)
	a.forward("2027-03-22T09:30:00Z")
	a.ground("SL 1", "2027-04-07")
	same(t, "held until", a.get("SKY-10001")["held_until_utc"], "2027-03-22T09:30:00Z")
	a.forward("2027-03-24T09:30:00Z")
	same(t, "a day later", a.get("SKY-10001")["held_until_utc"], "2027-03-22T09:30:00Z")
}

// SL 3 costs 2000 less than SL 1. In a free change both keep the old price, so the earlier is first.
func TestAFreeChangeIsOfferedAtTheOldPrice(t *testing.T) {
	a := start(t)
	a.book(a.oneWay("standard", "SL 1", "2027-04-07", 2), "card", ann, ben)
	a.ground("SL 1", "2027-04-07")
	for day, want := range map[string][]any{
		"2027-04-14": {"SL 1", 12000, 24000, 0, "SL 3", 12000, 24000, 0},
		"2027-04-15": {"SL 3", 10000, 20000, -4000, "SL 1", 12000, 24000, 0},
	} {
		got := []any{}
		for _, one := range a.offers("/change-searches", Object{"booking_id": "SKY-10001", "direction": "out", "day": day}) {
			got = append(got, dig(t, one, "flights", 0, "flight"), dig(t, one, "flights", 0, "cents_per_person"), one["total_cents"], cost(t, one["change"]))
		}
		same(t, day, got, want)
	}
	moved := a.change("SKY-10001", a.newFlight("SKY-10001", "out", "SL 3", "2027-04-14"))
	same(t, "as offered", []any{moved["total_cents"], moved["paid_cents"]}, []int{24000, 24000})
}

func TestDeliveryIDsNeverComeAgain(t *testing.T) {
	a, box := start(t), inbox(t)
	a.options.NewID = app.RandomID
	a.restart()
	tell := func() {
		a.listen(box.URL, allEvents...)
		a.book(a.oneWay("flex", "SL 1", "2027-04-07", 1), "card", ann)
		a.delay("SL 1", "2027-04-07", 30)
		a.settled()
	}
	tell()
	a.reset(nil)
	tell()
	a.restart()
	a.reset(nil)
	tell()
	seen := map[string]bool{}
	for _, one := range box.wait(t, 3) {
		id := one.Header.Get("X-Skylark-Delivery")
		if seen[id] || len(id) != len("del_")+32 || one.Body["id"] != id {
			t.Error(id)
		}
		seen[id] = true
	}
}

func TestDeletingAWebhookStopsWhatIsHeldOrWaits(t *testing.T) {
	a, gone, kept := start(t), inbox(t), inbox(t)
	a.options.Again = []time.Duration{300 * time.Millisecond, 300 * time.Millisecond}
	a.restart()
	a.listen(gone.URL, allEvents...)
	a.listen(kept.URL, allEvents...)
	a.book(a.oneWay("flex", "SL 1", "2027-04-07", 1), "card", ann)
	gone.answer(http.StatusInternalServerError)
	a.delay("SL 1", "2027-04-07", 10)
	kept.wait(t, 1)
	a.happen("webhook_delay", nil)
	a.delay("SL 1", "2027-04-07", 20)
	a.call(http.MethodDelete, "/webhooks/wh_1", nil)
	a.happen("webhook_delay", Object{"release": []string{}})
	same(t, "log", states(a.settled()), []string{"del_1 stopped 1", "del_2 delivered 1", "del_3 stopped 0", "del_4 delivered 1"})
	time.Sleep(500 * time.Millisecond)
	same(t, "nothing more", len(gone.wait(t, 1)), 1)
}

func TestStrangeAddressesDoNotBreakTheSender(t *testing.T) {
	a, box := start(t), inbox(t)
	strange := []string{
		"http://a..invalid/x", "http://", "http://[::1", "http://a b/", "http://%zz/", "http://127.0.0.1:99999/", "https://:0", "http://\n/",
		"http://" + strings.Repeat("a", 300) + ".invalid/",
	}
	for _, url := range append(strange, box.URL) {
		a.listen(url, allEvents...)
	}
	a.book(a.oneWay("flex", "SL 1", "2027-04-07", 1), "card", ann)
	a.delay("SL 1", "2027-04-07", 10)
	a.delay("SL 1", "2027-04-07", 20)
	box.wait(t, 2)
	for at, one := range a.settled() {
		want := "given_up"
		if one["url"] == box.URL {
			want = "delivered"
		}
		if one["state"] != want {
			t.Errorf("delivery %d to %q is %v", at, one["url"], one["state"])
		}
	}
}

func TestAPlainResetLoadsTheAppsOwnData(t *testing.T) {
	a := start(t)
	fresh := a.state()
	other := Object{"now": Object{"local": "2027-05-01T09:00:00", "time_zone": "Europe/Berlin"}}
	a.reset(other)
	same(t, "other data", a.controlled(http.MethodGet, "/health", nil)["now"], "2027-05-01T07:00:00Z")
	a.controlled(http.MethodPost, "/reset", nil)
	same(t, "its own again", a.state(), fresh)
	a.reset(other)
	a.restart()
	same(t, "other data is kept", a.controlled(http.MethodGet, "/health", nil)["now"], "2027-05-01T07:00:00Z")
	a.controlled(http.MethodPost, "/reset", nil)
	same(t, "its own after a restart", a.state(), fresh)
}

func TestDeparturesWhenTheClocksChange(t *testing.T) {
	a := start(t)
	night := func(day string) Object {
		one := flight("SL 5", "BER", "LIS", "02:30", 220, 10000)
		one["first_day"], one["last_day"] = day, day
		data := small()
		data["flights"] = []Object{one}
		return data
	}
	a.isRefusal(a.control(http.MethodPost, "/reset", night("2027-03-28")), "malformed")
	a.controlled(http.MethodPost, "/reset", night("2027-10-31"))
	same(t, "the first of the two", dig(t, a.oneWay("light", "SL 5", "2027-10-31", 1), "flights", 0, "departs_utc"), "2027-10-31T00:30:00Z")
}

func TestAnOfferOfARunningSearchIsNotFound(t *testing.T) {
	a := start(t)
	a.good(http.MethodPost, "/flight-searches", Object{"from": "BER", "to": "LIS", "day": "2027-04-07", "passengers": 1})
	order := a.order(Object{"id": "offer_1_1"}, "card", ann)
	a.mustRefuse("not_found", http.MethodPost, "/bookings", order)
	a.clock.Move(2 * time.Second)
	a.good(http.MethodPost, "/bookings", order)
}

// Too large to be read, a body can't be proven, even when it is signed.
func TestALargeSignedBodyIsNotSignedIn(t *testing.T) {
	a := start(t)
	a.mustRefuse("not_signed_in", http.MethodPost, "/bookings", Object{"offer_id": strings.Repeat("x", 2<<20)})
	a.mustRefuse("malformed", http.MethodPost, "/bookings", Object{"offer_id": strings.Repeat("x", 1<<20-100)})
}

func TestAnEmptyObjectIsNoBody(t *testing.T) {
	a := start(t)
	a.good(http.MethodGet, "/bookings", Object{})
	a.mustRefuse("malformed", http.MethodGet, "/bookings", []int{})
}
