package rules

import "time"

// Local is a moment as the user sees it: local time with its offset.
type Local string

// ShownAlarm is an alarm or a reminder as a reply gives it.
type ShownAlarm struct {
	ID       string  `json:"id"`
	Kind     string  `json:"kind"`
	Label    string  `json:"label"`
	Notes    string  `json:"notes"`
	Time     string  `json:"time"`
	Date     string  `json:"date"`
	Repeat   *Repeat `json:"repeat"`
	On       bool    `json:"on"`
	Skipped  *Local  `json:"skipped"`
	NextRing *Local  `json:"next_ring"`
}

// ShownTimer is a timer as a reply gives it.
type ShownTimer struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Seconds     int    `json:"seconds"`
	State       string `json:"state"`
	SecondsLeft int    `json:"seconds_left"`
	EndsAt      *Local `json:"ends_at"`
}

// ShownRing is a ring as a reply or a webhook gives it.
type ShownRing struct {
	ID       *string `json:"id"`
	SourceID string  `json:"source_id"`
	Kind     string  `json:"kind"`
	Label    string  `json:"label"`
	Notes    string  `json:"notes"`
	Due      *Local  `json:"due"`
	State    string  `json:"state"`
	Snoozes  int     `json:"snoozes"`
	RangAt   *Local  `json:"rang_at"`
	AgainAt  *Local  `json:"again_at"`
	EndedAt  *Local  `json:"ended_at"`
}

// ShowNow is the app's own time.
func (b *Book) ShowNow() *Local { return b.local(&b.Now) }

// ShowAlarm works out when an alarm rings next.
func (b *Book) ShowAlarm(alarm Alarm) ShownAlarm {
	shown := ShownAlarm{
		ID: alarm.ID, Kind: alarm.Kind, Label: alarm.Label, Notes: alarm.Notes,
		Time: alarm.Time, Date: alarm.Date, Repeat: alarm.Repeat, On: alarm.On,
	}
	if !alarm.On {
		return shown
	}
	day, due, ahead := b.next(alarm)
	if alarm.Skipped != nil {
		skipped := b.dueOn(alarm, *alarm.Skipped)
		shown.Skipped = b.local(&skipped)
		if day == *alarm.Skipped {
			_, due, ahead = b.after(alarm, &day)
		}
	}
	if ahead {
		shown.NextRing = b.local(&due)
	}
	return shown
}

// ShowTimer works out the time a timer has left.
func (b *Book) ShowTimer(timer Timer) ShownTimer {
	shown := ShownTimer{
		ID: timer.ID, Label: timer.Label, Seconds: timer.Seconds, State: timer.State,
		EndsAt: b.local(timer.EndsAt),
	}
	switch timer.State {
	case Running:
		shown.SecondsLeft = int(timer.EndsAt.Sub(b.Now) / time.Second)
	case Paused:
		shown.SecondsLeft = *timer.SecondsLeft
	}
	return shown
}

// ShowRing gives a waiting ring no id.
func (b *Book) ShowRing(ring Ring) ShownRing {
	shown := ShownRing{
		SourceID: ring.SourceID, Kind: ring.Kind, Label: ring.Label, Notes: ring.Notes,
		Due: b.local(&ring.Due), State: ring.State, Snoozes: ring.Snoozes,
		RangAt: b.local(ring.RangAt), AgainAt: b.local(ring.AgainAt), EndedAt: b.local(ring.EndedAt),
	}
	if ring.State != Waiting {
		shown.ID = &ring.ID
	}
	return shown
}

func (b *Book) local(at *time.Time) *Local {
	if at == nil {
		return nil
	}
	text := Local(at.In(b.where()).Format("2006-01-02T15:04:05-07:00"))
	return &text
}
