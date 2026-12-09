package tests

import (
	"fmt"
	"testing"
)

func TestRule19TheOrderAtTheSameSecond(t *testing.T) {
	a := start(t)
	inbox := receive(t)
	a.call("POST", "/webhooks", record{"url": inbox.url, "token": "secret-token"})
	a.startTimer("tm_1", 60)
	a.startTimer("tm_2", 60)
	a.forward("2027-03-22T08:01:00Z")
	a.startTimer("tm_3", 3600-60)
	a.startTimer("tm_4", 3600-60)
	for _, label := range []string{"al_1", "al_2"} {
		body := alarm("10:00", "2027-03-22", nil)
		body["label"] = label
		a.add(body)
	}
	a.forward("2027-03-22T08:05:00Z")
	a.snooze("rg_2", 55)
	a.snooze("rg_1", 55)
	a.forward("2027-03-22T09:00:00Z")
	order := []any{"tm_1", "tm_2", "tm_1", "tm_2", "al_1", "al_2", "tm_3", "tm_4"}
	expect(t, labels(inbox.wait(t, 8)), order)
	expect(t, pick(list(a.control("GET", "/deliveries", nil), "deliveries"), "ring_id"),
		[]string{"rg_1", "rg_2", "rg_1", "rg_2", "rg_3", "rg_4", "rg_5", "rg_6"})
	ringing := a.rings("?state=ringing")
	expect(t, pick(ringing, "id"), []string{"rg_1", "rg_2", "rg_3", "rg_4", "rg_5", "rg_6"})
	expect(t, pick(ringing, "source_id"), []string{"tm_1", "tm_2", "al_1", "al_2", "tm_3", "tm_4"})
}

func TestRule19NumbersFollowTheMomentNotTheAlarm(t *testing.T) {
	a := start(t)
	a.add(alarm("10:01", "2027-03-22", nil))
	a.add(alarm("10:00", "2027-03-22", nil))
	a.startTimer("Tea", 3659) // 09:59:59 and one minute later than that.
	a.startTimer("Egg", 3599)
	a.forward("2027-03-23T08:00:00Z")
	found := a.rings("?from=2027-03-22T00:00:00Z&to=2027-03-23T00:00:00Z")
	expect(t, pick(found, "id"), []string{"rg_1", "rg_2", "rg_3", "rg_4"})
	expect(t, pick(found, "source_id"), []string{"tm_2", "al_2", "tm_1", "al_1"})
	expect(t, pick(found, "ended_at"), []string{
		"2027-03-22T10:09:59+01:00", "2027-03-22T10:10:00+01:00", "2027-03-22T10:10:59+01:00", "2027-03-22T10:11:00+01:00",
	})
}

func TestRule20HowLongItRings(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-22", nil))
	a.add(reminder("10:00", "2027-03-22", nil))
	a.startTimer("Tea", 3600)
	a.forward("2027-03-22T09:09:59Z")
	expect(t, pick(a.rings(""), "state"), []string{"ringing", "ringing", "ringing"})
	a.forward("2027-03-22T09:10:00Z")
	expect(t, pick(a.rings(""), "state"), []string{"missed", "ringing", "missed"})
	expect(t, a.one("rings", "rg_1")["ended_at"], "2027-03-22T10:10:00+01:00")
	a.refused(409, "not_ringing", "POST", "/rings/rg_1/snooze", record{"minutes": 5})
	a.forward("2027-03-22T09:59:59Z")
	expect(t, a.one("rings", "rg_2")["state"], "ringing")
	a.forward("2027-03-22T10:00:00Z")
	got := a.one("rings", "rg_2")
	expect(t, []any{got["state"], got["rang_at"], got["ended_at"]}, []any{"missed", "2027-03-22T10:00:00+01:00", "2027-03-22T11:00:00+01:00"})
}

func TestRule20TheTimeIsCountedAnewAfterASnooze(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-22", nil))
	a.add(reminder("10:00", "2027-03-22", nil))
	a.forward("2027-03-22T09:09:59Z")
	a.snooze("rg_1", 1)
	a.snooze("rg_2", 60)
	a.forward("2027-03-23T00:00:00Z")
	first, second := a.one("rings", "rg_1"), a.one("rings", "rg_2")
	expect(t, []any{first["due"], first["rang_at"], first["ended_at"]},
		[]any{"2027-03-22T10:00:00+01:00", "2027-03-22T10:10:59+01:00", "2027-03-22T10:20:59+01:00"})
	expect(t, []any{second["due"], second["rang_at"], second["ended_at"]},
		[]any{"2027-03-22T10:00:00+01:00", "2027-03-22T11:09:59+01:00", "2027-03-22T12:09:59+01:00"})
}

func TestRule21ASnoozeCountsFromNowAndThreeTimesAtMost(t *testing.T) {
	a := start(t)
	a.startTimer("Tea", 60)
	a.forward("2027-03-22T08:01:30Z")
	got := a.snooze("rg_1", 1)
	expect(t, got, record{
		"id": "rg_1", "source_id": "tm_1", "kind": "timer", "label": "Tea", "notes": "", "due": "2027-03-22T09:01:00+01:00",
		"state": "snoozed", "snoozes": 1, "rang_at": "2027-03-22T09:01:00+01:00", "again_at": "2027-03-22T09:02:30+01:00", "ended_at": nil,
	})
	a.forward("2027-03-22T08:02:00Z")
	expect(t, a.snooze("rg_1", 60)["again_at"], "2027-03-22T10:02:00+01:00")
	a.forward("2027-03-22T09:01:59Z")
	expect(t, a.one("rings", "rg_1")["state"], "snoozed")
	a.forward("2027-03-22T09:02:00Z")
	got = a.one("rings", "rg_1")
	expect(t, []any{got["state"], got["again_at"], got["rang_at"]}, []any{"ringing", nil, "2027-03-22T10:02:00+01:00"})
	expect(t, a.snooze("rg_1", 5)["snoozes"], 3)
	a.unchanged(func() { a.refused(409, "snooze_limit", "POST", "/rings/rg_1/snooze", record{"minutes": 5}) })
	a.forward("2027-03-22T09:07:00Z")
	a.unchanged(func() { a.refused(409, "snooze_limit", "POST", "/rings/rg_1/snooze", record{"minutes": 5}) })
	a.dismiss("rg_1")
	a.refused(409, "not_ringing", "POST", "/rings/rg_1/snooze", record{"minutes": 5})
}

func TestRule21OnlyWholeMinutesFrom1To60(t *testing.T) {
	a := start(t)
	a.startTimer("Tea", 1)
	a.forward("2027-03-22T08:00:01Z")
	for _, minutes := range []any{0, -1, 61, 1.5, "5", nil, true} {
		a.unchanged(func() { a.refused(400, "malformed", "POST", "/rings/rg_1/snooze", record{"minutes": minutes}) })
	}
	a.refused(400, "malformed", "POST", "/rings/rg_1/snooze", record{})
}

func TestRule22DismissWorksWhileRingingOrSnoozed(t *testing.T) {
	a := start(t)
	a.startTimer("Tea", 60)
	a.startTimer("Egg", 60)
	a.forward("2027-03-22T08:01:00Z")
	a.snooze("rg_2", 5)
	a.forward("2027-03-22T08:01:07Z")
	for _, id := range []string{"rg_1", "rg_2"} {
		got := a.dismiss(id)
		expect(t, []any{got["state"], got["again_at"], got["ended_at"], got["rang_at"]},
			[]any{"dismissed", nil, "2027-03-22T09:01:07+01:00", "2027-03-22T09:01:00+01:00"})
		a.unchanged(func() {
			a.refused(409, "not_ringing", "POST", "/rings/"+id+"/dismiss", nil)
			a.refused(409, "not_ringing", "POST", "/rings/"+id+"/snooze", record{"minutes": 5})
		})
	}
	a.forward("2027-03-22T09:00:00Z")
	expect(t, pick(a.rings(""), "state"), []string{"dismissed", "dismissed"})
}

func TestRule23ASnoozeTouchesOneRingOnly(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-22", daily()))
	a.add(alarm("10:00", "2027-03-22", daily()))
	a.forward("2027-03-22T09:00:00Z")
	alarms, other := a.call("GET", "/alarms", nil), a.one("rings", "rg_2")
	a.snooze("rg_1", 60)
	expect(t, a.call("GET", "/alarms", nil), alarms)
	expect(t, a.one("rings", "rg_2"), other)
	a.dismiss("rg_1")
	expect(t, a.call("GET", "/alarms", nil), alarms)
	expect(t, a.one("rings", "rg_2"), other)
	a.forward("2027-03-23T09:00:00Z")
	expect(t, pick(a.rings("?state=ringing"), "due"), []string{"2027-03-23T10:00:00+01:00", "2027-03-23T10:00:00+01:00"})
}

func TestRule23TwoRingsOfOneAlarmStayApart(t *testing.T) {
	a := start(t)
	a.add(reminder("10:00", "2027-03-22", nil))
	a.forward("2027-03-22T09:00:00Z")
	a.change("al_1", record{"time": "10:05", "on": true})
	a.snooze("rg_1", 5)
	a.forward("2027-03-22T09:05:00Z")
	expect(t, pick(a.rings("?state=ringing&source_id=al_1"), "id"), []string{"rg_1", "rg_2"})
	a.dismiss("rg_1")
	expect(t, pick(a.rings("?state=ringing&source_id=al_1"), "id"), []string{"rg_2"})
}

func TestRule24RingsOutliveTheirSource(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-22", daily()))
	a.startTimer("Tea", 3600)
	a.forward("2027-03-22T09:30:00Z")
	before := a.rings("?state=missed")
	a.call("DELETE", "/alarms/al_1", nil)
	a.call("DELETE", "/timers/tm_1", nil)
	expect(t, a.rings(""), before)
	expect(t, pick(a.rings("?source_id=al_1"), "id"), []string{"rg_1"})
	expect(t, pick(a.rings("?source_id=tm_1"), "id"), []string{"rg_2"})
}

func TestRule25ATimerCountsRealSeconds(t *testing.T) {
	a := at(t, "2027-03-28T01:59:00", "Europe/Berlin")
	expect(t, a.startTimer("Over the skip", 120), record{
		"id": "tm_1", "label": "Over the skip", "seconds": 120, "state": "running", "seconds_left": 120, "ends_at": "2027-03-28T03:01:00+02:00",
	})
	a.forward("2027-03-28T01:00:59Z")
	expect(t, a.one("timers", "tm_1")["seconds_left"], 1)
	a.forward("2027-03-28T01:01:00Z")
	expect(t, a.one("timers", "tm_1"), record{
		"id": "tm_1", "label": "Over the skip", "seconds": 120, "state": "done", "seconds_left": 0, "ends_at": nil,
	})
	expect(t, pick(a.rings("?state=ringing"), "due"), []string{"2027-03-28T03:01:00+02:00"})
	b := at(t, "2027-10-31T00:30:00", "Europe/Berlin")
	expect(t, b.startTimer("Over the double hour", 86400)["ends_at"], "2027-10-31T23:30:00+01:00")
}

func TestRule26PausingKeepsTheSecondsLeft(t *testing.T) {
	a := start(t)
	a.startTimer("Tea", 100)
	a.forward("2027-03-22T08:00:30Z")
	paused := a.call("PATCH", "/timers/tm_1", record{"state": "paused"})
	expect(t, []any{paused["state"], paused["seconds_left"], paused["ends_at"], paused["seconds"]}, []any{"paused", 70, nil, 100})
	a.forward("2027-03-22T09:00:00Z")
	a.unchanged(func() { expect(t, a.call("PATCH", "/timers/tm_1", record{"state": "paused"}), paused) })
	expect(t, a.rings(""), []any{})
	running := a.call("PATCH", "/timers/tm_1", record{"state": "running"})
	expect(t, []any{running["state"], running["seconds_left"], running["ends_at"]}, []any{"running", 70, "2027-03-22T10:01:10+01:00"})
	a.unchanged(func() { expect(t, a.call("PATCH", "/timers/tm_1", record{"state": "running"}), running) })
	a.forward("2027-03-22T09:01:09Z")
	expect(t, a.call("PATCH", "/timers/tm_1", record{"state": "paused"})["seconds_left"], 1)
	a.call("PATCH", "/timers/tm_1", record{"state": "running"})
	a.forward("2027-03-22T09:01:10Z")
	expect(t, pick(a.rings("?state=ringing"), "source_id"), []string{"tm_1"})
}

func TestRule27ADoneTimerStaysDone(t *testing.T) {
	a := start(t)
	a.startTimer("Tea", 1)
	a.forward("2027-03-22T08:00:01Z")
	for _, state := range []string{"paused", "running"} {
		a.unchanged(func() { a.refused(409, "timer_done", "PATCH", "/timers/tm_1", record{"state": state}) })
	}
	a.refused(400, "malformed", "PATCH", "/timers/tm_1", record{"state": "done"})
}

func TestRule28DeletingATimer(t *testing.T) {
	a := start(t)
	for n := range 3 {
		a.startTimer(fmt.Sprint(n), 1)
	}
	a.startTimer("running", 600)
	a.startTimer("paused", 600)
	a.call("PATCH", "/timers/tm_5", record{"state": "paused"})
	a.forward("2027-03-22T08:00:01Z")
	expect(t, pick(list(a.call("GET", "/timers?state=done", nil), "timers"), "id"), []string{"tm_1", "tm_2", "tm_3"})
	a.snooze("rg_2", 5)
	for n := 1; n <= 5; n++ {
		if n != 3 {
			a.call("DELETE", numbered("/timers/tm_", n), nil)
		}
	}
	a.forward("2027-03-22T08:20:00Z")
	expect(t, pick(a.rings(""), "state"), []string{"dismissed", "dismissed", "missed"})
	expect(t, pick(a.rings(""), "ended_at"), []string{"2027-03-22T09:00:01+01:00", "2027-03-22T09:00:01+01:00", "2027-03-22T09:10:01+01:00"})
	expect(t, pick(list(a.call("GET", "/timers", nil), "timers"), "id"), []string{"tm_3"})
}
