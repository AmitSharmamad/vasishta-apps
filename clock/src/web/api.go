package web

import (
	_ "embed"
	"net/http"
	"strconv"
	"time"

	"clock/src/given"
	"clock/src/rules"
	"clock/src/store"
)

//go:embed openapi.json
var description []byte

type alarmList struct {
	Now      *rules.Local       `json:"now"`
	TimeZone string             `json:"time_zone"`
	Alarms   []rules.ShownAlarm `json:"alarms"`
}

type timerList struct {
	Now      *rules.Local       `json:"now"`
	TimeZone string             `json:"time_zone"`
	Timers   []rules.ShownTimer `json:"timers"`
}

type ringList struct {
	Now      *rules.Local      `json:"now"`
	TimeZone string            `json:"time_zone"`
	Rings    []rules.ShownRing `json:"rings"`
	Page     int               `json:"page"`
	More     bool              `json:"more"`
}

type moved struct {
	Now      *rules.Local      `json:"now"`
	TimeZone string            `json:"time_zone"`
	Missed   []rules.ShownRing `json:"missed"`
}

type webhook struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

// clock answers the API's calls from what is kept.
type clock struct{ store *store.Store }

// API is what the agent calls.
func API(kept *store.Store) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /openapi.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		// A caller that went away needs no file.
		_, _ = w.Write(description)
	})
	mux.Handle("/", clock{kept}.routes().handler())
	return dated(kept, exact(mux))
}

// dated makes the Date of every answer the app's own time, so that no real date contradicts the data.
func dated(kept *store.Store, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Date", kept.Now().UTC().Format(http.TimeFormat))
		next.ServeHTTP(w, r)
	})
}

func (c clock) routes() routes {
	return routes{
		"/alarms": {
			"GET":  {200, []string{"kind", "on", "q"}, c.listAlarms},
			"POST": {201, nil, c.addAlarm},
		},
		"/alarms/{id}": {
			"PATCH":  {200, nil, c.changeAlarm},
			"DELETE": {204, nil, c.deleteAlarm},
		},
		"/timers": {
			"GET":  {200, []string{"state"}, c.listTimers},
			"POST": {201, nil, c.addTimer},
		},
		"/timers/{id}": {
			"PATCH":  {200, nil, c.setTimer},
			"DELETE": {204, nil, c.deleteTimer},
		},
		"/rings":              {"GET": {200, []string{"from", "to", "state", "source_id", "page"}, c.listRings}},
		"/rings/{id}/snooze":  {"POST": {200, nil, c.snooze}},
		"/rings/{id}/dismiss": {"POST": {200, nil, c.dismiss}},
		"/time-zone":          {"PUT": {200, nil, c.moveZone}},
		"/webhooks":           {"POST": {201, nil, c.addWebhook}},
		"/webhooks/{id}":      {"DELETE": {204, nil, c.deleteWebhook}},
	}
}

func (c clock) listAlarms(a asked) (any, error) {
	kind, err := a.oneOf("kind", "alarm", "reminder")
	if err != nil {
		return nil, err
	}
	word, err := a.oneOf("on", "true", "false")
	if err != nil {
		return nil, err
	}
	var on *bool
	if word != "" {
		wanted := word == "true"
		on = &wanted
	}
	return store.Read(c.store, func(b *rules.Book) (any, error) {
		found := each(b.FindAlarms(kind, on, a.query["q"]), b.ShowAlarm)
		return alarmList{b.ShowNow(), b.TimeZone, found}, nil
	})
}

func (c clock) addAlarm(a asked) (any, error) {
	alarm, err := given.Alarm(a.body)
	if err != nil {
		return nil, err
	}
	return store.Write(c.store, func(b *rules.Book) (any, error) {
		made, err := b.AddAlarm(alarm)
		return b.ShowAlarm(made), err
	})
}

func (c clock) changeAlarm(a asked) (any, error) {
	change, err := given.AlarmChange(a.body)
	if err != nil {
		return nil, err
	}
	return c.change(a.PathValue("id"), change)
}

func (c clock) change(id string, change rules.AlarmChange) (any, error) {
	return store.Write(c.store, func(b *rules.Book) (any, error) {
		alarm, err := b.ChangeAlarm(id, change)
		return b.ShowAlarm(alarm), err
	})
}

func (c clock) deleteAlarm(a asked) (any, error) {
	return store.Write(c.store, func(b *rules.Book) (any, error) {
		return nil, b.DeleteAlarm(a.PathValue("id"))
	})
}

func (c clock) listTimers(a asked) (any, error) {
	state, err := a.oneOf("state", rules.Running, rules.Paused, rules.Done)
	if err != nil {
		return nil, err
	}
	return store.Read(c.store, func(b *rules.Book) (any, error) {
		return timerList{b.ShowNow(), b.TimeZone, each(b.FindTimers(state), b.ShowTimer)}, nil
	})
}

func (c clock) addTimer(a asked) (any, error) {
	label, seconds, err := given.Timer(a.body)
	if err != nil {
		return nil, err
	}
	return store.Write(c.store, func(b *rules.Book) (any, error) {
		return b.ShowTimer(b.AddTimer(label, seconds)), nil
	})
}

func (c clock) setTimer(a asked) (any, error) {
	state, err := given.TimerState(a.body)
	if err != nil {
		return nil, err
	}
	return store.Write(c.store, func(b *rules.Book) (any, error) {
		timer, err := b.SetTimer(a.PathValue("id"), state)
		if err != nil {
			return nil, err
		}
		return b.ShowTimer(timer), nil
	})
}

func (c clock) deleteTimer(a asked) (any, error) {
	return store.Write(c.store, func(b *rules.Book) (any, error) {
		return nil, b.DeleteTimer(a.PathValue("id"))
	})
}

func (c clock) listRings(a asked) (any, error) {
	search := rules.RingSearch{SourceID: a.query["source_id"], Page: 1}
	var err error
	search.State, err = a.oneOf("state", rules.Waiting, rules.Ringing, rules.Snoozed, rules.Dismissed, rules.Missed)
	if err != nil {
		return nil, err
	}
	if page, ok := a.query["page"]; ok {
		search.Page, err = strconv.Atoi(page)
		if err != nil || search.Page < 1 {
			return nil, rules.Refuse(rules.Malformed, "page must be a whole number from 1")
		}
	}
	if err := a.between(&search); err != nil {
		return nil, err
	}
	return store.Read(c.store, func(b *rules.Book) (any, error) {
		found, more, err := b.FindRings(search)
		return ringList{b.ShowNow(), b.TimeZone, each(found, b.ShowRing), search.Page, more}, err
	})
}

// between reads from and to: both or neither.
func (a asked) between(search *rules.RingSearch) error {
	begins, hasFrom := a.query["from"]
	ends, hasTo := a.query["to"]
	if !hasFrom && !hasTo {
		return nil
	}
	from, wrongFrom := time.Parse(time.RFC3339, begins)
	to, wrongTo := time.Parse(time.RFC3339, ends)
	if wrongFrom != nil || wrongTo != nil {
		return rules.Refuse(rules.BadRange,
			"give both from and to, each with an offset, like 2027-03-22T00:00:00+01:00, or neither; "+
				"in an address, + is written %%2B")
	}
	search.From, search.To = &from, &to
	return nil
}

func (c clock) snooze(a asked) (any, error) {
	body, err := given.Object(a.body)
	if err != nil {
		return nil, err
	}
	minutes := body.Minutes()
	if err := body.End(); err != nil {
		return nil, err
	}
	return c.snoozeRing(a.PathValue("id"), minutes)
}

func (c clock) snoozeRing(id string, minutes int) (any, error) {
	return store.Write(c.store, func(b *rules.Book) (any, error) {
		ring, err := b.Snooze(id, minutes)
		return b.ShowRing(ring), err
	})
}

// dismiss needs no body, but one with a field in it is refused.
func (c clock) dismiss(a asked) (any, error) {
	if err := a.noFields(); err != nil {
		return nil, err
	}
	return c.dismissRing(a.PathValue("id"))
}

func (c clock) dismissRing(id string) (any, error) {
	return store.Write(c.store, func(b *rules.Book) (any, error) {
		ring, err := b.Dismiss(id)
		return b.ShowRing(ring), err
	})
}

func (c clock) moveZone(a asked) (any, error) {
	body, err := given.Object(a.body)
	if err != nil {
		return nil, err
	}
	zone := body.Needed("time_zone")
	if err := body.End(); err != nil {
		return nil, err
	}
	return c.move(zone)
}

func (c clock) move(zone string) (any, error) {
	return store.Write(c.store, func(b *rules.Book) (any, error) {
		missed, err := b.Move(zone)
		return moved{b.ShowNow(), b.TimeZone, each(missed, b.ShowRing)}, err
	})
}

func (c clock) addWebhook(a asked) (any, error) {
	address, token, err := given.Webhook(a.body)
	if err != nil {
		return nil, err
	}
	return store.Write(c.store, func(b *rules.Book) (any, error) {
		hook := b.AddWebhook(address, token)
		return webhook{hook.ID, hook.URL}, nil
	})
}

func (c clock) deleteWebhook(a asked) (any, error) {
	return nil, c.store.DeleteWebhook(a.PathValue("id"))
}

// each shows every one of a list, and gives an empty list for none.
func each[T, Shown any](all []T, show func(T) Shown) []Shown {
	shown := make([]Shown, 0, len(all))
	for _, one := range all {
		shown = append(shown, show(one))
	}
	return shown
}
