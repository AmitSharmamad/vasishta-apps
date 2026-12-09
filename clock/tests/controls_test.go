package tests

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func (a *app) timeRefused(to any) {
	a.t.Helper()
	status, answer := a.send("PUT", a.controls+"/time", record{"now": to})
	expect(a.t, []any{status, answer["error"].(record)["code"]}, []any{422, "bad_time"})
}

func TestTimeOnlyMovesForwardInWholeSeconds(t *testing.T) {
	a := filled(t)
	a.unchanged(func() {
		for _, to := range []string{"2027-03-22T08:00:00Z", "2100-01-01T00:00:00Z", "2099-12-31T23:59:59-01:00", "2027-03-22T09:00:00.5Z", "2027-03-22T09:00:00", "later"} {
			a.timeRefused(to)
		}
		a.forward("2027-03-22T08:00:01Z")
	})
	a.forward("2027-03-22T10:00:00+01:00")
	expect(t, a.call("GET", "/alarms", nil)["now"], "2027-03-22T10:00:00+01:00")
}

func TestTimeGoesToTheEndOf2099(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-31", record{"every": "month", "interval": 90}))
	a.forward("2099-12-31T23:59:58Z")
	a.startTimer("Never", 2)
	a.startTimer("Last", 1)
	a.forward("2099-12-31T23:59:59Z")
	expect(t, pick(a.rings("?state=ringing"), "label"), []string{"Last"})
	a.timeRefused("2100-01-01T00:00:00Z")
	// 72 years and 9 months hold ten rings 90 months apart, less those in months without a 31st.
	count := 0
	for month := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC); month.Year() < 2100; month = month.AddDate(0, 90, 0) {
		if month.AddDate(0, 0, 30).Month() == month.Month() {
			count++
		}
	}
	expect(t, len(a.changes()), 1+2+count+1) // The alarm, two timers, its rings and the last one.
}

// busy is a run of everything that may happen on one way through time.
func busy(a *app, steps func(to string)) {
	a.add(alarm("02:30", "2027-03-26", daily()))
	a.add(reminder("02:30", "2027-03-28", record{"every": "week"}))
	a.add(alarm("03:30", "2027-03-28", nil))
	a.add(reminder("10:00", "2027-03-23", record{"every": "day", "until": "2027-03-25"}))
	a.change("al_4", record{"skip_next": true})
	a.startTimer("Tea", 60)
	a.startTimer("Long", 86400)
	steps("2027-03-22T08:01:00Z")
	a.snooze("rg_1", 59)
	steps("2027-03-30T00:00:00Z")
}

func TestOneBigStepEqualsManySmallOnes(t *testing.T) {
	big, small := start(t), start(t)
	busy(big, big.forward)
	busy(small, func(to string) {
		for at := read(small.call("GET", "/alarms", nil)["now"]); at.Before(read(to)); at = at.Add(577 * time.Second) {
			small.forward(utc(at))
		}
		small.forward(to)
	})
	expect(t, big.everything(), small.everything())
	// 02:30 and 03:30 fall on one moment on 28 March, and each alarm has a ring of its own there.
	query := "?from=2027-03-28T01:30:00Z&to=2027-03-28T01:30:01Z"
	expect(t, pick(big.rings(query), "source_id"), []string{"al_1", "al_2", "al_3"})
}

func TestTheSameActionsGiveTheSameData(t *testing.T) {
	a := start(t)
	busy(a, a.forward)
	first := a.everything()
	a.reset()
	expect(t, a.changes(), []any{})
	busy(a, a.forward)
	expect(t, a.everything(), first)
}

func TestResetPutsTheStartingDataBack(t *testing.T) {
	file := filepath.Join(t.TempDir(), "clock.db")
	data := small()
	data["acts"] = []record{{"at": "2027-03-22T08:00:00", "do": "add_timer", "timer": record{"label": "Tea", "seconds": 7200}}}
	a := open(t, file, data)
	before := a.everything()
	a.startTimer("Egg", 60)
	a.move("Asia/Tokyo")
	a.forward("2027-03-23T08:00:00Z")
	expect(t, a.control("POST", "/reset", nil), record{"now": "2027-03-22T08:00:00Z"})
	expect(t, a.everything(), before)
	expect(t, a.startTimer("Egg", 60)["id"], "tm_2")
}

func TestImpossibleDataIsRefusedWhole(t *testing.T) {
	a := filled(t)
	timer := func(at string) record {
		return record{"at": at, "do": "add_timer", "timer": record{"label": "Tea", "seconds": 60}}
	}
	act := func(at, do string, fields record) record {
		fields["at"], fields["do"] = at, do
		return fields
	}
	cases(t, map[string][]record{
		"later than now":       {timer("2027-03-22T09:00:01")},
		"not in order":         {timer("2027-03-22T08:30:00"), timer("2027-03-22T08:29:59")},
		"a ring that is not":   {timer("2027-03-22T08:30:00"), act("2027-03-22T08:30:59", "dismiss", record{"of": "tm_1"})},
		"a ring that is over":  {timer("2027-03-22T08:30:00"), act("2027-03-22T08:41:00", "dismiss", record{"of": "tm_1"})},
		"an unknown act":       {act("2027-03-22T08:30:00", "jump", record{})},
		"an unknown id":        {act("2027-03-22T08:30:00", "pause", record{"id": "tm_1"})},
		"an alarm that is bad": {act("2027-03-22T08:30:00", "add_alarm", record{"alarm": alarm("08:30", "2027-03-22", nil)})},
		"too long a snooze":    {timer("2027-03-22T08:30:00"), act("2027-03-22T08:31:00", "snooze", record{"of": "tm_1", "minutes": 61})},
	}, func(t *testing.T, acts []record) {
		data := small()
		data["acts"] = acts
		a.unchanged(func() {
			status, answer := a.send("POST", a.controls+"/reset", data)
			if status < 400 || status >= 500 {
				t.Errorf("answered %d %v", status, answer)
			}
		})
	})
}

func TestEveryActOfTheData(t *testing.T) {
	a := start(t)
	timer := func(at, label string) record {
		return record{"at": at, "do": "add_timer", "timer": record{"label": label, "seconds": 60}}
	}
	a.reset(
		record{"at": "2027-03-22T08:00:00", "do": "add_alarm", "alarm": reminder("08:10", "2027-03-22", daily())},
		record{"at": "2027-03-22T08:00:00", "do": "add_alarm", "alarm": alarm("08:10", "2027-03-22", daily())},
		record{"at": "2027-03-22T08:01:00", "do": "change_alarm", "id": "al_2", "change": record{"skip_next": true}},
		timer("2027-03-22T08:02:00", "Tea"), timer("2027-03-22T08:02:00", "Egg"),
		record{"at": "2027-03-22T08:02:30", "do": "pause", "id": "tm_1"},
		record{"at": "2027-03-22T08:03:30", "do": "delete_timer", "id": "tm_2"},
		record{"at": "2027-03-22T08:04:00", "do": "resume", "id": "tm_1"},
		record{"at": "2027-03-22T08:04:30", "do": "snooze", "of": "tm_1", "minutes": 5},
		record{"at": "2027-03-22T08:15:00", "do": "dismiss", "of": "al_1"},
		record{"at": "2027-03-22T08:16:00", "do": "delete_alarm", "id": "al_1"},
	)
	found := a.rings("?to=2027-03-22T08:00:00Z&from=2027-03-22T00:00:00Z")
	expect(t, pick(found, "label"), []string{"Egg", "Tea", "Wake up"})
	expect(t, pick(found, "state"), []string{"dismissed", "missed", "dismissed"})
	expect(t, pick(found, "ended_at"), []string{"2027-03-22T08:03:30+01:00", "2027-03-22T08:19:30+01:00", "2027-03-22T08:15:00+01:00"})
	expect(t, a.one("alarms", "al_2")["next_ring"], "2027-03-23T08:10:00+01:00")
	expect(t, a.changes(), []any{})
}

func TestChangesAreInOrderWithBeforeAndAfter(t *testing.T) {
	a := start(t)
	a.reset(
		record{"at": "2027-03-22T08:00:00", "do": "add_timer", "timer": record{"label": "Tea", "seconds": 7200}},
		record{"at": "2027-03-22T08:00:00", "do": "add_alarm", "alarm": alarm("08:00", "2027-03-22", daily())},
		record{"at": "2027-03-22T08:00:00", "do": "add_alarm", "alarm": alarm("12:00", "2027-03-22", daily())},
	)
	a.call("POST", "/webhooks", record{"url": receive(t).url, "token": token})
	for range 11 {
		a.startTimer("Egg", 60)
	}
	a.call("DELETE", "/timers/tm_1", nil)
	a.change("al_2", record{"label": "New", "skip_next": true})
	a.change("al_1", record{"label": "New"})
	a.change("al_1", record{"label": "Wake up"}) // As it was, so no change.
	a.move("Europe/Lisbon")
	a.forward("2027-03-22T08:01:00Z")
	changes := a.changes()
	want := []string{"time_zone", "al_2", "tm_1"}
	for n := 2; n <= 12; n++ {
		want = append(want, numbered("tm_", n))
	}
	for n := 1; n <= 11; n++ {
		want = append(want, numbered("rg_", n))
	}
	expect(t, pick(changes, "id"), append(want, "wh_1"))
	expect(t, changes[0], record{"kind": "time_zone", "id": "time_zone", "change": "changed", "before": record{"time_zone": "Europe/Berlin"}, "after": record{"time_zone": "Europe/Lisbon"}})
	before, after := changes[1]["before"].(record), changes[1]["after"].(record)
	expect(t, []any{before["label"], before["skipped"], after["label"], after["skipped"]}, []any{"Wake up", nil, "New", "2027-03-22"})
	expect(t, []any{changes[2]["change"], changes[2]["after"]}, []any{"deleted", nil})
	expect(t, changes[2]["before"].(record)["ends_at"], "2027-03-22T09:00:00Z")
	expect(t, changes[14]["after"].(record)["due"], "2027-03-22T08:01:00Z")
}

func TestWhatHappensAtTheDeviceObeysTheRules(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-22", nil))
	a.startTimer("Tea", 60)
	a.forward("2027-03-22T08:01:00Z")
	b := start(t)
	b.add(alarm("10:00", "2027-03-22", nil))
	b.startTimer("Tea", 60)
	b.forward("2027-03-22T08:01:00Z")
	expect(t, a.happen("snooze", record{"ring": "rg_1", "minutes": 5}), b.snooze("rg_1", 5))
	expect(t, a.happen("dismiss", record{"ring": "rg_1"}), b.dismiss("rg_1"))
	expect(t, a.happen("switch", record{"alarm": "al_1", "on": false}), b.change("al_1", record{"on": false}))
	expect(t, a.happen("travel", record{"time_zone": "Asia/Tokyo"}), b.move("Asia/Tokyo"))
	expect(t, a.everything(), b.everything())
	for _, one := range []struct {
		status int
		code   string
		body   record
	}{
		{409, "not_ringing", record{"name": "snooze", "ring": "rg_1", "minutes": 5}}, {409, "not_ringing", record{"name": "dismiss", "ring": "rg_1"}},
		{422, "nothing_ahead", record{"name": "switch", "alarm": "al_1", "on": true}}, {422, "bad_time", record{"name": "travel", "time_zone": "x"}},
		{404, "not_found", record{"name": "dismiss", "ring": "rg_2"}}, {400, "malformed", record{"name": "snooze", "ring": "rg_1", "minutes": 0}},
	} {
		a.unchanged(func() {
			status, answer := a.send("POST", a.controls+"/happen", one.body)
			expect(t, []any{status, answer["error"].(record)["code"]}, []any{one.status, one.code})
		})
	}
}

func TestARestartKeepsEverything(t *testing.T) {
	file := filepath.Join(t.TempDir(), "clock.db")
	a := open(t, file, small())
	busy(a, a.forward)
	a.startTimer("Paused", 600)
	a.call("PATCH", "/timers/tm_3", record{"state": "paused"})
	a.move("America/New_York")
	a.call("DELETE", "/alarms/al_3", nil)
	before := a.everything()
	a.stop()
	a = open(t, file, "not used")
	expect(t, a.everything(), before)
	expect(t, a.add(alarm("10:00", "2027-04-01", nil))["id"], "al_5")
	a.control("POST", "/reset", small())
	expect(t, a.changes(), []any{})
}

func TestTheStartingDataIsWhatTheRulesSay(t *testing.T) {
	text := startingData(t)
	a, m := start(t), playedModel(t, text)
	a.control("POST", "/reset", text)
	expect(t, a.call("GET", "/alarms", nil), record{"now": "2027-03-22T09:00:00+01:00", "time_zone": "Europe/Berlin", "alarms": m.shownAlarms()})
	expect(t, list(a.call("GET", "/timers", nil), "timers"), m.shownTimers())
	count := func(path, name string) int { return len(list(a.call("GET", path, nil), name)) }
	expect(t, []int{count("/rings?state=snoozed", "rings"), count("/timers?state=running", "timers"), count("/timers?state=paused", "timers")}, []int{1, 1, 1})
	skipped, names := 0, ""
	for _, one := range list(a.call("GET", "/alarms", nil), "alarms") {
		if one["skipped"] != nil {
			skipped++
		}
		names += strings.ToLower(one["label"].(string)) + "\n"
	}
	expect(t, skipped, 1)
	for _, word := range []string{"wake up", "weekend", "antibiotic", "plants", "rent", "passport", "pay "} {
		if !strings.Contains(names, word) {
			t.Errorf("no alarm is about %q", word)
		}
	}
	total := count("/alarms", "alarms") + count("/timers", "timers")
	if total < 22 || total > 28 || count("/alarms?on=false", "alarms") < 2 {
		t.Errorf("%d alarms and timers", total)
	}
	if count("/rings?state=missed&from=2027-02-22T00:00:00Z&to=2027-03-22T08:00:00Z", "rings") < 2 {
		t.Error("hardly any ring was missed")
	}
}
