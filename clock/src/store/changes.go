package store

import (
	"encoding/json"

	"clock/src/rules"
)

// Change is one record that is not as it was after the last reset.
type Change struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Change string `json:"change"`
	Before any    `json:"before"`
	After  any    `json:"after"`
}

// Changes lists them by kind and then by number; a webhook's token is left out.
func (s *Store) Changes() ([]Change, error) {
	s.lock.Lock()
	first, now := s.first, s.book
	s.lock.Unlock()
	found := []Change{}
	was, is := records(first), records(now)
	for _, kind := range []string{"time_zone", "alarm", "timer", "ring", "webhook"} {
		before, after := was[kind], is[kind]
		for _, id := range append(before.ids, after.ids...) {
			old, had := before.records[id]
			current, has := after.records[id]
			delete(before.records, id)
			delete(after.records, id)
			change := "changed"
			switch {
			case !had && !has:
				continue
			case !had:
				change = "added"
			case !has:
				change = "deleted"
			}
			same, err := alike(old, current)
			if err != nil {
				return nil, err
			}
			if !same {
				found = append(found, Change{kind, id, change, old, current})
			}
		}
	}
	return found, nil
}

// listed is a kind's records by id, and the ids in their order.
type listed struct {
	ids     []string
	records map[string]any
}

func records(book rules.Book) map[string]listed {
	type zone struct {
		TimeZone string `json:"time_zone"`
	}
	type webhook struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	}
	return map[string]listed{
		"time_zone": list([]string{book.TimeZone}, func(one string) (string, any) { return "time_zone", zone{one} }),
		"alarm":     list(book.Alarms, func(one rules.Alarm) (string, any) { return one.ID, one }),
		"timer":     list(book.Timers, func(one rules.Timer) (string, any) { return one.ID, one }),
		"ring":      list(book.Rings, func(one rules.Ring) (string, any) { return one.ID, one }),
		"webhook":   list(book.Webhooks, func(one rules.Webhook) (string, any) { return one.ID, webhook{one.ID, one.URL} }),
	}
}

func list[T any](all []T, named func(T) (string, any)) listed {
	made := listed{records: map[string]any{}}
	for _, one := range all {
		id, record := named(one)
		made.ids = append(made.ids, id)
		made.records[id] = record
	}
	return made
}

func alike(one, other any) (bool, error) {
	first, err := json.Marshal(one)
	if err != nil {
		return false, err
	}
	second, err := json.Marshal(other)
	return string(first) == string(second), err
}
