package rules

import (
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"testing"

	"pgregory.net/rapid"
)

// The small home begins on the night before the clocks change.
const beginning Moment = 1806127200 // 2027-03-27T07:00:00+01:00

func small() *Home {
	home, err := Begin(Beginning{Start: beginning, Name: "Small flat", Devices: []NewDevice{
		{Name: "One", Room: "Room", Kind: Thermostat, Battery: 80, Temperature: 200, Target: 200, Humidity: 50},
		{Name: "Two", Room: "Hall", Kind: Thermostat, Battery: 80, Temperature: 180, Target: 170, Humidity: 95},
		{Name: "Window", Room: "Room", Kind: WindowContact, Battery: 80},
		{Name: "Light", Room: "Room", Kind: Light, Brightness: 50},
		{Name: "Lock", Room: "Hall", Kind: Lock, Battery: 80, Locked: true},
		{Name: "Sensor", Room: "Hall", Kind: WaterSensor, Battery: 80},
		{Name: "Washing machine", Room: "Hall", Kind: WashingMachine},
		{Name: "Meter", Room: "Hall", Kind: Meter, EnergyWh: 1000},
	}})
	if err != nil {
		panic(err)
	}
	return home
}

// deed is something done at a moment after the beginning; the same deed can be done to two homes.
type deed struct {
	at  Moment
	act func(*Home) error
}

func deeds(t *rapid.T) []deed {
	devices := small().Devices
	half := rapid.Custom(func(t *rapid.T) Tenths { return Tenths(rapid.IntRange(10, 60).Draw(t, "target") * 5) })
	device := rapid.Custom(func(t *rapid.T) string { return numbered("dv", rapid.IntRange(1, 8).Draw(t, "device")) })
	gap := rapid.OneOf(rapid.Just(0), rapid.IntRange(1, 4000), rapid.Just(1800), rapid.Just(3600), rapid.IntRange(1, 100000))
	at := beginning
	return rapid.SliceOfN(rapid.Custom(func(t *rapid.T) deed {
		at += Moment(gap.Draw(t, "gap"))
		one := deed{at: at}
		sorts := []string{"happen", "happen", "line", "command", "command", "away", "end", "rule", "unrule", "see"}
		switch rapid.SampledFrom(sorts).Draw(t, "kind") {
		case "happen":
			name := rapid.SampledFrom(Happenings).Draw(t, "name")
			fits := slices.DeleteFunc(slices.Clone(devices), func(d Device) bool { return !canHappen(name, &d) })
			what := Happening{name, rapid.SampledFrom(fits).Draw(t, "device").ID, half.Draw(t, "target")}
			one.act = func(h *Home) error { return h.Happen(what) }
		case "line":
			what := Happening{Name: rapid.SampledFrom([]string{Offline, Online}).Draw(t, "name"), DeviceID: device.Draw(t, "device")}
			one.act = func(h *Home) error { return h.Happen(what) }
		case "command":
			action, target := rapid.SampledFrom(Actions).Draw(t, "action"), half.Draw(t, "target")
			fits := slices.DeleteFunc(slices.Clone(devices), func(d Device) bool { return !slices.Contains(kinds[d.Kind].actions, action) })
			id := rapid.SampledFrom(fits).Draw(t, "device").ID
			on, bright := rapid.Bool().Draw(t, "on"), rapid.IntRange(1, 100).Draw(t, "bright")
			order := Order{action, &target, &on, &bright}
			one.act = func(h *Home) error { _, err := h.Command(id, order, User); return err }
		case "away":
			from, long := Moment(rapid.IntRange(0, 9000).Draw(t, "from")), Moment(rapid.IntRange(1, 90000).Draw(t, "long"))
			target := half.Draw(t, "target")
			one.act = func(h *Home) error {
				if h.Away != nil && h.Away.Running {
					return h.SetAway(h.Away.From, h.Now+long, target)
				}
				return h.SetAway(h.Now+from, h.Now+from+long, target)
			}
		case "end":
			one.act = (*Home).EndAway
		case "rule":
			rule := newRule(t)
			one.act = func(h *Home) error { _, err := h.AddRule(rule); return err }
		case "see":
			id := numbered("al", rapid.IntRange(1, 5).Draw(t, "alert"))
			one.act = func(h *Home) error { _, err := h.See(id); return err }
		case "unrule":
			id := numbered("ru", rapid.IntRange(1, 3).Draw(t, "rule"))
			one.act = func(h *Home) error { return h.DeleteRule(id) }
		}
		return one
	}), 1, 40).Draw(t, "deeds")
}

func newRule(t *rapid.T) NewRule {
	rule := NewRule{Name: "Rule"}
	if rapid.Bool().Draw(t, "on an event") {
		event := rapid.SampledFrom(EventTypes).Draw(t, "event")
		rule.Event = &event
		return rule
	}
	measure, minutes := Temperature, rapid.SampledFrom([]int{0, 1, 30, 45, 60, 120}).Draw(t, "minutes")
	limit := Tenths(rapid.IntRange(150, 250).Draw(t, "limit"))
	rule.Measure, rule.Minutes, rule.Above = &measure, &minutes, &limit
	if rapid.Bool().Draw(t, "below") {
		rule.Above, rule.Below = nil, &limit
	}
	return rule
}

// line is a home that is changed as the store does it: on a copy, thrown away when refused.
type line struct {
	home *Home
	told []Record
}

func (l *line) write(act func(*Home) error) error {
	copied := l.home.Copy()
	if err := act(copied); err != nil {
		return err
	}
	l.told, copied.Told = append(l.told, copied.Told...), nil
	l.home = copied
	return nil
}

func (l *line) forward(t *rapid.T, to Moment) {
	if err := l.write(func(h *Home) error { return h.Forward(to) }); err != nil {
		t.Fatal(err)
	}
}

func (l *line) text(t *rapid.T) string {
	text, err := json.Marshal([]any{l.home, l.home.Events, l.home.Readings, l.told})
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// Going through the time in one step or in many gives the same, and what must always hold does.
func TestRandomDays(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		first := small()
		told := first.Told
		first.Told = nil
		far, near := &line{first, told}, &line{first.Copy(), slices.Clone(told)}
		near.home.Events, near.home.Readings = nil, map[string][]Reading{}
		for _, one := range told {
			near.home.Remember(one.Body.(Reading))
		}
		lives := map[string]*life{}
		all := deeds(t)
		for _, one := range append(all, deed{all[len(all)-1].at + day, func(*Home) error { return nil }}) {
			far.forward(t, one.at)
			for near.home.Now < one.at {
				near.forward(t, min(near.home.Now+Moment(rapid.IntRange(1, 20000).Draw(t, "step")), one.at))
			}
			old := *far
			before := old.text(t)
			refused := far.write(one.act)
			if old.text(t) != before || refused != nil && far.text(t) != before {
				t.Fatal("a change to a copy changed the home, or a refused one did")
			}
			if again := near.write(one.act); !reflect.DeepEqual(again, refused) {
				t.Fatalf("%v, but %v", again, refused)
			}
			holds(t, far.home)
			live(lives, far.home)
		}
		if one, other := far.text(t), near.text(t); one != other {
			t.Fatalf("one step and many differ:\n%s\n%s", one, other)
		}
		recount(t, far)
		rejudge(t, far.home, lives)
	})
}

// holds checks what must always hold between devices and commands.
func holds(t *rapid.T, h *Home) {
	waits := map[string]int{}
	for _, one := range h.Commands {
		if one.Status == waiting {
			waits[one.DeviceID]++
			if h.Now-one.AskedAt >= hour {
				t.Fatalf("%s waited too long", one.ID)
			}
		}
	}
	for _, d := range h.Devices {
		if d.Online() && (d.Reported != d.Really || waits[d.ID] > 0 || len(d.Unsent) > 0) || waits[d.ID] > 1 || len(d.Unsent) > 48 {
			t.Fatalf("%+v with %d waiting", d, waits[d.ID])
		}
		if d.Really.Locked && d.Really.Open {
			t.Fatal("an open door is locked")
		}
	}
}

// recount puts the history together anew from the records alone, the slow way.
func recount(t *rapid.T, l *line) {
	h := l.home
	once := map[string]Reading{}
	last := Moment(0)
	for _, one := range l.told {
		if one.At < last {
			t.Fatal("a record is older than the one before it")
		}
		last = one.At
		if reading, ok := one.Body.(Reading); ok {
			once[reading.ID] = reading
		}
	}
	for _, per := range []string{PerHour, PerDay} {
		from, to := beginning, h.Now.midnight(0)+12*hour
		if per == PerDay {
			from, to = beginning.midnight(1), h.Now.midnight(1)
		}
		if to-from > longest[per]*day || from >= min(to, h.Now) {
			continue
		}
		for _, d := range []string{"dv_1", "dv_8"} {
			measure := map[string]string{"dv_1": Temperature, "dv_8": EnergyWh}[d]
			found, err := h.History(Asked{d, measure, per, from, to})
			if err != nil {
				t.Fatal(err)
			}
			var used int64
			for _, point := range found.Points {
				switch point := point.(type) {
				case Use:
					used += point.UsedWh
				case Weather:
					sameWeather(t, h, once, d, per, point, to)
				}
			}
			if whole, ok := found.Whole.(Use); ok && whole.UsedWh != used {
				t.Fatalf("the points add up to %d, the whole is %d", used, whole.UsedWh)
			}
		}
	}
}

func sameWeather(t *rapid.T, h *Home, once map[string]Reading, device, per string, point Weather, to Moment) {
	ends := point.To
	// The reading of now belongs to the hour or day that goes on or begins now, not to one that ended.
	goesOn := ends == point.From || ends%hour != 0 || per == PerDay && ends != ends.midnight(0)
	if ends == h.Now && h.Now < to && goesOn {
		ends++
	}
	count, sum, wanted := 0, 0.0, 0
	for moment := point.From; moment < ends; moment++ {
		if moment%1800 == 0 {
			wanted++
		}
	}
	for _, one := range once {
		if one.DeviceID == device && one.MeasuredAt >= point.From && one.MeasuredAt < ends {
			count++
			sum += float64(*one.Temperature)
		}
	}
	if point.Readings != count || point.Missing != wanted-count || (point.Average == nil) != (count == 0) {
		t.Fatalf("%+v, not %d of %d", point, count, wanted)
	}
	if count > 0 && int64(*point.Average) != int64(math.Floor(sum/float64(count)+0.5)) {
		t.Fatalf("the average is %s, not %f", *point.Average, sum/float64(count)/10)
	}
}

// life is a rule and the moments between which it was there.
type life struct {
	rule     Rule
	from, to Moment
}

func live(lives map[string]*life, h *Home) {
	for _, one := range h.Rules {
		if lives[one.ID] == nil {
			lives[one.ID] = &life{one, h.Now, latest}
		}
	}
	for id, one := range lives {
		gone := !slices.ContainsFunc(h.Rules, func(rule Rule) bool { return rule.ID == id })
		if gone && one.to == latest {
			one.to = h.Now
		}
	}
}

// rejudge works out from the readings which alerts there should be, by the words of rules 30 to 32.
func rejudge(t *rapid.T, h *Home, lives map[string]*life) {
	raised := map[string]bool{}
	for _, one := range h.Alerts {
		raised[one.RuleID+" "+one.Cause] = true
	}
	for id, one := range lives {
		if one.rule.Measure == nil {
			continue
		}
		for _, device := range []string{"dv_1", "dv_2"} {
			standing := false
			readings := map[Moment]Reading{}
			for _, reading := range h.Readings[device] {
				readings[reading.MeasuredAt] = reading
				beyond := one.rule.beyond(*reading.Temperature)
				standing = standing && beyond
				got := raised[id+" "+reading.ID]
				// At the very moment a rule comes or goes, the order within that moment decides.
				if reading.ReceivedAt != one.from && reading.ReceivedAt != one.to {
					want := reading.ReceivedAt > one.from && reading.ReceivedAt < one.to && !standing &&
						reading.ReceivedAt == reading.MeasuredAt && stays(one.rule, readings, reading.MeasuredAt)
					if got != want {
						t.Fatalf("%+v at %+v: an alert is %v and should be %v", one.rule, reading, got, want)
					}
				}
				standing = standing || got
			}
		}
	}
}

func stays(rule Rule, readings map[Moment]Reading, until Moment) bool {
	for at := until; ; at -= 1800 {
		reading, ok := readings[at]
		if !ok || !rule.beyond(*reading.Temperature) {
			return false
		}
		if until-at >= Moment(*rule.Minutes*60) {
			return true
		}
	}
}
