package tests

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

const secret = "a-long-secret!"

// proven checks a delivery's signature from the words of RULES.md alone.
func proven(one delivery, secret string) bool {
	stamp, proof, whole := strings.Cut(strings.TrimPrefix(one.signature, "t="), ",v1=")
	seconds, err := strconv.ParseInt(stamp, 10, 64)
	if !whole || err != nil || time.Since(time.Unix(seconds, 0)).Abs() > 5*time.Second {
		return false
	}
	sum := hmac.New(sha256.New, []byte(secret))
	sum.Write([]byte(stamp + "." + one.text))
	return hex.EncodeToString(sum.Sum(nil)) == proof
}

func (a *app) hook(url string) string {
	a.t.Helper()
	return a.call("POST", "/webhooks", record{"url": url, "secret": secret})["id"].(string)
}

// water makes one alert.
func (a *app) water() {
	a.t.Helper()
	a.happen("water", sensor)
	a.happen("dry", sensor)
}

// watered is a home with a rule on water, and a webhook to each address.
func watered(t *testing.T, urls ...string) *app {
	t.Helper()
	a := start(t)
	a.rule(record{"name": "Water", "event": "water_found"})
	for _, url := range urls {
		a.hook(url)
	}
	return a
}

func (a *app) deliveries() []record {
	a.t.Helper()
	return list(a.control("GET", "/deliveries", nil), "deliveries")
}

// settled waits until no delivery is waiting.
func (a *app) settled() []record {
	a.t.Helper()
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		all, waiting := a.deliveries(), false
		for _, one := range all {
			waiting = waiting || one["state"] == "waiting"
		}
		if !waiting {
			return all
		}
	}
	a.t.Fatalf("still waiting: %v", a.deliveries())
	return nil
}

func statuses(one record) []any { return pick(list(one, "tries"), "status") }

func ids(all []delivery) []any {
	found := []any{}
	for _, one := range all {
		found = append(found, one.id)
	}
	return found
}

func TestWebhooksTheFormAndTheProof(t *testing.T) {
	inbox := receive(t)
	a := watered(t, inbox.url)
	a.water()
	got := inbox.wait(t, 1)[0]
	alert := without(a.alerts("")[0], "seen_at")
	expect(t, got.body, record{"id": got.id, "type": "alert.raised", "alert": alert})
	expect(t, got.event, "alert.raised")
	if !proven(got, secret) || proven(got, secret+"x") {
		t.Fatal(got.signature)
	}
	sent := a.settled()[0]
	expect(t, without(sent, "tries"), record{
		"id": got.id, "webhook_id": "wh_1", "url": inbox.url, "type": "alert.raised", "alert_id": "al_1", "state": "delivered",
	})
	expect(t, statuses(sent), []int{200})
	expect(t, a.call("GET", "/home", nil)["webhooks"], []record{{"id": "wh_1", "url": inbox.url}})
}

func TestWebhooksTheLimits(t *testing.T) {
	a := start(t)
	long := "http://127.0.0.1:1/" + strings.Repeat("a", 1981)
	for _, body := range []record{
		{"url": long, "secret": secret}, {"url": "https://127.0.0.1/", "secret": "12345678"}, {"url": "http://127.0.0.1:1", "secret": strings.Repeat("~", 200)},
	} {
		expect(t, len(a.call("POST", "/webhooks", body)), 2)
	}
	a.unchanged(func() {
		for _, body := range []record{
			{"url": long + "a", "secret": secret}, {"url": "ftp://x", "secret": secret}, {"url": "", "secret": secret}, {"url": "x", "secret": secret},
			{"url": 5, "secret": secret}, {"secret": secret}, {"url": "http://x"}, {"url": "http://x", "secret": "1234567"},
			{"url": "http://x", "secret": strings.Repeat("a", 201)}, {"url": "http://x", "secret": "with a space"}, {"url": "http://x", "secret": "umläutäää"},
			{"url": "http://x", "secret": "line\nbreaks"}, {"url": "http://x", "secret": secret, "events": []string{}},
		} {
			a.refused(400, "malformed", "POST", "/webhooks", body)
		}
		a.refused(404, "not_found", "DELETE", "/webhooks/wh_9", nil)
	})
}

func TestWebhooksRefusedTwiceThenTaken(t *testing.T) {
	inbox := receive(t, 500, 404)
	a := watered(t, inbox.url)
	a.water()
	got := inbox.wait(t, 3)
	for _, one := range got {
		expect(t, []any{one.id, one.text, proven(one, secret)}, []any{got[0].id, got[0].text, true})
	}
	sent := a.settled()[0]
	expect(t, []any{sent["state"], statuses(sent)}, []any{"delivered", []int{500, 404, 200}})
}

func TestWebhooksAreGivenUpAfterThreeTries(t *testing.T) {
	inbox := receive(t, 500, 302, 199+200)
	a := watered(t, inbox.url, "http://127.0.0.1:1/nobody")
	a.water()
	all := a.settled()
	expect(t, []any{all[0]["state"], statuses(all[0])}, []any{"given_up", []int{500, 302, 399}})
	expect(t, []any{all[1]["state"], statuses(all[1])}, []any{"given_up", []any{nil, nil, nil}})
	time.Sleep(300 * time.Millisecond)
	expect(t, len(inbox.wait(t, 3)), 3)
}

func TestWebhooksARedirectIsNotFollowed(t *testing.T) {
	inbox := receive(t)
	from := httptest.NewServer(http.RedirectHandler(inbox.url, http.StatusTemporaryRedirect))
	defer from.Close()
	a := watered(t, from.URL)
	a.water()
	sent := a.settled()[0]
	expect(t, []any{sent["state"], statuses(sent)}, []any{"given_up", []int{307, 307, 307}})
	expect(t, len(inbox.wait(t, 0)), 0)
}

// The first alert is refused; the second does not wait for its next try.
func TestWebhooksFirstTriesKeepTheirOrder(t *testing.T) {
	inbox := receive(t, 500)
	a := watered(t, inbox.url)
	for range 20 {
		a.water()
	}
	a.settled()
	first, alerts := map[string]bool{}, []any{}
	for _, one := range inbox.wait(t, 21) {
		if !first[one.id] {
			alerts = append(alerts, one.body["alert"].(record)["id"])
		}
		first[one.id] = true
	}
	want := []any{}
	for _, one := range topic(t, "home.alerts") {
		want = append(want, one.value["id"])
	}
	expect(t, alerts, want)
}

func TestWebhooksOnlyThoseThatExistAtThatMoment(t *testing.T) {
	early, late := receive(t), receive(t)
	a := watered(t, early.url)
	a.water()
	second := a.hook(late.url)
	a.water()
	a.settled()
	expect(t, []int{len(early.wait(t, 2)), len(late.wait(t, 1))}, []int{2, 1})
	a.call("DELETE", "/webhooks/"+second, nil)
	a.water()
	a.settled()
	expect(t, []int{len(early.wait(t, 3)), len(late.wait(t, 0))}, []int{3, 1})
}

func TestWebhooksDeletingGivesUpWhatWasToBeSent(t *testing.T) {
	inbox := receive(t)
	a := watered(t, inbox.url)
	a.control("POST", "/happen", record{"name": "webhook_delay"})
	a.water()
	a.call("DELETE", "/webhooks/wh_1", nil)
	a.control("POST", "/happen", record{"name": "webhook_delay", "release": []string{}})
	time.Sleep(200 * time.Millisecond)
	expect(t, len(inbox.wait(t, 0)), 0)
	for _, one := range a.deliveries() {
		expect(t, one["state"], "given_up")
	}
}

func TestWebhooksOutliveARestart(t *testing.T) {
	inbox := receive(t)
	address := newDatabase(t)
	a := open(t, address, small())
	a.rule(record{"event": "water_found"})
	a.hook(inbox.url)
	a.control("POST", "/happen", record{"name": "webhook_delay"})
	a.water()
	a.water()
	held := a.control("GET", "/deliveries", nil)["held"].([]any)
	a.stop()
	a = open(t, address, "not used")
	expect(t, a.control("GET", "/deliveries", nil)["held"], held)
	a.water()
	expect(t, len(inbox.wait(t, 0)), 0)
	expect(t, len(a.control("GET", "/deliveries", nil)["held"].([]any)), 3)
	a.control("POST", "/happen", record{"name": "webhook_delay", "release": []any{held[1]}})
	got := ids(inbox.wait(t, 3))
	expect(t, got[:2], []any{held[1], held[0]})
	// Holding has ended.
	a.water()
	inbox.wait(t, 4)
}

func TestWebhooksATryStillToComeOutlivesARestart(t *testing.T) {
	again[0] = 400 * time.Millisecond
	defer func() { again[0] = 50 * time.Millisecond }()
	inbox := receive(t, 500)
	address := newDatabase(t)
	a := open(t, address, small())
	a.rule(record{"event": "water_found"})
	a.hook(inbox.url)
	a.water()
	inbox.wait(t, 1)
	time.Sleep(50 * time.Millisecond)
	a.stop()
	a = open(t, address, "not used")
	got := inbox.wait(t, 2)
	expect(t, got[1].id, got[0].id)
	expect(t, a.settled()[0]["state"], "delivered")
}

func TestWebhookTricksRepeatAndFalse(t *testing.T) {
	inbox := receive(t)
	a := watered(t, inbox.url)
	for _, name := range []string{"webhook_repeat", "webhook_false"} {
		a.refusedControl(404, "not_found", "POST", "/happen", record{"name": name})
		a.refusedControl(400, "malformed", "POST", "/happen", record{"name": name, "device": sensor})
	}
	a.water()
	a.settled()
	expect(t, a.control("POST", "/happen", record{"name": "webhook_repeat"}), record{"done": "webhook_repeat"})
	expect(t, a.control("POST", "/happen", record{"name": "webhook_false"}), record{"done": "webhook_false"})
	// Both wait for the answer, so all three are here.
	got := inbox.wait(t, 0)
	expect(t, len(got), 3)
	expect(t, []any{got[1].id, got[1].text, proven(got[1], secret)}, []any{got[0].id, got[0].text, true})
	if got[2].id == got[0].id || proven(got[2], secret) {
		t.Fatal(got[2])
	}
	expect(t, got[2].body["alert"], got[0].body["alert"])
}

// A delivery's id is in its header and in its body, so a new id is in both.
func TestWebhookFalseHasItsNewIdInTheBodyToo(t *testing.T) {
	inbox := receive(t)
	a := watered(t, inbox.url)
	a.water()
	a.settled()
	a.control("POST", "/happen", record{"name": "webhook_false"})
	last := inbox.wait(t, 2)[1]
	expect(t, last.body["id"], last.id)
}

func TestWebhookDelayRefusesUnknownIds(t *testing.T) {
	inbox := receive(t)
	a := watered(t, inbox.url)
	expect(t, a.control("POST", "/happen", record{"name": "webhook_delay"}), record{"held": []any{}})
	a.water()
	for _, release := range []any{[]string{"none"}, "x", []int{1}, nil} {
		status, _ := a.send("POST", a.controls+"/happen", record{"name": "webhook_delay", "release": release})
		if status < 400 || status > 499 {
			t.Errorf("%v answered %d", release, status)
		}
	}
	time.Sleep(100 * time.Millisecond)
	expect(t, len(inbox.wait(t, 0)), 0)
}

// An answer whose head came at once but whose body did not end within 10 seconds is none.
func TestWebhooksAnAnswerMustComeWholeWithin10Seconds(t *testing.T) {
	end := make(chan struct{})
	half := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		w.WriteHeader(200)
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Error(err)
		}
		<-end
	}))
	defer half.Close()
	defer close(end)
	slow := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { time.Sleep(8 * time.Second) }))
	defer slow.Close()
	a := watered(t, half.URL, slow.URL)
	a.water()
	time.Sleep(8500 * time.Millisecond)
	all := a.deliveries()
	expect(t, []any{all[0]["state"], len(list(all[0], "tries")), all[1]["state"]}, []any{"waiting", 0, "delivered"})
	time.Sleep(2500 * time.Millisecond)
	if tries := statuses(a.deliveries()[0]); len(tries) == 0 || tries[0] != nil {
		t.Fatal(tries)
	}
}

// A reset clears deliveries, but their ids are never used again.
func TestWebhooksIdsStayNewOverAReset(t *testing.T) {
	inbox := receive(t)
	seen := map[string]bool{}
	a := start(t)
	for round := range 3 {
		a.rule(record{"event": "water_found"})
		a.hook(inbox.url)
		a.water()
		seen[inbox.wait(t, round+1)[round].id] = true
		a.control("POST", "/reset", nil)
		expect(t, a.control("GET", "/deliveries", nil), record{"deliveries": []any{}, "held": []any{}})
		expect(t, a.call("GET", "/home", nil)["webhooks"], []any{})
	}
	expect(t, len(seen), 3)
}

// The first alert is refused, and its second try gets no answer for three seconds. The next alert is sent
// meanwhile: a later delivery does not wait for another try of an earlier one.
func TestWebhooksALaterDeliveryDoesNotWaitForAnotherTry(t *testing.T) {
	came := make(chan string, 10)
	address := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, sent *http.Request) {
		came <- sent.Header.Get("X-Hearth-Delivery")
		switch len(came) {
		case 1:
			w.WriteHeader(500)
		case 2:
			time.Sleep(3 * time.Second)
		}
	}))
	defer address.Close()
	a := watered(t, address.URL)
	a.water()
	for len(came) < 2 {
		time.Sleep(5 * time.Millisecond)
	}
	began := time.Now()
	a.water()
	for len(came) < 3 {
		time.Sleep(5 * time.Millisecond)
	}
	if took := time.Since(began); took > time.Second {
		t.Fatalf("the next alert was sent after %s", took)
	}
}
