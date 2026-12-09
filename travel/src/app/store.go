package app

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sync"
	"time"

	"skylark/src/rules"

	// The driver for SQLite, in Go alone.
	_ "modernc.org/sqlite"
)

const tables = `
CREATE TABLE IF NOT EXISTS kept (name TEXT PRIMARY KEY, body TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS searches (id TEXT PRIMARY KEY, body TEXT NOT NULL);`

const (
	keep       = "INSERT INTO kept VALUES (?, ?) ON CONFLICT (name) DO UPDATE SET body = excluded.body"
	keepSearch = "INSERT INTO searches VALUES (?, ?)"
)

// State is everything that can change, apart from searches, which are only ever added.
type State struct {
	Book        *rules.State       `json:"book"`
	Webhooks    map[string]Webhook `json:"webhooks"`
	LastWebhook int                `json:"last_webhook"`
}

// Store is one lock, one state and one file: each change is saved whole or not at all.
type Store struct {
	lock   sync.Mutex
	file   *sql.DB
	real   func() time.Time
	sender *Sender
	// own is the app's own starting data.
	own      []byte
	world    *rules.World
	first    State
	state    State
	searches map[string]*rules.Search
}

// Change is one record that differs from the start.
type Change struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Change string `json:"change"`
	Before any    `json:"before"`
	After  any    `json:"after"`
}

// Open reads the file, or fills a new one with the data.
func Open(path string, data []byte, real func() time.Time, sender *Sender) (*Store, error) {
	file, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	file.SetMaxOpenConns(1)
	if _, err := file.Exec(tables); err != nil {
		return nil, err
	}
	store := &Store{file: file, real: real, sender: sender, own: data}
	found, err := store.restore()
	if err == nil && !found {
		err = store.Reset(nil)
	}
	return store, err
}

func rows(file *sql.DB, query string) (map[string][]byte, error) {
	found := map[string][]byte{}
	lines, err := file.Query(query)
	if err != nil {
		return nil, err
	}
	defer lines.Close()
	for lines.Next() {
		var name string
		var body []byte
		if err := lines.Scan(&name, &body); err != nil {
			return nil, err
		}
		found[name] = body
	}
	return found, lines.Err()
}

func (s *Store) restore() (bool, error) {
	kept, err := rows(s.file, "SELECT name, body FROM kept")
	if err != nil || len(kept) == 0 {
		return false, err
	}
	data, err := readData(kept["data"])
	if err != nil {
		return false, err
	}
	if s.world, err = rules.NewWorld(data); err != nil {
		return false, err
	}
	if err := json.Unmarshal(kept["first"], &s.first); err != nil {
		return false, err
	}
	if err := json.Unmarshal(kept["state"], &s.state); err != nil {
		return false, err
	}
	searches, err := rows(s.file, "SELECT id, body FROM searches")
	if err != nil {
		return false, err
	}
	s.searches = map[string]*rules.Search{}
	for id, body := range searches {
		one := &rules.Search{}
		if err := json.Unmarshal(body, one); err != nil {
			return false, err
		}
		s.searches[id] = one
	}
	return true, nil
}

func readData(text []byte) (*rules.Data, error) {
	data := &rules.Data{}
	return data, controlsFile.Take(text, controlsFile.named("Data"), data)
}

// Reset starts again from the data given, or from the app's own when there is none.
func (s *Store) Reset(text []byte) error {
	s.lock.Lock()
	defer s.lock.Unlock()
	if len(text) == 0 {
		text = s.own
	}
	data, err := readData(text)
	if err != nil {
		return err
	}
	world, book, err := rules.Load(data)
	if err != nil {
		return err
	}
	state := State{Book: book, Webhooks: map[string]Webhook{}}
	err = s.save(func(work *sql.Tx) error {
		if _, err := work.Exec("DELETE FROM searches"); err != nil {
			return err
		}
		for name, body := range map[string][]byte{"data": text, "first": asJSON(state), "state": asJSON(state)} {
			if _, err := work.Exec(keep, name, body); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.world, s.first, s.state, s.searches = world, copied(state), state, map[string]*rules.Search{}
	s.sender.Clear()
	return nil
}

func asJSON(value any) []byte {
	body, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return body
}

func copied(state State) State {
	var twin State
	if err := json.Unmarshal(asJSON(state), &twin); err != nil {
		panic(err)
	}
	return twin
}

func (s *Store) save(act func(*sql.Tx) error) error {
	work, err := s.file.Begin()
	if err != nil {
		return err
	}
	// Work left open, by a panic too, would block every later change. After Commit this does nothing.
	defer func() { _ = work.Rollback() }()
	if err := act(work); err != nil {
		return err
	}
	return work.Commit()
}

func (s *Store) book(state State) *rules.Book {
	return &rules.Book{World: s.world, State: state.Book, Searches: s.searches, Real: s.real()}
}

// Read looks at the book as it stands.
func (s *Store) Read(act func(*rules.Book) error) error {
	s.lock.Lock()
	defer s.lock.Unlock()
	return act(s.book(s.state))
}

// Write changes a copy, which takes the place of the state once it is saved. Then the webhooks are
// told, still under the lock, so that they are told in order.
func (s *Store) Write(act func(*rules.Book, *State) error) error {
	s.lock.Lock()
	defer s.lock.Unlock()
	next := copied(s.state)
	book := s.book(next)
	if err := act(book, &next); err != nil {
		return err
	}
	err := s.save(func(work *sql.Tx) error {
		_, err := work.Exec(keep, "state", asJSON(next))
		return err
	})
	if err != nil {
		return err
	}
	s.state = next
	for _, notice := range book.Notices {
		s.sender.Tell(next.Webhooks, notice)
	}
	return nil
}

// Search starts a search and keeps it.
func (s *Store) Search(act func(*rules.Book) (*rules.Search, error)) (rules.SearchView, error) {
	s.lock.Lock()
	defer s.lock.Unlock()
	book := s.book(s.state)
	made, err := act(book)
	if err != nil {
		return rules.SearchView{}, err
	}
	err = s.save(func(work *sql.Tx) error {
		_, err := work.Exec(keepSearch, made.ID, asJSON(made))
		return err
	})
	if err != nil {
		return rules.SearchView{}, err
	}
	s.searches[made.ID] = made
	return made.View(book.Real), nil
}

// Changes is every record that differs from the start, in a fixed order. Secrets are left out.
func (s *Store) Changes() []Change {
	s.lock.Lock()
	defer s.lock.Unlock()
	first, now := s.first, s.state
	flights := maps.Clone(now.Book.Flights)
	for id, one := range flights {
		before, found := first.Book.Flights[id]
		if !found {
			before = rules.FlightChange{Flight: one.Flight, Day: one.Day, Status: "on_time"}
		}
		flights[id] = before
	}
	changes := compared("booking", first.Book.Bookings, now.Book.Bookings)
	changes = append(changes, compared("flight", flights, now.Book.Flights)...)
	changes = append(changes, compared("sale", first.Book.Sales, now.Book.Sales)...)
	return append(changes, compared("webhook", shown(first.Webhooks), shown(now.Webhooks))...)
}

// byLengthThenText puts counted ids in the order of their numbers.
func byLengthThenText(one, other string) int {
	return cmp.Or(cmp.Compare(len(one), len(other)), cmp.Compare(one, other))
}

func compared[Record any](kind string, first, now map[string]Record) []Change {
	ids := slices.Collect(maps.Keys(now))
	for id := range first {
		if _, found := now[id]; !found {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, byLengthThenText)
	changes := []Change{}
	for _, id := range ids {
		before, was := first[id]
		after, is := now[id]
		switch {
		case !was:
			changes = append(changes, Change{Kind: kind, ID: id, Change: "added", After: after})
		case !is:
			changes = append(changes, Change{Kind: kind, ID: id, Change: "deleted", Before: before})
		case !reflect.DeepEqual(before, after):
			changes = append(changes, Change{Kind: kind, ID: id, Change: "changed", Before: before, After: after})
		}
	}
	return changes
}

// Now is the app's own time.
func (s *Store) Now() time.Time {
	s.lock.Lock()
	defer s.lock.Unlock()
	return s.state.Book.Now
}

// AddWebhook keeps a new webhook under the next number.
func (s *Store) AddWebhook(hook Webhook) (WebhookView, error) {
	err := s.Write(func(_ *rules.Book, state *State) error {
		state.LastWebhook++
		hook.ID = fmt.Sprintf("wh_%d", state.LastWebhook)
		state.Webhooks[hook.ID] = hook
		return nil
	})
	return hook.view(), err
}

// DropWebhook forgets one, and stops what is still on its way to it.
func (s *Store) DropWebhook(id string) error {
	err := s.Write(func(_ *rules.Book, state *State) error {
		if _, found := state.Webhooks[id]; !found {
			return rules.Refuse("not_found", "there is no webhook '%s'", id)
		}
		delete(state.Webhooks, id)
		return nil
	})
	if err == nil {
		s.sender.Stop(id)
	}
	return err
}
