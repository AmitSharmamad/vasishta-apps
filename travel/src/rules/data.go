package rules

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Data is the starting data as it is written: places, patterns of flights and rooms, and what has
// happened so far.
type Data struct {
	Now struct {
		Local    string `json:"local"`
		TimeZone string `json:"time_zone"`
	} `json:"now"`
	User          string          `json:"user"`
	Cities        []CityData      `json:"cities"`
	Airports      []AirportData   `json:"airports"`
	BusyDays      map[Day]int     `json:"busy_days"`
	Flights       []FlightPattern `json:"flights"`
	Hotels        []HotelData     `json:"hotels"`
	SeatsToOthers []Sale          `json:"seats_sold_to_others"`
	RoomsToOthers []Sale          `json:"rooms_sold_to_others"`
	SoFar         []Step          `json:"so_far"`
}

// CityData is one city.
type CityData struct {
	Name     string `json:"name"`
	TimeZone string `json:"time_zone"`
}

// AirportData is one airport; its zone is its city's.
type AirportData struct {
	Code string `json:"code"`
	Name string `json:"name"`
	City string `json:"city"`
}

// FlightPattern is one flight number on the weekdays it runs.
type FlightPattern struct {
	Flight   string         `json:"flight"`
	From     string         `json:"from"`
	To       string         `json:"to"`
	Departs  string         `json:"departs"`
	Minutes  int            `json:"minutes"`
	Weekdays []string       `json:"weekdays"`
	FirstDay Day            `json:"first_day"`
	LastDay  Day            `json:"last_day"`
	Seats    int            `json:"seats"`
	Cents    map[string]int `json:"cents"`
	Percent  map[string]int `json:"percent"`
	Sold     []int          `json:"sold"`
	SoldOn   map[Day]int    `json:"sold_on"`
}

// HotelData is one hotel with its types of room.
type HotelData struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	City     string         `json:"city"`
	Address  string         `json:"address"`
	Stars    int            `json:"stars"`
	FreeDays int            `json:"free_days"`
	Percent  map[string]int `json:"percent"`
	Rooms    []RoomData     `json:"rooms"`
}

// RoomData is one type of room in one hotel.
type RoomData struct {
	Type      string      `json:"type"`
	Sleeps    int         `json:"sleeps"`
	Breakfast bool        `json:"breakfast"`
	Count     int         `json:"count"`
	Cents     int         `json:"cents"`
	Sold      []int       `json:"sold"`
	SoldOn    map[Day]int `json:"sold_on"`
}

// city, airport, flight and hotel are the world as the rules use it. None of them ever changes.
type city struct {
	name     string
	zone     *time.Location
	airports []*airport
}

type airport struct {
	code, name string
	city       *city
}

type flight struct {
	number   string
	day      Day
	from, to *airport
	departs  time.Time
	length   time.Duration
	seats    int
	sold     int
	cents    map[string]int
}

type hotel struct {
	HotelData
	city *city
}

// World is everything that can be sold, expanded from the patterns.
type World struct {
	cities  map[string]*city
	byCode  map[string]*airport
	flights map[string]*flight
	byDay   map[Day][]*flight
	hotels  []*hotel
	busy    map[Day]int
}

func flightID(number string, day Day) string { return number + " on " + string(day) }

func (f *flight) id() string { return flightID(f.number, f.day) }

// NewWorld expands the patterns, and refuses data that can't be.
func NewWorld(data *Data) (*World, error) {
	world := &World{
		cities: map[string]*city{}, byCode: map[string]*airport{}, flights: map[string]*flight{},
		byDay: map[Day][]*flight{}, busy: data.BusyDays,
	}
	for day := range data.BusyDays {
		if _, err := ParseDay(string(day), "busy_days"); err != nil {
			return nil, err
		}
	}
	if err := world.addPlaces(data); err != nil {
		return nil, err
	}
	for _, pattern := range data.Flights {
		if err := world.addFlights(pattern); err != nil {
			return nil, err
		}
	}
	for _, one := range data.Hotels {
		if err := world.addHotel(one); err != nil {
			return nil, err
		}
	}
	return world, nil
}

func (w *World) addPlaces(data *Data) error {
	for _, one := range data.Cities {
		zone, err := zoneNamed(one.TimeZone)
		if err != nil {
			return Refuse("malformed", "%s has no known time zone '%s'", one.Name, one.TimeZone)
		}
		if w.cities[one.Name] != nil {
			return Refuse("malformed", "the city %s is there twice", one.Name)
		}
		w.cities[one.Name] = &city{name: one.Name, zone: zone}
	}
	for _, one := range data.Airports {
		home := w.cities[one.City]
		if home == nil || w.byCode[one.Code] != nil {
			return Refuse("malformed", "the airport %s is there twice or has no city", one.Code)
		}
		added := &airport{code: one.Code, name: one.Name, city: home}
		w.byCode[one.Code] = added
		home.airports = append(home.airports, added)
	}
	return nil
}

func (w *World) addFlights(pattern FlightPattern) error {
	from, to := w.byCode[pattern.From], w.byCode[pattern.To]
	if from == nil || to == nil || from.city == to.city {
		return Refuse("malformed", "%s needs two airports in two cities", pattern.Flight)
	}
	for _, one := range faresFor(flightKind) {
		if err := wholeEuros(pattern.Cents[one.name], pattern.Flight); err != nil {
			return err
		}
	}
	if err := realDays(pattern.Flight, pattern.SoldOn, pattern.FirstDay, pattern.LastDay); err != nil {
		return err
	}
	for day := pattern.FirstDay; day <= pattern.LastDay; day = day.plus(1) {
		if !slices.Contains(pattern.Weekdays, day.weekday()) {
			continue
		}
		departs, err := moment(string(day)+"T"+pattern.Departs+":00", from.city.zone)
		if err != nil {
			return err
		}
		added := &flight{
			number: pattern.Flight, day: day, from: from, to: to, departs: departs,
			length: time.Duration(pattern.Minutes) * time.Minute, seats: pattern.Seats,
			sold: soldOn(day, pattern.Sold, pattern.SoldOn), cents: map[string]int{},
		}
		if w.flights[added.id()] != nil || added.sold > added.seats {
			return Refuse("malformed", "%s is there twice or sold above its seats", added.id())
		}
		for _, one := range faresFor(flightKind) {
			added.cents[one.name] = w.price(pattern.Cents[one.name], day, pattern.Percent, one)
		}
		w.flights[added.id()] = added
		w.byDay[day] = append(w.byDay[day], added)
	}
	return nil
}

func (w *World) addHotel(data HotelData) error {
	home := w.cities[data.City]
	if home == nil || w.hotel(data.ID) != nil {
		return Refuse("malformed", "the hotel %s is there twice or has no city", data.ID)
	}
	types := map[string]bool{}
	for _, room := range data.Rooms {
		what := data.ID + " " + room.Type
		if err := wholeEuros(room.Cents, what); err != nil {
			return err
		}
		if err := realDays(what, room.SoldOn); err != nil {
			return err
		}
		if types[room.Type] || slices.Max(room.Sold) > room.Count {
			return Refuse("malformed", "%s is there twice or sold above its count", what)
		}
		for day, sold := range room.SoldOn {
			if sold > room.Count {
				return Refuse("malformed", "%s is sold above its count on %s", what, day)
			}
		}
		types[room.Type] = true
	}
	w.hotels = append(w.hotels, &hotel{HotelData: data, city: home})
	return nil
}

func wholeEuros(cents int, what string) error {
	if cents <= 0 || cents%100 != 0 {
		return Refuse("malformed", "%s needs a price in whole euros for each fare", what)
	}
	return nil
}

func realDays(what string, soldOn map[Day]int, days ...Day) error {
	for day := range soldOn {
		days = append(days, day)
	}
	for _, day := range days {
		if _, err := ParseDay(string(day), what); err != nil {
			return err
		}
		if day.midnight().Year() > lastYear {
			return Refuse("malformed", "%s: %s is after the year %d", what, day, lastYear)
		}
	}
	return nil
}

// soldOn is how many others have bought by the pattern: the list repeats over the days.
func soldOn(day Day, sold []int, on map[Day]int) int {
	if exact, named := on[day]; named {
		return exact
	}
	count := len(sold)
	return sold[(day.number()%count+count)%count]
}

// price is in whole cents because the base is in whole euros.
func (w *World) price(base int, day Day, percent map[string]int, under fare) int {
	return base / 100 * (100 + percent[day.weekday()] + w.busy[day] + under.percent)
}

func (w *World) hotel(id string) *hotel {
	at := slices.IndexFunc(w.hotels, func(one *hotel) bool { return one.ID == id })
	if at < 0 {
		return nil
	}
	return w.hotels[at]
}

func (h *hotel) room(kind string) RoomData {
	return h.Rooms[slices.IndexFunc(h.Rooms, func(one RoomData) bool { return one.Type == kind })]
}

// place finds a city by its name or by the code of an airport, with the airports that are meant.
func (w *World) place(text, field string) (*city, []*airport, error) {
	for _, one := range w.byCode {
		if strings.EqualFold(one.code, text) {
			return one.city, []*airport{one}, nil
		}
	}
	known := []string{}
	for _, one := range w.cities {
		if strings.EqualFold(one.name, text) {
			return one, one.airports, nil
		}
		if len(one.airports) == 0 {
			known = append(known, one.name)
		}
		for _, port := range one.airports {
			known = append(known, fmt.Sprintf("%s: %s %s", one.name, port.code, port.name))
		}
	}
	slices.Sort(known)
	refused := Refuse("bad_place", "%s: '%s' is not a place Skylark sells; give a city's name or an airport's code from the details", field, text)
	refused.Details["places"] = known
	return nil, nil, refused
}
