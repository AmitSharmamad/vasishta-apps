package app

import (
	_ "embed"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"skylark/src/rules"
	"skylark/src/signature"
)

//go:embed openapi.json
var apiText []byte

var apiFile = must(Read(apiText))

func must(file *File, err error) *File {
	if err != nil {
		panic(err)
	}
	return file
}

const largest = 1 << 20

var statuses = map[string]int{
	"malformed":         http.StatusBadRequest,
	"not_signed_in":     http.StatusUnauthorized,
	"not_found":         http.StatusNotFound,
	"request_id_used":   http.StatusConflict,
	"offer_expired":     http.StatusConflict,
	"sold_out":          http.StatusConflict,
	"closed":            http.StatusConflict,
	"not_held":          http.StatusConflict,
	"not_confirmed":     http.StatusConflict,
	"already_cancelled": http.StatusConflict,
	"hold_expired":      http.StatusConflict,
	"bad_place":         http.StatusUnprocessableEntity,
	"bad_day":           http.StatusUnprocessableEntity,
	"bad_guests":        http.StatusUnprocessableEntity,
	"bad_travellers":    http.StatusUnprocessableEntity,
	"bad_payment":       http.StatusUnprocessableEntity,
	"wrong_offer":       http.StatusUnprocessableEntity,
	"wrong_kind":        http.StatusUnprocessableEntity,
	"not_changeable":    http.StatusUnprocessableEntity,
}

func reply(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if value == nil {
		return
	}
	if _, err := w.Write(asJSON(value)); err != nil {
		log.Print(err)
	}
}

func refuse(w http.ResponseWriter, err error) {
	var refused *rules.Refused
	if !errors.As(err, &refused) {
		log.Print(err)
		reply(w, http.StatusInternalServerError, map[string]any{"error": rules.Refuse("broken", "Skylark failed; nothing was changed")})
		return
	}
	reply(w, statuses[refused.Code], map[string]any{"error": refused})
}

// asked is one request whose shape is good.
type asked struct {
	id    string
	query map[string]string
	body  []byte
	// schema is what the body was promised to be.
	schema *Schema
}

// read puts the body into a value, once it fits the API file.
func (a asked) read(into any) error { return apiFile.Take(a.body, a.schema, into) }

type call func(asked) (any, error)

type api struct {
	store *Store
	key   signature.Key
	real  func() time.Time
	mux   *http.ServeMux
}

// newAPI is what the agent calls, with the sign-in in front of it.
func newAPI(store *Store, key signature.Key, real func() time.Time) http.Handler {
	a := &api{store: store, key: key, real: real, mux: http.NewServeMux()}
	a.add("POST /flight-searches", http.StatusAccepted, a.findFlights)
	a.add("POST /hotel-searches", http.StatusAccepted, a.findHotels)
	a.add("POST /change-searches", http.StatusAccepted, a.findChanges)
	a.add("GET /searches/{id}", http.StatusOK, a.search)
	a.add("POST /bookings", http.StatusCreated, a.create)
	a.add("GET /bookings", http.StatusOK, a.list)
	a.add("GET /bookings/{id}", http.StatusOK, a.get)
	a.add("POST /bookings/{id}/confirm", http.StatusOK, a.confirm)
	a.add("POST /bookings/{id}/change", http.StatusOK, a.change)
	a.add("POST /bookings/{id}/cancel", http.StatusOK, a.cancel)
	a.add("POST /webhooks", http.StatusCreated, a.addWebhook)
	a.add("DELETE /webhooks/{id}", http.StatusNoContent, a.dropWebhook)
	a.mux.HandleFunc("GET /openapi.json", describe)
	return a
}

// add serves a call under the shape that the API file gives for it.
func (a *api) add(pattern string, status int, act call) {
	method, path, _ := strings.Cut(pattern, " ")
	operation := apiFile.Paths[path][strings.ToLower(method)]
	a.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			refuse(w, err)
			return
		}
		given, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil {
			refuse(w, rules.Refuse("malformed", "the query can't be read: %s", err))
			return
		}
		query, err := apiFile.Query(operation, given)
		if err != nil {
			refuse(w, err)
			return
		}
		wanted := asked{id: r.PathValue("id"), query: query, body: body, schema: operation.RequestBody.Schema()}
		if operation.RequestBody == nil {
			if err := wanted.read(&struct{}{}); err != nil {
				refuse(w, err)
				return
			}
		}
		answer, err := act(wanted)
		if err != nil {
			refuse(w, err)
			return
		}
		reply(w, status, answer)
	})
}

// describe gives the API file.
func describe(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if _, err := w.Write(apiText); err != nil {
		log.Print(err)
	}
}

// ServeHTTP checks the signature, then the path, then leaves the rest to the call.
func (a *api) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// The Date is the app's own time, so that no real date contradicts the data.
	w.Header().Set("Date", a.store.Now().UTC().Format(http.TimeFormat))
	if r.URL.Path == "/openapi.json" && r.Method == http.MethodGet {
		describe(w, r)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, largest))
	if err != nil {
		refuse(w, rules.Refuse("not_signed_in", "the body did not arrive whole or is over %d bytes, so its signature can't be checked; send a smaller one", largest))
		return
	}
	if err := a.key.Check(r, body, a.real()); err != nil {
		refuse(w, rules.Refuse("not_signed_in", "sign the request with AWS Signature Version 4, service %s, region %s: %s", a.key.Service, a.key.Region, err))
		return
	}
	r.Body = io.NopCloser(strings.NewReader(string(body)))
	serve(a.mux, w, r)
}

// serve answers a path or method that is not there in the one error shape. A path with empty or
// dotted parts is not there either; the mux alone would send the caller on to another one.
func serve(mux *http.ServeMux, w http.ResponseWriter, r *http.Request) {
	missing, pattern := mux.Handler(r)
	if pattern != "" && r.URL.Path == path.Clean(r.URL.Path) {
		mux.ServeHTTP(w, r)
		return
	}
	seen := &statusOnly{header: http.Header{}}
	missing.ServeHTTP(seen, r)
	if seen.status == http.StatusMethodNotAllowed {
		w.Header().Set("Allow", seen.header.Get("Allow"))
		reply(w, seen.status, map[string]any{"error": rules.Refuse("malformed", "this path has no method %s", r.Method)})
		return
	}
	refuse(w, rules.Refuse("not_found", "there is no path %s", r.URL.Path))
}

// statusOnly keeps the status of an answer and drops its text.
type statusOnly struct {
	header http.Header
	status int
}

func (s *statusOnly) Header() http.Header            { return s.header }
func (s *statusOnly) WriteHeader(status int)         { s.status = status }
func (s *statusOnly) Write(text []byte) (int, error) { return len(text), nil }

// started reads what is asked and starts a search for it.
func started[Asked any](a *api, r asked, find func(*rules.Book, Asked) (*rules.Search, error)) (any, error) {
	var wanted Asked
	if err := r.read(&wanted); err != nil {
		return nil, err
	}
	return a.store.Search(func(book *rules.Book) (*rules.Search, error) { return find(book, wanted) })
}

func (a *api) findFlights(r asked) (any, error) { return started(a, r, (*rules.Book).FindFlights) }
func (a *api) findHotels(r asked) (any, error)  { return started(a, r, (*rules.Book).FindHotels) }
func (a *api) findChanges(r asked) (any, error) { return started(a, r, (*rules.Book).FindChanges) }

func (a *api) search(r asked) (any, error) {
	var view rules.SearchView
	err := a.store.Read(func(book *rules.Book) (err error) {
		view, err = book.Search(r.id)
		return err
	})
	return view, err
}

func (a *api) get(r asked) (any, error) {
	var view rules.BookingView
	err := a.store.Read(func(book *rules.Book) (err error) {
		view, err = book.Get(r.id)
		return err
	})
	return view, err
}

func (a *api) list(r asked) (any, error) {
	var views []rules.BookingView
	err := a.store.Read(func(book *rules.Book) error {
		views = book.List(r.query["kind"], r.query["status"])
		return nil
	})
	return map[string]any{"bookings": views}, err
}

// booking makes one change to a booking and gives it back.
func (a *api) booking(act func(*rules.Book) (rules.BookingView, error)) (any, error) {
	var view rules.BookingView
	err := a.store.Write(func(book *rules.Book, _ *State) (err error) {
		view, err = act(book)
		return err
	})
	return view, err
}

func (a *api) create(r asked) (any, error) {
	var wanted rules.NewBooking
	if err := r.read(&wanted); err != nil {
		return nil, err
	}
	return a.booking(func(book *rules.Book) (rules.BookingView, error) { return book.Create(wanted) })
}

func (a *api) confirm(r asked) (any, error) {
	var wanted struct {
		Payment string `json:"payment"`
	}
	if err := r.read(&wanted); err != nil {
		return nil, err
	}
	return a.booking(func(book *rules.Book) (rules.BookingView, error) { return book.Confirm(r.id, wanted.Payment) })
}

func (a *api) change(r asked) (any, error) {
	var wanted rules.NewChange
	if err := r.read(&wanted); err != nil {
		return nil, err
	}
	return a.booking(func(book *rules.Book) (rules.BookingView, error) { return book.Change(r.id, wanted) })
}

func (a *api) cancel(r asked) (any, error) {
	return a.booking(func(book *rules.Book) (rules.BookingView, error) { return book.Cancel(r.id) })
}

func (a *api) addWebhook(r asked) (any, error) {
	var hook Webhook
	if err := r.read(&hook); err != nil {
		return nil, err
	}
	if !strings.HasPrefix(hook.URL, "http://") && !strings.HasPrefix(hook.URL, "https://") {
		return nil, rules.Refuse("malformed", "url: give a web address starting with http:// or https://")
	}
	return a.store.AddWebhook(hook)
}

func (a *api) dropWebhook(r asked) (any, error) { return nil, a.store.DropWebhook(r.id) }
