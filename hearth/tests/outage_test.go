package tests

import (
	"context"
	"os/exec"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// broker does something to the broker of tests/compose.yaml alone.
func broker(t *testing.T, act ...string) {
	t.Helper()
	told, err := exec.Command("docker", append([]string{"compose", "-f", "compose.yaml"}, act...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, told)
	}
}

// outage takes the broker away, and gives it back at the end of the test at the latest.
func outage(t *testing.T, away, back []string) (end func()) {
	t.Helper()
	broker(t, away...)
	end = sync.OnceFunc(func() { broker(t, back...) })
	t.Cleanup(end)
	return end
}

// changesInAnOutage makes changes while the broker is away. What was refused with kafka_down must not have
// happened, and what was refused with kafka_behind must have. In the end each record is there once.
func changesInAnOutage(t *testing.T, away, back []string) {
	t.Helper()
	p := playOf(t, 3, busy())
	p.moveTo(p.model.now+hour, 1)
	end := outage(t, away, back)
	for target := 21; target <= 23; target++ {
		act := record{"do": "command", "device": thermostat, "action": "set_target", "target": target}
		began := time.Now()
		code, answer := p.act(act)
		t.Logf("%q after %s", code, time.Since(began).Round(time.Millisecond))
		switch code {
		case "kafka_behind":
			p.model.act(act)
		case "kafka_down":
		default:
			t.Fatalf("answered %v", answer)
		}
		if home := p.call("GET", "/home", nil); home["now"] != stamp(p.model.now) {
			t.Fatal(home)
		}
		expect(t, p.state(thermostat), p.model.find(thermostat).told.shown("thermostat"))
	}
	end()
	// What was behind follows by itself.
	p.follower = follow(t)
	p.checked = map[string]int{}
	for limit := time.Now().Add(40 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		if held := len(p.follower.all(t)["home.events"]); held >= len(p.model.topics["home.events"]) || time.Now().After(limit) {
			break
		}
	}
	p.compare()
	for limit := time.Now().Add(40 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		act := record{"do": "command", "device": light, "action": "set_light", "on": true}
		code, answer := p.act(act)
		if code == "" {
			p.model.act(act)
			break
		}
		if code != "kafka_down" || time.Now().After(limit) {
			t.Fatal(answer)
		}
	}
	p.moveTo(p.model.now+day, 1)
}

func TestTheBrokerHangs(t *testing.T) {
	changesInAnOutage(t, []string{"pause", "kafka"}, []string{"unpause", "kafka"})
}

func TestTheBrokerIsGone(t *testing.T) {
	changesInAnOutage(t, []string{"kill", "kafka"}, []string{"up", "--wait", "kafka"})
}

// While a change waits for a hanging broker, the saved home can still be read.
func TestReadsDoNotWaitForAHangingBroker(t *testing.T) {
	a := start(t)
	end := outage(t, []string{"pause", "kafka"}, []string{"unpause", "kafka"})
	changed := make(chan int, 1)
	go func() {
		status, _ := a.send("POST", a.api+"/devices/"+thermostat+"/commands", record{"action": "set_target", "target": 25})
		changed <- status
	}()
	time.Sleep(time.Second)
	began := time.Now()
	expect(t, a.state(thermostat)["target"], 25)
	expect(t, pick(a.events(""), "type"), []string{"target_changed"})
	a.refused(404, "not_found", "GET", "/none", nil)
	if took := time.Since(began); took > time.Second {
		t.Fatalf("the reads took %s", took)
	}
	select {
	case status := <-changed:
		t.Fatalf("the change did not wait, it answered %d", status)
	default:
	}
	end()
	expect(t, <-changed, 201)
}

// Reads beside changes see each change whole.
func TestReadsBesideChanges(t *testing.T) {
	a := start(t)
	a.forward("2027-03-22T09:30:00+01:00")
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		for target := 10; target < 30; target++ {
			a.send("POST", a.api+"/devices/"+thermostat+"/commands", record{"action": "set_target", "target": target})
			a.send("PUT", a.controls+"/time", record{"now": stamp(moment("2027-03-22T09:00:00+01:00") + int64(target-9)*hour)})
		}
	}()
	for reads := 0; ; reads++ {
		select {
		case <-ended:
			t.Logf("%d reads", reads)
			return
		default:
		}
		shown := a.call("GET", "/home", nil)
		state := shown["devices"].([]any)[0].(record)["state"].(record)
		if state["measured_at"] != shown["now"] {
			t.Fatalf("at %v the last reading is from %v", shown["now"], state["measured_at"])
		}
		a.call("GET", "/devices/"+thermostat+"/history?measure=temperature&per=reading&from=2027-03-22T08:00:00Z&to=2027-03-23T08:00:00Z", nil)
	}
}

// Postgres cuts every connection, so the app can't know what it saved. It looks before it answers.
func TestReadsAfterPostgresCutTheConnections(t *testing.T) {
	address := newDatabase(t)
	a := open(t, address, small())
	failed := 0
	for target := 10; target < 30; target++ {
		cut(t, address)
		status, _ := a.send("POST", a.api+"/devices/"+thermostat+"/commands", record{"action": "set_target", "target": target})
		if status == 500 {
			failed++
		}
		for status = 0; status != 200; {
			status, _ = a.send("GET", a.api+"/home", nil)
		}
	}
	t.Logf("%d changes failed", failed)
	home, events := a.call("GET", "/home", nil), a.events("")
	a.stop()
	a = open(t, address, "not used")
	expect(t, a.call("GET", "/home", nil), home)
	expect(t, a.events(""), events)
	if failed == 0 {
		t.Fatal("no change failed, so nothing was tested")
	}
}

func cut(t *testing.T, address string) {
	t.Helper()
	ctx := context.Background()
	main, err := pgx.Connect(ctx, database+"hearth")
	if err != nil {
		t.Fatal(err)
	}
	defer main.Close(ctx)
	name := address[len(database):]
	if _, err := main.Exec(ctx, "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = $1", name); err != nil {
		t.Fatal(err)
	}
}
