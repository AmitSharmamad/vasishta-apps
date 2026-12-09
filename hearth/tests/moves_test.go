package tests

import (
	"testing"

	"hearth/src/rules"
)

func (a *app) temperatures(from, to string) []any {
	a.t.Helper()
	return pick(list(a.history(thermostat, "temperature", "reading", from, to), "points"), "value")
}

func TestRule21TheAirMovesTowardsTheTargetAndNotPastIt(t *testing.T) {
	a := start(t)
	a.command(thermostat, "set_target", record{"target": 21})
	a.forward(at("11:00"))
	expect(t, a.temperatures(at("09:00"), at("12:00")), []any{20, 20.4, 20.8, 21, 21})
	// Three moves up cost 10 Wh each, also the last and shorter one.
	expect(t, a.state(meter)["energy_wh"], 1000+180+30)
	a.command(thermostat, "set_target", record{"target": 20.5})
	a.forward(at("13:00"))
	expect(t, a.temperatures(at("11:30"), at("14:00")), []any{20.8, 20.6, 20.5, 20.5})
	expect(t, a.state(meter)["energy_wh"], 1000+360+30)
}

// Outside it is 7 from 9 to 10, 9 from 10 and 10 from 11.
func TestRule21And22AnOpenWindowInTheRoom(t *testing.T) {
	data := large(at("09:00"))
	data["devices"].([]record)[0]["temperature"] = 9.6
	a := open(t, newDatabase(t), data)
	a.happen("opened", window)
	// The way goes over a window that really is open, whatever is known of it.
	a.happen("offline", window)
	a.forward(at("11:30"))
	expect(t, a.temperatures(at("09:00"), at("12:00")), []any{9.6, 8.6, 9, 9, 10, 10})
	// The other room has no window. It is heated five times, and the pump used 50 Wh there and none here.
	expect(t, a.state("dv_8")["temperature"], 19.3)
	expect(t, a.state(meter)["energy_wh"], 1000+225+8+50)
	a.happen("closed", window)
	a.forward(at("12:00"))
	expect(t, a.state(thermostat)["temperature"], 10.4)
}

func TestRule23Humidity(t *testing.T) {
	a := open(t, newDatabase(t), large("2027-03-23T00:00:00+01:00"))
	a.forward("2027-03-24T00:00:00+01:00")
	from, to := moment("2027-03-23T00:00:00+01:00"), moment("2027-03-24T00:00:00+01:00")
	for id, own := range map[string]int{thermostat: 50, "dv_8": 95} {
		want := []int{}
		for _, more := range damp {
			want = append(want, min(100, own+more))
		}
		points := list(a.call("GET", historyPath(id, "humidity", "hour", from, to), nil), "points")
		expect(t, pick(points, "highest"), want)
		expect(t, pick(points, "lowest"), want)
	}
}

func TestRule24TheRestOfTheFlatByTheHour(t *testing.T) {
	a := open(t, newDatabase(t), largeWithoutUse("2027-03-23T00:00:00+01:00"))
	a.forward("2027-03-24T00:00:00+01:00")
	points := list(a.history(meter, "energy_wh", "hour", "2027-03-23T00:00:00+01:00", "2027-03-24T00:00:00+01:00"), "points")
	expect(t, pick(points, "used_wh"), rest)
}

// largeWithoutUse is the small home, where nothing is on and nothing has to be heated.
func largeWithoutUse(begin string) record {
	data := small()
	data["start"], data["now"] = begin, begin
	return data
}

// A light at 33 percent uses 3.3 W: 1.65 Wh in half an hour. The parts of a Wh add up.
func TestRule24LightsAndThePartOfAWh(t *testing.T) {
	a := start(t)
	a.command(light, "set_light", record{"on": true, "brightness": 33})
	// It counts what really is, also when nothing is known of it.
	a.happen("offline", light)
	a.forward(at("11:00"))
	values := pick(list(a.history(meter, "energy_wh", "reading", at("09:00"), at("12:00")), "points"), "value")
	expect(t, values, []int{1000, 1046, 1093, 1139, 1186})
	a.happen("online", light)
	a.command(light, "set_light", record{"on": false})
	a.forward(at("12:00"))
	// 6.6 Wh so far, and then none.
	expect(t, a.state(meter)["energy_wh"], 1000+270+6)
}

func TestRule24TheWashingMachine(t *testing.T) {
	a := start(t)
	a.happen("washing_started", washing)
	a.forward(at("09:10"))
	a.command(washing, "pause", nil)
	a.forward(at("09:30"))
	expect(t, a.state(meter)["energy_wh"], 1000+45+100)
	a.command(washing, "resume", nil)
	a.happen("offline", washing)
	a.forward(at("14:00"))
	expect(t, a.state(meter)["energy_wh"], 1000+450+900)
}

// At 10:00 a reading is due, a command fails, the washing is done and the away period begins.
func TestRule25TheOrderAtOneMoment(t *testing.T) {
	a := start(t)
	a.forward(at("09:00"))
	a.call("POST", "/rules", record{"name": "Done", "event": "washing_done"})
	a.call("PUT", "/away", record{"from": at("10:30"), "until": at("11:30"), "target": 25})
	a.happen("washing_started", washing)
	a.happen("offline", light)
	a.forward(at("09:30"))
	a.command(light, "set_light", record{"on": true})
	a.forward(at("10:30"))
	events := a.events("")[:2]
	expect(t, pick(events, "type"), []string{"target_changed", "washing_done"})
	// The reading of 10:30 was taken before the away period set the target, so the air moved only at 11:00.
	expect(t, events[0]["state"], record{"target": 25, "temperature": 20, "humidity": 50, "measured_at": at("10:30")})
	expect(t, a.commands("?status=failed")[0]["ended_at"], at("10:30"))
	a.forward(at("11:30"))
	expect(t, a.temperatures(at("10:30"), at("12:00")), []any{20, 20.4, 20.8})
	expect(t, a.state(thermostat)["target"], 20)
	last := topic(t, rules.Events)
	expect(t, last[len(last)-1].value["state"].(record)["temperature"], 20.8)
}

// A command that fails at the moment the away period sends its own is failed, not replaced.
func TestRule25ACommandFailsBeforeTheAwayPeriodBegins(t *testing.T) {
	a := start(t)
	a.happen("offline", thermostat)
	a.command(thermostat, "set_target", record{"target": 24})
	a.call("PUT", "/away", record{"from": at("10:00"), "until": at("12:00"), "target": 15})
	a.forward(at("10:00"))
	expect(t, pick(a.commands(""), "status"), []string{"waiting", "failed"})
	expect(t, pick(a.commands(""), "by"), []string{"away", "user"})
}

func TestARequestComesAfterAllThatIsDue(t *testing.T) {
	a := start(t)
	a.happen("washing_started", washing)
	a.forward(at("10:30"))
	a.refused(409, "not_now", "POST", commandsOf(washing), record{"action": "pause"})
	a.command(thermostat, "set_target", record{"target": 25})
	expect(t, a.state(thermostat)["temperature"], 20)
}
