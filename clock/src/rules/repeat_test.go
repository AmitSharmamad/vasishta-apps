package rules

import (
	"slices"
	"testing"
	"time"

	"pgregory.net/rapid"
)

func days(t *testing.T, repeat *Repeat, date string, most int) []string {
	t.Helper()
	first, _ := readDay(date)
	if repeat != nil {
		checked, err := repeat.checked(first)
		if err != nil {
			t.Fatal(err)
		}
		repeat = checked
	}
	var found []string
	for from := firstDay; len(found) < most; {
		day, ok := repeat.on(first, from)
		if !ok {
			break
		}
		found = append(found, day.Format(dayForm))
		from = day.Add(oneDay)
	}
	return found
}

func TestTheDaysOfEachRepeat(t *testing.T) {
	until := "2027-04-05"
	for name, one := range map[string]struct {
		repeat *Repeat
		date   string
		want   []string
	}{
		"once":            {nil, "2027-03-31", []string{"2027-03-31"}},
		"every third day": {&Repeat{Every: "day", Interval: 3, Until: &until}, "2027-03-30", []string{"2027-03-30", "2027-04-02", "2027-04-05"}},
		"own weekday":     {&Repeat{Every: "week", Interval: 1, Until: &until}, "2027-03-24", []string{"2027-03-24", "2027-03-31"}},
		"second weeks from a Wednesday": {
			&Repeat{Every: "week", Interval: 2, Weekdays: []string{"wednesday", "monday"}}, "2027-03-24",
			[]string{"2027-03-24", "2027-04-05", "2027-04-07", "2027-04-19"},
		},
		"the 31st":    {&Repeat{Every: "month", Interval: 1}, "2027-01-31", []string{"2027-01-31", "2027-03-31", "2027-05-31", "2027-07-31"}},
		"29 February": {&Repeat{Every: "month", Interval: 12}, "2028-02-29", []string{"2028-02-29", "2032-02-29"}},
		"end of time": {&Repeat{Every: "day", Interval: 1}, "2099-12-30", []string{"2099-12-30", "2099-12-31"}},
	} {
		most := len(one.want)
		if one.repeat == nil || one.repeat.Until != nil || name == "end of time" {
			most++
		}
		if got := days(t, one.repeat, one.date, most); !slices.Equal(got, one.want) {
			t.Errorf("%s: %v, not %v", name, got, one.want)
		}
	}
}

// Searching from any day gives what stepping through the days one by one gives.
func TestARepeatFoundFromAnyDayIsTheSame(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		date := firstDay.AddDate(27, 0, rapid.IntRange(0, 800).Draw(t, "date"))
		repeat := &Repeat{
			Every:    rapid.SampledFrom([]string{"day", "week", "month"}).Draw(t, "every"),
			Interval: rapid.IntRange(1, 90).Draw(t, "interval"),
		}
		if repeat.Every == "week" {
			repeat.Weekdays = append(rapid.SliceOf(rapid.SampledFrom(Weekdays)).Draw(t, "weekdays"), Weekdays[sinceMonday(date)])
		}
		repeat, err := repeat.checked(date)
		if err != nil {
			t.Fatal(err)
		}
		from := date.AddDate(0, 0, rapid.IntRange(-50, 3000).Draw(t, "from"))
		got, ok := repeat.on(date, from)
		for day := from; !day.After(lastDay); day = day.Add(oneDay) {
			if plain(repeat, date, day) {
				if !ok || !got.Equal(day) {
					t.Fatalf("from %s: %s, not %s", from, got, day)
				}
				return
			}
		}
		if ok {
			t.Fatalf("from %s: %s, not nothing", from, got)
		}
	})
}

func plain(r *Repeat, date, day time.Time) bool {
	if day.Before(date) {
		return false
	}
	switch r.Every {
	case "day":
		return int(day.Sub(date).Hours())/24%r.Interval == 0
	case "week":
		mondays := day.AddDate(0, 0, -sinceMonday(day)).Sub(date.AddDate(0, 0, -sinceMonday(date)))
		return int(mondays.Hours())/(24*7)%r.Interval == 0 && slices.Contains(r.Weekdays, Weekdays[sinceMonday(day)])
	default:
		months := (day.Year()-date.Year())*12 + int(day.Month()) - int(date.Month())
		return months%r.Interval == 0 && day.Day() == date.Day()
	}
}
