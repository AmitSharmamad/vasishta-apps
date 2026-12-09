package tests

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

const proofSecret = "a-long-secret"

var allEvents = []string{"flight.delayed", "flight.cancelled", "hold.expired"}

func (a *App) listen(url string, events ...string) Object {
	a.t.Helper()
	return a.good(http.MethodPost, "/webhooks", Object{"url": url, "secret": proofSecret, "events": events})
}

// proven checks the proof with code of its own, and gives the time in it.
func proven(one Delivery, secret string) (int64, bool) {
	stamp, proof, _ := strings.Cut(one.Header.Get("X-Skylark-Signature"), ",")
	seconds := strings.TrimPrefix(stamp, "t=")
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(seconds + "."))
	mac.Write(one.Raw)
	at, err := strconv.ParseInt(seconds, 10, 64)
	return at, err == nil && strings.HasPrefix(stamp, "t=") && proof == "v1="+hex.EncodeToString(mac.Sum(nil))
}

func ids(got []Delivery) []string {
	found := []string{}
	for _, one := range got {
		found = append(found, one.Header.Get("X-Skylark-Delivery"))
	}
	return found
}

func states(deliveries []Object) []string {
	found := []string{}
	for _, one := range deliveries {
		found = append(found, fmt.Sprintf("%v %v %d", one["id"], one["state"], len(one["tries"].([]any))))
	}
	return found
}

func TestWebhooksTheFields(t *testing.T) {
	a := start(t)
	hook := func(url, secret any, events any) Object {
		return Object{"url": url, "secret": secret, "events": events}
	}
	for _, body := range []Object{
		hook("http://127.0.0.1:9/", strings.Repeat("s", 7), allEvents), hook("http://127.0.0.1:9/", strings.Repeat("s", 201), allEvents),
		hook("http://127.0.0.1:9/", proofSecret, []string{}), hook("http://127.0.0.1:9/", proofSecret, []string{"flight.landed"}),
		hook("ftp://127.0.0.1/", proofSecret, allEvents), hook("nowhere", proofSecret, allEvents), hook("", proofSecret, allEvents),
		{"url": "http://127.0.0.1:9/", "secret": proofSecret}, {"url": "http://127.0.0.1:9/", "events": allEvents},
	} {
		a.mustRefuse("malformed", http.MethodPost, "/webhooks", body)
	}
	same(t, "8 letters", a.good(http.MethodPost, "/webhooks", hook("http://127.0.0.1:9/", strings.Repeat("s", 8), allEvents))["id"], "wh_1")
	same(t, "200 letters", a.good(http.MethodPost, "/webhooks", hook("https://127.0.0.1:9/", strings.Repeat("s", 200), allEvents)),
		Object{"id": "wh_2", "url": "https://127.0.0.1:9/", "events": allEvents})
	if all := string(text(t, a.changes())); strings.Contains(all, "ssssssss") {
		t.Error("the secret is in the changes", all)
	}
}

func TestWebhooksWhatADeliveryHolds(t *testing.T) {
	a, box := start(t), inbox(t)
	a.listen(box.URL, allEvents...)
	a.book(a.roundTrip("light", "SL 1", "2027-04-07", "SL 2", "2027-04-09", 1), "card", ann)
	a.book(a.oneWay("light", "SL 3", "2027-04-07", 1), "hold", ben)
	a.delay("SL 2", "2027-04-09", 95)
	a.settled()
	delayed := a.get("SKY-10001")
	a.ground("SL 1", "2027-04-07")
	a.settled()
	cancelled := a.get("SKY-10001")
	a.forward("2027-03-23T08:00:00Z")
	a.settled()
	got := box.wait(t, 3)
	for at, want := range []Object{
		{"id": "del_1", "type": "flight.delayed", "flight": dig(t, delayed, "flights", 1), "booking": delayed},
		{"id": "del_2", "type": "flight.cancelled", "flight": dig(t, cancelled, "flights", 0), "booking": cancelled},
		{"id": "del_3", "type": "hold.expired", "flight": nil, "booking": a.get("SKY-10002")},
	} {
		same(t, "body", got[at].Body, want)
		same(t, "headers", []string{got[at].Header.Get("X-Skylark-Event"), got[at].Header.Get("X-Skylark-Delivery")}, []any{want["type"], want["id"]})
		if stamp, right := proven(got[at], proofSecret); !right || stamp != a.clock.Now().Unix() {
			t.Error("wrong proof", got[at].Header)
		}
		if _, right := proven(got[at], "another secret"); right {
			t.Error("any secret proves it")
		}
	}
	log := a.settled()
	same(t, "log", states(log), []string{"del_1 delivered 1", "del_2 delivered 1", "del_3 delivered 1"})
	same(t, "first of the log", []any{log[0]["type"], log[0]["webhook"], log[0]["url"], dig(t, log[0], "tries", 0, "status")}, []any{"flight.delayed", "wh_1", box.URL, 200})
}

func TestWebhooksOneDeliveryForEachBookingAndWebhook(t *testing.T) {
	a, all, some := start(t), inbox(t), inbox(t)
	a.listen(all.URL, allEvents...)
	a.listen(some.URL, "flight.cancelled")
	offer := a.oneWay("flex", "SL 1", "2027-04-07", 1)
	a.book(offer, "card", ann)
	a.book(offer, "hold", ann)
	a.book(offer, "card", ann)
	a.cancel("SKY-10003")
	a.delay("SL 1", "2027-04-07", 30)
	a.delay("SL 3", "2027-04-07", 30)
	a.ground("SL 1", "2027-04-07")
	a.forward("2027-03-24T08:00:00Z")
	a.settled()
	kinds := func(got []Delivery) []string {
		found := []string{}
		for _, one := range got {
			found = append(found, fmt.Sprintf("%v %v", one.Body["type"], dig(t, one.Body, "booking", "id")))
		}
		return found
	}
	same(t, "all events, and no hold.expired", kinds(all.wait(t, 4)), []string{
		"flight.delayed SKY-10001", "flight.delayed SKY-10002", "flight.cancelled SKY-10001", "flight.cancelled SKY-10002",
	})
	same(t, "one kind", kinds(some.wait(t, 2)), []string{"flight.cancelled SKY-10001", "flight.cancelled SKY-10002"})
	same(t, "the ended hold", dig(t, all.wait(t, 4)[3].Body, "booking", "status"), "expired")
}

func TestWebhooksTheUsersOwnCallsSendNothing(t *testing.T) {
	a, box := start(t), inbox(t)
	a.listen(box.URL, allEvents...)
	a.book(a.oneWay("flex", "SL 1", "2027-04-07", 1), "hold", ann)
	a.good(http.MethodPost, "/bookings/SKY-10001/confirm", Object{"payment": "card"})
	a.change("SKY-10001", a.newFlight("SKY-10001", "out", "SL 3", "2027-04-07"))
	a.cancel("SKY-10001")
	same(t, "deliveries", a.settled(), []Object{})
}

func TestWebhooksStopWhenDeleted(t *testing.T) {
	a, box := start(t), inbox(t)
	a.listen(box.URL, allEvents...)
	a.book(a.oneWay("flex", "SL 1", "2027-04-07", 1), "card", ann)
	same(t, "status", a.call(http.MethodDelete, "/webhooks/wh_1", nil), Reply{Status: http.StatusNoContent})
	a.mustRefuse("not_found", http.MethodDelete, "/webhooks/wh_1", nil)
	a.delay("SL 1", "2027-04-07", 30)
	same(t, "deliveries", a.settled(), []Object{})
	same(t, "the next id", a.listen(box.URL, allEvents...)["id"], "wh_2")
}

// The clock stands still between the tries here, so the time in the proof is moved by hand.
func TestWebhooksRefusedThreeTimesIsGivenUp(t *testing.T) {
	a, box := start(t), inbox(t)
	a.options.Again = []time.Duration{300 * time.Millisecond, 300 * time.Millisecond}
	a.restart()
	a.listen(box.URL, allEvents...)
	a.book(a.oneWay("flex", "SL 1", "2027-04-07", 1), "card", ann)
	box.answer(http.StatusInternalServerError)
	a.delay("SL 1", "2027-04-07", 30)
	first := a.clock.Now().Unix()
	for count := 1; count < 3; count++ {
		box.wait(t, count)
		a.clock.Move(10 * time.Second)
	}
	got := box.wait(t, 3)
	log := a.settled()
	same(t, "log", states(log), []string{"del_1 given_up 3"})
	for at, one := range got {
		same(t, "the same id", ids(got)[at], "del_1")
		same(t, "the same body", string(one.Raw), string(got[0].Raw))
		if stamp, right := proven(one, proofSecret); !right || stamp != first+int64(10*at) {
			t.Errorf("try %d has the proof %s", at, one.Header.Get("X-Skylark-Signature"))
		}
		same(t, "answer", dig(t, log[0], "tries", at, "status"), 500)
	}
	time.Sleep(700 * time.Millisecond)
	same(t, "nothing after that", len(box.wait(t, 3)), 3)
}

func TestWebhooksOnlyA2xxIsAnAnswer(t *testing.T) {
	for status, state := range map[int]string{
		200: "del_1 delivered 1", 204: "del_1 delivered 1", 299: "del_1 delivered 1", 304: "del_1 given_up 3", 400: "del_1 given_up 3", 410: "del_1 given_up 3",
	} {
		a, box := start(t), inbox(t)
		a.listen(box.URL, allEvents...)
		a.book(a.oneWay("flex", "SL 1", "2027-04-07", 1), "card", ann)
		box.answer(status)
		a.delay("SL 1", "2027-04-07", 30)
		same(t, strconv.Itoa(status), states(a.settled()), []string{state})
	}
}

// The address answers 302, which is no 2xx, whatever the other address would say.
func TestWebhooksARedirectIsNoAnswer(t *testing.T) {
	a := start(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/moved" {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.Redirect(w, r, "/moved", http.StatusFound)
	}))
	t.Cleanup(server.Close)
	a.listen(server.URL, allEvents...)
	a.book(a.oneWay("flex", "SL 1", "2027-04-07", 1), "card", ann)
	a.delay("SL 1", "2027-04-07", 30)
	log := a.settled()
	same(t, "log", states(log), []string{"del_1 given_up 3"})
	same(t, "status", dig(t, log[0], "tries", 0, "status"), 302)
}

func TestWebhooksNobodyThere(t *testing.T) {
	a := start(t)
	server := httptest.NewServer(http.NotFoundHandler())
	server.Close()
	a.listen(server.URL, allEvents...)
	a.book(a.oneWay("flex", "SL 1", "2027-04-07", 1), "card", ann)
	a.delay("SL 1", "2027-04-07", 30)
	log := a.settled()
	same(t, "log", states(log), []string{"del_1 given_up 3"})
	same(t, "status", dig(t, log[0], "tries", 0, "status"), nil)
}

// An answer after 8 seconds counts. One that takes 12 does not, and the delivery is sent again.
func TestWebhooksTenSecondsToAnswer(t *testing.T) {
	for wait, state := range map[time.Duration]string{8 * time.Second: "del_1 delivered 1", 12 * time.Second: "del_1 delivered 2"} {
		t.Run(wait.String(), func(t *testing.T) {
			t.Parallel()
			a, asked := start(t), make(chan bool, 10)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				asked <- true
				if len(asked) == 1 {
					time.Sleep(wait)
				}
				w.WriteHeader(http.StatusOK)
			}))
			t.Cleanup(server.Close)
			a.listen(server.URL, allEvents...)
			a.book(a.oneWay("flex", "SL 1", "2027-04-07", 1), "card", ann)
			a.delay("SL 1", "2027-04-07", 30)
			time.Sleep(11 * time.Second)
			same(t, "log", states(a.settled()), []string{state})
		})
	}
}

// The first try of each goes out in the order things happened, over many bookings and times.
func TestWebhooksFirstTriesGoInOrder(t *testing.T) {
	a, box := start(t), inbox(t)
	a.listen(box.URL, allEvents...)
	want := []string{}
	for day := 7; day < 20; day++ {
		booking := a.book(a.oneWay("flex", "SL 1", fmt.Sprintf("2027-04-%02d", day), 1), "hold", ann)
		want = append(want, fmt.Sprintf("hold.expired %v", booking["id"]))
		a.forward(fmt.Sprintf("2027-03-22T08:%02d:00Z", day))
	}
	a.book(a.oneWay("flex", "SL 3", "2027-04-07", 1), "card", ann)
	for minutes := 1; minutes <= 5; minutes++ {
		a.delay("SL 3", "2027-04-07", minutes)
	}
	a.forward("2027-03-24T08:00:00Z")
	a.settled()
	got := box.wait(t, 18)
	for at, one := range got[5:] {
		same(t, "the hold that ended", fmt.Sprintf("%v %v", one.Body["type"], dig(t, one.Body, "booking", "id")), want[at])
	}
	for at, id := range ids(got) {
		same(t, "id", id, fmt.Sprintf("del_%d", at+1))
	}
	for at, one := range got[:5] {
		same(t, "each body is of its own moment", dig(t, one.Body, "flight", "delay_minutes"), at+1)
	}
}

func TestWebhooksRepeatedLateAndOutOfOrder(t *testing.T) {
	a, box := start(t), inbox(t)
	a.listen(box.URL, allEvents...)
	a.book(a.oneWay("flex", "SL 1", "2027-04-07", 1), "card", ann)
	a.happen("webhook_delay", nil)
	for minutes := 1; minutes <= 4; minutes++ {
		a.delay("SL 1", "2027-04-07", minutes)
	}
	same(t, "held", states(a.settled()), []string{"del_1 held 0", "del_2 held 0", "del_3 held 0", "del_4 held 0"})
	a.clock.Move(time.Hour)
	a.happen("webhook_delay", Object{"release": []string{"del_4", "del_2"}})
	a.settled()
	same(t, "order", ids(box.wait(t, 4)), []string{"del_4", "del_2", "del_1", "del_3"})
	a.delay("SL 1", "2027-04-07", 5)
	a.settled()
	a.clock.Move(time.Minute)
	a.happen("webhook_repeat", nil)
	a.settled()
	got := box.wait(t, 6)
	same(t, "holding has ended and the last is repeated", ids(got[4:]), []string{"del_5", "del_5"})
	same(t, "the same body", string(got[5].Raw), string(got[4].Raw))
	for at, ago := range []int64{60, 60, 60, 60, 60, 0} {
		if stamp, right := proven(got[at], proofSecret); !right || stamp != a.clock.Now().Unix()-ago {
			t.Errorf("delivery %d has the proof %s", at, got[at].Header.Get("X-Skylark-Signature"))
		}
	}
}

func TestWebhooksAFalseOneHasAWrongProof(t *testing.T) {
	a, box := start(t), inbox(t)
	a.listen(box.URL, allEvents...)
	a.book(a.oneWay("flex", "SL 1", "2027-04-07", 1), "card", ann)
	a.delay("SL 1", "2027-04-07", 30)
	a.settled()
	before := a.state()
	a.happen("webhook_false", nil)
	log := a.settled()
	got := box.wait(t, 2)
	same(t, "ids", ids(got), []string{"del_1", "del_2"})
	same(t, "the same body", string(got[1].Raw), string(got[0].Raw))
	if _, right := proven(got[1], proofSecret); right || got[1].Header.Get("X-Skylark-Signature") == "" {
		t.Error("the false delivery has the proof", got[1].Header)
	}
	same(t, "state", log[1]["state"], "false")
	same(t, "the data", a.state(), before)
}

func TestWebhooksHeldDeliveriesDoNotOutliveARestart(t *testing.T) {
	a, box := start(t), inbox(t)
	a.listen(box.URL, allEvents...)
	a.book(a.oneWay("flex", "SL 1", "2027-04-07", 1), "card", ann)
	a.happen("webhook_delay", nil)
	a.delay("SL 1", "2027-04-07", 30)
	a.restart()
	a.happen("webhook_delay", Object{"release": []string{}})
	a.delay("SL 1", "2027-04-07", 60)
	a.settled()
	got := box.wait(t, 1)
	same(t, "only the new one", []any{len(got), dig(t, got[0].Body, "flight", "delay_minutes")}, []int{1, 60})
}

// An address that never answers, from before a reset, once held up the first delivery after it.
func TestWebhooksAResetLetsGoOfATryOnItsWay(t *testing.T) {
	a, box, asked, done := start(t), inbox(t), make(chan bool, 1), make(chan bool)
	slow := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		asked <- true
		<-done
	}))
	t.Cleanup(slow.Close)
	t.Cleanup(func() { close(done) })
	for _, url := range []string{slow.URL, box.URL} {
		a.reset(nil)
		a.listen(url, allEvents...)
		a.book(a.oneWay("flex", "SL 1", "2027-04-07", 1), "card", ann)
		a.delay("SL 1", "2027-04-07", 30)
		if url == slow.URL {
			<-asked
		}
	}
	same(t, "told", box.wait(t, 1)[0].Body["type"], "flight.delayed")
}

// Go reads the machine's proxy once in a program, so the test runs itself again with one set.
func TestWebhooksDoNotGoThroughTheMachinesProxy(t *testing.T) {
	const again = "TRAVEL_TEST_BEHIND_A_PROXY"
	if os.Getenv(again) == "" {
		box := inbox(t)
		run := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$")
		run.Env = append(os.Environ(), again+"=yes", "HTTP_PROXY="+box.URL, "http_proxy="+box.URL, "NO_PROXY=", "no_proxy=")
		if said, err := run.CombinedOutput(); err != nil {
			t.Errorf("%v: %s", err, said)
		}
		same(t, "what the proxy got", len(box.wait(t, 0)), 0)
		return
	}
	a := start(t)
	a.listen("http://nobody.invalid/", allEvents...)
	a.book(a.oneWay("flex", "SL 1", "2027-04-07", 1), "card", ann)
	a.delay("SL 1", "2027-04-07", 30)
	same(t, "log", states(a.settled()), []string{"del_1 given_up 3"})
}
