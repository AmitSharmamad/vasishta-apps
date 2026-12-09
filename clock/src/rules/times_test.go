package rules

import (
	"testing"
	"time"

	"pgregory.net/rapid"
)

func wall(t *testing.T, text string) time.Time {
	t.Helper()
	read, err := time.Parse("2006-01-02T15:04", text)
	if err != nil {
		t.Fatal(err)
	}
	return read
}

func TestLocalTimesAroundTheClockChanges(t *testing.T) {
	for _, one := range []struct{ zone, local, utc string }{
		{"Europe/Berlin", "2027-03-28T01:59", "2027-03-28T00:59"},
		{"Europe/Berlin", "2027-03-28T02:00", "2027-03-28T01:00"},
		{"Europe/Berlin", "2027-03-28T02:30", "2027-03-28T01:30"},
		{"Europe/Berlin", "2027-03-28T03:00", "2027-03-28T01:00"},
		{"Europe/Berlin", "2027-10-31T01:59", "2027-10-30T23:59"},
		{"Europe/Berlin", "2027-10-31T02:30", "2027-10-31T00:30"},
		{"Europe/Berlin", "2027-10-31T03:00", "2027-10-31T02:00"},
		{"America/New_York", "2027-03-14T02:30", "2027-03-14T07:30"},
		{"America/New_York", "2027-11-07T01:30", "2027-11-07T05:30"},
		{"Australia/Lord_Howe", "2027-10-03T02:10", "2027-10-02T15:40"},
		{"Asia/Kolkata", "2027-03-28T02:30", "2027-03-27T21:00"},
	} {
		where, err := Zone(one.zone)
		if err != nil {
			t.Fatal(err)
		}
		if got := Moment(wall(t, one.local), where); !got.Equal(wall(t, one.utc)) {
			t.Errorf("%s in %s is %s, not %s", one.local, one.zone, got, one.utc)
		}
	}
}

// The slow way: the first minute of the days around it at which the wall shows the local time.
func TestAMomentIsTheFirstThatShowsItsLocalTime(t *testing.T) {
	zones := []string{
		"Europe/Berlin", "America/New_York", "Australia/Lord_Howe", "Africa/Casablanca",
		"Pacific/Auckland", "Pacific/Pago_Pago", "Pacific/Kiritimati", "America/Santiago",
	}
	rapid.Check(t, func(t *rapid.T) {
		where, _ := Zone(rapid.SampledFrom(zones).Draw(t, "zone"))
		minutes := rapid.IntRange(0, 4*366*24*60).Draw(t, "minutes")
		local := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(minutes) * time.Minute)
		got := Moment(local, where)
		for at := local.Add(-15 * time.Hour); at.Before(local.Add(15 * time.Hour)); at = at.Add(time.Minute) {
			if reads(at, where).Equal(local) {
				if !got.Equal(at) {
					t.Fatalf("%s is %s, not %s", local, got, at)
				}
				return
			}
		}
		if later := reads(got, where).Sub(local); later != 30*time.Minute && later != time.Hour {
			t.Fatalf("%s is skipped and moved by %s", local, later)
		}
	})
}

func TestOnlyWholeTimesAndDaysAreRead(t *testing.T) {
	for _, text := range []string{"7:00", "24:00", "07:60", "07:00:00", "", "07:00 ", "+7:00"} {
		if _, ok := readTime(text); ok {
			t.Errorf("'%s' was read as a time", text)
		}
	}
	for _, text := range []string{"2027-2-3", "2027-02-29", "1999-12-31", "2100-01-01", "", "2027-02-03T00:00"} {
		if _, ok := readDay(text); ok {
			t.Errorf("'%s' was read as a day", text)
		}
	}
}

func TestOnlyExactZoneNamesAreRead(t *testing.T) {
	for _, name := range []string{"", ".", "Local", "Europe", "europe/berlin", "Europe/Berlin ", "../Europe/Berlin", "+01:00", "CEST"} {
		if _, err := Zone(name); err == nil {
			t.Errorf("'%s' was read as a time zone", name)
		}
	}
	for _, name := range []string{"UTC", "Europe/Berlin", "America/Argentina/Buenos_Aires"} {
		if _, err := Zone(name); err != nil {
			t.Error(err)
		}
	}
}
