package rules

import (
	"cmp"
	"fmt"
	"slices"
	"time"
)

// FlightSearch asks for flights, one way or return.
type FlightSearch struct {
	From       string  `json:"from"`
	To         string  `json:"to"`
	Day        string  `json:"day"`
	ReturnDay  *string `json:"return_day"`
	Passengers int     `json:"passengers"`
}

// HotelSearch asks for rooms in a city.
type HotelSearch struct {
	City     string `json:"city"`
	CheckIn  string `json:"check_in"`
	CheckOut string `json:"check_out"`
	Guests   int    `json:"guests"`
	Rooms    *int   `json:"rooms"`
}

// ChangeSearch asks what a booking can be changed to: a direction and a day, or new days to stay.
type ChangeSearch struct {
	Booking   string  `json:"booking_id"`
	Direction *string `json:"direction"`
	Day       *string `json:"day"`
	CheckIn   *string `json:"check_in"`
	CheckOut  *string `json:"check_out"`
}

// Search is never changed once it is made.
type Search struct {
	ID     string    `json:"id"`
	Offers []Offer   `json:"offers"`
	Ends   time.Time `json:"ends"`
	// Ready is in real time.
	Ready time.Time `json:"ready"`
	// Booking and TimesChanged are of the booking to be changed, as it was.
	Booking      string `json:"booking"`
	TimesChanged int    `json:"times_changed"`
}

// Offer is something that can be booked, or that a booking can be changed to.
type Offer struct {
	ID         string       `json:"id"`
	Kind       string       `json:"kind"`
	Fare       string       `json:"fare"`
	Terms      string       `json:"terms"`
	Passengers int          `json:"passengers"`
	Flights    []FlightView `json:"flights"`
	Stay       *StayView    `json:"stay"`
	TotalCents int          `json:"total_cents"`
	Left       int          `json:"left"`
	Change     *ChangeCost  `json:"change"`
}

// ChangeCost is what a change costs, or what it gives back.
type ChangeCost struct {
	Fee        int `json:"fee_cents"`
	Difference int `json:"difference_cents"`
	Charge     int `json:"charge_cents"`
	Refund     int `json:"refund_cents"`
	// keepsPrice is for a free change after the airline disrupted the flight.
	keepsPrice bool
}

// FindFlights starts a search for flights.
func (b *Book) FindFlights(asked FlightSearch) (*Search, error) {
	fromCity, from, err := b.World.place(asked.From, "from")
	if err != nil {
		return nil, err
	}
	toCity, to, err := b.World.place(asked.To, "to")
	if err != nil {
		return nil, err
	}
	if fromCity == toCity {
		return nil, Refuse("bad_place", "from and to are both in %s; give two cities", toCity.name)
	}
	day, err := b.comingDay(asked.Day, "day", fromCity)
	if err != nil {
		return nil, err
	}
	var back *Day
	if asked.ReturnDay != nil {
		found, err := ParseDay(*asked.ReturnDay, "return_day")
		if err != nil {
			return nil, err
		}
		if found < day {
			return nil, Refuse("bad_day", "return_day is before day; give the same day or a later one")
		}
		back = &found
	}
	return b.search(b.flightOffers(from, to, day, back, asked.Passengers)), nil
}

// FindHotels starts a search for rooms.
func (b *Book) FindHotels(asked HotelSearch) (*Search, error) {
	where, _, err := b.World.place(asked.City, "city")
	if err != nil {
		return nil, err
	}
	checkIn, checkOut, err := b.stayDays(asked.CheckIn, asked.CheckOut, where)
	if err != nil {
		return nil, err
	}
	rooms := 1
	if asked.Rooms != nil {
		rooms = *asked.Rooms
	}
	if err := oneInEach(rooms, asked.Guests); err != nil {
		return nil, err
	}
	return b.search(b.stayOffers(where, checkIn, checkOut, rooms, asked.Guests)), nil
}

func oneInEach(rooms, guests int) error {
	if rooms > guests {
		return Refuse("bad_guests", "%d rooms for %d guests; give at least one guest a room", rooms, guests)
	}
	return nil
}

// FindChanges starts a search for what one booking can be changed to.
func (b *Book) FindChanges(asked ChangeSearch) (*Search, error) {
	one, err := b.changeable(asked.Booking)
	if err != nil {
		return nil, err
	}
	offers, err := b.changes(one, asked)
	if err != nil {
		return nil, err
	}
	found := b.search(offers)
	found.Booking, found.TimesChanged = one.ID, one.TimesChanged
	return found, nil
}

func (b *Book) changes(one *Booking, asked ChangeSearch) ([]Offer, error) {
	if one.Kind == flightKind {
		return b.flightChanges(one, asked)
	}
	return b.stayChanges(one, asked)
}

func (b *Book) search(offers []Offer) *Search {
	count := len(b.Searches) + 1
	for at := range offers {
		offers[at].ID = fmt.Sprintf("offer_%d_%d", count, at+1)
	}
	return &Search{
		ID: fmt.Sprintf("search_%d", count), Offers: offers,
		Ends: b.State.Now.Add(offersLast), Ready: b.Real.Add(searchTakes),
	}
}

func (b *Book) comingDay(text, field string, where *city) (Day, error) {
	day, err := ParseDay(text, field)
	if err != nil {
		return "", err
	}
	if today := dayOf(b.State.Now.In(where.zone)); day < today {
		return "", Refuse("bad_day", "%s is in the past; it is %s in %s, give that day or a later one", field, today, where.name)
	}
	return day, nil
}

func (b *Book) stayDays(in, out string, where *city) (Day, Day, error) {
	checkIn, err := b.comingDay(in, "check_in", where)
	if err != nil {
		return "", "", err
	}
	checkOut, err := ParseDay(out, "check_out")
	if err != nil {
		return "", "", err
	}
	return checkIn, checkOut, stayLength(checkIn, checkOut)
}

func stayLength(checkIn, checkOut Day) error {
	if checkOut <= checkIn || checkOut > checkIn.plus(longestStay) {
		return Refuse("bad_day", "check_out must be 1 to %d days after check_in", longestStay)
	}
	return nil
}

// flying is every flight of a day between the airports that can be booked for so many people.
func (b *Book) flying(from, to []*airport, day Day, people int) []*flight {
	return slices.DeleteFunc(slices.Clone(b.World.byDay[day]), func(one *flight) bool {
		return !slices.Contains(from, one.from) || !slices.Contains(to, one.to) ||
			!b.onSale(one) || b.seatsFree(one) < people
	})
}

func (b *Book) flightOffers(from, to []*airport, day Day, back *Day, people int) []Offer {
	trips := [][]*flight{}
	for _, out := range b.flying(from, to, day, people) {
		if back == nil {
			trips = append(trips, []*flight{out})
			continue
		}
		for _, home := range b.flying(to, from, *back, people) {
			if b.inOrder(out, home) {
				trips = append(trips, []*flight{out, home})
			}
		}
	}
	offers := []Offer{}
	for _, trip := range trips {
		for _, under := range faresFor(flightKind) {
			offers = append(offers, b.flightOffer(trip, outward, under, people))
		}
	}
	return inOrderOfPrice(offers)
}

// flightOffer offers a trip whose first flight goes in the direction given.
func (b *Book) flightOffer(trip []*flight, first string, under fare, people int) Offer {
	offer := Offer{Kind: flightKind, Fare: under.name, Terms: under.terms, Passengers: people, Left: trip[0].seats}
	for at, one := range trip {
		direction := first
		if at > 0 {
			direction = inward
		}
		cents := one.cents[under.name]
		offer.Flights = append(offer.Flights, b.flightView(one, direction, cents))
		offer.TotalCents += cents * people
		offer.Left = min(offer.Left, b.seatsFree(one))
	}
	return offer
}

func (b *Book) stayOffers(where *city, checkIn, checkOut Day, rooms, guests int) []Offer {
	offers := []Offer{}
	for _, place := range b.World.hotels {
		for _, room := range place.Rooms {
			stay := BookedStay{
				Hotel: place.ID, Room: room.Type, Rooms: rooms, Guests: guests, CheckIn: checkIn, CheckOut: checkOut,
			}
			if place.city != where || room.Sleeps*rooms < guests {
				continue
			}
			for _, under := range faresFor(hotelKind) {
				if offer, found := b.stayOffer(stay, under, ""); found {
					offers = append(offers, offer)
				}
			}
		}
	}
	return inOrderOfPrice(offers)
}

// stayOffer prices the stay; there is none when it is closed or a room is missing on any night.
func (b *Book) stayOffer(stay BookedStay, under fare, except string) (Offer, bool) {
	where := b.World.hotel(stay.Hotel)
	room := where.room(stay.Room)
	left := b.roomsFree(where, room, stay.CheckIn, stay.CheckOut, except)
	if left < stay.Rooms || !b.State.Now.Before(b.stayCloses(&stay)) {
		return Offer{}, false
	}
	stay.Nights = nil
	for night := stay.CheckIn; night < stay.CheckOut; night = night.plus(1) {
		stay.Nights = append(stay.Nights, Night{Day: night, Cents: b.World.price(room.Cents, night, where.Percent, under)})
	}
	return Offer{
		Kind: hotelKind, Fare: under.name, Terms: under.terms, Passengers: stay.Guests, Flights: []FlightView{},
		Stay: b.stayView(&stay, under.name), TotalCents: stay.total(), Left: left,
	}, true
}

func (b *Book) flightChanges(one *Booking, asked ChangeSearch) ([]Offer, error) {
	if asked.Direction == nil || asked.Day == nil || asked.CheckIn != nil || asked.CheckOut != nil {
		return nil, Refuse("wrong_kind", "%s is a flight booking; give direction and day, and no check_in or check_out", one.ID)
	}
	part := one.flight(*asked.Direction)
	if part == nil {
		return nil, Refuse("wrong_kind", "%s is one way and has no flight home; give the direction out", one.ID)
	}
	now := b.booked(*part)
	if !b.open(now) {
		return nil, b.flightClosed(now)
	}
	day, err := b.comingDay(*asked.Day, "day", now.from.city)
	if err != nil {
		return nil, err
	}
	offers := []Offer{}
	people := len(one.Travellers)
	for _, other := range b.flying(now.from.city.airports, now.to.city.airports, day, people) {
		if other == now || !b.fits(one, part.Direction, other) {
			continue
		}
		offer := b.flightOffer([]*flight{other}, part.Direction, fareNamed(one.Fare), people)
		cost := b.flightChangeCost(one, part, other.day, other.cents[one.Fare])
		if cost.keepsPrice {
			offer.Flights[0].Cents, offer.TotalCents = part.Cents, part.Cents*people
		}
		offer.Change = &cost
		offers = append(offers, offer)
	}
	return inOrderOfPrice(offers), nil
}

// fits says whether the trip stays in order with this flight in that direction.
func (b *Book) fits(one *Booking, direction string, with *flight) bool {
	for _, part := range one.Flights {
		other := b.booked(part)
		if part.Direction == direction || b.grounded(other) {
			continue
		}
		if direction == outward {
			return b.inOrder(with, other)
		}
		return b.inOrder(other, with)
	}
	return true
}

func (b *Book) stayChanges(one *Booking, asked ChangeSearch) ([]Offer, error) {
	if asked.Direction != nil || asked.Day != nil || asked.CheckIn == nil || asked.CheckOut == nil {
		return nil, Refuse("wrong_kind", "%s is a hotel booking; give check_in and check_out, and no direction or day", one.ID)
	}
	if one.Fare == prepaid {
		return nil, Refuse("not_changeable", "%s was sold as prepaid, which can't be changed", one.ID)
	}
	if !b.State.Now.Before(b.stayCloses(one.Stay)) {
		return nil, b.stayClosed(one.Stay)
	}
	checkIn, checkOut, err := b.stayDays(*asked.CheckIn, *asked.CheckOut, b.World.hotel(one.Stay.Hotel).city)
	if err != nil {
		return nil, err
	}
	if checkIn == one.Stay.CheckIn && checkOut == one.Stay.CheckOut {
		return nil, Refuse("bad_day", "%s already has these days; give other ones", one.ID)
	}
	stay := *one.Stay
	stay.CheckIn, stay.CheckOut = checkIn, checkOut
	offer, found := b.stayOffer(stay, fareNamed(one.Fare), one.ID)
	if !found {
		return []Offer{}, nil
	}
	cost := b.stayChangeCost(one, offer.TotalCents)
	offer.Change = &cost
	return []Offer{offer}, nil
}

func inOrderOfPrice(offers []Offer) []Offer {
	slices.SortFunc(offers, func(one, other Offer) int {
		return cmp.Or(
			cmp.Compare(one.TotalCents, other.TotalCents),
			byPlan(one, other),
			cmp.Compare(fareAt(one.Fare), fareAt(other.Fare)),
		)
	})
	return offers
}

// byPlan orders flights by departure then number, and rooms by hotel then type.
func byPlan(one, other Offer) int {
	if one.Stay != nil {
		return cmp.Or(
			cmp.Compare(one.Stay.Hotel.Name, other.Stay.Hotel.Name),
			cmp.Compare(one.Stay.Hotel.ID, other.Stay.Hotel.ID),
			cmp.Compare(one.Stay.Room, other.Stay.Room),
		)
	}
	return cmp.Or(
		slices.CompareFunc(one.Flights, other.Flights, func(a, b FlightView) int { return a.DepartsUTC.Compare(b.DepartsUTC) }),
		slices.CompareFunc(one.Flights, other.Flights, func(a, b FlightView) int { return cmp.Compare(a.Flight, b.Flight) }),
	)
}
