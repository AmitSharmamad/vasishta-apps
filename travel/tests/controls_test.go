package tests

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// GET /changes gives a list, also when it is empty.
func TestChangesAreAnEmptyListAtTheStart(t *testing.T) {
	a := start(t)
	same(t, "at the start", a.controlled(http.MethodGet, "/changes", nil), Object{"changes": []any{}})
	a.flights("BER", "LIS", "2027-04-07", "", 1)
	same(t, "after a search", a.controlled(http.MethodGet, "/changes", nil), Object{"changes": []any{}})
}

func TestChangesComeByKindAndNumber(t *testing.T) {
	a := start(t)
	for range 11 {
		a.listen("http://127.0.0.1:9/", "hold.expired")
	}
	for day := 10; day < 21; day++ {
		a.happen("seats_sold", Object{"flight": "SL 1", "day": time.Date(2027, 4, day, 0, 0, 0, 0, time.UTC).Format(time.DateOnly), "seats": 1})
	}
	a.ground("SL 3", "2027-04-08")
	a.delay("SL 3", "2027-04-07", 10)
	a.delay("SL 1", "2027-04-09", 10)
	a.book(a.oneWay("light", "SL 1", "2027-04-07", 1), "card", ann)
	a.book(a.oneWay("light", "SL 1", "2027-04-07", 1), "hold", ann)
	found := []string{}
	for _, one := range a.changes() {
		found = append(found, dig(t, one, "kind").(string)+" "+dig(t, one, "id").(string))
	}
	want := []string{"booking SKY-10001", "booking SKY-10002", "flight SL 1 on 2027-04-09", "flight SL 3 on 2027-04-07", "flight SL 3 on 2027-04-08"}
	for _, kind := range []string{"sale sale_", "webhook wh_"} {
		for _, number := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11"} {
			want = append(want, kind+number)
		}
	}
	same(t, "order", found, want)
}

func TestChangesHaveBeforeAndAfter(t *testing.T) {
	a := start(t)
	a.reset(Object{"so_far": []Object{{
		"at": "2027-03-21T09:00:00Z", "do": "book", "booking": "SKY-20000", "fare": "light", "travellers": []string{ann},
		"payment": "hold", "flights": []Object{{"flight": "SL 1", "day": "2027-04-07"}},
	}}})
	same(t, "the starting data is no change", a.controlled(http.MethodGet, "/changes", nil)["changes"] == nil || len(a.changes()) == 0, true)
	a.forward("2027-03-22T09:00:00Z")
	one := a.changes()[0]
	same(t, "the change", []any{dig(t, one, "change"), dig(t, one, "before", "status"), dig(t, one, "after", "status")}, []string{"changed", "held", "expired"})
}

func TestTimeOnlyMovesForward(t *testing.T) {
	a := start(t)
	same(t, "now", a.controlled(http.MethodGet, "/health", nil), Object{"now": "2027-03-22T08:00:00Z"})
	a.clock.Move(time.Hour)
	same(t, "it stands still", a.controlled(http.MethodGet, "/health", nil), Object{"now": "2027-03-22T08:00:00Z"})
	for _, now := range []string{"2027-03-22T07:59:59Z", "2026-01-01T00:00:00Z", "tomorrow", ""} {
		a.isRefusal(a.control(http.MethodPut, "/time", Object{"now": now}), "malformed")
	}
	a.isRefusal(a.control(http.MethodPut, "/time", Object{}), "malformed")
	same(t, "the same time", a.controlled(http.MethodPut, "/time", Object{"now": "2027-03-22T08:00:00Z"}), Object{"now": "2027-03-22T08:00:00Z"})
	same(t, "a second on", a.controlled(http.MethodPut, "/time", Object{"now": "2027-03-22T08:00:01Z"}), Object{"now": "2027-03-22T08:00:01Z"})
}

// A time with a year of five digits can't be written down; it once left the app unable to answer.
func TestTheTimeEndsWithTheYear9998(t *testing.T) {
	a := start(t)
	a.book(a.oneWay("light", "SL 1", "2027-04-07", 1), "hold", ann)
	before := a.state()
	for _, now := range []string{"9999-12-31T23:59:00-10:00", "9999-12-31T23:59:00Z", "9999-01-01T00:00:00Z"} {
		a.isRefusal(a.control(http.MethodPut, "/time", Object{"now": now}), "malformed")
	}
	last := flight("SL 99", "BER", "LIS", "09:00", 220, 10000)
	last["first_day"], last["last_day"] = "9999-12-30", "9999-12-31"
	data := small()
	data["flights"] = []Object{last}
	a.isRefusal(a.control(http.MethodPost, "/reset", data), "malformed")
	stay := Object{"hotel": "sol", "room": "double", "rooms": 1, "guests": 1, "check_in": "9999-01-01", "check_out": "9999-01-02"}
	for what, value := range map[string]any{
		"busy_days":            Object{"9999-01-01": 5},
		"seats_sold_to_others": []Object{{"traveller": ben, "flight": "SL 1", "day": "9999-01-01", "seats": 1}},
		"rooms_sold_to_others": []Object{{"traveller": ben, "hotel": "sol", "room": "double", "check_in": "9999-01-01", "check_out": "9999-01-02", "rooms": 1}},
		"so_far": []Object{{
			"at": "2027-03-20T08:00:00Z", "do": "book", "booking": "SKY-20000", "fare": "prepaid", "travellers": []string{ann},
			"payment": "card", "stay": stay,
		}},
	} {
		data := small()
		data[what] = value
		reply := a.control(http.MethodPost, "/reset", data)
		a.isRefusal(reply, "malformed")
		if message := string(text(t, reply.Body)); !strings.Contains(message, "after the year 9998") {
			t.Error(what, message)
		}
	}
	same(t, "the data", a.state(), before)
	a.forward("9998-12-31T23:59:59Z")
	a.rooms("9999-01-01", "9999-01-03", 1)
}

func TestResetPutsEverythingBack(t *testing.T) {
	a, box := start(t), inbox(t)
	fresh := a.state()
	play := func() string {
		a.listen(box.URL, allEvents...)
		order := a.order(a.oneWay("light", "SL 1", "2027-04-07", 1), "hold", ann)
		order["request_id"] = "one"
		a.good(http.MethodPost, "/bookings", order)
		a.happen("hotel_full", Object{"hotel": "sol", "check_in": "2027-04-07", "check_out": "2027-04-09"})
		a.delay("SL 1", "2027-04-07", 30)
		a.forward("2027-03-24T08:00:00Z")
		a.settled()
		return a.state()
	}
	first := play()
	same(t, "with no body", a.controlled(http.MethodPost, "/reset", nil), Object{"now": "2027-03-22T08:00:00Z"})
	same(t, "the data", a.state(), fresh)
	same(t, "deliveries", a.settled(), []Object{})
	same(t, "searches", a.call(http.MethodGet, "/searches/search_1", nil).Status, http.StatusNotFound)
	same(t, "the same again, with the same ids", play(), first)
	a.reset(nil)
	a.restart()
	same(t, "after a restart", a.state(), fresh)
}

func TestResetRefusesImpossibleData(t *testing.T) {
	a := start(t)
	a.book(a.oneWay("light", "SL 1", "2027-04-07", 1), "card", ann)
	before := a.state()
	step := func(changes Object) []Object {
		one := Object{
			"at": "2027-03-20T08:00:00Z", "do": "book", "booking": "SKY-20000", "fare": "light", "travellers": names(2),
			"payment": "card", "total_cents": 20000, "flights": []Object{{"flight": "SL 1", "day": "2027-04-07"}},
		}
		for field, value := range changes {
			one[field] = value
		}
		return []Object{one}
	}
	a.reset(Object{"so_far": step(nil)})
	a.reset(nil)
	a.book(a.oneWay("light", "SL 1", "2027-04-07", 1), "card", ann)
	for what, changes := range map[string]Object{
		"an unknown field":        {"colour": "red"},
		"a wrong total":           {"so_far": step(Object{"total_cents": 19999})},
		"too many seats":          {"so_far": step(Object{"travellers": names(4), "total_cents": 40000})},
		"a flight that has left":  {"so_far": step(Object{"at": "2027-03-20T08:00:00Z", "flights": []Object{{"flight": "SL 1", "day": "2027-03-19"}}})},
		"no such flight":          {"so_far": step(Object{"flights": []Object{{"flight": "SL 99", "day": "2027-04-07"}}})},
		"paid at a hotel":         {"so_far": step(Object{"payment": "at_hotel"})},
		"numbers that go down":    {"so_far": append(step(nil), step(Object{"booking": "SKY-19999", "travellers": names(1), "total_cents": 10000})...)},
		"more sold than there is": {"seats_sold_to_others": []Object{{"traveller": ben, "flight": "SL 1", "day": "2027-04-07", "seats": 4}}},
	} {
		t.Run(what, func(t *testing.T) {
			data := small()
			for field, value := range changes {
				data[field] = value
			}
			if reply := a.control(http.MethodPost, "/reset", data); reply.Status < 400 || reply.Status >= 500 {
				t.Error(reply)
			}
			same(t, "the data", a.state(), before)
		})
	}
}

// The API sells such a trip, so the starting data can have one.
func TestResetTakesATripHomeFromTheCitysOtherAirport(t *testing.T) {
	a := start(t)
	a.reset(Object{
		"flights": []Object{flight("SL 11", "BER", "LHR", "09:00", 120, 10000), flight("SL 12", "LGW", "BER", "09:00", 120, 10000)},
		"so_far": []Object{{
			"at": "2027-03-20T08:00:00Z", "do": "book", "booking": "SKY-20000", "fare": "light", "travellers": []string{ann},
			"payment": "card", "flights": []Object{{"flight": "SL 11", "day": "2027-04-07"}, {"flight": "SL 12", "day": "2027-04-09"}},
		}},
	})
	same(t, "home from", dig(t, a.get("SKY-20000"), "flights", 1, "from", "code"), "LGW")
}

// Local is a name that Go knows, for the zone of the machine: the same data would differ between two.
func TestResetRefusesTheMachinesOwnTimeZone(t *testing.T) {
	a := start(t)
	before, now, city := a.state(), small(), small()
	now["now"] = Object{"local": "2027-03-22T09:00:00", "time_zone": "Local"}
	city["cities"] = append(city["cities"].([]Object), Object{"name": "Oslo", "time_zone": "Local"})
	for _, data := range []Object{now, city} {
		a.isRefusal(a.control(http.MethodPost, "/reset", data), "malformed")
		same(t, "the data", a.state(), before)
	}
}

func TestARestartKeepsEverything(t *testing.T) {
	a, box := start(t), inbox(t)
	a.listen(box.URL, allEvents...)
	a.book(a.roundTrip("light", "SL 1", "2027-04-07", "SL 2", "2027-04-09", 1), "card", ann)
	a.book(a.oneWay("flex", "SL 1", "2027-04-07", 1), "hold", ben)
	offer := a.newFlight("SKY-10001", "home", "SL 4", "2027-04-09")
	a.delay("SL 2", "2027-04-09", 200)
	a.happen("seats_sold", Object{"flight": "SL 3", "day": "2027-04-07", "seats": 2})
	a.happen("hotel_full", Object{"hotel": "sol", "check_in": "2027-04-07", "check_out": "2027-04-09"})
	a.forward("2027-03-22T08:20:00Z")
	a.good(http.MethodPost, "/flight-searches", Object{"from": "BER", "to": "LIS", "day": "2027-04-07", "passengers": 1})
	a.settled()
	before := a.state()
	a.restart()
	same(t, "the data", a.state(), before)
	same(t, "the search still runs", a.good(http.MethodGet, "/searches/search_4", nil)["status"], "running")
	a.clock.Move(2 * time.Second)
	same(t, "and is done", a.good(http.MethodGet, "/searches/search_4", nil)["status"], "done")
	same(t, "the offer is as good", paid(a.change("SKY-10001", offer)), []string{"charge 19000 booking"})
	same(t, "seats sold to others", a.oneWay("light", "SL 3", "2027-04-07", 1)["left"], 1)
	a.forward("2027-03-23T08:00:00Z")
	a.settled()
	got := box.wait(t, 2)
	same(t, "the hold ends and is told", []any{got[1].Body["type"], a.get("SKY-10002")["status"]}, []string{"hold.expired", "expired"})
}
