package tests

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"
)

// model is a second clock, made from RULES.md alone and as simple as it can be. Bodies and replies
// have the API's form, and a refusal is the code it must have.
type model struct {
	now      time.Time
	zone     *time.Location
	alarms   []*modelAlarm
	timers   []*modelTimer
	rings    []*modelRing
	hooks    []*modelHook
	sent     []expected
	made     map[string]int
	starting []record
}

// modelAlarm keeps days as midnight in UTC; no day is the zero time.
type modelAlarm struct {
	number            int
	kind, label, note string
	plan              plan
	on                bool
	skipped, last     time.Time
}

type plan struct {
	time     string
	date     time.Time
	every    string // Empty for once.
	interval int
	weekdays string // Like "monday friday ".
	until    time.Time
}

type modelTimer struct {
	number, seconds, left int
	label, state          string
	ends                  time.Time
}

type modelRing struct {
	number, source, snoozes  int
	kind, label, note, state string
	due, rang, again, ended  time.Time
}

type modelHook struct {
	number     int
	url, token string
}

// expected is a delivery that must be sent.
type expected struct {
	hook  int
	token string
	ring  record
}

const dayForm = "2006-01-02"

var (
	weekdays = []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}
	lastDay  = time.Date(2099, 12, 31, 0, 0, 0, 0, time.UTC)
)

func zoneOf(name string) *time.Location {
	zone, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return zone
}

func newModel() *model {
	m := &model{now: time.Date(2027, 3, 22, 8, 0, 0, 0, time.UTC), zone: zoneOf("Europe/Berlin"), made: map[string]int{}}
	m.starting = m.kept()
	return m
}

func (m *model) number(kind string) int {
	m.made[kind]++
	return m.made[kind]
}

// position is how many days after Monday a day is.
func position(day time.Time) int { return (int(day.Weekday()) + 6) % 7 }

func daysBetween(from, to time.Time) int { return int(to.Sub(from).Hours()) / 24 }

// falls tells whether a plan has this day (rules 1 and 3).
func (p plan) falls(day time.Time) bool {
	if day.Before(p.date) || day.After(lastDay) || (!p.until.IsZero() && day.After(p.until)) {
		return false
	}
	switch p.every {
	case "day":
		return daysBetween(p.date, day)%p.interval == 0
	case "week":
		first, monday := p.date.AddDate(0, 0, -position(p.date)), day.AddDate(0, 0, -position(day))
		return slices.Contains(words(p.weekdays), weekdays[position(day)]) && daysBetween(first, monday)/7%p.interval == 0
	case "month":
		months := (day.Year()-p.date.Year())*12 + int(day.Month()) - int(p.date.Month())
		return day.Day() == p.date.Day() && months%p.interval == 0
	}
	return day.Equal(p.date)
}

// moment is when a local time happens on a day: the first time if twice, and later by the size of
// the skip if never (rules 4 to 6).
func moment(day time.Time, clock string, zone *time.Location) time.Time {
	at, err := time.Parse("15:04", clock)
	if err != nil {
		panic(err)
	}
	wall := day.Add(time.Duration(at.Hour())*time.Hour + time.Duration(at.Minute())*time.Minute)
	_, before := wall.AddDate(0, 0, -1).In(zone).Zone()
	_, after := wall.AddDate(0, 0, 1).In(zone).Zone()
	for _, offset := range []int{max(before, after), min(before, after)} {
		found := wall.Add(-time.Duration(offset) * time.Second)
		if _, real := found.In(zone).Zone(); real == offset {
			return found
		}
	}
	return wall.Add(-time.Duration(before) * time.Second)
}

// ahead gives the days that can still ring, the skipped one too, until a moment or a count.
func (m *model) ahead(a *modelAlarm, until time.Time, count int) []time.Time {
	day := m.now.Truncate(24*time.Hour).AddDate(0, 0, -3)
	if day.Before(a.plan.date) {
		day = a.plan.date
	}
	if !a.last.IsZero() && !day.After(a.last) {
		day = a.last.AddDate(0, 0, 1)
	}
	end := lastDay
	if !until.IsZero() && until.Before(end) {
		end = until.Truncate(24*time.Hour).AddDate(0, 0, 3)
	}
	var found []time.Time
	for ; !day.After(end) && len(found) < count; day = day.AddDate(0, 0, 1) {
		if a.plan.falls(day) && moment(day, a.plan.time, m.zone).After(m.now) {
			found = append(found, day)
		}
	}
	return found
}

func (m *model) settle(a *modelAlarm) {
	if a.on && len(m.ahead(a, time.Time{}, 1)) == 0 {
		a.on = false
		a.skipped = time.Time{}
	}
}

// dues is the next moment of everything that can happen by itself.
func (m *model) dues(next map[*modelAlarm]time.Time) []time.Time {
	var found []time.Time
	for _, r := range m.rings {
		switch r.state {
		case "ringing":
			found = append(found, r.rang.Add(r.length()))
		case "snoozed":
			found = append(found, r.again)
		}
	}
	for _, a := range m.alarms {
		if day, has := next[a]; has {
			found = append(found, moment(day, a.plan.time, m.zone))
		}
	}
	for _, t := range m.timers {
		if t.state == "running" {
			found = append(found, t.ends)
		}
	}
	return found
}

func (r *modelRing) length() time.Duration {
	if r.kind == "reminder" {
		return time.Hour
	}
	return 10 * time.Minute
}

func (m *model) forward(to time.Time) {
	next := map[*modelAlarm]time.Time{}
	for _, a := range m.alarms {
		if a.on {
			next[a] = m.ahead(a, time.Time{}, 1)[0]
		}
	}
	for {
		dues := m.dues(next)
		if len(dues) == 0 {
			break
		}
		first := slices.MinFunc(dues, time.Time.Compare)
		if first.After(to) {
			break
		}
		m.now = first
		m.happenNow(next)
	}
	m.now = to
}

// happenNow does what is due at this second, in the order of rule 19.
func (m *model) happenNow(next map[*modelAlarm]time.Time) {
	for _, r := range m.rings {
		if r.state == "ringing" && r.rang.Add(r.length()).Equal(m.now) {
			r.state, r.ended = "missed", m.now
		}
	}
	for _, r := range m.rings {
		if r.state == "snoozed" && r.again.Equal(m.now) {
			r.again = time.Time{}
			m.goOff(r)
		}
	}
	for _, a := range m.alarms {
		day, has := next[a]
		if !has || !moment(day, a.plan.time, m.zone).Equal(m.now) {
			continue
		}
		a.last = day
		if a.skipped.Equal(day) {
			a.skipped = time.Time{}
		} else {
			m.goOff(m.ring(a.number, a.kind, a.label, a.note, m.now))
		}
		m.settle(a)
		delete(next, a)
		if a.on {
			next[a] = m.ahead(a, time.Time{}, 1)[0]
		}
	}
	for _, t := range m.timers {
		if t.state == "running" && t.ends.Equal(m.now) {
			t.state, t.ends = "done", time.Time{}
			m.goOff(m.ring(t.number, "timer", t.label, "", m.now))
		}
	}
}

func (m *model) ring(source int, kind, label, note string, due time.Time) *modelRing {
	made := &modelRing{number: m.number("ring"), source: source, kind: kind, label: label, note: note, due: due}
	m.rings = append(m.rings, made)
	return made
}

func (m *model) goOff(r *modelRing) {
	r.state, r.rang = "ringing", m.now
	for _, h := range m.hooks {
		m.sent = append(m.sent, expected{h.number, h.token, m.shownRing(r)})
	}
}

func dayOf(text string) time.Time {
	day, err := time.Parse(dayForm, text)
	if err != nil {
		panic(err)
	}
	return day
}

// planned puts a body's time, date and repeat over a plan, and tells whether rules 2 and 3 hold.
func planned(p plan, body record) (plan, bool) {
	if at, given := body["time"]; given {
		p.time = at.(string)
	}
	if date, given := body["date"]; given {
		p.date = dayOf(date.(string))
	}
	today := weekdays[position(p.date)]
	if repeat, given := body["repeat"]; given {
		p.every, p.interval, p.weekdays, p.until = "", 0, "", time.Time{}
		if wanted, repeats := repeat.(record); repeats {
			p.every, p.interval = wanted["every"].(string), 1
			if interval, given := wanted["interval"]; given {
				p.interval = interval.(int)
			}
			if until, given := wanted["until"].(string); given {
				p.until = dayOf(until)
			}
			days, given := wanted["weekdays"].([]string)
			if given && p.every != "week" {
				return p, false
			}
			if !given && p.every == "week" {
				days = []string{today}
			}
			for _, name := range weekdays {
				if slices.Contains(days, name) {
					p.weekdays += name + " "
				}
			}
		}
	}
	if p.every == "week" && !slices.Contains(words(p.weekdays), today) {
		return p, false
	}
	return p, p.until.IsZero() || (!p.until.Before(p.date) && !p.until.After(lastDay))
}

func (m *model) addAlarm(body record) (record, string) {
	made := plan{}
	made, right := planned(made, body)
	if !right {
		return nil, "bad_repeat"
	}
	a := &modelAlarm{kind: body["kind"].(string), label: body["label"].(string), plan: made, on: true}
	a.note, _ = body["notes"].(string)
	if len(m.ahead(a, time.Time{}, 1)) == 0 {
		return nil, "nothing_ahead"
	}
	a.number = m.number("alarm")
	m.alarms = append(m.alarms, a)
	return m.shownAlarm(a), ""
}

func (m *model) alarm(number int) *modelAlarm {
	for _, a := range m.alarms {
		if a.number == number {
			return a
		}
	}
	return nil
}

func (m *model) changeAlarm(number int, body record) (record, string) {
	if len(body) == 0 {
		return nil, "malformed"
	}
	found := m.alarm(number)
	if found == nil {
		return nil, "not_found"
	}
	a := *found
	var right bool
	if a.plan, right = planned(a.plan, body); !right {
		return nil, "bad_repeat"
	}
	if a.plan != found.plan {
		a.last, a.skipped = time.Time{}, time.Time{}
	}
	if label, given := body["label"]; given {
		a.label = label.(string)
	}
	if note, given := body["notes"]; given {
		a.note = note.(string)
	}
	on, switched := body["on"].(bool)
	if switched {
		a.on = on
	}
	if !a.on {
		a.skipped = time.Time{}
	}
	ahead := m.ahead(&a, time.Time{}, 1)
	if a.on && len(ahead) == 0 {
		return nil, "nothing_ahead"
	}
	if skip, given := body["skip_next"].(bool); given {
		switch {
		case !a.on || a.plan.every == "":
			return nil, "nothing_to_skip"
		case !skip:
			a.skipped = time.Time{}
		case a.skipped.IsZero():
			a.skipped = ahead[0]
		}
	}
	*found = a
	if switched && !on {
		m.end(number, false)
	}
	return m.shownAlarm(found), ""
}

// end dismisses what rings or is snoozed of an alarm or a timer.
func (m *model) end(source int, timer bool) {
	for _, r := range m.rings {
		if r.source == source && (r.kind == "timer") == timer && r.active() {
			r.state, r.again, r.ended = "dismissed", time.Time{}, m.now
		}
	}
}

func (r *modelRing) active() bool { return r.state == "ringing" || r.state == "snoozed" }

func (m *model) deleteAlarm(number int) string {
	found := m.alarm(number)
	if found == nil {
		return "not_found"
	}
	m.alarms = slices.DeleteFunc(m.alarms, func(a *modelAlarm) bool { return a == found })
	m.end(number, false)
	return ""
}

func (m *model) addTimer(body record) record {
	seconds := body["seconds"].(int)
	made := &modelTimer{number: m.number("timer"), seconds: seconds, label: body["label"].(string), state: "running"}
	made.ends = m.now.Add(time.Duration(seconds) * time.Second)
	m.timers = append(m.timers, made)
	return m.shownTimer(made)
}

func (m *model) timer(number int) *modelTimer {
	for _, t := range m.timers {
		if t.number == number {
			return t
		}
	}
	return nil
}

func (m *model) setTimer(number int, state string) (record, string) {
	t := m.timer(number)
	switch {
	case t == nil:
		return nil, "not_found"
	case t.state == "done":
		return nil, "timer_done"
	case t.state == state:
	case state == "paused":
		t.state, t.left, t.ends = state, int(t.ends.Sub(m.now).Seconds()), time.Time{}
	default:
		t.state, t.ends = state, m.now.Add(time.Duration(t.left)*time.Second)
	}
	return m.shownTimer(t), ""
}

func (m *model) deleteTimer(number int) string {
	found := m.timer(number)
	if found == nil {
		return "not_found"
	}
	m.timers = slices.DeleteFunc(m.timers, func(t *modelTimer) bool { return t == found })
	m.end(number, true)
	return ""
}

func (m *model) snooze(number, minutes int) (record, string) {
	if number < 1 || number > len(m.rings) {
		return nil, "not_found"
	}
	r := m.rings[number-1]
	if !r.active() {
		return nil, "not_ringing"
	}
	if r.snoozes == 3 {
		return nil, "snooze_limit"
	}
	r.state, r.snoozes, r.again = "snoozed", r.snoozes+1, m.now.Add(time.Duration(minutes)*time.Minute)
	return m.shownRing(r), ""
}

func (m *model) dismiss(number int) (record, string) {
	if number < 1 || number > len(m.rings) {
		return nil, "not_found"
	}
	r := m.rings[number-1]
	if !r.active() {
		return nil, "not_ringing"
	}
	r.state, r.again, r.ended = "dismissed", time.Time{}, m.now
	return m.shownRing(r), ""
}

// move goes to another time zone; what it jumps over is missed (rule 17).
func (m *model) move(name string) record {
	old, zone := m.zone, zoneOf(name)
	jumped := []record{}
	if old.String() != name {
		for _, a := range m.alarms {
			if !a.on {
				continue
			}
			m.zone = old
			for _, day := range m.ahead(a, m.now.AddDate(0, 0, 3), 9) {
				m.zone = zone
				due := moment(day, a.plan.time, zone)
				if due.After(m.now) {
					break
				}
				a.last = day
				if a.skipped.Equal(day) {
					a.skipped = time.Time{}
					continue
				}
				r := m.ring(a.number, a.kind, a.label, a.note, due)
				r.state, r.ended = "missed", m.now
				jumped = append(jumped, m.shownRing(r))
			}
			m.zone = zone
			m.settle(a)
		}
		m.zone = zone
	}
	return record{"now": m.local(m.now), "time_zone": name, "missed": jumped}
}

func (m *model) addHook(url, token string) {
	m.hooks = append(m.hooks, &modelHook{m.number("webhook"), url, token})
}

func (m *model) deleteHook(number int) {
	m.hooks = slices.DeleteFunc(m.hooks, func(h *modelHook) bool { return h.number == number })
}

// The forms below are those of the API, and of GET /changes.

func local(at time.Time, zone *time.Location) any {
	if at.IsZero() {
		return nil
	}
	return at.In(zone).Format(momentForm)
}

func (m *model) local(at time.Time) any { return local(at, m.zone) }

func dayText(day time.Time) any {
	if day.IsZero() {
		return nil
	}
	return day.Format(dayForm)
}

func (p plan) repeat() any {
	if p.every == "" {
		return nil
	}
	shown := record{"every": p.every, "interval": p.interval, "weekdays": nil, "until": dayText(p.until)}
	if p.every == "week" {
		shown["weekdays"] = words(p.weekdays)
	}
	return shown
}

func (a *modelAlarm) kept() record {
	return record{
		"id": fmt.Sprint("al_", a.number), "kind": a.kind, "label": a.label, "notes": a.note, "time": a.plan.time,
		"date": dayText(a.plan.date), "repeat": a.plan.repeat(), "on": a.on,
		"skipped": dayText(a.skipped), "last_day": dayText(a.last),
	}
}

func (m *model) shownAlarm(a *modelAlarm) record {
	shown := a.kept()
	delete(shown, "last_day")
	shown["next_ring"], shown["skipped"] = nil, nil
	if !a.skipped.IsZero() {
		shown["skipped"] = m.local(moment(a.skipped, a.plan.time, m.zone))
	}
	if a.on {
		for _, day := range m.ahead(a, time.Time{}, 2) {
			if !day.Equal(a.skipped) {
				shown["next_ring"] = m.local(moment(day, a.plan.time, m.zone))
				break
			}
		}
	}
	return shown
}

func (m *model) shownTimer(t *modelTimer) record {
	left := map[string]int{"running": int(t.ends.Sub(m.now).Seconds()), "paused": t.left}[t.state]
	return record{
		"id": fmt.Sprint("tm_", t.number), "label": t.label, "seconds": t.seconds, "state": t.state,
		"seconds_left": left, "ends_at": m.local(t.ends),
	}
}

func (r *modelRing) sourceID() string {
	if r.kind == "timer" {
		return fmt.Sprint("tm_", r.source)
	}
	return fmt.Sprint("al_", r.source)
}

func (r *modelRing) shown(write func(time.Time) any) record {
	shown := record{
		"id": nil, "source_id": r.sourceID(), "kind": r.kind, "label": r.label, "notes": r.note, "state": r.state,
		"snoozes": r.snoozes, "due": write(r.due), "rang_at": write(r.rang), "again_at": write(r.again), "ended_at": write(r.ended),
	}
	if r.number > 0 {
		shown["id"] = fmt.Sprint("rg_", r.number)
	}
	return shown
}

func (m *model) shownRing(r *modelRing) record { return r.shown(m.local) }

func (m *model) shownAlarms() []record {
	found := []record{}
	for _, a := range m.alarms {
		found = append(found, m.shownAlarm(a))
	}
	return found
}

func (m *model) shownTimers() []record {
	found := []record{}
	for _, t := range m.timers {
		found = append(found, m.shownTimer(t))
	}
	return found
}

// between lists rings in the order of rule 31, with the waiting ones of rule 32, on one page.
func (m *model) between(from, to time.Time) []record {
	all := slices.Clone(m.rings)
	for _, a := range m.alarms {
		if !a.on {
			continue
		}
		for _, day := range m.ahead(a, to, 1000) {
			if !day.Equal(a.skipped) {
				due := moment(day, a.plan.time, m.zone)
				all = append(all, &modelRing{source: a.number, kind: a.kind, label: a.label, note: a.note, state: "waiting", due: due})
			}
		}
	}
	for _, t := range m.timers {
		if t.state == "running" {
			all = append(all, &modelRing{source: t.number, kind: "timer", label: t.label, state: "waiting", due: t.ends})
		}
	}
	slices.SortStableFunc(all, func(one, two *modelRing) int { return cmp.Compare(one.due.Unix(), two.due.Unix()) })
	found := []record{}
	for _, r := range all {
		if !r.due.Before(from) && r.due.Before(to) {
			found = append(found, m.shownRing(r))
		}
	}
	return found
}

// kept is all the data in the form and order of GET /changes.
func (m *model) kept() []record {
	inUTC := func(at time.Time) any {
		if at.IsZero() {
			return nil
		}
		return at.UTC().Format(time.RFC3339)
	}
	found := []record{{"kind": "time_zone", "id": "time_zone", "is": record{"time_zone": m.zone.String()}}}
	add := func(kind string, is record) { found = append(found, record{"kind": kind, "id": is["id"], "is": is}) }
	for _, a := range m.alarms {
		add("alarm", a.kept())
	}
	for _, t := range m.timers {
		is := m.shownTimer(t)
		is["ends_at"] = inUTC(t.ends)
		if t.state != "paused" {
			is["seconds_left"] = nil
		}
		add("timer", is)
	}
	for _, r := range m.rings {
		add("ring", r.shown(inUTC))
	}
	for _, h := range m.hooks {
		add("webhook", record{"id": fmt.Sprint("wh_", h.number), "url": h.url})
	}
	return found
}

// applied puts GET /changes over the starting data. It must give what kept gives, by id.
func applied(t fataler, starting, changes []record) map[any]any {
	t.Helper()
	data := byID(starting)
	for _, one := range changes {
		if !same(data[one["id"]], one["before"]) {
			t.Fatalf("before is %v, but the starting data has %v", one, data[one["id"]])
		}
		data[one["id"]] = one["after"]
		if one["after"] == nil {
			delete(data, one["id"])
		}
	}
	return data
}

func byID(kept []record) map[any]any {
	data := map[any]any{}
	for _, one := range kept {
		data[one["id"]] = plain(one["is"])
	}
	return data
}

// act does one act of the starting data (The data's form).
func (m *model) act(t *testing.T, act record) {
	t.Helper()
	at, err := time.ParseInLocation("2006-01-02T15:04:05", act["at"].(string), m.zone)
	if err != nil {
		t.Fatal(err)
	}
	m.forward(at.UTC())
	id, _ := act["id"].(string)
	code := ""
	switch act["do"] {
	case "add_alarm":
		_, code = m.addAlarm(typed(act["alarm"].(record)))
	case "change_alarm":
		_, code = m.changeAlarm(numberOf(id), typed(act["change"].(record)))
	case "delete_alarm":
		code = m.deleteAlarm(numberOf(id))
	case "add_timer":
		m.addTimer(typed(act["timer"].(record)))
	case "pause":
		_, code = m.setTimer(numberOf(id), "paused")
	case "resume":
		_, code = m.setTimer(numberOf(id), "running")
	case "delete_timer":
		code = m.deleteTimer(numberOf(id))
	case "snooze":
		_, code = m.snooze(m.latest(act["of"].(string)), int(act["minutes"].(float64)))
	case "dismiss":
		_, code = m.dismiss(m.latest(act["of"].(string)))
	default:
		t.Fatalf("unknown act %v", act)
	}
	if code != "" {
		t.Fatalf("%s for %v", code, act)
	}
}

func (m *model) latest(source string) int {
	found := 0
	for _, r := range m.rings {
		if r.sourceID() == source {
			found = r.number
		}
	}
	return found
}

// typed turns a body read from JSON into the form a test writes by hand.
func typed(body record) record {
	made := maps.Clone(body)
	for field, value := range made {
		switch given := value.(type) {
		case float64:
			made[field] = int(given)
		case record:
			made[field] = typed(given)
		case []any:
			var texts []string
			for _, one := range given {
				texts = append(texts, one.(string))
			}
			made[field] = texts
		}
	}
	return made
}

// plain is a value as it looks after a trip through JSON.
func plain(value any) any {
	text, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	var read any
	if err := json.Unmarshal(text, &read); err != nil {
		panic(err)
	}
	return read
}
