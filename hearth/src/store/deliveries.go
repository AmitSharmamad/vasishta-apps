package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"hearth/src/rules"
)

// AlertRaised is the one type of delivery.
const AlertRaised = "alert.raised"

// The states of a delivery.
const (
	waiting   = "waiting"
	held      = "held"
	delivered = "delivered"
	givenUp   = "given_up"
)

// Delivery is one alert on its way to one address. Place is its turn, Failed how many of its own
// tries failed, and False marks one that was signed with a wrong secret on purpose.
type Delivery struct {
	ID        string    `json:"id"`
	WebhookID string    `json:"webhook_id"`
	URL       string    `json:"url"`
	Secret    string    `json:"secret"`
	Body      string    `json:"body"`
	AlertID   string    `json:"alert_id"`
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

// made is one delivery for each new alert and each webhook, in order.
func (s *Store) made(home *rules.Home, rows []row) ([]Delivery, error) {
	type notice struct {
		ID    string          `json:"id"`
		Type  string          `json:"type"`
		Alert json.RawMessage `json:"alert"`
	}
	state := waiting
	if s.Holding {
		state = held
	}
	place, now := s.lastPlace(), time.Now()
	var all []Delivery
	for _, one := range rows {
		if one.topic != rules.Alerts {
			continue
		}
		var alert rules.Raised
		if err := json.Unmarshal(one.body, &alert); err != nil {
			return nil, err
		}
		for _, hook := range home.Webhooks {
			id := randomID()
			body, err := plain(notice{id, AlertRaised, one.body})
			if err != nil {
				return nil, err
			}
			place++
			all = append(all, Delivery{
				ID: id, WebhookID: hook.ID, URL: hook.URL, Secret: hook.Secret, Body: string(body),
				AlertID: alert.ID, State: state, Place: place, NextTry: now,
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
	if len(s.deliveries) == 0 {
		return 0
	}
	return s.deliveries[len(s.deliveries)-1].Place
}

// place puts new and changed deliveries among the others, by their turn, and wakes the sender.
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

func (s *Store) loadDeliveries(ctx context.Context) ([]Delivery, error) {
	found, err := s.tables.Query(ctx, "SELECT body FROM deliveries")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(found, func(line pgx.CollectableRow) (Delivery, error) {
		var body []byte
		var one Delivery
		if err := line.Scan(&body); err != nil {
			return one, err
		}
		return one, json.Unmarshal(body, &one)
	})
}

// ShownDelivery is a delivery as the test controls tell of it.
type ShownDelivery struct {
	ID        string `json:"id"`
	WebhookID string `json:"webhook_id"`
	URL       string `json:"url"`
	Type      string `json:"type"`
	AlertID   string `json:"alert_id"`
	State     string `json:"state"`
	Tries     []Try  `json:"tries"`
}

// Log is every delivery since the last reset, and which of them are held.
type Log struct {
	Deliveries []ShownDelivery `json:"deliveries"`
	Held       []string        `json:"held"`
}

// Deliveries lists them in the order of their turn.
func (s *Store) Deliveries(ctx context.Context) (Log, error) {
	if err := s.enter(ctx); err != nil {
		return Log{}, err
	}
	defer s.leave()
	return Log{s.shown(), s.held()}, nil
}

func (s *Store) shown() []ShownDelivery {
	all := []ShownDelivery{}
	for _, one := range s.deliveries {
		tries := append([]Try{}, one.Tries...)
		all = append(all, ShownDelivery{one.ID, one.WebhookID, one.URL, AlertRaised, one.AlertID, one.State, tries})
	}
	return all
}

func (s *Store) held() []string {
	ids := []string{}
	for _, one := range s.deliveries {
		if one.State == held {
			ids = append(ids, one.ID)
		}
	}
	return ids
}

// Hold keeps back every delivery made from now on.
func (s *Store) Hold(ctx context.Context) ([]string, error) {
	if err := s.enter(ctx); err != nil {
		return nil, err
	}
	defer s.leave()
	next := s.kept
	next.Holding = true
	err := s.keep(next, nil, nil)
	return s.held(), err
}

// Release sends what is held, those named first and in that order, and ends the holding.
func (s *Store) Release(ctx context.Context, order []string) ([]string, error) {
	if err := s.enter(ctx); err != nil {
		return nil, err
	}
	defer s.leave()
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
			return nil, rules.Refuse(rules.NotFound, "there is no held delivery '%s', or it is named twice", id)
		}
		delete(going, id)
		place++
		one.State, one.Place, one.NextTry = waiting, place, now
		released = append(released, one)
	}
	next := s.kept
	next.Holding = false
	err := s.keep(next, nil, released)
	return s.held(), err
}

// DeleteWebhook stops telling an address and gives up what was still to be sent to it.
func (s *Store) DeleteWebhook(ctx context.Context, id string) error {
	if err := s.enter(ctx); err != nil {
		return err
	}
	defer s.leave()
	next := s.kept
	next.home = s.home.Copy()
	if err := next.home.DeleteWebhook(id); err != nil {
		return err
	}
	var ended []Delivery
	for _, one := range s.deliveries {
		if one.WebhookID == id && (one.State == waiting || one.State == held) {
			one.State = givenUp
			ended = append(ended, one)
		}
	}
	return s.keep(next, nil, ended)
}
