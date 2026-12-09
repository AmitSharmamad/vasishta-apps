package tests

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

const (
	randomRuns    = 40
	randomActions = 75
)

// pair is two clocks that are given the same actions, and the model. The first clock's time takes
// one big step where the second's takes many small ones, and the second is restarted on the way.
type pair struct {
	t          *testing.T
	random     *rand.Rand
	model      *model
	big, small *app
	boxes      [2]*receiver
	file       string
	done       []string
}

func pairOf(t *testing.T, seed int64) *pair {
	t.Helper()
	p := &pair{t: t, random: rand.New(rand.NewSource(seed)), model: newModel(), boxes: [2]*receiver{receive(t), receive(t)}}
	p.file = filepath.Join(t.TempDir(), "clock.db")
	data := any(small())
	if seed%8 == 0 {
		text := startingData(t)
		p.model = playedModel(t, text)
		data = json.RawMessage(text)
	}
	p.big = open(t, filepath.Join(t.TempDir(), "clock.db"), data)
	p.small = open(t, p.file, data)
	return p
}

// playedModel is the model after the acts of some starting data.
func playedModel(t *testing.T, text string) *model {
	t.Helper()
	var data record
	if err := json.Unmarshal([]byte(text), &data); err != nil {
		t.Fatal(err)
	}
	m := newModel()
	to := m.now
	m.now = time.Date(2027, 2, 22, 6, 0, 0, 0, time.UTC)
	for _, act := range list(data, "acts") {
		m.act(t, act)
	}
	m.forward(to)
	m.starting = m.kept()
	return m
}

func from[T any](random *rand.Rand, all ...T) T { return all[random.Intn(len(all))] }

// failed ends the test with everything that was done.
func (p *pair) failed(why string, got, want any) {
	p.t.Helper()
	p.t.Fatalf("%s after:\n%v\ngot  %v\nwant %v", why, p.done, plain(got), plain(want))
}

func (p *pair) must(why string, got, want any) {
	p.t.Helper()
	if !same(got, want) {
		p.failed(why, got, want)
	}
}

var statuses = map[string]int{
	"not_found": 404, "not_ringing": 409, "snooze_limit": 409, "timer_done": 409, "nothing_to_skip": 409,
	"bad_time": 422, "bad_repeat": 422, "nothing_ahead": 422, "bad_range": 422, "malformed": 400,
}

// ask sends one request to both clocks and compares the answers with the model's.
func (p *pair) ask(method, path string, body any, want record, code string) {
	p.t.Helper()
	p.done = append(p.done, fmt.Sprintf("%s %s %v\n", method, path, plain(body)))
	for _, a := range []*app{p.big, p.small} {
		status, got := a.send(method, a.api+path, body)
		if code == "" {
			p.must("the reply is wrong", got, want)
			if status >= 300 {
				p.failed("the status is wrong", status, "a success")
			}
			continue
		}
		fault, _ := got["error"].(record)
		p.must("the refusal is wrong", []any{status, fault["code"]}, []any{statuses[code], code})
	}
}

func (p *pair) schedule(body record, needed bool) {
	r := p.random
	if needed || r.Intn(3) == 0 {
		body["time"] = from(r, "00:00", "00:30", "02:00", "02:30", "03:00", "09:01", "09:05", "12:00", "17:00", "23:30", "23:59")
	}
	if needed || r.Intn(4) == 0 {
		day := p.model.now.Truncate(24*time.Hour).AddDate(0, 0, r.Intn(12)-4)
		body["date"] = from(r, day.Format(dayForm), day.Format(dayForm), "2027-01-31", "2027-03-28", "2024-02-29")
	}
	if !needed && r.Intn(4) > 0 {
		return
	}
	every := from(r, "", "day", "day", "week", "week", "month")
	body["repeat"] = nil
	if every == "" {
		return
	}
	repeat := record{"every": every}
	if r.Intn(2) == 0 {
		repeat["interval"] = from(r, 1, 1, 2, 3, 90)
	}
	if r.Intn(2) == 0 {
		repeat["until"] = p.model.now.AddDate(0, 0, r.Intn(20)-3).Format(dayForm)
	}
	if (every == "week" && r.Intn(2) == 0) || r.Intn(20) == 0 {
		repeat["weekdays"] = [][]string{
			weekdays, {"sunday", "monday"}, {"friday", "tuesday", "friday"}, {"saturday", "wednesday", "thursday", "monday"},
		}[r.Intn(4)]
	}
	body["repeat"] = repeat
}

func (p *pair) addAlarm() {
	body := record{"kind": from(p.random, "alarm", "reminder"), "label": fmt.Sprint("Label ", len(p.done))}
	p.schedule(body, true)
	want, code := p.model.addAlarm(body)
	p.ask("POST", "/alarms", body, want, code)
}

// anAlarm is often one with a skip, sometimes one that is not there.
func (p *pair) anAlarm() int {
	for _, a := range p.model.alarms {
		if !a.skipped.IsZero() && p.random.Intn(3) == 0 {
			return a.number
		}
	}
	return 1 + p.random.Intn(p.model.made["alarm"]+1)
}

func (p *pair) changeAlarm() {
	r, number, body := p.random, p.anAlarm(), record{}
	switch r.Intn(5) {
	case 0:
		body["on"] = r.Intn(2) == 0
	case 1:
		body["skip_next"] = true
	case 2:
		body["label"], body["notes"] = fmt.Sprint("Changed ", len(p.done)), "New notes"
	default:
		p.schedule(body, false)
		if r.Intn(3) == 0 {
			body["on"] = r.Intn(3) > 0
		}
		if r.Intn(4) == 0 {
			body["skip_next"] = true
		}
	}
	// What skip_next false does to an alarm that can't skip is not said, so it goes only to one that can.
	if found := p.model.alarm(number); r.Intn(5) == 0 && found != nil && found.on && found.plan.every != "" {
		body = record{"skip_next": false}
	}
	want, code := p.model.changeAlarm(number, body)
	p.ask("PATCH", numbered("/alarms/al_", number), body, want, code)
}

func (p *pair) deleteAlarm() {
	number := p.anAlarm()
	p.ask("DELETE", numbered("/alarms/al_", number), nil, nil, p.model.deleteAlarm(number))
}

func (p *pair) addTimer() {
	body := record{"label": fmt.Sprint("Timer ", len(p.done)), "seconds": from(p.random, 1, 59, 60, 600, 3600, 10800, 86400)}
	p.ask("POST", "/timers", body, p.model.addTimer(body), "")
}

func (p *pair) setTimer() {
	number, state := 1+p.random.Intn(p.model.made["timer"]+1), from(p.random, "paused", "running")
	want, code := p.model.setTimer(number, state)
	p.ask("PATCH", numbered("/timers/tm_", number), record{"state": state}, want, code)
}

func (p *pair) deleteTimer() {
	number := 1 + p.random.Intn(p.model.made["timer"]+1)
	p.ask("DELETE", numbered("/timers/tm_", number), nil, nil, p.model.deleteTimer(number))
}

// aRing is mostly one that rings or is snoozed, when there is one, and often one snoozed before.
func (p *pair) aRing() int {
	var active []int
	for _, r := range p.model.rings {
		if r.active() {
			if r.snoozes > 0 && p.random.Intn(2) == 0 {
				return r.number
			}
			active = append(active, r.number)
		}
	}
	if len(active) > 0 && p.random.Intn(5) > 0 {
		return from(p.random, active...)
	}
	return 1 + p.random.Intn(len(p.model.rings)+1)
}

// alone checks that a snooze or a dismissal left everything but its ring as it was.
func (p *pair) alone(number int, act func()) {
	before := applied(p.t, p.model.starting, p.big.changes())
	act()
	after := applied(p.t, p.model.starting, p.big.changes())
	delete(before, numbered("rg_", number))
	delete(after, numbered("rg_", number))
	p.must("a snooze or a dismissal touched something else", pairsOf(after), pairsOf(before))
}

func pairsOf(data map[any]any) map[string]any {
	found := map[string]any{}
	for id, is := range data {
		found[fmt.Sprint(id)] = is
	}
	return found
}

func (p *pair) snooze() {
	number, minutes := p.aRing(), from(p.random, 1, 5, 10, 60)
	p.alone(number, func() {
		want, code := p.model.snooze(number, minutes)
		p.ask("POST", numbered("/rings/rg_", number)+"/snooze", record{"minutes": minutes}, want, code)
	})
}

func (p *pair) dismiss() {
	number := p.aRing()
	p.alone(number, func() {
		want, code := p.model.dismiss(number)
		p.ask("POST", numbered("/rings/rg_", number)+"/dismiss", nil, want, code)
	})
}

func (p *pair) move() {
	zone := from(p.random, "Europe/Berlin", "Europe/Lisbon", "America/New_York", "Asia/Tokyo", "Asia/Kathmandu",
		"Pacific/Pago_Pago", "Pacific/Kiritimati", "Australia/Lord_Howe", "America/Nuuk")
	p.ask("PUT", "/time-zone", record{"time_zone": zone}, p.model.move(zone), "")
}

func (p *pair) forward() {
	minute := 60
	step := from(p.random, 1, minute, 5*minute, 10*minute, 59*minute, 60*minute, 7*60*minute, 24*60*minute, 60*60*minute)
	if p.random.Intn(50) == 0 {
		step = 200 * 24 * 60 * minute // Past the autumn change too.
	}
	to := p.model.now.Add(time.Duration(step) * time.Second)
	p.done = append(p.done, fmt.Sprintf("time %s\n", utc(to)))
	p.big.forward(utc(to))
	at := p.model.now
	for range 6 {
		at = at.Add(time.Duration(p.random.Int63n(int64(to.Sub(at)/time.Second)+1)) * time.Second)
		p.small.forward(utc(at))
	}
	p.small.forward(utc(to))
	p.model.forward(to)
}

func (p *pair) addHook() {
	if len(p.model.hooks) == 2 {
		return
	}
	token := fmt.Sprint("token-number-", len(p.done))
	for n, a := range []*app{p.big, p.small} {
		a.call("POST", "/webhooks", record{"url": p.boxes[n].url, "token": token})
	}
	p.done = append(p.done, "add a webhook\n")
	p.model.addHook(p.boxes[0].url, token)
}

// deleteHook waits first, since a deletion gives up what is still to be sent.
func (p *pair) deleteHook() {
	if len(p.model.hooks) == 0 {
		return
	}
	p.delivered()
	number := from(p.random, p.model.hooks...).number
	p.model.deleteHook(number)
	p.ask("DELETE", numbered("/webhooks/wh_", number), nil, nil, "")
}

// delivered checks every delivery that came in: each once, in order, with its own token.
func (p *pair) delivered() {
	p.t.Helper()
	for n, a := range []*app{p.big, p.small} {
		states(p.t, a)
		got := p.boxes[n].wait(p.t, len(p.model.sent))
		if len(got) != len(p.model.sent) {
			p.failed("the number of deliveries is wrong", len(got), len(p.model.sent))
		}
		ids := map[string]bool{}
		for i, want := range p.model.sent {
			ids[got[i].id] = true
			p.must("a delivery is wrong", []any{got[i].token, got[i].event, got[i].body},
				[]any{want.token, "ring.started", record{"id": got[i].id, "type": "ring.started", "ring": want.ring}})
		}
		p.must("delivery ids repeat", len(ids), len(got))
	}
}

// restart waits first, since a delivery that is stopped before its answer came is sent once more.
func (p *pair) restart() {
	p.delivered()
	p.done = append(p.done, "restart\n")
	p.small.stop()
	p.small = open(p.t, p.file, "not used")
}

// check compares all that can be read with the model.
func (p *pair) check() {
	p.t.Helper()
	m, head := p.model, record{"now": p.model.local(p.model.now), "time_zone": p.model.zone.String()}
	with := func(name string, value any) record {
		return record{"now": head["now"], "time_zone": head["time_zone"], name: value}
	}
	p.must("the alarms are wrong", p.big.call("GET", "/alarms", nil), with("alarms", m.shownAlarms()))
	p.must("the timers are wrong", p.big.call("GET", "/timers", nil), with("timers", m.shownTimers()))
	p.must("the rings are wrong", p.allRings(""), m.between(m.now.Add(-24*time.Hour), m.now.Add(24*time.Hour)))
	if p.random.Intn(5) == 0 {
		from := m.now.AddDate(0, 0, -p.random.Intn(60))
		to := from.AddDate(0, 0, 92)
		p.must("the rings of 92 days are wrong", p.allRings("&from="+utc(from)+"&to="+utc(to)), m.between(from, to))
	}
	changes := p.big.changes()
	p.must("the data is wrong", pairsOf(applied(p.t, m.starting, changes)), pairsOf(byID(m.kept())))
	ownAddress := func(all []record) []record {
		return slices.DeleteFunc(all, func(one record) bool { return one["kind"] == "webhook" })
	}
	p.must("one big step and many small ones differ", ownAddress(p.small.changes()), ownAddress(changes))
	p.always(changes)
}

func (p *pair) allRings(query string) []record {
	found := []record{}
	for page := 1; ; page++ {
		answer := p.big.call("GET", fmt.Sprint("/rings?page=", page, query), nil)
		found = append(found, list(answer, "rings")...)
		if answer["more"] != true {
			return found
		}
		p.must("a page with more behind it is not full", len(list(answer, "rings")), 50)
	}
}

// always checks "What must always hold" on the app's data itself, without the model.
func (p *pair) always(changes []record) {
	p.t.Helper()
	now := p.model.now
	for _, one := range list(p.big.call("GET", "/alarms", nil), "alarms") {
		if one["on"] != (one["next_ring"] != nil || one["skipped"] != nil) {
			p.failed("on without a ring ahead, or off with one", one, nil)
		}
		if one["skipped"] != nil && (one["on"] != true || one["repeat"] == nil) {
			p.failed("a skip that can't be", one, nil)
		}
	}
	for _, change := range changes {
		ring, _ := change["after"].(record)
		if change["kind"] != "ring" {
			continue
		}
		if ring["snoozes"].(float64) > 3 {
			p.failed("snoozed too often", ring, nil)
		}
		if ring["state"] == "snoozed" && !read(ring["again_at"]).After(now) {
			p.failed("again_at is not later than now", ring, nil)
		}
		length := 10 * time.Minute
		if ring["kind"] == "reminder" {
			length = time.Hour
		}
		if ring["state"] == "ringing" && !read(ring["rang_at"]).Add(length).After(now) {
			p.failed("rings too long", ring, nil)
		}
	}
}

func read(moment any) time.Time {
	found, err := time.Parse(time.RFC3339, moment.(string))
	if err != nil {
		panic(err)
	}
	return found
}

func TestRandomActionsAgreeWithTheModel(t *testing.T) {
	for seed := range int64(randomRuns) {
		t.Run(fmt.Sprint("seed ", seed), func(t *testing.T) {
			t.Parallel()
			p := pairOf(t, seed)
			p.check()
			actions := []func(){
				p.addAlarm, p.addAlarm, p.changeAlarm, p.changeAlarm, p.changeAlarm, p.changeAlarm, p.deleteAlarm,
				p.addTimer, p.setTimer, p.setTimer, p.deleteTimer, p.snooze, p.snooze, p.snooze, p.snooze, p.dismiss, p.move,
				p.forward, p.forward, p.forward, p.forward, p.addHook, p.deleteHook,
			}
			for n := range randomActions {
				from(p.random, actions...)()
				if n == randomActions/2 {
					p.restart()
				}
				p.check()
			}
			p.delivered()
		})
	}
}
