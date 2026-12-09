package rules

import (
	"reflect"
	"slices"
	"time"
)

// Alarm is an alarm or a reminder. Skipped is the day whose ring will be skipped, and LastDay
// the last day that rang, was skipped or was missed (8).
type Alarm struct {
	ID      string  `json:"id"`
	Kind    string  `json:"kind"`
	Label   string  `json:"label"`
	Notes   string  `json:"notes"`
	Time    string  `json:"time"`
	Date    string  `json:"date"`
	Repeat  *Repeat `json:"repeat"`
	On      bool    `json:"on"`
	Skipped *string `json:"skipped"`
	LastDay *string `json:"last_day"`
}

// NewAlarm is what an alarm is made from.
type NewAlarm struct {
	Kind, Label, Notes, Time, Date string
	Repeat                         *Repeat
}

// AlarmChange holds the fields to change; those not given are nil. A Repeat that leads to nil
// makes the alarm ring once.
type AlarmChange struct {
	Label, Notes, Time, Date *string
	Repeat                   **Repeat
	On, SkipNext             *bool
}

// FindAlarms lists alarms and reminders; an empty kind or q, or a nil on, leaves none out (29).
func (b *Book) FindAlarms(kind string, on *bool, q string) []Alarm {
	var listed []Alarm
	for _, one := range b.Alarms {
		if (kind == "" || one.Kind == kind) && (on == nil || one.On == *on) && found(q, one.Label, one.Notes) {
			listed = append(listed, one)
		}
	}
	return listed
}

// AddAlarm creates an alarm or a reminder that is on.
func (b *Book) AddAlarm(given NewAlarm) (Alarm, error) {
	alarm := Alarm{
		Kind: given.Kind, Label: given.Label, Notes: given.Notes,
		Time: given.Time, Date: given.Date, Repeat: given.Repeat, On: true,
	}
	if err := checkSchedule(&alarm); err != nil {
		return Alarm{}, err
	}
	if err := b.checkAhead(alarm); err != nil {
		return Alarm{}, err
	}
	alarm.ID = b.number("al")
	b.Alarms = append(b.Alarms, alarm)
	return alarm, nil
}

// ChangeAlarm changes the fields given, then switches, then skips (10 to 15).
func (b *Book) ChangeAlarm(id string, change AlarmChange) (Alarm, error) {
	at, err := b.alarmAt(id)
	if err != nil {
		return Alarm{}, err
	}
	old := b.Alarms[at]
	alarm := old
	put(&alarm.Label, change.Label)
	put(&alarm.Notes, change.Notes)
	put(&alarm.Time, change.Time)
	put(&alarm.Date, change.Date)
	put(&alarm.Repeat, change.Repeat)
	put(&alarm.On, change.On)
	if err := checkSchedule(&alarm); err != nil {
		return Alarm{}, err
	}
	if !sameSchedule(old, alarm) {
		alarm.Skipped, alarm.LastDay = nil, nil
	}
	if !alarm.On {
		alarm.Skipped = nil
	}
	if err := b.checkAhead(alarm); err != nil {
		return Alarm{}, err
	}
	if change.SkipNext != nil {
		if err := b.skip(&alarm, *change.SkipNext); err != nil {
			return Alarm{}, err
		}
	}
	if change.On != nil && !*change.On {
		b.dismissAll(id)
	}
	b.Alarms[at] = alarm
	return alarm, nil
}

// DeleteAlarm takes an alarm away and ends its open rings.
func (b *Book) DeleteAlarm(id string) error {
	at, err := b.alarmAt(id)
	if err != nil {
		return err
	}
	b.dismissAll(id)
	b.Alarms = slices.Delete(b.Alarms, at, at+1)
	return nil
}

func (b *Book) alarmAt(id string) (int, error) {
	at := slices.IndexFunc(b.Alarms, func(one Alarm) bool { return one.ID == id })
	if at < 0 {
		return 0, Refuse(NotFound, "there is no alarm or reminder '%s'; see GET /alarms", id)
	}
	return at, nil
}

// checkSchedule puts an alarm's schedule in the form it is kept in, or refuses it.
func checkSchedule(alarm *Alarm) error {
	if _, ok := readTime(alarm.Time); !ok {
		return Refuse(BadTime, "time must be a time of day like 06:45, not '%s'", alarm.Time)
	}
	date, ok := readDay(alarm.Date)
	if !ok {
		return Refuse(BadTime, "date must be a day from 2000-01-01 to 2099-12-31, not '%s'", alarm.Date)
	}
	if alarm.Repeat == nil {
		return nil
	}
	repeat, err := alarm.Repeat.checked(date)
	alarm.Repeat = repeat
	return err
}

// checkAhead refuses an alarm that is on with nothing to ring (10).
func (b *Book) checkAhead(alarm Alarm) error {
	if _, _, ahead := b.next(alarm); ahead || !alarm.On {
		return nil
	}
	return Refuse(NothingAhead, "%s at %s leaves nothing ahead to ring; it is now %s in %s. "+
		"Give a later date, time or until", alarm.Date, alarm.Time,
		b.Now.In(b.where()).Format("2006-01-02 15:04:05"), b.TimeZone)
}

func sameSchedule(one, other Alarm) bool {
	return one.Time == other.Time && one.Date == other.Date && reflect.DeepEqual(one.Repeat, other.Repeat)
}

// skip marks the next ring to be skipped, or takes the mark back (12, 13).
func (b *Book) skip(alarm *Alarm, wanted bool) error {
	if !wanted {
		alarm.Skipped = nil
		return nil
	}
	if !alarm.On || alarm.Repeat == nil {
		return Refuse(NothingToSkip, "only a repeating alarm that is on can skip its next ring; "+
			"to stop one that rings once, switch it off")
	}
	if alarm.Skipped == nil {
		day, _, _ := b.next(*alarm)
		alarm.Skipped = &day
	}
	return nil
}

// next is the first day, and its moment, that is not used up and later than now. The day to be
// skipped counts (7, 8).
func (b *Book) next(alarm Alarm) (string, time.Time, bool) {
	return b.after(alarm, alarm.LastDay)
}

// after is the same for the days after one day; nil stands for any day.
func (b *Book) after(alarm Alarm, used *string) (string, time.Time, bool) {
	where := b.where()
	date, _ := readDay(alarm.Date)
	clock, _ := readTime(alarm.Time)
	from := reads(b.Now, where).Truncate(oneDay).Add(-oneDay)
	if used != nil {
		if last, _ := readDay(*used); !last.Before(from) {
			from = last.Add(oneDay)
		}
	}
	for {
		day, ok := alarm.Repeat.on(date, from)
		if !ok {
			return "", time.Time{}, false
		}
		if at := Moment(day.Add(clock), where); at.After(b.Now) {
			return day.Format(dayForm), at, true
		}
		from = day.Add(oneDay)
	}
}

// useUp marks a day as done and switches the alarm off when nothing is left (8, 9).
func (b *Book) useUp(at int, day string) {
	alarm := &b.Alarms[at]
	alarm.LastDay = &day
	if alarm.Skipped != nil && *alarm.Skipped <= day {
		alarm.Skipped = nil
	}
	if _, _, ahead := b.next(*alarm); !ahead {
		alarm.On = false
	}
}

// Move takes the user to another time zone and gives back the rings it jumped over (16 to 18).
func (b *Book) Move(zone string) ([]Ring, error) {
	if _, err := Zone(zone); err != nil {
		return nil, err
	}
	var missed []Ring
	old := *b
	b.TimeZone = zone
	for at, alarm := range b.Alarms {
		if !alarm.On {
			continue
		}
		used := alarm.LastDay
		for {
			day, _, ahead := old.after(alarm, used)
			if !ahead || b.dueOn(alarm, day).After(b.Now) {
				break
			}
			used = &day
			if alarm.Skipped == nil || *alarm.Skipped != day {
				ring := b.newRing(alarm.ID, alarm.Kind, alarm.Label, alarm.Notes, b.dueOn(alarm, day))
				ring.State, ring.EndedAt = Missed, &old.Now
				b.Rings = append(b.Rings, ring)
				missed = append(missed, ring)
			}
		}
		if used != alarm.LastDay {
			b.useUp(at, *used)
		}
	}
	return missed, nil
}

// dueOn is the moment an alarm's time comes on a day.
func (b *Book) dueOn(alarm Alarm, day string) time.Time {
	midnight, _ := readDay(day)
	clock, _ := readTime(alarm.Time)
	return Moment(midnight.Add(clock), b.where())
}

func put[T any](field *T, given *T) {
	if given != nil {
		*field = *given
	}
}
