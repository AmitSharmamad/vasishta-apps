package tests

import (
	"testing"
	"time"

	"hearth/src/rules"
)

// The model plays the starting data too, and everything must be the same, to the last record.
func TestTheStartingDataIsAsTheModelPlaysIt(t *testing.T) {
	p := playOf(t, 1, startingData(t))
	p.compare()
	for page := 1; page <= 10; page++ {
		p.compareList("events", "", page, p.model.events, anything)
	}
	begin, now := p.model.start, p.model.now
	for _, d := range append(p.model.kind("thermostat"), p.model.kind("meter")...) {
		for _, measure := range measures[d.kind] {
			p.compareOne(d, measure, "day", begin, after("day", now))
			p.compareOne(d, measure, "hour", begin, now+hour)
			p.compareOne(d, measure, "reading", begin, begin+7*day+hour)
			p.compareOne(d, measure, "reading", now-7*day, now+1)
		}
	}
	p.compareOne(p.model.kind("meter")[0], "energy_wh", "day", p.model.daysBegin(), after("day", now))
}

func TestTheFactsOfTheStartingData(t *testing.T) {
	a := open(t, newDatabase(t), startingData(t))
	home := a.call("GET", "/home", nil)
	expect(t, []any{home["now"], home["name"], home["away"]}, []any{at("09:00"), "Flat 14", nil})
	rooms := map[string][]any{}
	devices := list(home, "devices")
	for _, one := range devices {
		rooms[one["kind"].(string)] = append(rooms[one["kind"].(string)], one["room"])
		switch one["kind"] {
		case "washing_machine":
			expect(t, []any{one["state"].(record)["washing"], one["state"].(record)["ends_at"]}, []any{"running", at("09:45")})
		case "water_sensor":
			if battery := one["battery"].(float64); (battery <= 15) != (one["room"] == "Kitchen") {
				t.Error(one)
			}
		}
		lost := one["kind"] == "light" && one["room"] == "Bedroom"
		if one["online"] == lost {
			t.Error(one)
		}
		if lost {
			since := moment(one["offline_since"].(string))
			if since < moment("2027-03-21T18:00:00+01:00") || since > moment("2027-03-22T06:00:00+01:00") {
				t.Error(one)
			}
		}
	}
	expect(t, len(devices), 14)
	expect(t, rooms, record{
		"thermostat": []string{"Living room", "Kitchen", "Bedroom", "Bathroom"}, "light": []string{"Hallway", "Living room", "Kitchen", "Bedroom"},
		"lock": []string{"Hallway"}, "water_sensor": []string{"Kitchen", "Bathroom"}, "meter": []string{"Hallway"},
		"washing_machine": []string{"Bathroom"}, "window_contact": []string{"Bedroom"},
	})
	expect(t, []any{len(list(home, "rules")), len(a.alerts("")), len(a.alerts("?seen=false"))}, []int{3, 3, 1})
	expect(t, a.events("?type=water_found"), []any{})
	if len(a.commands("?status=failed")) == 0 || len(a.commands("?status=replaced")) == 0 {
		t.Error("no command failed or was replaced")
	}
	if started := a.events("?type=washing_started&from=2027-03-14T00:00:00%2B01:00&to=2027-03-15T00:00:00%2B01:00"); len(started) != 1 {
		t.Error(started)
	}
	seen, late, twice := map[any]bool{}, 0, 0
	for _, one := range topic(t, rules.Readings) {
		measured, err := time.Parse(time.RFC3339, one.value["measured_at"].(string))
		if err != nil {
			t.Fatal(err)
		}
		if seen[one.value["id"]] {
			twice++
		} else if measured.Before(one.at) {
			late++
		}
		seen[one.value["id"]] = true
	}
	missing := 0
	for _, one := range devices {
		for _, measure := range measures[one["kind"].(string)] {
			whole := a.history(one["id"].(string), measure, "day", "2027-03-08T00:00:00+01:00", "2027-03-23T00:00:00+01:00")["whole"]
			missing += int(whole.(record)["missing"].(float64))
		}
	}
	if late == 0 || twice == 0 || missing == 0 {
		t.Errorf("%d late, %d twice, %d never", late, twice, missing)
	}
}
