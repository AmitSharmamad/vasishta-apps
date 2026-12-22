package rules

import (
	"slices"
	"strconv"
	"strings"
	"time"
)

// Step is one thing that happened before the app's date, in the starting data.
type Step struct {
	At         string       `json:"at"`
	Do         string       `json:"do"`
	Booking    string       `json:"booking"`
	Fare       string       `json:"fare"`
	Travellers []string     `json:"travellers"`
	Payment    string       `json:"payment"`
	Flights    []StepFlight `json:"flights"`
	Stay       *BookedStay  `json:"stay"`
	Direction  string       `json:"direction"`
	Minutes    int          `json:"minutes"`
	// TotalCents, when given, must be what the booking costs by its prices.
	TotalCents int `json:"total_cents"`
}

// StepFlight names a flight.
type StepFlight struct {
	Flight string `json:"flight"`
	Day    Day    `json:"day"`
}

// Load runs the starting data through the rules, so data that breaks one is refused.
func Load(data *Data) (*World, *State, error) {
	world, err := NewWorld(data)
	if err != nil {
		return nil, nil, err
	}
	zone, err := zoneNamed(data.Now.TimeZone)
	if err != nil {
		return nil, nil, Refuse("malformed", "now: there is no time zone '%s'", data.Now.TimeZone)
	}
	now, err := moment(data.Now.Local, zone)
	if err != nil {
		return nil, nil, err
	}
	book := &Book{World: world, State: &State{
		Bookings: map[string]*Booking{}, Flights: map[string]FlightChange{}, Sales: map[string]Sale{},
		Requests: map[string]Request{}, LastBooking: 10000,
	}}
	for _, sale := range slices.Concat(data.SeatsToOthers, data.RoomsToOthers) {
		days := []Day{sale.Day}
		if sale.Hotel != "" {
			days = []Day{sale.CheckIn, sale.CheckOut}
		}
		if err := realDays("sold to others", nil, days...); err != nil {
			return nil, nil, err
		}
		if err := book.sell(sale); err != nil {
			return nil, nil, err
		}
	}
	for _, step := range data.SoFar {
		at, err := time.Parse(time.RFC3339, step.At)
		if err == nil && at.After(now) {
			err = Refuse("malformed", "it is later than now")
		}
		if err == nil {
			err = book.Forward(at.UTC())
		}
		if err == nil {
			err = book.run(step)
		}
		if err != nil {
			return nil, nil, Refuse("malformed", "so_far, %s %s %s: %s", step.At, step.Do, step.Booking, err)
		}
	}
	return world, book.State, book.Forward(now)
}

func (b *Book) run(step Step) error {
	if step.Stay != nil {
		if err := realDays("stay", nil, step.Stay.CheckIn, step.Stay.CheckOut); err != nil {
			return err
		}
	}
	switch step.Do {
	case "book":
		return b.bookStep(step)
	case "change":
		return b.changeStep(step)
	case "confirm":
		_, err := b.Confirm(step.Booking, step.Payment)
		return err
	case "cancel":
		_, err := b.Cancel(step.Booking)
		return err
	case "flight_delayed":
		return b.Delay(step.Flights[0].Flight, step.Flights[0].Day, step.Minutes)
	default:
		return b.Ground(step.Flights[0].Flight, step.Flights[0].Day)
	}
}

func (b *Book) bookStep(step Step) error {
	count, err := strconv.Atoi(strings.TrimPrefix(step.Booking, bookingPrefix))
	if err != nil || count <= b.State.LastBooking {
		return Refuse("malformed", "booking numbers only go up, from %s%d", bookingPrefix, b.State.LastBooking+1)
	}
	offers, err := b.offersFor(step)
	if err != nil {
		return err
	}
	offer, err := picked(offers, step)
	if err != nil {
		return err
	}
	if step.TotalCents != 0 && step.TotalCents != offer.TotalCents {
		return Refuse("malformed", "it costs %d, not %d", offer.TotalCents, step.TotalCents)
	}
	b.State.LastBooking = count - 1
	_, err = b.reserve(offer, step.Travellers, step.Payment)
	return err
}

func (b *Book) offersFor(step Step) ([]Offer, error) {
	if step.Stay != nil {
		where := b.World.hotel(step.Stay.Hotel)
		if where == nil {
			return nil, Refuse("not_found", "there is no hotel '%s'", step.Stay.Hotel)
		}
		if err := stayLength(step.Stay.CheckIn, step.Stay.CheckOut); err != nil {
			return nil, err
		}
		if err := oneInEach(step.Stay.Rooms, step.Stay.Guests); err != nil {
			return nil, err
		}
		return b.stayOffers(where.city, step.Stay.CheckIn, step.Stay.CheckOut, step.Stay.Rooms, step.Stay.Guests), nil
	}
	if len(step.Flights) == 0 {
		return nil, Refuse("malformed", "give flights or a stay")
	}
	out, err := b.flightFrom(step.Flights[0].Flight, step.Flights[0].Day)
	if err != nil {
		return nil, err
	}
	var back *Day
	if len(step.Flights) > 1 {
		back = &step.Flights[1].Day
	}
	return b.flightOffers(out.from.city.airports, out.to.city.airports, out.day, back, len(step.Travellers)), nil
}

func (b *Book) changeStep(step Step) error {
	one, err := b.changeable(step.Booking)
	if err != nil {
		return err
	}
	asked := ChangeSearch{}
	if step.Stay != nil {
		in, out := string(step.Stay.CheckIn), string(step.Stay.CheckOut)
		asked.CheckIn, asked.CheckOut = &in, &out
	} else if len(step.Flights) > 0 {
		day := string(step.Flights[0].Day)
		asked.Direction, asked.Day = &step.Direction, &day
	}
	offers, err := b.changes(one, asked)
	if err != nil {
		return err
	}
	step.Fare = one.Fare
	offer, err := picked(offers, step)
	if err != nil {
		return err
	}
	return b.change(one, offer)
}

// picked is the offer that a step of the starting data means.
func picked(offers []Offer, step Step) (Offer, error) {
	at := slices.IndexFunc(offers, func(one Offer) bool {
		if one.Fare != step.Fare {
			return false
		}
		if step.Stay != nil {
			return step.Do == "change" || one.Stay.Hotel.ID == step.Stay.Hotel && one.Stay.Room == step.Stay.Room
		}
		return slices.EqualFunc(one.Flights, step.Flights, func(found FlightView, named StepFlight) bool {
			return found.Flight == named.Flight && found.Day == named.Day
		})
	})
	if at < 0 {
		return Offer{}, Refuse("sold_out", "no such offer was there to be had")
	}
	return offers[at], nil
}
