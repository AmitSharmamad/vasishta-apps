package tests

import (
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestAnAlarmIsCreatedRingsIsSnoozedAndDismissed(t *testing.T) {
	a := start(t)
	inbox := receive(t, 500)
	a.call("POST", "/webhooks", record{"url": inbox.url, "token": "secret-token"})
	made := a.call("POST", "/alarms", record{
		"kind": "alarm", "label": "Wake up", "time": "06:45", "date": "2027-03-23",
		"repeat": record{"every": "day"},
	})
	if made["next_ring"] != "2027-03-23T06:45:00+01:00" {
		t.Fatal(made)
	}
	if got := list(a.call("GET", "/alarms", nil), "alarms"); len(got) != 1 || !reflect.DeepEqual(got[0], made) {
		t.Fatal(got)
	}
	a.forward("2027-03-23T05:46:00Z")
	ring := a.rings("?state=ringing")[0]
	if ring["id"] != "rg_1" || ring["due"] != "2027-03-23T06:45:00+01:00" {
		t.Fatal(ring)
	}
	snoozed := a.call("POST", "/rings/rg_1/snooze", record{"minutes": 5})
	if snoozed["again_at"] != "2027-03-23T06:51:00+01:00" {
		t.Fatal(snoozed)
	}
	a.forward("2027-03-23T05:51:00Z")
	a.call("POST", "/rings/rg_1/dismiss", nil)
	a.refused(409, "not_ringing", "POST", "/rings/rg_1/dismiss", nil)
	got := inbox.wait(t, 3)
	if got[0].token != "secret-token" || got[0].event != "ring.started" || got[0].id == got[1].id {
		t.Fatal(got)
	}
	var kinds []any
	for _, one := range a.changes() {
		kinds = append(kinds, one["kind"])
	}
	if !reflect.DeepEqual(kinds, []any{"alarm", "ring", "webhook"}) {
		t.Fatal(kinds)
	}
}

func TestTheStateOutlivesARestart(t *testing.T) {
	file := filepath.Join(t.TempDir(), "clock.db")
	a := open(t, file, small())
	a.call("POST", "/timers", record{"label": "Tea", "seconds": 240})
	a.happen("webhook_delay", nil)
	inbox := receive(t)
	a.call("POST", "/webhooks", record{"url": inbox.url, "token": "secret-token"})
	a.forward("2027-03-22T08:05:00Z")
	before, rings := a.changes(), a.rings("")
	a.stop()
	a = open(t, file, "not used")
	if !reflect.DeepEqual(a.changes(), before) || !reflect.DeepEqual(a.rings(""), rings) {
		t.Fatal(a.changes())
	}
	a.happen("webhook_delay", record{"release": []string{}})
	inbox.wait(t, 1)
}

// The file tells of every operation there is, and of no other.
func TestTheAPIFileMatchesTheAPI(t *testing.T) {
	a := start(t)
	spec := a.call("GET", "/openapi.json", nil)
	count := 0
	for path, methods := range spec["paths"].(record) {
		for _, method := range []string{"GET", "POST", "PUT", "PATCH", "DELETE"} {
			_, told := methods.(record)[strings.ToLower(method)]
			status, _ := a.send(method, a.api+strings.ReplaceAll(path, "{id}", "none"), nil)
			if told == (status == 405) {
				t.Errorf("%s %s answered %d", method, path, status)
			}
			if told {
				count++
			}
		}
	}
	if count != 14 {
		t.Errorf("%d operations", count)
	}
}

func TestTheStartingDataLoads(t *testing.T) {
	text, err := os.ReadFile(filepath.Join("..", "data", "clock.json"))
	if err != nil {
		t.Fatal(err)
	}
	a := start(t)
	before := time.Now()
	if now := a.control("POST", "/reset", string(text))["now"]; now != "2027-03-22T08:00:00Z" {
		t.Fatal(now)
	}
	t.Logf("loaded in %s", time.Since(before))
	if len(a.changes()) != 0 {
		t.Fatal(a.changes())
	}
	if snoozed := a.rings("?state=snoozed"); len(snoozed) != 1 {
		t.Fatal(snoozed)
	}
}

func TestTheDateOfAnAnswerIsTheAppsOwnTime(t *testing.T) {
	answer, err := http.Get(start(t).api + "/timers")
	if err != nil {
		t.Fatal(err)
	}
	defer answer.Body.Close()
	if got := answer.Header.Values("Date"); !reflect.DeepEqual(got, []string{"Mon, 22 Mar 2027 08:00:00 GMT"}) {
		t.Fatal(got)
	}
}
