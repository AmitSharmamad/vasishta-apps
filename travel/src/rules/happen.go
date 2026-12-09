package rules

import (
	"fmt"
	"slices"
)

const others = "other travellers"

func (b *Book) flightFrom(number string, day Day) (*flight, error) {
	one := b.World.flights[flightID(number, day)]
	if one == nil {
		return nil, Refuse("not_found", "there is no flight %s", flightID(number, day))
	}
	return one, nil
}

// Delay makes a flight leave and arrive this many minutes later than planned. Delays only grow, so
// a hold never outlasts the closing of its flight.
func (b *Book) Delay(number string, day Day, minutes int) error {
	one, err := b.yetToLeave(number, day)
	if err != nil {
		return err
	}
	if before := b.altered(one).DelayMinutes; minutes <= before {
		return Refuse("malformed", "%s is %d minutes late already; give more", one.id(), before)
	}
	b.State.Flights[one.id()] = FlightChange{Flight: number, Day: day, Status: "delayed", DelayMinutes: minutes}
	b.tell(one, "flight.delayed", "flight_delayed", fmt.Sprintf("%s by %d minutes", one.id(), minutes))
	return nil
}

// Ground is the airline cancelling a flight; its holds end.
func (b *Book) Ground(number string, day Day) error {
	one, err := b.yetToLeave(number, day)
	if err != nil {
		return err
	}
	b.State.Flights[one.id()] = FlightChange{
		Flight: number, Day: day, Status: cancelled, DelayMinutes: b.altered(one).DelayMinutes,
	}
	b.tell(one, "flight.cancelled", "flight_cancelled", one.id())
	return nil
}

func (b *Book) yetToLeave(number string, day Day) (*flight, error) {
	one, err := b.flightFrom(number, day)
	if err != nil {
		return nil, err
	}
	if b.grounded(one) || !b.leaves(one).After(b.State.Now) {
		return nil, Refuse("closed", "%s has left or was cancelled", one.id())
	}
	return one, nil
}

// tell writes what the airline did into each booking that has the flight, and gives notice of it.
func (b *Book) tell(one *flight, notice, what, about string) {
	for _, booking := range b.byNumber() {
		at := slices.IndexFunc(booking.Flights, func(part BookedFlight) bool { return b.booked(part) == one })
		if at < 0 || !booking.active() {
			continue
		}
		b.wrote(booking, what, about)
		if booking.Status == held && b.grounded(one) {
			b.expire(booking)
		}
		view := b.view(booking)
		b.Notices = append(b.Notices, Notice{Type: notice, Flight: &view.Flights[at], Booking: view})
	}
}

// SellSeats sells seats of a flight to other travellers.
func (b *Book) SellSeats(number string, day Day, seats int) error {
	return b.sell(Sale{Traveller: others, Flight: number, Day: day, Seats: seats})
}

// Fill sells every free room of a hotel to others, night by night.
func (b *Book) Fill(id string, checkIn, checkOut Day) error {
	where := b.World.hotel(id)
	if where == nil {
		return Refuse("not_found", "there is no hotel '%s'", id)
	}
	if err := stayLength(checkIn, checkOut); err != nil {
		return err
	}
	before := len(b.State.Sales)
	for _, room := range where.Rooms {
		for night := checkIn; night < checkOut; night = night.plus(1) {
			free := b.roomsFree(where, room, night, night.plus(1), "")
			if free == 0 {
				continue
			}
			sale := Sale{Traveller: others, Hotel: id, Room: room.Type, CheckIn: night, CheckOut: night.plus(1), Rooms: free}
			if err := b.sell(sale); err != nil {
				return err
			}
		}
	}
	if len(b.State.Sales) == before {
		return soldOut(where.Name, 0)
	}
	return nil
}

// sell writes down what somebody else bought, if it is there to be had.
func (b *Book) sell(sale Sale) error {
	if sale.Hotel == "" {
		one, err := b.flightFrom(sale.Flight, sale.Day)
		if err != nil {
			return err
		}
		if !b.onSale(one) {
			return b.flightClosed(one)
		}
		if left := b.seatsFree(one); left < sale.Seats {
			return soldOut(one.id(), left)
		}
	} else {
		where := b.World.hotel(sale.Hotel)
		at := -1
		if where != nil {
			at = slices.IndexFunc(where.Rooms, func(one RoomData) bool { return one.Type == sale.Room })
		}
		if at < 0 {
			return Refuse("not_found", "there is no room type '%s' in a hotel '%s'", sale.Room, sale.Hotel)
		}
		if err := stayLength(sale.CheckIn, sale.CheckOut); err != nil {
			return err
		}
		if left := b.roomsFree(where, where.Rooms[at], sale.CheckIn, sale.CheckOut, ""); left < sale.Rooms {
			return soldOut(where.Name, left)
		}
	}
	sale.ID = fmt.Sprintf("sale_%d", len(b.State.Sales)+1)
	b.State.Sales[sale.ID] = sale
	return nil
}
