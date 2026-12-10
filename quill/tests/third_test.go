package tests

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"quill/src/app"
)

func mysqlDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("mysql", setting("QUILL_MYSQL", "quill:quill-test-owner@tcp(127.0.0.1:4514)/quill"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// An order that can never be filled is refused, and the clock goes on.
func TestAnOrderThatCannotFillIsRefused(t *testing.T) {
	tok := fresh(t)
	db := mysqlDB(t)
	to(t, "2027-03-22T10:00:00+01:00")
	if _, err := db.Exec(`INSERT INTO orders (account, client_order_id, side, type, symbol, shares, until, status, held, placed_at, asked)
		VALUES ('paper', 'nothing-to-sell', 'sell', 'market', 'PLMK.QX', 5, 'day', 'open', 0, 1805702400, '')`); err != nil {
		t.Fatal(err)
	}
	// A write reads the open orders again, so the world sees it.
	must(t, 201, api.URL, "POST", "/alerts", tok, map[string]any{"symbol": "PLMK.QX", "above": 9999})
	to(t, "2027-03-22T10:00:05+01:00")
	o := must(t, 200, api.URL, "GET", "/accounts/paper/orders?status=refused", tok, nil).list("orders")
	if len(o) != 1 || o[0].(map[string]any)["done_at"] != "2027-03-22T10:00:01+01:00" || o[0].(map[string]any)["reason"] == nil {
		t.Fatalf("refused: %v", o)
	}
	must(t, 201, api.URL, "POST", "/accounts/depot/orders", tok, map[string]any{"side": "buy", "type": "market", "symbol": "TSLF.QX", "shares": 1, "client_order_id": "after"})
}

// The starting data's orders hold as the API holds, and can be sent again.
func TestDataOrdersHoldAsTheAPI(t *testing.T) {
	var d map[string]any
	reset := func(change func(o map[string]any)) answer {
		json.Unmarshal(data, &d)
		change(d["orders"].([]any)[0].(map[string]any))
		return send(t, controls.URL, "POST", "/reset", "", d)
	}
	if a := reset(func(o map[string]any) { o["side"], o["type"], o["symbol"], o["shares"] = "sell", "limit", "TSLF.QX", 1 }); a.status != 400 {
		t.Fatalf("a sell of shares not held: %d", a.status)
	}
	if a := reset(func(o map[string]any) {
		o["account"], o["symbol"], o["side"], o["type"], o["shares"] = "depot", "HVWP.QX", "sell", "limit", 1
	}); a.status != 400 {
		t.Fatalf("selling shares a stop already sells: %d", a.status)
	}
	if a := reset(func(o map[string]any) { o["shares"] = 100_000 }); a.status != 400 {
		t.Fatalf("a buy above the cash: %d", a.status)
	}
	if a := reset(func(o map[string]any) { o["type"] = "market"; delete(o, "limit") }); a.status != 200 {
		t.Fatalf("a market buy: %d %v", a.status, a.body)
	}
	tok := token(t, "quill-test-client", "quill-test-secret", "read trade")
	must(t, 200, controls.URL, "PUT", "/clock", "", map[string]any{"running": false})
	var tslf float64
	for _, s := range d["stocks"].([]any) {
		if s.(map[string]any)["symbol"] == "TSLF.QX" {
			tslf = s.(map[string]any)["price"].(float64)
		}
	}
	each := int64(math.Ceil(float64(cents(tslf)) * 1.1))
	o := must(t, 200, api.URL, "GET", "/accounts/depot/orders?status=open", tok, nil).list("orders")
	var market map[string]any
	for _, x := range o {
		if x.(map[string]any)["type"] == "market" {
			market = x.(map[string]any)
		}
	}
	if market == nil || cents(market["held"].(float64)) != 10*each+fee(10*each) {
		t.Fatalf("held %v, want %d", market, 10*each+fee(10*each))
	}
	// The data's limit order, sent again the same, is given back.
	fresh(t)
	again := must(t, 200, api.URL, "POST", "/accounts/depot/orders", tok, map[string]any{"side": "buy", "type": "limit", "symbol": "TSLF.QX",
		"shares": 10, "limit": 27.5, "until": "cancelled", "client_order_id": "maya-2027-03-15-tslf"})
	if again.str("id") != "or_1" {
		t.Fatalf("given back: %v", again.body)
	}
}

// A split that fails leaves nothing behind, and done again it splits once.
func TestAFailedSplitLeavesNothing(t *testing.T) {
	tok := fresh(t)
	db := mysqlDB(t)
	to(t, "2027-03-22T10:00:00+01:00")
	before := price(t, tok, "QRVN.QX")
	if _, err := db.Exec("RENAME TABLE activity TO activity_away"); err != nil {
		t.Fatal(err)
	}
	failed := send(t, controls.URL, "POST", "/happen", "", map[string]any{"name": "split", "symbol": "QRVN.QX", "ratio": 2})
	if _, err := db.Exec("RENAME TABLE activity_away TO activity"); err != nil {
		t.Fatal(err)
	}
	if failed.status != 500 {
		t.Fatalf("the failed split: %d %v", failed.status, failed.body)
	}
	to(t, "2027-03-22T10:00:01+01:00")
	shares := func() float64 {
		for _, x := range must(t, 200, api.URL, "GET", "/accounts/depot/positions", tok, nil).list("positions") {
			if m := x.(map[string]any); m["symbol"] == "QRVN.QX" {
				return m["shares"].(float64)
			}
		}
		return 0
	}
	if r := float64(price(t, tok, "QRVN.QX")) / float64(before); r < 0.9 || shares() != 12 {
		t.Fatalf("a failed split happened: price ×%.2f, %v shares", r, shares())
	}
	// Tried again, it is done once.
	happen(t, map[string]any{"name": "split", "symbol": "QRVN.QX", "ratio": 2})
	to(t, "2027-03-22T10:00:02+01:00")
	if r := float64(price(t, tok, "QRVN.QX")) / float64(before); r < 0.45 || r > 0.55 || shares() != 24 {
		t.Fatalf("split: price ×%.2f, %v shares", r, shares())
	}
}

// When ClickHouse holds seconds after the time kept (the app stopped mid-jump), a restart writes none twice.
func TestARestartBehindClickHouseWritesNothingTwice(t *testing.T) {
	fresh(t)
	db := mysqlDB(t)
	to(t, "2027-03-22T11:00:00+01:00")
	if _, err := db.Exec("UPDATE meta SET v = '1805706000' WHERE k = 'now'"); err != nil { // 10:00
		t.Fatal(err)
	}
	again, err := app.Open(context.Background(), settings())
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	ctl := httptest.NewServer(app.Controls(again))
	defer ctl.Close()
	must(t, 200, ctl.URL, "PUT", "/time", "", map[string]any{"now": "2027-03-22T11:30:00+01:00"})
	if twice := clickhouse(t, "SELECT count() - uniqExact(symbol, at) FROM ticks"); twice != "0" {
		t.Fatalf("%s ticks written twice", twice)
	}
	fresh(t)
}

// A body with more after its JSON object is refused.
func TestTrailingBody(t *testing.T) {
	tok := fresh(t)
	req, _ := http.NewRequest("POST", api.URL+"/alerts", strings.NewReader(`{"symbol":"TSLF.QX","above":99} {"symbol":"TSLF.QX","above":1}`))
	req.Header.Set("Authorization", "Bearer "+tok)
	got, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	got.Body.Close()
	if got.StatusCode != 400 {
		t.Fatalf("%d", got.StatusCode)
	}
	if n := len(must(t, 200, api.URL, "GET", "/alerts", tok, nil).list("alerts")); n != 0 {
		t.Fatalf("%d alerts", n)
	}
}

// A day order whose day ended before the start is refused in the data.
func TestStaleDayOrderInData(t *testing.T) {
	var d map[string]any
	json.Unmarshal(data, &d)
	d["orders"].([]any)[0].(map[string]any)["until"] = "day"
	if a := send(t, controls.URL, "POST", "/reset", "", d); a.status != 400 {
		t.Fatalf("%d %v", a.status, a.body)
	}
	fresh(t)
}

// Deleting a webhook gives up what was waiting for it.
func TestDeletedWebhookGivesUp(t *testing.T) {
	tok := fresh(t)
	down := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) { rw.WriteHeader(500) }))
	defer down.Close()
	id := must(t, 201, api.URL, "POST", "/webhooks", tok, map[string]any{"url": down.URL}).str("id")
	to(t, "2027-03-22T10:00:00+01:00")
	must(t, 201, api.URL, "POST", "/alerts", tok, map[string]any{"symbol": "TSLF.QX", "below": 100000})
	to(t, "2027-03-22T10:00:01+01:00")
	deliveries(t, 5*time.Second, func(d []any) bool { return len(d) == 1 && d[0].(map[string]any)["tries"].(float64) == 1 })
	must(t, 204, api.URL, "DELETE", "/webhooks/"+id, tok, nil)
	d := deliveries(t, 0, func(d []any) bool { return true })
	if d[0].(map[string]any)["state"] != "given_up" {
		t.Fatalf("%v", d)
	}
}

// A happening done at the very second the app stopped is walked again after a restart.
func TestARestartRightAfterAHappening(t *testing.T) {
	fresh(t)
	to(t, "2027-03-22T11:00:00+01:00")
	happen(t, map[string]any{"name": "price", "symbol": "FNWM.QX", "price": 12.5})
	again, err := app.Open(context.Background(), settings())
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	other, ctl := httptest.NewServer(app.API(again, []string{"null"})), httptest.NewServer(app.Controls(again))
	defer other.Close()
	defer ctl.Close()
	must(t, 200, ctl.URL, "PUT", "/time", "", map[string]any{"now": "2027-03-22T11:00:01+01:00"})
	tok := token(t, "quill-test-client", "quill-test-secret", "read")
	for _, s := range must(t, 200, other.URL, "GET", "/stocks", tok, nil).list("stocks") {
		if m := s.(map[string]any); m["symbol"] == "FNWM.QX" && cents(m["price"].(float64)) != 1250 {
			t.Fatalf("FNWM after the restart: %v, pushed to 12.50", m["price"])
		}
	}
	fresh(t)
}

// Shares bought before a split the same day count as split.
func TestChangeTodayAcrossASplit(t *testing.T) {
	tok := fresh(t)
	to(t, "2027-03-22T10:00:00+01:00")
	must(t, 201, api.URL, "POST", "/accounts/paper/orders", tok, map[string]any{"side": "buy", "type": "market", "symbol": "TSLF.QX", "shares": 10, "client_order_id": "before-split"})
	to(t, "2027-03-22T10:00:05+01:00")
	paid := cents(must(t, 200, api.URL, "GET", "/accounts/paper/orders?status=filled", tok, nil).get("orders.0").(map[string]any)["price"].(float64))
	happen(t, map[string]any{"name": "split", "symbol": "TSLF.QX", "ratio": 2})
	to(t, "2027-03-22T10:30:00+01:00")
	now := price(t, tok, "TSLF.QX")
	m := must(t, 200, api.URL, "GET", "/accounts/paper/positions", tok, nil).get("positions.0").(map[string]any)
	if m["shares"].(float64) != 20 || cents(m["change_today"].(float64)) != 20*now-10*paid {
		t.Fatalf("position %v, want change 20 × %d − 10 × %d", m, now, paid)
	}
}

// A split right after a push divides the pushed price too.
func TestSplitAfterAPush(t *testing.T) {
	tok := fresh(t)
	to(t, "2027-03-22T10:00:00+01:00")
	happen(t, map[string]any{"name": "price", "symbol": "TSLF.QX", "price": 30})
	happen(t, map[string]any{"name": "split", "symbol": "TSLF.QX", "ratio": 2})
	to(t, "2027-03-22T10:00:01+01:00")
	if p := price(t, tok, "TSLF.QX"); p != 1500 {
		t.Fatalf("price %d, want 1500", p)
	}
}

// A halt that runs to the close goes on at the next opening, and the stream says so.
func TestAHaltToTheCloseResumes(t *testing.T) {
	tok := fresh(t)
	to(t, "2027-03-22T17:25:00+01:00")
	happen(t, map[string]any{"name": "halt", "symbol": "TSLF.QX", "minutes": 60})
	to(t, "2027-03-22T18:00:00+01:00")
	req, _ := http.NewRequest("GET", api.URL+"/stream?symbols=TSLF.QX", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	got, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer got.Body.Close()
	go func() {
		time.Sleep(300 * time.Millisecond)
		to(t, "2027-03-23T09:00:00+01:00")
	}()
	lines := make(chan string, 64)
	go func() {
		b := make([]byte, 1<<16)
		for {
			n, err := got.Body.Read(b)
			lines <- string(b[:n])
			if err != nil {
				return
			}
		}
	}()
	seen := ""
	for until := time.After(10 * time.Second); !strings.Contains(seen, `"resumed"`); {
		select {
		case l := <-lines:
			seen += l
		case <-until:
			t.Fatalf("no resumed: %s", seen)
		}
	}
	if !strings.Contains(seen, `"symbol":"TSLF.QX"`) {
		t.Fatal(seen)
	}
}

// A reset whose data drops a client leaves its tokens no good; one that makes it read-only, read-only.
func TestTokensFollowTheClients(t *testing.T) {
	tok := fresh(t)
	var d map[string]any
	json.Unmarshal(data, &d)
	d["clients"] = []any{map[string]any{"id": "quill-test-client", "secret": "quill-test-secret", "scopes": []any{"read"}}}
	must(t, 200, controls.URL, "POST", "/reset", "", d)
	if a := send(t, api.URL, "POST", "/alerts", tok, map[string]any{"symbol": "TSLF.QX", "above": 99}); a.status != 403 {
		t.Fatalf("a trade token of a read-only client: %d", a.status)
	}
	d["clients"] = []any{map[string]any{"id": "other", "secret": "s", "scopes": []any{"read"}}}
	must(t, 200, controls.URL, "POST", "/reset", "", d)
	if a := send(t, api.URL, "GET", "/stocks", tok, nil); a.status != 401 {
		t.Fatalf("a token of a client gone: %d", a.status)
	}
	fresh(t)
	must(t, 200, api.URL, "GET", "/stocks", tok, nil)
}

// Data dividends come after the start, and clients are as the rules want.
func TestDataDividendsAndClients(t *testing.T) {
	for name, change := range map[string]func(d map[string]any){
		"dividend on the start day": func(d map[string]any) { d["dividends"].([]any)[0].(map[string]any)["on"] = "2027-03-22" },
		"client with trade only":    func(d map[string]any) { d["clients"].([]any)[0].(map[string]any)["scopes"] = []any{"trade"} },
		"client twice":              func(d map[string]any) { d["clients"] = append(d["clients"].([]any), d["clients"].([]any)[0]) },
	} {
		var d map[string]any
		json.Unmarshal(data, &d)
		change(d)
		if a := send(t, controls.URL, "POST", "/reset", "", d); a.status != 400 {
			t.Fatalf("%s: %d", name, a.status)
		}
	}
	fresh(t)
}

// A delivery claimed by a run that stopped is sent again at once by the next.
func TestAStoppedRunsClaimsAreReleased(t *testing.T) {
	fresh(t)
	db := mysqlDB(t)
	got := make(chan bool, 4)
	hook := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) { got <- true }))
	defer hook.Close()
	if _, err := db.Exec("INSERT INTO webhooks (url, secret, made_at) VALUES (?, 'whsec_x', 0)", hook.URL); err != nil {
		t.Fatal(err)
	}
	lease := time.Now().Add(4 * time.Minute).UnixMilli()
	if _, err := db.Exec(`INSERT INTO deliveries (webhook, event, type, body, tries, state, next_try, answers)
		SELECT n, 'ev_x', 'order.filled', '{}', 0, 'waiting', ?, '' FROM webhooks`, lease); err != nil {
		t.Fatal(err)
	}
	again, err := app.Open(context.Background(), settings())
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	var next int64
	db.QueryRow("SELECT next_try FROM deliveries").Scan(&next)
	if next != 0 {
		t.Fatalf("the claim is still held: %d", next)
	}
	select {
	case <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("not sent by the running app")
	}
	fresh(t)
}

// A stream that comes back gets the notices it missed, in their place among the prices.
func TestCatchUpTellsTheNotices(t *testing.T) {
	tok := fresh(t)
	to(t, "2027-03-22T10:00:00+01:00")
	happen(t, map[string]any{"name": "halt", "symbol": "TSLF.QX", "minutes": 1})
	to(t, "2027-03-22T10:02:00+01:00")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", api.URL+"/stream?symbols=TSLF.QX,QRVN.QX", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Last-Event-ID", "1805705990") // 09:59:50
	got, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer got.Body.Close()
	_, kinds := events(t, got.Body, 120)
	seen := strings.Join(kinds, " ")
	if !strings.Contains(seen, "market") || strings.Count(seen, "market") != 2 {
		t.Fatalf("want halted and resumed: %s", seen)
	}
}

// Starting data is refused when its stocks, cash or past are not as the rules want.
func TestDataStocksCashActivity(t *testing.T) {
	for name, change := range map[string]func(d map[string]any){
		"a stock twice":  func(d map[string]any) { d["stocks"] = append(d["stocks"].([]any), d["stocks"].([]any)[0]) },
		"cash below 0":   func(d map[string]any) { d["accounts"].([]any)[1].(map[string]any)["cash"] = -1 },
		"a wild drift":   func(d map[string]any) { d["stocks"].([]any)[0].(map[string]any)["drift"] = 100 },
		"activity later": func(d map[string]any) { d["activity"].([]any)[0].(map[string]any)["at"] = "2027-03-23T10:00:00+01:00" },
		"activity of no one": func(d map[string]any) {
			d["activity"].([]any)[0].(map[string]any)["account"] = "nobody"
		},
	} {
		var d map[string]any
		json.Unmarshal(data, &d)
		change(d)
		if a := send(t, controls.URL, "POST", "/reset", "", d); a.status != 400 {
			t.Fatalf("%s: %d", name, a.status)
		}
	}
	fresh(t)
}
