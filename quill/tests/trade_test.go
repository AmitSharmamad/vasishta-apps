package tests

import (
	"testing"
)

func TestSignIn(t *testing.T) {
	fresh(t)
	if a := send(t, api.URL, "GET", "/stocks", "", nil); a.status != 401 || a.str("error.code") != "not_signed_in" {
		t.Fatalf("no token: %d %v", a.status, a.body)
	}
	if a := send(t, api.URL, "GET", "/stocks", "nonsense", nil); a.status != 401 {
		t.Fatalf("a made-up token: %d", a.status)
	}
	if a := send(t, api.URL, "POST", "/oauth/token", "grant_type=client_credentials&client_id=quill-test-client&client_secret=wrong", nil); a.status != 401 && a.status != 400 {
		t.Fatalf("a wrong secret: %d", a.status)
	}
	read := token(t, "quill-read-client", "quill-read-secret", "read")
	must(t, 200, api.URL, "GET", "/accounts/depot", read, nil)
	a := must(t, 403, api.URL, "POST", "/accounts/paper/orders", read, map[string]any{"side": "buy", "type": "market", "symbol": "QRVN.QX", "shares": 1, "client_order_id": "x"})
	if a.str("error.code") != "not_allowed" {
		t.Fatalf("a read token trading: %v", a.body)
	}
	// The read client may not ask for trade at all.
	for _, form := range []string{"grant_type=client_credentials&client_id=quill-read-client&client_secret=quill-read-secret&scope=read+trade"} {
		got := sendForm(t, form)
		if got != 403 {
			t.Fatalf("read client asking for trade: %d", got)
		}
	}
}

func TestMarketBuyFillsAtTheNextPrice(t *testing.T) {
	tok := fresh(t)
	to(t, "2027-03-22T10:00:00+01:00")
	before := must(t, 200, api.URL, "GET", "/accounts/depot", tok, nil)
	placed := must(t, 201, api.URL, "POST", "/accounts/depot/orders", tok, map[string]any{
		"side": "buy", "type": "market", "symbol": "TSLF.QX", "shares": 10, "client_order_id": "first-buy"})
	if placed.str("status") != "open" || placed.num("held") <= 0 {
		t.Fatalf("placed: %v", placed.body)
	}
	to(t, "2027-03-22T10:00:01+01:00")
	p := price(t, tok, "TSLF.QX")
	list := must(t, 200, api.URL, "GET", "/accounts/depot/orders?status=filled", tok, nil)
	o := list.get("orders.0").(map[string]any)
	if o["client_order_id"] != "first-buy" || cents(o["price"].(float64)) != p {
		t.Fatalf("filled %v, the price at that second is %d", o, p)
	}
	cost := 10*p + fee(10*p)
	after := must(t, 200, api.URL, "GET", "/accounts/depot", tok, nil)
	if cents(after.num("cash")) != cents(before.num("cash"))-cost {
		t.Fatalf("cash %v → %v, cost %d", before.num("cash"), after.num("cash"), cost)
	}
	act := must(t, 200, api.URL, "GET", "/accounts/depot/activity", tok, nil)
	first := act.get("activity.0").(map[string]any)
	if first["kind"] != "buy" || cents(first["cash_after"].(float64)) != cents(after.num("cash")) || first["order_id"] != o["id"] {
		t.Fatalf("activity: %v", first)
	}
	pos := must(t, 200, api.URL, "GET", "/accounts/depot/positions", tok, nil)
	found := false
	for _, x := range pos.list("positions") {
		m := x.(map[string]any)
		if m["symbol"] == "TSLF.QX" {
			found = m["shares"].(float64) == 10 && cents(m["cost"].(float64)) == cost
		}
	}
	if !found {
		t.Fatalf("positions: %v", pos.body)
	}
	// What changed: the account, a new position, a new order, a new activity.
	kinds := map[string]string{}
	for _, c := range changes(t) {
		m := c.(map[string]any)
		kinds[m["kind"].(string)+" "+m["id"].(string)] = m["change"].(string)
	}
	if kinds["account depot"] != "changed" || kinds["position depot/TSLF.QX"] != "added" || len(kinds) != 4 {
		t.Fatalf("changes: %v", kinds)
	}
}

func TestLimitAndStopOrdersFromTheData(t *testing.T) {
	tok := fresh(t)
	to(t, "2027-03-22T10:00:00+01:00")
	// The limit buy of 10 TSLF at 27.50 and the stop sell of 40 HVWP at 16.80.
	happen(t, map[string]any{"name": "price", "symbol": "TSLF.QX", "price": 27.41})
	happen(t, map[string]any{"name": "price", "symbol": "HVWP.QX", "price": 16.79})
	to(t, "2027-03-22T10:00:01+01:00")
	filled := must(t, 200, api.URL, "GET", "/accounts/depot/orders?status=filled", tok, nil).list("orders")
	if len(filled) != 2 {
		t.Fatalf("filled: %v", filled)
	}
	got := map[string]int64{}
	for _, o := range filled {
		m := o.(map[string]any)
		got[m["symbol"].(string)] = cents(m["price"].(float64))
	}
	if got["TSLF.QX"] != 2741 || got["HVWP.QX"] != 1679 {
		t.Fatalf("fill prices %v", got)
	}
	pos := must(t, 200, api.URL, "GET", "/accounts/depot/positions", tok, nil)
	for _, x := range pos.list("positions") {
		if x.(map[string]any)["symbol"] == "HVWP.QX" {
			t.Fatal("HVWP is still held after its stop sold all 40")
		}
	}
}

func TestNotEnoughKeepsNothing(t *testing.T) {
	tok := fresh(t)
	to(t, "2027-03-22T10:00:00+01:00")
	a := must(t, 422, api.URL, "POST", "/accounts/depot/orders", tok, map[string]any{
		"side": "buy", "type": "limit", "symbol": "VXLC.QX", "shares": 100, "limit": 200, "client_order_id": "too-much"})
	if a.str("error.code") != "not_enough" {
		t.Fatal(a.body)
	}
	// 40 HVWP are held by the stop order, so none are free.
	must(t, 422, api.URL, "POST", "/accounts/depot/orders", tok, map[string]any{
		"side": "sell", "type": "market", "symbol": "HVWP.QX", "shares": 1, "client_order_id": "held"})
	if c := changes(t); len(c) != 0 {
		t.Fatalf("a refused order changed %v", c)
	}
}

func TestSameClientOrderID(t *testing.T) {
	tok := fresh(t)
	body := map[string]any{"side": "buy", "type": "limit", "symbol": "QRVN.QX", "shares": 1, "limit": 50, "client_order_id": "again"}
	one := must(t, 201, api.URL, "POST", "/accounts/paper/orders", tok, body)
	two := must(t, 200, api.URL, "POST", "/accounts/paper/orders", tok, body)
	if one.str("id") != two.str("id") {
		t.Fatalf("%v then %v", one.body, two.body)
	}
	body["shares"] = 2
	if a := must(t, 409, api.URL, "POST", "/accounts/paper/orders", tok, body); a.str("error.code") != "reused_id" {
		t.Fatal(a.body)
	}
	// The same id on the other account is another order.
	body["shares"] = 1
	must(t, 201, api.URL, "POST", "/accounts/depot/orders", tok, body)
	must(t, 204, api.URL, "DELETE", "/orders/"+one.str("id"), tok, nil)
	if a := must(t, 409, api.URL, "DELETE", "/orders/"+one.str("id"), tok, nil); a.str("error.code") != "not_open" {
		t.Fatal(a.body)
	}
	must(t, 404, api.URL, "DELETE", "/orders/or_999999", tok, nil)
	must(t, 404, api.URL, "DELETE", "/orders/bogus", tok, nil)
}

func TestMarketBuyRefusedWhenThePriceRunsAway(t *testing.T) {
	tok := fresh(t)
	to(t, "2027-03-22T10:00:00+01:00")
	open := must(t, 200, api.URL, "GET", "/stocks", tok, nil).get("stocks.8").(map[string]any)
	if open["symbol"] != "PMBT.QX" {
		t.Fatal(open)
	}
	day := cents(open["open"].(float64))
	low := float64(day)*0.93/100 + 0.001
	happen(t, map[string]any{"name": "price", "symbol": "PMBT.QX", "price": float64(int64(low*100)) / 100})
	to(t, "2027-03-22T10:00:01+01:00")
	must(t, 201, api.URL, "POST", "/accounts/paper/orders", tok, map[string]any{
		"side": "buy", "type": "market", "symbol": "PMBT.QX", "shares": 100, "client_order_id": "chase"})
	high := float64(day) * 1.07 / 100
	happen(t, map[string]any{"name": "price", "symbol": "PMBT.QX", "price": float64(int64(high*100)) / 100})
	to(t, "2027-03-22T10:00:02+01:00")
	o := must(t, 200, api.URL, "GET", "/accounts/paper/orders", tok, nil).get("orders.0").(map[string]any)
	if o["status"] != "refused" || o["reason"] == nil {
		t.Fatalf("%v", o)
	}
	paper := must(t, 200, api.URL, "GET", "/accounts/paper", tok, nil)
	if paper.num("cash") != 10000 || paper.num("held") != 0 {
		t.Fatal(paper.body)
	}
}

func TestDayOrdersExpireAndTheCalendar(t *testing.T) {
	tok := fresh(t)
	must(t, 201, api.URL, "POST", "/accounts/paper/orders", tok, map[string]any{
		"side": "buy", "type": "limit", "symbol": "GLDW.QX", "shares": 1, "limit": 1, "client_order_id": "cheap"})
	to(t, "2027-03-22T17:29:58+01:00")
	if o := must(t, 200, api.URL, "GET", "/accounts/paper/orders", tok, nil).get("orders.0").(map[string]any); o["status"] != "open" {
		t.Fatal(o)
	}
	to(t, "2027-03-22T17:29:59+01:00")
	o := must(t, 200, api.URL, "GET", "/accounts/paper/orders", tok, nil).get("orders.0").(map[string]any)
	if o["status"] != "expired" || o["done_at"] != "2027-03-22T17:29:59+01:00" {
		t.Fatal(o)
	}
	// 26 March 2027 is Good Friday, 29 March Easter Monday.
	to(t, "2027-03-26T12:00:00+01:00")
	m := must(t, 200, api.URL, "GET", "/market", tok, nil)
	if m.get("open") != false || m.get("trading_day") != false || m.str("next_open") != "2027-03-30T09:00:00+02:00" {
		t.Fatal(m.body)
	}
	before := price(t, tok, "QRVN.QX")
	to(t, "2027-03-29T16:00:00+02:00")
	if price(t, tok, "QRVN.QX") != before {
		t.Fatal("a price moved while the market was closed")
	}
	// An order placed while closed is for the next trading day.
	placed := must(t, 201, api.URL, "POST", "/accounts/paper/orders", tok, map[string]any{
		"side": "buy", "type": "limit", "symbol": "GLDW.QX", "shares": 1, "limit": 1, "client_order_id": "weekend"})
	if placed.str("expires_at") != "2027-03-30T17:29:59+02:00" {
		t.Fatal(placed.body)
	}
}

func TestPaperResetLeavesTheDepot(t *testing.T) {
	tok := fresh(t)
	to(t, "2027-03-22T10:00:00+01:00")
	must(t, 201, api.URL, "POST", "/accounts/paper/orders", tok, map[string]any{
		"side": "buy", "type": "market", "symbol": "DRLS.QX", "shares": 20, "client_order_id": "p1"})
	to(t, "2027-03-22T10:00:01+01:00")
	depot := must(t, 200, api.URL, "GET", "/accounts/depot", tok, nil)
	a := must(t, 200, api.URL, "POST", "/accounts/paper/reset", tok, map[string]any{"cash": 2500})
	if a.num("cash") != 2500 || a.num("held") != 0 || a.num("total") != 2500 || a.num("shares_value") != 0 || a.str("now") != "2027-03-22T10:00:01+01:00" {
		t.Fatal(a.body)
	}
	if p := must(t, 200, api.URL, "GET", "/accounts/paper/positions", tok, nil).list("positions"); len(p) != 0 {
		t.Fatal(p)
	}
	act := must(t, 200, api.URL, "GET", "/accounts/paper/activity", tok, nil).list("activity")
	if len(act) != 1 || act[0].(map[string]any)["kind"] != "start" {
		t.Fatal(act)
	}
	if after := must(t, 200, api.URL, "GET", "/accounts/depot", tok, nil); after.num("cash") != depot.num("cash") {
		t.Fatal("the depot moved")
	}
	must(t, 400, api.URL, "POST", "/accounts/paper/reset", tok, map[string]any{"cash": 50})
	must(t, 400, api.URL, "POST", "/accounts/paper/reset", tok, map[string]any{"cash": "1.234"})
}

func TestSplitAndDividend(t *testing.T) {
	tok := fresh(t)
	to(t, "2027-03-22T10:00:00+01:00")
	before := price(t, tok, "DRLS.QX")
	happen(t, map[string]any{"name": "split", "symbol": "DRLS.QX", "ratio": 5})
	to(t, "2027-03-22T10:00:01+01:00")
	after := price(t, tok, "DRLS.QX")
	if after*5 < before*95/100 || after*5 > before*105/100 {
		t.Fatalf("price %d after a 5 to 1 split of %d", after, before)
	}
	for _, x := range must(t, 200, api.URL, "GET", "/accounts/depot/positions", tok, nil).list("positions") {
		m := x.(map[string]any)
		if m["symbol"] == "DRLS.QX" && (m["shares"].(float64) != 125 || m["cost"].(float64) != 1072.50) {
			t.Fatal(m)
		}
	}
	// HRWI pays 85 cents on 24 March to what is held at the close of the 23rd.
	must(t, 201, api.URL, "POST", "/accounts/depot/orders", tok, map[string]any{
		"side": "buy", "type": "market", "symbol": "HRWI.QX", "shares": 3, "client_order_id": "for-dividend"})
	to(t, "2027-03-23T12:00:00+01:00")
	cash := must(t, 200, api.URL, "GET", "/accounts/depot", tok, nil).num("cash")
	to(t, "2027-03-24T09:00:00+01:00")
	got := must(t, 200, api.URL, "GET", "/accounts/depot", tok, nil).num("cash")
	if cents(got)-cents(cash) != 255 {
		t.Fatalf("cash %v → %v", cash, got)
	}
	act := must(t, 200, api.URL, "GET", "/accounts/depot/activity", tok, nil).get("activity.0").(map[string]any)
	if act["kind"] != "dividend" || act["at"] != "2027-03-24T09:00:00+01:00" {
		t.Fatal(act)
	}
}

func TestHalt(t *testing.T) {
	tok := fresh(t)
	to(t, "2027-03-22T10:00:00+01:00")
	happen(t, map[string]any{"name": "halt", "symbol": "CVTS.QX", "minutes": 10})
	frozen := price(t, tok, "CVTS.QX")
	to(t, "2027-03-22T10:05:00+01:00")
	all := must(t, 200, api.URL, "GET", "/stocks", tok, nil)
	s := all.get("stocks.4").(map[string]any)
	if s["symbol"] != "CVTS.QX" || s["halted_until"] != "2027-03-22T10:10:01+01:00" || cents(s["price"].(float64)) != frozen {
		t.Fatal(s)
	}
	to(t, "2027-03-22T10:10:01+01:00")
	if s := must(t, 200, api.URL, "GET", "/stocks", tok, nil).get("stocks.4").(map[string]any); s["halted_until"] != nil {
		t.Fatal(s)
	}
	// A pushed price beyond the 8% band is the next price, and halts the stock there.
	open := cents(must(t, 200, api.URL, "GET", "/stocks", tok, nil).num("stocks.0.open"))
	pushed := open * 12 / 10
	happen(t, map[string]any{"name": "price", "symbol": "QRVN.QX", "price": float64(pushed) / 100})
	to(t, "2027-03-22T10:10:02+01:00")
	q := must(t, 200, api.URL, "GET", "/stocks", tok, nil).get("stocks.0").(map[string]any)
	if q["halted_until"] != "2027-03-22T10:15:02+01:00" || cents(q["price"].(float64)) != pushed {
		t.Fatalf("open %d, pushed %d: %v", open, pushed, q)
	}
}

func TestAlerts(t *testing.T) {
	tok := fresh(t)
	to(t, "2027-03-22T10:00:00+01:00")
	a := must(t, 201, api.URL, "POST", "/alerts", tok, map[string]any{"symbol": "GLDW.QX", "above": 70})
	must(t, 400, api.URL, "POST", "/alerts", tok, map[string]any{"symbol": "GLDW.QX", "above": 70, "below": 1})
	must(t, 404, api.URL, "POST", "/alerts", tok, map[string]any{"symbol": "NONE.QX", "above": 70})
	happen(t, map[string]any{"name": "price", "symbol": "GLDW.QX", "price": 62})
	to(t, "2027-03-22T10:00:01+01:00")
	if l := must(t, 200, api.URL, "GET", "/alerts", tok, nil).get("alerts.0").(map[string]any); l["went_off_at"] != nil {
		t.Fatal(l)
	}
	open := cents(must(t, 200, api.URL, "GET", "/stocks", tok, nil).num("stocks.11.open"))
	_ = open
	must(t, 201, api.URL, "POST", "/alerts", tok, map[string]any{"symbol": "GLDW.QX", "below": 61.5})
	happen(t, map[string]any{"name": "price", "symbol": "GLDW.QX", "price": 61})
	to(t, "2027-03-22T10:00:02+01:00")
	l := must(t, 200, api.URL, "GET", "/alerts", tok, nil)
	if l.get("alerts.0.went_off_at") != "2027-03-22T10:00:02+01:00" || l.num("alerts.0.price") != 61 || l.get("alerts.1.went_off_at") != nil {
		t.Fatal(l.body)
	}
	must(t, 204, api.URL, "DELETE", "/alerts/"+a.str("id"), tok, nil)
	must(t, 404, api.URL, "DELETE", "/alerts/"+a.str("id"), tok, nil)
}

func TestNoScopeIsAllTheClientMayHave(t *testing.T) {
	fresh(t)
	all := token(t, "quill-test-client", "quill-test-secret", "")
	must(t, 201, api.URL, "POST", "/accounts/paper/orders", all, map[string]any{"side": "buy", "type": "limit", "symbol": "PMBT.QX", "shares": 1, "limit": 1, "client_order_id": "no-scope"})
	read := token(t, "quill-read-client", "quill-read-secret", "")
	must(t, 403, api.URL, "POST", "/accounts/paper/orders", read, map[string]any{"side": "buy", "type": "limit", "symbol": "PMBT.QX", "shares": 1, "limit": 1, "client_order_id": "no-scope"})
}

func TestALimitBuyFillsAtItsLimitAfterASplit(t *testing.T) {
	tok := fresh(t)
	to(t, "2027-03-22T10:00:00+01:00")
	o := must(t, 201, api.URL, "POST", "/accounts/paper/orders", tok, map[string]any{
		"side": "buy", "type": "limit", "symbol": "TSLF.QX", "shares": 10, "limit": 27.51, "client_order_id": "before-split", "until": "cancelled"})
	happen(t, map[string]any{"name": "split", "symbol": "TSLF.QX", "ratio": 2})
	to(t, "2027-03-22T10:00:01+01:00")
	got := must(t, 200, api.URL, "GET", "/accounts/paper/orders", tok, nil).get("orders.0").(map[string]any)
	if got["id"] != o.str("id") || got["shares"] != 20.0 || got["limit"] != 13.75 {
		t.Fatalf("after the split: %v", got)
	}
	happen(t, map[string]any{"name": "price", "symbol": "TSLF.QX", "price": 13.75})
	to(t, "2027-03-22T10:00:02+01:00")
	got = must(t, 200, api.URL, "GET", "/accounts/paper/orders", tok, nil).get("orders.0").(map[string]any)
	if got["status"] != "filled" || got["price"] != 13.75 {
		t.Fatalf("at its limit: %v", got)
	}
}

func TestIdsCountFromOneAfterAReset(t *testing.T) {
	tok := fresh(t)
	for i := range 3 {
		must(t, 201, api.URL, "POST", "/accounts/paper/orders", tok, map[string]any{"side": "buy", "type": "limit", "symbol": "PMBT.QX", "shares": 1, "limit": 1, "client_order_id": string(rune('a' + i))})
	}
	must(t, 201, api.URL, "POST", "/alerts", tok, map[string]any{"symbol": "GLDW.QX", "above": 70})
	tok = fresh(t)
	o := must(t, 201, api.URL, "POST", "/accounts/paper/orders", tok, map[string]any{"side": "buy", "type": "limit", "symbol": "PMBT.QX", "shares": 1, "limit": 1, "client_order_id": "first"})
	a := must(t, 201, api.URL, "POST", "/alerts", tok, map[string]any{"symbol": "GLDW.QX", "above": 70})
	// The data holds two orders, so the first new one is or_3.
	if o.str("id") != "or_3" || a.str("id") != "al_1" {
		t.Fatal(o.str("id"), a.str("id"))
	}
}
