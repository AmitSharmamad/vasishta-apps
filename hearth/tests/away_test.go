package tests

import (
	"testing"
)

func (a *app) setAway(from, until string, target any) record {
	a.t.Helper()
	return a.call("PUT", "/away", record{"from": from, "until": until, "target": target})
}

func (a *app) away() any {
	a.t.Helper()
	return a.call("GET", "/home", nil)["away"]
}

func TestRule26TheTimesOfAnAwayPeriod(t *testing.T) {
	a := start(t)
	a.forward(at("09:10"))
	now := at("09:10")
	a.unchanged(func() {
		for _, one := range [][2]string{
			{at("09:09:59"), at("12:00")}, {now, now}, {at("12:00"), at("12:00")}, {at("12:00"), at("11:59:59")},
			{now, "2028-03-22T09:10:01+01:00"},
		} {
			a.refused(422, "bad_time", "PUT", "/away", record{"from": one[0], "until": one[1], "target": 16})
		}
		for _, body := range []record{
			{"from": now, "until": at("12:00")}, {"from": now, "target": 16}, {"until": now, "target": 16},
			{"from": now, "until": at("12:00"), "target": 4.5}, {"from": now, "until": at("12:00"), "target": 30.5},
			{"from": now, "until": at("12:00"), "target": 16.2}, {"from": now, "until": at("12:00"), "target": "16"},
			{"from": "2027-03-22T09:10:00", "until": at("12:00"), "target": 16}, {"from": now, "until": "2027-03-22", "target": 16},
			{"from": "2027-03-22T09:10:00.5+01:00", "until": at("12:00"), "target": 16},
			{"from": now, "until": "2100-01-01T00:00:00Z", "target": 16}, {"from": "1999-12-31T00:00:00Z", "until": at("12:00"), "target": 16},
			{"from": now, "until": "2027-02-30T12:00:00Z", "target": 16}, {"from": now, "until": at("12:00"), "target": 16, "state": "running"},
		} {
			a.refused(400, "malformed", "PUT", "/away", body)
		}
	})
	expect(t, a.setAway("2027-03-22T08:20:00Z", "2028-03-22T08:20:00Z", 5), record{
		"from": at("09:20"), "until": "2028-03-22T09:20:00+01:00", "target": 5, "state": "planned", "back_to": []any{},
	})
	expect(t, a.setAway(at("09:10:01"), at("09:10:02"), 30)["state"], "planned")
}

func TestRule27ThermostatsGoDownAndBackByNumber(t *testing.T) {
	a := open(t, newDatabase(t), large(at("09:00")))
	a.setAway(at("10:10"), at("12:10"), 16.5)
	a.forward(at("10:09:59"))
	expect(t, a.commands(""), []any{})
	a.forward(at("10:10"))
	expect(t, pick(a.commands(""), "device_id"), []string{"dv_8", thermostat})
	expect(t, pick(a.commands(""), "by"), []string{"away", "away"})
	expect(t, pick(a.events(""), "by"), []string{"command", "command"})
	expect(t, a.away(), record{
		"from": at("10:10"), "until": at("12:10"), "target": 16.5, "state": "running",
		"back_to": []record{{"device_id": thermostat, "device": "Thermostat", "target": 20}, {"device_id": "dv_8", "device": "Other thermostat", "target": 21.5}},
	})
	// Whatever is changed in between, they go back to what they had.
	a.command(thermostat, "set_target", record{"target": 25})
	a.control("POST", "/happen", record{"name": "turned", "device": "dv_8", "target": 21.5})
	count := len(a.events(""))
	a.forward(at("12:10"))
	expect(t, a.away(), nil)
	expect(t, []any{a.state(thermostat)["target"], a.state("dv_8")["target"]}, []any{20, 21.5})
	expect(t, pick(a.commands("")[:2], "target"), []any{21.5, 20})
	// The second had it already: its command is done, and told nothing.
	expect(t, pick(a.commands(""), "status"), []string{"done", "done", "done", "done", "done"})
	expect(t, len(a.events("")), count+1)
}

func TestRule27AnOfflineThermostatCanMissBoth(t *testing.T) {
	a := start(t)
	a.happen("offline", thermostat)
	a.control("POST", "/happen", record{"name": "turned", "device": thermostat, "target": 23})
	a.setAway(at("09:00"), at("12:00"), 15)
	// What it last reported is remembered, not what it has.
	expect(t, a.away().(record)["back_to"], []record{{"device_id": thermostat, "device": "Thermostat", "target": 20}})
	a.forward(at("10:30"))
	expect(t, a.commands("")[0]["status"], "failed")
	a.happen("online", thermostat)
	expect(t, a.state(thermostat)["target"], 23)
	a.happen("offline", thermostat)
	a.forward(at("13:00"))
	a.happen("online", thermostat)
	expect(t, pick(a.commands(""), "status"), []string{"failed", "failed"})
	expect(t, a.state(thermostat)["target"], 23)
}

func TestRule27AnAwayCommandReplacesOneThatWaits(t *testing.T) {
	a := start(t)
	a.happen("offline", thermostat)
	a.command(thermostat, "set_target", record{"target": 25})
	a.setAway(at("09:00"), at("09:30"), 15)
	a.forward(at("09:30"))
	expect(t, pick(a.commands(""), "status"), []string{"waiting", "replaced", "replaced"})
	a.forward(at("10:29:59"))
	a.happen("online", thermostat)
	expect(t, a.state(thermostat)["target"], 20)
	expect(t, a.commands("")[0]["status"], "done")
}

func TestRule28BeforeItBeganItIsReplaced(t *testing.T) {
	a := start(t)
	a.setAway(at("10:00"), at("12:00"), 15)
	a.setAway(at("11:00"), at("13:00"), 17)
	a.forward(at("10:30"))
	expect(t, a.state(thermostat)["target"], 20)
	expect(t, a.away().(record)["from"], at("11:00"))
	a.forward(at("11:00"))
	expect(t, a.state(thermostat)["target"], 17)
	expect(t, len(a.commands("")), 1)
}

func TestRule28WhileItRuns(t *testing.T) {
	a := start(t)
	a.setAway(at("09:00"), at("12:00"), 15)
	a.forward(at("10:00"))
	a.command(thermostat, "set_target", record{"target": 18})
	a.unchanged(func() {
		for _, one := range [][2]string{
			{at("09:00:01"), at("13:00")}, {at("10:00"), at("13:00")}, {at("11:00"), at("13:00")}, {at("08:59:59"), at("13:00")},
			{at("09:00"), at("10:00")}, {at("09:00"), at("09:30")}, {at("09:00"), "2028-03-22T09:00:01+01:00"},
		} {
			a.refused(422, "bad_time", "PUT", "/away", record{"from": one[0], "until": one[1], "target": 15})
		}
	})
	// The same target is not sent again, and the same moment may be written another way.
	a.setAway("2027-03-22T08:00:00Z", at("13:00"), 15)
	expect(t, len(a.commands("")), 2)
	expect(t, a.state(thermostat)["target"], 18)
	got := a.setAway(at("09:00"), at("10:00:01"), 16)
	expect(t, got["back_to"], []record{{"device_id": thermostat, "device": "Thermostat", "target": 20}})
	expect(t, []any{a.state(thermostat)["target"], a.commands("")[0]["by"], len(a.commands(""))}, []any{16, "away", 3})
	a.forward(at("10:00:01"))
	expect(t, []any{a.state(thermostat)["target"], a.away()}, []any{20, nil})
}

func TestRule29EndingAnAwayPeriod(t *testing.T) {
	a := start(t)
	a.refused(404, "not_found", "DELETE", "/away", nil)
	a.setAway(at("10:00"), at("12:00"), 15)
	a.call("DELETE", "/away", nil)
	a.refused(404, "not_found", "DELETE", "/away", record{})
	a.forward(at("10:30"))
	expect(t, []any{a.commands(""), a.away()}, []any{[]any{}, nil})
	a.setAway(at("10:30"), at("12:00"), 15)
	a.forward(at("10:40"))
	a.call("DELETE", "/away", record{})
	expect(t, []any{a.state(thermostat)["target"], a.away()}, []any{20, nil})
	expect(t, pick(a.commands(""), "by"), []string{"away", "away"})
	expect(t, a.commands("")[0]["asked_at"], at("10:40"))
	a.forward(at("13:00"))
	expect(t, len(a.commands("")), 2)
}

// On 28 March, 02:30 +01:00 is 03:30 in Berlin. The period is from 01:59:59 to just after the change.
func TestRule27AcrossTheClockChange(t *testing.T) {
	a := start(t)
	got := a.setAway("2027-03-28T01:59:59+01:00", "2027-03-28T02:30:00+01:00", 15)
	expect(t, []any{got["from"], got["until"]}, []string{"2027-03-28T01:59:59+01:00", "2027-03-28T03:30:00+02:00"})
	a.forward("2027-03-28T01:59:58+01:00")
	expect(t, a.state(thermostat)["target"], 20)
	a.forward("2027-03-28T03:00:00+02:00")
	expect(t, a.state(thermostat)["target"], 15)
	expect(t, a.call("GET", "/home", nil)["now"], "2027-03-28T03:00:00+02:00")
	a.forward("2027-03-28T03:29:59+02:00")
	expect(t, a.state(thermostat)["target"], 15)
	a.forward("2027-03-28T03:30:00+02:00")
	expect(t, a.state(thermostat)["target"], 20)
	expect(t, pick(a.events("?type=target_changed"), "at"), []string{"2027-03-28T03:30:00+02:00", "2027-03-28T01:59:59+01:00"})
}

// 60 minutes over the change of the clocks are 60 real minutes.
func TestRule3AcrossTheClockChange(t *testing.T) {
	a := start(t)
	a.forward("2027-03-28T01:30:00+01:00")
	a.happen("offline", light)
	expect(t, a.command(light, "set_light", record{"on": true})["waits_until"], "2027-03-28T03:30:00+02:00")
	a.forward("2027-03-28T03:29:59+02:00")
	expect(t, a.commands("")[0]["status"], "waiting")
	a.forward("2027-03-28T03:30:00+02:00")
	expect(t, a.commands("")[0]["status"], "failed")
}
