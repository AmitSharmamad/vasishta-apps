package store

import (
	"bytes"
	"context"
	"encoding/json"

	"hearth/src/rules"
)

// Change is one thing that is not as it was after the last reset.
type Change struct {
	Kind   string          `json:"kind"`
	ID     string          `json:"id"`
	Change string          `json:"change"`
	Before json.RawMessage `json:"before"`
	After  json.RawMessage `json:"after"`
}

// listed is a kind's things in their order, by id.
type listed struct {
	kind   string
	ids    []string
	things map[string]json.RawMessage
}

// Changes lists them by kind and then by number; a webhook's secret is left out.
func (s *Store) Changes(ctx context.Context) ([]Change, error) {
	if err := s.enter(ctx); err != nil {
		return nil, err
	}
	defer s.leave()
	before, err := things(s.first, nil)
	if err != nil {
		return nil, err
	}
	after, err := things(s.home, s.first)
	if err != nil {
		return nil, err
	}
	found := []Change{}
	for at := range after {
		found = append(found, compared(before[at], after[at])...)
	}
	return found, nil
}

func compared(before, after listed) []Change {
	var found []Change
	for _, id := range before.ids {
		old, now := before.things[id], after.things[id]
		switch {
		case now == nil:
			found = append(found, Change{before.kind, id, "deleted", old, nil})
		case !bytes.Equal(old, now):
			found = append(found, Change{before.kind, id, "changed", old, now})
		}
	}
	for _, id := range after.ids {
		if before.things[id] == nil {
			found = append(found, Change{after.kind, id, "added", nil, after.things[id]})
		}
	}
	return found
}

// things lists everything in a home. Events and readings never change, so those that an earlier home
// already had are passed over, and the first home has none.
func things(home, earlier *rules.Home) ([]listed, error) {
	var away []*rules.ShownAway
	if home.Away != nil {
		away = append(away, home.ShowAway())
	}
	var hooks []rules.ShownWebhook
	for _, one := range home.Webhooks {
		hooks = append(hooks, one.Show())
	}
	var events []rules.Event
	var readings []rules.Reading
	if earlier != nil {
		events, readings = home.Since(earlier)
	}
	var all []listed
	var err error
	add := func(one listed, wrong error) {
		all = append(all, one)
		if wrong != nil {
			err = wrong
		}
	}
	add(list("away", away, func(*rules.ShownAway) string { return "away" }))
	add(list("device", home.KeptDevices(), func(one rules.KeptDevice) string { return one.ID }))
	add(list("command", home.Commands, func(one rules.Command) string { return one.ID }))
	add(list("rule", home.Rules, func(one rules.Rule) string { return one.ID }))
	add(list("alert", home.Alerts, func(one rules.Alert) string { return one.ID }))
	add(list("webhook", hooks, func(one rules.ShownWebhook) string { return one.ID }))
	add(list("event", events, func(one rules.Event) string { return one.ID }))
	add(list("reading", readings, func(one rules.Reading) string { return one.ID }))
	return all, err
}

func list[T any](kind string, all []T, id func(T) string) (listed, error) {
	made := listed{kind: kind, things: map[string]json.RawMessage{}}
	for _, one := range all {
		text, err := plain(one)
		if err != nil {
			return made, err
		}
		made.ids = append(made.ids, id(one))
		made.things[id(one)] = text
	}
	return made, nil
}
