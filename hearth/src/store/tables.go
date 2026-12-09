package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/jackc/pgx/v5"

	"hearth/src/rules"
)

// records holds every record there was since the last reset; place is its offset in the topic.
const tables = `
CREATE TABLE IF NOT EXISTS kept (name text PRIMARY KEY, body text NOT NULL);
CREATE TABLE IF NOT EXISTS records (
    topic text NOT NULL, place integer NOT NULL, device_id text NOT NULL, at bigint NOT NULL, body text NOT NULL,
    PRIMARY KEY (topic, place));
CREATE TABLE IF NOT EXISTS deliveries (id text PRIMARY KEY, body text NOT NULL);`

const (
	putKept     = "INSERT INTO kept VALUES ($1, $2) ON CONFLICT (name) DO UPDATE SET body = excluded.body"
	putDelivery = "INSERT INTO deliveries VALUES ($1, $2) ON CONFLICT (id) DO UPDATE SET body = excluded.body"
)

const savesWithin = 30 * time.Second

// row is one record of a topic in its place.
type row struct {
	topic    string
	place    int
	deviceID string
	at       rules.Moment
	body     []byte
}

// status is what is kept besides the home.
type status struct {
	Holding bool `json:"holding"`
	// Stale is set while the topics are still those from before a reset.
	Stale bool `json:"stale"`
	// Places is how many records each topic has.
	Places map[string]int `json:"places"`
	// FirstPlaces is how many records each topic had at the last reset.
	FirstPlaces map[string]int `json:"first_places"`
}

// plain is JSON with signs like < written as they are.
func plain(value any) ([]byte, error) {
	var text bytes.Buffer
	out := json.NewEncoder(&text)
	out.SetEscapeHTML(false)
	err := out.Encode(value)
	return bytes.TrimSpace(text.Bytes()), err
}

// save makes one change in Postgres, whole or not at all. When it fails, the app reads what is saved
// before it does anything else.
func (s *Store) save(act func(context.Context, pgx.Tx) error) error {
	ctx, stop := context.WithTimeout(context.Background(), savesWithin)
	defer stop()
	err := pgx.BeginFunc(ctx, s.tables, func(tx pgx.Tx) error { return act(ctx, tx) })
	s.unsure.Store(err != nil)
	return err
}

// keep saves a change with its records and the deliveries that are new or changed, and only then puts
// them in place.
func (s *Store) keep(next kept, rows []row, deliveries []Delivery) error {
	err := s.save(func(ctx context.Context, tx pgx.Tx) error {
		return errors.Join(put(ctx, tx, putKept, "home", next.home), next.store(ctx, tx, rows), putAll(ctx, tx, deliveries))
	})
	if err != nil {
		return err
	}
	s.adopt(next)
	s.place(deliveries)
	return nil
}

// replace saves another home in place of everything there was.
func (k kept) replace(ctx context.Context, tx pgx.Tx, rows []row) error {
	if _, err := tx.Exec(ctx, "DELETE FROM records"); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM deliveries"); err != nil {
		return err
	}
	return errors.Join(put(ctx, tx, putKept, "first", k.home), put(ctx, tx, putKept, "home", k.home), k.store(ctx, tx, rows))
}

// store saves new records and what is kept besides the home.
func (k kept) store(ctx context.Context, tx pgx.Tx, rows []row) error {
	if err := put(ctx, tx, putKept, "status", k.status); err != nil {
		return err
	}
	_, err := tx.CopyFrom(ctx, pgx.Identifier{"records"}, []string{"topic", "place", "device_id", "at", "body"},
		pgx.CopyFromSlice(len(rows), func(at int) ([]any, error) {
			one := rows[at]
			return []any{one.topic, one.place, one.deviceID, int64(one.at), string(one.body)}, nil
		}))
	return err
}

func put(ctx context.Context, tx pgx.Tx, how, name string, part any) error {
	body, err := json.Marshal(part)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, how, name, string(body))
	return err
}

func putAll(ctx context.Context, tx pgx.Tx, deliveries []Delivery) error {
	for _, one := range deliveries {
		if err := put(ctx, tx, putDelivery, one.ID, one); err != nil {
			return err
		}
	}
	return nil
}

// load reads what was saved, and says whether there was anything.
func (s *Store) load(ctx context.Context) (bool, error) {
	found := kept{first: &rules.Home{}, home: &rules.Home{}}
	for name, part := range map[string]any{"first": found.first, "home": found.home, "status": &found.status} {
		var body []byte
		err := s.tables.QueryRow(ctx, "SELECT body FROM kept WHERE name = $1", name).Scan(&body)
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if err := json.Unmarshal(body, part); err != nil {
			return false, fmt.Errorf("the saved %s can't be read: %w", name, err)
		}
	}
	if err := s.remember(ctx, &found); err != nil {
		return false, err
	}
	deliveries, err := s.loadDeliveries(ctx)
	if err != nil {
		return false, err
	}
	s.adopt(found)
	s.deliveries = nil
	s.place(deliveries)
	return true, nil
}

// remember fills in the events and readings from the records that told of them.
func (s *Store) remember(ctx context.Context, found *kept) error {
	home := found.home
	home.Readings = map[string][]rules.Reading{}
	events, err := s.rows(ctx, rules.Events, 0)
	if err != nil {
		return err
	}
	for _, one := range events {
		var event rules.Event
		if err := json.Unmarshal(one.body, &event); err != nil {
			return err
		}
		home.Events = append(home.Events, event)
	}
	found.first.Events = home.Events[:found.FirstPlaces[rules.Events]]
	readings, err := s.rows(ctx, rules.Readings, 0)
	if err != nil {
		return err
	}
	for _, one := range readings {
		if one.place == found.FirstPlaces[rules.Readings] {
			found.first.Readings = maps.Clone(home.Readings)
		}
		var reading rules.Reading
		if err := json.Unmarshal(one.body, &reading); err != nil {
			return err
		}
		reading.ReceivedAt = one.at
		home.Remember(reading)
	}
	if found.first.Readings == nil {
		found.first.Readings = maps.Clone(home.Readings)
	}
	return nil
}

// rows reads a topic's records from one place on.
func (s *Store) rows(ctx context.Context, topic string, from int) ([]row, error) {
	found, err := s.tables.Query(ctx,
		"SELECT topic, place, device_id, at, body FROM records WHERE topic = $1 AND place >= $2 ORDER BY place", topic, from)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(found, func(line pgx.CollectableRow) (row, error) {
		var one row
		err := line.Scan(&one.topic, &one.place, &one.deviceID, &one.at, &one.body)
		return one, err
	})
}
