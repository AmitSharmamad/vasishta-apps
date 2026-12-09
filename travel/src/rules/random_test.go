package rules

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"

	"pgregory.net/rapid"
)

// tiny has few seats and rooms on few days, so that random actions meet each other.
const tiny = `{
 "now": {"local": "2027-03-26T09:00:00", "time_zone": "Europe/Berlin"}, "user": "ann",
 "cities": [{"name": "Berlin", "time_zone": "Europe/Berlin"}, {"name": "Lisbon", "time_zone": "Europe/Lisbon"}],
 "airports": [{"code": "BER", "name": "B", "city": "Berlin"}, {"code": "LIS", "name": "L", "city": "Lisbon"}],
 "busy_days": {"2027-03-28": 25},
 "flights": [
  {"flight": "SL 1", "from": "BER", "to": "LIS", "departs": "09:30", "minutes": 220, "weekdays": ["friday", "saturday", "sunday", "monday"],
   "first_day": "2027-03-26", "last_day": "2027-04-12", "seats": 4, "sold": [0, 2, 1], "cents": {"light": 5000, "standard": 9000, "flex": 15000}},
  {"flight": "SL 3", "from": "BER", "to": "LIS", "departs": "15:00", "minutes": 220, "weekdays": ["saturday", "sunday"],
   "first_day": "2027-03-26", "last_day": "2027-04-12", "seats": 3, "sold": [0], "cents": {"light": 4000, "standard": 8000, "flex": 14000}},
  {"flight": "SL 2", "from": "LIS", "to": "BER", "departs": "14:00", "minutes": 220, "weekdays": ["saturday", "sunday", "monday"],
   "first_day": "2027-03-26", "last_day": "2027-04-12", "seats": 4, "sold": [1, 0], "cents": {"light": 5500, "standard": 9500, "flex": 15500}}],
 "hotels": [{"id": "sol", "name": "Sol", "city": "Lisbon", "address": "1", "stars": 3, "free_days": 1, "rooms": [
   {"type": "double", "sleeps": 2, "breakfast": true, "count": 3, "cents": 10000, "sold": [0, 1]},
   {"type": "single", "sleeps": 1, "breakfast": true, "count": 2, "cents": 7000, "sold": [0]}]}]}`

func tinyBook(t testing.TB) *Book {
	data := &Data{}
	if err := json.Unmarshal([]byte(tiny), data); err != nil {
		t.Fatal(err)
	}
	world, state, err := Load(data)
	if err != nil {
		t.Fatal(err)
	}
	return &Book{World: world, State: state, Searches: map[string]*Search{}}
}

func twin(t *rapid.T, state *State) *State {
	copied := &State{}
	if err := json.Unmarshal([]byte(written(state)), copied); err != nil {
		t.Fatal(err)
	}
	return copied
}

// holds checks what must always be true of the book.
func holds(t *rapid.T, b *Book) {
	for _, one := range b.World.flights {
		if b.seatsFree(one) < 0 {
			t.Fatalf("%s is sold twice", one.id())
		}
	}
	for _, where := range b.World.hotels {
		for _, room := range where.Rooms {
			if b.roomsFree(where, room, "2027-03-26", "2027-04-12", "") < 0 {
				t.Fatalf("%s is sold twice", room.Type)
			}
		}
	}
	for _, one := range b.State.Bookings {
		view := b.view(one)
		if one.Status == held && !b.State.Now.Before(*one.HeldUntil) {
			t.Fatalf("%s is held for too long", one.ID)
		}
		if view.PaidCents < 0 || (one.Status == expired && len(one.Payments) > 0) {
			t.Fatalf("%s paid %d", one.ID, view.PaidCents)
		}
		if one.Status == confirmed && *one.Payment == byCard && view.PaidCents < view.TotalCents {
			t.Fatalf("%s is worth more than was paid for it", one.ID)
		}
		if cost := view.IfCancelledNow; cost != nil && cost.Refund > view.PaidCents {
			t.Fatalf("%s would give back more than was paid", one.ID)
		}
		if one.Status == confirmed && len(one.Flights) == 2 {
			out, home := b.booked(one.Flights[0]), b.booked(one.Flights[1])
			if b.altered(out).Status == "on_time" && b.altered(home).Status == "on_time" && !b.inOrder(out, home) {
				t.Fatalf("%s comes home before it arrives", one.ID)
			}
		}
	}
}

// player makes one random call after another; a refusal must leave everything as it was.
type player struct {
	*rapid.T
	book     *Book
	requests int
}

func (p *player) day(name string) string {
	return string(Day("2027-03-26").plus(rapid.IntRange(0, 12).Draw(p.T, name)))
}

func (p *player) booking() string {
	return fmt.Sprintf("SKY-%d", 10001+rapid.IntRange(0, max(0, len(p.book.State.Bookings)-1)).Draw(p.T, "booking"))
}

func (p *player) found(search *Search, err error) error {
	if err != nil {
		return err
	}
	p.book.Searches[search.ID] = search
	p.book.Real = search.Ready
	if len(search.Offers) == 0 {
		return nil
	}
	offer := rapid.SampledFrom(search.Offers).Draw(p.T, "offer")
	p.requests++
	request := fmt.Sprint(p.requests)
	if search.Booking != "" {
		before := p.book.view(p.book.State.Bookings[search.Booking]).PaidCents
		after, err := p.book.Change(search.Booking, NewChange{Offer: offer.ID, RequestID: request})
		if err != nil {
			p.Fatalf("a fresh change was refused: %s", err)
		}
		if after.PaidCents != before+offer.Change.Charge-offer.Change.Refund {
			p.Fatalf("a change cost something else than was said")
		}
		return nil
	}
	names := []string{"Ann", "Ben", "Cleo"}[:offer.Passengers]
	payment := rapid.SampledFrom([]string{byCard, atHotel, onHold}).Draw(p.T, "payment")
	_, err = p.book.Create(NewBooking{Offer: offer.ID, Travellers: names, Payment: payment, RequestID: request})
	return err
}

func (p *player) act() error {
	day, later := p.day("day"), p.day("later")
	people := rapid.IntRange(1, 3).Draw(p.T, "people")
	direction := rapid.SampledFrom([]string{outward, inward}).Draw(p.T, "direction")
	number := rapid.SampledFrom([]string{"SL 1", "SL 2", "SL 3"}).Draw(p.T, "flight")
	switch rapid.IntRange(0, 10).Draw(p.T, "act") {
	case 0:
		return p.found(p.book.FindFlights(FlightSearch{From: "BER", To: "lisbon", Day: day, Passengers: people}))
	case 1:
		return p.found(p.book.FindFlights(FlightSearch{From: "BER", To: "LIS", Day: day, ReturnDay: &later, Passengers: people}))
	case 2:
		return p.found(p.book.FindHotels(HotelSearch{City: "Lisbon", CheckIn: day, CheckOut: later, Guests: people, Rooms: &people}))
	case 3, 4:
		return p.found(p.book.FindChanges(ChangeSearch{Booking: p.booking(), Direction: &direction, Day: &day}))
	case 5:
		return p.found(p.book.FindChanges(ChangeSearch{Booking: p.booking(), CheckIn: &day, CheckOut: &later}))
	case 6:
		_, err := p.book.Confirm(p.booking(), byCard)
		return err
	case 7:
		_, err := p.book.Cancel(p.booking())
		return err
	case 8:
		return p.book.Delay(number, Day(day), rapid.SampledFrom([]int{30, 179, 180, 400}).Draw(p.T, "minutes"))
	case 9:
		if people == 1 {
			return p.book.Fill("sol", Day(day), Day(day).plus(2))
		}
		return p.book.Ground(number, Day(day))
	default:
		return p.book.SellSeats(number, Day(day), people)
	}
}

func TestRandomActionsBreakNoRule(t *testing.T) {
	rapid.Check(t, func(r *rapid.T) {
		p := &player{T: r, book: tinyBook(t)}
		for range rapid.IntRange(1, 40).Draw(r, "steps") {
			before := twin(r, p.book.State)
			if err := p.act(); err != nil {
				p.book.State = before
			}
			holds(r, p.book)
			to := p.book.State.Now.Add(time.Duration(rapid.IntRange(0, 600).Draw(r, "minutes on")) * time.Minute)
			small := &Book{World: p.book.World, State: twin(r, p.book.State), Searches: p.book.Searches}
			for at := small.State.Now; at.Before(to); at = at.Add(7 * time.Minute) {
				if err := small.Forward(at); err != nil {
					r.Fatal(err)
				}
			}
			if err := small.Forward(to); err != nil {
				r.Fatal(err)
			}
			if err := p.book.Forward(to); err != nil {
				r.Fatal(err)
			}
			if !reflect.DeepEqual(twin(r, small.State), twin(r, p.book.State)) {
				r.Fatal("small steps in time and a large one differ")
			}
			holds(r, p.book)
		}
	})
}
