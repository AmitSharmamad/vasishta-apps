package tests

import (
	"fmt"
	"strings"
	"testing"

	"hearth/src/rules"
)

func (a *app) rule(body record) record {
	a.t.Helper()
	if body["name"] == nil {
		body["name"] = "Rule"
	}
	return a.call("POST", "/rules", body)
}

// turn sets a thermostat's target by command.
func (a *app) turn(target any) {
	a.t.Helper()
	a.command(thermostat, "set_target", record{"target": target})
}

func TestRule30EqualIsNeitherAboveNorBelow(t *testing.T) {
	a := start(t)
	for _, body := range []record{
		{"measure": "temperature", "above": 20, "minutes": 0}, {"measure": "temperature", "below": 20, "minutes": 0},
		{"measure": "temperature", "above": 19.9, "minutes": 0}, {"measure": "temperature", "below": 20.1, "minutes": 0},
		{"measure": "humidity", "above": 52, "minutes": 0}, {"measure": "humidity", "above": 51.9, "minutes": 0},
		{"measure": "energy_wh", "above": 1045, "minutes": 0}, {"measure": "energy_wh", "above": 1044.9, "minutes": 0},
	} {
		a.rule(body)
	}
	a.forward(at("09:30"))
	expect(t, pick(a.alerts(""), "rule_id"), []string{"ru_8", "ru_6", "ru_4", "ru_3"})
	expect(t, pick(a.alerts(""), "cause"), []string{"rd_4", "rd_3", "rd_3", "rd_3"})
}

// The temperature is 20 at 09:00 and 20.4 from 09:30 on.
func TestRule30TheStretchInMinutes(t *testing.T) {
	a := start(t)
	a.turn(22)
	for _, minutes := range []int{0, 1, 30, 31, 60} {
		a.rule(record{"name": fmt.Sprint(minutes), "measure": "temperature", "above": 20, "minutes": minutes})
	}
	a.forward(at("11:00"))
	got := []any{}
	for _, one := range topic(t, rules.Alerts) {
		got = append(got, []any{one.value["rule"], one.value["at"], one.value["cause"]})
	}
	expect(t, got, []any{
		[]any{"0", at("09:30"), "rd_3"}, []any{"1", at("10:00"), "rd_5"}, []any{"30", at("10:00"), "rd_5"},
		[]any{"31", at("10:30"), "rd_7"}, []any{"60", at("10:30"), "rd_7"},
	})
}

func TestRule30TheLongestStretch(t *testing.T) {
	a := start(t)
	a.rule(record{"measure": "temperature", "above": 15, "minutes": 1440})
	a.forward("2027-03-23T08:59:59+01:00")
	expect(t, a.alerts(""), []any{})
	a.forward("2027-03-23T09:00:00+01:00")
	expect(t, pick(a.alerts(""), "at"), []string{"2027-03-23T09:00:00+01:00"})
}

func TestRule31ItGoesOffOnceUntilItWasFalse(t *testing.T) {
	a := start(t)
	a.rule(record{"measure": "temperature", "above": 20.5, "minutes": 0})
	a.turn(21)
	a.forward(at("12:00"))
	expect(t, pick(a.alerts(""), "at"), []string{at("10:00")})
	a.turn(20.5)
	a.forward(at("14:00"))
	a.turn(21)
	a.forward(at("16:00"))
	expect(t, pick(a.alerts(""), "at"), []string{at("14:30"), at("10:00")})
}

// While it was offline, one late reading was not beyond the limit, so it can go off again.
func TestRule31ALateReadingMakesItFalse(t *testing.T) {
	a := start(t)
	a.rule(record{"measure": "temperature", "above": 20, "minutes": 0})
	a.turn(20.5)
	a.forward(at("10:00"))
	expect(t, len(a.alerts("")), 1)
	a.happen("offline", thermostat)
	turned := func(target float64) {
		a.control("POST", "/happen", record{"name": "turned", "device": thermostat, "target": target})
	}
	turned(19)
	a.forward(at("12:00"))
	turned(22)
	a.forward(at("13:40"))
	a.happen("online", thermostat)
	expect(t, len(a.alerts("")), 1)
	a.forward(at("14:00"))
	expect(t, pick(a.alerts(""), "at"), []string{at("14:00"), at("09:30")})
}

func TestRule32LateAndRepeatedReadingsSetNothingOff(t *testing.T) {
	a := start(t)
	a.turn(25)
	a.rule(record{"measure": "temperature", "above": 20, "minutes": 60})
	a.happen("offline", thermostat)
	a.forward(at("11:10"))
	a.happen("online", thermostat)
	a.happen("reading_twice", thermostat)
	expect(t, a.alerts(""), []any{})
	// They fill the stretch for the next one on time.
	a.forward(at("11:30"))
	expect(t, pick(a.alerts(""), "at"), []string{at("11:30")})
	a.happen("reading_twice", thermostat)
	expect(t, len(a.alerts("")), 1)
}

func TestRule32AReadingSentAgainAfterANewRuleSetsNothingOff(t *testing.T) {
	a := start(t)
	a.rule(record{"measure": "temperature", "above": 10, "minutes": 0})
	a.happen("reading_twice", thermostat)
	expect(t, a.alerts(""), []any{})
	expect(t, len(topic(t, rules.Readings)), 3)
}

// Rule 30 says what on time means: at the moment it was measured. A device that is back at 10:00 sharp
// sends its reading of 10:00 at that moment.
func TestRule30AReadingThatComesAtItsOwnMomentIsOnTime(t *testing.T) {
	a := start(t)
	a.turn(25)
	a.rule(record{"measure": "temperature", "above": 20, "minutes": 0})
	a.happen("offline", thermostat)
	a.forward(at("10:00"))
	a.happen("online", thermostat)
	points := list(a.history(thermostat, "temperature", "reading", at("09:40"), at("11:00")), "points")
	expect(t, []any{points[0]["measured_at"], points[0]["received_at"]}, []string{at("10:00"), at("10:00")})
	expect(t, pick(a.alerts(""), "cause"), []string{"rd_5"})
}

func TestRule33AnEventRuleGoesOffEachTime(t *testing.T) {
	a := start(t)
	a.rule(record{"name": "Any", "event": "opened"})
	a.rule(record{"name": "Door", "event": "opened", "device_id": lock})
	a.happen("opened", window)
	a.happen("opened", lock)
	a.happen("closed", window)
	a.happen("opened", window)
	got := []any{}
	for _, one := range topic(t, rules.Alerts) {
		got = append(got, []any{one.key, one.value["rule"], one.value["cause"]})
	}
	expect(t, got, []any{
		[]any{window, "Any", "ev_1"}, []any{lock, "Any", "ev_3"}, []any{lock, "Door", "ev_3"}, []any{window, "Any", "ev_5"},
	})
}

func TestRule33EveryEventCanHaveARule(t *testing.T) {
	a := start(t)
	names := []string{
		"opened", "closed", "locked", "unlocked", "target_changed", "light_changed", "water_found", "water_gone", "washing_started",
		"washing_paused", "washing_resumed", "washing_done", "battery_low", "device_lost", "device_back",
	}
	for _, name := range names {
		a.rule(record{"name": name, "event": name})
	}
	a.happen("opened", window)
	a.happen("closed", window)
	a.command(lock, "unlock", nil)
	a.command(lock, "lock", nil)
	a.turn(21)
	a.command(light, "set_light", record{"on": true})
	a.happen("water", sensor)
	a.happen("dry", sensor)
	a.happen("washing_started", washing)
	a.command(washing, "pause", nil)
	a.command(washing, "resume", nil)
	a.forward(at("10:30"))
	a.happen("battery_low", sensor)
	a.happen("offline", meter)
	a.happen("online", meter)
	want := []string{}
	for _, one := range topic(t, rules.Events) {
		want = append(want, one.value["type"].(string))
	}
	got := []any{}
	for _, one := range topic(t, rules.Alerts) {
		got = append(got, one.value["rule"])
	}
	expect(t, got, want)
	expect(t, len(want), len(names))
}

func TestRule34ANewRuleIsFirstJudgedAtTheNextReading(t *testing.T) {
	a := start(t)
	a.forward(at("10:10"))
	a.happen("opened", window)
	a.rule(record{"measure": "temperature", "above": 15, "minutes": 60})
	a.rule(record{"event": "opened"})
	expect(t, a.alerts(""), []any{})
	a.forward(at("10:30"))
	// The readings since 09:00 count.
	expect(t, pick(a.alerts(""), "rule_id"), []string{"ru_1"})
}

func TestRule35ByRuleNumberAndDeletingKeepsTheAlerts(t *testing.T) {
	a := start(t)
	for _, limit := range []float64{19, 18, 17} {
		a.rule(record{"measure": "temperature", "above": limit, "minutes": 0})
	}
	a.call("DELETE", "/rules/ru_2", nil)
	a.forward(at("09:30"))
	expect(t, pick(a.alerts(""), "rule_id"), []string{"ru_3", "ru_1"})
	a.call("DELETE", "/rules/ru_3", nil)
	a.refused(404, "not_found", "DELETE", "/rules/ru_3", nil)
	expect(t, pick(a.alerts(""), "rule_id"), []string{"ru_3", "ru_1"})
	expect(t, a.rule(record{"event": "opened"})["id"], "ru_4")
	expect(t, pick(list(a.call("GET", "/home", nil), "rules"), "id"), []string{"ru_1", "ru_4"})
}

func TestRule36SeenAgainChangesNothing(t *testing.T) {
	a := start(t)
	a.rule(record{"event": "opened"})
	a.happen("opened", window)
	a.forward(at("09:10"))
	expect(t, a.call("POST", "/alerts/al_1/seen", nil)["seen_at"], at("09:10"))
	a.forward(at("09:20"))
	a.unchanged(func() { expect(t, a.call("POST", "/alerts/al_1/seen", record{})["seen_at"], at("09:10")) })
	a.refused(404, "not_found", "POST", "/alerts/al_2/seen", nil)
	a.refused(400, "malformed", "POST", "/alerts/al_1/seen", record{"seen": true})
}

func TestRule37TheLimitsOfARule(t *testing.T) {
	a := start(t)
	for _, body := range []record{
		{"measure": "temperature", "above": -50, "minutes": 0}, {"measure": "energy_wh", "below": 1000000000, "minutes": 1440},
		{"measure": "temperature", "below": -49.9, "minutes": 1}, {"measure": "humidity", "above": 60, "minutes": 5, "device_id": thermostat},
		{"event": "battery_low", "device_id": lock}, {"name": strings.Repeat("ä", 100), "event": "opened"},
	} {
		made := a.rule(body)
		for field, value := range body {
			expect(t, made[field], value)
		}
	}
	a.unchanged(func() {
		for _, body := range []record{
			{"measure": "temperature", "above": -50.1, "minutes": 0}, {"measure": "temperature", "above": 1000000000.1, "minutes": 0},
			{"measure": "temperature", "above": 20.05, "minutes": 0}, {"measure": "temperature", "above": 20, "below": 10, "minutes": 0},
			{"measure": "temperature", "minutes": 0}, {"measure": "temperature", "above": 20}, {"above": 20, "minutes": 0},
			{"measure": "temperature", "above": 20, "minutes": -1}, {"measure": "temperature", "above": 20, "minutes": 1441},
			{"measure": "temperature", "above": 20, "minutes": 1.5}, {"event": "opened", "minutes": 0}, {"event": "opened", "above": 1},
			{"event": "boiled"}, {"measure": "pressure", "above": 1, "minutes": 0}, {"event": "opened", "name": ""},
			{"event": "opened", "name": strings.Repeat("ä", 101)}, {"event": "opened", "name": 5}, {"event": "opened", "device_id": nil},
			{},
		} {
			if body["name"] == nil {
				body["name"] = "x"
			}
			a.refused(400, "malformed", "POST", "/rules", body)
		}
		a.refused(400, "malformed", "POST", "/rules", record{"event": "opened"})
		for _, body := range []record{
			{"measure": "temperature", "above": 20, "minutes": 0, "device_id": meter}, {"measure": "energy_wh", "above": 20, "minutes": 0, "device_id": thermostat},
			{"event": "battery_low", "device_id": light}, {"event": "battery_low", "device_id": meter}, {"event": "locked", "device_id": window},
			{"event": "water_found", "device_id": lock}, {"event": "washing_done", "device_id": light},
		} {
			body["name"] = "x"
			a.refused(422, "cannot_do", "POST", "/rules", body)
		}
	})
}

// From 01:00 to 03:30 on the 28th there are 90 minutes.
func TestRule30TheStretchAcrossTheClockChange(t *testing.T) {
	a := start(t)
	a.forward("2027-03-28T00:40:00+01:00")
	a.rule(record{"name": "Damp", "measure": "humidity", "above": 49, "minutes": 0})
	a.turn(21)
	a.rule(record{"name": "Warm", "measure": "temperature", "above": 20, "minutes": 90})
	a.forward("2027-03-28T03:29:59+02:00")
	expect(t, pick(a.alerts(""), "rule"), []string{"Damp"})
	a.forward("2027-03-28T04:00:00+02:00")
	expect(t, pick(a.alerts(""), "at"), []string{"2027-03-28T03:30:00+02:00", "2027-03-28T01:00:00+01:00"})
}
