package tests

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

// filled is a clock with one of everything: al_1 repeats, tm_1 runs, tm_2 is done, rg_1 rings.
func filled(t *testing.T) *app {
	t.Helper()
	a := start(t)
	a.call("POST", "/webhooks", record{"url": receive(t).url, "token": "secret-token"})
	a.add(alarm("10:00", "2027-03-22", daily()))
	a.startTimer("Tea", 3600)
	a.startTimer("Egg", 1)
	a.forward("2027-03-22T08:00:01Z")
	return a
}

// without is a body with one field left out, or with another value when one is given.
func without(body record, field string, value ...any) record {
	made := record{}
	for name, was := range body {
		made[name] = was
	}
	delete(made, field)
	if len(value) > 0 {
		made[field] = value[0]
	}
	return made
}

func TestTheStatusesOfTheReplies(t *testing.T) {
	a := filled(t)
	for _, one := range []struct {
		status       int
		method, path string
		body         any
	}{
		{200, "GET", "/alarms", nil}, {200, "GET", "/timers", nil}, {200, "GET", "/rings", nil},
		{201, "POST", "/alarms", alarm("10:00", "2027-03-23", nil)}, {201, "POST", "/timers", record{"label": "x", "seconds": 5}},
		{201, "POST", "/webhooks", record{"url": "https://example.test/x", "token": "12345678"}},
		{200, "PATCH", "/alarms/al_1", record{"label": "x"}}, {200, "PATCH", "/timers/tm_1", record{"state": "paused"}},
		{200, "POST", "/rings/rg_1/snooze", record{"minutes": 1}}, {200, "POST", "/rings/rg_1/dismiss", nil},
		{200, "PUT", "/time-zone", record{"time_zone": "Asia/Tokyo"}},
		{204, "DELETE", "/alarms/al_1", nil}, {204, "DELETE", "/timers/tm_1", nil}, {204, "DELETE", "/webhooks/wh_1", nil},
	} {
		status, answer := a.send(one.method, a.api+one.path, one.body)
		if status != one.status || (status == 204) != (answer == nil) {
			t.Errorf("%s %s answered %d %v, not %d", one.method, one.path, status, answer, one.status)
		}
	}
}

func TestMalformedAlarms(t *testing.T) {
	a := filled(t)
	good := alarm("10:00", "2027-03-23", nil)
	bad := func(field string, values ...any) {
		for _, value := range values {
			a.unchanged(func() { a.refused(400, "malformed", "POST", "/alarms", without(good, field, value)) })
			a.unchanged(func() { a.refused(400, "malformed", "PATCH", "/alarms/al_1", record{field: value}) })
		}
	}
	for _, field := range []string{"kind", "label", "time", "date"} {
		a.refused(400, "malformed", "POST", "/alarms", without(good, field))
	}
	bad("kind", "timer", nil, 5)
	bad("label", "", strings.Repeat("x", 101), nil, 5)
	bad("notes", strings.Repeat("x", 1001), nil, 5)
	bad("time", nil, 645)
	bad("date", nil, 20270323)
	bad("id", "al_9")
	bad("next_ring", "2027-03-23T10:00:00+01:00")
	bad("repeat", "day", []any{}, record{}, record{"interval": 1}, record{"every": "year"}, record{"every": nil}, record{"every": "day", "count": 3},
		record{"every": "day", "interval": 0}, record{"every": "day", "interval": 91}, record{"every": "day", "interval": 1.5},
		record{"every": "day", "interval": nil}, record{"every": "day", "interval": "1"}, record{"every": "day", "until": 5},
		record{"every": "week", "weekdays": "tuesday"}, record{"every": "week", "weekdays": []string{"tue"}}, record{"every": "week", "weekdays": []any{2}})
	for _, body := range []record{{"on": nil}, {"on": "true"}, {"on": 1}, {"skip_next": nil}, {"skip_next": "yes"}, {"skipped": nil}, {"kind": "alarm"}} {
		a.unchanged(func() { a.refused(400, "malformed", "PATCH", "/alarms/al_1", body) })
	}
	for _, body := range []record{{"on": true}, {"skip_next": true}} {
		for field, value := range body {
			a.refused(400, "malformed", "POST", "/alarms", without(good, field, value))
		}
	}
}

func TestTheLimitsOfTexts(t *testing.T) {
	a := start(t)
	for _, letter := range []string{"x", "ß", "🌱"} {
		body := alarm("10:00", "2027-03-23", nil)
		body["label"], body["notes"] = strings.Repeat(letter, 100), strings.Repeat(letter, 1000)
		got := a.add(body)
		expect(t, []any{got["label"], got["notes"]}, []any{body["label"], body["notes"]})
		a.refused(400, "malformed", "POST", "/alarms", without(body, "label", strings.Repeat(letter, 101)))
		a.startTimer(strings.Repeat(letter, 100), 5)
		a.refused(400, "malformed", "POST", "/timers", record{"label": strings.Repeat(letter, 101), "seconds": 5})
	}
	a.add(without(alarm("10:00", "2027-03-23", nil), "label", "x"))
}

func TestMalformedTimers(t *testing.T) {
	a := filled(t)
	for _, seconds := range []any{0, -1, 86401, 1.5, "5", nil, true} {
		a.unchanged(func() { a.refused(400, "malformed", "POST", "/timers", record{"label": "x", "seconds": seconds}) })
	}
	expect(t, a.startTimer("x", 86400)["ends_at"], "2027-03-23T09:00:01+01:00")
	for _, body := range []record{{"label": "x"}, {"seconds": 5}, {"label": "", "seconds": 5}, {"label": nil, "seconds": 5}, {"label": "x", "seconds": 5, "notes": "y"}} {
		a.refused(400, "malformed", "POST", "/timers", body)
	}
	for _, body := range []record{{}, {"state": nil}, {"state": "stopped"}, {"state": "paused", "seconds": 5}, {"state": "paused", "label": "x"}} {
		a.refused(400, "malformed", "PATCH", "/timers/tm_1", body)
	}
}

// A whole number written with a fraction of zero or an exponent is whole, as an integer in the
// OpenAPI file; one with a fraction is not.
func TestWholeNumbersWrittenAnotherWay(t *testing.T) {
	a := filled(t)
	expect(t, a.call("POST", "/timers", `{"label": "x", "seconds": 600.0}`)["seconds"], 600)
	expect(t, a.call("POST", "/timers", `{"label": "x", "seconds": 6e2}`)["seconds"], 600)
	expect(t, a.call("POST", "/alarms", `{"kind": "alarm", "label": "x", "time": "10:00", "date": "2027-03-23", "repeat": {"every": "day", "interval": 2.0}}`)["repeat"].(record)["interval"], 2)
	expect(t, a.call("POST", "/rings/rg_1/snooze", `{"minutes": 5.0}`)["again_at"], "2027-03-22T09:05:01+01:00")
	a.unchanged(func() { a.refused(400, "malformed", "POST", "/timers", `{"label": "x", "seconds": 600.5}`) })
	a.unchanged(func() { a.refused(400, "malformed", "POST", "/timers", `{"label": "x", "seconds": 1e100}`) })
}

func TestMalformedBodiesAndQueries(t *testing.T) {
	a := filled(t)
	for _, one := range [][2]string{
		{"POST", "/alarms"}, {"PATCH", "/alarms/al_1"}, {"POST", "/timers"}, {"PATCH", "/timers/tm_1"},
		{"POST", "/rings/rg_1/snooze"}, {"PUT", "/time-zone"}, {"POST", "/webhooks"},
	} {
		for _, body := range []string{"{", "[]", "null", `"x"`, "{} {}", `{"unknown": 1}`} {
			a.unchanged(func() { a.refused(400, "malformed", one[0], one[1], body) })
		}
	}
	a.unchanged(func() {
		a.refused(400, "malformed", "POST", "/rings/rg_1/dismiss", record{"unknown": 1})
		for _, zone := range []any{nil, 5} {
			a.refused(400, "malformed", "PUT", "/time-zone", record{"time_zone": zone})
		}
		a.refused(400, "malformed", "PUT", "/time-zone", record{"time_zone": "Asia/Tokyo", "now": "x"})
	})
	for _, path := range []string{
		"/alarms?kind=timer", "/alarms?on=yes", "/alarms?on=1", "/alarms?state=on", "/alarms?Q=x", "/timers?state=waiting", "/timers?q=x",
		"/rings?state=done", "/rings?kind=alarm", "/rings?limit=5", "/alarms?kind=", "/timers?state=",
	} {
		a.refused(400, "malformed", "GET", path, nil)
	}
}

// The API file says that these bodies are needed, and no body at all is not JSON.
func TestAnEmptyBodyIsMalformed(t *testing.T) {
	cases(t, map[string][2]string{
		"create_alarm": {"POST", "/alarms"}, "change_alarm": {"PATCH", "/alarms/al_1"}, "start_timer": {"POST", "/timers"},
		"set_timer_state": {"PATCH", "/timers/tm_1"}, "snooze_ring": {"POST", "/rings/rg_1/snooze"},
		"move_time_zone": {"PUT", "/time-zone"}, "create_webhook": {"POST", "/webhooks"},
	}, func(t *testing.T, given [2]string) {
		filled(t).refused(400, "malformed", given[0], given[1], nil)
	})
}

func TestRule34UnknownQueryParametersAreRefusedEverywhere(t *testing.T) {
	a := filled(t)
	for _, one := range []struct {
		method, path string
		body         any
	}{
		{"POST", "/alarms", alarm("10:00", "2027-03-23", nil)}, {"PATCH", "/alarms/al_1", record{"on": false}}, {"DELETE", "/alarms/al_1", nil},
		{"POST", "/timers", record{"label": "x", "seconds": 5}}, {"PATCH", "/timers/tm_1", record{"state": "paused"}}, {"DELETE", "/timers/tm_1", nil},
		{"POST", "/rings/rg_1/snooze", record{"minutes": 5}}, {"POST", "/rings/rg_1/dismiss", nil},
		{"PUT", "/time-zone", record{"time_zone": "Asia/Tokyo"}}, {"POST", "/webhooks", record{"url": "http://x.test", "token": "12345678"}},
		{"DELETE", "/webhooks/wh_1", nil},
	} {
		a.unchanged(func() { a.refused(400, "malformed", one.method, one.path+"?dry_run=true", one.body) })
	}
}

func TestWebhookBodies(t *testing.T) {
	a := start(t)
	good := record{"url": "http://example.test/hook", "token": "12345678"}
	for _, token := range []any{"1234567", strings.Repeat("x", 201), "with space", "tab\tinside", "line\ninside", "größer-als-8", nil, 12345678} {
		a.refused(400, "malformed", "POST", "/webhooks", without(good, "token", token))
	}
	for _, url := range []any{"", "example.test", "ftp://example.test", "/hook", nil, 5} {
		a.refused(400, "malformed", "POST", "/webhooks", without(good, "url", url))
	}
	a.refused(400, "malformed", "POST", "/webhooks", without(good, "url"))
	a.refused(400, "malformed", "POST", "/webhooks", without(good, "token"))
	expect(t, a.call("POST", "/webhooks", good), record{"id": "wh_1", "url": "http://example.test/hook"})
	expect(t, a.call("POST", "/webhooks", record{"url": "https://example.test", "token": strings.Repeat("~!", 100)}), record{"id": "wh_2", "url": "https://example.test"})
}

func TestBadTimes(t *testing.T) {
	a := filled(t)
	for _, clock := range []string{"", "6:45", "24:00", "06:60", "06:45:00", "0645", "6.45 pm", " 06:45", "-1:00", "06:45Z"} {
		a.unchanged(func() {
			a.refused(422, "bad_time", "POST", "/alarms", alarm(clock, "2027-03-23", nil))
			a.refused(422, "bad_time", "PATCH", "/alarms/al_1", record{"time": clock})
		})
	}
	for _, date := range []string{"", "2027-3-23", "2027-02-29", "2027-13-01", "23.03.2027", "tomorrow", "2027-03-23T00:00:00Z"} {
		a.unchanged(func() {
			a.refused(422, "bad_time", "POST", "/alarms", alarm("10:00", date, nil))
			a.refused(422, "bad_time", "PATCH", "/alarms/al_1", record{"date": date})
		})
	}
	expect(t, a.add(alarm("00:00", "2028-02-29", nil))["next_ring"], "2028-02-29T00:00:00+01:00")
	expect(t, a.add(alarm("23:59", "2027-03-22", nil))["next_ring"], "2027-03-22T23:59:00+01:00")
}

func TestNotFound(t *testing.T) {
	a := filled(t)
	for _, id := range []string{"al_2", "al_0", "al_01", "tm_1", "1", "al_", "al_x", "al_99999999999999999999"} {
		a.refused(404, "not_found", "PATCH", "/alarms/"+id, record{"label": "x"})
		a.refused(404, "not_found", "DELETE", "/alarms/"+id, nil)
	}
	for _, id := range []string{"tm_3", "al_1", "tm_+1"} {
		a.refused(404, "not_found", "PATCH", "/timers/"+id, record{"state": "paused"})
		a.refused(404, "not_found", "DELETE", "/timers/"+id, nil)
	}
	for _, id := range []string{"rg_2", "rg_0", "al_1", "null"} {
		a.refused(404, "not_found", "POST", "/rings/"+id+"/snooze", record{"minutes": 5})
		a.refused(404, "not_found", "POST", "/rings/"+id+"/dismiss", nil)
	}
	a.refused(404, "not_found", "DELETE", "/webhooks/wh_2", nil)
	for _, path := range []string{"/", "/alarm", "/alarms/al_1/rings", "/rings/rg_1/stop", "/reset", "/changes", "/happen", "/deliveries"} {
		a.refused(404, "not_found", "GET", path, nil)
	}
}

func TestAMethodAPathDoesNotHave(t *testing.T) {
	a := filled(t)
	for _, one := range [][2]string{
		{"PUT", "/alarms"}, {"DELETE", "/alarms"}, {"GET", "/alarms/al_1"}, {"PUT", "/alarms/al_1"}, {"GET", "/timers/tm_1"},
		{"POST", "/rings"}, {"GET", "/rings/rg_1/snooze"}, {"GET", "/time-zone"}, {"GET", "/webhooks"}, {"PATCH", "/webhooks/wh_1"},
	} {
		a.refused(405, "malformed", one[0], one[1], nil)
	}
}

func TestEveryErrorHasItsForm(t *testing.T) {
	a := filled(t)
	for _, path := range []string{"/alarms?x=1", "/nothing", "/rings?from=x&to=y"} {
		_, answer := a.send("GET", a.api+path, nil)
		fault, _ := answer["error"].(record)
		message, _ := fault["message"].(string)
		if _, isObject := fault["details"].(record); !isObject || message == "" || len(fault) != 3 || len(answer) != 1 {
			t.Errorf("%s answered %v", path, answer)
		}
	}
}

func TestWhichErrorComesFirst(t *testing.T) {
	a := filled(t)
	badRepeat := record{"every": "day", "until": "2000-01-01"}
	a.unchanged(func() {
		a.refused(400, "malformed", "PATCH", "/alarms/al_9", record{"time": "x", "kind": "alarm"})
		a.refused(400, "malformed", "POST", "/rings/rg_9/snooze", record{"minutes": 0})
		a.refused(400, "malformed", "PATCH", "/timers/tm_9", record{"state": "x"})
		a.refused(400, "malformed", "POST", "/alarms", record{"kind": "x", "label": "x", "time": "x", "date": "x"})
		a.refused(400, "malformed", "GET", "/rings?from=x&to=y&state=z", nil)
		a.refused(404, "not_found", "PATCH", "/alarms/al_9", record{"time": "x", "repeat": badRepeat})
		a.refused(404, "not_found", "PATCH", "/alarms/al_9", record{"repeat": badRepeat})
		a.refused(422, "bad_time", "POST", "/alarms", alarm("25:00", "2027-03-01", badRepeat))
		a.refused(422, "bad_time", "PATCH", "/alarms/al_1", record{"date": "x", "repeat": badRepeat})
		a.refused(422, "bad_repeat", "POST", "/alarms", alarm("10:00", "2027-03-01", badRepeat))
		a.refused(422, "bad_repeat", "PATCH", "/alarms/al_1", record{"repeat": badRepeat, "skip_next": true, "on": false})
		a.refused(422, "nothing_ahead", "PATCH", "/alarms/al_1", record{"repeat": nil, "date": "2027-03-01", "skip_next": true})
	})
}

func TestRule33ARefusalLeavesEveryFieldAsItWas(t *testing.T) {
	a := filled(t)
	a.forward("2027-03-22T09:00:00Z")
	a.unchanged(func() {
		a.refused(409, "nothing_to_skip", "PATCH", "/alarms/al_1", record{"label": "New", "notes": "New", "on": false, "skip_next": true})
		a.refused(422, "nothing_ahead", "PATCH", "/alarms/al_1", record{"label": "New", "date": "2027-03-01", "repeat": nil})
	})
	a.refused(422, "nothing_ahead", "POST", "/alarms", alarm("10:00", "2027-03-01", nil))
	expect(t, a.add(alarm("11:00", "2027-03-22", nil))["id"], "al_2")
}

func TestRule35IdsAreNeverUsedAgain(t *testing.T) {
	a := filled(t)
	a.call("DELETE", "/alarms/al_1", nil)
	a.call("DELETE", "/timers/tm_2", nil)
	a.call("DELETE", "/webhooks/wh_1", nil)
	expect(t, a.add(alarm("10:00", "2027-03-22", nil))["id"], "al_2")
	expect(t, a.startTimer("x", 5)["id"], "tm_3")
	expect(t, a.call("POST", "/webhooks", record{"url": "http://x.test", "token": "12345678"})["id"], "wh_2")
	a.refused(404, "not_found", "DELETE", "/alarms/al_1", nil)
}

// together runs the same request many times at once and counts the statuses.
func together(a *app, times int, method, path string, body func(n int) any) map[int]int {
	var lock sync.Mutex
	var all sync.WaitGroup
	counts := map[int]int{}
	for n := range times {
		all.Add(1)
		go func() {
			defer all.Done()
			status, _ := a.send(method, path, body(n))
			lock.Lock()
			defer lock.Unlock()
			counts[status]++
		}()
	}
	all.Wait()
	return counts
}

func TestRequestsAtTheSameTime(t *testing.T) {
	a := filled(t)
	nothing := func(int) any { return nil }
	expect(t, together(a, 20, "POST", a.api+"/rings/rg_1/dismiss", nothing), map[int]int{200: 1, 409: 19})
	expect(t, together(a, 20, "DELETE", a.api+"/alarms/al_1", nothing), map[int]int{204: 1, 404: 19})
	made := together(a, 40, "POST", a.api+"/alarms", func(n int) any {
		return without(alarm("10:00", "2027-03-22", nil), "label", fmt.Sprint(n))
	})
	expect(t, made, map[int]int{201: 40})
	found := map[any]bool{}
	for _, one := range list(a.call("GET", "/alarms", nil), "alarms") {
		found[one["label"]] = true
	}
	expect(t, len(found), 40)
	expect(t, together(a, 10, "PUT", a.controls+"/time", func(int) any { return record{"now": "2027-03-22T09:00:00Z"} }), map[int]int{200: 10})
	expect(t, len(a.rings("?state=ringing")), 41)
}

func TestRule34ABodyWhereNoneIsTaken(t *testing.T) {
	a := filled(t)
	a.unchanged(func() {
		for _, path := range []string{"/alarms/al_1", "/timers/tm_1", "/webhooks/wh_1"} {
			a.refused(400, "malformed", "DELETE", path, record{"skip_next": true})
		}
		for _, path := range []string{"/alarms", "/timers", "/rings"} {
			a.refused(400, "malformed", "GET", path, record{"state": "ringing"})
			a.call("GET", path, record{})
		}
	})
	a.call("DELETE", "/alarms/al_1", record{})
}

// A redirect would turn a POST into a GET, which answers 200 with nothing made.
func TestAPathWithTwoSlashesIsNotFound(t *testing.T) {
	a := filled(t)
	a.unchanged(func() {
		a.refused(404, "not_found", "POST", "//timers", record{"label": "Tea", "seconds": 5})
		a.refused(404, "not_found", "DELETE", "/alarms//al_1", nil)
		status, _ := a.send("POST", a.controls+"//reset", nil)
		expect(t, status, 404)
	})
}

func TestErrorsSayWhatToGive(t *testing.T) {
	a := start(t)
	for path, want := range map[string]string{
		"/alarms/al_1": "only DELETE and PATCH",
		"/rings?from=2027-04-05T00:00:00+02:00&to=2027-04-06T00:00:00+02:00": "+ is written %2B",
	} {
		_, answer := a.send("GET", a.api+path, nil)
		if message := answer["error"].(record)["message"].(string); !strings.Contains(message, want) {
			t.Errorf("%s answered %q", path, message)
		}
	}
}

func TestRule34ABrokenCharacterIsNeverSaved(t *testing.T) {
	a := start(t)
	a.unchanged(func() {
		for _, label := range []string{"Caf\xe9", `Tea \ud83d`, `\udc00`} {
			a.refused(400, "malformed", "POST", "/timers", `{"label": "`+label+`", "seconds": 60}`)
		}
	})
	for _, label := range []string{"Café 😀", `Caf\u00e9 \ud83d\ude00`} {
		made := a.call("POST", "/timers", `{"label": "`+label+`", "seconds": 60}`)
		expect(t, made["label"], "Café 😀")
	}
}

func TestASearchNotInUTF8IsNotAnEmptyList(t *testing.T) {
	a := start(t)
	a.add(without(alarm("10:00", "2027-03-22", nil), "label", "Café"))
	a.refused(400, "malformed", "GET", "/alarms?q=caf%E9", nil)
	expect(t, len(a.call("GET", "/alarms?q=caf%C3%A9", nil)["alarms"].([]any)), 1)
}
