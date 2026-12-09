package rules

import (
	"testing"
	"time"
)

func zoned(t testing.TB, name string) *time.Location {
	zone, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return zone
}

func TestMoment(t *testing.T) {
	for _, one := range []struct{ zone, local, utc string }{
		{"Europe/Berlin", "2027-03-28T01:59:59", "2027-03-28T00:59:59Z"},
		{"Europe/Berlin", "2027-03-28T02:00:00", ""},
		{"Europe/Berlin", "2027-03-28T02:59:59", ""},
		{"Europe/Berlin", "2027-03-28T03:00:00", "2027-03-28T01:00:00Z"},
		{"Europe/Berlin", "2027-10-31T01:59:59", "2027-10-30T23:59:59Z"},
		{"Europe/Berlin", "2027-10-31T02:30:00", "2027-10-31T00:30:00Z"},
		{"Europe/Berlin", "2027-10-31T03:00:00", "2027-10-31T02:00:00Z"},
		{"America/New_York", "2027-03-14T02:30:00", ""},
		{"America/New_York", "2027-03-20T09:00:00", "2027-03-20T13:00:00Z"},
		{"America/New_York", "2027-11-07T01:30:00", "2027-11-07T05:30:00Z"},
		{"Europe/Lisbon", "2027-04-05T18:00:00", "2027-04-05T17:00:00Z"},
		{"Asia/Kolkata", "2027-03-28T02:30:00", "2027-03-27T21:00:00Z"},
		{"Europe/Berlin", "2027-03-28 03:00", ""},
	} {
		at, err := moment(one.local, zoned(t, one.zone))
		found := ""
		if err == nil {
			found = at.Format(time.RFC3339)
		}
		if found != one.utc {
			t.Errorf("%s in %s is '%s', not '%s'", one.local, one.zone, found, one.utc)
		}
	}
}

func TestDays(t *testing.T) {
	if day := Day("2027-02-28"); day.plus(1) != "2027-03-01" || day.plus(-59) != "2026-12-31" || day.weekday() != "sunday" {
		t.Error("days are counted wrongly")
	}
	if Day("1970-01-01").number() != 0 || Day("2027-04-07").number() != 20915 {
		t.Error("days since 1970 are counted wrongly")
	}
	for _, text := range []string{"2027-02-29", "2027-2-3", "2027-04-07T00:00:00", "", "tomorrow"} {
		if _, err := ParseDay(text, "day"); err == nil {
			t.Errorf("'%s' was taken for a day", text)
		}
	}
}
