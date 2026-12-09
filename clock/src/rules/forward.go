package rules

import (
	"slices"
	"time"
)

// due is everything that falls due next, all at the same second, in order. Each act gives back
// the ring that goes off, or nil when nothing does.
type due struct {
	at   time.Time
	acts []func() *Ring
}

func (d *due) offer(at time.Time, act func() *Ring) {
	if len(d.acts) == 0 || at.Before(d.at) {
		*d = due{at: at}
	}
	if at.Equal(d.at) {
		d.acts = append(d.acts, act)
	}
}

// Forward moves the app's time. Everything due until then happens in order, each at its own
// moment, and the rings that went off come back as they were at that moment.
func (b *Book) Forward(to time.Time) ([]Ring, error) {
	if to.Before(b.Now) {
		return nil, Refuse(BadTime, "the time only moves forward; it is now %s", b.Now.Format(time.RFC3339))
	}
	if to.After(lastMoment) || to.Nanosecond() != 0 {
		return nil, Refuse(BadTime, "give a time in whole seconds, %s at the latest", lastMoment.Format(time.RFC3339))
	}
	var rang []Ring
	var open []int
	for at := range b.Rings {
		if b.Rings[at].isOpen() {
			open = append(open, at)
		}
	}
	for {
		next := b.due(open)
		if len(next.acts) == 0 || next.at.After(to) {
			b.Now = to.UTC()
			return rang, nil
		}
		b.Now = next.at
		kept := len(b.Rings)
		for _, act := range next.acts {
			if ring := act(); ring != nil {
				rang = append(rang, *ring)
			}
		}
		for at := kept; at < len(b.Rings); at++ {
			open = append(open, at)
		}
		open = slices.DeleteFunc(open, func(at int) bool { return !b.Rings[at].isOpen() })
	}
}

// due finds it: open rings go first, then alarms, then timers, each by number (19).
func (b *Book) due(open []int) due {
	var next due
	for _, at := range open {
		ring := b.Rings[at]
		if ring.State == Snoozed {
			next.offer(*ring.AgainAt, func() *Ring { return b.Rings[at].start(b.Now) })
			continue
		}
		next.offer(ring.RangAt.Add(ringsFor[ring.Kind]), func() *Ring {
			b.Rings[at].end(Missed, b.Now)
			return nil
		})
	}
	for at, alarm := range b.Alarms {
		if !alarm.On {
			continue
		}
		if day, moment, ahead := b.next(alarm); ahead {
			next.offer(moment, func() *Ring { return b.ringAlarm(at, day) })
		}
	}
	for at, timer := range b.Timers {
		if timer.State == Running {
			next.offer(*timer.EndsAt, func() *Ring { return b.ringTimer(at) })
		}
	}
	return next
}

// ringAlarm lets a day ring, unless it is the one to be skipped.
func (b *Book) ringAlarm(at int, day string) *Ring {
	alarm := b.Alarms[at]
	b.useUp(at, day)
	if alarm.Skipped != nil && *alarm.Skipped == day {
		return nil
	}
	return b.goOff(b.newRing(alarm.ID, alarm.Kind, alarm.Label, alarm.Notes, b.Now))
}

func (b *Book) ringTimer(at int) *Ring {
	timer := &b.Timers[at]
	timer.State, timer.EndsAt = Done, nil
	return b.goOff(b.newRing(timer.ID, "timer", timer.Label, "", b.Now))
}

func (b *Book) goOff(ring Ring) *Ring {
	b.Rings = append(b.Rings, ring)
	return b.Rings[len(b.Rings)-1].start(b.Now)
}

func (r *Ring) start(at time.Time) *Ring {
	r.State, r.RangAt, r.AgainAt = Ringing, &at, nil
	return r
}
