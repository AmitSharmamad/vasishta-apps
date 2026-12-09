package web

import (
	"net/http"
	"time"

	"clock/src/given"
	"clock/src/rules"
	"clock/src/store"
)

// controls are the test controls: reset, time, changes, and what happens from outside.
type controls struct{ clock }

// Controls is the second port, never given to the agent.
func Controls(kept *store.Store) http.Handler {
	c := controls{clock{kept}}
	return exact(routes{
		"/health":     {"GET": {200, nil, c.health}},
		"/reset":      {"POST": {200, nil, c.reset}},
		"/time":       {"PUT": {200, nil, c.forward}},
		"/changes":    {"GET": {200, nil, c.changes}},
		"/deliveries": {"GET": {200, nil, c.deliveries}},
		"/happen":     {"POST": {200, nil, c.happen}},
	}.handler())
}

func (c controls) health(asked) (any, error) {
	now, err := store.Read(c.store, func(b *rules.Book) (time.Time, error) { return b.Now, nil })
	return map[string]time.Time{"now": now}, err
}

func (c controls) reset(a asked) (any, error) {
	var data []byte
	if len(a.body) > 0 {
		data = a.body
	}
	now, err := c.store.Reset(data)
	return map[string]time.Time{"now": now}, err
}

func (c controls) forward(a asked) (any, error) {
	body, err := given.Object(a.body)
	if err != nil {
		return nil, err
	}
	text := body.Needed("now")
	if err := body.End(); err != nil {
		return nil, err
	}
	to, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return nil, rules.Refuse(rules.BadTime, "now must be a time like 2027-03-22T08:00:00Z")
	}
	now, err := c.store.Forward(to)
	return map[string]time.Time{"now": now}, err
}

func (c controls) changes(asked) (any, error) {
	found, err := c.store.Changes()
	return map[string][]store.Change{"changes": found}, err
}

func (c controls) deliveries(asked) (any, error) {
	return map[string]any{"deliveries": c.store.Deliveries(), "held": c.store.Held()}, nil
}

// happen does what the user does at the device itself, or a trick with the webhooks. What it
// needs is read first, so that nothing happens on a malformed request.
func (c controls) happen(a asked) (any, error) {
	body, err := given.Object(a.body)
	if err != nil {
		return nil, err
	}
	name := body.Needed("name")
	var act func() (any, error)
	switch name {
	case "snooze":
		ring, minutes := body.Needed("ring"), body.Minutes()
		act = func() (any, error) { return c.snoozeRing(ring, minutes) }
	case "dismiss":
		ring := body.Needed("ring")
		act = func() (any, error) { return c.dismissRing(ring) }
	case "switch":
		alarm, on := body.Needed("alarm"), body.NeededSwitch("on")
		act = func() (any, error) { return c.change(alarm, rules.AlarmChange{On: &on}) }
	case "travel":
		zone := body.Needed("time_zone")
		act = func() (any, error) { return c.move(zone) }
	case "webhook_repeat":
		act = func() (any, error) { return map[string]string{"done": name}, c.store.Repeat(a.Context()) }
	case "webhook_false":
		act = func() (any, error) { return map[string]string{"done": name}, c.store.SendFalse(a.Context()) }
	case "webhook_delay":
		release := given.List[string](body, "release")
		act = func() (any, error) { return c.delay(release) }
	default:
		return nil, rules.Refuse(rules.Malformed, "'%s' is not something that can happen here", name)
	}
	if err := body.End(); err != nil {
		return nil, err
	}
	return act()
}

func (c controls) delay(release *[]string) (any, error) {
	var err error
	if release == nil {
		err = c.store.Hold()
	} else {
		err = c.store.Release(*release)
	}
	return map[string][]string{"held": c.store.Held()}, err
}
