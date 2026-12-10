package tests

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

// deliveries waits until ok says the deliveries are as wanted.
func deliveries(t *testing.T, within time.Duration, ok func([]any) bool) []any {
	t.Helper()
	until := time.Now().Add(within)
	for {
		d := must(t, 200, controls.URL, "GET", "/deliveries", "", nil).list("deliveries")
		if ok(d) {
			return d
		}
		if time.Now().After(until) {
			t.Fatalf("deliveries: %v", d)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// A webhook answered after a reset must not write over the delivery that has its number now.
func TestADeliveryFromBeforeAResetLeavesTheNewOne(t *testing.T) {
	tok := fresh(t)
	release, reached := make(chan bool), make(chan bool, 4)
	slow := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		reached <- true
		<-release
	}))
	defer slow.Close()
	must(t, 201, api.URL, "POST", "/webhooks", tok, map[string]any{"url": slow.URL})
	to(t, "2027-03-22T10:00:00+01:00")
	must(t, 201, api.URL, "POST", "/accounts/depot/orders", tok, map[string]any{"side": "buy", "type": "market", "symbol": "TSLF.QX", "shares": 1, "client_order_id": "old"})
	to(t, "2027-03-22T10:00:01+01:00")
	<-reached
	fast := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {}))
	defer fast.Close()
	tok = fresh(t)
	must(t, 201, api.URL, "POST", "/webhooks", tok, map[string]any{"url": fast.URL})
	to(t, "2027-03-22T10:00:00+01:00")
	must(t, 201, api.URL, "POST", "/accounts/depot/orders", tok, map[string]any{"side": "buy", "type": "market", "symbol": "TSLF.QX", "shares": 1, "client_order_id": "new"})
	to(t, "2027-03-22T10:00:01+01:00")
	deliveries(t, 5*time.Second, func(d []any) bool { return len(d) == 1 && d[0].(map[string]any)["state"] == "delivered" })
	close(release)
	time.Sleep(time.Second)
	d := deliveries(t, 0, func(d []any) bool { return true })
	m := d[0].(map[string]any)
	if len(d) != 1 || m["tries"].(float64) != 1 || len(m["answers"].([]any)) != 1 {
		t.Fatalf("the old answer was written over the new delivery: %v", d)
	}
}

// One webhook that never answers holds up no other.
func TestASlowWebhookHoldsUpNoOther(t *testing.T) {
	tok := fresh(t)
	stuck := make(chan bool)
	slow := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) { <-stuck }))
	defer slow.Close()
	defer close(stuck)
	fast := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {}))
	defer fast.Close()
	must(t, 201, api.URL, "POST", "/webhooks", tok, map[string]any{"url": slow.URL})
	must(t, 201, api.URL, "POST", "/webhooks", tok, map[string]any{"url": fast.URL})
	to(t, "2027-03-22T10:00:00+01:00")
	must(t, 201, api.URL, "POST", "/accounts/depot/orders", tok, map[string]any{"side": "buy", "type": "market", "symbol": "TSLF.QX", "shares": 1, "client_order_id": "one"})
	must(t, 201, api.URL, "POST", "/accounts/depot/orders", tok, map[string]any{"side": "buy", "type": "market", "symbol": "PMBT.QX", "shares": 1, "client_order_id": "two"})
	to(t, "2027-03-22T10:00:01+01:00")
	deliveries(t, 3*time.Second, func(d []any) bool {
		done := 0
		for _, x := range d {
			if x.(map[string]any)["state"] == "delivered" {
				done++
			}
		}
		return done == 2
	})
}

// A write to ClickHouse that fails part way writes nothing twice when it is tried again.
func TestAPartWrittenFlushIsNotWrittenTwice(t *testing.T) {
	fresh(t)
	flaky.breakWrites(1, 1)
	if a := send(t, controls.URL, "PUT", "/time", "", map[string]any{"now": "2027-03-22T17:00:00+01:00"}); a.status != 500 {
		t.Fatalf("the failed write was not told: %d %v", a.status, a.body)
	}
	to(t, "2027-03-22T17:00:00+01:00")
	if twice := clickhouse(t, "SELECT count() - uniqExact(symbol, at) FROM ticks"); twice != "0" {
		t.Fatalf("%s ticks written twice", twice)
	}
	if n := clickhouse(t, "SELECT count() FROM ticks WHERE at > 1805702400 AND at <= 1805734800"); n != "345600" {
		t.Fatalf("%s ticks of the day, want 12 stocks × 8 hours, 345600", n)
	}
}

// A reset that fails at ClickHouse leaves the world, and its prices, as they were.
func TestAFailedResetLeavesTheWorld(t *testing.T) {
	tok := fresh(t)
	to(t, "2027-03-22T11:00:00+01:00")
	before := must(t, 200, api.URL, "GET", "/stocks", tok, nil).list("stocks")
	candles := func() int {
		return len(must(t, 200, api.URL, "GET", "/stocks/TSLF.QX/candles?per=day&from=2025-03-01T00:00:00%2B01:00&to=2027-03-22T11:00:00%2B01:00", tok, nil).list("candles"))
	}
	days := candles()
	if days < 100 {
		t.Fatalf("%d day candles before the reset", days)
	}
	// The reset fails, and so does the first repair after it: the clock repairs.
	flaky.breakWrites(0, 2)
	if a := send(t, controls.URL, "POST", "/reset", "", nil); a.status != 500 {
		t.Fatalf("reset: %d %v", a.status, a.body)
	}
	until := time.Now().Add(20 * time.Second)
	for flaky.failing() > 0 || candles() != days {
		if time.Now().After(until) {
			t.Fatalf("%d day candles, want %d", candles(), days)
		}
		time.Sleep(200 * time.Millisecond)
	}
	after := must(t, 200, api.URL, "GET", "/stocks", tok, nil).list("stocks")
	a, _ := json.Marshal(before)
	b, _ := json.Marshal(after)
	if string(a) != string(b) {
		t.Fatalf("before:\n%s\nafter:\n%s", a, b)
	}
	if twice := clickhouse(t, "SELECT count() - uniqExact(symbol, at) FROM ticks"); twice != "0" {
		t.Fatalf("%s ticks written twice", twice)
	}
}

// When settling a second fails, the same second is settled again: no order or alert skips it.
func TestASecondThatFailedIsSettledAgain(t *testing.T) {
	tok := fresh(t)
	db, err := sql.Open("mysql", setting("QUILL_MYSQL", "quill:quill-test-owner@tcp(127.0.0.1:4514)/quill"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	to(t, "2027-03-22T10:00:00+01:00")
	for _, id := range []string{"a", "b"} {
		must(t, 201, api.URL, "POST", "/accounts/depot/orders", tok, map[string]any{"side": "buy", "type": "market", "symbol": "TSLF.QX", "shares": 1, "client_order_id": id})
	}
	must(t, 201, api.URL, "POST", "/alerts", tok, map[string]any{"symbol": "TSLF.QX", "below": 100000})
	if _, err := db.Exec("RENAME TABLE activity TO activity_away"); err != nil {
		t.Fatal(err)
	}
	failed := send(t, controls.URL, "PUT", "/time", "", map[string]any{"now": "2027-03-22T10:00:01+01:00"})
	if _, err := db.Exec("RENAME TABLE activity_away TO activity"); err != nil {
		t.Fatal(err)
	}
	if failed.status != 500 {
		t.Fatalf("the failure was not told: %d", failed.status)
	}
	to(t, "2027-03-22T10:00:05+01:00")
	at := "2027-03-22T10:00:01+01:00"
	for _, o := range must(t, 200, api.URL, "GET", "/accounts/depot/orders?status=filled", tok, nil).list("orders") {
		if m := o.(map[string]any); m["done_at"] != at {
			t.Fatalf("filled at %v, want %s", m["done_at"], at)
		}
	}
	if n := len(must(t, 200, api.URL, "GET", "/accounts/depot/orders?status=filled", tok, nil).list("orders")); n != 2 {
		t.Fatalf("%d filled", n)
	}
	a := must(t, 200, api.URL, "GET", "/alerts", tok, nil).list("alerts")
	if a[0].(map[string]any)["went_off_at"] != at {
		t.Fatalf("alert: %v", a[0])
	}
	if n := len(must(t, 200, api.URL, "GET", "/accounts/depot/activity", tok, nil).list("activity")); n == 0 {
		t.Fatal("no activity")
	}
}

// A stream that came back with Last-Event-ID ends at a reset, and one that comes back after it gets prices.
func TestAStreamEndsAtAReset(t *testing.T) {
	tok := fresh(t)
	to(t, "2027-03-22T11:00:00+01:00")
	open := func(last string) *http.Response {
		req, _ := http.NewRequest("GET", api.URL+"/stream?symbols=TSLF.QX", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Last-Event-ID", last)
		got, err := http.DefaultClient.Do(req)
		if err != nil || got.StatusCode != 200 {
			t.Fatal(err, got)
		}
		return got
	}
	got := open("1805709590") // 10:59:50
	ended := make(chan error, 1)
	go func() { _, err := io.Copy(io.Discard, got.Body); ended <- err }()
	time.Sleep(300 * time.Millisecond)
	fresh(t)
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream did not end at the reset")
	}
	again := open("1805709600") // the time before the reset
	defer again.Body.Close()
	go func() {
		time.Sleep(300 * time.Millisecond)
		to(t, "2027-03-22T09:00:02+01:00")
	}()
	ids, _ := events(t, again.Body, 2)
	if len(ids) != 2 || ids[0] != "1805702401" {
		t.Fatalf("ids after the reset: %v", ids)
	}
}

// A stream refused for its stocks leaves the ticket.
func TestATicketOutlivesARefusedStream(t *testing.T) {
	tok := fresh(t)
	ticket := must(t, 201, api.URL, "POST", "/stream/tickets", tok, nil).str("ticket")
	if a := send(t, api.URL, "GET", "/stream?symbols=NONE.QX&ticket="+ticket, "", nil); a.status != 404 {
		t.Fatal(a.status)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", api.URL+"/stream?symbols=TSLF.QX&ticket="+ticket, nil)
	got, err := http.DefaultClient.Do(req)
	if err != nil || got.StatusCode != 200 {
		t.Fatal(err, got.StatusCode)
	}
	got.Body.Close()
}

// The starting data's orders are checked as the API checks them.
func TestDataOrdersAreChecked(t *testing.T) {
	for name, change := range map[string]func(map[string]any){
		"market with a limit": func(o map[string]any) { o["type"], o["limit"] = "market", 10 },
		"stop buy":            func(o map[string]any) { o["type"], o["side"] = "stop", "buy" },
		"no shares":           func(o map[string]any) { o["shares"] = 0 },
		"until next week":     func(o map[string]any) { o["until"] = "week" },
	} {
		var d map[string]any
		json.Unmarshal(data, &d)
		change(d["orders"].([]any)[0].(map[string]any))
		if a := send(t, controls.URL, "POST", "/reset", "", d); a.status != 400 {
			t.Fatalf("%s: %d %v", name, a.status, a.body)
		}
	}
	var d map[string]any
	json.Unmarshal(data, &d)
	orders := d["orders"].([]any)
	d["orders"] = append(orders, orders[0])
	if a := send(t, controls.URL, "POST", "/reset", "", d); a.status != 400 {
		t.Fatalf("an order twice: %d", a.status)
	}
	fresh(t)
}

// A known path asked with another method answers 405, with the methods it takes.
func TestWrongMethod(t *testing.T) {
	for _, c := range []struct{ base, method, path, allow string }{
		{controls.URL, "GET", "/reset", "POST"},
		{api.URL, "PUT", "/stocks", "GET"},
		{api.URL, "DELETE", "/accounts/depot", "GET"},
	} {
		req, _ := http.NewRequest(c.method, c.base+c.path, nil)
		got, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		got.Body.Close()
		if got.StatusCode != 405 || got.Header.Get("Allow") != c.allow {
			t.Fatalf("%s %s: %d, Allow %q", c.method, c.path, got.StatusCode, got.Header.Get("Allow"))
		}
	}
	if a := send(t, api.URL, "GET", "/nothing", "", nil); a.status != 404 {
		t.Fatal(a.status)
	}
}

// Shares bought today change today only from what was paid for them.
func TestChangeTodayOfSharesBoughtToday(t *testing.T) {
	tok := fresh(t)
	to(t, "2027-03-22T10:00:00+01:00")
	must(t, 201, api.URL, "POST", "/accounts/depot/orders", tok, map[string]any{"side": "buy", "type": "market", "symbol": "TSLF.QX", "shares": 10, "client_order_id": "today"})
	to(t, "2027-03-22T10:00:01+01:00")
	paid := cents(must(t, 200, api.URL, "GET", "/accounts/depot/orders?status=filled", tok, nil).get("orders.0").(map[string]any)["price"].(float64))
	to(t, "2027-03-22T10:30:00+01:00")
	now := price(t, tok, "TSLF.QX")
	for _, x := range must(t, 200, api.URL, "GET", "/accounts/depot/positions", tok, nil).list("positions") {
		if m := x.(map[string]any); m["symbol"] == "TSLF.QX" {
			if got := cents(m["change_today"].(float64)); got != 10*(now-paid) {
				t.Fatalf("change today %d, want 10 × (%d − %d)", got, now, paid)
			}
			return
		}
	}
	t.Fatal("no position")
}
