package tests

import (
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"pgregory.net/rapid"
)

func labels(got []delivery) []any {
	var found []any
	for _, one := range got {
		found = append(found, one.body["ring"].(record)["label"])
	}
	return found
}

func threeTimers(a *app) {
	for n := 1; n <= 3; n++ {
		a.call("POST", "/timers", record{"label": fmt.Sprint(n), "seconds": n})
	}
}

// states waits until no delivery is still to be sent, and gives each one's state and tries.
func states(t *testing.T, a *app) []string {
	t.Helper()
	for range 500 {
		var found []string
		done := true
		for _, one := range list(a.control("GET", "/deliveries", nil), "deliveries") {
			found = append(found, fmt.Sprint(one["state"], len(one["tries"].([]any))))
			done = done && one["state"] != "waiting"
		}
		if done {
			return found
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("deliveries are still waiting")
	return nil
}

func TestAStepOverSeveralRingsTellsEachInOrder(t *testing.T) {
	a := start(t)
	good, bad := receive(t), receive(t, 500, 302, 404)
	a.call("POST", "/webhooks", record{"url": bad.url, "token": "secret-token"})
	a.call("POST", "/webhooks", record{"url": good.url, "token": "secret-token"})
	threeTimers(a)
	a.forward("2027-03-22T08:00:05Z")
	if got := labels(good.wait(t, 3)); !reflect.DeepEqual(got, []any{"1", "2", "3"}) {
		t.Fatal(got)
	}
	got := states(t, a)
	if !reflect.DeepEqual(got, []string{"delivered2", "delivered1", "delivered2", "delivered1", "delivered2", "delivered1"}) {
		t.Fatal(got)
	}
	a.call("DELETE", "/webhooks/wh_2", nil)
	bad.lock.Lock()
	bad.statuses = []int{500, 500, 500}
	bad.lock.Unlock()
	a.call("POST", "/timers", record{"label": "4", "seconds": 1})
	a.forward("2027-03-22T08:00:06Z")
	if got := states(t, a); len(got) != 7 || got[6] != "given_up3" {
		t.Fatal(got)
	}
	tries := bad.wait(t, 9)
	if tries[6].id != tries[7].id || tries[7].id != tries[8].id {
		t.Fatal(tries)
	}
}

func TestDeliveriesAreHeldRepeatedAndFalse(t *testing.T) {
	a := start(t)
	inbox := receive(t)
	a.call("POST", "/webhooks", record{"url": inbox.url, "token": "secret-token"})
	if status, _ := a.send("POST", a.controls+"/happen", record{"name": "webhook_repeat"}); status != 404 {
		t.Fatal(status)
	}
	a.happen("webhook_delay", nil)
	threeTimers(a)
	a.forward("2027-03-22T08:00:05Z")
	held := a.control("GET", "/deliveries", nil)["held"].([]any)
	if len(held) != 3 {
		t.Fatal(held)
	}
	a.happen("webhook_delay", record{"release": []any{held[2], held[0]}})
	if got := labels(inbox.wait(t, 3)); !reflect.DeepEqual(got, []any{"3", "1", "2"}) {
		t.Fatal(got)
	}
	states(t, a)
	a.happen("webhook_repeat", nil)
	a.happen("webhook_false", nil)
	got := inbox.wait(t, 5)
	if got[3].id != got[2].id || got[3].token != "secret-token" {
		t.Fatal(got[3])
	}
	if got[4].id == got[2].id || got[4].token == "secret-token" {
		t.Fatal(got[4])
	}
}

func TestRequestsAtTheSameTimeKeepTheSnoozeLimit(t *testing.T) {
	a := start(t)
	a.reset(
		record{"at": "2027-03-22T08:50:00", "do": "add_timer", "timer": record{"label": "Tea", "seconds": 300}},
	)
	var lock sync.Mutex
	var all sync.WaitGroup
	counts := map[int]int{}
	for range 12 {
		all.Add(1)
		go func() {
			defer all.Done()
			status, _ := a.send("POST", a.api+"/rings/rg_1/snooze", record{"minutes": 5})
			lock.Lock()
			defer lock.Unlock()
			counts[status]++
		}()
	}
	all.Wait()
	if counts[200] != 3 || counts[409] != 9 {
		t.Fatal(counts)
	}
}

// Any actions in any order: a refusal changes nothing, what is on has a ring ahead, and a snooze
// or a dismissal touches one ring alone.
func TestRandomActions(t *testing.T) {
	whole := start(t)
	zones := []string{"Europe/Berlin", "America/New_York", "Asia/Tokyo", "Pacific/Pago_Pago", "Pacific/Kiritimati"}
	rapid.Check(t, func(t *rapid.T) {
		a := whole.with(t)
		a.reset()
		now := time.Date(2027, 3, 22, 8, 0, 0, 0, time.UTC)
		id := func(prefix string) string { return fmt.Sprint(prefix, rapid.IntRange(1, 5).Draw(t, "id")) }
		clock := func() string { return rapid.SampledFrom([]string{"02:30", "09:05", "12:00", "23:59"}).Draw(t, "time") }
		date := func() string {
			return rapid.SampledFrom([]string{"2027-03-22", "2027-03-23", "2027-03-28"}).Draw(t, "date")
		}
		repeat := func() any {
			every := rapid.SampledFrom([]string{"", "day", "week", "month"}).Draw(t, "every")
			if every == "" {
				return nil
			}
			return record{"every": every, "until": rapid.SampledFrom([]any{nil, "2027-03-29", "2027-03-22"}).Draw(t, "until")}
		}
		for range rapid.IntRange(1, 25).Draw(t, "count") {
			before := a.changes()
			status, alone := 0, false
			switch rapid.IntRange(0, 8).Draw(t, "action") {
			case 0, 1:
				status, _ = a.send("POST", a.api+"/alarms", record{
					"kind": "alarm", "label": "x", "time": clock(), "date": date(), "repeat": repeat(),
				})
			case 2:
				field := rapid.SampledFrom([]string{"time", "date", "repeat", "on", "skip_next"}).Draw(t, "field")
				value := map[string]func() any{
					"time": func() any { return clock() }, "date": func() any { return date() }, "repeat": repeat,
					"on":        func() any { return rapid.Bool().Draw(t, "on") },
					"skip_next": func() any { return rapid.Bool().Draw(t, "skip") },
				}[field]()
				status, _ = a.send("PATCH", a.api+"/alarms/"+id("al_"), record{field: value})
			case 3:
				status, _ = a.send("POST", a.api+"/timers", record{"label": "y", "seconds": rapid.IntRange(1, 9000).Draw(t, "seconds")})
			case 4:
				state := rapid.SampledFrom([]string{"paused", "running"}).Draw(t, "state")
				status, _ = a.send("PATCH", a.api+"/timers/"+id("tm_"), record{"state": state})
			case 5:
				alone = true
				status, _ = a.send("POST", a.api+"/rings/"+id("rg_")+"/snooze", record{"minutes": rapid.IntRange(1, 60).Draw(t, "minutes")})
			case 6:
				alone = true
				status, _ = a.send("POST", a.api+"/rings/"+id("rg_")+"/dismiss", nil)
			case 7:
				status, _ = a.send("PUT", a.api+"/time-zone", record{"time_zone": rapid.SampledFrom(zones).Draw(t, "zone")})
			case 8:
				now = now.Add(time.Duration(rapid.SampledFrom([]int{60, 300, 3600, 40000, 100000}).Draw(t, "step")) * time.Second)
				a.forward(now.Format(time.RFC3339))
			}
			after := a.changes()
			if status >= 500 || (status >= 400 && !reflect.DeepEqual(before, after)) {
				t.Fatalf("answered %d: %v became %v", status, before, after)
			}
			if alone && status == 200 && others(before, after) != 1 {
				t.Fatalf("more than one ring changed: %v became %v", before, after)
			}
			for _, one := range list(a.call("GET", "/alarms", nil), "alarms") {
				ahead := one["next_ring"] != nil || one["skipped"] != nil
				if one["on"] != ahead || (one["skipped"] != nil && one["repeat"] == nil) {
					t.Fatalf("on and what is ahead differ: %v", one)
				}
			}
			days := map[string]bool{}
			for _, one := range a.rings("?from=2027-03-01T00:00:00Z&to=2027-05-30T00:00:00Z") {
				if one["rang_at"] == nil && one["state"] == "missed" {
					continue // Jumped over by a move, which may be to a moment that rang before (11, 17).
				}
				key := fmt.Sprint(one["source_id"], one["due"])
				if days[key] {
					t.Fatalf("listed twice: %v", one)
				}
				days[key] = true
			}
		}
	})
}

// others counts the records that differ between two lists of changes.
func others(before, after []record) int {
	was := map[any]record{}
	for _, one := range before {
		was[one["id"]] = one
	}
	count := 0
	for _, one := range after {
		if !reflect.DeepEqual(was[one["id"]], one) {
			count++
		}
	}
	return count
}
