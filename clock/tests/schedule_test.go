package tests

import "testing"

// A test's now is Monday 22 March 2027, 09:00 in Berlin, unless it says otherwise.

type repeatCase struct {
	body     record
	from, to string
	want     []string
}

func TestRule1RepeatFallsOnItsDays(t *testing.T) {
	cases(t, map[string]repeatCase{
		"every third day": {alarm("10:00", "2027-03-19", record{"every": "day", "interval": 3}), "2027-03-20", "2027-04-01",
			[]string{"2027-03-22T10:00:00+01:00", "2027-03-25T10:00:00+01:00", "2027-03-28T10:00:00+02:00", "2027-03-31T10:00:00+02:00"}},
		"every 90 days": {alarm("10:00", "2027-01-31", record{"every": "day", "interval": 90}), "2027-03-20", "2027-06-01",
			[]string{"2027-05-01T10:00:00+02:00"}},
		"every second week, counted from the Monday of date": {
			alarm("10:00", "2027-03-24", record{"every": "week", "interval": 2, "weekdays": []string{"monday", "wednesday", "sunday"}}),
			"2027-03-20", "2027-04-15",
			[]string{"2027-03-24T10:00:00+01:00", "2027-03-28T10:00:00+02:00", "2027-04-05T10:00:00+02:00", "2027-04-07T10:00:00+02:00", "2027-04-11T10:00:00+02:00"}},
		"a Sunday belongs to the week before it": {
			alarm("10:00", "2027-03-28", record{"every": "week", "interval": 2, "weekdays": []string{"monday", "sunday"}}),
			"2027-03-20", "2027-04-12",
			[]string{"2027-03-28T10:00:00+02:00", "2027-04-05T10:00:00+02:00", "2027-04-11T10:00:00+02:00"}},
		"on the 31st": {alarm("10:00", "2027-01-31", record{"every": "month"}), "2027-03-20", "2027-06-10",
			[]string{"2027-03-31T10:00:00+02:00", "2027-05-31T10:00:00+02:00"}},
		"a month passed over still counts": {alarm("10:00", "2026-12-31", record{"every": "month", "interval": 2}), "2027-05-25", "2027-08-25", []string{}},
	}, func(t *testing.T, given repeatCase) {
		a := start(t)
		id := a.add(given.body)["id"].(string)
		expect(t, a.days(id, given.from, given.to), given.want)
	})
}

func TestRule1MonthWaitsYearsForItsDay(t *testing.T) {
	a := start(t)
	leap := a.add(alarm("10:00", "2024-02-29", record{"every": "month", "interval": 12}))
	expect(t, leap["next_ring"], "2028-02-29T10:00:00+01:00")
	quarter := a.add(alarm("10:00", "2027-01-31", record{"every": "month", "interval": 3}))
	expect(t, quarter["next_ring"], "2027-07-31T10:00:00+02:00")
	a.refused(422, "nothing_ahead", "POST", "/alarms", alarm("10:00", "2026-04-30", record{"every": "month", "interval": 2, "until": "2027-04-29"}))
}

func TestRule2WeekdaysAreKeptInOrderAndOnce(t *testing.T) {
	a := start(t)
	made := a.add(alarm("10:00", "2027-03-26", record{"every": "week", "weekdays": []string{"sunday", "friday", "monday", "friday"}}))
	expect(t, made["repeat"], record{"every": "week", "interval": 1, "until": nil, "weekdays": []string{"monday", "friday", "sunday"}})
	for _, repeat := range []record{{"every": "week"}, {"every": "week", "weekdays": nil}} {
		made := a.add(alarm("10:00", "2027-03-26", repeat))
		expect(t, made["repeat"].(record)["weekdays"], []string{"friday"})
	}
	for _, every := range []string{"day", "month"} {
		made := a.add(alarm("10:00", "2027-03-26", record{"every": every, "weekdays": nil}))
		expect(t, made["repeat"].(record)["weekdays"], nil)
	}
}

func TestRules2And3BadRepeats(t *testing.T) {
	cases(t, map[string]record{
		"the weekday of date is not there": {"every": "week", "weekdays": []string{"monday", "tuesday"}},
		"no weekday at all":                {"every": "week", "weekdays": []string{}},
		"weekdays with day":                {"every": "day", "weekdays": []string{"friday"}},
		"weekdays with month":              {"every": "month", "weekdays": []string{"friday"}},
		"until before date":                {"every": "day", "until": "2027-03-25"},
		"until too late":                   {"every": "day", "until": "2100-01-01"},
		"until is no day":                  {"every": "day", "until": "2027-02-30"},
		"until is a word":                  {"every": "day", "until": "soon"},
	}, func(t *testing.T, repeat record) {
		a := start(t)
		id := a.add(alarm("10:00", "2027-03-26", nil))["id"].(string)
		a.unchanged(func() {
			a.refused(422, "bad_repeat", "POST", "/alarms", alarm("10:00", "2027-03-26", repeat))
			a.refused(422, "bad_repeat", "PATCH", "/alarms/"+id, record{"repeat": repeat})
		})
	})
}

func TestRules2And3ANewDateMustFitTheRepeat(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-26", record{"every": "week", "weekdays": []string{"friday", "sunday"}, "until": "2027-04-04"}))
	a.unchanged(func() {
		a.refused(422, "bad_repeat", "PATCH", "/alarms/al_1", record{"date": "2027-03-27"})
		a.refused(422, "bad_repeat", "PATCH", "/alarms/al_1", record{"date": "2027-04-09"})
	})
	expect(t, a.change("al_1", record{"date": "2027-04-04"})["next_ring"], "2027-04-04T10:00:00+02:00")
}

func TestRule3UntilIsIncluded(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-23", record{"every": "day", "until": "2027-03-24"}))
	a.add(alarm("10:00", "2027-03-23", record{"every": "day", "until": "2027-03-23"}))
	a.add(alarm("10:00", "2027-03-23", record{"every": "day", "until": "2099-12-31"}))
	expect(t, a.days("al_1", "2027-03-22", "2027-04-01"), []string{"2027-03-23T10:00:00+01:00", "2027-03-24T10:00:00+01:00"})
	expect(t, a.days("al_2", "2027-03-22", "2027-04-01"), []string{"2027-03-23T10:00:00+01:00"})
}

func TestRule3NothingRingsAfter2099(t *testing.T) {
	a := at(t, "2099-12-30T09:00:00", "Europe/Berlin")
	a.add(alarm("10:00", "2099-12-30", daily()))
	expect(t, a.days("al_1", "2099-12-01", "2100-02-01"), []string{"2099-12-30T10:00:00+01:00", "2099-12-31T10:00:00+01:00"})
	a.forward("2099-12-31T09:00:00Z")
	got := a.one("alarms", "al_1")
	expect(t, []any{got["on"], got["next_ring"]}, []any{false, nil})
}

func TestTheFirstAndTheLastDate(t *testing.T) {
	a := start(t)
	expect(t, a.add(alarm("10:00", "2000-01-01", daily()))["next_ring"], "2027-03-22T10:00:00+01:00")
	expect(t, a.add(alarm("10:00", "2099-12-31", nil))["next_ring"], "2099-12-31T10:00:00+01:00")
	a.refused(422, "bad_time", "POST", "/alarms", alarm("10:00", "1999-12-31", daily()))
	a.refused(422, "bad_time", "POST", "/alarms", alarm("10:00", "2100-01-01", nil))
}

func TestRule7OnlyLaterThanNowCanRing(t *testing.T) {
	a := start(t)
	a.refused(422, "nothing_ahead", "POST", "/alarms", alarm("09:00", "2027-03-22", nil))
	a.refused(422, "nothing_ahead", "POST", "/alarms", alarm("08:59", "2027-03-22", nil))
	expect(t, a.add(alarm("09:01", "2027-03-22", nil))["next_ring"], "2027-03-22T09:01:00+01:00")
	expect(t, a.add(alarm("09:00", "2027-03-22", daily()))["next_ring"], "2027-03-23T09:00:00+01:00")
	expect(t, a.change("al_2", record{"time": "08:00"})["next_ring"], "2027-03-23T08:00:00+01:00")
	a.change("al_1", record{"on": false})
	a.forward("2027-03-22T08:01:00Z")
	a.unchanged(func() { a.refused(422, "nothing_ahead", "PATCH", "/alarms/al_1", record{"on": true}) })
	expect(t, a.rings("?state=ringing"), []any{})
}

func TestRule9AnAlarmSwitchesItselfOffAfterItsLastRing(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-22", nil))
	a.add(alarm("10:00", "2027-03-22", record{"every": "day", "until": "2027-03-23"}))
	a.forward("2027-03-22T08:59:59Z")
	expect(t, pick(list(a.call("GET", "/alarms", nil), "alarms"), "on"), []bool{true, true})
	a.forward("2027-03-22T09:00:00Z")
	expect(t, pick(list(a.call("GET", "/alarms", nil), "alarms"), "on"), []bool{false, true})
	expect(t, a.one("rings", "rg_1")["state"], "ringing")
	a.forward("2027-03-23T09:00:00Z")
	expect(t, pick(list(a.call("GET", "/alarms", nil), "alarms"), "on"), []bool{false, false})
}

func TestRule9ASkippedLastRingKeepsItOnUntilItsMoment(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-22", record{"every": "day", "until": "2027-03-22"}))
	got := a.change("al_1", record{"skip_next": true})
	expect(t, []any{got["on"], got["skipped"], got["next_ring"]}, []any{true, "2027-03-22T10:00:00+01:00", nil})
	a.forward("2027-03-22T08:59:59Z")
	expect(t, a.one("alarms", "al_1")["on"], true)
	a.forward("2027-03-22T09:00:00Z")
	got = a.one("alarms", "al_1")
	expect(t, []any{got["on"], got["skipped"], got["next_ring"]}, []any{false, nil, nil})
	expect(t, a.rings(""), []any{})
}

func TestRule10NothingAhead(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-22", nil))
	a.unchanged(func() {
		a.refused(422, "nothing_ahead", "PATCH", "/alarms/al_1", record{"date": "2027-03-21"})
		a.refused(422, "nothing_ahead", "PATCH", "/alarms/al_1", record{"time": "09:00"})
		a.refused(422, "nothing_ahead", "PATCH", "/alarms/al_1", record{"date": "2027-03-01", "repeat": record{"every": "day", "until": "2027-03-21"}, "label": "New"})
	})
	got := a.change("al_1", record{"on": false, "date": "2027-03-01"})
	expect(t, []any{got["on"], got["date"], got["next_ring"]}, []any{false, "2027-03-01", nil})
	a.change("al_1", record{"date": "2027-02-01"})
	a.refused(422, "nothing_ahead", "PATCH", "/alarms/al_1", record{"on": true})
	a.refused(422, "nothing_ahead", "PATCH", "/alarms/al_1", record{"on": true, "time": "11:00"})
	got = a.change("al_1", record{"on": true, "repeat": daily()})
	expect(t, []any{got["on"], got["next_ring"]}, []any{true, "2027-03-22T10:00:00+01:00"})
}

func TestRule11ANewScheduleStartsAfresh(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-22", daily()))
	a.forward("2027-03-22T09:01:00Z")
	a.change("al_1", record{"skip_next": true})
	got := a.change("al_1", record{"time": "10:30"})
	expect(t, []any{got["skipped"], got["next_ring"]}, []any{nil, "2027-03-22T10:30:00+01:00"})
	expect(t, a.lastUsed("al_1"), nil)
	a.forward("2027-03-22T09:30:00Z")
	expect(t, a.days("al_1", "2027-03-22", "2027-03-23"), []string{"2027-03-22T10:00:00+01:00", "2027-03-22T10:30:00+01:00"})
}

func TestRule11TheSameValueChangesNothing(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-22", record{"every": "week", "weekdays": []string{"monday", "tuesday", "wednesday"}}))
	a.forward("2027-03-22T09:01:00Z")
	a.change("al_1", record{"skip_next": true})
	a.unchanged(func() {
		a.change("al_1", record{
			"time": "10:00", "date": "2027-03-22", "on": true, "label": "Wake up", "notes": "",
			"repeat": record{"every": "week", "interval": 1, "until": nil, "weekdays": []string{"wednesday", "tuesday", "monday", "monday"}},
		})
		a.change("al_1", record{"time": "10:00"})
	})
}

func TestRule11RepeatIsReplacedWhole(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-22", record{"every": "week", "interval": 3, "weekdays": []string{"monday", "friday"}, "until": "2027-05-01"}))
	got := a.change("al_1", record{"repeat": record{"every": "week"}})
	expect(t, got["repeat"], record{"every": "week", "interval": 1, "weekdays": []string{"monday"}, "until": nil})
	got = a.change("al_1", record{"repeat": nil})
	expect(t, []any{got["repeat"], got["next_ring"]}, []any{nil, "2027-03-22T10:00:00+01:00"})
}

func TestRule11AScheduleDoesNotSwitchOn(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-22", nil))
	a.forward("2027-03-22T09:00:00Z")
	got := a.change("al_1", record{"date": "2027-03-23"})
	expect(t, []any{got["on"], got["next_ring"]}, []any{false, nil})
	expect(t, a.change("al_1", record{"on": true})["next_ring"], "2027-03-23T10:00:00+01:00")
}

func TestRule12SkipsTheNextRingOnly(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-22", daily()))
	got := a.change("al_1", record{"skip_next": true})
	expect(t, []any{got["skipped"], got["next_ring"]}, []any{"2027-03-22T10:00:00+01:00", "2027-03-23T10:00:00+01:00"})
	a.unchanged(func() { a.change("al_1", record{"skip_next": true}) })
	a.forward("2027-03-22T09:00:00Z")
	expect(t, a.rings("?state=ringing"), []any{})
	expect(t, a.one("alarms", "al_1")["skipped"], nil)
	expect(t, a.lastUsed("al_1"), "2027-03-22")
	a.unchanged(func() { a.change("al_1", record{"skip_next": false}) })
	a.forward("2027-03-23T09:00:00Z")
	expect(t, a.days("al_1", "2027-03-20", "2027-03-24"), []string{"2027-03-23T10:00:00+01:00"})
}

func TestRule12ASkipIsTakenBack(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-22", daily()))
	a.change("al_1", record{"skip_next": true})
	a.forward("2027-03-22T08:59:59Z")
	got := a.change("al_1", record{"skip_next": false})
	expect(t, []any{got["skipped"], got["next_ring"]}, []any{nil, "2027-03-22T10:00:00+01:00"})
	a.forward("2027-03-22T09:00:00Z")
	expect(t, a.one("rings", "rg_1")["state"], "ringing")
}

func TestRule13WhatCanNotSkip(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-22", nil))
	a.add(alarm("10:00", "2027-03-22", daily()))
	a.change("al_2", record{"on": false})
	a.add(alarm("10:00", "2027-03-22", daily()))
	skip := record{"skip_next": true}
	a.unchanged(func() {
		a.refused(409, "nothing_to_skip", "PATCH", "/alarms/al_1", skip)
		a.refused(409, "nothing_to_skip", "PATCH", "/alarms/al_2", skip)
		a.refused(409, "nothing_to_skip", "PATCH", "/alarms/al_3", record{"skip_next": true, "on": false, "label": "New"})
		a.refused(409, "nothing_to_skip", "PATCH", "/alarms/al_3", record{"skip_next": true, "repeat": nil})
	})
}

func TestRule13OtherFieldsAreAppliedFirst(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-22", nil))
	got := a.change("al_1", record{"skip_next": true, "repeat": daily(), "time": "08:00"})
	expect(t, []any{got["skipped"], got["next_ring"]}, []any{"2027-03-23T08:00:00+01:00", "2027-03-24T08:00:00+01:00"})
	a.change("al_1", record{"on": false})
	got = a.change("al_1", record{"skip_next": true, "on": true, "time": "12:00"})
	expect(t, []any{got["skipped"], got["next_ring"]}, []any{"2027-03-22T12:00:00+01:00", "2027-03-23T12:00:00+01:00"})
}

func TestRule14SwitchedOnAgainItGoesOnWithTheSameDays(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-22", record{"every": "day", "interval": 2}))
	a.change("al_1", record{"skip_next": true})
	expect(t, a.change("al_1", record{"on": false})["skipped"], nil)
	got := a.change("al_1", record{"on": true})
	expect(t, []any{got["skipped"], got["next_ring"]}, []any{nil, "2027-03-22T10:00:00+01:00"})
	a.change("al_1", record{"on": false})
	a.forward("2027-03-23T09:30:00Z")
	expect(t, a.rings(""), []any{})
	expect(t, a.change("al_1", record{"on": true})["next_ring"], "2027-03-24T10:00:00+01:00")
}

func TestRule15AChangeLeavesItsRingsAlone(t *testing.T) {
	a := start(t)
	body := alarm("10:00", "2027-03-22", daily())
	body["notes"] = "Old notes"
	a.add(body)
	a.forward("2027-03-22T09:00:00Z")
	a.snooze("rg_1", 5)
	before := a.one("rings", "rg_1")
	a.change("al_1", record{"label": "New", "notes": "New notes", "time": "11:00", "repeat": nil})
	a.change("al_1", record{"on": true})
	expect(t, a.one("rings", "rg_1"), before)
	a.forward("2027-03-22T09:05:00Z")
	got := a.one("rings", "rg_1")
	expect(t, []any{got["state"], got["label"], got["notes"]}, []any{"ringing", "Wake up", "Old notes"})
}

func TestRule15SwitchingOffOrDeletingEndsItsRings(t *testing.T) {
	cases(t, map[string]func(a *app){
		"off":           func(a *app) { a.change("al_1", record{"on": false}) },
		"off with more": func(a *app) { a.change("al_1", record{"on": false, "time": "07:00", "label": "New"}) },
		"deleted":       func(a *app) { a.call("DELETE", "/alarms/al_1", nil) },
		"at the device": func(a *app) { a.happen("switch", record{"alarm": "al_1", "on": false}) },
	}, func(t *testing.T, end func(a *app)) {
		a := start(t)
		a.add(reminder("10:00", "2027-03-22", nil)) // Off by itself after this ring.
		a.add(reminder("10:00", "2027-03-22", nil))
		a.forward("2027-03-22T09:00:00Z")
		a.snooze("rg_1", 60)
		a.change("al_1", record{"on": true, "time": "10:30"})
		a.forward("2027-03-22T09:30:00Z")
		end(a)
		for _, id := range []string{"rg_1", "rg_3"} {
			got := a.one("rings", id)
			expect(t, []any{got["state"], got["again_at"], got["ended_at"]}, []any{"dismissed", nil, "2027-03-22T10:30:00+01:00"})
		}
		expect(t, a.one("rings", "rg_2")["state"], "ringing")
	})
}
