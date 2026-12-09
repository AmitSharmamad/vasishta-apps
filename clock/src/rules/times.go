package rules

import (
	"archive/zip"
	_ "embed" // For the time zones below.
	"io/fs"
	"strings"
	"sync"
	"time"
)

const (
	dayForm  = "2006-01-02"
	timeForm = "15:04"
	oneDay   = 24 * time.Hour
)

var (
	firstDay = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	lastDay  = time.Date(2099, 12, 31, 0, 0, 0, 0, time.UTC)
	// lastMoment is as far as the app's time goes.
	lastMoment = lastDay.Add(oneDay - time.Second)
)

// packed is lib/time/zoneinfo.zip of Go 1.23.2. The app never uses the machine's own time zones,
// so that the same actions give the same data everywhere.
//
//go:embed zoneinfo.zip
var packed string

// zones holds those already read, since reading one is slow.
var zones sync.Map

// Zone finds a named time zone.
func Zone(name string) (*time.Location, error) {
	if known, ok := zones.Load(name); ok {
		return known.(*time.Location), nil
	}
	files, err := zip.NewReader(strings.NewReader(packed), int64(len(packed)))
	if err != nil {
		return nil, err
	}
	var where *time.Location
	rules, err := fs.ReadFile(files, name)
	if err == nil {
		where, err = time.LoadLocationFromTZData(name, rules)
	}
	if err != nil {
		return nil, Refuse(BadTime, "'%s' is not a time zone; give a name like Europe/Berlin", name)
	}
	zones.Store(name, where)
	return where, nil
}

// readDay reads a day as midnight UTC, which stands for the day alone.
func readDay(text string) (time.Time, bool) {
	day, err := time.Parse(dayForm, text)
	return day, err == nil && !day.Before(firstDay) && !day.After(lastDay)
}

// readTime reads a time of day as the time since midnight.
func readTime(text string) (time.Duration, bool) {
	read, err := time.Parse(timeForm, text)
	since := time.Duration(read.Hour())*time.Hour + time.Duration(read.Minute())*time.Minute
	return since, err == nil && read.Format(timeForm) == text
}

// Moment is a local time, written as if it were UTC, as the real moment in a zone. A time that
// happens twice is the first of the two; one that is skipped moves on by the size of the skip.
func Moment(wall time.Time, where *time.Location) time.Time {
	first := wall.Add(-offset(wall.Add(-oneDay), where))
	if reads(first, where).Equal(wall) {
		return first
	}
	second := wall.Add(-offset(first, where))
	if reads(second, where).Equal(wall) {
		return second
	}
	return first
}

// reads is what a clock on the wall shows at a moment, written as if it were UTC.
func reads(at time.Time, where *time.Location) time.Time {
	return at.UTC().Add(offset(at, where))
}

func offset(at time.Time, where *time.Location) time.Duration {
	_, seconds := at.In(where).Zone()
	return time.Duration(seconds) * time.Second
}
