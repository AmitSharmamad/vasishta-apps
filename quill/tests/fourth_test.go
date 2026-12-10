package tests

import (
	"net/http"
	"strings"
	"testing"
)

func TestOpenAPIAnswersWithTheAppsTime(t *testing.T) {
	fresh(t)
	got, err := http.Get(api.URL + "/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	got.Body.Close()
	// The data starts at 2027-03-22T09:00:00+01:00.
	if d := got.Header.Get("Date"); d != "Mon, 22 Mar 2027 08:00:00 GMT" {
		t.Fatalf("Date: %s", d)
	}
}

func TestClientOrderIDIsCountedInCharacters(t *testing.T) {
	tok := fresh(t)
	body := map[string]any{"side": "buy", "type": "limit", "symbol": "PMBT.QX", "shares": 1, "limit": 5, "client_order_id": strings.Repeat("é", 64)}
	must(t, 201, api.URL, "POST", "/accounts/paper/orders", tok, body)
	body["client_order_id"] = strings.Repeat("é", 65)
	must(t, 400, api.URL, "POST", "/accounts/paper/orders", tok, body)
}

func TestClientOrderIDsAreComparedExactly(t *testing.T) {
	tok := fresh(t)
	body := map[string]any{"side": "buy", "type": "limit", "symbol": "PMBT.QX", "shares": 1, "limit": 5, "client_order_id": "Order-1"}
	one := must(t, 201, api.URL, "POST", "/accounts/paper/orders", tok, body)
	body["client_order_id"] = "order-1"
	two := must(t, 201, api.URL, "POST", "/accounts/paper/orders", tok, body)
	body["client_order_id"] = "Ordér-1"
	three := must(t, 201, api.URL, "POST", "/accounts/paper/orders", tok, body)
	if one.str("id") == two.str("id") || two.str("id") == three.str("id") {
		t.Fatalf("%s, %s, %s", one.str("id"), two.str("id"), three.str("id"))
	}
	body["client_order_id"] = "order-1"
	if again := must(t, 200, api.URL, "POST", "/accounts/paper/orders", tok, body); again.str("id") != two.str("id") {
		t.Fatalf("again: %v", again.body)
	}
}

func TestATokenIsComparedExactly(t *testing.T) {
	tok := fresh(t)
	if a := send(t, api.URL, "GET", "/market", strings.ToUpper(tok), nil); a.status != 401 {
		t.Fatalf("a token in capitals: %d", a.status)
	}
}
