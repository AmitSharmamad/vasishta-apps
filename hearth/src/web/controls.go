package web

import (
	"net/http"
	"time"

	"hearth/src/given"
	"hearth/src/rules"
	"hearth/src/store"
)

// controls are the test controls: reset, time, changes, and what happens from outside.
type controls struct{ home }

// Controls is the second port, never given to the agent.
func Controls(kept *store.Store) http.Handler {
	c := controls{home{kept}}
	return exact(routes{
		"/health":     {"GET": {200, nil, c.health}},
		"/reset":      {"POST": {200, nil, c.reset}},
		"/time":       {"PUT": {200, nil, c.forward}},
		"/changes":    {"GET": {200, nil, c.changes}},
		"/deliveries": {"GET": {200, nil, c.deliveries}},
		"/happen":     {"POST": {200, nil, c.happen}},
	}.handler())
}

// utc is how every app's controls write the time.
func utc(now rules.Moment, err error) (any, error) {
	return map[string]time.Time{"now": now.Time().UTC()}, err
}

func (c controls) health(a asked) (any, error) {
	return utc(store.Read(a.Context(), c.store, func(b *rules.Home) (rules.Moment, error) { return b.Now, nil }))
}

func (c controls) reset(a asked) (any, error) {
	var data []byte
	if len(a.body) > 0 {
		data = a.body
	}
	return utc(c.store.Reset(a.Context(), data))
}

func (c controls) forward(a asked) (any, error) {
	var text string
	if err := a.read(func(f *given.Fields) { text = f.Needed("now") }); err != nil {
		return nil, err
	}
	to, err := rules.ReadGoal(text)
	if err != nil {
		return nil, err
	}
	return utc(store.Write(a.Context(), c.store, func(b *rules.Home) (rules.Moment, error) { return to, b.Forward(to) }))
}

func (c controls) changes(a asked) (any, error) {
	found, err := c.store.Changes(a.Context())
	return map[string][]store.Change{"changes": found}, err
}

func (c controls) deliveries(a asked) (any, error) { return c.store.Deliveries(a.Context()) }

// happen does what happens at a device itself, or a trick with the webhooks. What it needs is read
// first, so that nothing happens on a malformed request.
func (c controls) happen(a asked) (any, error) {
	var act func() (any, error)
	err := a.read(func(f *given.Fields) {
		switch name := f.Needed("name"); name {
		case "webhook_repeat":
			act = func() (any, error) { return done(name), c.store.Repeat(a.Context()) }
		case "webhook_false":
			act = func() (any, error) { return done(name), c.store.SendFalse(a.Context()) }
		case "webhook_delay":
			release := given.List[string](f, "release")
			act = func() (any, error) { return c.delay(a, release) }
		default:
			happening := f.Happening(name)
			act = func() (any, error) { return c.happening(a, happening) }
		}
	})
	if err != nil {
		return nil, err
	}
	return act()
}

func done(name string) map[string]string { return map[string]string{"done": name} }

func (c controls) happening(a asked, what rules.Happening) (any, error) {
	return store.Write(a.Context(), c.store, func(b *rules.Home) (any, error) {
		if err := b.Happen(what); err != nil {
			return nil, err
		}
		device, err := b.ShowDevice(what.DeviceID)
		return map[string]rules.ShownDevice{"device": device}, err
	})
}

func (c controls) delay(a asked, release *[]string) (any, error) {
	var held []string
	var err error
	if release == nil {
		held, err = c.store.Hold(a.Context())
	} else {
		held, err = c.store.Release(a.Context(), *release)
	}
	return map[string][]string{"held": held}, err
}
