package tests

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"hearth/src/rules"
)

// The model is the whole home once more, worked out from RULES.md alone and as plainly as possible. Its
// moments are seconds since 1970, and its temperatures and limits are in tenths.

const (
	slot   = 30 * 60
	hour   = 60 * 60
	day    = 24 * hour
	washes = 90 * 60
)

var berlin = func() *time.Location {
	found, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		panic(err)
	}
	return found
}()

// Rules 22, 23 and 24, by the hour in Berlin.
var (
	outside = []int{5, 5, 4, 4, 4, 4, 4, 5, 6, 7, 9, 10, 11, 12, 12, 12, 11, 10, 9, 8, 7, 6, 6, 5}
	damp    = []int{0, 0, 0, 0, 0, 0, 4, 8, 5, 2, 0, 0, 0, 0, 0, 0, 0, 1, 3, 4, 3, 2, 1, 0}
	rest    = []int{60, 60, 60, 60, 60, 60, 60, 250, 250, 90, 90, 90, 90, 90, 90, 90, 90, 90, 330, 330, 330, 150, 150, 150}
)

// condition is how a device is, or what it last reported. A kind uses only its own fields.
type condition struct {
	target, temperature, humidity int
	energy, measured              int64
	on                            bool
	brightness                    int
	locked, open, water           bool
	washing                       string
	started, ends, left           int64
}

type reading struct {
	id                    int
	device                *device
	at, received          int64
	temperature, humidity int
	energy                int64
}

type device struct {
	id, name, room, kind string
	humidity             int
	battery, toldBattery int
	online               bool
	lost, reported       int64
	real, told           condition
	unsent               []*reading
	last                 *reading
	waiting              *order
}

type order struct {
	id           int
	device       *device
	action, by   string
	values       record
	status       string
	asked, ended int64
}

type watch struct {
	id, minutes    int
	name, deviceID string
	measure, event string
	limit          int
	above          bool
	off            map[*device]bool
}

type away struct {
	from, until int64
	target      int
	running     bool
	back        map[*device]int
}

type sent struct {
	key   string
	at    int64
	value record
}

type model struct {
	start, now  int64
	days        []int64
	devices     []*device
	readings    []*reading
	orders      []*order
	watches     []*watch
	away        *away
	events      []record
	alerts      []record
	topics      map[string][]sent
	numbers     map[string]int
	tenthsOfWs  int64
	firstEnergy int64
}

func moment(text string) int64 {
	read, err := time.Parse(time.RFC3339, text)
	if err != nil {
		panic(err)
	}
	return read.Unix()
}

func stamp(at int64) string { return time.Unix(at, 0).In(berlin).Format(time.RFC3339) }

func stampOr(at int64, there bool) any {
	if !there {
		return nil
	}
	return stamp(at)
}

func berlinHour(at int64) int { return time.Unix(at, 0).In(berlin).Hour() }

func tenths(value any) int {
	switch given := value.(type) {
	case int:
		return given * 10
	case float64:
		if given < 0 {
			return int(given*10 - 0.5)
		}
		return int(given*10 + 0.5)
	}
	panic(fmt.Sprintf("%v is no number", value))
}

func degrees(value int) float64 { return float64(value) / 10 }

// modelOf plays some starting data, as it was read from JSON.
func modelOf(t *testing.T, data record) *model {
	t.Helper()
	m := &model{topics: map[string][]sent{}, numbers: map[string]int{}}
	m.start = moment(data["start"].(string))
	m.now = m.start
	for _, used := range data["days"].([]any) {
		m.days = append(m.days, int64(used.(float64)))
	}
	for at, one := range list(data, "devices") {
		m.devices = append(m.devices, m.begun(at+1, one))
	}
	m.measure()
	for _, act := range list(data, "acts") {
		m.forward(moment(act["at"].(string)))
		if code := m.act(act); code != "" {
			t.Fatalf("the model refuses %v with %s", act, code)
		}
	}
	m.forward(moment(data["now"].(string)))
	return m
}

func (m *model) begun(number int, given record) *device {
	d := &device{id: fmt.Sprintf("dv_%d", number), online: true, reported: m.now, battery: -1}
	d.name, d.room, d.kind = given["name"].(string), given["room"].(string), given["kind"].(string)
	if battery, has := given["battery"].(float64); has {
		d.battery = int(battery)
	}
	d.toldBattery = d.battery
	switch d.kind {
	case "thermostat":
		d.real.temperature, d.real.target = tenths(given["temperature"]), tenths(given["target"])
		d.humidity = int(given["humidity"].(float64))
	case "light":
		d.real.on, d.real.brightness = given["on"].(bool), int(given["brightness"].(float64))
	case "lock":
		d.real.locked = given["locked"].(bool)
	case "meter":
		m.firstEnergy = int64(given["energy_wh"].(float64))
	case "washing_machine":
		d.real.washing = "idle"
	}
	d.told = d.real
	return d
}

func (m *model) next(kind string) int {
	m.numbers[kind]++
	return m.numbers[kind]
}

func (m *model) find(id string) *device {
	for _, d := range m.devices {
		if d.id == id {
			return d
		}
	}
	return nil
}

func (m *model) kind(kind string) []*device {
	found := []*device{}
	for _, d := range m.devices {
		if d.kind == kind {
			found = append(found, d)
		}
	}
	return found
}

// Time, rules 21 to 25.

// due is the next moment at which something is due, or the end.
func (m *model) due(end int64) int64 {
	next := min(end, (m.now/slot+1)*slot)
	for _, o := range m.orders {
		if o.status == "waiting" {
			next = min(next, o.asked+hour)
		}
	}
	for _, d := range m.kind("washing_machine") {
		if d.real.washing == "running" {
			next = min(next, d.real.ends)
		}
	}
	if m.away != nil {
		if m.away.running {
			next = min(next, m.away.until)
		} else {
			next = min(next, m.away.from)
		}
	}
	return next
}

func (m *model) forward(end int64) {
	for m.now < end {
		next := m.due(end)
		m.count(next - m.now)
		m.now = next
		if m.now%slot == 0 {
			m.air()
			m.measure()
		}
		for _, o := range m.orders {
			if o.status == "waiting" && m.now == o.asked+hour {
				m.end(o, "failed")
			}
		}
		for _, d := range m.kind("washing_machine") {
			if d.real.washing == "running" && m.now == d.real.ends {
				d.real.washing, d.real.started, d.real.ends = "idle", 0, 0
				m.report(d, "device")
			}
		}
		if m.away != nil && m.away.running && m.now == m.away.until {
			m.endAway()
		} else if m.away != nil && !m.away.running && m.now == m.away.from {
			m.beginAway()
		}
	}
}

// count adds what is used in so many seconds of one hour, in tenths of a watt second.
func (m *model) count(seconds int64) {
	power := rest[berlinHour(m.now)] * 10
	for _, d := range m.devices {
		if d.kind == "light" && d.real.on {
			power += d.real.brightness
		}
		if d.real.washing == "running" {
			power += 6000
		}
	}
	m.tenthsOfWs += int64(power) * seconds
}

func towards(from, to, step int) int {
	if from < to {
		return min(from+step, to)
	}
	return max(from-step, to)
}

func (m *model) air() {
	for _, d := range m.kind("thermostat") {
		windy := slices.ContainsFunc(m.kind("window_contact"), func(w *device) bool { return w.room == d.room && w.real.open })
		now := &d.real
		switch {
		case windy:
			now.temperature = towards(now.temperature, outside[berlinHour(m.now)]*10, 10)
		case now.temperature < now.target:
			now.temperature = towards(now.temperature, now.target, 4)
			m.tenthsOfWs += 10 * hour * 10
		default:
			now.temperature = towards(now.temperature, now.target, 2)
		}
	}
}

func (m *model) measure() {
	for _, d := range m.devices {
		if d.kind != "thermostat" && d.kind != "meter" {
			continue
		}
		r := &reading{id: m.next("rd"), device: d, at: m.now, temperature: d.real.temperature}
		if d.kind == "thermostat" {
			r.humidity = min(100, d.humidity+damp[berlinHour(m.now)])
		} else {
			r.energy = m.firstEnergy + m.tenthsOfWs/(10*hour)
		}
		d.last = r
		if d.online {
			m.receive(r)
			continue
		}
		d.unsent = append(d.unsent, r)
		if len(d.unsent) > 48 {
			d.unsent = d.unsent[1:]
		}
	}
}

// Readings and events, rules 9 to 13.

func (r *reading) shown() record {
	shown := record{
		"id": fmt.Sprintf("rd_%d", r.id), "device_id": r.device.id, "device": r.device.name, "room": r.device.room,
		"measured_at": stamp(r.at),
	}
	if r.device.kind == "meter" {
		shown["energy_wh"] = r.energy
	} else {
		shown["temperature"], shown["humidity"] = degrees(r.temperature), r.humidity
	}
	return shown
}

// tenfold is a measure as alert rules compare it.
func (r *reading) tenfold(measure string) int64 {
	switch measure {
	case "temperature":
		return int64(r.temperature)
	case "humidity":
		return int64(r.humidity) * 10
	}
	return r.energy * 10
}

func (m *model) publish(topic string, d *device, value record) {
	m.topics[topic] = append(m.topics[topic], sent{d.id, m.now, value})
}

func (m *model) receive(r *reading) {
	d := r.device
	r.received = m.now
	m.readings = append(m.readings, r)
	d.reported = m.now
	d.told.temperature, d.told.humidity, d.told.energy, d.told.measured = r.temperature, r.humidity, r.energy, r.at
	m.publish(rules.Readings, d, r.shown())
	for _, w := range m.watches {
		if !w.watches(d) || w.measure == "" {
			continue
		}
		if !w.beyond(r) {
			w.off[d] = false
		} else if r.at == m.now && !w.off[d] && m.lasted(w, r) {
			w.off[d] = true
			m.alert(w, d, fmt.Sprintf("rd_%d", r.id))
		}
	}
}

// tell makes one event from what the device last reported.
func (m *model) tell(d *device, name, by string) {
	if name != "device_lost" {
		d.reported = m.now
	}
	id := fmt.Sprintf("ev_%d", m.next("ev"))
	event := record{
		"id": id, "type": name, "device_id": d.id, "device": d.name, "room": d.room, "at": stamp(m.now), "by": by,
		"state": d.told.shown(d.kind),
	}
	m.events = append(m.events, event)
	m.publish(rules.Events, d, event)
	for _, w := range m.watches {
		if w.event == name && w.watches(d) {
			m.alert(w, d, id)
		}
	}
}

// report tells of each thing that is not as it was last reported, when the device can be reached. All
// events told together carry the state after the last of them: RULES.md leaves this open.
func (m *model) report(d *device, by string) {
	if !d.online {
		return
	}
	before, now := d.told, d.real
	now.temperature, now.humidity, now.energy, now.measured = before.temperature, before.humidity, before.energy, before.measured
	d.told = now
	if d.toldBattery != d.battery {
		d.toldBattery = d.battery
		m.tell(d, "battery_low", "device")
	}
	for _, one := range []struct {
		told bool
		name string
		by   string
	}{
		{before.target != now.target, "target_changed", by},
		{before.on != now.on || before.brightness != now.brightness, "light_changed", by},
		{before.locked && !now.locked, "unlocked", by},
		{!before.open && now.open, "opened", by},
		{before.open && !now.open, "closed", by},
		{!before.locked && now.locked, "locked", by},
		{!before.water && now.water, "water_found", "device"},
		{before.water && !now.water, "water_gone", "device"},
	} {
		if one.told {
			m.tell(d, one.name, one.by)
		}
	}
	if before.washing != now.washing || before.started != now.started {
		m.tellWashing(d, before, by)
	}
}

func (m *model) tellWashing(d *device, before condition, by string) {
	switch {
	case d.told.washing == "idle":
		m.tell(d, "washing_done", "device")
	case d.told.washing == "paused":
		m.tell(d, "washing_paused", by)
	case before.washing == "paused":
		m.tell(d, "washing_resumed", by)
	default:
		m.tell(d, "washing_started", by)
	}
}

func (m *model) comeBack(d *device) {
	d.online, d.lost = true, 0
	m.tell(d, "device_back", "device")
	kept := d.unsent
	d.unsent = nil
	for _, r := range kept {
		m.receive(r)
	}
	m.report(d, "hand")
	if d.waiting != nil {
		m.carryOut(d.waiting)
	}
}

func (c condition) shown(kind string) record {
	switch kind {
	case "thermostat":
		return record{
			"target": degrees(c.target), "temperature": degrees(c.temperature), "humidity": c.humidity, "measured_at": stamp(c.measured),
		}
	case "light":
		return record{"on": c.on, "brightness": c.brightness}
	case "lock":
		return record{"locked": c.locked, "door_open": c.open}
	case "water_sensor":
		return record{"water": c.water}
	case "window_contact":
		return record{"open": c.open}
	case "meter":
		return record{"energy_wh": c.energy, "measured_at": stamp(c.measured)}
	}
	shown := record{"washing": c.washing, "started_at": nil, "ends_at": nil, "seconds_left": nil}
	if c.washing != "idle" {
		shown["started_at"] = stamp(c.started)
	}
	if c.washing == "running" {
		shown["ends_at"] = stamp(c.ends)
	}
	if c.washing == "paused" {
		shown["seconds_left"] = c.left
	}
	return shown
}

// Commands, rules 1 to 8.

var actions = map[string][]string{
	"thermostat": {"set_target"}, "light": {"set_light"}, "lock": {"lock", "unlock"}, "washing_machine": {"pause", "resume"},
	"water_sensor": {}, "window_contact": {}, "meter": {},
}

func (m *model) end(o *order, status string) {
	o.status, o.ended = status, m.now
	if o.device.waiting == o {
		o.device.waiting = nil
	}
}

// can says whether the device's real state allows an action. Pausing a paused washing machine, and
// resuming a running one, is taken to follow rule 6 and not rule 7.
func (d *device) can(action string) bool {
	switch action {
	case "lock":
		return !d.real.open
	case "pause":
		return d.real.washing == "running"
	case "resume":
		return d.real.washing == "paused"
	}
	return true
}

func (m *model) carryOut(o *order) {
	d := o.device
	if !d.can(o.action) {
		m.end(o, "failed")
		return
	}
	real := &d.real
	switch o.action {
	case "set_target":
		real.target = tenths(o.values["target"])
	case "set_light":
		if on, given := o.values["on"].(bool); given {
			real.on = on
		}
		if o.values["brightness"] != nil {
			real.brightness = tenths(o.values["brightness"]) / 10
		}
	case "lock", "unlock":
		real.locked = o.action == "lock"
	case "pause":
		real.washing, real.left, real.ends = "paused", real.ends-m.now, 0
	case "resume":
		real.washing, real.ends, real.left = "running", m.now+real.left, 0
	}
	m.end(o, "done")
	m.report(d, "command")
}

func (m *model) command(d *device, action, by string, values record) string {
	if !slices.Contains(actions[d.kind], action) {
		return "cannot_do"
	}
	if d.online && !d.can(action) {
		return "not_now"
	}
	o := &order{id: m.next("cm"), device: d, action: action, by: by, values: values, status: "waiting", asked: m.now}
	m.orders = append(m.orders, o)
	if d.online {
		m.carryOut(o)
		return ""
	}
	if d.waiting != nil {
		m.end(d.waiting, "replaced")
	}
	d.waiting = o
	return ""
}

func (o *order) shown() record {
	return record{
		"id": fmt.Sprintf("cm_%d", o.id), "device_id": o.device.id, "device": o.device.name, "action": o.action,
		"target": o.values["target"], "on": o.values["on"], "brightness": o.values["brightness"], "by": o.by, "status": o.status,
		"asked_at": stamp(o.asked), "waits_until": stampOr(o.asked+hour, o.status == "waiting"),
		"ended_at": stampOr(o.ended, o.status != "waiting"),
	}
}

// The away period, rules 26 to 29.

func (m *model) sendAll(target func(d *device) int) {
	for _, d := range m.kind("thermostat") {
		m.command(d, "set_target", "away", record{"target": degrees(target(d))})
	}
}

func (m *model) beginAway() {
	m.away.running, m.away.back = true, map[*device]int{}
	for _, d := range m.kind("thermostat") {
		m.away.back[d] = d.told.target
	}
	m.sendAll(func(*device) int { return m.away.target })
}

func (m *model) endAway() {
	back := m.away.back
	m.away = nil
	m.sendAll(func(d *device) int { return back[d] })
}

func (m *model) setAway(from, until int64, target int) string {
	running := m.away != nil && m.away.running
	if until <= from || until-from > 366*day || !running && from < m.now || running && (from != m.away.from || until <= m.now) {
		return "bad_time"
	}
	if running {
		changed := m.away.target != target
		m.away.until, m.away.target = until, target
		if changed {
			m.sendAll(func(*device) int { return target })
		}
		return ""
	}
	m.away = &away{from: from, until: until, target: target}
	if from == m.now {
		m.beginAway()
	}
	return ""
}

func (m *model) awayShown() any {
	if m.away == nil {
		return nil
	}
	back, state := []record{}, "planned"
	if m.away.running {
		state = "running"
		for _, d := range m.kind("thermostat") {
			back = append(back, record{"device_id": d.id, "device": d.name, "target": degrees(m.away.back[d])})
		}
	}
	return record{
		"from": stamp(m.away.from), "until": stamp(m.away.until), "target": degrees(m.away.target), "state": state, "back_to": back,
	}
}

// Alerts, rules 30 to 37.

var measures = map[string][]string{"thermostat": {"temperature", "humidity"}, "meter": {"energy_wh"}}

var told = map[string][]string{
	"lock":            {"opened", "closed", "locked", "unlocked", "battery_low", "device_lost", "device_back"},
	"window_contact":  {"opened", "closed", "battery_low", "device_lost", "device_back"},
	"thermostat":      {"target_changed", "battery_low", "device_lost", "device_back"},
	"light":           {"light_changed", "device_lost", "device_back"},
	"water_sensor":    {"water_found", "water_gone", "battery_low", "device_lost", "device_back"},
	"washing_machine": {"washing_started", "washing_paused", "washing_resumed", "washing_done", "device_lost", "device_back"},
	"meter":           {"device_lost", "device_back"},
}

func (w *watch) watches(d *device) bool {
	if w.deviceID != "" && w.deviceID != d.id {
		return false
	}
	return w.event != "" || slices.Contains(measures[d.kind], w.measure)
}

func (w *watch) beyond(r *reading) bool {
	value := r.tenfold(w.measure)
	return w.above && value > int64(w.limit) || !w.above && value < int64(w.limit)
}

// lasted says whether all readings back to one at least so many minutes earlier are beyond the limit.
func (m *model) lasted(w *watch, last *reading) bool {
	for at := len(m.readings) - 1; at >= 0; at-- {
		r := m.readings[at]
		if r.device != last.device {
			continue
		}
		if !w.beyond(r) {
			return false
		}
		if r.at <= last.at-int64(w.minutes)*60 {
			return true
		}
	}
	return false
}

func (m *model) alert(w *watch, d *device, cause string) {
	alert := record{
		"id": fmt.Sprintf("al_%d", m.next("al")), "rule_id": fmt.Sprintf("ru_%d", w.id), "rule": w.name,
		"device_id": d.id, "device": d.name, "room": d.room, "at": stamp(m.now), "cause": cause,
	}
	m.publish(rules.Alerts, d, alert)
	listed := record{"seen_at": nil}
	for name, value := range alert {
		listed[name] = value
	}
	m.alerts = append(m.alerts, listed)
}

func (m *model) addRule(given record) string {
	w := &watch{name: given["name"].(string), off: map[*device]bool{}}
	w.deviceID, _ = given["device_id"].(string)
	w.event, _ = given["event"].(string)
	w.measure, _ = given["measure"].(string)
	if w.measure != "" {
		w.minutes = tenths(given["minutes"]) / 10
		limit := given["below"]
		if given["above"] != nil {
			w.above, limit = true, given["above"]
		}
		w.limit = tenths(limit)
	}
	if w.deviceID != "" {
		d := m.find(w.deviceID)
		if d == nil {
			return "not_found"
		}
		if w.event != "" && !slices.Contains(told[d.kind], w.event) || w.measure != "" && !slices.Contains(measures[d.kind], w.measure) {
			return "cannot_do"
		}
		// battery_low needs a battery.
		if w.event == "battery_low" && d.battery < 0 {
			return "cannot_do"
		}
	}
	w.id = m.next("ru")
	m.watches = append(m.watches, w)
	return ""
}

func (w *watch) shown() record {
	shown := record{
		"id": fmt.Sprintf("ru_%d", w.id), "name": w.name, "device_id": nil, "measure": nil, "above": nil, "below": nil,
		"minutes": nil, "event": nil,
	}
	if w.deviceID != "" {
		shown["device_id"] = w.deviceID
	}
	if w.event != "" {
		shown["event"] = w.event
		return shown
	}
	shown["measure"], shown["minutes"] = w.measure, w.minutes
	shown[map[bool]string{true: "above", false: "below"}[w.above]] = degrees(w.limit)
	return shown
}

// act does one act in the form of the starting data, and gives the code it is refused with, or "".
func (m *model) act(act record) string {
	switch act["do"] {
	case "away":
		return m.setAway(moment(act["from"].(string)), moment(act["until"].(string)), tenths(act["target"]))
	case "end_away":
		if m.away == nil {
			return "not_found"
		}
		if !m.away.running {
			m.away = nil
			return ""
		}
		m.endAway()
		return ""
	case "add_rule":
		return m.addRule(act)
	case "delete_rule":
		before := len(m.watches)
		m.watches = slices.DeleteFunc(m.watches, func(w *watch) bool { return fmt.Sprintf("ru_%d", w.id) == act["id"] })
		if len(m.watches) == before {
			return "not_found"
		}
		return ""
	case "seen":
		for _, alert := range m.alerts {
			if alert["id"] == act["id"] {
				if alert["seen_at"] == nil {
					alert["seen_at"] = stamp(m.now)
				}
				return ""
			}
		}
		return "not_found"
	}
	d := m.find(act["device"].(string))
	if d == nil {
		return "not_found"
	}
	if act["do"] == "command" {
		values := record{}
		for _, name := range []string{"target", "on", "brightness"} {
			if act[name] != nil {
				values[name] = act[name]
			}
		}
		return m.command(d, act["action"].(string), "user", values)
	}
	return m.happen(d, act["do"].(string), act["target"])
}

var happens = map[string][]string{
	"water": {"water_sensor"}, "dry": {"water_sensor"}, "opened": {"lock", "window_contact"}, "closed": {"lock", "window_contact"},
	"locked": {"lock"}, "unlocked": {"lock"}, "turned": {"thermostat"}, "washing_started": {"washing_machine"},
	"reading_twice": {"thermostat", "meter"},
}

func (m *model) happen(d *device, name string, target any) string {
	kinds, narrow := happens[name]
	if narrow && !slices.Contains(kinds, d.kind) || name == "battery_low" && d.battery < 0 {
		return "cannot_do"
	}
	real := &d.real
	var refused bool
	var change func()
	switch name {
	case "water", "dry":
		refused, change = real.water == (name == "water"), func() { real.water = name == "water" }
	case "opened":
		refused, change = real.open, func() { real.locked, real.open = false, true }
	case "closed":
		refused, change = !real.open, func() { real.open = false }
	case "locked":
		refused, change = real.locked || real.open, func() { real.locked = true }
	case "unlocked":
		refused, change = !real.locked, func() { real.locked = false }
	case "turned":
		change = func() { real.target = tenths(target) }
	case "washing_started":
		refused = real.washing != "idle"
		change = func() { real.washing, real.started, real.ends = "running", m.now, m.now+washes }
	case "battery_low":
		refused, change = d.battery <= 15, func() { d.battery = 10 }
	case "offline":
		refused, change = !d.online, func() {
			m.tell(d, "device_lost", "device")
			d.online, d.lost = false, m.now
		}
	case "online":
		refused, change = d.online, func() { m.comeBack(d) }
	case "reading_twice":
		refused, change = !d.online, func() {
			d.reported = m.now
			m.publish(rules.Readings, d, d.last.shown())
		}
	}
	if refused {
		return "not_now"
	}
	change()
	m.report(d, "hand")
	return ""
}

func (d *device) shown() record {
	shown := record{
		"id": d.id, "name": d.name, "room": d.room, "kind": d.kind, "online": d.online, "offline_since": stampOr(d.lost, !d.online),
		"battery": nil, "reported_at": stamp(d.reported), "state": d.told.shown(d.kind), "commands": actions[d.kind],
		"waiting_command": nil,
	}
	if d.battery >= 0 {
		shown["battery"] = d.toldBattery
	}
	if d.waiting != nil {
		shown["waiting_command"] = d.waiting.shown()
	}
	return shown
}
