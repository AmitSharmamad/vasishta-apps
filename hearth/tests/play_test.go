package tests

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math/rand"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"

	"hearth/src/rules"
)

const (
	randomRuns    = 24
	randomActions = 150
)

// follower reads the three topics from their beginning and goes on as records come.
type follower struct {
	client *kgo.Client
	admin  *kadm.Client
	got    map[string][]published
}

func follow(t *testing.T) *follower {
	t.Helper()
	begin := map[string]map[int32]kgo.Offset{}
	for _, name := range rules.Topics {
		begin[name] = map[int32]kgo.Offset{0: kgo.NewOffset().AtStart()}
	}
	client := reader(t, kgo.ConsumePartitions(begin))
	return &follower{client, kadm.NewClient(client), map[string][]published{}}
}

// all gives what the topics hold at this moment, and not more.
func (f *follower) all(t *testing.T) map[string][]published {
	t.Helper()
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	defer stop()
	ends, err := f.admin.ListEndOffsets(ctx, rules.Topics...)
	if err != nil {
		t.Fatal(err)
	}
	behind := func(name string) bool { return int64(len(f.got[name])) < ends[name][0].Offset }
	for slices.ContainsFunc(rules.Topics, behind) {
		fetched := f.client.PollFetches(ctx)
		if err := fetched.Err(); err != nil {
			t.Fatal(err)
		}
		fetched.EachRecord(func(one *kgo.Record) { f.got[one.Topic] = append(f.got[one.Topic], read(t, one)) })
	}
	return f.got
}

// play is a home and its model, given the same acts.
type play struct {
	*app
	random       *rand.Rand
	model        *model
	api, streams contract
	follower     *follower
	checked      map[string]int
	address      string
	done         []string
}

func playOf(t *testing.T, seed int64, data record) *play {
	t.Helper()
	var given record
	if err := json.Unmarshal(asJSON(t, data), &given); err != nil {
		t.Fatal(err)
	}
	p := &play{random: rand.New(rand.NewSource(seed)), model: modelOf(t, given), checked: map[string]int{}, address: newDatabase(t)}
	p.app = open(t, p.address, data)
	p.api, p.streams = p.contract("/openapi.json"), p.contract("/asyncapi.json")
	p.follower = follow(t)
	return p
}

// ask makes an API request, holds it against the file, and gives the code of a refusal.
func (p *play) ask(method, path string, body any) (string, record) {
	p.t.Helper()
	status, answer := p.send(method, p.app.api+path, body)
	p.api.keeps(p.t, method, path, body, status, answer)
	return codeOf(answer), answer
}

func codeOf(answer record) string {
	fault, _ := answer["error"].(record)
	code, _ := fault["code"].(string)
	return code
}

// without is an act's body: all but these fields.
func without(act record, names ...string) record {
	left := maps.Clone(act)
	for _, name := range names {
		delete(left, name)
	}
	return left
}

// act does an act, in the form of the starting data, in the home.
func (p *play) act(act record) (string, record) {
	p.t.Helper()
	switch act["do"] {
	case "command":
		return p.ask("POST", "/devices/"+act["device"].(string)+"/commands", without(act, "do", "device"))
	case "away":
		return p.ask("PUT", "/away", without(act, "do"))
	case "end_away":
		return p.ask("DELETE", "/away", nil)
	case "add_rule":
		return p.ask("POST", "/rules", without(act, "do"))
	case "delete_rule":
		return p.ask("DELETE", "/rules/"+act["id"].(string), nil)
	case "seen":
		return p.ask("POST", "/alerts/"+act["id"].(string)+"/seen", nil)
	}
	body := without(act, "do")
	body["name"] = act["do"]
	_, answer := p.send("POST", p.controls+"/happen", body)
	return codeOf(answer), answer
}

// both does an act in the home and the model, and compares.
func (p *play) both(act record) {
	p.t.Helper()
	p.done = append(p.done, string(asJSON(p.t, act)))
	want := p.model.act(act)
	if got, answer := p.act(act); got != want {
		p.differs("the refusal", answer, want)
	}
	p.compare()
}

// moveTo moves the time in one step, or in several.
func (p *play) moveTo(to int64, steps int) {
	p.t.Helper()
	p.done = append(p.done, fmt.Sprintf("to %s in %d", stamp(to), steps))
	from := p.model.now
	for step := 1; step <= steps; step++ {
		p.forward(stamp(from + (to-from)*int64(step)/int64(steps)))
	}
	p.model.forward(to)
	p.compare()
}

func (p *play) differs(what string, got, want any) {
	p.t.Helper()
	last := p.done[max(0, len(p.done)-25):]
	for _, one := range last {
		p.t.Log(one)
	}
	p.t.Fatalf("%s\ngot  %s\nwant %s", what, asJSON(p.t, got), asJSON(p.t, want))
}

func (p *play) same(what string, got, want any) {
	p.t.Helper()
	plain := func(value any) string {
		var read any
		if err := json.Unmarshal(asJSON(p.t, value), &read); err != nil {
			p.t.Fatal(err)
		}
		return string(asJSON(p.t, read))
	}
	if plain(got) != plain(want) {
		p.differs(what, got, want)
	}
}

// wordless takes out the words that RULES.md leaves open, and checks that they are there when they should be.
func (p *play) wordless(one record) record {
	p.t.Helper()
	if reason, has := one["reason"]; has {
		if words, _ := reason.(string); (words != "") != (one["status"] == "failed") {
			p.differs("the reason", one, "one only when failed")
		}
	}
	if text, has := one["text"]; has && text == "" {
		p.differs("the text", one, "some words")
	}
	return without(one, "reason", "text")
}

func (p *play) wordlessAll(all []record) []record {
	p.t.Helper()
	left := []record{}
	for _, one := range all {
		left = append(left, p.wordless(one))
	}
	return left
}

// compare holds the whole home against the model.
func (p *play) compare() {
	p.t.Helper()
	m := p.model
	_, home := p.ask("GET", "/home", nil)
	p.same("now", home["now"], stamp(m.now))
	p.same("the away period", home["away"], m.awayShown())
	devices := []record{}
	for at, d := range list(home, "devices") {
		if waiting, has := d["waiting_command"].(record); has {
			d["waiting_command"] = p.wordless(waiting)
		}
		p.same("a device", d, m.devices[at].shown())
		devices = append(devices, d)
	}
	p.same("the count of devices", len(devices), len(m.devices))
	watches := []record{}
	for _, w := range m.watches {
		watches = append(watches, w.shown())
	}
	p.same("the rules", home["rules"], watches)
	p.compareLists()
	p.compareTopics()
	p.compareHistory()
}

func (p *play) compareTopics() {
	p.t.Helper()
	for name, got := range p.follower.all(p.t) {
		want := p.model.topics[name]
		if len(got) != len(want) {
			p.differs("the count in "+name, len(got), len(want))
		}
		for at := p.checked[name]; at < len(got); at++ {
			one := got[at]
			if one.offset != int64(at) || one.key != want[at].key || !one.at.Equal(time.Unix(want[at].at, 0)) {
				p.differs("a record of "+name, []any{one.offset, one.key, one.at}, []any{at, want[at].key, stamp(want[at].at)})
			}
			if faults := p.streams.faults(name, p.streams.message(name), any(one.value)); len(faults) > 0 {
				p.differs("a record against the file", one.value, faults)
			}
			p.same("a record of "+name, p.wordless(one.value), want[at].value)
		}
		p.checked[name] = len(got)
	}
}

// pages is one page of what fits, newest first, and whether there is more.
func pages(all []record, page int, fits func(one record) bool) ([]record, bool) {
	found := []record{}
	for _, one := range slices.Backward(all) {
		if fits(one) {
			found = append(found, one)
		}
	}
	first := min(len(found), (page-1)*50)
	last := min(len(found), page*50)
	return found[first:last], last < len(found)
}

func (p *play) compareList(name, query string, page int, all []record, fits func(one record) bool) {
	p.t.Helper()
	path := "/" + name + "?page=" + fmt.Sprint(page) + query
	_, answer := p.ask("GET", path, nil)
	want, more := pages(all, page, fits)
	p.same(path, p.wordlessAll(list(answer, name)), want)
	p.same(path, []any{answer["page"], answer["more"], answer["now"]}, []any{page, more, stamp(p.model.now)})
}

func anything(record) bool { return true }

func (p *play) compareLists() {
	p.t.Helper()
	m := p.model
	commands := []record{}
	for _, o := range m.orders {
		commands = append(commands, o.shown())
	}
	p.compareList("commands", "", 1, commands, anything)
	p.compareList("events", "", 1, m.events, anything)
	p.compareList("alerts", "", 1, m.alerts, anything)
	d, page := p.someDevice(), 1+p.random.Intn(3)
	status := oneOf(p.random, "waiting", "done", "failed", "replaced")
	p.compareList("commands", "&status="+status+"&device_id="+d.id, page, commands, func(one record) bool {
		return one["device_id"] == d.id && one["status"] == status
	})
	seen := p.random.Intn(2) == 0
	p.compareList("alerts", fmt.Sprintf("&seen=%v", seen), page, m.alerts, func(one record) bool { return (one["seen_at"] != nil) == seen })
	name := oneOf(p.random, told[d.kind]...)
	p.compareList("events", "&type="+name+"&device_id="+d.id, page, m.events, func(one record) bool {
		return one["device_id"] == d.id && one["type"] == name
	})
	if len(m.events) > 0 {
		from := moment(oneOf(p.random, m.events...)["at"].(string))
		to := from + 1 + p.random.Int63n(2*day)
		p.compareList("events", "&from="+inQuery(from)+"&to="+inQuery(to), page, m.events, func(one record) bool {
			at := moment(one["at"].(string))
			return from <= at && at < to
		})
	}
}

func inQuery(at int64) string { return url.QueryEscape(stamp(at)) }

func historyPath(id, measure, per string, from, to int64) string {
	return "/devices/" + id + "/history?measure=" + measure + "&per=" + per + "&from=" + inQuery(from) + "&to=" + inQuery(to)
}

// compareHistory asks for some period of some device, mostly one that is allowed.
func (p *play) compareHistory() {
	p.t.Helper()
	m := p.model
	measuring := append(m.kind("thermostat"), m.kind("meter")...)
	for range 3 {
		d := oneOf(p.random, measuring...)
		per := oneOf(p.random, "reading", "hour", "day")
		from := m.start + p.random.Int63n(max(1, m.now-m.start+1))
		if per == "day" && len(m.days) > 0 && p.random.Intn(2) == 0 {
			from = m.daysBegin() + p.random.Int63n(m.now-m.daysBegin())
		}
		to := oneOf(p.random, from+p.random.Int63n(6*hour)+1, from+p.random.Int63n(7*day)+1, m.now, m.now+p.random.Int63n(3*day))
		switch per {
		case "hour":
			from, to = from/hour*hour, (to+hour-1)/hour*hour
		case "day":
			from, to = midnight(from), after("day", to)
		}
		p.compareOne(d, oneOf(p.random, measures[d.kind]...), per, from, to)
	}
}

func (p *play) compareOne(d *device, measure, per string, from, to int64) {
	p.t.Helper()
	path := historyPath(d.id, measure, per, from, to)
	code, want := p.model.history(d, measure, per, from, to)
	got, answer := p.ask("GET", path, nil)
	p.same(path, got, code)
	if code == "" {
		unit := map[string]string{"temperature": "°C", "humidity": "%", "energy_wh": "Wh"}[measure]
		maps.Copy(want, record{
			"device_id": d.id, "device": d.name, "room": d.room, "measure": measure, "unit": unit, "per": per, "now": stamp(p.model.now),
		})
		p.same(path, answer, want)
	}
}

func oneOf[T any](random *rand.Rand, all ...T) T { return all[random.Intn(len(all))] }

func (p *play) someDevice() *device { return oneOf(p.random, p.model.devices...) }

func (p *play) someTarget() float64 { return float64(10+p.random.Intn(51)) / 2 }

// someAct is one that may well be refused.
func (p *play) someAct() record {
	m, d := p.model, p.someDevice()
	switch p.random.Intn(14) {
	case 0, 1, 2, 3:
		return p.someCommand(d)
	case 4:
		from := oneOf(p.random, m.now, m.now+p.random.Int63n(6*hour)-600, (m.now/slot+1)*slot)
		if m.away != nil && p.random.Intn(4) > 0 {
			from = m.away.from
		}
		return record{"do": "away", "from": stamp(from), "until": stamp(from + p.random.Int63n(day) - 600), "target": p.someTarget()}
	case 5:
		return record{"do": "end_away"}
	case 6:
		return p.someRule(d)
	case 7:
		return record{"do": "delete_rule", "id": fmt.Sprintf("ru_%d", 1+p.random.Intn(m.numbers["ru"]+1))}
	case 8:
		return record{"do": "seen", "id": fmt.Sprintf("al_%d", 1+p.random.Intn(m.numbers["al"]+1))}
	case 9:
		// Devices that are lost should be back now and then.
		for _, lost := range m.devices {
			if !lost.online && p.random.Intn(2) == 0 {
				return record{"do": "online", "device": lost.id}
			}
		}
		return record{"do": "offline", "device": d.id}
	}
	names := []string{"battery_low", "offline", "online", "reading_twice"}
	for name, kinds := range happens {
		if slices.Contains(kinds, d.kind) {
			names = append(names, name, name)
		}
	}
	slices.Sort(names)
	act := record{"do": oneOf(p.random, names...), "device": d.id}
	if act["do"] == "turned" {
		act["target"] = p.someTarget()
	}
	return act
}

func (p *play) someCommand(d *device) record {
	if len(actions[d.kind]) == 0 {
		return record{"do": "command", "device": d.id, "action": "unlock"}
	}
	act := record{"do": "command", "device": d.id, "action": oneOf(p.random, actions[d.kind]...)}
	switch act["action"] {
	case "set_target":
		act["target"] = p.someTarget()
	case "set_light":
		what := p.random.Intn(3)
		if what > 0 {
			act["on"] = p.random.Intn(2) == 0
		}
		if what < 2 {
			act["brightness"] = 1 + p.random.Intn(100)
		}
	}
	return act
}

func (p *play) someRule(d *device) record {
	act := record{"do": "add_rule", "name": fmt.Sprintf("Rule %d", p.random.Intn(100))}
	if p.random.Intn(2) == 0 {
		act["device_id"] = d.id
	}
	if p.random.Intn(3) == 0 {
		act["event"] = oneOf(p.random, told[d.kind]...)
		return act
	}
	act["measure"], act["minutes"] = oneOf(p.random, "temperature", "temperature", "humidity", "energy_wh"), oneOf(p.random, 0, 1, 29, 30, 31, 60, 90, 240, 1439, 1440)
	limit := map[string]float64{
		"temperature": float64(150+p.random.Intn(100)) / 10, "humidity": float64(45 + p.random.Intn(12)), "energy_wh": float64(1000 + p.random.Intn(9000)),
	}[act["measure"].(string)]
	act[oneOf(p.random, "above", "below")] = limit
	return act
}

// someMoment is often one at which something is due, or a second beside it.
func (p *play) someMoment() int64 {
	m := p.model
	next := m.due(m.now + day)
	return max(m.now, oneOf(p.random, next, next, next-1, next+1, (m.now/slot+1)*slot, m.now+p.random.Int63n(2*hour), m.now+p.random.Int63n(8*hour), m.now+p.random.Int63n(40*hour)))
}

// large is a home with two of the kinds that matter most to each other, beginning at any half hour.
func large(begin string) record {
	data := small()
	data["start"], data["now"] = begin, begin
	data["devices"] = append(data["devices"].([]record),
		record{"name": "Other thermostat", "room": "Other room", "kind": "thermostat", "battery": 14, "temperature": 17.3, "target": 21.5, "humidity": 95},
		record{"name": "Other light", "room": "Other room", "kind": "light", "on": true, "brightness": 33},
	)
	return data
}

func startingData(t *testing.T) record {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("..", "data", "hearth.json"))
	if err != nil {
		t.Fatal(err)
	}
	var data record
	if err := json.Unmarshal(text, &data); err != nil {
		t.Fatal(err)
	}
	return data
}

// Thousands of acts are done in the home and in the model, and after each the API, the history, the
// lists and the topics are held against the model. Half of the runs take each step of time in many
// small ones, so one big step and many small ones give the same. All are restarted now and then.
func TestRandomDaysAreAsTheRulesSay(t *testing.T) {
	for seed := range int64(randomRuns) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			data := large(oneOf(rand.New(rand.NewSource(seed)), "2027-03-22T09:00:00+01:00", "2027-03-27T15:30:00+01:00", "2027-10-30T17:00:00+02:00"))
			if seed%6 == 5 {
				data = startingData(t)
			}
			p := playOf(t, seed, data)
			p.compare()
			for range randomActions {
				switch p.random.Intn(5) {
				case 0, 1:
					steps := 1
					if seed%2 == 0 {
						steps = 1 + p.random.Intn(9)
					}
					p.moveTo(p.someMoment(), steps)
				default:
					p.both(p.someAct())
				}
				if p.random.Intn(50) == 0 {
					p.done = append(p.done, "restart")
					p.stop()
					restarted := open(t, p.address, "not used")
					p.app = restarted
					p.compare()
				}
			}
		})
	}
}
