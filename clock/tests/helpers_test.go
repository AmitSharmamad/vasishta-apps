package tests

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// momentForm always writes the offset, also when it is zero.
const momentForm = "2006-01-02T15:04:05-07:00"

func words(text string) []string { return strings.Fields(text) }

// same compares two values by the JSON they make.
func same(one, two any) bool { return reflect.DeepEqual(plain(one), plain(two)) }

func expect(t fataler, got, want any) {
	t.Helper()
	if !same(got, want) {
		t.Fatalf("\ngot  %v\nwant %v", plain(got), plain(want))
	}
}

// numberOf is the 12 of al_12.
func numberOf(id string) int {
	_, digits, _ := strings.Cut(id, "_")
	number, err := strconv.Atoi(digits)
	if err != nil {
		panic(err)
	}
	return number
}

// alarm is the body of a new alarm; change its kind or add notes where a test needs them.
func alarm(clock, date string, repeat any) record {
	return record{"kind": "alarm", "label": "Wake up", "time": clock, "date": date, "repeat": repeat}
}

func reminder(clock, date string, repeat any) record {
	made := alarm(clock, date, repeat)
	made["kind"] = "reminder"
	return made
}

func daily() record { return record{"every": "day"} }

// at is a clock with nothing in it, at a local time in a time zone.
func at(t *testing.T, local, zone string) *app {
	t.Helper()
	a := start(t)
	a.control("POST", "/reset", record{"now": record{"local": local, "time_zone": zone}, "acts": []any{}})
	return a
}

func (a *app) add(body record) record { a.t.Helper(); return a.call("POST", "/alarms", body) }
func (a *app) change(id string, body any) record {
	a.t.Helper()
	return a.call("PATCH", "/alarms/"+id, body)
}
func (a *app) move(zone string) record {
	a.t.Helper()
	return a.call("PUT", "/time-zone", record{"time_zone": zone})
}
func (a *app) startTimer(label string, seconds int) record {
	a.t.Helper()
	return a.call("POST", "/timers", record{"label": label, "seconds": seconds})
}
func (a *app) snooze(id string, minutes int) record {
	a.t.Helper()
	return a.call("POST", "/rings/"+id+"/snooze", record{"minutes": minutes})
}
func (a *app) dismiss(id string) record {
	a.t.Helper()
	return a.call("POST", "/rings/"+id+"/dismiss", nil)
}

// one is an alarm, a timer or a ring as its list shows it now; nil when it is not there.
func (a *app) one(kind, id string) record {
	a.t.Helper()
	path := "/" + kind
	if kind == "rings" {
		path += "?from=2027-01-15T00:00:00Z&to=2027-04-17T00:00:00Z"
	}
	for _, found := range list(a.call("GET", path, nil), kind) {
		if found["id"] == id {
			return found
		}
	}
	return nil
}

// days lists when an alarm or a timer is or was due in a range, in the states given or in all.
func (a *app) days(id, from, to string, states ...string) []string {
	a.t.Helper()
	found := []string{}
	for _, ring := range a.rings("?source_id=" + id + "&from=" + from + "T00:00:00Z&to=" + to + "T00:00:00Z") {
		if len(states) == 0 || strings.Contains(strings.Join(states, " "), ring["state"].(string)) {
			found = append(found, ring["due"].(string))
		}
	}
	return found
}

// lastUsed is an alarm's last used-up day, from GET /changes.
func (a *app) lastUsed(id string) any {
	a.t.Helper()
	for _, one := range a.changes() {
		if one["id"] == id {
			return one["after"].(record)["last_day"]
		}
	}
	return nil
}

func pick(records []record, field string) []any {
	found := []any{}
	for _, one := range records {
		found = append(found, one[field])
	}
	return found
}

// unchanged runs something that must leave all data as it was.
func (a *app) unchanged(act func()) {
	a.t.Helper()
	before := a.everything()
	act()
	expect(a.t, a.everything(), before)
}

func (a *app) everything() []any {
	a.t.Helper()
	return []any{a.changes(), a.call("GET", "/alarms", nil), a.call("GET", "/timers", nil), a.call("GET", "/rings", nil)}
}

func startingData(t *testing.T) string {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("..", "data", "clock.json"))
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func utc(moment time.Time) string { return moment.UTC().Format(time.RFC3339) }

// cases runs one small test for each name.
func cases[T any](t *testing.T, all map[string]T, check func(t *testing.T, given T)) {
	t.Helper()
	for name, given := range all {
		t.Run(name, func(t *testing.T) { check(t, given) })
	}
}

func numbered(prefix string, number int) string { return fmt.Sprint(prefix, number) }
