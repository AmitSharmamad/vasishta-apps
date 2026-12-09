package tests

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRule35AChangeNamesAField(t *testing.T) {
	a := filled(t)
	a.unchanged(func() {
		a.refused(400, "malformed", "PATCH", "/alarms/al_1", record{})
		a.refused(400, "malformed", "PATCH", "/alarms/al_1", "  \n")
		a.refused(400, "malformed", "PATCH", "/timers/tm_1", record{})
		for _, path := range []string{"/happen", "/time"} {
			method := map[string]string{"/happen": "POST", "/time": "PUT"}[path]
			if status, _ := a.send(method, a.controls+path, nil); status != 400 {
				t.Errorf("%s with no body answered %d", path, status)
			}
		}
	})
	a.startTimer("Tea", 1)
	a.forward("2027-03-22T08:00:01Z")
	ringing := a.rings("?state=ringing")
	a.call("POST", "/rings/"+ringing[len(ringing)-1]["id"].(string)+"/dismiss", record{})
}

func TestRule12TakingBackASkipIsAlwaysAllowed(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-22", nil))
	a.add(alarm("10:00", "2027-03-22", daily()))
	a.add(alarm("10:00", "2027-03-22", daily()))
	a.change("al_3", record{"on": false})
	a.unchanged(func() {
		for _, id := range []string{"al_1", "al_2", "al_3"} {
			a.change(id, record{"skip_next": false})
		}
	})
}

func TestRule12SkippingTheLastRingAgainChangesNothing(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-22", record{"every": "day", "until": "2027-03-22"}))
	expect(t, a.change("al_1", record{"skip_next": true})["next_ring"], nil)
	a.unchanged(func() { a.change("al_1", record{"skip_next": true}) })
	a.forward("2027-03-22T09:00:00Z")
	a.refused(409, "nothing_to_skip", "PATCH", "/alarms/al_1", record{"skip_next": true})
}

func TestRule2AWeekdayFilledInIsKept(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-23", record{"every": "week"}))
	status, answer := a.send("PATCH", a.api+"/alarms/al_1", record{"date": "2027-03-24"})
	fault := answer["error"].(record)
	if status != 422 || fault["code"] != "bad_repeat" || !strings.Contains(fault["message"].(string), "give repeat") {
		t.Fatal(status, answer)
	}
	got := a.change("al_1", record{"date": "2027-03-24", "repeat": record{"every": "week"}})
	expect(t, got["repeat"].(record)["weekdays"], []string{"wednesday"})
}

func TestAPlainResetGoesBackToTheAppsOwnData(t *testing.T) {
	file, own := filepath.Join(t.TempDir(), "clock.db"), small()
	own["acts"] = []record{{"at": "2027-03-22T08:00:00", "do": "add_timer", "timer": record{"label": "Own", "seconds": 7200}}}
	a := open(t, file, own)
	before := a.everything()
	a.reset()
	expect(t, list(a.call("GET", "/timers", nil), "timers"), []any{})
	a.control("POST", "/reset", nil)
	expect(t, a.everything(), before)
	a.reset()
	a.stop()
	a = open(t, file, own)
	expect(t, list(a.call("GET", "/timers", nil), "timers"), []any{})
	a.control("POST", "/reset", nil)
	expect(t, a.everything(), before)
}

func TestRule36AnEmptyListIsNeverNull(t *testing.T) {
	a := start(t)
	a.add(alarm("10:00", "2027-03-23", daily()))
	for address, name := range map[string]string{
		a.api + "/alarms?q=none": "alarms", a.api + "/timers": "timers", a.api + "/rings?source_id=al_99": "rings",
		a.api + "/rings?page=9": "rings", a.controls + "/deliveries": "deliveries",
	} {
		status, answer := a.send("GET", address, nil)
		if found, ok := answer[name].([]any); status != 200 || !ok || len(found) != 0 {
			t.Errorf("%s answered %d %v", address, status, answer)
		}
	}
	a.reset()
	for name, answer := range map[string]record{
		"held": a.control("GET", "/deliveries", nil), "changes": a.control("GET", "/changes", nil), "missed": a.move("Europe/Paris"),
	} {
		if _, ok := answer[name].([]any); !ok {
			t.Errorf("%s is missing or null in %v", name, answer)
		}
	}
	a.call("POST", "/webhooks", record{"url": "http://127.0.0.1:9", "token": token})
	a.happen("webhook_delay", nil)
	a.startTimer("Tea", 1)
	a.forward("2027-03-22T08:00:01Z")
	if _, ok := a.deliveries()[0]["tries"].([]any); !ok {
		t.Error("tries is null")
	}
}

func TestRule37ASemicolonIsRefused(t *testing.T) {
	a := start(t)
	for _, path := range []string{"/alarms?a=1;b=2", "/alarms?kind=alarm;on=true", "/alarms?kind=alarm&on=true;q=x", "/timers?;", "/rings?page=1;state=missed"} {
		a.refused(400, "malformed", "GET", path, nil)
	}
	a.unchanged(func() {
		a.refused(400, "malformed", "POST", "/timers?a=1;b=2", record{"label": "Tea", "seconds": 1})
	})
	a.call("GET", "/alarms?q=a%3Bb", nil)
}

func TestAStrangeAddressNeverStopsTheSender(t *testing.T) {
	a := start(t)
	strange := []string{"http://a..invalid/x", "http://:0/", "http://127.0.0.1:99999/", "http://%00/", "http://é..invalid", "https://[::1]:1/"}
	taken := 0
	for _, address := range strange {
		status, _ := a.send("POST", a.api+"/webhooks", record{"url": address, "token": token})
		if status == 201 {
			taken++
		} else if status != 400 {
			t.Errorf("%s answered %d", address, status)
		}
	}
	inbox := receive(t)
	a.call("POST", "/webhooks", record{"url": inbox.url, "token": token})
	a.startTimer("Tea", 1)
	a.forward("2027-03-22T08:00:01Z")
	inbox.wait(t, 1)
	got := states(t, a)
	expect(t, len(got), taken+1)
	for n, state := range got {
		expect(t, state, map[bool]string{true: "delivered1", false: "given_up3"}[n == taken])
	}
}

// Each piece comes soon after the one before, but the whole answer takes longer than 5 seconds.
func TestAnAnswerInPiecesMustEndInTime(t *testing.T) {
	a := start(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, sent *http.Request) {
		_, _ = io.Copy(io.Discard, sent.Body)
		for range 80 {
			if _, err := w.Write([]byte(".")); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			time.Sleep(100 * time.Millisecond)
		}
	}))
	t.Cleanup(server.Close)
	a.call("POST", "/webhooks", record{"url": server.URL, "token": token})
	a.startTimer("Tea", 1)
	a.forward("2027-03-22T08:00:01Z")
	for begun := time.Now(); time.Since(begun) < 10*time.Second; time.Sleep(20 * time.Millisecond) {
		if tries := list(a.deliveries()[0], "tries"); len(tries) > 0 {
			expect(t, tries[0]["status"], nil)
			expect(t, a.deliveries()[0]["state"], "waiting")
			return
		}
	}
	t.Fatal("no try was kept")
}
