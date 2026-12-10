package tests

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestTheClockRunsByItself(t *testing.T) {
	tok := fresh(t)
	to(t, "2027-03-22T10:00:00+01:00")
	must(t, 200, controls.URL, "PUT", "/clock", "", map[string]any{"running": true})
	time.Sleep(2500 * time.Millisecond)
	must(t, 200, controls.URL, "PUT", "/clock", "", map[string]any{"running": false})
	now := must(t, 200, api.URL, "GET", "/market", tok, nil).str("now")
	if now != "2027-03-22T10:00:02+01:00" && now != "2027-03-22T10:00:03+01:00" {
		t.Fatal(now)
	}
}

// Many buys at once on one account: each is placed or refused whole, and the cash adds up.
func TestManyOrdersAtOnce(t *testing.T) {
	tok := fresh(t)
	to(t, "2027-03-22T10:00:00+01:00")
	var wg sync.WaitGroup
	var mu sync.Mutex
	codes := map[int]int{}
	for i := range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a := send(t, api.URL, "POST", "/accounts/paper/orders", tok, map[string]any{
				"side": "buy", "type": "market", "symbol": "BRNB.QX", "shares": 20, "client_order_id": fmt.Sprintf("rush-%d", i)})
			mu.Lock()
			codes[a.status]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	// About €22.40 × 1.1 × 20 + fee each, so 19 fit in €10,000 and the rest are refused.
	if codes[201]+codes[422] != 40 || codes[201] < 15 || codes[201] > 21 {
		t.Fatal(codes)
	}
	to(t, "2027-03-22T10:00:01+01:00")
	paper := must(t, 200, api.URL, "GET", "/accounts/paper", tok, nil)
	p := price(t, tok, "BRNB.QX")
	want := 1000000 - int64(codes[201])*(20*p+fee(20*p))
	if cents(paper.num("cash")) != want || paper.num("held") != 0 {
		t.Fatalf("cash %v held %v, want %d", paper.num("cash"), paper.num("held"), want)
	}
}
