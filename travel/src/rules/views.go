package rules

import (
	"slices"
	"time"
)

// AirportView is an airport as a person reads it.
type AirportView struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	City     string `json:"city"`
	TimeZone string `json:"time_zone"`
}

// FlightView is one flight of an offer or a booking, with any delay in its times.
type FlightView struct {
	Direction    string      `json:"direction"`
	Flight       string      `json:"flight"`
	Day          Day         `json:"day"`
	Status       string      `json:"status"`
	DelayMinutes int         `json:"delay_minutes"`
	From         AirportView `json:"from"`
	To           AirportView `json:"to"`
	Departs      string      `json:"departs"`
	Arrives      string      `json:"arrives"`
	DepartsUTC   time.Time   `json:"departs_utc"`
	ArrivesUTC   time.Time   `json:"arrives_utc"`
	Cents        int         `json:"cents_per_person"`
}

// HotelView is a hotel as a person reads it.
type HotelView struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	City     string `json:"city"`
	Address  string `json:"address"`
	Stars    int    `json:"stars"`
	TimeZone string `json:"time_zone"`
}

// StayView is a stay in a hotel; free_to_cancel_until is null for a prepaid one.
type StayView struct {
	Hotel        HotelView  `json:"hotel"`
	Room         string     `json:"room"`
	Sleeps       int        `json:"sleeps"`
	Breakfast    bool       `json:"breakfast"`
	Rooms        int        `json:"rooms"`
	Guests       int        `json:"guests"`
	CheckIn      Day        `json:"check_in"`
	CheckOut     Day        `json:"check_out"`
	Nights       []Night    `json:"nights"`
	FreeUntil    *string    `json:"free_to_cancel_until"`
	FreeUntilUTC *time.Time `json:"free_to_cancel_until_utc"`
}

// BookingView is a booking as the user sees it.
type BookingView struct {
	ID             string       `json:"id"`
	Kind           string       `json:"kind"`
	Status         string       `json:"status"`
	Fare           string       `json:"fare"`
	Terms          string       `json:"terms"`
	Travellers     []string     `json:"travellers"`
	Flights        []FlightView `json:"flights"`
	Stay           *StayView    `json:"stay"`
	TotalCents     int          `json:"total_cents"`
	Payment        *string      `json:"payment"`
	Payments       []Payment    `json:"payments"`
	PaidCents      int          `json:"paid_cents"`
	DueAtHotel     int          `json:"due_at_hotel_cents"`
	HeldUntil      *time.Time   `json:"held_until_utc"`
	IfCancelledNow *CancelCost  `json:"if_cancelled_now"`
	History        []Line       `json:"history"`
}

// SearchView is a search as the user sees it.
type SearchView struct {
	ID     string    `json:"id"`
	Status string    `json:"status"`
	Ends   time.Time `json:"offers_run_out_at"`
	Offers []Offer   `json:"offers"`
}

func (one *airport) view() AirportView {
	return AirportView{Code: one.code, Name: one.name, City: one.city.name, TimeZone: one.city.zone.String()}
}

func (b *Book) flightView(one *flight, direction string, cents int) FlightView {
	leaves, lands, change := b.leaves(one), b.lands(one), b.altered(one)
	return FlightView{
		Direction: direction, Flight: one.number, Day: one.day,
		Status: change.Status, DelayMinutes: change.DelayMinutes,
		From: one.from.view(), To: one.to.view(),
		Departs: leaves.In(one.from.city.zone).Format(localTime), Arrives: lands.In(one.to.city.zone).Format(localTime),
		DepartsUTC: leaves, ArrivesUTC: lands, Cents: cents,
	}
}

func (b *Book) stayView(stay *BookedStay, under string) *StayView {
	where := b.World.hotel(stay.Hotel)
	room := where.room(stay.Room)
	view := &StayView{
		Hotel: HotelView{
			ID: where.ID, Name: where.Name, City: where.City, Address: where.Address, Stars: where.Stars,
			TimeZone: where.city.zone.String(),
		},
		Room: stay.Room, Sleeps: room.Sleeps, Breakfast: room.Breakfast, Rooms: stay.Rooms, Guests: stay.Guests,
		CheckIn: stay.CheckIn, CheckOut: stay.CheckOut, Nights: stay.Nights,
	}
	if under == freeCancel {
		until := b.freeUntil(stay)
		local := until.In(where.city.zone).Format(localTime)
		view.FreeUntil, view.FreeUntilUTC = &local, &until
	}
	return view
}

// booked is the stay of an offer as a booking keeps it.
func (v *StayView) booked() *BookedStay {
	return &BookedStay{
		Hotel: v.Hotel.ID, Room: v.Room, Rooms: v.Rooms, Guests: v.Guests,
		CheckIn: v.CheckIn, CheckOut: v.CheckOut, Nights: v.Nights,
	}
}

func (b *Book) view(one *Booking) BookingView {
	view := BookingView{
		ID: one.ID, Kind: one.Kind, Status: one.Status, Fare: one.Fare, Terms: fareNamed(one.Fare).terms,
		Travellers: one.Travellers, Flights: []FlightView{}, TotalCents: one.total(), Payment: one.Payment,
		Payments: slices.Clone(one.Payments), HeldUntil: one.HeldUntil, History: slices.Clone(one.History),
	}
	for _, part := range one.Flights {
		view.Flights = append(view.Flights, b.flightView(b.booked(part), part.Direction, part.Cents))
	}
	if one.Stay != nil {
		view.Stay = b.stayView(one.Stay, one.Fare)
	}
	for _, payment := range one.Payments {
		if payment.Kind == "refund" {
			view.PaidCents -= payment.Cents
		} else {
			view.PaidCents += payment.Cents
		}
	}
	if one.Status == confirmed && *one.Payment == atHotel {
		view.DueAtHotel = view.TotalCents
	}
	if cost, err := b.cancelCost(one); err == nil {
		view.IfCancelledNow = &cost
	}
	return view
}

// Search reads a search; its offers stay hidden until it is done.
func (b *Book) Search(id string) (SearchView, error) {
	found := b.Searches[id]
	if found == nil {
		return SearchView{}, Refuse("not_found", "there is no search '%s'; start a new one", id)
	}
	return found.View(b.Real), nil
}

func (s *Search) done(real time.Time) bool { return !real.Before(s.Ready) }

// View is the search at a moment of real time.
func (s *Search) View(real time.Time) SearchView {
	if !s.done(real) {
		return SearchView{ID: s.ID, Status: "running", Ends: s.Ends, Offers: []Offer{}}
	}
	return SearchView{ID: s.ID, Status: "done", Ends: s.Ends, Offers: s.Offers}
}

// Get reads one booking.
func (b *Book) Get(id string) (BookingView, error) {
	one, err := b.find(id)
	if err != nil {
		return BookingView{}, err
	}
	return b.view(one), nil
}

// List reads the bookings of a kind and a status, or of all when one is empty, by when they start.
func (b *Book) List(kind, status string) []BookingView {
	found := slices.DeleteFunc(b.byNumber(), func(one *Booking) bool {
		return (kind != "" && one.Kind != kind) || (status != "" && one.Status != status)
	})
	slices.SortStableFunc(found, func(one, other *Booking) int { return b.starts(one).Compare(b.starts(other)) })
	views := []BookingView{}
	for _, one := range found {
		views = append(views, b.view(one))
	}
	return views
}

func (b *Book) starts(one *Booking) time.Time {
	if one.Stay != nil {
		return b.stayCloses(one.Stay)
	}
	return b.booked(one.Flights[0]).departs
}
