package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"
)

// Controls is the second port, never given to the agent.
func Controls(w *World) http.Handler {
	s := &server{w: w}
	mux := http.NewServeMux()
	now := func(m Moment, err error) (any, error) { return map[string]time.Time{"now": m.Time().UTC()}, err }
	mux.HandleFunc("GET /health", s.run(200, "", func(a asked) (any, error) { return now(w.Now(), nil) }))
	mux.HandleFunc("POST /reset", s.run(200, "", func(a asked) (any, error) {
		text, err := io.ReadAll(io.LimitReader(a.Body, 8<<20))
		if err != nil {
			return nil, malformed("the body can't be read")
		}
		if len(text) == 0 {
			text = w.first
		}
		// A reset goes on when its sender goes away: cut off, it would leave the prices of two worlds.
		return now(w.Reset(context.WithoutCancel(a.Context()), text))
	}))
	mux.HandleFunc("PUT /time", s.run(200, "", func(a asked) (any, error) {
		var b struct {
			Now string `json:"now"`
		}
		if err := a.body(&b); err != nil {
			return nil, err
		}
		to, err := moment(b.Now)
		if err != nil {
			return nil, &Fault{400, "malformed", "now is a time with an offset, in whole seconds"}
		}
		return now(w.Forward(a.Context(), to))
	}))
	mux.HandleFunc("PUT /clock", s.run(200, "", func(a asked) (any, error) {
		var b struct {
			Running *bool `json:"running"`
		}
		if err := a.body(&b); err != nil || b.Running == nil {
			return nil, malformed("running is true or false")
		}
		m, err := w.Clock(a.Context(), *b.Running)
		return map[string]any{"now": m.Time().UTC(), "running": *b.Running}, err
	}))
	mux.HandleFunc("GET /changes", s.run(200, "", func(a asked) (any, error) {
		found, err := w.Changes(a.Context())
		return map[string]any{"changes": found}, err
	}))
	mux.HandleFunc("GET /deliveries", s.run(200, "", func(a asked) (any, error) {
		found, err := w.Deliveries(a.Context())
		return map[string]any{"deliveries": found}, err
	}))
	mux.HandleFunc("POST /happen", s.run(200, "", s.happen))
	mux.HandleFunc("/", s.run(404, "", missing(mux, "a control of Quill")))
	return s.dated(mux)
}

// happen makes a price, a halt, a split or a dividend happen.
func (s *server) happen(a asked) (any, error) {
	var b struct {
		Name    string       `json:"name"`
		Symbol  string       `json:"symbol"`
		Price   *json.Number `json:"price"`
		Minutes *int64       `json:"minutes"`
		Ratio   *int64       `json:"ratio"`
		Cents   *int64       `json:"cents"`
		On      string       `json:"on"`
	}
	if err := a.body(&b); err != nil {
		return nil, err
	}
	var number int64
	var on Moment
	switch {
	case b.Name == "price" && b.Price != nil:
		c, err := euros(b.Price.String())
		if err != nil || c <= 0 {
			return nil, malformed("price is in euros")
		}
		number = int64(c)
	case b.Name == "halt" && b.Minutes != nil && *b.Minutes >= 1 && *b.Minutes <= 510:
		number = *b.Minutes
	case b.Name == "split" && b.Ratio != nil && *b.Ratio >= 2 && *b.Ratio <= 10:
		number = *b.Ratio
	case b.Name == "dividend" && b.Cents != nil && *b.Cents >= 1:
		d, err := day(b.On)
		if err != nil {
			return nil, malformed("on is a date such as 2027-03-24")
		}
		number, on = *b.Cents, at(d, opens)-1
	default:
		return nil, malformed("name is price (symbol, price), halt (symbol, minutes 1 to 510), split (symbol, ratio 2 to 10) or dividend (symbol, cents, on)")
	}
	if err := s.w.Happen(a.Context(), b.Name, b.Symbol, number, on); err != nil {
		return nil, err
	}
	return map[string]string{"done": b.Name, "symbol": b.Symbol, "number": strconv.FormatInt(number, 10)}, nil
}
