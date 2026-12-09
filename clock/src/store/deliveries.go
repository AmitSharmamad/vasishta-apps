package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"slices"
	"time"

	"clock/src/rules"
)

// RingStarted is the one event there is.
const RingStarted = "ring.started"

// The states of a delivery.
const (
	waiting   = "waiting"
	held      = "held"
	delivered = "delivered"
	givenUp   = "given_up"
)

// Delivery is one event on its way to one address. Place is its turn, Failed how many of its own
// tries failed, and False marks one that was sent with a wrong token on purpose.
type Delivery struct {
	ID        string    `json:"id"`
	WebhookID string    `json:"webhook_id"`
	URL       string    `json:"url"`
	Token     string    `json:"token"`
	Body      string    `json:"body"`
	RingID    string    `json:"ring_id"`
	State     string    `json:"state"`
	Place     int       `json:"place"`
	NextTry   time.Time `json:"next_try"`
	Failed    int       `json:"failed"`
	False     bool      `json:"false"`
	Tries     []Try     `json:"tries"`
}

// Try is one time it was sent, in real time; the status is nil when no answer came.
type Try struct {
	At     time.Time `json:"at"`
	Status *int      `json:"status"`
}

func (t Try) arrived() bool { return t.Status != nil && *t.Status >= 200 && *t.Status < 300 }

// made is one delivery for each ring and each webhook, in order.
func (s *Store) made(book *rules.Book, rang []rules.Ring) ([]Delivery, error) {
	type event struct {
		ID   string          `json:"id"`
		Type string          `json:"type"`
		Ring rules.ShownRing `json:"ring"`
	}
	state := waiting
	if s.holding {
		state = held
	}
	place, now := s.lastPlace(), time.Now()
	var all []Delivery
	for _, ring := range rang {
		for _, hook := range book.Webhooks {
			id := randomID()
			body, err := json.Marshal(event{id, RingStarted, book.ShowRing(ring)})
			if err != nil {
				return nil, err
			}
			place++
			all = append(all, Delivery{
				ID: id, WebhookID: hook.ID, URL: hook.URL, Token: hook.Token, Body: string(body),
				RingID: ring.ID, State: state, Place: place, NextTry: now,
			})
		}
	}
	return all, nil
}

func randomID() string {
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		panic(err) // The system has no randomness to give; nothing can be sent safely.
	}
	return hex.EncodeToString(id)
}

func (s *Store) lastPlace() int {
	last := 0
	for _, one := range s.deliveries {
		last = max(last, one.Place)
	}
	return last
}

// place puts new and changed deliveries among the others and wakes the sender.
func (s *Store) place(deliveries []Delivery) {
	places := make(map[string]int, len(s.deliveries))
	for at, one := range s.deliveries {
		places[one.ID] = at
	}
	for _, one := range deliveries {
		if at, ok := places[one.ID]; ok {
			s.deliveries[at] = one
		} else {
			s.deliveries = append(s.deliveries, one)
		}
	}
	slices.SortFunc(s.deliveries, func(one, other Delivery) int { return one.Place - other.Place })
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func putDeliveries(tx *sql.Tx, deliveries []Delivery) error {
	for _, one := range deliveries {
		if err := put(tx, putDelivery, one.ID, one); err != nil {
			return err
		}
	}
	return nil
}

// keepDeliveries saves new and changed deliveries alone.
func (s *Store) keepDeliveries(deliveries ...Delivery) error {
	err := s.save(func(tx *sql.Tx) error {
		if err := put(tx, putKept, "holding", s.holding); err != nil {
			return err
		}
		return putDeliveries(tx, deliveries)
	})
	if err == nil {
		s.place(deliveries)
	}
	return err
}

func (s *Store) loadDeliveries() error {
	rows, err := s.file.Query("SELECT body FROM deliveries")
	if err != nil {
		return err
	}
	defer rows.Close()
	var all []Delivery
	for rows.Next() {
		var body []byte
		var one Delivery
		if err := rows.Scan(&body); err != nil {
			return err
		}
		if err := json.Unmarshal(body, &one); err != nil {
			return err
		}
		all = append(all, one)
	}
	s.place(all)
	return rows.Err()
}

// ShownDelivery is a delivery as the test controls tell of it.
type ShownDelivery struct {
	ID        string `json:"id"`
	WebhookID string `json:"webhook_id"`
	URL       string `json:"url"`
	Type      string `json:"type"`
	RingID    string `json:"ring_id"`
	State     string `json:"state"`
	Tries     []Try  `json:"tries"`
}

// Deliveries lists all of them in the order of their turn.
func (s *Store) Deliveries() []ShownDelivery {
	s.lock.Lock()
	defer s.lock.Unlock()
	all := []ShownDelivery{}
	for _, one := range s.deliveries {
		tries := append([]Try{}, one.Tries...)
		all = append(all, ShownDelivery{one.ID, one.WebhookID, one.URL, RingStarted, one.RingID, one.State, tries})
	}
	return all
}

// Held lists the ids of the deliveries being held.
func (s *Store) Held() []string {
	ids := []string{}
	for _, one := range s.Deliveries() {
		if one.State == held {
			ids = append(ids, one.ID)
		}
	}
	return ids
}

// Hold keeps back every delivery made from now on.
func (s *Store) Hold() error {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.holding = true
	return s.keepDeliveries()
}

// Release sends what is held, those named first and in that order, and ends the holding.
func (s *Store) Release(order []string) error {
	s.lock.Lock()
	defer s.lock.Unlock()
	going := map[string]Delivery{}
	ids := slices.Clone(order)
	for _, one := range s.deliveries {
		if one.State == held {
			going[one.ID] = one
			if !slices.Contains(order, one.ID) {
				ids = append(ids, one.ID)
			}
		}
	}
	place, now := s.lastPlace(), time.Now()
	var released []Delivery
	for _, id := range ids {
		one, ok := going[id]
		if !ok {
			return rules.Refuse(rules.NotFound, "there is no held delivery '%s', or it is named twice", id)
		}
		delete(going, id)
		place++
		one.State, one.Place, one.NextTry = waiting, place, now
		released = append(released, one)
	}
	s.holding = false
	return s.keepDeliveries(released...)
}
