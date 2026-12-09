package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"
)

// Step is one of the user's bookings in the data, or what the airline did to it.
type Step struct {
	At                         time.Time
	Do, Booking, Fare, Payment string
	Direction                  string
	Travellers                 []string
	Minutes                    int
	Flights                    []struct{ Flight, Day string }
	Stay                       *struct {
		Hotel, Room   string
		Rooms, Guests int
		CheckIn       string `json:"check_in"`
		CheckOut      string `json:"check_out"`
	}
}

// theStory starts the app with the real starting data.
func theStory(t testing.TB) (*App, []byte) {
	t.Helper()
	a := start(t)
	data, err := os.ReadFile("../data/travel.json")
	a.must(err)
	a.controlled(http.MethodPost, "/reset", json.RawMessage(data))
	return a, data
}

// told is the model of the real data with every step played through it.
func told(t testing.TB, data []byte) *Model {
	t.Helper()
	m := model(t, data, time.Time{})
	var story struct {
		SoFar []Step `json:"so_far"`
	}
	if err := json.Unmarshal(data, &story); err != nil {
		t.Fatal(err)
	}
	trips := map[string]*Trip{}
	for _, step := range story.SoFar {
		m.forward(step.At)
		legs, code := []Leg{}, ""
		for _, one := range step.Flights {
			fare := step.Fare
			if fare == "" && step.Booking != "" {
				fare = trips[step.Booking].Fare
			}
			legs = append(legs, m.leg(one.Flight, one.Day, fare))
		}
		switch step.Do {
		case "book":
			wish := &Wish{Fare: step.Fare, People: len(step.Travellers), Legs: legs, At: m.Now}
			if step.Stay != nil {
				wish.People, wish.Stay = step.Stay.Guests, m.stay(step)
			}
			if code = m.book(wish, step.Travellers, step.Payment); code == "" {
				trips[step.Booking] = m.Trips[len(m.Trips)-1]
				trips[step.Booking].ID = step.Booking
			}
		case "cancel":
			code = m.cancel(trips[step.Booking])
		case "change":
			trip, which := trips[step.Booking], 0
			if step.Direction == "home" {
				which = 1
			}
			code = m.change(trip, &Wish{Legs: legs, At: m.Now, Trip: trip, Changes: trip.Changes, Which: which})
		default:
			code = m.disrupt(legs[0], step.Minutes)
		}
		if code != "" {
			t.Fatalf("%v: %s", step, code)
		}
	}
	m.forward(time.Date(2027, 3, 22, 8, 0, 0, 0, time.UTC))
	return m
}

func (m *Model) leg(number, day, fare string) Leg {
	for _, one := range m.World.Flights {
		if one.Flight == number {
			for _, leg := range m.legs(one.From, one.To, day, fare) {
				if leg.Pattern.Flight == number {
					return leg
				}
			}
		}
	}
	panic("no flight " + number + " on " + day)
}

func (m *Model) stay(step Step) *Days {
	for at := range m.World.Hotels {
		inn := &m.World.Hotels[at]
		for which := range inn.Rooms {
			if inn.ID == step.Stay.Hotel && inn.Rooms[which].Type == step.Stay.Room {
				return m.priced(inn, &inn.Rooms[which], step.Fare, step.Stay.CheckIn, step.Stay.CheckOut, step.Stay.Rooms, step.Stay.Guests)
			}
		}
	}
	panic("no room " + step.Stay.Hotel)
}

// Every booking of the story is as the rules make it: prices, fees, refunds, history.
func TestStartingDataTheUsersBookings(t *testing.T) {
	a, data := theStory(t)
	m := told(t, data)
	same(t, "bookings", len(a.good(http.MethodGet, "/bookings", nil)["bookings"].([]any)), len(m.Trips))
	for _, trip := range m.Trips {
		same(t, trip.ID, seen(t, a.get(trip.ID)), m.view(trip))
	}
	for id, status := range map[string]string{"SKY-48213": "confirmed", "SKY-48214": "confirmed", "SKY-48190": "expired", "SKY-48302": "held", "SKY-47102": "confirmed"} {
		same(t, id, a.get(id)["status"], status)
	}
	same(t, "19:30 in Berlin", a.get("SKY-48302")["held_until_utc"], "2027-03-22T18:30:00Z")
	a.forward("2027-03-22T18:29:59Z")
	same(t, "before it", a.get("SKY-48302")["status"], "held")
	a.forward("2027-03-22T18:30:00Z")
	same(t, "at it", a.get("SKY-48302")["status"], "expired")
}

func TestStartingDataTheCountsAndTheDate(t *testing.T) {
	a, data := theStory(t)
	world := model(t, data, time.Time{}).World
	same(t, "airports, cities and hotels", []int{len(world.Airports), len(world.Cities), len(world.Hotels)}, []int{12, 10, 25})
	same(t, "now", a.controlled(http.MethodGet, "/health", nil)["now"], "2027-03-22T08:00:00Z")
	places := a.mustRefuse("bad_place", http.MethodPost, "/flight-searches", Object{"from": "Atlantis", "to": "BER", "day": "2027-04-07", "passengers": 1})
	same(t, "places", len(places["places"].([]any)), 12)
	same(t, "the next number", a.book(a.flights("BER", "LIS", "2027-04-09", "", 1)[0], "hold", ann)["id"], "SKY-48303")
	airports := map[string]int{}
	for _, one := range world.Airports {
		airports[one.City]++
	}
	same(t, "cities with two airports", []int{airports["London"], airports["New York"], airports["Berlin"]}, []int{2, 2, 1})
}

// Every route on every day, with prices, seats left and order worked out from the patterns.
func TestStartingDataEveryFlight(t *testing.T) {
	a, data := theStory(t)
	m, done, found := told(t, data), map[string]bool{}, 0
	for _, one := range m.World.Flights {
		from, to := m.cityOf(one.From), m.cityOf(one.To)
		if done[from+to] {
			continue
		}
		done[from+to] = true
		for day := "2027-03-22"; day <= "2027-07-01"; day = plus(day, 1) {
			want := m.flightWishes(from, to, day, "", 1)
			found += len(want)
			got := a.flights(from, to, day, "", 1)
			same(t, fmt.Sprint(from, to, day), described(t, got), wishes(want))
			for at := range min(len(got), len(want)) {
				same(t, "left", got[at]["left"], m.seats(want[at].Legs[0]))
			}
		}
		for day := "2027-03-24"; day < "2027-06-20"; day = plus(day, 9) {
			for nights := range 5 {
				back := plus(day, nights)
				same(t, fmt.Sprint(from, to, day, back), described(t, a.flights(from, to, day, back, 2)), wishes(m.flightWishes(from, to, day, back, 2)))
			}
		}
	}
	if found < 2000 {
		t.Error("too few offers to say much:", found)
	}
}

func TestStartingDataEveryHotel(t *testing.T) {
	a, data := theStory(t)
	m, hotels := told(t, data), map[any]bool{}
	for _, city := range m.World.Cities {
		for day := "2027-03-22"; day < "2027-06-20"; day = plus(day, 4) {
			for nights := 1; nights <= 3; nights++ {
				asked := Object{"city": city.Name, "check_in": day, "check_out": plus(day, nights), "guests": nights, "rooms": 1 + nights/2}
				want := m.stayWishes(city.Name, day, plus(day, nights), nights, 1+nights/2)
				got := a.offers("/hotel-searches", asked)
				same(t, fmt.Sprint(asked), described(t, got), wishes(want))
				for at := range min(len(got), len(want)) {
					same(t, "left", got[at]["left"], m.free(want[at].Stay, nil))
					hotels[dig(t, got[at], "stay", "hotel", "id")] = true
				}
			}
		}
	}
	same(t, "hotels found", len(hotels), 25)
}

func described(t testing.TB, offers []Object) []string {
	t.Helper()
	found := []string{}
	for _, one := range offers {
		found = append(found, offered(t, one))
	}
	return found
}

func wishes(all []*Wish) []string {
	found := []string{}
	for _, one := range all {
		found = append(found, wished(one))
	}
	return found
}

// Base prices are whole euros, so that a percentage never leaves part of a cent (rule 53).
func TestRule53BasePricesOfTheRealDataAreWholeEuros(t *testing.T) {
	_, data := theStory(t)
	world := model(t, data, time.Time{}).World
	for _, one := range world.Flights {
		for fare, cents := range one.Cents {
			same(t, one.Flight+fare, cents%100, 0)
		}
	}
	for _, inn := range world.Hotels {
		for _, kind := range inn.Rooms {
			same(t, inn.ID+kind.Type, kind.Cents%100, 0)
		}
	}
}
