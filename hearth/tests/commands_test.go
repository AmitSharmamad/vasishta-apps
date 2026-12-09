package tests

import (
	"fmt"
	"testing"

	"hearth/src/rules"
)

// at is a time on the first day of the small home, like "09:30" or "09:30:01".
func at(clock string) string {
	if len(clock) == 5 {
		clock += ":00"
	}
	return "2027-03-22T" + clock + "+01:00"
}

func (a *app) device(id string) record {
	a.t.Helper()
	return a.call("GET", "/devices/"+id, nil)
}

// commandsOf is the path to command a device.
func commandsOf(device string) string { return "/devices/" + device + "/commands" }

// unchanged runs refused requests and checks that data and topics stay as they were.
func (a *app) unchanged(requests func()) {
	a.t.Helper()
	before, counts := a.everything(), everyCount(a.t)
	requests()
	expect(a.t, a.everything(), before)
	expect(a.t, everyCount(a.t), counts)
}

// everything is what the API and the changes show.
func (a *app) everything() []any {
	a.t.Helper()
	return []any{a.call("GET", "/home", nil), a.changes(), a.commands(""), a.events(""), a.alerts("")}
}

func TestRule1AStateChangesOnlyWhenReported(t *testing.T) {
	a := start(t)
	for _, id := range []string{thermostat, light, lock, sensor, window} {
		a.happen("offline", id)
	}
	before := a.call("GET", "/home", nil)["devices"]
	a.control("POST", "/happen", record{"name": "turned", "device": thermostat, "target": 25})
	a.happen("opened", lock)
	a.happen("opened", window)
	a.happen("water", sensor)
	a.happen("battery_low", sensor)
	expect(t, a.call("GET", "/home", nil)["devices"], before)
}

func TestRule2AnOnlineDeviceDoesItAtOnce(t *testing.T) {
	a := start(t)
	a.forward(at("09:10"))
	made := a.command(thermostat, "set_target", record{"target": 21.5})
	expect(t, made, record{
		"id": "cm_1", "device_id": thermostat, "device": "Thermostat", "action": "set_target", "target": 21.5, "on": nil,
		"brightness": nil, "by": "user", "status": "done", "asked_at": at("09:10"), "waits_until": nil, "ended_at": at("09:10"), "reason": nil,
	})
	expect(t, a.device(thermostat), record{
		"id": thermostat, "name": "Thermostat", "room": "Room", "kind": "thermostat", "online": true, "offline_since": nil,
		"battery": 80, "reported_at": at("09:10"), "commands": []string{"set_target"}, "waiting_command": nil,
		"state": record{"target": 21.5, "temperature": 20, "humidity": 52, "measured_at": at("09:00")},
	})
}

func TestRule3ACommandWaitsJustUnder60Minutes(t *testing.T) {
	a := start(t)
	a.happen("offline", light)
	a.forward(at("09:00:10"))
	made := a.command(light, "set_light", record{"on": true})
	expect(t, []any{made["status"], made["waits_until"], made["ended_at"]}, []any{"waiting", at("10:00:10"), nil})
	expect(t, a.device(light)["waiting_command"], made)
	a.forward(at("10:00:09"))
	a.happen("online", light)
	got := a.commands("")[0]
	expect(t, []any{got["status"], got["waits_until"], got["ended_at"]}, []any{"done", nil, at("10:00:09")})
	expect(t, a.state(light), record{"on": true, "brightness": 50})
}

func TestRule3At60MinutesACommandHasFailed(t *testing.T) {
	a := start(t)
	a.happen("offline", light)
	a.command(light, "set_light", record{"on": true})
	a.forward(at("10:00"))
	got := a.commands("?status=failed")[0]
	expect(t, []any{got["id"], got["ended_at"], got["waits_until"]}, []any{"cm_1", at("10:00"), nil})
	if got["reason"] == nil || got["reason"] == "" {
		t.Fatal(got)
	}
	a.happen("online", light)
	expect(t, a.state(light)["on"], false)
	expect(t, len(a.commands("?status=failed")), 1)
}

func TestRule4ANewerCommandReplacesOneThatWaits(t *testing.T) {
	a := start(t)
	a.happen("offline", light)
	a.command(light, "set_light", record{"on": true})
	a.forward(at("09:59:59"))
	a.command(light, "set_light", record{"brightness": 7})
	expect(t, pick(a.commands(""), "status"), []string{"waiting", "replaced"})
	expect(t, a.commands("")[1]["ended_at"], at("09:59:59"))
	a.forward(at("10:59:58"))
	a.happen("online", light)
	expect(t, a.state(light), record{"on": false, "brightness": 7})
	expect(t, pick(a.commands(""), "status"), []string{"done", "replaced"})
}

func TestRule5EachKindDoesOnlyItsOwn(t *testing.T) {
	a := start(t)
	all := map[string]record{
		"set_target": {"target": 20}, "set_light": {"on": true}, "lock": {}, "unlock": {}, "pause": {}, "resume": {},
	}
	a.unchanged(func() {
		for id, kind := range map[string]string{
			thermostat: "thermostat", window: "window_contact", light: "light", lock: "lock", sensor: "water_sensor", washing: "washing_machine", meter: "meter",
		} {
			expect(t, a.device(id)["commands"], actions[kind])
			for action, values := range all {
				body := without(values)
				if body == nil {
					body = record{}
				}
				body["action"] = action
				if can := fmt.Sprint(actions[kind]); can == "[]" || action != actions[kind][0] && action != actions[kind][len(actions[kind])-1] {
					a.refused(422, "cannot_do", "POST", commandsOf(id), body)
				}
			}
		}
	})
}

func TestRule5TheLimitsOfTheValues(t *testing.T) {
	a := start(t)
	for _, target := range []any{5, 30, 5.5, 29.5, 20.0} {
		a.command(thermostat, "set_target", record{"target": target})
		expect(t, a.state(thermostat)["target"], target)
	}
	for _, brightness := range []int{1, 100} {
		a.command(light, "set_light", record{"brightness": brightness})
		expect(t, a.state(light), record{"on": false, "brightness": brightness})
	}
	a.command(light, "set_light", record{"on": true})
	expect(t, a.state(light), record{"on": true, "brightness": 100})
	a.command(light, "set_light", record{"on": false, "brightness": 40})
	expect(t, a.state(light), record{"on": false, "brightness": 40})
	a.happen("offline", thermostat)
	a.unchanged(func() {
		for _, target := range []any{4.5, 30.5, 20.25, 20.1, -20, "20", true, nil, 1e300, []int{20}} {
			a.refused(400, "malformed", "POST", commandsOf(thermostat), record{"action": "set_target", "target": target})
		}
		a.refused(400, "malformed", "POST", commandsOf(thermostat), record{"action": "set_target"})
		for _, body := range []record{
			{}, {"brightness": 0}, {"brightness": 101}, {"brightness": 50.5}, {"brightness": "50"}, {"on": "true"}, {"on": 1}, {"on": nil},
			{"on": true, "target": 20}, {"on": true, "extra": 1},
		} {
			body["action"] = "set_light"
			a.refused(400, "malformed", "POST", commandsOf(light), body)
		}
		for id, names := range map[string][]string{lock: {"lock", "unlock"}, washing: {"pause", "resume"}} {
			for _, action := range names {
				a.refused(400, "malformed", "POST", commandsOf(id), record{"action": action, "on": true})
			}
		}
		for _, action := range []any{"LOCK", "", nil, 1, "start"} {
			a.refused(400, "malformed", "POST", commandsOf(lock), record{"action": action})
		}
		a.refused(400, "malformed", "POST", commandsOf(lock), record{})
	})
}

func TestRule6AnOpenDoorCannotBeLocked(t *testing.T) {
	a := start(t)
	a.happen("opened", lock)
	a.unchanged(func() { a.refused(409, "not_now", "POST", commandsOf(lock), record{"action": "lock"}) })
	a.happen("offline", lock)
	expect(t, a.command(lock, "lock", nil)["status"], "waiting")
	a.forward(at("09:20"))
	a.happen("online", lock)
	failed := a.commands("")[0]
	expect(t, []any{failed["id"], failed["status"], failed["ended_at"]}, []any{"cm_1", "failed", at("09:20")})
	if reason, _ := failed["reason"].(string); reason == "" {
		t.Fatal(failed)
	}
	a.happen("closed", lock)
	expect(t, a.command(lock, "lock", nil)["id"], "cm_2")
	expect(t, a.state(lock), record{"locked": true, "door_open": false})
}

// The door was closed by hand while the lock was offline, so it can be locked when it is back.
func TestRule6WhatCountsIsHowItIsWhenBack(t *testing.T) {
	a := start(t)
	a.happen("opened", lock)
	a.happen("offline", lock)
	a.command(lock, "lock", nil)
	a.happen("closed", lock)
	a.happen("online", lock)
	expect(t, a.commands("")[0]["status"], "done")
	expect(t, pick(a.events("")[:3], "type"), []string{"locked", "closed", "device_back"})
	expect(t, pick(a.events("")[:3], "by"), []string{"command", "hand", "device"})
}

func TestRule6AnIdleWashingMachineCannotBePausedOrResumed(t *testing.T) {
	a := start(t)
	a.unchanged(func() {
		a.refused(409, "not_now", "POST", commandsOf(washing), record{"action": "pause"})
		a.refused(409, "not_now", "POST", commandsOf(washing), record{"action": "resume"})
	})
	a.happen("offline", washing)
	a.command(washing, "resume", nil)
	a.happen("online", washing)
	expect(t, a.commands("")[0]["status"], "failed")
}

func TestRule7WhatTheDeviceAlreadyHasMakesNoEvent(t *testing.T) {
	a := start(t)
	a.forward(at("09:10"))
	for _, one := range []struct {
		id, action string
		values     record
	}{
		{thermostat, "set_target", record{"target": 20}}, {light, "set_light", record{"on": false}},
		{light, "set_light", record{"on": false, "brightness": 50}}, {lock, "lock", nil},
	} {
		before := a.state(one.id)
		expect(t, a.command(one.id, one.action, one.values)["status"], "done")
		expect(t, a.state(one.id), before)
	}
	expect(t, a.events(""), []any{})
	expect(t, len(topic(t, rules.Events)), 0)
}

func TestRule8TheProgrammeTakes90MinutesAndAPauseStopsIt(t *testing.T) {
	a := start(t)
	a.forward(at("09:05"))
	a.happen("washing_started", washing)
	expect(t, a.state(washing), record{"washing": "running", "started_at": at("09:05"), "ends_at": at("10:35"), "seconds_left": nil})
	a.forward(at("10:34:59"))
	a.command(washing, "pause", nil)
	expect(t, a.state(washing), record{"washing": "paused", "started_at": at("09:05"), "ends_at": nil, "seconds_left": 1})
	a.forward(at("12:00"))
	a.command(washing, "resume", nil)
	expect(t, a.state(washing), record{"washing": "running", "started_at": at("09:05"), "ends_at": at("12:00:01"), "seconds_left": nil})
	a.forward(at("12:00:00"))
	expect(t, a.state(washing)["washing"], "running")
	a.forward(at("13:00"))
	expect(t, a.state(washing), record{"washing": "idle", "started_at": nil, "ends_at": nil, "seconds_left": nil})
	done := a.events("")[0]
	expect(t, []any{done["type"], done["at"], done["by"]}, []any{"washing_done", at("12:00:01"), "device"})
	expect(t, pick(a.events(""), "type"), []string{"washing_done", "washing_resumed", "washing_paused", "washing_started"})
	a.refused(409, "not_now", "POST", commandsOf(washing), record{"action": "pause"})
}

func TestRule9ALostDeviceIsToldAndGoesOn(t *testing.T) {
	a := start(t)
	a.happen("washing_started", washing)
	a.forward(at("09:10"))
	shown := a.happen("offline", washing)
	expect(t, []any{shown["online"], shown["offline_since"]}, []any{false, at("09:10")})
	expect(t, []any{a.events("")[0]["type"], a.events("")[0]["at"], a.events("")[0]["by"]}, []any{"device_lost", at("09:10"), "device"})
	a.forward(at("11:00"))
	expect(t, a.state(washing)["washing"], "running")
	expect(t, len(a.events("")), 2)
	a.happen("online", washing)
	expect(t, a.state(washing)["washing"], "idle")
	done := a.events("")[0]
	expect(t, []any{done["type"], done["at"], done["by"]}, []any{"washing_done", at("11:00"), "device"})
}

func TestRule10TheOrderWhenADeviceIsBack(t *testing.T) {
	a := start(t)
	a.happen("offline", thermostat)
	a.control("POST", "/happen", record{"name": "turned", "device": thermostat, "target": 22})
	a.happen("battery_low", thermostat)
	a.forward(at("10:10"))
	a.command(thermostat, "set_target", record{"target": 18})
	a.happen("online", thermostat)
	told := a.events("")[:4]
	expect(t, pick(told, "type"), []string{"target_changed", "target_changed", "battery_low", "device_back"})
	expect(t, pick(told, "by"), []string{"command", "hand", "device", "device"})
	expect(t, pick(told, "at"), []string{at("10:10"), at("10:10"), at("10:10"), at("10:10")})
	// The readings came after device_back, which still has the old one, and before the others.
	for place, want := range []record{
		{"target": 18, "temperature": 20.8, "humidity": 50, "measured_at": at("10:00")},
		{"target": 22, "temperature": 20.8, "humidity": 50, "measured_at": at("10:00")},
	} {
		expect(t, told[place]["state"], want)
	}
	expect(t, told[3]["state"], record{"target": 20, "temperature": 20, "humidity": 52, "measured_at": at("09:00")})
	readings := topic(t, rules.Readings)
	expect(t, []any{readings[len(readings)-2].value["measured_at"], readings[len(readings)-1].value["measured_at"]}, []any{at("09:30"), at("10:00")})
	expect(t, a.device(thermostat)["battery"], 10)
}

func TestRule11WhatWasUndoneIsNeverKnown(t *testing.T) {
	a := start(t)
	a.happen("offline", lock)
	a.happen("offline", sensor)
	a.happen("opened", lock)
	a.happen("closed", lock)
	a.happen("locked", lock)
	a.happen("water", sensor)
	a.happen("dry", sensor)
	a.happen("online", lock)
	a.happen("online", sensor)
	expect(t, pick(a.events(""), "type"), []string{"device_back", "device_back", "device_lost", "device_lost"})
}

func TestRule12TheLast48ReadingsAreKept(t *testing.T) {
	for _, one := range []struct {
		back        string
		came, first any
	}{
		{"2027-03-23T09:29:59+01:00", 48, "rd_3"},
		{"2027-03-23T09:30:00+01:00", 48, "rd_5"},
		{"2027-03-25T09:00:00+01:00", 48, "rd_195"},
	} {
		a := start(t)
		a.happen("offline", thermostat)
		a.forward(one.back)
		before := len(topic(t, rules.Readings))
		a.happen("online", thermostat)
		late := topic(t, rules.Readings)[before:]
		expect(t, []any{len(late), late[0].value["id"], late[0].key}, []any{one.came, one.first, thermostat})
		a.stop()
	}
}

func TestRule13TheOrderOfEventsToldTogether(t *testing.T) {
	a := start(t)
	a.happen("opened", lock)
	expect(t, pick(a.events(""), "type"), []string{"opened", "unlocked"})
	a.happen("offline", lock)
	a.happen("closed", lock)
	a.happen("locked", lock)
	a.happen("battery_low", lock)
	a.happen("online", lock)
	expect(t, pick(a.events("")[:4], "type"), []string{"locked", "closed", "battery_low", "device_back"})
	a.happen("offline", lock)
	a.happen("opened", lock)
	a.happen("online", lock)
	expect(t, pick(a.events("")[:3], "type"), []string{"opened", "unlocked", "device_back"})
}
