package rules

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// NewBooking books or holds an offer.
type NewBooking struct {
	Offer      string   `json:"offer_id"`
	Travellers []string `json:"travellers"`
	Payment    string   `json:"payment"`
	RequestID  string   `json:"request_id"`
}

// NewChange takes an offer from a change search.
type NewChange struct {
	Offer     string `json:"offer_id"`
	RequestID string `json:"request_id"`
}

// CancelCost is what cancelling costs, and what moves on the card for it.
type CancelCost struct {
	Fee    int `json:"fee_cents"`
	Refund int `json:"refund_cents"`
	Charge int `json:"charge_cents"`
}

func (b *Book) find(id string) (*Booking, error) {
	one := b.State.Bookings[id]
	if one == nil {
		return nil, Refuse("not_found", "there is no booking '%s'; GET /bookings lists them", id)
	}
	return one, nil
}

// alive finds a booking that is held or confirmed.
func (b *Book) alive(id string) (*Booking, error) {
	one, err := b.find(id)
	if err != nil {
		return nil, err
	}
	switch one.Status {
	case cancelled:
		return nil, Refuse("already_cancelled", "%s is cancelled; search again and make a new booking", id)
	case expired:
		return nil, Refuse("hold_expired", "the hold %s ended unpaid; search again and make a new booking", id)
	}
	return one, nil
}

// changeable finds a confirmed booking.
func (b *Book) changeable(id string) (*Booking, error) {
	one, err := b.alive(id)
	if err != nil {
		return nil, err
	}
	if one.Status == held {
		return nil, Refuse("not_confirmed", "%s is only held and can't be changed; cancel it for free and hold another offer, or confirm it first", id)
	}
	return one, nil
}

// offer finds an offer and the search it came from, once that search is done.
func (b *Book) offer(id string) (Offer, *Search, error) {
	for _, search := range b.Searches {
		for _, one := range search.Offers {
			if one.ID == id && search.done(b.Real) {
				return one, search, nil
			}
		}
	}
	return Offer{}, nil, Refuse("not_found", "there is no offer '%s'; give an offer's id from a search that is done", id)
}

func (b *Book) runOut(search *Search) bool { return !b.State.Now.Before(search.Ends) }

// once gives back the booking of a request that was already carried out. The key names the
// operation and the request id, and body is all that was asked.
func (b *Book) once(key, body string, act func() (*Booking, error)) (BookingView, error) {
	if before, found := b.State.Requests[key]; found {
		if before.Body != body {
			return BookingView{}, Refuse("request_id_used", "this request_id was used for another request, on %s; give a new one", before.Booking)
		}
		return b.Get(before.Booking)
	}
	one, err := act()
	if err != nil {
		return BookingView{}, err
	}
	b.State.Requests[key] = Request{Body: body, Booking: one.ID}
	return b.view(one), nil
}

func written(asked any) string {
	body, err := json.Marshal(asked)
	if err != nil {
		panic(err)
	}
	return string(body)
}

// Create books an offer or holds it.
func (b *Book) Create(asked NewBooking) (BookingView, error) {
	return b.once("book "+asked.RequestID, written(asked), func() (*Booking, error) {
		offer, search, err := b.offer(asked.Offer)
		if err != nil {
			return nil, err
		}
		if b.runOut(search) {
			return nil, Refuse("offer_expired", "%s ran out at %s; search again", offer.ID, search.Ends.Format(time.RFC3339))
		}
		if search.Booking != "" {
			return nil, Refuse("wrong_offer", "%s is a change for %s; use it with POST /bookings/%s/change", offer.ID, search.Booking, search.Booking)
		}
		return b.reserve(offer, asked.Travellers, asked.Payment)
	})
}

// reserve makes the booking if its seats or rooms are still there.
func (b *Book) reserve(offer Offer, travellers []string, payment string) (*Booking, error) {
	if err := fitting(offer, travellers); err != nil {
		return nil, err
	}
	if err := payable(payment, offer.Fare); err != nil {
		return nil, err
	}
	one := &Booking{
		Kind: offer.Kind, Status: held, Fare: offer.Fare, Travellers: travellers,
		Flights: []BookedFlight{}, Payments: []Payment{}, History: []Line{},
	}
	closes, err := b.take(offer, "")
	if err != nil {
		return nil, err
	}
	for _, part := range offer.Flights {
		one.Flights = append(one.Flights, part.booked(part.Cents))
	}
	if offer.Stay != nil {
		one.Stay = offer.Stay.booked()
	}
	b.State.LastBooking++
	one.ID = fmt.Sprintf("%s%d", bookingPrefix, b.State.LastBooking)
	b.State.Bookings[one.ID] = one
	if payment != onHold {
		b.settle(one, payment)
		return one, nil
	}
	until := b.State.Now.Add(holdsLast)
	if closes.Before(until) {
		until = closes
	}
	one.HeldUntil = &until
	b.wrote(one, held, "")
	return one, nil
}

func (v FlightView) booked(cents int) BookedFlight {
	return BookedFlight{Direction: v.Direction, Flight: v.Flight, Day: v.Day, Cents: cents}
}

// take checks that the offer can still be had, and gives the time when its sale closes. The rooms
// of the booking named in except count as free.
func (b *Book) take(offer Offer, except string) (time.Time, error) {
	if offer.Stay != nil {
		stay := offer.Stay.booked()
		where := b.World.hotel(stay.Hotel)
		closes := b.stayCloses(stay)
		if !b.State.Now.Before(closes) {
			return closes, b.stayClosed(stay)
		}
		left := b.roomsFree(where, where.room(stay.Room), stay.CheckIn, stay.CheckOut, except)
		if left < stay.Rooms {
			return closes, soldOut(fmt.Sprintf("%s, room type %s, for these nights", where.Name, stay.Room), left)
		}
		return closes, nil
	}
	first := b.World.flights[flightID(offer.Flights[0].Flight, offer.Flights[0].Day)]
	for _, part := range offer.Flights {
		if one := b.World.flights[flightID(part.Flight, part.Day)]; !b.onSale(one) {
			return time.Time{}, b.flightClosed(one)
		}
	}
	for _, part := range offer.Flights {
		one := b.World.flights[flightID(part.Flight, part.Day)]
		if left := b.seatsFree(one); left < offer.Passengers {
			return time.Time{}, soldOut(one.id(), left)
		}
	}
	return b.flightCloses(first), nil
}

func fitting(offer Offer, travellers []string) error {
	if offer.Kind == flightKind && len(travellers) != offer.Passengers {
		return Refuse("bad_travellers", "the offer is for %d passengers and %d names were given; give one name for each", offer.Passengers, len(travellers))
	}
	if len(travellers) > offer.Passengers {
		return Refuse("bad_travellers", "the offer is for %d guests and %d names were given; give one name for each at most", offer.Passengers, len(travellers))
	}
	seen := map[string]bool{}
	for _, name := range travellers {
		plain := strings.ToLower(strings.TrimSpace(name))
		if plain == "" || seen[plain] {
			return Refuse("bad_travellers", "'%s' is blank or there twice; give each traveller's name once", name)
		}
		seen[plain] = true
	}
	return nil
}

func payable(payment, under string) error {
	if payment == atHotel && under != freeCancel {
		return Refuse("bad_payment", "the fare %s is paid by card; at_hotel is only for free_cancel", under)
	}
	return nil
}

// settle confirms a booking and charges the card, unless it is paid at the hotel.
func (b *Book) settle(one *Booking, payment string) {
	one.Status, one.Payment = confirmed, &payment
	if payment == byCard {
		b.pay(one, one.total(), "booking")
	}
	b.wrote(one, confirmed, "")
}

// Confirm pays for a hold.
func (b *Book) Confirm(id, payment string) (BookingView, error) {
	one, err := b.alive(id)
	if err != nil {
		return BookingView{}, err
	}
	if one.Status != held {
		return BookingView{}, Refuse("not_held", "%s is confirmed already; there is nothing to pay", id)
	}
	if err := payable(payment, one.Fare); err != nil {
		return BookingView{}, err
	}
	b.settle(one, payment)
	return b.view(one), nil
}

// Change puts an offer from a change search in the place of a flight, or of a stay's days.
func (b *Book) Change(id string, asked NewChange) (BookingView, error) {
	return b.once("change "+asked.RequestID, id+" "+written(asked), func() (*Booking, error) {
		one, err := b.changeable(id)
		if err != nil {
			return nil, err
		}
		offer, search, err := b.offer(asked.Offer)
		if err != nil {
			return nil, err
		}
		if search.Booking != id {
			return nil, Refuse("wrong_offer", "%s is not a change for %s; start one with POST /change-searches", offer.ID, id)
		}
		if b.runOut(search) || search.TimesChanged != one.TimesChanged {
			return nil, Refuse("offer_expired", "%s ran out, or %s was changed since; start another change search", offer.ID, id)
		}
		return one, b.change(one, offer)
	})
}

func (b *Book) change(one *Booking, offer Offer) error {
	if one.Stay != nil {
		return b.changeStay(one, offer)
	}
	return b.changeFlight(one, offer)
}

func (b *Book) changeFlight(one *Booking, offer Offer) error {
	next := offer.Flights[0]
	part := one.flight(next.Direction)
	if now := b.booked(*part); !b.open(now) {
		return b.flightClosed(now)
	}
	if _, err := b.take(offer, ""); err != nil {
		return err
	}
	cost := b.flightChangeCost(one, part, next.Day, next.Cents)
	price := next.Cents
	if cost.keepsPrice {
		price = part.Cents
	}
	about := flightID(part.Flight, part.Day) + " to " + flightID(next.Flight, next.Day)
	*part = next.booked(price)
	b.changed(one, cost, about)
	return nil
}

func (b *Book) changeStay(one *Booking, offer Offer) error {
	if !b.State.Now.Before(b.stayCloses(one.Stay)) {
		return b.stayClosed(one.Stay)
	}
	if _, err := b.take(offer, one.ID); err != nil {
		return err
	}
	cost := b.stayChangeCost(one, offer.TotalCents)
	next := offer.Stay.booked()
	about := fmt.Sprintf("%s to %s became %s to %s", one.Stay.CheckIn, one.Stay.CheckOut, next.CheckIn, next.CheckOut)
	one.Stay = next
	b.changed(one, cost, about)
	return nil
}

func (b *Book) changed(one *Booking, cost ChangeCost, about string) {
	b.pay(one, cost.Charge-cost.Refund, "change")
	one.TimesChanged++
	b.wrote(one, "changed", about)
}

// flightChangeCost is for one flight of the booking becoming another, on that day at that price.
func (b *Book) flightChangeCost(one *Booking, part *BookedFlight, day Day, cents int) ChangeCost {
	people := len(one.Travellers)
	cost := ChangeCost{Fee: fareNamed(one.Fare).change * people, Difference: (cents - part.Cents) * people}
	if one.Fare == light {
		cost.Difference = max(0, cost.Difference)
	}
	if b.disrupted(b.booked(*part)) {
		cost.Fee = 0
		if apart := day.number() - part.Day.number(); max(apart, -apart) <= freeChangeDays {
			cost.Difference, cost.keepsPrice = 0, true
		}
	}
	return cost.onCard(cost.Fee + cost.Difference)
}

// stayChangeCost is for the booking's stay becoming one with that total.
func (b *Book) stayChangeCost(one *Booking, total int) ChangeCost {
	cost := ChangeCost{Fee: b.lateFee(one.Stay), Difference: total - one.total()}
	if *one.Payment == atHotel {
		return cost.onCard(cost.Fee)
	}
	return cost.onCard(cost.Fee + cost.Difference)
}

func (c ChangeCost) onCard(cents int) ChangeCost {
	c.Charge, c.Refund = max(0, cents), max(0, -cents)
	return c
}

// lateFee is the first night once the free time is over.
func (b *Book) lateFee(stay *BookedStay) int {
	if b.State.Now.Before(b.freeUntil(stay)) {
		return 0
	}
	return stay.firstNight()
}

// Cancel ends a whole booking.
func (b *Book) Cancel(id string) (BookingView, error) {
	one, err := b.alive(id)
	if err != nil {
		return BookingView{}, err
	}
	cost, err := b.cancelCost(one)
	if err != nil {
		return BookingView{}, err
	}
	b.pay(one, cost.Charge-cost.Refund, "cancellation")
	one.Status = cancelled
	b.wrote(one, cancelled, "")
	return b.view(one), nil
}

// cancelCost is what cancelling would cost now, or why it can't be done.
func (b *Book) cancelCost(one *Booking) (CancelCost, error) {
	if _, err := b.alive(one.ID); err != nil {
		return CancelCost{}, err
	}
	if one.Status == held {
		return CancelCost{}, nil
	}
	if one.Stay == nil {
		return b.flightCancelCost(one)
	}
	if !b.State.Now.Before(b.stayCloses(one.Stay)) {
		return CancelCost{}, b.stayClosed(one.Stay)
	}
	fee := one.total()
	if one.Fare == freeCancel {
		fee = b.lateFee(one.Stay)
	}
	if *one.Payment == atHotel {
		return CancelCost{Fee: fee, Charge: fee}, nil
	}
	return CancelCost{Fee: fee, Refund: one.total() - fee}, nil
}

func (b *Book) flightCancelCost(one *Booking) (CancelCost, error) {
	fee := fareNamed(one.Fare).cancel
	prices := []int{}
	for _, part := range one.Flights {
		booked := b.booked(part)
		if !b.open(booked) {
			continue
		}
		prices = append(prices, part.Cents)
		if b.disrupted(booked) {
			fee = 0
		}
	}
	if len(prices) == 0 {
		return CancelCost{}, b.flightClosed(b.booked(one.Flights[len(one.Flights)-1]))
	}
	cost := CancelCost{}
	for _, price := range prices {
		kept := min(price, fee) * len(one.Travellers)
		cost.Fee += kept
		cost.Refund += price*len(one.Travellers) - kept
	}
	return cost, nil
}

func (b *Book) flightClosed(one *flight) *Refused {
	if b.grounded(one) {
		return Refuse("closed", "%s was cancelled by the airline; search for another flight", one.id())
	}
	return Refuse(
		"closed", "%s closed at %s, 60 minutes before it leaves; it can't be booked, changed or cancelled any more",
		one.id(), b.flightCloses(one).Format(time.RFC3339),
	)
}

func (b *Book) stayClosed(stay *BookedStay) *Refused {
	return Refuse(
		"closed", "the stay from %s at %s closed at 18:00 local time that day; it can't be booked, changed or cancelled any more",
		stay.CheckIn, b.World.hotel(stay.Hotel).Name,
	)
}
