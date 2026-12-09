package tests

import (
	"fmt"
	"math/rand/v2"
	"net/http"
	"slices"
	"sort"
	"testing"
	"time"
)

// Player does random things to an app and to the model of it, and compares them after each.
type Player struct {
	*App
	model  *Model
	random *rand.Rand
	split  bool
	wishes []*Wish
	last   func() // sends the last accepted request again
	done   map[string]int
	log    []string
	first  string // the text of GET /changes before the action
}

// crowded is a world where things collide: few seats and rooms, two weeks and prices that differ by day.
func crowded() Object {
	world := small()
	for at, one := range world["flights"].([]Object) {
		one["percent"], one["sold"] = Object{"friday": 10, "sunday": -5, "wednesday": 20}, []int{0, at % 3, 1, 0}
	}
	for _, hotel := range world["hotels"].([]Object) {
		hotel["percent"] = Object{"friday": 15, "saturday": 20}
	}
	world["flights"].([]Object)[1]["cents"] = Object{"light": 3000, "standard": 5000, "flex": 20000}
	world["busy_days"] = Object{"2027-03-26": 30, "2027-03-29": 25}
	world["hotels"].([]Object)[1]["rooms"] = []Object{room("double", 2, 3, 16000), room("family", 4, 1, 22000)}
	return world
}

func player(t testing.TB, seed uint64, split bool) *Player {
	t.Helper()
	a := start(t)
	a.reset(crowded())
	now := time.Date(2027, 3, 22, 8, 0, 0, 0, time.UTC)
	return &Player{
		App: a, model: model(t, text(t, crowded()), now), random: rand.New(rand.NewPCG(seed, 7)), split: split, done: map[string]int{},
	}
}

func (p *Player) one(of ...string) string { return of[p.random.IntN(len(of))] }

// day is most often one of the next ten.
func (p *Player) day() string {
	return plus(p.model.Now.Format(time.DateOnly), p.random.IntN(11)-p.random.IntN(40)/39)
}

func (p *Player) trip() *Trip {
	if len(p.model.Trips) == 0 {
		return nil
	}
	if recent := len(p.model.Trips) - 8; recent > 0 && p.random.IntN(4) > 0 {
		return p.model.Trips[recent+p.random.IntN(8)]
	}
	return p.model.Trips[p.random.IntN(len(p.model.Trips))]
}

// expect compares the answer with the model's code, where an empty one means that it worked.
func (p *Player) expect(what string, reply Reply, code string) {
	p.t.Helper()
	p.log = append(p.log, fmt.Sprintf("%s %s -> %s", p.model.Now.Format(time.RFC3339), what, code))
	p.done[code]++
	if code != "" {
		p.isRefusal(reply, code)
		same(p.t, "the data after a refusal", string(text(p.t, p.controlled(http.MethodGet, "/changes", nil))), p.first)
	} else if reply.Status >= 300 {
		p.fail("%s: wanted it to work, got %v", what, reply.Body)
	}
}

func (p *Player) fail(form string, values ...any) {
	p.t.Helper()
	p.t.Fatalf(form+"\nthe last steps: %q", append(values, p.log[max(0, len(p.log)-25):])...)
}

// search starts a search and compares its offers. Only a change search may give equal prices in any order.
func (p *Player) search(path string, body Object, code string, want []*Wish) {
	p.t.Helper()
	reply := p.call(http.MethodPost, path, body)
	p.expect(fmt.Sprint(path, body), reply, code)
	if code != "" {
		return
	}
	p.clock.Move(2 * time.Second)
	offers := p.good(http.MethodGet, "/searches/"+reply.Body["id"].(string), nil)["offers"].([]any)
	if len(offers) != len(want) {
		p.fail("%s %v: %d offers, wanted %d", path, body, len(offers), len(want))
	}
	if path == "/change-searches" {
		p.matchChanges(offers, want)
		return
	}
	for at, one := range offers {
		if got := offered(p.t, one.(Object)); got != wished(want[at]) {
			p.fail("offer %d: got %s, wanted %s", at, got, wished(want[at]))
		}
		want[at].ID = one.(Object)["id"].(string)
	}
	for range min(3, len(want)) {
		p.wishes = append(p.wishes, want[p.random.IntN(len(want))])
	}
}

func (p *Player) matchChanges(offers []any, want []*Wish) {
	p.t.Helper()
	before := 0.0
	for _, wish := range want {
		fee, difference, _ := p.model.changeCost(wish.Trip, wish)
		for _, one := range offers {
			fits := wish.Stay != nil
			for _, part := range one.(Object)["flights"].([]any) {
				leg := part.(Object)
				fits = fits || leg["direction"] == []string{"out", "home"}[wish.Which] && fmt.Sprintf("%v on %v", leg["flight"], leg["day"]) == wish.Legs[0].key()
			}
			if fits {
				wish.ID = one.(Object)["id"].(string)
				same(p.t, "fee", dig(p.t, one, "change", "fee_cents"), fee)
				same(p.t, "charge or refund", cost(p.t, one.(Object)["change"]), fee+difference)
			}
		}
		if wish.ID == "" {
			p.fail("no offer for %s", wished(wish))
		}
		p.wishes = append(p.wishes, wish)
	}
	for _, one := range offers {
		total := dig(p.t, one, "total_cents").(float64)
		if total < before {
			p.fail("offers are not cheapest first: %v", offers)
		}
		before = total
	}
}

func (p *Player) searchFlights() {
	from, to := p.one("Berlin", "BER", "LIS"), p.one("Lisbon", "London", "JFK", "ber", "LGW")
	day, back, people := p.day(), "", 1+p.random.IntN(3)
	body := Object{"from": from, "to": to, "day": day, "passengers": people}
	if p.random.IntN(2) == 0 {
		back = plus(day, p.random.IntN(4)-p.random.IntN(20)/19)
		body["return_day"] = back
	}
	m := p.model
	switch {
	case m.cityOf(from) == m.cityOf(to):
		p.search("/flight-searches", body, "bad_place", nil)
	case day < m.today(from) || (back != "" && back < day):
		p.search("/flight-searches", body, "bad_day", nil)
	default:
		p.search("/flight-searches", body, "", m.flightWishes(from, to, day, back, people))
	}
}

func (p *Player) searchRooms() {
	checkIn := p.day()
	checkOut, guests, rooms := plus(checkIn, p.random.IntN(5)), 1+p.random.IntN(3), 1+p.random.IntN(2)
	body, code := Object{"city": "LIS", "check_in": checkIn, "check_out": checkOut, "guests": guests, "rooms": rooms}, ""
	if checkIn < p.model.today("Lisbon") || checkOut <= checkIn {
		code = "bad_day"
	} else if rooms > guests {
		code = "bad_guests"
	}
	p.search("/hotel-searches", body, code, p.model.stayWishes("Lisbon", checkIn, checkOut, guests, rooms))
}

func (p *Player) searchChanges() {
	trip := p.trip()
	if trip == nil {
		return
	}
	if trip.Stay != nil {
		checkIn := plus(trip.Stay.CheckIn, p.random.IntN(5)-2)
		checkOut := plus(checkIn, p.random.IntN(5))
		want, code := p.model.stayChanges(trip, checkIn, checkOut)
		p.search("/change-searches", staying(trip.ID, checkIn, checkOut), code, want)
		return
	}
	which := p.random.IntN(2)
	day := plus(trip.Legs[min(which, len(trip.Legs)-1)].Day, p.random.IntN(21)-8)
	want, code := p.model.flightChanges(trip, which, day)
	p.search("/change-searches", moving(trip.ID, []string{"out", "home"}[which], day), code, want)
}

func (p *Player) wish(forChange bool) *Wish {
	found := []*Wish{}
	for _, one := range p.wishes[max(0, len(p.wishes)-40):] {
		if (one.Trip != nil) == forChange || p.random.IntN(60) == 0 {
			found = append(found, one)
		}
	}
	if len(found) == 0 {
		return nil
	}
	return found[max(0, len(found)-1-p.random.IntN(8))]
}

func (p *Player) bookOne() {
	wish := p.wish(false)
	if wish == nil {
		return
	}
	people, payment := wish.People, p.one("card", "card", "hold", "hold", "at_hotel")
	if p.random.IntN(20) == 0 {
		people = min(people+1, 9)
	}
	body := p.order(Object{"id": wish.ID}, payment, names(people)...)
	p.ask("/bookings", body, p.model.book(wish, names(people), payment))
}

func (p *Player) changeOne() {
	wish := p.wish(true)
	if wish == nil {
		return
	}
	trip := wish.Trip
	if trip == nil || p.random.IntN(15) == 0 {
		trip = p.trip()
	}
	if trip != nil {
		p.ask("/bookings/"+trip.ID+"/change", p.changeTo(Object{"id": wish.ID}), p.model.change(trip, wish))
	}
}

// ask sends a request with a request id, and keeps it to be sent again.
func (p *Player) ask(path string, body Object, code string) {
	p.t.Helper()
	reply := p.call(http.MethodPost, path, body)
	p.expect(fmt.Sprint(path, body), reply, code)
	if code == "" {
		id := reply.Body["id"].(string)
		p.last = func() { same(p.t, "the same request again", p.good(http.MethodPost, path, body), p.get(id)) }
	}
}

func (p *Player) confirmOrCancel() {
	trip := p.trip()
	if trip == nil {
		return
	}
	if p.random.IntN(2) == 0 {
		payment := p.one("card", "at_hotel")
		p.expect("confirm "+trip.ID, p.call(http.MethodPost, "/bookings/"+trip.ID+"/confirm", Object{"payment": payment}), p.model.tryConfirm(trip, payment))
		return
	}
	p.expect("cancel "+trip.ID, p.call(http.MethodPost, "/bookings/"+trip.ID+"/cancel", nil), p.model.cancel(trip))
}

// limits are the moments still to come at which something of a trip ends.
func (p *Player) limits() []time.Time {
	found := []time.Time{}
	for _, trip := range p.model.Trips {
		if !trip.takes() {
			continue
		}
		if trip.Status == "held" {
			found = append(found, *trip.Until)
		}
		if trip.Stay != nil {
			found = append(found, p.model.freeUntil(trip.Stay), p.model.stayCloses(trip.Stay))
		}
		for _, leg := range trip.Legs {
			found = append(found, p.model.leaves(leg).Add(-time.Hour), p.model.leaves(leg))
		}
	}
	found = slices.DeleteFunc(found, func(at time.Time) bool { return !at.After(p.model.Now.Add(time.Second)) })
	sort.Slice(found, func(a, b int) bool { return found[a].Before(found[b]) })
	return found
}

// wait moves the clock a little, or to a limit or the second before it.
func (p *Player) wait() {
	to := p.model.Now.Add(time.Duration(1+p.random.IntN(1500)) * time.Second)
	if limits := p.limits(); len(limits) > 0 && p.random.IntN(2) == 0 {
		to = limits[p.random.IntN(min(4, len(limits)))].Add(-time.Duration(p.random.IntN(2)) * time.Second)
	}
	if p.split {
		step := to.Sub(p.model.Now) / 5
		for count := 1; count < 5; count++ {
			p.App.forward(p.model.Now.Add(time.Duration(count) * step).Truncate(time.Second).Format(time.RFC3339))
		}
	}
	p.App.forward(to.Format(time.RFC3339))
	p.model.forward(to)
	p.log = append(p.log, "time "+to.Format(time.RFC3339))
}

func (p *Player) outside() {
	m := p.model
	flights := m.World.Flights
	leg := Leg{Pattern: &flights[p.random.IntN(len(flights))], Day: p.day()}
	if trip := p.trip(); trip != nil && trip.Stay == nil && p.random.IntN(3) > 0 {
		leg = trip.Legs[p.random.IntN(len(trip.Legs))]
	}
	body := Object{"flight": leg.Pattern.Flight, "day": leg.Day}
	var code string
	switch p.random.IntN(6) {
	case 0, 1, 2:
		minutes := []int{5, 60, 179, 180, 240, 1440}[p.random.IntN(6)]
		body["name"], body["minutes"] = "flight_delayed", minutes
		code = m.disrupt(leg, minutes)
	case 3:
		body["name"] = "flight_cancelled"
		code = m.disrupt(leg, 0)
	case 4:
		seats := 1 + p.random.IntN(2)
		body["name"], body["seats"] = "seats_sold", seats
		code = m.sellSeats(leg, seats)
	default:
		at := p.random.IntN(len(m.World.Hotels))
		from := plus(m.today("Lisbon"), 1+p.random.IntN(9))
		body = Object{"name": "hotel_full", "hotel": m.World.Hotels[at].ID, "check_in": from, "check_out": plus(from, 1)}
		code = m.fill(&m.World.Hotels[at], from, plus(from, 1))
	}
	p.expect(fmt.Sprint(body), p.control(http.MethodPost, "/happen", body), code)
}

func (p *Player) step() {
	p.first = string(text(p.t, p.controlled(http.MethodGet, "/changes", nil)))
	switch choice := p.random.IntN(100); {
	case choice < 16:
		p.searchFlights()
	case choice < 26:
		p.searchRooms()
	case choice < 42:
		p.searchChanges()
	case choice < 60:
		p.bookOne()
	case choice < 72:
		p.changeOne()
	case choice < 82:
		p.confirmOrCancel()
	case choice < 89:
		p.wait()
	case choice < 96:
		p.outside()
	case choice < 98:
		if p.last != nil {
			p.last()
		}
	default:
		p.restart()
	}
	p.holds()
}

// holds checks what must always hold, and every booking against the model.
func (p *Player) holds() {
	p.t.Helper()
	m := p.model
	want, got := []Object{}, []Object{}
	trips := slices.Clone(m.Trips)
	sort.SliceStable(trips, func(a, b int) bool { return m.starts(trips[a]).Before(m.starts(trips[b])) })
	for _, trip := range trips {
		want = append(want, m.view(trip))
	}
	all := p.good(http.MethodGet, "/bookings", nil)["bookings"].([]any)
	for _, one := range all {
		got = append(got, seen(p.t, one.(Object)))
		p.sound(one.(Object))
	}
	for at := range max(len(got), len(want)) {
		if at >= len(got) || at >= len(want) || string(text(p.t, got[at])) != string(text(p.t, want[at])) {
			p.fail("booking %d\ngot    %s\nwanted %s", at, text(p.t, got[min(at, len(got)-1)]), text(p.t, want[min(at, len(want)-1)]))
		}
	}
	p.changesAreAll(all)
	p.nothingIsOversold(all)
}

// sound checks one booking by itself: 2 to 5 of what must always hold.
func (p *Player) sound(booking Object) {
	p.t.Helper()
	sum, fees := 0.0, true
	for _, one := range booking["payments"].([]any) {
		payment := one.(Object)
		if payment["kind"] == "charge" {
			sum += payment["cents"].(float64)
		} else {
			sum -= payment["cents"].(float64)
		}
		fees = fees && payment["kind"] == "charge" && payment["for"] != "booking"
	}
	legs, isHeld := booking["flights"].([]any), booking["status"] == "held"
	onTime := len(legs) == 2 && booking["status"] == "confirmed" && dig(p.t, legs, 0, "status") == "on_time" && dig(p.t, legs, 1, "status") == "on_time"
	switch {
	case isHeld && booking["held_until_utc"].(string) <= p.model.Now.Format(time.RFC3339):
		p.fail("held too long: %v", booking)
	case sum != booking["paid_cents"] || sum < 0:
		p.fail("the payments do not add up: %v", booking)
	case booking["status"] == "expired" && len(booking["payments"].([]any)) > 0:
		p.fail("an expired hold was paid: %v", booking)
	case booking["status"] == "confirmed" && booking["payment"] == "at_hotel" && !fees:
		p.fail("more than fees was charged: %v", booking)
	case onTime && dig(p.t, legs, 1, "departs_utc").(string) <= dig(p.t, legs, 0, "arrives_utc").(string):
		p.fail("home leaves before out arrives: %v", booking)
	}
}

// changesAreAll builds the bookings from GET /changes alone: the starting data has none.
func (p *Player) changesAreAll(bookings []any) {
	p.t.Helper()
	records := map[any]any{}
	list, _ := p.controlled(http.MethodGet, "/changes", nil)["changes"].([]any)
	for _, one := range list {
		if dig(p.t, one, "kind") == "booking" {
			records[dig(p.t, one, "id")] = dig(p.t, one, "after")
		}
	}
	same(p.t, "bookings in the changes", len(records), len(bookings))
	for _, one := range bookings {
		record := records[dig(p.t, one, "id")]
		for _, name := range []string{"status", "fare", "travellers", "payment", "payments", "held_until_utc", "history"} {
			same(p.t, name+" in the changes", dig(p.t, record, name), dig(p.t, one, name))
		}
	}
}

// nothingIsOversold counts the app's own bookings and sales against the seats and rooms there are.
func (p *Player) nothingIsOversold(bookings []any) {
	p.t.Helper()
	taken := map[string]int{}
	for _, one := range bookings {
		if status := dig(p.t, one, "status"); status != "held" && status != "confirmed" {
			continue
		}
		for _, leg := range dig(p.t, one, "flights").([]any) {
			taken[fmt.Sprintf("%v on %v", dig(p.t, leg, "flight"), dig(p.t, leg, "day"))] += len(dig(p.t, one, "travellers").([]any))
		}
		if stay := dig(p.t, one, "stay"); stay != nil {
			for _, night := range between(dig(p.t, stay, "check_in").(string), dig(p.t, stay, "check_out").(string)) {
				taken[fmt.Sprintf("%v%v%s", dig(p.t, stay, "hotel", "id"), dig(p.t, stay, "room"), night)] += int(dig(p.t, stay, "rooms").(float64))
			}
		}
	}
	list, _ := p.controlled(http.MethodGet, "/changes", nil)["changes"].([]any)
	for _, one := range list {
		if dig(p.t, one, "kind") != "sale" {
			continue
		}
		sale := dig(p.t, one, "after").(Object)
		if sale["flight"] != nil {
			taken[fmt.Sprintf("%v on %v", sale["flight"], sale["day"])] += int(sale["seats"].(float64))
			continue
		}
		for _, night := range between(sale["check_in"].(string), sale["check_out"].(string)) {
			taken[fmt.Sprintf("%v%v%s", sale["hotel"], sale["room"], night)] += int(sale["rooms"].(float64))
		}
	}
	for day := "2027-03-22"; day < "2027-05-01"; day = plus(day, 1) {
		for _, one := range p.model.World.Flights {
			if count := taken[one.Flight+" on "+day]; count+listed(one.Sold, one.SoldOn, day) > one.Seats {
				p.fail("%s on %s has sold %d", one.Flight, day, count)
			}
		}
		for _, inn := range p.model.World.Hotels {
			for _, kind := range inn.Rooms {
				if count := taken[inn.ID+kind.Type+day]; count+listed(kind.Sold, kind.SoldOn, day) > kind.Count {
					p.fail("%s %s on %s has sold %d", inn.ID, kind.Type, day, count)
				}
			}
		}
	}
}

// 40 games of 150 actions each, always the same ones.
func TestRandomActionsAgainstTheModel(t *testing.T) {
	done := make(chan map[string]int, 40)
	t.Run("games", func(t *testing.T) {
		for seed := range uint64(40) {
			t.Run(fmt.Sprint(seed), func(t *testing.T) {
				t.Parallel()
				p := player(t, seed, false)
				for range 150 {
					p.step()
				}
				done <- p.done
			})
		}
	})
	close(done)
	all := map[string]int{}
	for one := range done {
		for code, count := range one {
			all[code] += count
		}
	}
	t.Log("answers:", all)
	for _, code := range []string{"", "sold_out", "closed", "offer_expired", "already_cancelled", "hold_expired", "not_confirmed", "not_held", "not_changeable", "wrong_kind", "wrong_offer", "bad_day"} {
		if all[code] < 5 {
			t.Errorf("%q came only %d times, so the games say little about it", code, all[code])
		}
	}
}

// The same game again, and once more with each move of the clock in five steps.
func TestTheSameActionsAndAnySizeOfTimeStepGiveTheSameData(t *testing.T) {
	for seed := range uint64(5) {
		results := []string{}
		for _, split := range []bool{false, false, true} {
			p := player(t, 100+seed, split)
			for range 200 {
				p.step()
			}
			results = append(results, p.state())
		}
		same(t, "the same actions", results[1], results[0])
		same(t, "many small steps of time", results[2], results[0])
	}
}
