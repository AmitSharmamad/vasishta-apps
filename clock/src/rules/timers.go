package rules

import (
	"slices"
	"time"
)

// The states of a timer.
const (
	Running = "running"
	Paused  = "paused"
	Done    = "done"
)

// Timer rings once, a number of real seconds after it starts. EndsAt is set while it runs, and
// SecondsLeft while it is paused.
type Timer struct {
	ID          string     `json:"id"`
	Label       string     `json:"label"`
	Seconds     int        `json:"seconds"`
	State       string     `json:"state"`
	EndsAt      *time.Time `json:"ends_at"`
	SecondsLeft *int       `json:"seconds_left"`
}

// FindTimers lists timers; an empty state leaves none out.
func (b *Book) FindTimers(state string) []Timer {
	var listed []Timer
	for _, one := range b.Timers {
		if state == "" || one.State == state {
			listed = append(listed, one)
		}
	}
	return listed
}

// AddTimer starts a timer (25).
func (b *Book) AddTimer(label string, seconds int) Timer {
	timer := Timer{ID: b.number("tm"), Label: label, Seconds: seconds}
	b.run(&timer, seconds)
	b.Timers = append(b.Timers, timer)
	return timer
}

// SetTimer pauses a timer or lets it run again (26, 27).
func (b *Book) SetTimer(id, state string) (Timer, error) {
	at, err := b.timerAt(id)
	if err != nil {
		return Timer{}, err
	}
	timer := &b.Timers[at]
	switch {
	case timer.State == Done:
		return Timer{}, Refuse(TimerDone, "this timer has already gone off; start a new one")
	case timer.State == Running && state == Paused:
		left := int(timer.EndsAt.Sub(b.Now) / time.Second)
		timer.State, timer.EndsAt, timer.SecondsLeft = Paused, nil, &left
	case timer.State == Paused && state == Running:
		b.run(timer, *timer.SecondsLeft)
	}
	return *timer, nil
}

// DeleteTimer takes a timer away and ends its open ring (28).
func (b *Book) DeleteTimer(id string) error {
	at, err := b.timerAt(id)
	if err != nil {
		return err
	}
	b.dismissAll(id)
	b.Timers = slices.Delete(b.Timers, at, at+1)
	return nil
}

func (b *Book) run(timer *Timer, seconds int) {
	ends := b.Now.Add(time.Duration(seconds) * time.Second)
	timer.State, timer.EndsAt, timer.SecondsLeft = Running, &ends, nil
}

func (b *Book) timerAt(id string) (int, error) {
	at := slices.IndexFunc(b.Timers, func(one Timer) bool { return one.ID == id })
	if at < 0 {
		return 0, Refuse(NotFound, "there is no timer '%s'; see GET /timers", id)
	}
	return at, nil
}
