package rules

import (
	"slices"
	"time"
)

// The states of a ring.
const (
	Waiting   = "waiting"
	Ringing   = "ringing"
	Snoozed   = "snoozed"
	Dismissed = "dismissed"
	Missed    = "missed"
)

const (
	// mostSnoozes is how often one ring can be snoozed (21).
	mostSnoozes = 3
	// PageSize is how many rings come at once.
	PageSize = 50
	widest   = 92 * oneDay
)

// ringsFor is how long each kind rings before it is missed (20).
var ringsFor = map[string]time.Duration{
	"alarm": 10 * time.Minute, "timer": 10 * time.Minute, "reminder": time.Hour,
}

// Ring is one time that something went off. A waiting one is worked out, never kept, and has no id.
type Ring struct {
	ID       string     `json:"id"`
	SourceID string     `json:"source_id"`
	Kind     string     `json:"kind"`
	Label    string     `json:"label"`
	Notes    string     `json:"notes"`
	Due      time.Time  `json:"due"`
	State    string     `json:"state"`
	Snoozes  int        `json:"snoozes"`
	RangAt   *time.Time `json:"rang_at"`
	AgainAt  *time.Time `json:"again_at"`
	EndedAt  *time.Time `json:"ended_at"`
}

// RingSearch is what FindRings looks for; an empty text leaves none out, and From and To are both
// given or both nil.
type RingSearch struct {
	From, To        *time.Time
	State, SourceID string
	Page            int
}

// FindRings lists one page of rings, kept and waiting, and whether more follow (30 to 32).
func (b *Book) FindRings(search RingSearch) ([]Ring, bool, error) {
	from, to := b.Now.Add(-oneDay), b.Now.Add(oneDay)
	if search.From != nil && search.To != nil {
		from, to = *search.From, *search.To
	}
	if !to.After(from) {
		return nil, false, Refuse(BadRange, "to must be later than from")
	}
	if to.Sub(from) > widest {
		return nil, false, Refuse(BadRange, "from and to are 92 days apart at most")
	}
	var listed []Ring
	for _, one := range append(slices.Clone(b.Rings), b.waiting(from, to)...) {
		if !one.Due.Before(from) && one.Due.Before(to) &&
			(search.State == "" || one.State == search.State) &&
			(search.SourceID == "" || one.SourceID == search.SourceID) {
			listed = append(listed, one)
		}
	}
	slices.SortStableFunc(listed, func(one, other Ring) int { return one.Due.Compare(other.Due) })
	pages := slices.Collect(slices.Chunk(listed, PageSize))
	if search.Page > len(pages) {
		return nil, false, nil
	}
	return pages[search.Page-1], search.Page < len(pages), nil
}

// waiting is every ring still to come in a range, by alarm and then by timer.
func (b *Book) waiting(from, to time.Time) []Ring {
	var ahead []Ring
	later := *b
	if from.After(b.Now) {
		later.Now = from.Add(-time.Second)
	}
	for _, alarm := range b.Alarms {
		if !alarm.On {
			continue
		}
		day, due, ok := later.next(alarm)
		for ok && due.Before(to) {
			if alarm.Skipped == nil || *alarm.Skipped != day {
				ahead = append(ahead, Ring{
					SourceID: alarm.ID, Kind: alarm.Kind, Label: alarm.Label, Notes: alarm.Notes,
					Due: due, State: Waiting,
				})
			}
			day, due, ok = later.after(alarm, &day)
		}
	}
	for _, timer := range b.FindTimers(Running) {
		ahead = append(ahead, Ring{
			SourceID: timer.ID, Kind: "timer", Label: timer.Label, Due: *timer.EndsAt, State: Waiting,
		})
	}
	return ahead
}

// Snooze silences one ring for some minutes from now (21).
func (b *Book) Snooze(id string, minutes int) (Ring, error) {
	ring, err := b.open(id)
	if err != nil {
		return Ring{}, err
	}
	if ring.Snoozes == mostSnoozes {
		return Ring{}, Refuse(SnoozeLimit, "this ring was already snoozed %d times, which is the most; "+
			"dismiss it, or start a timer", mostSnoozes)
	}
	again := b.Now.Add(time.Duration(minutes) * time.Minute)
	ring.State, ring.AgainAt = Snoozed, &again
	ring.Snoozes++
	return *ring, nil
}

// Dismiss ends one ring (22).
func (b *Book) Dismiss(id string) (Ring, error) {
	ring, err := b.open(id)
	if err != nil {
		return Ring{}, err
	}
	ring.end(Dismissed, b.Now)
	return *ring, nil
}

func (b *Book) open(id string) (*Ring, error) {
	at := slices.IndexFunc(b.Rings, func(one Ring) bool { return one.ID == id })
	if at < 0 {
		return nil, Refuse(NotFound, "there is no ring '%s'; see GET /rings", id)
	}
	if ring := &b.Rings[at]; ring.isOpen() {
		return ring, nil
	}
	return nil, Refuse(NotRinging, "this ring is already %s; only one that is ringing or snoozed "+
		"can be snoozed or dismissed", b.Rings[at].State)
}

func (r *Ring) isOpen() bool { return r.State == Ringing || r.State == Snoozed }

func (r *Ring) end(state string, at time.Time) {
	r.State, r.AgainAt, r.EndedAt = state, nil, &at
}

// dismissAll ends the open rings of an alarm or a timer (15, 28).
func (b *Book) dismissAll(source string) {
	for at := range b.Rings {
		if ring := &b.Rings[at]; ring.SourceID == source && ring.isOpen() {
			ring.end(Dismissed, b.Now)
		}
	}
}

func (b *Book) newRing(source, kind, label, notes string, due time.Time) Ring {
	return Ring{ID: b.number("rg"), SourceID: source, Kind: kind, Label: label, Notes: notes, Due: due}
}

// LatestRing finds the ring of an alarm or a timer that went off last.
func (b *Book) LatestRing(source string) (string, error) {
	for _, ring := range slices.Backward(b.Rings) {
		if ring.SourceID == source {
			return ring.ID, nil
		}
	}
	return "", Refuse(NotFound, "'%s' has not rung yet", source)
}
