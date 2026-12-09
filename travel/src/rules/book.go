package rules

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	closesBefore    = time.Hour
	offersLast      = 30 * time.Minute
	holdsLast       = 24 * time.Hour
	searchTakes     = 2 * time.Second
	disruptedFrom   = 180
	freeChangeDays  = 7
	longestStay     = 28
	stayClosesAt    = "T18:00:00"
	bookingPrefix   = "SKY-"
	outward, inward = "out", "home"
)

const (
	held      = "held"
	confirmed = "confirmed"
	cancelled = "cancelled"
	expired   = "expired"
)

const (
	byCard  = "card"
	atHotel = "at_hotel"
	onHold  = "hold"
)

// State is everything that changes, as it is kept.
type State struct {
	Now         time.Time               `json:"now"`
	Bookings    map[string]*Booking     `json:"bookings"`
	Flights     map[string]FlightChange `json:"flights"`
	Sales       map[string]Sale         `json:"sales"`
	Requests    map[string]Request      `json:"requests"`
	LastBooking int                     `json:"last_booking"`
	LastPayment int                     `json:"last_payment"`
}

// Booking is one booking or hold as it is kept.
type Booking struct {
	ID           string         `json:"id"`
	Kind         string         `json:"kind"`
	Status       string         `json:"status"`
	Fare         string         `json:"fare"`
	Travellers   []string       `json:"travellers"`
	Flights      []BookedFlight `json:"flights"`
	Stay         *BookedStay    `json:"stay"`
	Payment      *string        `json:"payment"`
	Payments     []Payment      `json:"payments"`
	HeldUntil    *time.Time     `json:"held_until_utc"`
	History      []Line         `json:"history"`
	TimesChanged int            `json:"times_changed"`
}

// BookedFlight is one flight of a booking, at the price it was sold for.
type BookedFlight struct {
	Direction string `json:"direction"`
	Flight    string `json:"flight"`
	Day       Day    `json:"day"`
	Cents     int    `json:"cents_per_person"`
}

// BookedStay is the hotel part of a booking.
type BookedStay struct {
	Hotel    string  `json:"hotel"`
	Room     string  `json:"room"`
	Rooms    int     `json:"rooms"`
	Guests   int     `json:"guests"`
	CheckIn  Day     `json:"check_in"`
	CheckOut Day     `json:"check_out"`
	Nights   []Night `json:"nights"`
}

// Night is the price of one room for one night.
type Night struct {
	Day   Day `json:"day"`
	Cents int `json:"cents_per_room"`
}

// Payment is a charge to the user's card or a refund to it.
type Payment struct {
	ID    string    `json:"id"`
	At    time.Time `json:"at"`
	Kind  string    `json:"kind"`
	Cents int       `json:"cents"`
	For   string    `json:"for"`
}

// Line is one thing that happened to a booking.
type Line struct {
	At    time.Time `json:"at"`
	What  string    `json:"what"`
	About string    `json:"about"`
}

// FlightChange is what the airline did to a flight.
type FlightChange struct {
	Flight       string `json:"flight"`
	Day          Day    `json:"day"`
	Status       string `json:"status"`
	DelayMinutes int    `json:"delay_minutes"`
}

// Sale is seats on one flight, or rooms of one type, bought by somebody else.
type Sale struct {
	ID        string `json:"id"`
	Traveller string `json:"traveller"`
	Flight    string `json:"flight,omitempty"`
	Day       Day    `json:"day,omitempty"`
	Seats     int    `json:"seats,omitempty"`
	Hotel     string `json:"hotel,omitempty"`
	Room      string `json:"room,omitempty"`
	CheckIn   Day    `json:"check_in,omitempty"`
	CheckOut  Day    `json:"check_out,omitempty"`
	Rooms     int    `json:"rooms,omitempty"`
}

// Request is one that was carried out, so that it is not carried out again.
type Request struct {
	Body    string `json:"body"`
	Booking string `json:"booking"`
}

// Notice is something the user's webhooks are told.
type Notice struct {
	Type    string      `json:"type"`
	Flight  *FlightView `json:"flight"`
	Booking BookingView `json:"booking"`
}

// Book is the world with its state at one moment, and the rules over them.
type Book struct {
	World    *World
	State    *State
	Searches map[string]*Search
	// Real is the real time of the call; only a search's two seconds use it.
	Real time.Time
	// Notices are what this call has to tell.
	Notices []Notice
}

func number(id string) int {
	count, err := strconv.Atoi(strings.TrimPrefix(id, bookingPrefix))
	if err != nil {
		panic(err)
	}
	return count
}

// byNumber is every booking, oldest first.
func (b *Book) byNumber() []*Booking {
	return slices.SortedFunc(maps.Values(b.State.Bookings), func(one, other *Booking) int {
		return cmp.Compare(number(one.ID), number(other.ID))
	})
}

func (one *Booking) active() bool { return one.Status == held || one.Status == confirmed }

func (one *Booking) flight(direction string) *BookedFlight {
	at := slices.IndexFunc(one.Flights, func(part BookedFlight) bool { return part.Direction == direction })
	if at < 0 {
		return nil
	}
	return &one.Flights[at]
}

func (one *Booking) total() int {
	if one.Stay != nil {
		return one.Stay.total()
	}
	sum := 0
	for _, part := range one.Flights {
		sum += part.Cents * len(one.Travellers)
	}
	return sum
}

func (s *BookedStay) total() int {
	sum := 0
	for _, night := range s.Nights {
		sum += night.Cents * s.Rooms
	}
	return sum
}

func (s *BookedStay) firstNight() int { return s.Nights[0].Cents * s.Rooms }

// Flights

func (b *Book) booked(part BookedFlight) *flight {
	return b.World.flights[flightID(part.Flight, part.Day)]
}

func (b *Book) altered(one *flight) FlightChange {
	if change, found := b.State.Flights[one.id()]; found {
		return change
	}
	return FlightChange{Flight: one.number, Day: one.day, Status: "on_time"}
}

func (b *Book) grounded(one *flight) bool { return b.altered(one).Status == cancelled }

// leaves is the time of departure with any delay.
func (b *Book) leaves(one *flight) time.Time {
	return one.departs.Add(time.Duration(b.altered(one).DelayMinutes) * time.Minute)
}

func (b *Book) lands(one *flight) time.Time { return b.leaves(one).Add(one.length) }

func (b *Book) flightCloses(one *flight) time.Time { return b.leaves(one).Add(-closesBefore) }

// onSale says whether the flight can still be booked.
func (b *Book) onSale(one *flight) bool {
	return !b.grounded(one) && b.State.Now.Before(b.flightCloses(one))
}

// open says whether a booking of the flight can still be changed or cancelled.
func (b *Book) open(one *flight) bool { return b.grounded(one) || b.onSale(one) }

func (b *Book) disrupted(one *flight) bool {
	return b.grounded(one) || b.altered(one).DelayMinutes >= disruptedFrom
}

func (b *Book) seatsFree(one *flight) int {
	free := one.seats - one.sold
	for _, sale := range b.State.Sales {
		if sale.Flight == one.number && sale.Day == one.day {
			free -= sale.Seats
		}
	}
	for _, booking := range b.State.Bookings {
		for _, part := range booking.Flights {
			if booking.active() && part.Flight == one.number && part.Day == one.day {
				free -= len(booking.Travellers)
			}
		}
	}
	return free
}

// inOrder says whether the flight home leaves after the flight out has arrived.
func (b *Book) inOrder(out, home *flight) bool { return b.leaves(home).After(b.lands(out)) }

// Stays

func (b *Book) evening(where *hotel, day Day) time.Time {
	at, err := moment(string(day)+stayClosesAt, where.city.zone)
	if err != nil {
		panic(err)
	}
	return at
}

func (b *Book) stayCloses(stay *BookedStay) time.Time {
	return b.evening(b.World.hotel(stay.Hotel), stay.CheckIn)
}

func (b *Book) freeUntil(stay *BookedStay) time.Time {
	where := b.World.hotel(stay.Hotel)
	return b.evening(where, stay.CheckIn.plus(-where.FreeDays))
}

// roomsFree is the fewest rooms free on any night; the booking named in except does not count.
func (b *Book) roomsFree(where *hotel, room RoomData, checkIn, checkOut Day, except string) int {
	fewest := room.Count
	for night := checkIn; night < checkOut; night = night.plus(1) {
		free := room.Count - soldOn(night, room.Sold, room.SoldOn)
		for _, sale := range b.State.Sales {
			if sale.Hotel == where.ID && sale.Room == room.Type && sale.CheckIn <= night && night < sale.CheckOut {
				free -= sale.Rooms
			}
		}
		for _, one := range b.State.Bookings {
			stay := one.Stay
			if stay != nil && one.active() && one.ID != except && stay.Hotel == where.ID &&
				stay.Room == room.Type && stay.CheckIn <= night && night < stay.CheckOut {
				free -= stay.Rooms
			}
		}
		fewest = min(fewest, free)
	}
	return fewest
}

// What happens to a booking

func (b *Book) wrote(one *Booking, what, about string) {
	one.History = append(one.History, Line{At: b.State.Now, What: what, About: about})
}

// pay moves money between the user's card and Skylark: above zero a charge, below it a refund.
func (b *Book) pay(one *Booking, cents int, reason string) {
	if cents == 0 {
		return
	}
	kind := "charge"
	if cents < 0 {
		kind, cents = "refund", -cents
	}
	b.State.LastPayment++
	one.Payments = append(one.Payments, Payment{
		ID: fmt.Sprintf("pay_%d", b.State.LastPayment), At: b.State.Now, Kind: kind, Cents: cents, For: reason,
	})
}

func (b *Book) expire(one *Booking) {
	now := b.State.Now
	one.Status, one.HeldUntil = expired, &now
	b.wrote(one, expired, "")
}

// Forward moves the app's clock; holds run out on the way, each at its own time.
func (b *Book) Forward(to time.Time) error {
	if to.Before(b.State.Now) {
		return Refuse("malformed", "the time only moves forward; it is %s now", b.State.Now.Format(time.RFC3339))
	}
	if to.Year() > lastYear {
		return Refuse("malformed", "the time can't go past the year %d", lastYear)
	}
	due := slices.DeleteFunc(b.byNumber(), func(one *Booking) bool {
		return one.Status != held || one.HeldUntil.After(to)
	})
	slices.SortStableFunc(due, func(one, other *Booking) int { return one.HeldUntil.Compare(*other.HeldUntil) })
	for _, one := range due {
		b.State.Now = *one.HeldUntil
		b.expire(one)
		b.Notices = append(b.Notices, Notice{Type: "hold.expired", Booking: b.view(one)})
	}
	b.State.Now = to
	return nil
}
