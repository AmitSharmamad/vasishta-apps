package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"quill/src/app"
)

// While ClickHouse refuses prices, orders are still placed and cancelled: the money is in MySQL.
func TestOrdersWhileClickHouseRefusesWrites(t *testing.T) {
	tok := fresh(t)
	to(t, "2027-03-22T10:00:00+01:00")
	flaky.breakWrites(0, 1<<30)
	defer flaky.breakWrites(0, 0)
	send(t, controls.URL, "PUT", "/time", "", map[string]any{"now": "2027-03-22T10:00:05+01:00"})
	body := map[string]any{"side": "buy", "type": "limit", "symbol": "TSLF.QX", "shares": 1, "limit": 1, "client_order_id": "down"}
	o := must(t, 201, api.URL, "POST", "/accounts/paper/orders", tok, body)
	must(t, 204, api.URL, "DELETE", "/orders/"+o.str("id"), tok, nil)
	happen(t, map[string]any{"name": "halt", "symbol": "TSLF.QX", "minutes": 1})
	// The prices kept back are written once ClickHouse takes them.
	flaky.breakWrites(0, 0)
	to(t, "2027-03-22T10:00:06+01:00")
	if n := clickhouse(t, "SELECT count() FROM ticks WHERE at > 1805706000"); n != "71" {
		t.Fatalf("%s ticks after 10:00:00, want 6 seconds of 12 stocks less the halted one", n)
	}
}

// Ids that differ only in a space at the end are two ids.
func TestClientOrderIDsWithASpaceAtTheEnd(t *testing.T) {
	tok := fresh(t)
	body := map[string]any{"side": "buy", "type": "limit", "symbol": "PMBT.QX", "shares": 1, "limit": 5, "client_order_id": "a"}
	must(t, 201, api.URL, "POST", "/accounts/paper/orders", tok, body)
	body["client_order_id"] = "a "
	must(t, 201, api.URL, "POST", "/accounts/paper/orders", tok, body)
	must(t, 200, api.URL, "POST", "/accounts/paper/orders", tok, body)
}

// Every answer's Date is the app's time as it is when the answer goes: after a move, and on a redirect.
func TestTheDateOfEveryAnswer(t *testing.T) {
	fresh(t)
	a := must(t, 200, controls.URL, "PUT", "/time", "", map[string]any{"now": "2027-03-22T10:00:00+01:00"})
	if d := a.header.Get("Date"); d != "Mon, 22 Mar 2027 09:00:00 GMT" {
		t.Errorf("after the move: %s", d)
	}
	for _, base := range []string{api.URL, controls.URL} {
		req, _ := http.NewRequest("GET", base+"//market", nil)
		got, err := http.DefaultTransport.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		got.Body.Close()
		if d := got.Header.Get("Date"); d != "Mon, 22 Mar 2027 09:00:00 GMT" {
			t.Errorf("a doubled slash: %d %s", got.StatusCode, d)
		}
	}
}

// A good token is not called a bad one because MySQL can't be read.
func TestATokenThatCannotBeChecked(t *testing.T) {
	tok := fresh(t)
	db := mysqlDB(t)
	if _, err := db.Exec("RENAME TABLE tokens TO tokens_away"); err != nil {
		t.Fatal(err)
	}
	one, two := send(t, api.URL, "GET", "/market", tok, nil), send(t, api.URL, "GET", "/stream", tok, nil)
	if _, err := db.Exec("RENAME TABLE tokens_away TO tokens"); err != nil {
		t.Fatal(err)
	}
	if one.status != 500 || two.status != 500 {
		t.Fatalf("%d %v, stream %d %v", one.status, one.body, two.status, two.body)
	}
}

// leaving sends a request whose sender goes away once a write of prices has landed in ClickHouse.
func leaving(t *testing.T, method, url, tok string, body any) {
	t.Helper()
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	text, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(text))
	req.Header.Set("Authorization", "Bearer "+tok)
	flaky.afterWrite(leave)
	if got, err := http.DefaultClient.Do(req); err == nil {
		got.Body.Close()
		t.Fatalf("answered %d before its sender left", got.StatusCode)
	}
}

// A reset whose sender goes away half-way leaves ClickHouse with the prices of one world, not of two.
func TestAResetWhoseSenderLeaves(t *testing.T) {
	tok := fresh(t)
	var d map[string]any
	json.Unmarshal(data, &d)
	d["stocks"].([]any)[1].(map[string]any)["price"] = 50
	leaving(t, "POST", controls.URL+"/reset", "", d)
	path := "/stocks/TSLF.QX/candles?per=day&from=2027-03-01T00:00:00%2B01:00&to=2027-03-21T00:00:00%2B01:00"
	for until := time.Now().Add(20 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		now := price(t, tok, "TSLF.QX")
		c := must(t, 200, api.URL, "GET", path, tok, nil).list("candles")
		// 5000 is the new world, 2835 the old one; TSLF moves a few cents in these seconds.
		if len(c) == 15 {
			if last := cents(c[14].(map[string]any)["close"].(float64)); max(last-now, now-last) < 100 {
				break
			}
		}
		if time.Now().After(until) {
			t.Fatalf("%d candles, price %d", len(c), now)
		}
	}
	fresh(t)
}

// Prices that landed while the one who asked went away are not written again.
func TestAFlushWhoseSenderLeaves(t *testing.T) {
	tok := fresh(t)
	flaky.breakWrites(0, 1<<30)
	send(t, controls.URL, "PUT", "/time", "", map[string]any{"now": "2027-03-22T09:05:00+01:00"})
	flaky.breakWrites(0, 0)
	leaving(t, "PUT", controls.URL+"/time", tok, map[string]any{"now": "2027-03-22T09:06:00+01:00"})
	to(t, "2027-03-22T09:07:00+01:00")
	if twice := clickhouse(t, "SELECT count() - uniqExact(symbol, at) FROM ticks"); twice != "0" {
		t.Fatalf("%s ticks written twice", twice)
	}
}

// A move of the time that fails part way leaves the clock running from where it came to.
func TestTheClockRunsAfterAFailedMove(t *testing.T) {
	tok := fresh(t)
	must(t, 200, controls.URL, "PUT", "/clock", "", map[string]any{"running": true})
	flaky.breakWrites(0, 1)
	if a := send(t, controls.URL, "PUT", "/time", "", map[string]any{"now": "2027-03-22T17:00:00+01:00"}); a.status != 500 {
		t.Fatalf("the failed write was not told: %d", a.status)
	}
	now := func() string { return must(t, 200, api.URL, "GET", "/market", tok, nil).str("now") }
	one := now()
	time.Sleep(2500 * time.Millisecond)
	if two := now(); one < "2027-03-22T12" || two <= one {
		t.Fatalf("the clock stands: %s, then %s", one, two)
	}
}

// An alert that was kept goes off, though reading the orders after it failed.
func TestAChangeKeptIsNotForgotten(t *testing.T) {
	tok := fresh(t)
	db := mysqlDB(t)
	to(t, "2027-03-22T10:00:00+01:00")
	if _, err := db.Exec("RENAME TABLE orders TO orders_away"); err != nil {
		t.Fatal(err)
	}
	a := send(t, api.URL, "POST", "/alerts", tok, map[string]any{"symbol": "TSLF.QX", "below": 100000})
	if _, err := db.Exec("RENAME TABLE orders_away TO orders"); err != nil {
		t.Fatal(err)
	}
	if a.status != 201 {
		t.Errorf("the alert is kept, and the answer was %d", a.status)
	}
	to(t, "2027-03-22T10:00:05+01:00")
	if w := must(t, 200, api.URL, "GET", "/alerts", tok, nil); w.get("alerts.0.went_off_at") != "2027-03-22T10:00:01+01:00" {
		t.Fatalf("%v", w.body)
	}
}

// A split whose money was changed changes the price too, though reading the alerts after it failed.
func TestASplitIsWholeWhenReadingAfterItFails(t *testing.T) {
	tok := fresh(t)
	db := mysqlDB(t)
	to(t, "2027-03-22T10:00:00+01:00")
	before := price(t, tok, "QRVN.QX")
	if _, err := db.Exec("RENAME TABLE alerts TO alerts_away"); err != nil {
		t.Fatal(err)
	}
	send(t, controls.URL, "POST", "/happen", "", map[string]any{"name": "split", "symbol": "QRVN.QX", "ratio": 2})
	if _, err := db.Exec("RENAME TABLE alerts_away TO alerts"); err != nil {
		t.Fatal(err)
	}
	p := must(t, 200, api.URL, "GET", "/accounts/depot/positions", tok, nil)
	for _, x := range p.list("positions") {
		if m := x.(map[string]any); m["symbol"] == "QRVN.QX" && (m["shares"] != 24.0 || cents(m["price"].(float64)) > before*6/10) {
			t.Fatalf("%v shares at %v, before the split 12 at %d", m["shares"], m["price"], before)
		}
	}
}

// A stream that comes back while the prices it missed can't be read ends, so that none are skipped.
func TestAStreamThatCannotCatchUpEnds(t *testing.T) {
	tok := fresh(t)
	to(t, "2027-03-22T10:00:00+01:00")
	flaky.breakWrites(0, 1<<30)
	defer flaky.breakWrites(0, 0)
	send(t, controls.URL, "PUT", "/time", "", map[string]any{"now": "2027-03-22T10:01:00+01:00"})
	follow := func(base string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, "GET", base+"/stream?symbols=TSLF.QX", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Last-Event-ID", "1805706000") // 10:00:00
		got, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer got.Body.Close()
		text, err := io.ReadAll(got.Body)
		if err != nil {
			return string(text) + "(still open)"
		}
		return string(text)
	}
	if seen := follow(api.URL); strings.Contains(seen, "prices\n") || strings.Contains(seen, "(still open)") {
		t.Errorf("the stream went on without the minute: %s", seen)
	}
	// So too in an app started again, whose prices ClickHouse still lacks.
	again, err := app.Open(context.Background(), settings())
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	other := httptest.NewServer(app.API(again, []string{"null"}))
	defer other.Close()
	if seen := follow(other.URL); strings.Contains(seen, "prices\n") || strings.Contains(seen, "(still open)") {
		t.Errorf("after a restart the stream went on without the minute: %s", seen)
	}
	flaky.breakWrites(0, 0)
	if seen := follow(api.URL); strings.Count(seen, "event: prices\n") != 60 {
		t.Errorf("then: %d seconds", strings.Count(seen, "event: prices\n"))
	}
}

// Moving the time back, or too far, is refused with the code the rules give.
func TestATimeOutOfRange(t *testing.T) {
	fresh(t)
	for _, now := range []string{"2027-03-22T08:00:00+01:00", "2029-03-22T09:00:00+01:00"} {
		if a := send(t, controls.URL, "PUT", "/time", "", map[string]any{"now": now}); a.status != 422 || a.str("error.code") != "bad_range" {
			t.Errorf("%s: %d %v", now, a.status, a.body)
		}
	}
}
