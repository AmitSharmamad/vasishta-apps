package rules

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	// The time zones, so that every machine has the same ones.
	_ "time/tzdata"
)

const (
	minute = 60
	hour   = 60 * minute
	day    = 24 * hour
	// step is how far apart two readings are (14).
	step = 30 * minute
)

// Moment is a time in whole seconds since 1970, written as Berlin shows it.
type Moment int64

const momentForm = "2006-01-02T15:04:05-07:00"

// Every time given lies from the first of these to the last.
const (
	earliest Moment = 946681200  // 2000-01-01T00:00:00+01:00
	latest   Moment = 4102441199 // 2099-12-31T23:59:59+01:00
)

var berlin = func() *time.Location {
	zone, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		panic(err)
	}
	return zone
}()

// ReadMoment reads a time with an offset and no fraction of a second.
func ReadMoment(text string) (Moment, error) {
	return readTime(text, func(read time.Time) bool {
		moment := Moment(read.Unix())
		return moment >= earliest && moment <= latest
	})
}

// ReadGoal reads the time to move to. Only its year as it is written counts here: Forward refuses the
// last hours of 2099 that are already 2100 in Berlin.
func ReadGoal(text string) (Moment, error) {
	return readTime(text, func(read time.Time) bool { return read.Year() >= 2000 && read.Year() <= 2099 })
}

func readTime(text string, fits func(time.Time) bool) (Moment, error) {
	read, err := time.Parse(time.RFC3339, text)
	whole := len(text) == len("2027-03-22T08:00:00Z") || len(text) == len("2027-03-22T09:00:00+01:00")
	// A time with Z and four decimals is as long as one with an offset.
	if err != nil || !whole || strings.ContainsAny(text, ".,") || !fits(read) {
		return 0, Refuse(Malformed, "'%s' must be a time like 2027-03-22T09:00:00+01:00, in the years 2000 to 2099", text)
	}
	return Moment(read.Unix()), nil
}

// Time is the moment in Berlin.
func (m Moment) Time() time.Time { return time.Unix(int64(m), 0).In(berlin) }

func (m Moment) String() string { return m.Time().Format(momentForm) }

// MarshalJSON writes it as Berlin shows it.
func (m Moment) MarshalJSON() ([]byte, error) { return json.Marshal(m.String()) }

// UnmarshalJSON reads what MarshalJSON wrote.
func (m *Moment) UnmarshalJSON(text []byte) error {
	var read string
	if err := json.Unmarshal(text, &read); err != nil {
		return err
	}
	moment, err := ReadMoment(read)
	*m = moment
	return err
}

// midnight is the beginning of the moment's day in Berlin, or of one some days later.
func (m Moment) midnight(later int) Moment {
	year, month, date := m.Time().Date()
	return Moment(time.Date(year, month, date+later, 0, 0, 0, 0, berlin).Unix())
}

// Tenths is a number with one decimal, counted in tenths.
type Tenths int64

// ReadTenths reads a JSON number with at most one decimal.
func ReadTenths(text []byte) (Tenths, error) {
	var number float64
	if err := json.Unmarshal(text, &number); err != nil {
		return 0, err
	}
	tenths := math.Round(number * 10)
	if math.Abs(number) > 1e12 || tenths/10 != number {
		return 0, errors.New("more than one decimal")
	}
	return Tenths(tenths), nil
}

func (t Tenths) String() string { return strconv.FormatFloat(float64(t)/10, 'f', -1, 64) }

// MarshalJSON writes 215 as 21.5.
func (t Tenths) MarshalJSON() ([]byte, error) { return []byte(t.String()), nil }

// UnmarshalJSON reads 21.5 as 215.
func (t *Tenths) UnmarshalJSON(text []byte) error {
	read, err := ReadTenths(text)
	*t = read
	return err
}

// divided rounds to the nearest whole number, a half upwards (18).
func divided(sum, count int64) int64 {
	twice := 2*sum + count
	whole := twice / (2 * count)
	if twice%(2*count) < 0 {
		whole--
	}
	return whole
}

// towards moves a value to a goal by a step at most.
func towards(value, goal, up, down Tenths) Tenths {
	if value < goal {
		return min(value+up, goal)
	}
	return max(value-down, goal)
}

func numbered(prefix string, number int) string { return fmt.Sprintf("%s_%d", prefix, number) }
