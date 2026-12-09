package tests

import (
	"fmt"
	"testing"
)

func TestRule29AlarmsAreNarrowed(t *testing.T) {
	a := start(t)
	for n, label := range []string{"Water the PLANTS", "Call Jörg", "100% sure_thing", "Other"} {
		body := alarm("10:00", "2027-03-23", nil)
		if n%2 == 1 {
			body = reminder("10:00", "2027-03-23", nil)
		}
		body["label"], body["notes"] = label, fmt.Sprint("About plants ", n)
		a.add(body)
	}
	a.change("al_4", record{"on": false, "notes": "nothing"})
	for query, want := range map[string][]string{
		"":                           {"al_1", "al_2", "al_3", "al_4"},
		"?q=plants":                  {"al_1", "al_2", "al_3"},
		"?q=Water+the":               {"al_1"},
		"?q=J%C3%96RG":               {"al_2"},
		"?q=%25":                     {"al_3"},
		"?q=_":                       {"al_3"},
		"?q=nowhere":                 {},
		"?kind=reminder":             {"al_2", "al_4"},
		"?on=false":                  {"al_4"},
		"?on=true&kind=alarm&q=SURE": {"al_3"},
		"?on=true&kind=reminder":     {"al_2"},
	} {
		got := pick(list(a.call("GET", "/alarms"+query, nil), "alarms"), "id")
		if !same(got, want) {
			t.Errorf("%s found %v, not %v", query, got, want)
		}
	}
}

func TestRule29AllOnOnePageByNumber(t *testing.T) {
	a := start(t)
	want := []string{}
	timers := []string{}
	for n := 1; n <= 120; n++ {
		a.add(alarm(fmt.Sprintf("%02d:00", 23-n%20), "2027-03-23", nil))
		a.startTimer("Tea", 1000-n)
		want, timers = append(want, numbered("al_", n)), append(timers, numbered("tm_", n))
	}
	expect(t, pick(list(a.call("GET", "/alarms", nil), "alarms"), "id"), want)
	expect(t, pick(list(a.call("GET", "/timers", nil), "timers"), "id"), timers)
}

func TestTimersAreNarrowedByState(t *testing.T) {
	a := start(t)
	a.startTimer("done", 1)
	a.startTimer("paused", 100)
	a.startTimer("running", 100)
	a.call("PATCH", "/timers/tm_2", record{"state": "paused"})
	a.forward("2027-03-22T08:00:01Z")
	for _, state := range []string{"done", "paused", "running"} {
		expect(t, pick(list(a.call("GET", "/timers?state="+state, nil), "timers"), "label"), []string{state})
	}
}

func TestRule30Ranges(t *testing.T) {
	a := start(t)
	for _, query := range []string{
		"from=2027-03-22T00:00:00Z", "to=2027-03-22T00:00:00Z",
		"from=2027-03-22T00:00:00Z&to=2027-03-22T00:00:00Z", "from=2027-03-22T00:00:01Z&to=2027-03-22T00:00:00Z",
		"from=2027-03-22T00:00:00Z&to=2027-03-22T01:00:00%2B01:00",
		"from=2027-03-01T00:00:00Z&to=2027-06-01T00:00:01Z",
		"from=2027-03-22T00:00:00&to=2027-03-23T00:00:00", "from=2027-03-22&to=2027-03-23",
		"from=2027-02-30T00:00:00Z&to=2027-03-23T00:00:00Z", "from=today&to=2027-03-23T00:00:00Z",
	} {
		a.refused(422, "bad_range", "GET", "/rings?"+query, nil)
	}
	a.rings("?from=2027-03-01T00:00:00Z&to=2027-06-01T00:00:00Z")
	a.rings("?from=2027-03-01T00:00:00%2B01:00&to=2027-03-01T00:00:00Z")
}

func TestRules30And31TheEdgesOfARange(t *testing.T) {
	a := start(t)
	a.add(alarm("09:00", "2027-03-01", daily()))
	a.forward("2027-03-24T08:00:00Z")
	expect(t, pick(a.rings(""), "due"), []string{"2027-03-23T09:00:00+01:00", "2027-03-24T09:00:00+01:00"})
	expect(t, a.days("al_1", "2027-03-26", "2027-03-27"), []string{"2027-03-26T09:00:00+01:00"})
	query := "?from=2027-03-24T08:00:00Z&to=2027-03-25T08:00:00Z"
	expect(t, pick(a.rings(query), "due"), []string{"2027-03-24T09:00:00+01:00"})
	query = "?from=2027-03-24T08:00:01Z&to=2027-03-25T08:00:01Z"
	expect(t, pick(a.rings(query), "due"), []string{"2027-03-25T09:00:00+01:00"})
}

func TestRule31ASnoozedRingIsListedByItsDue(t *testing.T) {
	a := start(t)
	a.startTimer("Tea", 60)
	a.forward("2027-03-22T08:01:00Z")
	a.snooze("rg_1", 60)
	expect(t, a.rings("?from=2027-03-22T08:30:00Z&to=2027-03-22T10:00:00Z"), []any{})
	expect(t, pick(a.rings("?from=2027-03-22T08:01:00Z&to=2027-03-22T08:01:01Z"), "state"), []string{"snoozed"})
}

func TestRule31TheOrderOfWaitingRings(t *testing.T) {
	a := start(t)
	a.startTimer("Tea", 3600)
	a.startTimer("Egg", 3599)
	a.add(alarm("10:00", "2027-03-22", nil))
	a.add(alarm("10:00", "2027-03-22", nil))
	a.startTimer("Rice", 3600)
	found := a.rings("")
	expect(t, pick(found, "source_id"), []string{"tm_2", "al_1", "al_2", "tm_1", "tm_3"})
	expect(t, found[0], record{
		"id": nil, "source_id": "tm_2", "kind": "timer", "label": "Egg", "notes": "", "due": "2027-03-22T09:59:59+01:00",
		"state": "waiting", "snoozes": 0, "rang_at": nil, "again_at": nil, "ended_at": nil,
	})
}

func TestRule31FiftyToAPage(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-22", daily()))
	ask := func(page string, days string) (int, any) {
		answer := a.call("GET", "/rings?from=2027-03-22T00:00:00Z&to="+days+"T00:00:00Z"+page, nil)
		return len(list(answer, "rings")), []any{answer["page"], answer["more"]}
	}
	for _, one := range []struct {
		page, to string
		count    int
		rest     any
	}{
		{"", "2027-05-11", 50, []any{1, false}}, {"", "2027-05-12", 50, []any{1, true}},
		{"&page=1", "2027-05-12", 50, []any{1, true}}, {"&page=2", "2027-05-12", 1, []any{2, false}},
	} {
		count, rest := ask(one.page, one.to)
		expect(t, []any{count, rest}, []any{one.count, one.rest})
	}
	second := a.rings("?from=2027-03-22T00:00:00Z&to=2027-05-12T00:00:00Z&page=2")
	expect(t, second[0]["due"], "2027-05-11T10:00:00+02:00")
	for _, page := range []string{"0", "-1", "x", "1.5", ""} {
		a.refused(400, "malformed", "GET", "/rings?page="+page, nil)
	}
}

func TestRule32EveryDayAheadButTheSkippedOne(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-22", daily()))
	a.change("al_1", record{"skip_next": true})
	a.add(alarm("10:00", "2027-03-22", daily()))
	a.change("al_2", record{"on": false})
	a.startTimer("Tea", 60)
	a.call("PATCH", "/timers/tm_1", record{"state": "paused"})
	found := a.rings("?state=waiting&from=2027-03-20T00:00:00Z&to=2027-03-26T00:00:00Z")
	expect(t, pick(found, "due"), []string{"2027-03-23T10:00:00+01:00", "2027-03-24T10:00:00+01:00", "2027-03-25T10:00:00+01:00"})
	expect(t, pick(found, "source_id"), []string{"al_1", "al_1", "al_1"})
}

func TestRingsAreNarrowedByStateAndSource(t *testing.T) {
	a := start(t)
	for n, label := range []string{"dismissed", "missed", "snoozed", "ringing", "waiting"} {
		a.startTimer(label, []int{1, 1, 600, 601, 700}[n])
	}
	a.forward("2027-03-22T08:00:01Z")
	a.dismiss("rg_1")
	a.forward("2027-03-22T08:10:01Z")
	a.snooze("rg_3", 5)
	for _, state := range []string{"dismissed", "missed", "snoozed", "ringing", "waiting"} {
		expect(t, pick(a.rings("?state="+state), "label"), []string{state})
	}
	expect(t, pick(a.rings("?source_id=tm_5"), "state"), []string{"waiting"})
	expect(t, a.rings("?source_id=tm_5&state=missed"), []any{})
}

// The offset that from is written with is only a way to write the moment.
func TestRule32ARangeAheadIsTheSameInEveryOffset(t *testing.T) {
	a := start(t)
	a.add(alarm("06:45", "2027-03-22", record{"every": "week", "weekdays": weekdays[:5]}))
	for _, span := range []string{
		"from=2027-04-05T00:00:00Z&to=2027-04-10T00:00:00Z",
		"from=2027-04-04T20:00:00-04:00&to=2027-04-09T20:00:00-04:00",
		"from=2027-04-04T13:00:00-11:00&to=2027-04-09T13:00:00-11:00",
		"from=2027-04-05T14:00:00%2B14:00&to=2027-04-10T14:00:00%2B14:00",
	} {
		expect(t, pick(a.rings("?"+span), "due"), []string{
			"2027-04-05T06:45:00+02:00", "2027-04-06T06:45:00+02:00", "2027-04-07T06:45:00+02:00",
			"2027-04-08T06:45:00+02:00", "2027-04-09T06:45:00+02:00",
		})
	}
}
