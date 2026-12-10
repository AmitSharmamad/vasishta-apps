package app

import (
	"testing"
	"time"
)

// Rule 28: a client that comes back gets prices from one trading day back, not from 24 hours back.
func TestDayBack(t *testing.T) {
	for now, want := range map[string]string{
		"2027-03-23T10:00:00+01:00": "2027-03-22T10:00:00+01:00", // the day before
		"2027-03-22T10:00:00+01:00": "2027-03-19T10:00:00+01:00", // over the weekend
		"2027-03-30T10:00:00+02:00": "2027-03-25T10:00:00+01:00", // over Easter and the clock change
		"2027-03-27T12:00:00+01:00": "2027-03-25T12:00:00+01:00", // from a Saturday
	} {
		n, _ := time.Parse(time.RFC3339, now)
		w, _ := time.Parse(time.RFC3339, want)
		if got := dayBack(Moment(n.Unix())); got != Moment(w.Unix()) {
			t.Errorf("%s: %s, not %s", now, got.Time().Format(time.RFC3339), want)
		}
	}
}
