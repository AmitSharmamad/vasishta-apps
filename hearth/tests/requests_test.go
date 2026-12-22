package tests

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"hearth/src/rules"
)

const berlinMorning = "2027-03-22T09:00:00%2B01:00"

// What is refused must leave the data and the topics as they were.
func TestMalformedRequestsChangeNothing(t *testing.T) {
	a := start(t)
	a.happen("offline", light)
	before, kept := a.call("GET", "/home", nil), everyCount(t)
	history := "/devices/" + meter + "/history?"
	for _, one := range []struct {
		status       int
		code         string
		method, path string
		body         any
	}{
		{404, "not_found", "GET", "//home", nil},
		{404, "not_found", "GET", "/home/", nil},
		{404, "not_found", "GET", "/away/../home", nil},
		{404, "not_found", "GET", "/away/%2e%2e/home", nil},
		{404, "not_found", "POST", "//rules", record{"name": "x", "event": "opened"}},
		{404, "not_found", "GET", "/devices/dv_99", nil},
		{404, "not_found", "GET", "/devices/DV_1", nil},
		{404, "not_found", "GET", "/devices/dv_01", nil},
		{405, "malformed", "DELETE", "/home", nil},
		{400, "malformed", "GET", "/home?room=x", nil},
		{400, "malformed", "GET", "/home", record{"room": "x"}},
		{400, "malformed", "DELETE", "/away", record{"now": true}},
		{400, "malformed", "GET", "/events?page=1&page=2", nil},
		{400, "malformed", "GET", "/events?page=0", nil},
		{400, "malformed", "GET", "/events?type=", nil},
		{400, "malformed", "GET", "/events?type=%ff", nil},
		{400, "malformed", "GET", "/events?from=2027-03-22T09:00:00+01:00", nil},
		{422, "bad_range", "GET", "/events?from=" + berlinMorning + "&to=" + berlinMorning, nil},
		{404, "not_found", "GET", "/events?device_id=", nil},
		{400, "malformed", "GET", "/alerts?seen=yes", nil},
		{400, "malformed", "GET", history + "measure=energy_wh&per=hour&from=" + berlinMorning, nil},
		{422, "cannot_do", "GET", history + "measure=humidity&per=hour&from=2027-03-22T07:00:00Z&to=2027-03-22T08:00:00Z", nil},
		{422, "bad_range", "GET", history + "measure=energy_wh&per=hour&from=2027-03-22T08:30:00Z&to=2027-03-22T10:00:00Z", nil},
		{400, "malformed", "POST", "/devices/dv_1/commands", nil},
		{400, "malformed", "POST", "/devices/dv_1/commands", "[]"},
		{400, "malformed", "POST", "/devices/dv_1/commands", `{"action":"set_target","target":20} {}`},
		{400, "malformed", "POST", "/devices/dv_1/commands", `{"action":"set_target","target":"20"}`},
		{400, "malformed", "POST", "/devices/dv_1/commands", record{"action": "set_target", "target": 20.3}},
		{400, "malformed", "POST", "/devices/dv_1/commands", record{"action": "set_target", "target": 30.5}},
		{400, "malformed", "POST", "/devices/dv_1/commands", record{"action": "set_target", "target": 20, "on": true}},
		{400, "malformed", "POST", "/devices/dv_1/commands", record{"action": "set_target", "target": nil}},
		{400, "malformed", "POST", "/devices/dv_3/commands", record{"action": "set_light"}},
		{400, "malformed", "POST", "/devices/dv_3/commands", record{"action": "set_light", "brightness": 0}},
		{422, "cannot_do", "POST", "/devices/dv_3/commands", record{"action": "unlock"}},
		{409, "not_now", "POST", "/devices/dv_6/commands", record{"action": "pause"}},
		{400, "malformed", "POST", "/rules", "{\"name\":\"\xff\",\"event\":\"opened\"}"},
		{400, "malformed", "POST", "/rules", `{"name":"\ud83d","event":"opened"}`},
		{400, "malformed", "POST", "/rules", `{"name":"x"}`},
		{400, "malformed", "POST", "/rules", record{"name": "x", "measure": "humidity", "above": 1, "below": 2, "minutes": 0}},
		{400, "malformed", "POST", "/rules", record{"name": "x", "measure": "humidity", "above": 1, "minutes": 1441}},
		{400, "malformed", "POST", "/rules", record{"name": "x", "measure": "humidity", "above": 1, "minutes": 0, "event": "opened"}},
		{422, "cannot_do", "POST", "/rules", record{"name": "x", "event": "opened", "device_id": light}},
		{404, "not_found", "POST", "/rules", record{"name": "x", "event": "opened", "device_id": "dv_99"}},
		{422, "bad_time", "PUT", "/away", record{"from": "2027-03-22T07:59:59Z", "until": "2027-03-23T08:00:00Z", "target": 16}},
		{422, "bad_time", "PUT", "/away", record{"from": "2027-03-22T08:00:00Z", "until": "2027-03-22T08:00:00Z", "target": 16}},
		{404, "not_found", "DELETE", "/away", nil},
		{404, "not_found", "DELETE", "/rules/ru_1", nil},
		{404, "not_found", "POST", "/alerts/al_1/seen", nil},
		{400, "malformed", "POST", "/webhooks", record{"url": "ftp://x", "secret": "long-enough"}},
		{400, "malformed", "POST", "/webhooks", record{"url": "http://x", "secret": "short"}},
	} {
		a.refused(one.status, one.code, one.method, one.path, one.body)
	}
	a.refusedControl(422, "bad_time", "PUT", "/time", record{"now": "2027-03-22T07:59:59Z"})
	a.refusedControl(422, "bad_time", "PUT", "/time", record{"now": "2028-03-25T08:00:00Z"})
	a.refusedControl(409, "not_now", "POST", "/happen", record{"name": "dry", "device": sensor})
	a.refusedControl(422, "cannot_do", "POST", "/happen", record{"name": "water", "device": lock})
	a.refusedControl(400, "malformed", "POST", "/happen", record{"name": "burn", "device": lock})
	a.refusedControl(400, "malformed", "POST", "/happen", record{"name": "water", "device": sensor, "target": 20})
	a.refusedControl(404, "not_found", "POST", "/happen", record{"name": "webhook_repeat"})
	a.refusedControl(400, "malformed", "POST", "/reset", "{}")
	locked := record{"at": "2027-03-22T09:00:00+01:00", "do": "locked", "device": lock}
	if status, _ := a.send("POST", a.controls+"/reset", small(locked)); status < 400 || status >= 500 {
		t.Fatalf("data with an impossible act answered %d", status)
	}
	expect(t, a.call("GET", "/home", nil), before)
	expect(t, everyCount(t), kept)
}

func everyCount(t *testing.T) []int {
	t.Helper()
	counts := []int{}
	for _, name := range rules.Topics {
		counts = append(counts, len(topic(t, name)))
	}
	return counts
}

// A null inside a list is refused too (42), and not read as 0 or as an empty text.
func TestANullInAListIsMalformed(t *testing.T) {
	a := start(t)
	a.unchanged(func() {
		for _, name := range []string{"days", "devices", "acts"} {
			data := small()
			data["start"] = "2027-03-22T00:00:00+01:00"
			data[name] = []any{nil}
			a.refusedControl(400, "malformed", "POST", "/reset", data)
		}
		a.refusedControl(400, "malformed", "POST", "/happen", record{"name": "webhook_delay", "release": []any{nil}})
	})
}

// The changes name exactly what is different, and a reset with other data starts them anew.
func TestChangesNameWhatIsDifferent(t *testing.T) {
	a := start(t)
	a.call("POST", "/rules", record{"name": "Door", "event": "opened"})
	a.happen("opened", window)
	want := [][]string{{"device", window, "changed"}, {"rule", "ru_1", "added"}, {"alert", "al_1", "added"}, {"event", "ev_1", "added"}}
	got := [][]any{}
	for _, one := range a.changes() {
		got = append(got, []any{one["kind"], one["id"], one["change"]})
	}
	expect(t, got, want)
	a.reset(record{"at": "2027-03-22T09:00:00+01:00", "do": "opened", "device": window})
	expect(t, a.changes(), []any{})
	a.happen("closed", window)
	expect(t, pick(a.events(""), "type"), []string{"closed", "opened"})
}

// One address never answers; another still gets its alerts at once, and a reset lets go of both.
func TestASlowAddressHoldsUpNobody(t *testing.T) {
	a := start(t)
	hang := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-hang }))
	defer slow.Close()
	defer close(hang)
	inbox := receive(t)
	rule := record{"name": "Water", "event": "water_found"}
	for _, url := range []string{slow.URL, inbox.url} {
		a.call("POST", "/webhooks", record{"url": url, "secret": "a-long-secret"})
	}
	a.call("POST", "/rules", rule)
	began := time.Now()
	a.happen("water", sensor)
	a.happen("dry", sensor)
	a.happen("water", sensor)
	got := inbox.wait(t, 2)
	if took := time.Since(began); took > 3*time.Second || got[0].body["alert"].(record)["id"] != "al_1" {
		t.Fatal(took, got)
	}
	a.control("POST", "/reset", nil)
	if left := list(a.control("GET", "/deliveries", nil), "deliveries"); len(left) != 0 {
		t.Fatal(left)
	}
	a.call("POST", "/webhooks", record{"url": inbox.url, "secret": "a-long-secret"})
	a.call("POST", "/rules", rule)
	a.happen("water", sensor)
	inbox.wait(t, 3)
}

func TestWebhookTricks(t *testing.T) {
	a := start(t)
	inbox := receive(t)
	a.call("POST", "/webhooks", record{"url": inbox.url, "secret": "a-long-secret"})
	a.call("POST", "/rules", record{"name": "Window", "event": "opened"})
	a.control("POST", "/happen", record{"name": "webhook_delay"})
	for range 3 {
		a.happen("opened", window)
		a.happen("closed", window)
	}
	held := a.control("GET", "/deliveries", nil)["held"].([]any)
	if len(held) != 3 {
		t.Fatal(held)
	}
	a.control("POST", "/happen", record{"name": "webhook_delay", "release": []any{held[2], held[0]}})
	got := inbox.wait(t, 3)
	expect(t, []any{got[0].id, got[1].id, got[2].id}, []any{held[2], held[0], held[1]})
	a.control("POST", "/happen", record{"name": "webhook_repeat"})
	a.control("POST", "/happen", record{"name": "webhook_false"})
	got = inbox.wait(t, 5)
	if got[3].id != got[2].id || got[3].text != got[2].text || got[4].id == got[2].id {
		t.Fatal(got[2:])
	}
}

// A caller that hangs up in mid-request leaves the home free for the next one.
func TestAnAbandonedRequestHoldsUpNobody(t *testing.T) {
	a := start(t)
	for range 20 {
		line, err := net.Dial("tcp", a.controls[len("http://"):])
		if err != nil {
			t.Fatal(err)
		}
		body := `{"now":"2027-03-22T09:00:00+01:00"}`
		if _, err := line.Write([]byte("PUT /time HTTP/1.1\r\nHost: x\r\nContent-Length: 35\r\n\r\n" + body)); err != nil {
			t.Fatal(err)
		}
		line.Close()
	}
	a.command(thermostat, "set_target", record{"target": 21})
}
