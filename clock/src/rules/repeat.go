package rules

import (
	"slices"
	"time"
)

// Weekdays in the order they are kept.
var Weekdays = []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}

// Repeat is how an alarm repeats. Weekdays is null unless it repeats by the week.
type Repeat struct {
	Every    string   `json:"every"`
	Interval int      `json:"interval"`
	Weekdays []string `json:"weekdays"`
	Until    *string  `json:"until"`
}

// checked is the repeat in the one form it is kept in, or the refusal (2, 3).
func (r Repeat) checked(date time.Time) (*Repeat, error) {
	own := Weekdays[sinceMonday(date)]
	if r.Every != "week" && r.Weekdays != nil {
		return nil, Refuse(BadRepeat, "weekdays go only with every 'week'")
	}
	if r.Every == "week" {
		named := r.Weekdays
		if named == nil {
			named = []string{own}
		}
		if !slices.Contains(named, own) {
			return nil, Refuse(BadRepeat,
				"date is a %s, which repeat.weekdays must include; give repeat with that day in weekdays, "+
					"or another date", own)
		}
		r.Weekdays = nil
		for _, day := range Weekdays {
			if slices.Contains(named, day) {
				r.Weekdays = append(r.Weekdays, day)
			}
		}
	}
	if r.Until != nil {
		until, ok := readDay(*r.Until)
		if !ok {
			return nil, Refuse(BadRepeat,
				"until must be a day like 2027-06-30, 2099-12-31 at the latest, not '%s'", *r.Until)
		}
		if until.Before(date) {
			return nil, Refuse(BadRepeat, "until is before date; give a later day or null for no end")
		}
	}
	return &r, nil
}

// on finds the first day that rings, from a day on. A nil repeat rings on date alone (1).
func (r *Repeat) on(date, from time.Time) (time.Time, bool) {
	if from.Before(date) {
		from = date
	}
	end := lastDay
	day := date
	if r == nil {
		end = date
	} else {
		if r.Until != nil {
			end, _ = readDay(*r.Until)
		}
		switch r.Every {
		case "day":
			day = r.daily(date, from)
		case "week":
			day = r.weekly(date, from, end)
		case "month":
			day = r.monthly(date, from, end)
		}
	}
	return day, !day.Before(from) && !day.After(end)
}

func (r *Repeat) daily(date, from time.Time) time.Time {
	step := time.Duration(r.Interval) * oneDay
	return date.Add((from.Sub(date) + step - oneDay) / step * step)
}

func (r *Repeat) weekly(date, from, end time.Time) time.Time {
	monday := date.AddDate(0, 0, -sinceMonday(date))
	for day := from; ; day = day.Add(oneDay) {
		week := int(day.Sub(monday) / (7 * oneDay))
		rings := week%r.Interval == 0 && slices.Contains(r.Weekdays, Weekdays[sinceMonday(day)])
		if rings || day.After(end) {
			return day
		}
	}
}

func (r *Repeat) monthly(date, from, end time.Time) time.Time {
	for months := 0; ; months += r.Interval {
		first := time.Date(date.Year(), date.Month()+time.Month(months), 1, 0, 0, 0, 0, time.UTC)
		day := first.AddDate(0, 0, date.Day()-1)
		if (day.Month() == first.Month() && !day.Before(from)) || first.After(end) {
			return day
		}
	}
}

func sinceMonday(day time.Time) int {
	return (int(day.Weekday()) + 6) % 7
}
