package tests

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"hearth/src/rules"
)

func TestHealthAndTime(t *testing.T) {
	a := start(t)
	expect(t, a.control("GET", "/health", nil), record{"now": "2027-03-22T08:00:00Z"})
	expect(t, a.control("PUT", "/time", record{"now": at("09:10")}), record{"now": "2027-03-22T08:10:00Z"})
	a.unchanged(func() {
		expect(t, a.control("PUT", "/time", record{"now": "2027-03-22T08:10:00Z"}), record{"now": "2027-03-22T08:10:00Z"})
		a.refusedControl(422, "bad_time", "PUT", "/time", record{"now": at("09:09:59")})
		a.refusedControl(422, "bad_time", "PUT", "/time", record{"now": "2028-03-22T09:10:01+01:00"})
		for _, now := range []any{"2027-03-22T09:20:00", "2027-03-22T09:20:00.1Z", "tomorrow", nil, 5, "2100-01-01T00:00:00Z"} {
			a.refusedControl(400, "malformed", "PUT", "/time", record{"now": now})
		}
		a.refusedControl(400, "malformed", "PUT", "/time", nil)
	})
	a.control("PUT", "/time", record{"now": "2028-03-22T09:10:00+01:00"})
}

func TestTimeEndsWithTheYear2099(t *testing.T) {
	data := small()
	data["start"], data["now"] = "2099-12-31T22:00:00Z", "2099-12-31T22:00:00Z"
	a := open(t, newDatabase(t), data)
	a.refusedControl(422, "bad_time", "PUT", "/time", record{"now": "2099-12-31T23:00:00Z"})
	a.control("PUT", "/time", record{"now": "2099-12-31T22:59:59Z"})
	expect(t, a.call("GET", "/home", nil)["now"], "2099-12-31T23:59:59+01:00")
}

func TestHappenWhatItTellsAndBy(t *testing.T) {
	a := start(t)
	for _, one := range []struct {
		name, device string
		told, by     []string
	}{
		{"water", sensor, []string{"water_found"}, []string{"device"}}, {"dry", sensor, []string{"water_gone"}, []string{"device"}},
		{"opened", lock, []string{"unlocked", "opened"}, []string{"hand", "hand"}}, {"closed", lock, []string{"closed"}, []string{"hand"}},
		{"opened", lock, []string{"opened"}, []string{"hand"}}, {"closed", lock, []string{"closed"}, []string{"hand"}},
		{"locked", lock, []string{"locked"}, []string{"hand"}}, {"unlocked", lock, []string{"unlocked"}, []string{"hand"}},
		{"opened", window, []string{"opened"}, []string{"hand"}}, {"closed", window, []string{"closed"}, []string{"hand"}},
		{"washing_started", washing, []string{"washing_started"}, []string{"hand"}}, {"battery_low", window, []string{"battery_low"}, []string{"device"}},
		{"offline", meter, []string{"device_lost"}, []string{"device"}}, {"online", meter, []string{"device_back"}, []string{"device"}},
		{"reading_twice", meter, []string{}, []string{}},
	} {
		before := len(topic(t, rules.Events))
		shown := a.happen(one.name, one.device)
		expect(t, shown, a.device(one.device))
		types, by := []any{}, []any{}
		for _, event := range topic(t, rules.Events)[before:] {
			expect(t, event.key, one.device)
			types, by = append(types, event.value["type"]), append(by, event.value["by"])
		}
		expect(t, []any{one.name, types, by}, []any{one.name, one.told, one.by})
	}
	expect(t, a.device(window)["battery"], 10)
	a.control("POST", "/happen", record{"name": "turned", "device": thermostat, "target": 23})
	turned := a.events("")[0]
	expect(t, []any{turned["type"], turned["by"]}, []string{"target_changed", "hand"})
	a.control("POST", "/happen", record{"name": "turned", "device": thermostat, "target": 23})
	expect(t, a.events("")[0], turned)
}

func TestHappenRefusesWhatAlreadyIs(t *testing.T) {
	a := start(t)
	not := func(code, name, device string) {
		t.Helper()
		a.refusedControl(map[string]int{"not_now": 409, "cannot_do": 422}[code], code, "POST", "/happen", record{"name": name, "device": device})
	}
	a.unchanged(func() {
		not("not_now", "dry", sensor)
		not("not_now", "closed", lock)
		not("not_now", "closed", window)
		not("not_now", "locked", lock)
		not("not_now", "online", light)
		for name, kinds := range happens {
			for id, kind := range map[string]string{thermostat: "thermostat", window: "window_contact", light: "light", lock: "lock", sensor: "water_sensor", washing: "washing_machine", meter: "meter"} {
				if !slices.Contains(kinds, kind) && name != "turned" {
					not("cannot_do", name, id)
				}
			}
		}
		not("cannot_do", "battery_low", light)
		a.refusedControl(422, "cannot_do", "POST", "/happen", record{"name": "turned", "device": light, "target": 20})
		for _, body := range []record{
			{"name": "turned", "device": thermostat}, {"name": "turned", "device": thermostat, "target": 31}, {"name": "opened"}, {"device": lock},
			{"name": "opened", "device": lock, "by": "x"}, {"name": "Opened", "device": lock}, {"name": "opened", "device": nil}, {},
		} {
			a.refusedControl(400, "malformed", "POST", "/happen", body)
		}
	})
	a.happen("opened", lock)
	not("not_now", "opened", lock)
	not("not_now", "locked", lock)
	not("not_now", "unlocked", lock)
	a.happen("water", sensor)
	not("not_now", "water", sensor)
	a.happen("washing_started", washing)
	not("not_now", "washing_started", washing)
	a.command(washing, "pause", nil)
	not("not_now", "washing_started", washing)
	a.happen("battery_low", sensor)
	not("not_now", "battery_low", sensor)
	a.happen("offline", thermostat)
	not("not_now", "offline", thermostat)
	not("not_now", "reading_twice", thermostat)
}

// applied puts changes over what was there before, by kind and id.
func applied(t *testing.T, before map[string]record, changes []record) map[string]record {
	t.Helper()
	after := map[string]record{}
	for id, one := range before {
		after[id] = one
	}
	for _, one := range changes {
		id := one["id"].(string)
		old, there := after[id]
		was, _ := one["before"].(record)
		if there {
			expect(t, without(was, "really", "unsent"), old)
		} else if was != nil {
			t.Fatalf("%s was not there before: %v", id, one)
		}
		now, _ := one["after"].(record)
		want := map[bool]map[bool]string{true: {true: "changed", false: "deleted"}, false: {true: "added"}}[was != nil][now != nil]
		expect(t, one["change"], want)
		if now == nil {
			delete(after, id)
		} else {
			after[id] = without(now, "really", "unsent")
		}
	}
	return after
}

// holds is all that the API shows, by id.
func (a *app) holds() map[string]record {
	a.t.Helper()
	found := map[string]record{}
	home := a.call("GET", "/home", nil)
	if period, has := home["away"].(record); has {
		found["away"] = period
	}
	for _, name := range []string{"devices", "rules", "webhooks"} {
		for _, one := range list(home, name) {
			found[one["id"].(string)] = one
		}
	}
	for _, name := range []string{"commands", "events", "alerts"} {
		for page := 1; ; page++ {
			answer := a.call("GET", fmt.Sprintf("/%s?page=%d", name, page), nil)
			for _, one := range list(answer, name) {
				found[one["id"].(string)] = one
			}
			if answer["more"] == false {
				break
			}
		}
	}
	return found
}

// Point 9 of what must always hold. Readings are not in the API by id, so the topic stands for them.
func TestHolds9ChangesAppliedToTheStartGiveWhatIsNow(t *testing.T) {
	for name, data := range map[string]record{"small": small(), "starting": startingData(t)} {
		t.Run(name, func(t *testing.T) {
			p := playOf(t, 7, data)
			before := p.holds()
			known := map[any]bool{}
			for _, one := range topic(t, rules.Readings) {
				known[one.value["id"]] = true
			}
			expect(t, p.changes(), []any{})
			p.call("POST", "/webhooks", record{"url": "http://127.0.0.1:1/x", "secret": "never-shown-secret"})
			for range 120 {
				if p.random.Intn(3) == 0 {
					p.forward(stamp(p.model.now + slot))
					p.model.forward(p.model.now + slot)
				} else {
					act := p.someAct()
					p.act(act)
					p.model.act(act)
				}
			}
			all := p.changes()
			kinds := []string{"away", "device", "command", "rule", "alert", "webhook", "event", "reading"}
			last, readings, others := 0, map[any]record{}, []record{}
			for _, one := range all {
				place := slices.Index(kinds, one["kind"].(string))
				if place < last {
					t.Fatalf("%v comes after %s", one, kinds[last])
				}
				last = place
				if one["kind"] == "reading" {
					expect(t, []any{one["change"], one["before"]}, []any{"added", nil})
					readings[one["id"]] = one["after"].(record)
				} else {
					others = append(others, one)
				}
			}
			expect(t, applied(t, before, others), p.holds())
			came := map[any]bool{}
			for _, one := range topic(t, rules.Readings) {
				if !known[one.value["id"]] {
					came[one.value["id"]] = true
					for field, value := range one.value {
						expect(t, readings[one.value["id"]][field], value)
					}
				}
			}
			expect(t, len(readings), len(came))
			if strings.Contains(string(asJSON(t, all)), "never-shown-secret") {
				t.Fatal("the changes show a secret")
			}
		})
	}
}

func TestChangesShowWhatADeviceReallyIs(t *testing.T) {
	a := start(t)
	a.happen("offline", lock)
	a.happen("opened", lock)
	a.happen("offline", thermostat)
	a.forward(at("10:00"))
	found := 0
	for _, one := range a.changes() {
		after, _ := one["after"].(record)
		switch one["id"] {
		case lock:
			found++
			expect(t, []any{after["really"].(record)["state"], after["state"]}, []record{{"locked": false, "door_open": true}, {"locked": true, "door_open": false}})
		case thermostat:
			found++
			expect(t, pick(list(after, "unsent"), "id"), []string{"rd_3", "rd_5"})
		}
	}
	expect(t, found, 2)
}

func TestResetBadDataChangesNothing(t *testing.T) {
	a := start(t)
	a.happen("opened", window)
	act := func(more record) record {
		more["at"] = at("09:00")
		return small(more)
	}
	with := func(field string, value any) record {
		data := small()
		data[field] = value
		return data
	}
	device := func(more record) record {
		data := small()
		for name, value := range more {
			data["devices"].([]record)[0][name] = value
		}
		return data
	}
	secondMeter := small()
	secondMeter["devices"] = append(secondMeter["devices"].([]record), record{"name": "M", "room": "R", "kind": "meter", "energy_wh": 1})
	a.unchanged(func() {
		for place, data := range []any{
			"{", "[]", "{}", "null", with("start", at("09:10")), with("start", at("09:30")), with("now", "2028-03-22T09:00:01+01:00"), with("extra", 1),
			with("days", []int{5}), with("days", []int{-5}), with("devices", nil), device(record{"battery": 0}), device(record{"battery": 101}),
			device(record{"kind": "oven"}), device(record{"target": 20.2}), device(record{"on": true}), secondMeter,
			act(record{"do": "closed", "device": window}), act(record{"do": "explode", "device": window}), act(record{"do": "end_away"}),
			act(record{"do": "seen", "id": "al_1"}), act(record{"do": "command", "device": window, "action": "lock"}),
			small(record{"at": at("08:59:59"), "do": "opened", "device": window}), small(record{"at": at("09:00:01"), "do": "opened", "device": window}),
		} {
			status, answer := a.send("POST", a.controls+"/reset", data)
			if status < 400 || status > 499 || codeOf(answer) == "" {
				t.Errorf("data %d answered %d %v", place, status, answer)
			}
		}
	})
}

// With no body, the app's own starting data comes back, also after other data and a restart.
func TestResetWithNoBodyBringsTheOwnData(t *testing.T) {
	address := newDatabase(t)
	a := open(t, address, small())
	own := a.everything()
	a.control("POST", "/reset", large(at("12:00")))
	expect(t, len(list(a.call("GET", "/home", nil), "devices")), 9)
	a.happen("opened", window)
	a.stop()
	a = open(t, address, small())
	expect(t, len(list(a.call("GET", "/home", nil), "devices")), 9)
	expect(t, pick(a.changes(), "kind"), []string{"device", "event"})
	expect(t, a.control("POST", "/reset", nil), record{"now": "2027-03-22T08:00:00Z"})
	expect(t, a.everything(), own)
}

// The same acts in the starting data and through the API give the same home.
func TestTheSameActsGiveTheSameData(t *testing.T) {
	run := func() ([]any, map[string][]published) {
		p := playOf(t, 99, large(at("09:00")))
		defer p.stop()
		for range 80 {
			act := p.someAct()
			p.act(act)
			p.model.act(act)
			to := p.someMoment()
			p.forward(stamp(to))
			p.model.forward(to)
		}
		return p.everything(), everyTopic(t)
	}
	first, records := run()
	second, again := run()
	expect(t, second, first)
	sameRecords(t, again, records)
}
