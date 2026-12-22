package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"hearth/src/rules"
)

func TestRule38FiftyToAPageNewestFirst(t *testing.T) {
	a := start(t)
	a.rule(record{"event": "light_changed"})
	for count := range 100 {
		a.command(light, "set_light", record{"brightness": count + 1 - count/50*50 + count/50})
	}
	for _, one := range []struct{ name, id string }{{"commands", "cm_"}, {"events", "ev_"}, {"alerts", "al_"}} {
		all := list(a.call("GET", "/"+one.name+"?page=1", nil), one.name)
		expect(t, all, list(a.call("GET", "/"+one.name, nil), one.name))
		newest := len(all)
		expect(t, newest, 50)
		second := a.call("GET", "/"+one.name+"?page=2", nil)
		expect(t, []any{second["page"], second["more"]}, []any{2, false})
		third := a.call("GET", "/"+one.name+"?page=3", nil)
		expect(t, []any{third[one.name], third["page"], third["more"]}, []any{[]any{}, 3, false})
		expect(t, []any{all[0]["id"], all[49]["id"], a.call("GET", "/"+one.name, nil)["more"]}, []any{one.id + "100", one.id + "51", true})
		expect(t, list(second, one.name)[49]["id"], one.id+"1")
		expect(t, a.call("GET", "/"+one.name+"?page=1000000", nil)["more"], false)
		for _, page := range []string{"0", "-1", "1000001", "1.0", "x", "", "1e1"} {
			a.refused(400, "malformed", "GET", "/"+one.name+"?page="+page, nil)
		}
	}
}

func TestRule39EventsFromAndTo(t *testing.T) {
	a := start(t)
	a.happen("opened", window)
	a.forward(at("09:00:01"))
	a.happen("closed", window)
	a.forward(at("09:00:02"))
	a.happen("opened", window)
	query := func(from, to string) []any {
		text := "?type=opened"
		if from != "" {
			text += "&from=" + inQuery(moment(from))
		}
		if to != "" {
			text += "&to=" + inQuery(moment(to))
		}
		return pick(a.events(text), "id")
	}
	expect(t, query("", ""), []string{"ev_3", "ev_1"})
	expect(t, query(at("09:00"), at("09:00:02")), []string{"ev_1"})
	expect(t, query(at("09:00:01"), ""), []string{"ev_3"})
	expect(t, query("", at("09:00:01")), []string{"ev_1"})
	a.refused(422, "bad_range", "GET", "/events?from="+inQuery(moment(at("10:00")))+"&to="+inQuery(moment(at("10:00"))), nil)
	a.refused(400, "malformed", "GET", "/events?type=burned", nil)
	// Of several faults, not_found comes before bad_range, and malformed before both.
	a.refused(404, "not_found", "GET", "/events?device_id=dv_99&from="+inQuery(moment(at("10:00")))+"&to="+inQuery(moment(at("09:00"))), nil)
	a.refused(400, "malformed", "GET", "/events?device_id=dv_99&page=0", nil)
}

func TestRule40AnUnknownDevice(t *testing.T) {
	a := start(t)
	a.unchanged(func() {
		for _, id := range []string{"dv_0", "dv_8", "dv_01", "dv_1x", "DV_1", "dv_99999999999999999999", "x", "%20"} {
			a.refused(404, "not_found", "GET", "/devices/"+id, nil)
			a.refused(404, "not_found", "GET", "/commands?device_id="+id, nil)
			a.refused(404, "not_found", "GET", "/events?device_id="+id, nil)
			a.refused(404, "not_found", "POST", "/devices/"+id+"/commands", record{"action": "lock"})
			a.refused(404, "not_found", "POST", "/rules", record{"name": "x", "event": "opened", "device_id": id})
			a.refusedControl(404, "not_found", "POST", "/happen", record{"name": "offline", "device": id})
		}
	})
}

func TestRule42UnknownDoubleAndBrokenFields(t *testing.T) {
	a := start(t)
	a.rule(record{"event": "opened"})
	a.happen("opened", window)
	a.unchanged(func() {
		for _, path := range []string{"/home?x=1", "/devices/dv_1?x", "/commands?device=dv_1", "/events?room=Hall", "/alerts?seen=true&seen=true", "/alerts?page=1&page=1", "/commands?status=old"} {
			a.refused(400, "malformed", "GET", path, nil)
		}
		a.refused(400, "malformed", "POST", "/rules?x=1", record{"name": "x", "event": "opened"})
		for _, path := range []string{"/home", "/devices/dv_1", "/commands", "/events", "/alerts"} {
			a.call("GET", path, record{})
			a.refused(400, "malformed", "GET", path, record{"x": 1})
			a.refused(400, "malformed", "GET", path, "[]")
			a.refused(400, "malformed", "GET", path, "null")
		}
		for _, one := range [][2]string{{"POST", "/rules"}, {"POST", "/webhooks"}, {"PUT", "/away"}, {"POST", "/devices/dv_3/commands"}} {
			for _, body := range []any{nil, "", "null", "[]", "5", `"x"`, "{", "{}", `{"action":"set_light","on":true`, "\xff", "{}{}"} {
				a.refused(400, "malformed", one[0], one[1], body)
			}
		}
		for _, name := range []string{`"a\ud83d"`, `"\ude00"`, `"\ud83d\ud83d"`, "\"\xff\"", "\"\xed\xa0\xbd\""} {
			a.refused(400, "malformed", "POST", "/rules", `{"event":"opened","name":`+name+`}`)
			// A broken id is malformed before it could be not found.
			a.refused(400, "malformed", "POST", "/rules", `{"event":"opened","name":"x","device_id":`+name+`}`)
			a.refusedControl(400, "malformed", "POST", "/happen", `{"name":"water","device":`+name+`}`)
		}
		a.refused(400, "malformed", "DELETE", "/rules/ru_1", record{"x": 1})
		a.refused(400, "malformed", "DELETE", "/rules/ru_1?force=true", nil)
	})
	expect(t, a.call("POST", "/rules", `{"event":"opened","name":"😀"}`)["name"], "😀")
}

func TestRule43IdsAreNeverUsedAgain(t *testing.T) {
	a := start(t)
	inbox := receive(t)
	hook := record{"url": inbox.url, "secret": "a-long-secret"}
	expect(t, a.call("POST", "/webhooks", hook)["id"], "wh_1")
	a.call("DELETE", "/webhooks/wh_1", nil)
	expect(t, a.call("POST", "/webhooks", hook)["id"], "wh_2")
	a.rule(record{"event": "opened"})
	a.call("DELETE", "/rules/ru_1", nil)
	expect(t, a.rule(record{"event": "opened"})["id"], "ru_2")
	a.refused(404, "not_found", "DELETE", "/webhooks/wh_1", nil)
}

func TestSignInMissingOrWrong(t *testing.T) {
	a := start(t)
	a.unchanged(func() {
		for _, wrong := range []string{"", "wrong", key + "x", key[:len(key)-1], strings.ToUpper(key)} {
			for _, one := range [][2]string{
				{"GET", "/home"}, {"GET", "/devices/dv_99"}, {"POST", "/devices/dv_3/commands"}, {"GET", "/commands?x=1"}, {"GET", "/devices/dv_1/history"},
				{"GET", "/events"}, {"PUT", "/away"}, {"DELETE", "/away"}, {"POST", "/rules"}, {"DELETE", "/rules/ru_1"}, {"GET", "/alerts"},
				{"POST", "/alerts/al_1/seen"}, {"POST", "/webhooks"}, {"DELETE", "/webhooks/wh_1"},
				{"GET", "//home"}, {"GET", "/home/"}, {"POST", "//rules"}, {"GET", "//openapi.json"},
			} {
				status, answer := a.sendWith(wrong, one[0], a.api+one[1], record{"action": "set_light", "on": true})
				if status != 401 || codeOf(answer) != "not_signed_in" {
					t.Errorf("%s %s with the key %q answered %d %v", one[0], one[1], wrong, status, answer)
				}
			}
		}
		request, err := http.NewRequest("GET", a.api+"/home", nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Authorization", "Bearer "+key)
		answer, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		answer.Body.Close()
		expect(t, answer.StatusCode, 401)
	})
}

// Every error has a code, a message and details, and an unknown path or method is told as such.
func TestTheFormOfAnError(t *testing.T) {
	a := start(t)
	file := a.contract("/openapi.json")
	form := file.file["components"].(record)["schemas"].(record)["Error"].(record)
	for _, one := range []struct {
		status       int
		code         string
		method, path string
	}{
		{404, "not_found", "GET", "/"}, {404, "not_found", "GET", "/reset"}, {404, "not_found", "POST", "/happen"}, {404, "not_found", "GET", "/devices"},
		{405, "malformed", "POST", "/home"}, {405, "malformed", "GET", "/away"}, {405, "malformed", "PATCH", "/rules/ru_1"}, {405, "malformed", "GET", "/webhooks"},
		{405, "malformed", "POST", "/openapi.json"}, {405, "malformed", "DELETE", "/asyncapi.json"},
		{400, "malformed", "GET", "/home?x=1"}, {404, "not_found", "DELETE", "/away"},
	} {
		status, answer := a.send(one.method, a.api+one.path, nil)
		if faults := file.faults(one.path, form, any(answer)); status != one.status || codeOf(answer) != one.code || len(faults) > 0 {
			t.Errorf("%s %s answered %d %v %v", one.method, one.path, status, answer, faults)
		}
		if answer["error"].(record)["message"] == "" {
			t.Error(one.path, "has no message")
		}
	}
}

// Many requests at once: every one is answered, each command has its own number, and Kafka has one order.
func TestRequestsAtTheSameTime(t *testing.T) {
	a := start(t)
	a.rule(record{"event": "light_changed"})
	a.happen("offline", lock)
	const callers, each = 8, 12
	var group sync.WaitGroup
	answers := make(chan record, 4*callers*each)
	for caller := range callers {
		group.Add(1)
		go func() {
			defer group.Done()
			for turn := range each {
				for _, body := range []record{
					{"path": commandsOf(light), "body": record{"action": "set_light", "brightness": 1 + (caller*each+turn)%100}},
					{"path": commandsOf(lock), "body": record{"action": "unlock"}},
				} {
					status, answer := a.send("POST", a.api+body["path"].(string), body["body"])
					if status != 201 {
						t.Errorf("answered %d %v", status, answer)
					}
					answers <- answer
				}
				a.send("GET", a.api+"/home", nil)
			}
		}()
	}
	group.Wait()
	close(answers)
	ids := map[any]bool{}
	for one := range answers {
		ids[one["id"]] = true
	}
	expect(t, len(ids), 2*callers*each)
	expect(t, len(a.commands("?status=waiting")), 1)
	expect(t, len(a.commands("?device_id="+lock+"&page=2&status=replaced")), callers*each-1-50)
	events := topic(t, rules.Events)
	for place, one := range events {
		expect(t, one.value["id"], fmt.Sprintf("ev_%d", place+1))
	}
	for place, one := range topic(t, rules.Alerts) {
		expect(t, []any{one.value["id"], one.value["cause"]}, []any{fmt.Sprintf("al_%d", place+1), events[place+1].value["id"]})
	}
}

func TestOfManyWhoEndTheAwayPeriodOneWins(t *testing.T) {
	a := start(t)
	a.setAway(at("09:00"), at("12:00"), 15)
	var group sync.WaitGroup
	statuses := make([]int, 10)
	for place := range statuses {
		group.Add(1)
		go func() {
			defer group.Done()
			statuses[place], _ = a.send("DELETE", a.api+"/away", nil)
		}()
	}
	group.Wait()
	ended := 0
	for _, status := range statuses {
		if status == 204 {
			ended++
		} else if status != 404 {
			t.Error(status)
		}
	}
	expect(t, []int{ended, len(a.commands(""))}, []int{1, 2})
}

func TestNumbersWrittenAnotherWay(t *testing.T) {
	a := start(t)
	a.call("POST", commandsOf(thermostat), json.RawMessage(`{"action":"set_target","target":2.15e1}`))
	expect(t, a.state(thermostat)["target"], 21.5)
	a.call("POST", commandsOf(thermostat), json.RawMessage(`{"action":"set_target","target":22.00}`))
	expect(t, a.state(thermostat)["target"], 22)
	// A whole number written with a fraction of zero is whole, as an integer in the OpenAPI file.
	a.call("POST", commandsOf(light), json.RawMessage(`{"action":"set_light","brightness":40.0}`))
	expect(t, a.state(light)["brightness"], 40)
	expect(t, a.call("POST", "/rules", json.RawMessage(`{"name":"x","measure":"temperature","above":30,"minutes":3e1}`))["minutes"], 30)
	a.refused(400, "malformed", "POST", commandsOf(light), json.RawMessage(`{"action":"set_light","brightness":40.5}`))
}
