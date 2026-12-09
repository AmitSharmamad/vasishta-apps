package tests

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const token = "the-right-token"

func hooked(t *testing.T, statuses ...int) (*app, *receiver) {
	t.Helper()
	a, inbox := start(t), receive(t, statuses...)
	a.call("POST", "/webhooks", record{"url": inbox.url, "token": token})
	return a, inbox
}

func (a *app) deliveries() []record { return list(a.control("GET", "/deliveries", nil), "deliveries") }

func (a *app) held() []any { return a.control("GET", "/deliveries", nil)["held"].([]any) }

// quiet gives a wrong extra delivery time to come, and checks that none did.
func (r *receiver) quiet(t *testing.T, count int) []delivery {
	t.Helper()
	time.Sleep(300 * time.Millisecond)
	got := r.wait(t, count)
	if len(got) != count {
		t.Fatalf("%d deliveries came, not %d", len(got), count)
	}
	return got
}

func TestADeliveryHoldsTheRingAsItWas(t *testing.T) {
	a, inbox := hooked(t)
	a.happen("webhook_delay", nil)
	a.startTimer("Tea", 60)
	a.forward("2027-03-22T08:01:30Z")
	a.snooze("rg_1", 1)
	a.forward("2027-03-22T08:02:30Z")
	a.move("Asia/Tokyo")
	a.dismiss("rg_1")
	a.happen("webhook_delay", record{"release": []string{}})
	got := inbox.quiet(t, 2)
	for n, rang := range []string{"2027-03-22T09:01:00+01:00", "2027-03-22T09:02:30+01:00"} {
		expect(t, []string{got[n].token, got[n].event}, []string{token, "ring.started"})
		expect(t, got[n].body, record{"id": got[n].id, "type": "ring.started", "ring": record{
			"id": "rg_1", "source_id": "tm_1", "kind": "timer", "label": "Tea", "notes": "", "due": "2027-03-22T09:01:00+01:00",
			"state": "ringing", "snoozes": n, "rang_at": rang, "again_at": nil, "ended_at": nil,
		}})
	}
	if got[0].id == got[1].id {
		t.Fatal("two events have one id")
	}
}

func TestOnlyGoingOffSendsAnEvent(t *testing.T) {
	a, inbox := hooked(t)
	a.add(alarm("10:00", "2027-03-22", daily()))
	a.add(alarm("10:30", "2027-03-22", daily()))
	a.change("al_2", record{"skip_next": true})
	a.forward("2027-03-22T09:00:00Z")
	a.snooze("rg_1", 5)
	a.snooze("rg_1", 5)
	a.dismiss("rg_1")
	a.change("al_1", record{"time": "12:00"})
	a.move("Asia/Tokyo")
	a.happen("switch", record{"alarm": "al_1", "on": false})
	a.forward("2027-03-22T10:00:00Z")
	expect(t, labels(inbox.quiet(t, 1)), []string{"Wake up"})
	a.change("al_2", record{"on": false})
	a.startTimer("Missed", 1)
	a.forward("2027-03-22T10:30:00Z")
	expect(t, labels(inbox.quiet(t, 2)), []string{"Wake up", "Missed"})
}

func TestAWebhookGetsOnlyWhatGoesOffWhileItExists(t *testing.T) {
	a := start(t)
	a.startTimer("before", 1)
	a.startTimer("during", 10)
	a.startTimer("after", 20)
	a.forward("2027-03-22T08:00:01Z")
	inbox := receive(t)
	a.call("POST", "/webhooks", record{"url": inbox.url, "token": token})
	a.forward("2027-03-22T08:00:10Z")
	inbox.wait(t, 1)
	a.call("DELETE", "/webhooks/wh_1", nil)
	a.forward("2027-03-22T08:00:20Z")
	expect(t, labels(inbox.quiet(t, 1)), []string{"during"})
}

func TestRepliesNeverShowTheToken(t *testing.T) {
	a, inbox := hooked(t)
	a.startTimer("Tea", 1)
	a.forward("2027-03-22T08:00:01Z")
	inbox.wait(t, 1)
	expect(t, a.changes()[2], record{"kind": "webhook", "id": "wh_1", "change": "added", "before": nil, "after": record{"id": "wh_1", "url": inbox.url}})
	for field := range a.deliveries()[0] {
		if field == "token" {
			t.Fatal(a.deliveries())
		}
	}
}

func TestARefusedDeliveryIsTriedThreeTimes(t *testing.T) {
	a, inbox := hooked(t, 500, 404, 300)
	a.startTimer("Tea", 1)
	a.startTimer("Egg", 2)
	a.forward("2027-03-22T08:00:01Z")
	expect(t, states(t, a), []string{"given_up3"})
	got := inbox.quiet(t, 3)
	for _, one := range got {
		expect(t, []any{one.id, one.token, one.body}, []any{got[0].id, token, got[0].body})
	}
	tries := list(a.deliveries()[0], "tries")
	expect(t, pick(tries, "status"), []int{500, 404, 300})
	for n, wait := range again {
		if gap := read(tries[n+1]["at"]).Sub(read(tries[n]["at"])); gap < wait {
			t.Errorf("try %d came after %s, not %s", n+2, gap, wait)
		}
	}
	a.forward("2027-03-22T08:00:02Z")
	expect(t, states(t, a), []string{"given_up3", "delivered1"})
}

func TestALaterDeliveryDoesNotWaitForTheTries(t *testing.T) {
	a, inbox := hooked(t, 500)
	threeTimers(a)
	a.forward("2027-03-22T08:00:03Z")
	expect(t, labels(inbox.quiet(t, 4)), []string{"1", "2", "3", "1"})
}

func TestARedirectIsNotFollowed(t *testing.T) {
	a, target := start(t), receive(t)
	asked := make(chan string, 9)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, sent *http.Request) {
		asked <- sent.Method
		http.Redirect(w, sent, target.url, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(server.Close)
	a.call("POST", "/webhooks", record{"url": server.URL, "token": token})
	a.startTimer("Tea", 1)
	a.forward("2027-03-22T08:00:01Z")
	expect(t, states(t, a), []string{"given_up3"})
	expect(t, pick(list(a.deliveries()[0], "tries"), "status"), []int{307, 307, 307})
	expect(t, len(asked), 3)
	target.quiet(t, 0)
}

func TestNoAnswerWithinFiveSecondsIsARefusal(t *testing.T) {
	a, ended := start(t), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-ended }))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(ended) })
	a.call("POST", "/webhooks", record{"url": server.URL, "token": token})
	a.startTimer("Tea", 1)
	a.forward("2027-03-22T08:00:01Z")
	for begun := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		tries := list(a.deliveries()[0], "tries")
		if len(tries) == 0 && time.Since(begun) < 8*time.Second {
			continue
		}
		if took := time.Since(begun); took < 4500*time.Millisecond || took > 7*time.Second {
			t.Fatalf("a try with no answer took %s", took)
		}
		expect(t, tries[0]["status"], nil)
		return
	}
}

func TestAnAddressNobodyAnswersAt(t *testing.T) {
	a := start(t)
	server := httptest.NewServer(http.NotFoundHandler())
	server.Close()
	a.call("POST", "/webhooks", record{"url": server.URL, "token": token})
	a.startTimer("Tea", 1)
	a.forward("2027-03-22T08:00:01Z")
	expect(t, states(t, a), []string{"given_up3"})
	expect(t, pick(list(a.deliveries()[0], "tries"), "status"), []any{nil, nil, nil})
}

func TestDeletingAWebhookGivesUpWhatIsLeft(t *testing.T) {
	a, inbox := hooked(t)
	other := receive(t)
	a.call("POST", "/webhooks", record{"url": other.url, "token": "another-token"})
	a.happen("webhook_delay", nil)
	threeTimers(a)
	a.forward("2027-03-22T08:00:03Z")
	a.call("DELETE", "/webhooks/wh_1", nil)
	a.happen("webhook_delay", record{"release": []string{}})
	expect(t, labels(other.quiet(t, 3)), []string{"1", "2", "3"})
	states(t, a)
	inbox.quiet(t, 0)
	for _, one := range a.deliveries() {
		expect(t, one["state"], map[any]string{"wh_1": "given_up", "wh_2": "delivered"}[one["webhook_id"]])
	}
}

func TestDeletingAWebhookStopsItsTries(t *testing.T) {
	a, inbox := hooked(t, 500, 500, 500)
	a.startTimer("Tea", 1)
	a.forward("2027-03-22T08:00:01Z")
	inbox.wait(t, 1)
	a.call("DELETE", "/webhooks/wh_1", nil)
	states(t, a)
	count := len(inbox.wait(t, 1))
	expect(t, a.deliveries()[0]["state"], "given_up")
	inbox.quiet(t, count)
}

func TestHeldDeliveriesComeLateAndOutOfOrder(t *testing.T) {
	a, inbox := hooked(t)
	expect(t, a.happen("webhook_delay", nil), record{"held": []any{}})
	threeTimers(a)
	a.forward("2027-03-22T08:00:03Z")
	inbox.quiet(t, 0)
	held := a.held()
	expect(t, pick(a.deliveries(), "id"), held)
	expect(t, states(t, a), []string{"held0", "held0", "held0"})
	expect(t, a.happen("webhook_delay", record{"release": []any{held[1]}}), record{"held": []any{}})
	expect(t, labels(inbox.quiet(t, 3)), []string{"2", "1", "3"})
	a.startTimer("4", 1)
	a.forward("2027-03-22T08:00:04Z")
	expect(t, labels(inbox.quiet(t, 4)), []string{"2", "1", "3", "4"})
}

func TestTheSameDeliveryIsSentTwice(t *testing.T) {
	a, inbox := hooked(t)
	for _, name := range []string{"webhook_repeat", "webhook_false"} {
		status, answer := a.send("POST", a.controls+"/happen", record{"name": name})
		expect(t, []any{status, answer["error"].(record)["code"]}, []any{404, "not_found"})
	}
	threeTimers(a)
	a.forward("2027-03-22T08:00:03Z")
	inbox.wait(t, 3)
	states(t, a)
	a.unchanged(func() { expect(t, a.happen("webhook_repeat", nil), record{"done": "webhook_repeat"}) })
	got := inbox.quiet(t, 4)
	expect(t, []any{got[3].id, got[3].token, got[3].event, got[3].body}, []any{got[2].id, token, "ring.started", got[2].body})
}

func TestAFalseDeliveryCanBeTold(t *testing.T) {
	a, inbox := hooked(t)
	a.startTimer("Tea", 1)
	a.forward("2027-03-22T08:00:01Z")
	inbox.wait(t, 1)
	states(t, a)
	a.unchanged(func() { expect(t, a.happen("webhook_false", nil), record{"done": "webhook_false"}) })
	got := inbox.quiet(t, 2)
	if got[1].token == token || got[1].id == got[0].id {
		t.Fatal(got[1])
	}
	expect(t, got[1].body["ring"], got[0].body["ring"])
	expect(t, pick(a.deliveries(), "id"), []string{got[0].id, got[1].id})
}

func TestARefusedFalseDeliveryIsSentOnce(t *testing.T) {
	a, inbox := hooked(t, 200, 401)
	a.startTimer("Tea", 1)
	a.forward("2027-03-22T08:00:01Z")
	inbox.wait(t, 1)
	states(t, a)
	a.happen("webhook_false", nil)
	inbox.quiet(t, 2)
}

func TestARepeatIsOfTheLastFirstTry(t *testing.T) {
	a, inbox := hooked(t, 500)
	threeTimers(a)
	a.forward("2027-03-22T08:00:03Z") // 1 is tried again after 3, which is still the last first try.
	inbox.wait(t, 4)
	states(t, a)
	a.happen("webhook_repeat", nil)
	expect(t, labels(inbox.quiet(t, 5)), []string{"1", "2", "3", "1", "3"})
}

// A delivery whose answer is cut off by the restart may come once more, with the same id.
func TestARestartWhileSendingLosesNothing(t *testing.T) {
	file, inbox := filepath.Join(t.TempDir(), "clock.db"), receive(t, 500, 500)
	a := open(t, file, small())
	a.call("POST", "/webhooks", record{"url": inbox.url, "token": token})
	for n := range 60 {
		a.startTimer("Tea", n+1)
	}
	a.forward("2027-03-22T08:01:00Z")
	inbox.wait(t, 5)
	a.stop()
	a = open(t, file, "not used")
	states(t, a)
	came, want := map[string]bool{}, map[string]bool{}
	for _, one := range inbox.wait(t, 60) {
		came[one.id] = true
	}
	for _, one := range a.deliveries() {
		want[one["id"].(string)] = true
		expect(t, one["state"], "delivered")
	}
	expect(t, len(want), 60)
	expect(t, came, want)
}

func TestAResetWhileAFalseDeliveryIsOut(t *testing.T) {
	a := start(t)
	out, answer := make(chan struct{}, 1), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, sent *http.Request) {
		if sent.Header.Get("X-Clock-Token") != token {
			out <- struct{}{}
			<-answer
		}
	}))
	t.Cleanup(server.Close)
	a.call("POST", "/webhooks", record{"url": server.URL, "token": token})
	a.startTimer("Tea", 1)
	a.forward("2027-03-22T08:00:01Z")
	expect(t, states(t, a), []string{"delivered1"})
	done := make(chan struct{})
	go func() {
		defer close(done)
		if status, got := a.send("POST", a.controls+"/happen", record{"name": "webhook_false"}); status != 200 {
			t.Errorf("answered %d %v", status, got)
		}
	}()
	<-out
	a.reset()
	close(answer)
	<-done
	expect(t, a.deliveries(), []any{})
}

// Go reads the proxy settings once, so the test runs itself again in a process that has some.
func TestTheMachinesProxyIsNotUsed(t *testing.T) {
	const inside = "CLOCK_TEST_PROXY"
	if os.Getenv(inside) == "" {
		second := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$")
		second.Env = append(os.Environ(), inside+"=yes", "HTTP_PROXY=http://127.0.0.1:9", "NO_PROXY=", "no_proxy=")
		if told, err := second.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, told)
		}
		return
	}
	a, inbox := start(t), receive(t)
	// 0.0.0.0 also leads to this machine, and unlike 127.0.0.1 it is not kept from a proxy anyway.
	address := strings.Replace(inbox.url, "127.0.0.1", "0.0.0.0", 1)
	a.call("POST", "/webhooks", record{"url": address, "token": token})
	a.startTimer("Tea", 1)
	a.forward("2027-03-22T08:00:01Z")
	inbox.wait(t, 1)
}

func TestADeliveryFromBeforeAResetHoldsUpNothing(t *testing.T) {
	a, inbox := start(t), receive(t)
	out, ended := make(chan struct{}, 1), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		out <- struct{}{}
		<-ended
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(ended) })
	for _, address := range []string{server.URL, inbox.url} {
		a.reset()
		begun := time.Now()
		a.call("POST", "/webhooks", record{"url": address, "token": token})
		a.startTimer("Tea", 1)
		a.forward("2027-03-22T08:00:01Z")
		if address == server.URL {
			<-out
			continue
		}
		inbox.wait(t, 1)
		if took := time.Since(begun); took > 2*time.Second {
			t.Fatalf("the first delivery after the reset took %s", took)
		}
		expect(t, states(t, a), []string{"delivered1"})
	}
}

func TestAnAddressWithABrokenCharacterIsNotKept(t *testing.T) {
	a := start(t)
	a.unchanged(func() {
		for _, address := range []string{"http://127.0.0.1:9/caf\xe9", `http://127.0.0.1:9/\ud83d`} {
			a.refused(400, "malformed", "POST", "/webhooks", `{"url": "`+address+`", "token": "`+token+`"}`)
		}
	})
}
