package app

import (
	_ "embed"
	"io"
	"net/http"
	"time"

	"skylark/src/rules"
)

//go:embed controls.json
var controlsText []byte

var controlsFile = must(Read(controlsText))

// happening is one thing from outside; each name uses some of the fields.
type happening struct {
	Name     string    `json:"name"`
	Flight   string    `json:"flight"`
	Day      rules.Day `json:"day"`
	Minutes  int       `json:"minutes"`
	Seats    int       `json:"seats"`
	Hotel    string    `json:"hotel"`
	CheckIn  rules.Day `json:"check_in"`
	CheckOut rules.Day `json:"check_out"`
	Release  *[]string `json:"release"`
}

type controls struct {
	store  *Store
	sender *Sender
	mux    *http.ServeMux
}

// newControls is the second port: reset, time, changes, and what happens from outside.
func newControls(store *Store, sender *Sender) http.Handler {
	c := &controls{store: store, sender: sender, mux: http.NewServeMux()}
	c.add("GET /health", c.health)
	c.add("POST /reset", c.reset)
	c.add("PUT /time", c.forward)
	c.add("GET /changes", c.changes)
	c.add("GET /deliveries", c.deliveries)
	c.add("POST /happen", c.happen)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { serve(c.mux, w, r) })
}

func (c *controls) add(pattern string, act func(body []byte) (any, error)) {
	c.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			refuse(w, err)
			return
		}
		answer, err := act(body)
		if err != nil {
			refuse(w, err)
			return
		}
		reply(w, http.StatusOK, answer)
	})
}

func (c *controls) health([]byte) (any, error) { return map[string]any{"now": c.store.Now()}, nil }

func (c *controls) reset(body []byte) (any, error) {
	if err := c.store.Reset(body); err != nil {
		return nil, err
	}
	return c.health(nil)
}

func (c *controls) forward(body []byte) (any, error) {
	var given struct {
		Now string `json:"now"`
	}
	if err := controlsFile.Take(body, controlsFile.named("Time"), &given); err != nil {
		return nil, err
	}
	to, err := time.Parse(time.RFC3339, given.Now)
	if err != nil {
		return nil, rules.Refuse("malformed", "now: must be a time like 2027-03-22T08:00:00Z")
	}
	if err := c.store.Write(func(book *rules.Book, _ *State) error { return book.Forward(to.UTC()) }); err != nil {
		return nil, err
	}
	return c.health(nil)
}

func (c *controls) changes([]byte) (any, error) {
	return map[string]any{"changes": c.store.Changes()}, nil
}

func (c *controls) deliveries([]byte) (any, error) {
	return map[string]any{"deliveries": c.sender.Log()}, nil
}

func (c *controls) happen(body []byte) (any, error) {
	var one happening
	if err := controlsFile.Take(body, controlsFile.named("Happening"), &one); err != nil {
		return nil, err
	}
	if err := c.act(one); err != nil {
		return nil, err
	}
	return map[string]any{"done": one.Name}, nil
}

func (c *controls) act(one happening) error {
	switch one.Name {
	case "webhook_repeat":
		return c.sender.Repeat()
	case "webhook_false":
		return c.sender.Lie()
	case "webhook_delay":
		if one.Release == nil {
			c.sender.Hold()
			return nil
		}
		return c.sender.Release(*one.Release)
	}
	return c.store.Write(func(book *rules.Book, _ *State) error {
		switch one.Name {
		case "flight_delayed":
			return book.Delay(one.Flight, one.Day, one.Minutes)
		case "flight_cancelled":
			return book.Ground(one.Flight, one.Day)
		case "seats_sold":
			return book.SellSeats(one.Flight, one.Day, one.Seats)
		default:
			return book.Fill(one.Hotel, one.CheckIn, one.CheckOut)
		}
	})
}
