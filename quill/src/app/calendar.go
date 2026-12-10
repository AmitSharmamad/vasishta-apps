package app

import "time"

// The session, in seconds after midnight in Berlin: 09:00:00 to 17:29:59.
const (
	opens  = 9 * 3600
	closes = 17*3600 + 29*60 + 59
)

// easter is Easter Sunday of a year, by the Gregorian computus.
func easter(year int) time.Time {
	a, b, c := year%19, year/100, year%100
	d, e := b/4, b%4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i, k := c/4, c%4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	month := (h + l - 7*m + 114) / 31
	return time.Date(year, time.Month(month), (h+l-7*m+114)%31+1, 0, 0, 0, 0, berlin)
}

// tradingDay says whether the market opens on the day of t.
func tradingDay(t time.Time) bool {
	t = t.In(berlin)
	if t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
		return false
	}
	y, m, d := t.Date()
	e := easter(y)
	for _, shut := range []time.Time{e.AddDate(0, 0, -2), e.AddDate(0, 0, 1)} {
		if sy, sm, sd := shut.Date(); sy == y && sm == m && sd == d {
			return false
		}
	}
	switch {
	case m == time.May && d == 1, m == time.December && (d == 24 || d == 25 || d == 26 || d == 31):
		return false
	}
	return true
}

// midnight is the start of the day of a moment in Berlin.
func midnight(s Moment) time.Time {
	y, m, d := s.Time().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, berlin)
}

// at is a time of day, in seconds after midnight, on the day of t. Clocks change at night, so
// counting from midnight by the wall clock is right for every time of the session.
func at(t time.Time, seconds int) Moment {
	y, m, d := t.Date()
	return Moment(time.Date(y, m, d, seconds/3600, seconds/60%60, seconds%60, 0, berlin).Unix())
}

// open says whether the market trades in this second.
func open(s Moment) bool {
	day := midnight(s)
	return tradingDay(day) && s >= at(day, opens) && s <= at(day, closes)
}

// nextOpen is the first second the market trades at or after s.
func nextOpen(s Moment) Moment {
	if open(s) {
		return s
	}
	day := midnight(s)
	if tradingDay(day) && s < at(day, opens) {
		return at(day, opens)
	}
	for {
		day = day.AddDate(0, 0, 1)
		if tradingDay(day) {
			return at(day, opens)
		}
	}
}

// closeOf is the last second of the session that s is in, or of the next one.
func closeOf(s Moment) Moment { return at(midnight(nextOpen(s)), closes) }

// previousDays are the n trading days before the day of s, oldest first.
func previousDays(s Moment, n int) []time.Time {
	var days []time.Time
	day := midnight(s)
	for len(days) < n {
		day = day.AddDate(0, 0, -1)
		if tradingDay(day) {
			days = append([]time.Time{day}, days...)
		}
	}
	return days
}

// dayBack is one trading day before s: the same time of day in Berlin, on the trading day before
// the day of s. So a client that comes back on Monday morning still gets Friday from that time on.
func dayBack(s Moment) Moment {
	t := s.Time()
	return at(previousDays(s, 1)[0], t.Hour()*3600+t.Minute()*60+t.Second())
}
