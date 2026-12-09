// Package rules holds every rule of the app, apart from how it is called and where it is kept.
package rules

import (
	"time"
	// The zones travel inside the program, so that a small image needs no files for them.
	_ "time/tzdata"
)

const localTime = "2006-01-02T15:04:05"

// lastYear is the last one for the clock and the flights, so that every day and time worked out from
// them still has a year of four digits.
const lastYear = 9998

// Day is a day of the calendar, like 2027-04-07. Days compare in order as texts.
type Day string

// ParseDay refuses anything that is not a real day written in full.
func ParseDay(text, field string) (Day, error) {
	if _, err := time.Parse(time.DateOnly, text); err != nil {
		return "", Refuse("bad_day", "%s: '%s' is not a day; give one like 2027-04-07", field, text)
	}
	return Day(text), nil
}

func (d Day) midnight() time.Time {
	at, err := time.Parse(time.DateOnly, string(d))
	if err != nil {
		panic(err)
	}
	return at
}

// number counts the days since 1970-01-01.
func (d Day) number() int { return int(d.midnight().Unix() / 86400) }

func (d Day) plus(days int) Day { return dayOf(d.midnight().AddDate(0, 0, days)) }

func (d Day) weekday() string { return weekdays[d.midnight().Weekday()] }

var weekdays = [7]string{"sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"}

// dayOf is the day at that moment, in the moment's own zone.
func dayOf(at time.Time) Day { return Day(at.Format(time.DateOnly)) }

// moment is the time in UTC when clocks in the zone show this. Of two such times it is the first;
// for a time the clocks skip there is none.
func moment(local string, zone *time.Location) (time.Time, error) {
	wall, err := time.Parse(localTime, local)
	if err != nil {
		return time.Time{}, Refuse("malformed", "'%s' is not a time like 2027-04-07T09:40:00", local)
	}
	// The larger offset gives the earlier moment, so it is tried first.
	before, after := offset(wall.Add(-24*time.Hour), zone), offset(wall.Add(24*time.Hour), zone)
	for _, shift := range []time.Duration{max(before, after), min(before, after)} {
		if at := wall.Add(-shift); offset(at, zone) == shift {
			return at, nil
		}
	}
	return time.Time{}, Refuse("malformed", "'%s' is skipped by the clocks in %s", local, zone)
}

// zoneNamed finds a time zone. Local is none: it is whatever the machine has.
func zoneNamed(name string) (*time.Location, error) {
	if name == "Local" {
		return nil, Refuse("malformed", "there is no time zone '%s'", name)
	}
	return time.LoadLocation(name)
}

func offset(at time.Time, zone *time.Location) time.Duration {
	_, seconds := at.In(zone).Zone()
	return time.Duration(seconds) * time.Second
}
