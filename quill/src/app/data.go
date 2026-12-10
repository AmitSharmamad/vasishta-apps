package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Data is the starting data: the time, the seed, the stocks, the accounts and what is in them.
type Data struct {
	Start   Moment `json:"start"`
	Seed    int64  `json:"seed"`
	History struct {
		Days       int `json:"days"`
		MinuteDays int `json:"minute_days"`
	} `json:"history"`
	Stocks    []StockData    `json:"stocks"`
	Accounts  []AccountData  `json:"accounts"`
	Orders    []OrderData    `json:"orders"`
	Activity  []ActivityData `json:"activity"`
	Dividends []DividendData `json:"dividends"`
	Clients   []Client       `json:"clients"`
}

type StockData struct {
	Symbol     string  `json:"symbol"`
	Name       string  `json:"name"`
	Sector     string  `json:"sector"`
	Price      Cents   `json:"price"`
	Volatility float64 `json:"volatility"`
	Market     float64 `json:"market"`
	Drift      float64 `json:"drift"`
}

type AccountData struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Cash      Cents  `json:"cash"`
	Positions []struct {
		Symbol string `json:"symbol"`
		Shares int64  `json:"shares"`
		Cost   Cents  `json:"cost"`
	} `json:"positions"`
}

type OrderData struct {
	Account       string `json:"account"`
	ClientOrderID string `json:"client_order_id"`
	Side          string `json:"side"`
	Type          string `json:"type"`
	Symbol        string `json:"symbol"`
	Shares        int64  `json:"shares"`
	Limit         Cents  `json:"limit"`
	Until         string `json:"until"`
	PlacedAt      Moment `json:"placed_at"`
}

// asked is the order as the API would have been sent it.
func (o OrderData) asked() Asked {
	a := Asked{Side: o.Side, Type: o.Type, Symbol: o.Symbol, Shares: o.Shares, Until: o.Until, ClientOrderID: o.ClientOrderID}
	if o.Limit != 0 {
		limit := o.Limit
		a.Limit = &limit
	}
	if a.Until == "" {
		a.Until = "day"
	}
	return a
}

type ActivityData struct {
	Account   string  `json:"account"`
	At        Moment  `json:"at"`
	Kind      string  `json:"kind"`
	Symbol    *string `json:"symbol"`
	Shares    int64   `json:"shares"`
	Price     Cents   `json:"price"`
	Fee       Cents   `json:"fee"`
	CashAfter Cents   `json:"cash_after"`
}

type DividendData struct {
	Symbol string `json:"symbol"`
	Cents  int64  `json:"cents"`
	On     string `json:"on"`
}

type Client struct {
	ID     string   `json:"id"`
	Secret string   `json:"secret"`
	Scopes []string `json:"scopes"`
}

// readData reads starting data and checks what the rest relies on.
func readData(text []byte) (*Data, error) {
	var d Data
	decoder := json.NewDecoder(bytes.NewReader(text))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&d); err != nil {
		return nil, fmt.Errorf("the data can't be read: %w", err)
	}
	known := map[string]bool{}
	price := map[string]Cents{}
	for _, s := range d.Stocks {
		price[s.Symbol] = s.Price
		if !strings.HasSuffix(s.Symbol, ".QX") || known[s.Symbol] || s.Price <= 0 || s.Volatility < 0.1 || s.Volatility > 0.4 ||
			s.Market < 0 || s.Market > 1 || s.Drift < -0.5 || s.Drift > 0.5 {
			return nil, fmt.Errorf("stock %q is not as the rules want, or is there twice", s.Symbol)
		}
		known[s.Symbol] = true
	}
	ids := map[string]bool{}
	free := map[string]Cents{}
	shares := map[string]int64{}
	for _, a := range d.Accounts {
		if a.Cash < 0 {
			return nil, fmt.Errorf("account %s has less than no cash", a.ID)
		}
		ids[a.ID] = true
		free[a.ID] = a.Cash
		for _, p := range a.Positions {
			if !known[p.Symbol] || p.Shares <= 0 || p.Cost < 0 || shares[a.ID+" "+p.Symbol] > 0 {
				return nil, fmt.Errorf("account %s holds %q, or holds it twice", a.ID, p.Symbol)
			}
			shares[a.ID+" "+p.Symbol] = p.Shares
		}
	}
	if !ids["depot"] || !ids["paper"] || len(d.Accounts) != 2 {
		return nil, errors.New("the data needs the accounts depot and paper and no others")
	}
	// Orders are checked as the API checks them, so that what the data holds could have been placed.
	placed := map[string]bool{}
	for _, o := range d.Orders {
		if !known[o.Symbol] || !ids[o.Account] {
			return nil, fmt.Errorf("order %s is for an unknown stock or account", o.ClientOrderID)
		}
		asked := o.asked()
		if err := checkOrder(asked); err != nil {
			return nil, fmt.Errorf("order %s: %w", o.ClientOrderID, err)
		}
		// As the API: a buy holds what it may cost, out of the cash free; a sell, shares not sold yet.
		if o.Side == "buy" {
			free[o.Account] -= held(asked, price[o.Symbol])
			if free[o.Account] < 0 {
				return nil, fmt.Errorf("order %s holds more than %s has free", o.ClientOrderID, o.Account)
			}
		} else {
			shares[o.Account+" "+o.Symbol] -= o.Shares
			if shares[o.Account+" "+o.Symbol] < 0 {
				return nil, fmt.Errorf("order %s sells shares %s does not have free", o.ClientOrderID, o.Account)
			}
		}
		if asked.Until == "day" && closeOf(o.PlacedAt) < d.Start {
			return nil, fmt.Errorf("order %s is a day order whose day ended before the start", o.ClientOrderID)
		}
		if placed[o.Account+" "+o.ClientOrderID] {
			return nil, fmt.Errorf("order %s is in %s twice", o.ClientOrderID, o.Account)
		}
		placed[o.Account+" "+o.ClientOrderID] = true
	}
	// Activity is the past: of an account there is, of a kind there is, before the start.
	for _, a := range d.Activity {
		kinds := map[string]bool{"buy": true, "sell": true, "dividend": true, "split": true, "start": true}
		if !ids[a.Account] || !kinds[a.Kind] || a.At > d.Start || (a.Symbol == nil) != (a.Kind == "start") || a.Symbol != nil && !known[*a.Symbol] {
			return nil, fmt.Errorf("activity of %s at %d is not as the rules want", a.Account, a.At)
		}
	}
	// As the controls: a dividend is paid on a day after the start, so that it is paid at all.
	for _, v := range d.Dividends {
		if on, err := day(v.On); err != nil || !known[v.Symbol] || v.Cents < 1 || at(on, opens)-1 <= d.Start {
			return nil, fmt.Errorf("dividend of %s on %s: a known stock, at least a cent, on a day after the start", v.Symbol, v.On)
		}
	}
	clients := map[string]bool{}
	for _, c := range d.Clients {
		scopes := strings.Join(c.Scopes, " ")
		if c.ID == "" || c.Secret == "" || clients[c.ID] || scopes != "read" && scopes != "read trade" && scopes != "trade read" {
			return nil, fmt.Errorf("client %q needs a secret, an id of its own, and the scopes read, or read and trade", c.ID)
		}
		clients[c.ID] = true
	}
	if d.History.Days < d.History.MinuteDays || d.History.Days > 2000 {
		return nil, errors.New("history: minute_days can't be more than days")
	}
	return &d, nil
}
