package tests

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

// Pattern is a flight of the data, as RULES.md describes it.
type Pattern struct {
	Flight, From, To, Departs string
	Minutes, Seats            int
	Weekdays                  []string
	First                     string `json:"first_day"`
	Last                      string `json:"last_day"`
	Cents, Percent            map[string]int
	Sold                      []int
	SoldOn                    map[string]int `json:"sold_on"`
}

// Inn is a hotel of the data.
type Inn struct {
	ID, Name, City string
	FreeDays       int `json:"free_days"`
	Percent        map[string]int
	Rooms          []Kind
}

// Kind is a type of room.
type Kind struct {
	Type                 string
	Sleeps, Count, Cents int
	Sold                 []int
	SoldOn               map[string]int `json:"sold_on"`
}

// World is the starting data without the user's bookings.
type World struct {
	Cities []struct {
		Name string
		Zone string `json:"time_zone"`
	}
	Airports  []struct{ Code, City string }
	BusyDays  map[string]int `json:"busy_days"`
	Flights   []Pattern
	Hotels    []Inn
	SeatsSold []struct {
		Flight, Day string
		Seats       int
	} `json:"seats_sold_to_others"`
	RoomsSold []struct {
		Hotel, Room string
		CheckIn     string `json:"check_in"`
		CheckOut    string `json:"check_out"`
		Rooms       int
	} `json:"rooms_sold_to_others"`
}

// Leg is one flight of a trip with its price for one person.
type Leg struct {
	Pattern *Pattern
	Day     string
	Cents   int
}

// Days is a stay with the price of each night for one room.
type Days struct {
	Inn             *Inn
	Kind            *Kind
	Rooms, Guests   int
	CheckIn, Checks string
	Nights          []int
}

// Wish is an offer: what would be booked, or what a trip would become.
type Wish struct {
	Fare    string
	People  int
	Legs    []Leg
	Stay    *Days
	At      time.Time
	ID      string
	Trip    *Trip
	Changes int
	Which   int
}

// Trip is a booking.
type Trip struct {
	ID, Status, Fare string
	Payment          any
	Names            []string
	Legs             []Leg
	Stay             *Days
	Until            *time.Time
	Payments         []Object
	History          []Object
	Changes          int
}

// Model is the app's rules once more, written from RULES.md and as simply as they allow.
type Model struct {
	World    World
	Now      time.Time
	Delays   map[string]int
	Grounded map[string]bool
	Taken    map[string]int
	Trips    []*Trip
	payments int
}

var (
	changeFees = map[string]int{"light": 7500, "standard": 4000, "flex": 0}
	cancelFees = map[string]int{"standard": 6000, "flex": 0}
	fareOrder  = []string{"light", "standard", "flex", "free_cancel", "prepaid"}
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func model(t testing.TB, data []byte, now time.Time) *Model {
	t.Helper()
	m := &Model{Now: now, Delays: map[string]int{}, Grounded: map[string]bool{}, Taken: map[string]int{}}
	if err := json.Unmarshal(data, &m.World); err != nil {
		t.Fatal(err)
	}
	for _, sale := range m.World.SeatsSold {
		m.Taken[sale.Flight+" on "+sale.Day] += sale.Seats
	}
	for _, sale := range m.World.RoomsSold {
		for _, night := range between(sale.CheckIn, sale.CheckOut) {
			m.Taken[sale.Hotel+sale.Room+night] += sale.Rooms
		}
	}
	return m
}

func date(day string) time.Time {
	at, err := time.Parse(time.DateOnly, day)
	check(err)
	return at
}

func plus(day string, days int) string { return date(day).AddDate(0, 0, days).Format(time.DateOnly) }

func between(from, to string) []string {
	found := []string{}
	for day := from; day < to; day = plus(day, 1) {
		found = append(found, day)
	}
	return found
}

func weekday(day string) string { return strings.ToLower(date(day).Weekday().String()) }

func listed(sold []int, on map[string]int, day string) int {
	if count, named := on[day]; named {
		return count
	}
	return sold[int(date(day).Unix()/86400)%len(sold)]
}

func (m *Model) cityOf(place string) string {
	for _, one := range m.World.Airports {
		if strings.EqualFold(one.Code, place) {
			return one.City
		}
	}
	for _, one := range m.World.Cities {
		if strings.EqualFold(one.Name, place) {
			return one.Name
		}
	}
	return ""
}

func (m *Model) local(day, clock, place string) time.Time {
	for _, one := range m.World.Cities {
		if one.Name == m.cityOf(place) {
			zone, err := time.LoadLocation(one.Zone)
			check(err)
			at, err := time.ParseInLocation("2006-01-02 15:04", day+" "+clock, zone)
			check(err)
			return at
		}
	}
	panic("no city " + place)
}

func (m *Model) today(place string) string {
	return m.Now.In(m.local("2027-01-01", "00:00", place).Location()).Format(time.DateOnly)
}

func (l Leg) key() string { return l.Pattern.Flight + " on " + l.Day }

func (m *Model) planned(l Leg) time.Time {
	return m.local(l.Day, l.Pattern.Departs, l.Pattern.From).UTC()
}

func (m *Model) leaves(l Leg) time.Time {
	return m.planned(l).Add(time.Duration(m.Delays[l.key()]) * time.Minute)
}

func (m *Model) arrives(l Leg) time.Time {
	return m.leaves(l).Add(time.Duration(l.Pattern.Minutes) * time.Minute)
}

func (m *Model) inTime(l Leg) bool { return m.Now.Before(m.leaves(l).Add(-time.Hour)) }

// bookable is open for new travellers; open is open for those who have it (rule 46).
func (m *Model) bookable(l Leg) bool { return !m.Grounded[l.key()] && m.inTime(l) }

func (m *Model) open(l Leg) bool { return m.Grounded[l.key()] || m.inTime(l) }

func (m *Model) disrupted(l Leg) bool { return m.Grounded[l.key()] || m.Delays[l.key()] >= 180 }

func (t *Trip) takes() bool { return t.Status == "held" || t.Status == "confirmed" }

func (m *Model) seats(l Leg) int {
	free := l.Pattern.Seats - listed(l.Pattern.Sold, l.Pattern.SoldOn, l.Day) - m.Taken[l.key()]
	for _, trip := range m.Trips {
		for _, leg := range trip.Legs {
			if trip.takes() && leg.key() == l.key() {
				free -= len(trip.Names)
			}
		}
	}
	return free
}

// free is the number of rooms left on the fullest night, without counting one trip's own.
func (m *Model) free(stay *Days, but *Trip) int {
	least := stay.Kind.Count
	for _, night := range between(stay.CheckIn, stay.Checks) {
		least = min(least, m.freeOn(stay.Inn, stay.Kind, night, but))
	}
	return least
}

func (m *Model) freeOn(inn *Inn, kind *Kind, night string, but *Trip) int {
	free := kind.Count - listed(kind.Sold, kind.SoldOn, night) - m.Taken[inn.ID+kind.Type+night]
	for _, trip := range m.Trips {
		if trip != but && trip.takes() && trip.Stay != nil && trip.Stay.Inn == inn && trip.Stay.Kind == kind && trip.Stay.CheckIn <= night && night < trip.Stay.Checks {
			free -= trip.Stay.Rooms
		}
	}
	return free
}

func (m *Model) stayCloses(s *Days) time.Time { return m.local(s.CheckIn, "18:00", s.Inn.City).UTC() }

func (m *Model) freeUntil(s *Days) time.Time {
	return m.local(plus(s.CheckIn, -s.Inn.FreeDays), "18:00", s.Inn.City).UTC()
}

func (s *Days) total() int {
	sum := 0
	for _, cents := range s.Nights {
		sum += cents * s.Rooms
	}
	return sum
}

func total(legs []Leg, stay *Days, people int) int {
	if stay != nil {
		return stay.total()
	}
	sum := 0
	for _, leg := range legs {
		sum += leg.Cents * people
	}
	return sum
}

func (t *Trip) total() int { return total(t.Legs, t.Stay, len(t.Names)) }

// legs are the flights of a day between two places, in one fare.
func (m *Model) legs(from, to, day, fare string) []Leg {
	found := []Leg{}
	at := func(place, code string) bool {
		return strings.EqualFold(place, code) || strings.EqualFold(place, m.cityOf(code))
	}
	for which := range m.World.Flights {
		one := &m.World.Flights[which]
		if at(from, one.From) && at(to, one.To) && one.First <= day && day <= one.Last && slices.Contains(one.Weekdays, weekday(day)) {
			percent := 100 + one.Percent[weekday(day)] + m.World.BusyDays[day]
			found = append(found, Leg{one, day, one.Cents[fare] * percent / 100})
		}
	}
	return found
}

func (m *Model) sellable(legs []Leg, people int) []Leg {
	return slices.DeleteFunc(legs, func(l Leg) bool { return !m.bookable(l) || m.seats(l) < people })
}

func (m *Model) flightWishes(from, to, day, back string, people int) []*Wish {
	found := []*Wish{}
	for _, fare := range fareOrder[:3] {
		for _, out := range m.sellable(m.legs(from, to, day, fare), people) {
			if back == "" {
				found = append(found, &Wish{Fare: fare, People: people, Legs: []Leg{out}, At: m.Now})
				continue
			}
			for _, home := range m.sellable(m.legs(to, from, back, fare), people) {
				if m.leaves(home).After(m.arrives(out)) {
					found = append(found, &Wish{Fare: fare, People: people, Legs: []Leg{out, home}, At: m.Now})
				}
			}
		}
	}
	sort.SliceStable(found, func(a, b int) bool { return m.before(found[a], found[b]) })
	return found
}

// before is the order of rule 14.
func (m *Model) before(a, b *Wish) bool {
	keys := func(one *Wish) []string {
		found := []string{fmt.Sprintf("%012d", total(one.Legs, one.Stay, one.People))}
		for _, leg := range one.Legs {
			found = append(found, m.leaves(leg).Format(time.RFC3339))
		}
		for _, leg := range one.Legs {
			found = append(found, leg.Pattern.Flight)
		}
		if one.Stay != nil {
			found = append(found, one.Stay.Inn.Name, one.Stay.Inn.ID, one.Stay.Kind.Type)
		}
		return append(found, fmt.Sprint(slices.Index(fareOrder, one.Fare)))
	}
	return slices.Compare(keys(a), keys(b)) < 0
}

func (m *Model) priced(inn *Inn, kind *Kind, fare, checkIn, checkOut string, rooms, guests int) *Days {
	stay := &Days{Inn: inn, Kind: kind, Rooms: rooms, Guests: guests, CheckIn: checkIn, Checks: checkOut}
	for _, night := range between(checkIn, checkOut) {
		percent := 100 + inn.Percent[weekday(night)] + m.World.BusyDays[night]
		if fare == "prepaid" {
			percent -= 15
		}
		stay.Nights = append(stay.Nights, kind.Cents*percent/100)
	}
	return stay
}

func (m *Model) stayWishes(city, checkIn, checkOut string, guests, rooms int) []*Wish {
	found := []*Wish{}
	for at := range m.World.Hotels {
		inn := &m.World.Hotels[at]
		for which := range inn.Rooms {
			kind := &inn.Rooms[which]
			for _, fare := range fareOrder[3:] {
				stay := m.priced(inn, kind, fare, checkIn, checkOut, rooms, guests)
				if inn.City == m.cityOf(city) && m.Now.Before(m.stayCloses(stay)) && rooms*kind.Sleeps >= guests && m.free(stay, nil) >= rooms {
					found = append(found, &Wish{Fare: fare, People: guests, Stay: stay, At: m.Now})
				}
			}
		}
	}
	sort.SliceStable(found, func(a, b int) bool { return m.before(found[a], found[b]) })
	return found
}

func (t *Trip) write(at time.Time, what, about string) {
	t.History = append(t.History, Object{"at": at.Format(time.RFC3339), "what": what, "about": about})
}

// pay writes a charge, or a refund when it is below zero, and nothing for 0.
func (m *Model) pay(t *Trip, cents int, why string) {
	if cents == 0 {
		return
	}
	m.payments++
	kind := "charge"
	if cents < 0 {
		kind, cents = "refund", -cents
	}
	t.Payments = append(t.Payments, Object{
		"id": fmt.Sprintf("pay_%d", m.payments), "at": m.Now.Format(time.RFC3339), "kind": kind, "cents": cents, "for": why,
	})
}

func (m *Model) expired(w *Wish) bool {
	return !m.Now.Before(w.At.Add(30*time.Minute)) || (w.Trip != nil && w.Trip.Changes != w.Changes)
}

// book answers with the code of the first fault, or an empty text.
func (m *Model) book(w *Wish, travellers []string, payment string) string {
	switch {
	case m.expired(w):
		return "offer_expired"
	case w.Trip != nil:
		return "wrong_offer"
	case w.Stay == nil && len(travellers) != w.People, len(travellers) > w.People:
		return "bad_travellers"
	case payment == "at_hotel" && w.Fare != "free_cancel":
		return "bad_payment"
	case w.Stay != nil && !m.Now.Before(m.stayCloses(w.Stay)), slices.ContainsFunc(w.Legs, func(l Leg) bool { return !m.bookable(l) }):
		return "closed"
	case w.Stay != nil && m.free(w.Stay, nil) < w.Stay.Rooms, slices.ContainsFunc(w.Legs, func(l Leg) bool { return m.seats(l) < w.People }):
		return "sold_out"
	}
	trip := &Trip{ID: fmt.Sprintf("SKY-%d", 10001+len(m.Trips)), Fare: w.Fare, Names: travellers, Legs: slices.Clone(w.Legs), Stay: w.Stay, Status: "confirmed"}
	m.Trips = append(m.Trips, trip)
	if payment != "hold" {
		m.confirm(trip, payment)
		return ""
	}
	var closes time.Time
	if w.Stay != nil {
		closes = m.stayCloses(w.Stay)
	} else {
		closes = m.leaves(w.Legs[0]).Add(-time.Hour)
	}
	until := m.Now.Add(24 * time.Hour)
	if closes.Before(until) {
		until = closes
	}
	trip.Status, trip.Until = "held", &until
	trip.write(m.Now, "held", "")
	return ""
}

func (m *Model) confirm(trip *Trip, payment string) {
	trip.Status, trip.Payment = "confirmed", payment
	if payment == "card" {
		m.pay(trip, trip.total(), "booking")
	}
	trip.write(m.Now, "confirmed", "")
}

func (t *Trip) ended() string {
	return map[string]string{"cancelled": "already_cancelled", "expired": "hold_expired"}[t.Status]
}

func (m *Model) tryConfirm(trip *Trip, payment string) string {
	switch {
	case trip.ended() != "":
		return trip.ended()
	case trip.Status == "confirmed":
		return "not_held"
	case payment == "at_hotel" && trip.Fare != "free_cancel":
		return "bad_payment"
	}
	m.confirm(trip, payment)
	return ""
}

// cancelCost is what the card is charged, below zero for a refund, and whether cancelling is possible.
func (m *Model) cancelCost(t *Trip) (int, bool) {
	if t.Status == "held" {
		return 0, true
	}
	if t.Status != "confirmed" {
		return 0, false
	}
	if t.Stay != nil {
		fee := 0
		if !m.Now.Before(m.freeUntil(t.Stay)) {
			fee = t.Stay.Nights[0] * t.Stay.Rooms
		}
		if t.Fare == "prepaid" {
			fee = t.total()
		}
		if t.Payment == "card" {
			fee -= t.total()
		}
		return fee, m.Now.Before(m.stayCloses(t.Stay))
	}
	refund, possible := 0, false
	right := slices.ContainsFunc(t.Legs, func(l Leg) bool { return m.disrupted(l) && m.open(l) })
	for _, leg := range t.Legs {
		if !m.open(leg) {
			continue
		}
		possible = true
		if right {
			refund += leg.Cents
		} else if t.Fare != "light" {
			refund += max(0, leg.Cents-cancelFees[t.Fare])
		}
	}
	return -refund * len(t.Names), possible
}

func (m *Model) cancel(trip *Trip) string {
	if trip.ended() != "" {
		return trip.ended()
	}
	cents, possible := m.cancelCost(trip)
	if !possible {
		return "closed"
	}
	m.pay(trip, cents, "cancellation")
	trip.Status = "cancelled"
	trip.write(m.Now, "cancelled", "")
	return ""
}

func days(from, to string) int { return int(date(to).Sub(date(from)).Hours() / 24) }

// changeCost is the fee, the difference, and the price that the new flight has in the booking.
func (m *Model) changeCost(trip *Trip, w *Wish) (fee, difference, price int) {
	if trip.Stay != nil {
		if !m.Now.Before(m.freeUntil(trip.Stay)) {
			fee = trip.Stay.Nights[0] * trip.Stay.Rooms
		}
		if trip.Payment == "card" {
			difference = w.Stay.total() - trip.total()
		}
		return fee, difference, 0
	}
	old, next, people := trip.Legs[w.Which], w.Legs[0], len(trip.Names)
	difference = next.Cents - old.Cents
	if trip.Fare == "light" {
		difference = max(0, difference)
	}
	if !m.disrupted(old) {
		return changeFees[trip.Fare] * people, difference * people, next.Cents
	}
	if apart := days(old.Day, next.Day); -7 <= apart && apart <= 7 {
		return 0, 0, old.Cents
	}
	return 0, difference * people, next.Cents
}

// changeable is the first fault of a change search before its days, or an empty text.
func (m *Model) changeable(trip *Trip, which int) string {
	switch {
	case trip.ended() != "":
		return trip.ended()
	case trip.Status == "held":
		return "not_confirmed"
	case trip.Stay == nil && which >= len(trip.Legs):
		return "wrong_kind"
	case trip.Fare == "prepaid":
		return "not_changeable"
	case trip.Stay != nil && !m.Now.Before(m.stayCloses(trip.Stay)), trip.Stay == nil && !m.open(trip.Legs[which]):
		return "closed"
	}
	return ""
}

func (m *Model) flightChanges(trip *Trip, which int, day string) ([]*Wish, string) {
	if code := m.changeable(trip, which); code != "" {
		return nil, code
	}
	old, found := trip.Legs[which], []*Wish{}
	if day < m.today(old.Pattern.From) {
		return nil, "bad_day"
	}
	for _, leg := range m.sellable(m.legs(m.cityOf(old.Pattern.From), m.cityOf(old.Pattern.To), day, trip.Fare), len(trip.Names)) {
		legs := slices.Clone(trip.Legs)
		legs[which] = leg
		inOrder := len(legs) == 1 || m.Grounded[legs[1-which].key()] || m.leaves(legs[1]).After(m.arrives(legs[0]))
		if leg.key() != old.key() && inOrder {
			found = append(found, &Wish{Fare: trip.Fare, People: len(trip.Names), Legs: []Leg{leg}, At: m.Now, Trip: trip, Changes: trip.Changes, Which: which})
		}
	}
	return found, ""
}

func (m *Model) stayChanges(trip *Trip, checkIn, checkOut string) ([]*Wish, string) {
	if code := m.changeable(trip, 0); code != "" {
		return nil, code
	}
	old, nights := trip.Stay, days(checkIn, checkOut)
	if checkIn < m.today(old.Inn.City) || nights < 1 || nights > 28 || (checkIn == old.CheckIn && checkOut == old.Checks) {
		return nil, "bad_day"
	}
	stay := m.priced(old.Inn, old.Kind, trip.Fare, checkIn, checkOut, old.Rooms, old.Guests)
	if !m.Now.Before(m.stayCloses(stay)) || m.free(stay, trip) < old.Rooms {
		return nil, ""
	}
	return []*Wish{{Fare: trip.Fare, People: old.Guests, Stay: stay, At: m.Now, Trip: trip, Changes: trip.Changes}}, ""
}

func (m *Model) change(trip *Trip, w *Wish) string {
	switch {
	case trip.ended() != "":
		return trip.ended()
	case trip.Status == "held":
		return "not_confirmed"
	case w.Trip != trip:
		return "wrong_offer"
	case m.expired(w):
		return "offer_expired"
	case trip.Stay != nil && (!m.Now.Before(m.stayCloses(trip.Stay)) || !m.Now.Before(m.stayCloses(w.Stay))):
		return "closed"
	case trip.Stay == nil && (!m.open(trip.Legs[w.Which]) || !m.bookable(w.Legs[0])):
		return "closed"
	case trip.Stay != nil && m.free(w.Stay, trip) < w.Stay.Rooms, trip.Stay == nil && m.seats(w.Legs[0]) < len(trip.Names):
		return "sold_out"
	}
	fee, difference, price := m.changeCost(trip, w)
	m.pay(trip, fee+difference, "change")
	if trip.Stay != nil {
		trip.write(m.Now, "changed", fmt.Sprintf("%s to %s became %s to %s", trip.Stay.CheckIn, trip.Stay.Checks, w.Stay.CheckIn, w.Stay.Checks))
		trip.Stay = w.Stay
	} else {
		trip.write(m.Now, "changed", trip.Legs[w.Which].key()+" to "+w.Legs[0].key())
		trip.Legs[w.Which] = w.Legs[0]
		trip.Legs[w.Which].Cents = price
	}
	trip.Changes++
	return ""
}

func (m *Model) forward(to time.Time) {
	m.Now = to
	for _, trip := range m.Trips {
		if trip.Status == "held" && !to.Before(*trip.Until) {
			trip.Status = "expired"
			trip.write(*trip.Until, "expired", "")
		}
	}
}

// disrupt delays a flight, or cancels it with 0 minutes.
func (m *Model) disrupt(l Leg, minutes int) string {
	if m.Grounded[l.key()] || !m.Now.Before(m.leaves(l)) {
		return "closed"
	}
	if minutes > 0 && minutes <= m.Delays[l.key()] {
		return "malformed"
	}
	if minutes > 0 {
		m.Delays[l.key()] = minutes
	} else {
		m.Grounded[l.key()] = true
	}
	for _, trip := range m.Trips {
		if !trip.takes() || !slices.ContainsFunc(trip.Legs, func(one Leg) bool { return one.key() == l.key() }) {
			continue
		}
		if minutes > 0 {
			trip.write(m.Now, "flight_delayed", fmt.Sprintf("%s by %d minutes", l.key(), minutes))
			continue
		}
		trip.write(m.Now, "flight_cancelled", l.key())
		if trip.Status == "held" {
			trip.Status = "expired"
			trip.Until = nil
			trip.write(m.Now, "expired", "")
		}
	}
	return ""
}

func (m *Model) sellSeats(l Leg, seats int) string {
	if !m.bookable(l) {
		return "closed"
	}
	if m.seats(l) < seats {
		return "sold_out"
	}
	m.Taken[l.key()] += seats
	return ""
}

func (m *Model) fill(inn *Inn, checkIn, checkOut string) string {
	code := "sold_out"
	for at := range inn.Rooms {
		for _, night := range between(checkIn, checkOut) {
			if free := m.freeOn(inn, &inn.Rooms[at], night, nil); free > 0 {
				m.Taken[inn.ID+inn.Rooms[at].Type+night] += free
				code = ""
			}
		}
	}
	return code
}

// starts is what GET /bookings sorts by.
func (m *Model) starts(t *Trip) time.Time {
	if t.Stay != nil {
		return m.stayCloses(t.Stay)
	}
	return m.planned(t.Legs[0])
}

// view is a trip as far as RULES.md fixes it.
func (m *Model) view(t *Trip) Object {
	legs, paid, due := []Object{}, 0, 0
	for at, leg := range t.Legs {
		status := "on_time"
		if m.Delays[leg.key()] > 0 {
			status = "delayed"
		}
		if m.Grounded[leg.key()] {
			status = "cancelled"
		}
		legs = append(legs, Object{
			"direction": []string{"out", "home"}[at], "flight": leg.Pattern.Flight, "day": leg.Day, "status": status, "cents_per_person": leg.Cents,
			"departs_utc": m.leaves(leg).Format(time.RFC3339), "arrives_utc": m.arrives(leg).Format(time.RFC3339), "delay_minutes": m.Delays[leg.key()],
		})
	}
	payments := []Object{}
	for _, one := range t.Payments {
		payments = append(payments, one)
		if one["kind"] == "charge" {
			paid += one["cents"].(int)
		} else {
			paid -= one["cents"].(int)
		}
	}
	if t.Status == "confirmed" && t.Payment == "at_hotel" {
		due = t.total()
	}
	found := Object{
		"id": t.ID, "status": t.Status, "fare": t.Fare, "travellers": t.Names, "flights": legs, "total_cents": t.total(), "payment": t.Payment,
		"payments": payments, "paid_cents": paid, "due_at_hotel_cents": due, "history": t.History, "if_cancelled_now": nil, "stay": nil,
	}
	if cents, possible := m.cancelCost(t); possible {
		found["if_cancelled_now"] = cents
	}
	if t.Stay != nil {
		found["stay"] = []any{t.Stay.Inn.ID, t.Stay.Kind.Type, t.Stay.CheckIn, t.Stay.Checks, t.Stay.Rooms, t.Stay.Guests, t.Stay.Nights}
	}
	return found
}

// seen is the same part of a booking as the app gives it.
func seen(t testing.TB, booking Object) Object {
	t.Helper()
	found := Object{}
	for _, name := range []string{
		"id", "status", "fare", "travellers", "total_cents", "payment", "payments", "paid_cents", "due_at_hotel_cents", "history", "stay",
	} {
		found[name] = booking[name]
	}
	legs := []Object{}
	for _, one := range booking["flights"].([]any) {
		leg := Object{}
		for _, name := range []string{"direction", "flight", "day", "status", "cents_per_person", "departs_utc", "arrives_utc", "delay_minutes"} {
			leg[name] = one.(Object)[name]
		}
		legs = append(legs, leg)
	}
	found["flights"], found["if_cancelled_now"] = legs, nil
	if booking["if_cancelled_now"] != nil {
		found["if_cancelled_now"] = cost(t, booking["if_cancelled_now"])
	}
	if stay := booking["stay"]; stay != nil {
		nights := []any{}
		for _, one := range dig(t, stay, "nights").([]any) {
			nights = append(nights, dig(t, one, "cents_per_room"))
		}
		found["stay"] = []any{
			dig(t, stay, "hotel", "id"), dig(t, stay, "room"), dig(t, stay, "check_in"), dig(t, stay, "check_out"), dig(t, stay, "rooms"), dig(t, stay, "guests"), nights,
		}
	}
	return found
}

// wished and offered say the same of an offer, from the model and from the app.
func wished(w *Wish) string {
	parts := []string{w.Fare, fmt.Sprint(total(w.Legs, w.Stay, w.People))}
	for _, leg := range w.Legs {
		parts = append(parts, leg.key(), fmt.Sprint(leg.Cents))
	}
	if w.Stay != nil {
		parts = append(parts, w.Stay.Inn.ID, w.Stay.Kind.Type, w.Stay.CheckIn, w.Stay.Checks, fmt.Sprint(w.Stay.Nights))
	}
	return strings.Join(parts, " ")
}

func offered(t testing.TB, offer Object) string {
	t.Helper()
	parts := []string{offer["fare"].(string), fmt.Sprint(int(offer["total_cents"].(float64)))}
	for _, one := range offer["flights"].([]any) {
		parts = append(parts, fmt.Sprintf("%v on %v %v", dig(t, one, "flight"), dig(t, one, "day"), dig(t, one, "cents_per_person")))
	}
	if stay := offer["stay"]; stay != nil {
		nights := []int{}
		for _, one := range dig(t, stay, "nights").([]any) {
			nights = append(nights, int(dig(t, one, "cents_per_room").(float64)))
		}
		parts = append(parts, fmt.Sprintf("%v %v %v %v %v", dig(t, stay, "hotel", "id"), dig(t, stay, "room"), dig(t, stay, "check_in"), dig(t, stay, "check_out"), nights))
	}
	return strings.Join(parts, " ")
}
