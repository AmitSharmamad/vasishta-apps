package tests

import "testing"

func TestRule4TheLocalTimeStaysWhenTheClocksChange(t *testing.T) {
	a := start(t)
	a.add(alarm("06:45", "2027-03-27", daily()))
	expect(t, a.days("al_1", "2027-03-27", "2027-03-29"), []string{"2027-03-27T06:45:00+01:00", "2027-03-28T06:45:00+02:00"})
	a.forward("2027-03-28T04:44:59Z")
	expect(t, a.rings("?state=ringing"), []any{})
	a.forward("2027-03-28T04:45:00Z")
	expect(t, pick(a.rings("?state=ringing"), "rang_at"), []string{"2027-03-28T06:45:00+02:00"})
	a.forward("2027-10-30T12:00:00Z")
	expect(t, a.days("al_1", "2027-10-30", "2027-11-01"), []string{"2027-10-30T06:45:00+02:00", "2027-10-31T06:45:00+01:00"})
}

type changeCase struct{ now, zone, time, date, want string }

func TestRule5ATimeThatNeverHappensRingsLater(t *testing.T) {
	cases(t, map[string]changeCase{
		"just before the skip":   {"2027-03-22T09:00:00", "Europe/Berlin", "01:59", "2027-03-28", "2027-03-28T01:59:00+01:00"},
		"its first minute":       {"2027-03-22T09:00:00", "Europe/Berlin", "02:00", "2027-03-28", "2027-03-28T03:00:00+02:00"},
		"its middle":             {"2027-03-22T09:00:00", "Europe/Berlin", "02:30", "2027-03-28", "2027-03-28T03:30:00+02:00"},
		"its last minute":        {"2027-03-22T09:00:00", "Europe/Berlin", "02:59", "2027-03-28", "2027-03-28T03:59:00+02:00"},
		"just after":             {"2027-03-22T09:00:00", "Europe/Berlin", "03:00", "2027-03-28", "2027-03-28T03:00:00+02:00"},
		"Lisbon":                 {"2027-03-22T09:00:00", "Europe/Lisbon", "01:30", "2027-03-28", "2027-03-28T02:30:00+01:00"},
		"New York":               {"2027-03-12T09:00:00", "America/New_York", "02:30", "2027-03-14", "2027-03-14T03:30:00-04:00"},
		"a skip of half an hour": {"2027-09-22T09:00:00", "Australia/Lord_Howe", "02:15", "2027-10-03", "2027-10-03T02:45:00+11:00"},
		"into the next day":      {"2027-03-22T09:00:00", "America/Nuuk", "23:30", "2027-03-27", "2027-03-28T00:30:00-01:00"},
		"a skip at midnight":     {"2027-03-01T09:00:00", "America/Havana", "00:30", "2027-03-14", "2027-03-14T01:30:00-04:00"},
	}, checkChange)
}

func TestRule6ATimeThatHappensTwiceRingsAtTheFirst(t *testing.T) {
	cases(t, map[string]changeCase{
		"just before":       {"2027-10-22T09:00:00", "Europe/Berlin", "01:59", "2027-10-31", "2027-10-31T01:59:00+02:00"},
		"its first minute":  {"2027-10-22T09:00:00", "Europe/Berlin", "02:00", "2027-10-31", "2027-10-31T02:00:00+02:00"},
		"its last minute":   {"2027-10-22T09:00:00", "Europe/Berlin", "02:59", "2027-10-31", "2027-10-31T02:59:00+02:00"},
		"just after":        {"2027-10-22T09:00:00", "Europe/Berlin", "03:00", "2027-10-31", "2027-10-31T03:00:00+01:00"},
		"New York":          {"2027-11-02T09:00:00", "America/New_York", "01:30", "2027-11-07", "2027-11-07T01:30:00-04:00"},
		"half an hour":      {"2027-03-22T09:00:00", "Australia/Lord_Howe", "01:45", "2027-04-04", "2027-04-04T01:45:00+11:00"},
		"before a midnight": {"2027-10-22T09:00:00", "America/Nuuk", "23:30", "2027-10-30", "2027-10-30T23:30:00-01:00"},
	}, checkChange)
}

func checkChange(t *testing.T, given changeCase) {
	a := at(t, given.now, given.zone)
	once := a.add(alarm(given.time, given.date, nil))
	expect(t, []any{once["time"], once["date"], once["next_ring"]}, []any{given.time, given.date, given.want})
	a.add(alarm(given.time, given.date, daily()))
	a.forward(utc(read(given.want)))
	got := a.rings("?state=ringing")
	expect(t, pick(got, "due"), []string{given.want, given.want})
	a.forward(utc(read(given.want).Add(23 * 3600e9)))
	expect(t, len(a.rings("?state=missed")), 2)
}

func TestRule6TheSecondOfTheTwoIsNotUsed(t *testing.T) {
	a := at(t, "2027-10-31T01:00:00", "Europe/Berlin")
	a.forward("2027-10-31T00:30:00Z") // 02:30 for the first time.
	a.refused(422, "nothing_ahead", "POST", "/alarms", alarm("02:30", "2027-10-31", nil))
	a.refused(422, "nothing_ahead", "POST", "/alarms", alarm("02:10", "2027-10-31", nil))
	expect(t, a.add(alarm("02:31", "2027-10-31", nil))["next_ring"], "2027-10-31T02:31:00+02:00")
	a.forward("2027-10-31T01:10:00Z") // 02:10 for the second time.
	a.refused(422, "nothing_ahead", "POST", "/alarms", alarm("02:40", "2027-10-31", nil))
	expect(t, a.add(alarm("02:40", "2027-10-31", daily()))["next_ring"], "2027-11-01T02:40:00+01:00")
}

func TestRule7ASkippedTimeIsAheadUntilItsLaterMoment(t *testing.T) {
	a := at(t, "2027-03-28T01:00:00", "Europe/Berlin")
	a.forward("2027-03-28T01:29:59Z") // 03:29:59 summer time.
	expect(t, a.add(alarm("02:30", "2027-03-28", nil))["next_ring"], "2027-03-28T03:30:00+02:00")
	a.forward("2027-03-28T01:30:00Z")
	expect(t, len(a.rings("?state=ringing")), 1)
	a.refused(422, "nothing_ahead", "POST", "/alarms", alarm("02:30", "2027-03-28", nil))
}

func TestRule8ADayDoesNotRingAgainAfterAMove(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-22", daily())) // Rings.
	a.add(alarm("10:00", "2027-03-22", daily())) // Is skipped.
	a.change("al_2", record{"skip_next": true})
	a.add(alarm("10:00", "2027-03-22", daily())) // Is off, so its day is not used up.
	a.change("al_3", record{"on": false})
	a.forward("2027-03-22T09:30:00Z")
	a.change("al_3", record{"on": true})
	a.move("America/New_York") // 05:30 there.
	found := list(a.call("GET", "/alarms", nil), "alarms")
	expect(t, pick(found, "next_ring"), []string{"2027-03-23T10:00:00-04:00", "2027-03-23T10:00:00-04:00", "2027-03-22T10:00:00-04:00"})
	a.forward("2027-03-22T14:00:00Z")
	expect(t, pick(a.rings("?state=ringing"), "source_id"), []string{"al_3"})
}

func TestRule8AMissedDayIsUsedUp(t *testing.T) {
	a := start(t)
	a.add(alarm("12:00", "2027-03-22", daily()))
	a.move("Asia/Tokyo")
	a.move("Europe/Berlin")
	expect(t, a.one("alarms", "al_1")["next_ring"], "2027-03-23T12:00:00+01:00")
	a.forward("2027-03-22T11:00:00Z")
	expect(t, len(a.rings("?state=ringing")), 0)
}

func TestRule16TimersAndSnoozedRingsKeepTheirMoment(t *testing.T) {
	a := start(t)
	a.add(alarm("06:45", "2027-03-23", nil))
	a.startTimer("Tea", 60)
	a.startTimer("Bread", 7200)
	a.forward("2027-03-22T08:01:00Z")
	a.snooze("rg_1", 30)
	expect(t, a.move("Europe/Lisbon"), record{"now": "2027-03-22T08:01:00+00:00", "time_zone": "Europe/Lisbon", "missed": []any{}})
	expect(t, a.one("alarms", "al_1")["next_ring"], "2027-03-23T06:45:00+00:00")
	expect(t, a.one("timers", "tm_2")["ends_at"], "2027-03-22T10:00:00+00:00")
	expect(t, a.one("timers", "tm_2")["seconds_left"], 7140)
	expect(t, a.one("rings", "rg_1")["again_at"], "2027-03-22T08:31:00+00:00")
	a.forward("2027-03-22T08:31:00Z")
	expect(t, a.one("rings", "rg_1")["state"], "ringing")
}

func TestRule17AMoveJumpsOverRings(t *testing.T) {
	a := start(t)
	inbox := receive(t)
	a.call("POST", "/webhooks", record{"url": inbox.url, "token": "secret-token"})
	body := reminder("17:00", "2027-03-22", daily()) // Exactly now in Tokyo.
	body["notes"] = "With water"
	a.add(body)
	a.add(alarm("17:01", "2027-03-22", daily()))
	a.add(alarm("09:01", "2027-03-22", nil))
	a.add(alarm("09:00", "2027-03-22", daily())) // Already past in Berlin, so not jumped over.
	a.add(alarm("12:00", "2027-03-22", daily()))
	a.change("al_5", record{"skip_next": true})
	a.add(alarm("12:00", "2027-03-22", daily()))
	a.change("al_6", record{"on": false})
	got := a.move("Asia/Tokyo")
	now := "2027-03-22T17:00:00+09:00"
	missed := func(id, source, kind, notes, due string) record {
		return record{
			"id": id, "source_id": source, "kind": kind, "label": "Wake up", "notes": notes, "due": due, "state": "missed",
			"snoozes": 0, "rang_at": nil, "again_at": nil, "ended_at": now,
		}
	}
	want := []record{
		missed("rg_1", "al_1", "reminder", "With water", now),
		missed("rg_2", "al_3", "alarm", "", "2027-03-22T09:01:00+09:00"),
	}
	expect(t, got, record{"now": now, "time_zone": "Asia/Tokyo", "missed": want})
	expect(t, a.rings("?state=missed"), []record{want[1], want[0]})
	found := list(a.call("GET", "/alarms", nil), "alarms")
	expect(t, pick(found, "on"), []bool{true, true, false, true, true, false})
	expect(t, pick(found, "skipped"), []any{nil, nil, nil, nil, nil, nil})
	expect(t, pick(found, "next_ring"), []any{
		"2027-03-23T17:00:00+09:00", "2027-03-22T17:01:00+09:00", nil, "2027-03-23T09:00:00+09:00", "2027-03-23T12:00:00+09:00", nil,
	})
	a.forward("2027-03-22T08:01:00Z")
	expect(t, pick(list(a.control("GET", "/deliveries", nil), "deliveries"), "ring_id"), []string{"rg_3"})
	a.refused(409, "not_ringing", "POST", "/rings/rg_1/snooze", record{"minutes": 5})
	a.refused(409, "not_ringing", "POST", "/rings/rg_1/dismiss", nil)
}

func TestRule17AMoveOfMoreThanADayJumpsOverTwo(t *testing.T) {
	a := start(t)
	a.move("Pacific/Pago_Pago") // 21:00 on Sunday.
	a.add(alarm("21:30", "2027-03-21", daily()))
	a.add(alarm("21:15", "2027-03-21", daily()))
	a.change("al_2", record{"skip_next": true})
	got := a.move("Pacific/Kiritimati") // 22:00 on Monday.
	missed := list(got, "missed")
	expect(t, pick(missed, "source_id"), []string{"al_1", "al_1", "al_2"})
	expect(t, pick(missed, "due"), []string{"2027-03-21T21:30:00+14:00", "2027-03-22T21:30:00+14:00", "2027-03-22T21:15:00+14:00"})
	expect(t, a.lastUsed("al_2"), "2027-03-22")
}

func TestRule17OnlyTheMomentCounts(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-22", nil))
	expect(t, a.happen("travel", record{"time_zone": "America/New_York"})["missed"], []any{})
	a.forward("2027-03-22T13:59:59Z")
	expect(t, a.rings("?state=ringing"), []any{})
	a.forward("2027-03-22T14:00:00Z")
	expect(t, pick(a.rings("?state=ringing"), "due"), []string{"2027-03-22T10:00:00-04:00"})
}

func TestRule18TheSameZoneChangesNothing(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-22", daily()))
	a.change("al_1", record{"skip_next": true})
	a.unchanged(func() {
		expect(t, a.move("Europe/Berlin"), record{"now": "2027-03-22T09:00:00+01:00", "time_zone": "Europe/Berlin", "missed": []any{}})
	})
}

func TestWhatIsNotATimeZone(t *testing.T) {
	a := start(t)
	for _, zone := range []string{"", "Local", "Berlin", "Europe/Nowhere", "Europe", "+01:00", "../Europe/Berlin", "/etc/localtime"} {
		a.unchanged(func() { a.refused(422, "bad_time", "PUT", "/time-zone", record{"time_zone": zone}) })
	}
}
