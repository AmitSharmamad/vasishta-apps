package tests

import (
	"fmt"
	"slices"
	"time"
)

// The history counted once more from the model's readings, rules 16 to 20.

// span is one point, or the whole. With closed, a reading at its end belongs to it.
type span struct {
	from, to int64
	closed   bool
}

func (s span) holds(at int64) bool { return s.from <= at && (at < s.to || s.closed && at == s.to) }

func midnight(at int64) int64 {
	year, month, date := time.Unix(at, 0).In(berlin).Date()
	return time.Date(year, month, date, 0, 0, 0, 0, berlin).Unix()
}

func after(per string, at int64) int64 {
	if per == "hour" {
		return at + hour
	}
	year, month, date := time.Unix(at, 0).In(berlin).Date()
	return time.Date(year, month, date+1, 0, 0, 0, 0, berlin).Unix()
}

// daysBegin is where the meter's days begin.
func (m *model) daysBegin() int64 {
	if len(m.days) == 0 {
		return m.start
	}
	year, month, date := time.Unix(m.start, 0).In(berlin).Date()
	return time.Date(year, month, date-len(m.days), 0, 0, 0, 0, berlin).Unix()
}

func (m *model) badRange(d *device, per string, from, to int64) bool {
	begin := m.start
	if d.kind == "meter" && per == "day" {
		begin = m.daysBegin()
	}
	longest := map[string]int64{"reading": 7, "hour": 31, "day": 366}[per]*day + hour
	uneven := per == "hour" && (from%hour != 0 || to%hour != 0) || per == "day" && (midnight(from) != from || midnight(to) != to)
	return from >= to || from >= m.now || from < begin || to-from > longest || uneven
}

func (m *model) of(d *device) []*reading {
	found := []*reading{}
	for _, r := range m.readings {
		if r.device == d {
			found = append(found, r)
		}
	}
	return found
}

// countAt is the meter's count at a moment: the last reading measured then or before, or a daily count.
func (m *model) countAt(readings []*reading, at int64) int64 {
	if at < m.start {
		count := m.firstEnergy
		for day := len(m.days) - 1; day >= 0; day-- {
			year, month, date := time.Unix(m.start, 0).In(berlin).Date()
			if time.Date(year, month, date-len(m.days)+day, 0, 0, 0, 0, berlin).Unix() >= at {
				count -= m.days[day]
			}
		}
		return count
	}
	var last *reading
	for _, r := range readings {
		if r.at <= at {
			last = r
		}
	}
	return last.energy
}

func halfUp(sum, count int) float64 { return degrees((2*sum + count) / (2 * count)) }

func (m *model) sum(readings []*reading, measure string, s span) record {
	values, due := []int{}, 0
	for at := max(s.from+slot-1, m.start+slot-1) / slot * slot; at <= min(s.to, m.now); at += slot {
		if s.holds(at) {
			due++
		}
	}
	for _, r := range readings {
		if s.holds(r.at) {
			values = append(values, int(r.tenfold(measure)))
		}
	}
	shown := record{"from": stamp(s.from), "to": stamp(s.to), "readings": len(values), "missing": due - len(values)}
	if measure == "energy_wh" {
		shown["used_wh"] = m.countAt(readings, s.to) - m.countAt(readings, s.from)
		return shown
	}
	shown["average"], shown["lowest"], shown["highest"] = nil, nil, nil
	if len(values) > 0 {
		total := 0
		for _, value := range values {
			total += value
		}
		shown["average"], shown["lowest"], shown["highest"] = halfUp(total, len(values)), degrees(slices.Min(values)), degrees(slices.Max(values))
	}
	return shown
}

// history gives the code it is refused with, or "", and the whole and the points.
func (m *model) history(d *device, measure, per string, from, to int64) (string, record) {
	if !slices.Contains(measures[d.kind], measure) {
		return "cannot_do", nil
	}
	if m.badRange(d, per, from, to) {
		return "bad_range", nil
	}
	energy, ahead := measure == "energy_wh", to > m.now
	to = min(to, m.now)
	readings := m.of(d)
	points := []record{}
	if per == "reading" {
		for _, r := range readings {
			if (span{from, to, ahead}).holds(r.at) {
				points = append(points, record{
					"reading_id": fmt.Sprintf("rd_%d", r.id), "measured_at": stamp(r.at), "received_at": stamp(r.received),
					"value": degrees(int(r.tenfold(measure))),
				})
			}
		}
	} else {
		for at := from; at < to || at == to && ahead && !energy; at = after(per, at) {
			end := min(after(per, at), to)
			points = append(points, m.sum(readings, measure, span{at, end, energy || ahead && end == to && after(per, at) != to}))
		}
	}
	return "", record{"whole": m.sum(readings, measure, span{from, to, energy || ahead}), "points": points}
}
