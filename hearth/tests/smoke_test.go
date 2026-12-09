package tests

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"

	"hearth/src/rules"
	"hearth/src/store"
)

func TestADeviceIsCommandedLostAndBack(t *testing.T) {
	a := start(t)
	made := a.command(thermostat, "set_target", record{"target": 22.5})
	if made["status"] != "done" || a.state(thermostat)["target"] != 22.5 {
		t.Fatal(made)
	}
	a.happen("offline", thermostat)
	if made = a.command(thermostat, "set_target", record{"target": 18}); made["status"] != "waiting" {
		t.Fatal(made)
	}
	a.forward("2027-03-22T09:40:00+01:00")
	if a.state(thermostat)["target"] != 22.5 {
		t.Fatal("an offline device reported")
	}
	if shown := a.happen("online", thermostat); shown["waiting_command"] != nil {
		t.Fatal(shown)
	}
	expect(t, pick(a.commands(""), "status"), []string{"done", "done"})
	expect(t, pick(a.events(""), "type"), []string{"target_changed", "device_back", "device_lost", "target_changed"})
	readings := topic(t, rules.Readings)
	last := readings[len(readings)-1]
	if last.key != thermostat || last.value["measured_at"] != "2027-03-22T09:30:00+01:00" || last.value["temperature"] != 20.4 {
		t.Fatal(last)
	}
	if want := time.Date(2027, 3, 22, 8, 40, 0, 0, time.UTC); !last.at.Equal(want) {
		t.Fatal(last.at)
	}
	a.refused(422, "cannot_do", "POST", "/devices/"+meter+"/commands", record{"action": "lock"})
	if status, _ := a.sendWith("wrong", "GET", a.api+"/home", nil); status != 401 {
		t.Fatal(status)
	}
}

func TestAnAlertGoesOffInKafkaAndToAWebhook(t *testing.T) {
	a := start(t)
	inbox := receive(t, 500)
	a.call("POST", "/webhooks", record{"url": inbox.url, "secret": "a-long-secret"})
	a.call("POST", "/rules", record{"name": "Water", "event": "water_found"})
	a.happen("water", sensor)
	raised := topic(t, rules.Alerts)
	if len(raised) != 1 || raised[0].key != sensor {
		t.Fatal(raised)
	}
	got := inbox.wait(t, 2)
	expect(t, got[0].body["alert"], raised[0].value)
	if got[0].id != got[1].id || got[0].event != "alert.raised" {
		t.Fatal(got)
	}
	stamp, _, _ := strings.Cut(strings.TrimPrefix(got[1].signature, "t="), ",")
	at, err := strconv.ParseInt(stamp, 10, 64)
	if err != nil || store.Signature("a-long-secret", at, got[1].text) != got[1].signature {
		t.Fatal(got[1].signature)
	}
	a.call("POST", "/alerts/al_1/seen", nil)
	if len(a.alerts("?seen=false")) != 0 || len(a.alerts("?seen=true")) != 1 {
		t.Fatal(a.alerts(""))
	}
}

func TestTheStateOutlivesARestart(t *testing.T) {
	address := newDatabase(t)
	a := open(t, address, small())
	a.happen("offline", meter)
	a.happen("reading_twice", thermostat)
	a.call("PUT", "/away", record{"from": "2027-03-22T09:00:00+01:00", "until": "2027-03-23T09:00:00+01:00", "target": 16})
	a.forward("2027-03-22T12:10:00+01:00")
	history := "/devices/" + thermostat + "/history?measure=temperature&per=reading&from=2027-03-22T08:00:00Z&to=2027-03-23T08:00:00Z"
	before := []any{a.changes(), a.call("GET", "/home", nil), a.call("GET", history, nil), a.events("")}
	readings := len(topic(t, rules.Readings))
	a.stop()
	a = open(t, address, "not used")
	expect(t, []any{a.changes(), a.call("GET", "/home", nil), a.call("GET", history, nil), a.events("")}, before)
	if now := len(topic(t, rules.Readings)); now != readings {
		t.Fatalf("%d records are now %d", readings, now)
	}
	a.happen("online", meter)
	if now := len(topic(t, rules.Readings)); now != readings+6 {
		t.Fatalf("%d records are now %d", readings, now)
	}
}

// A reset brings back the same records from offset 0, and a group starts anew.
func TestAResetFillsTheTopicsAnew(t *testing.T) {
	a := start(t)
	a.forward("2027-03-22T12:00:00+01:00")
	first := topic(t, rules.Readings)
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	defer stop()
	inGroup := func(want int) {
		t.Helper()
		group := reader(t, kgo.ConsumerGroup("mine"), kgo.ConsumeTopics(rules.Readings), kgo.DisableAutoCommit(),
			kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()))
		for read := 0; read < want; {
			got := group.PollFetches(ctx)
			if err := got.Err(); err != nil {
				t.Fatal(err)
			}
			if read == 0 && got.Records()[0].Offset != 0 {
				t.Fatal("the group kept its old place")
			}
			read += got.NumRecords()
		}
		if err := group.CommitUncommittedOffsets(ctx); err != nil {
			t.Fatal(err)
		}
		group.Close()
	}
	inGroup(len(first))
	a.control("POST", "/reset", nil)
	if now := topic(t, rules.Readings); len(now) != 2 || now[0].offset != 0 {
		t.Fatal(now)
	}
	inGroup(2)
	a.forward("2027-03-22T12:00:00+01:00")
	now := topic(t, rules.Readings)
	if len(now) != len(first) {
		t.Fatalf("%d records are now %d", len(first), len(now))
	}
	for at := range now {
		expect(t, now[at].value, first[at].value)
	}
}

func TestTheReaderCanOnlyRead(t *testing.T) {
	a := start(t)
	a.forward("2027-03-22T12:00:00+01:00")
	ctx := context.Background()
	client := reader(t)
	admin := kadm.NewClient(client)
	if err := client.ProduceSync(ctx, &kgo.Record{Topic: rules.Events, Value: []byte("{}")}).FirstErr(); err == nil {
		t.Fatal("the reader wrote a record")
	}
	if gone, err := admin.DeleteTopic(ctx, rules.Events); err == nil {
		t.Fatal(gone)
	}
	if listed, err := admin.ListTopics(ctx); err != nil || len(listed) != 3 {
		t.Fatal(listed, err)
	}
	since := time.Date(2027, 3, 22, 10, 30, 0, 0, time.UTC)
	found, err := admin.ListOffsetsAfterMilli(ctx, since.UnixMilli(), rules.Readings)
	if err != nil || found[rules.Readings][0].Offset != 10 {
		t.Fatal(found, err)
	}
}

func TestTheDateOfAnAnswerIsTheAppsOwnTime(t *testing.T) {
	a := start(t)
	dates := func(want string) {
		t.Helper()
		for _, path := range []string{"/home", "/none", "/openapi.json"} {
			answer, err := http.Get(a.api + path)
			if err != nil {
				t.Fatal(err)
			}
			answer.Body.Close()
			expect(t, answer.Header.Values("Date"), []string{want})
		}
	}
	dates("Mon, 22 Mar 2027 08:00:00 GMT")
	a.forward("2027-03-23T10:00:00+01:00")
	dates("Tue, 23 Mar 2027 09:00:00 GMT")
}

// The file tells of every operation there is, and of no other.
func TestTheAPIFileMatchesTheAPI(t *testing.T) {
	a := start(t)
	count := 0
	for path, methods := range a.call("GET", "/openapi.json", nil)["paths"].(record) {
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
	text, err := os.ReadFile(filepath.Join("..", "data", "hearth.json"))
	if err != nil {
		t.Fatal(err)
	}
	a := start(t)
	before := time.Now()
	if now := a.control("POST", "/reset", string(text))["now"]; now != "2027-03-22T08:00:00Z" {
		t.Fatal(now)
	}
	t.Logf("loaded in %s", time.Since(before))
	expect(t, a.changes(), []any{})
	used := a.call("GET", "/devices/dv_12/history?measure=energy_wh&per=day&from=2026-12-01T00:00:00%2B01:00&to=2027-02-01T00:00:00%2B01:00", nil)
	if used["whole"].(record)["used_wh"] != 224000.0 {
		t.Fatal(used["whole"])
	}
	expect(t, pick(a.alerts(""), "seen_at")[0], nil)
}
