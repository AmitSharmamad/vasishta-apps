// Package store keeps the clock in one SQLite file: everything as it was at the last reset and as
// it stands now, and what is still to be sent.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	// The driver that database/sql finds by the name "sqlite".
	_ "modernc.org/sqlite"

	"clock/src/rules"
)

const tables = `
CREATE TABLE IF NOT EXISTS kept (name TEXT PRIMARY KEY, body TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS deliveries (id TEXT PRIMARY KEY, body TEXT NOT NULL);`

const (
	putKept     = "INSERT INTO kept VALUES (?, ?) ON CONFLICT (name) DO UPDATE SET body = excluded.body"
	putDelivery = "INSERT INTO deliveries VALUES (?, ?) ON CONFLICT (id) DO UPDATE SET body = excluded.body"
)

// Store is one lock, one book and one file: each change is saved whole or not at all.
type Store struct {
	lock       sync.Mutex
	file       *sql.DB
	data       []byte
	first      rules.Book
	book       rules.Book
	deliveries []Delivery
	holding    bool
	again      []time.Duration
	wake       chan struct{}
	stop       context.CancelFunc
}

// Open takes up the file where it was left, or fills a new one with the starting data, which a
// plain reset also goes back to. A delivery that failed is tried again after each time in again.
func Open(path string, data []byte, again []time.Duration) (*Store, error) {
	file, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	file.SetMaxOpenConns(1)
	if _, err := file.Exec(tables); err != nil {
		return nil, errors.Join(err, file.Close())
	}
	s := &Store{file: file, data: data, again: again, wake: make(chan struct{}, 1), stop: func() {}}
	kept, err := s.load()
	if err == nil && !kept {
		_, err = s.Reset(nil)
	}
	if err != nil {
		return nil, errors.Join(err, file.Close())
	}
	return s, nil
}

// Close lets go of the file.
func (s *Store) Close() error { return s.file.Close() }

// load reads what was kept, and says whether there was anything.
func (s *Store) load() (bool, error) {
	parts := map[string]any{"first": &s.first, "book": &s.book, "holding": &s.holding}
	for name, part := range parts {
		var body []byte
		err := s.file.QueryRow("SELECT body FROM kept WHERE name = ?", name).Scan(&body)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if err := json.Unmarshal(body, part); err != nil {
			return false, fmt.Errorf("the kept %s can't be read: %w", name, err)
		}
	}
	return true, s.loadDeliveries()
}

// Reset puts back the starting data, or loads other data until the next reset.
func (s *Store) Reset(data []byte) (time.Time, error) {
	s.lock.Lock()
	defer s.lock.Unlock()
	if data == nil {
		data = s.data
	}
	book, err := loaded(data)
	if err != nil {
		return time.Time{}, err
	}
	err = s.save(func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM deliveries"); err != nil {
			return err
		}
		parts := map[string]any{"first": book, "book": book, "holding": false}
		for name, part := range parts {
			if err := put(tx, putKept, name, part); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return time.Time{}, err
	}
	s.first, s.book, s.deliveries, s.holding = book, book, nil, false
	s.stop()
	return book.Now, nil
}

// Now is the app's own time.
func (s *Store) Now() time.Time {
	s.lock.Lock()
	defer s.lock.Unlock()
	return s.book.Now
}

// Read looks at the book while nothing changes it.
func Read[T any](s *Store, look func(*rules.Book) (T, error)) (T, error) {
	s.lock.Lock()
	defer s.lock.Unlock()
	book := s.book
	return look(&book)
}

// Write makes a change on a copy and saves it; on any failure the clock stands as it was.
func Write[T any](s *Store, act func(*rules.Book) (T, error)) (T, error) {
	s.lock.Lock()
	defer s.lock.Unlock()
	var none T
	book := s.book.Copy()
	answer, err := act(&book)
	if err != nil {
		return none, err
	}
	return answer, s.keep(book, nil)
}

// Forward moves the app's time. What goes off is saved together with the deliveries that tell of it.
func (s *Store) Forward(to time.Time) (time.Time, error) {
	s.lock.Lock()
	defer s.lock.Unlock()
	book := s.book.Copy()
	rang, err := book.Forward(to)
	if err != nil {
		return time.Time{}, err
	}
	made, err := s.made(&book, rang)
	if err != nil {
		return time.Time{}, err
	}
	return book.Now, s.keep(book, made)
}

// DeleteWebhook stops telling an address and gives up what was still to be sent to it.
func (s *Store) DeleteWebhook(id string) error {
	s.lock.Lock()
	defer s.lock.Unlock()
	book := s.book.Copy()
	if err := book.DeleteWebhook(id); err != nil {
		return err
	}
	var ended []Delivery
	for _, one := range s.deliveries {
		if one.WebhookID == id && (one.State == waiting || one.State == held) {
			one.State = givenUp
			ended = append(ended, one)
		}
	}
	return s.keep(book, ended)
}

// keep saves a book and the deliveries that are new or changed, and only then puts them in place.
func (s *Store) keep(book rules.Book, deliveries []Delivery) error {
	err := s.save(func(tx *sql.Tx) error {
		if err := put(tx, putKept, "book", book); err != nil {
			return err
		}
		return putDeliveries(tx, deliveries)
	})
	if err != nil {
		return err
	}
	s.book = book
	s.place(deliveries)
	return nil
}

func (s *Store) save(act func(*sql.Tx) error) error {
	tx, err := s.file.Begin()
	if err != nil {
		return err
	}
	if err := act(tx); err != nil {
		return errors.Join(err, tx.Rollback())
	}
	return tx.Commit()
}

func put(tx *sql.Tx, how, name string, part any) error {
	body, err := json.Marshal(part)
	if err != nil {
		return err
	}
	_, err = tx.Exec(how, name, string(body))
	return err
}
