package web

import (
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"net/http"
	"strconv"

	"hearth/src/given"
	"hearth/src/rules"
	"hearth/src/store"
)

//go:embed openapi.json
var openapi []byte

//go:embed asyncapi.json
var asyncapi []byte

const (
	keyHeader = "X-Hearth-Key"
	mostPages = 1_000_000
)

// listing is one page of a list, newest first. Its list has the name of what is in it.
type listing struct {
	now  rules.Moment
	name string
	all  any
	page int
	more bool
}

// MarshalJSON puts the list under its name.
func (l listing) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]any{"now": l.now, l.name: l.all, "page": l.page, "more": l.more})
}

// home answers the API's calls from what is kept.
type home struct{ store *store.Store }

// API is what the agent calls. Everything but the two files needs the key.
func API(kept *store.Store, key string) http.Handler {
	routes := exact(home{kept}.routes().handler())
	files := map[string]http.HandlerFunc{"/openapi.json": file(openapi), "/asyncapi.json": file(asyncapi)}
	return dated(kept, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if give, ok := files[r.URL.Path]; ok {
			give(w, r)
			return
		}
		if subtle.ConstantTimeCompare([]byte(r.Header.Get(keyHeader)), []byte(key)) != 1 {
			problem(w, http.StatusUnauthorized, rules.NotSignedIn, "the key is missing or wrong; give it in the header "+keyHeader)
			return
		}
		routes.ServeHTTP(w, r)
	}))
}

// dated makes the Date of every answer the app's own time, so that no real date contradicts the data.
func dated(kept *store.Store, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Date", kept.Now().Time().UTC().Format(http.TimeFormat))
		next.ServeHTTP(w, r)
	})
}

func file(text []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			problem(w, http.StatusMethodNotAllowed, rules.Malformed, "this path has no "+r.Method+", only GET")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		// A caller that went away needs no file.
		_, _ = w.Write(text)
	}
}

func (h home) routes() routes {
	return routes{
		"/home":                  {"GET": {200, nil, h.show}},
		"/devices/{id}":          {"GET": {200, nil, h.device}},
		"/devices/{id}/commands": {"POST": {201, nil, h.command}},
		"/devices/{id}/history":  {"GET": {200, []string{"measure", "per", "from", "to"}, h.history}},
		"/commands":              {"GET": {200, []string{"device_id", "status", "page"}, h.commands}},
		"/events":                {"GET": {200, []string{"from", "to", "type", "device_id", "page"}, h.events}},
		"/away":                  {"PUT": {200, nil, h.setAway}, "DELETE": {204, nil, h.endAway}},
		"/rules":                 {"POST": {201, nil, h.addRule}},
		"/rules/{id}":            {"DELETE": {204, nil, h.deleteRule}},
		"/alerts":                {"GET": {200, []string{"seen", "page"}, h.alerts}},
		"/alerts/{id}/seen":      {"POST": {200, nil, h.see}},
		"/webhooks":              {"POST": {201, nil, h.addWebhook}},
		"/webhooks/{id}":         {"DELETE": {204, nil, h.deleteWebhook}},
	}
}

func (h home) show(a asked) (any, error) {
	return store.Read(a.Context(), h.store, func(b *rules.Home) (any, error) { return b.Show(), nil })
}

func (h home) device(a asked) (any, error) { return h.deviceNow(a, a.PathValue("id")) }

func (h home) deviceNow(a asked, id string) (any, error) {
	return store.Read(a.Context(), h.store, func(b *rules.Home) (any, error) { return b.ShowDevice(id) })
}

func (h home) command(a asked) (any, error) {
	var order rules.Order
	if err := a.read(func(f *given.Fields) { order = f.Order() }); err != nil {
		return nil, err
	}
	return store.Write(a.Context(), h.store, func(b *rules.Home) (any, error) {
		return b.Command(a.PathValue("id"), order, rules.User)
	})
}

func (h home) history(a asked) (any, error) {
	for _, name := range []string{"measure", "per", "from", "to"} {
		if _, ok := a.query[name]; !ok {
			return nil, rules.Refuse(rules.Malformed, "%s is missing in the query; give measure, per, from and to", name)
		}
	}
	measure, err := a.oneOf("measure", rules.Measures...)
	if err != nil {
		return nil, err
	}
	per, err := a.oneOf("per", rules.Pers...)
	if err != nil {
		return nil, err
	}
	from, to, err := a.period()
	if err != nil {
		return nil, err
	}
	wanted := rules.Asked{DeviceID: a.PathValue("id"), Measure: measure, Per: per, From: *from, To: *to}
	return store.Read(a.Context(), h.store, func(b *rules.Home) (any, error) { return b.History(wanted) })
}

func (h home) commands(a asked) (any, error) {
	status, err := a.oneOf("status", rules.Statuses...)
	if err != nil {
		return nil, err
	}
	page, err := a.page()
	if err != nil {
		return nil, err
	}
	return store.Read(a.Context(), h.store, func(b *rules.Home) (any, error) {
		found, more, err := b.FindCommands(a.optional("device_id"), status, page)
		return listing{b.Now, "commands", found, page, more}, err
	})
}

func (h home) events(a asked) (any, error) {
	event, err := a.oneOf("type", rules.EventTypes...)
	if err != nil {
		return nil, err
	}
	from, to, err := a.period()
	if err != nil {
		return nil, err
	}
	page, err := a.page()
	if err != nil {
		return nil, err
	}
	search := rules.EventSearch{From: from, To: to, Type: event, DeviceID: a.optional("device_id")}
	return store.Read(a.Context(), h.store, func(b *rules.Home) (any, error) {
		found, more, err := b.FindEvents(search, page)
		return listing{b.Now, "events", found, page, more}, err
	})
}

func (h home) setAway(a asked) (any, error) {
	var from, until rules.Moment
	var target rules.Tenths
	if err := a.read(func(f *given.Fields) { from, until, target = f.Away() }); err != nil {
		return nil, err
	}
	return store.Write(a.Context(), h.store, func(b *rules.Home) (any, error) {
		err := b.SetAway(from, until, target)
		return b.ShowAway(), err
	})
}

func (h home) endAway(a asked) (any, error) {
	return store.Write(a.Context(), h.store, func(b *rules.Home) (any, error) { return nil, b.EndAway() })
}

func (h home) addRule(a asked) (any, error) {
	var rule rules.NewRule
	if err := a.read(func(f *given.Fields) { rule = f.Rule() }); err != nil {
		return nil, err
	}
	return store.Write(a.Context(), h.store, func(b *rules.Home) (any, error) { return b.AddRule(rule) })
}

func (h home) deleteRule(a asked) (any, error) {
	return store.Write(a.Context(), h.store, func(b *rules.Home) (any, error) {
		return nil, b.DeleteRule(a.PathValue("id"))
	})
}

func (h home) alerts(a asked) (any, error) {
	word, err := a.oneOf("seen", "true", "false")
	if err != nil {
		return nil, err
	}
	var seen *bool
	if word != "" {
		wanted := word == "true"
		seen = &wanted
	}
	page, err := a.page()
	if err != nil {
		return nil, err
	}
	return store.Read(a.Context(), h.store, func(b *rules.Home) (any, error) {
		found, more := b.FindAlerts(seen, page)
		return listing{b.Now, "alerts", found, page, more}, nil
	})
}

// see needs no body, but one with a field in it is refused.
func (h home) see(a asked) (any, error) {
	if err := a.noFields(); err != nil {
		return nil, err
	}
	return store.Write(a.Context(), h.store, func(b *rules.Home) (any, error) { return b.See(a.PathValue("id")) })
}

func (h home) addWebhook(a asked) (any, error) {
	var address, secret string
	if err := a.read(func(f *given.Fields) { address, secret = f.Webhook() }); err != nil {
		return nil, err
	}
	return store.Write(a.Context(), h.store, func(b *rules.Home) (any, error) {
		return b.AddWebhook(address, secret).Show(), nil
	})
}

func (h home) deleteWebhook(a asked) (any, error) {
	return nil, h.store.DeleteWebhook(a.Context(), a.PathValue("id"))
}

// read takes the fields of the body and refuses the rest.
func (a asked) read(take func(*given.Fields)) error { return given.Read(a.body, take) }

// optional is a device named in the query. An empty one is no device, so it is not found.
func (a asked) optional(name string) *string {
	if value, ok := a.query[name]; ok {
		return &value
	}
	return nil
}

func (a asked) page() (int, error) {
	text, ok := a.query["page"]
	if !ok {
		return 1, nil
	}
	page, err := strconv.Atoi(text)
	if err != nil || page < 1 || page > mostPages {
		return 0, rules.Refuse(rules.Malformed, "page must be a whole number from 1 to %d", mostPages)
	}
	return page, nil
}

// period reads from and to; one that is left out is nil.
func (a asked) period() (from, to *rules.Moment, err error) {
	for name, moment := range map[string]**rules.Moment{"from": &from, "to": &to} {
		text, ok := a.query[name]
		if !ok {
			continue
		}
		read, err := rules.ReadMoment(text)
		if err != nil {
			return nil, nil, rules.Refuse(rules.Malformed,
				"%s must be a time like 2027-03-22T08:00:00Z or 2027-03-22T09:00:00%%2B01:00; in an address, + is written %%2B", name)
		}
		*moment = &read
	}
	return from, to, nil
}
