// Package web is the clock over HTTP: the API, and the test controls on a port of their own.
package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"maps"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"clock/src/given"
	"clock/src/rules"
)

// largest is the most a request may hold.
const largest = 16 << 20

var statuses = map[rules.Code]int{
	rules.Malformed:     http.StatusBadRequest,
	rules.NotFound:      http.StatusNotFound,
	rules.NotRinging:    http.StatusConflict,
	rules.SnoozeLimit:   http.StatusConflict,
	rules.TimerDone:     http.StatusConflict,
	rules.NothingToSkip: http.StatusConflict,
	rules.BadTime:       http.StatusUnprocessableEntity,
	rules.BadRepeat:     http.StatusUnprocessableEntity,
	rules.NothingAhead:  http.StatusUnprocessableEntity,
	rules.BadRange:      http.StatusUnprocessableEntity,
}

// asked is a request with its body read and its query checked for unknown names.
type asked struct {
	*http.Request
	body  []byte
	query map[string]string
}

// operation is what one method on one path does. Its answer goes out with the status, and a nil
// one as 204.
type operation struct {
	status int
	query  []string
	act    func(asked) (any, error)
}

// routes is each path with its methods.
type routes map[string]map[string]operation

func (all routes) handler() http.Handler {
	mux := http.NewServeMux()
	for path, methods := range all {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			found, ok := methods[r.Method]
			if !ok {
				problem(w, http.StatusMethodNotAllowed, rules.Malformed, "this path has no "+r.Method+
					", only "+strings.Join(slices.Sorted(maps.Keys(methods)), " and "))
				return
			}
			found.serve(w, r)
		})
	}
	mux.HandleFunc("/", noPath)
	return mux
}

func noPath(w http.ResponseWriter, _ *http.Request) {
	problem(w, http.StatusNotFound, rules.NotFound, "there is no such path")
}

// exact refuses a path like //alarms. The mux would redirect it, and a client that follows makes a
// GET of a POST.
func exact(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if path.Clean(r.URL.Path) != r.URL.Path {
			noPath(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (o operation) serve(w http.ResponseWriter, r *http.Request) {
	answer, err := o.run(w, r)
	var refused *rules.Refused
	switch {
	case errors.As(err, &refused):
		problem(w, statuses[refused.Code], refused.Code, refused.Message)
	case err != nil:
		log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
		problem(w, http.StatusInternalServerError, "internal", "something went wrong; try again")
	case answer == nil:
		w.WriteHeader(http.StatusNoContent)
	default:
		write(w, o.status, answer)
	}
}

func (o operation) run(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, largest))
	if err != nil {
		return nil, rules.Refuse(rules.Malformed, "the body can't be read or is too large")
	}
	query, err := queried(r.URL.RawQuery, o.query)
	if err != nil {
		return nil, err
	}
	a := asked{r, bytes.TrimSpace(body), query}
	if r.Method == http.MethodGet || r.Method == http.MethodDelete {
		if err := a.noFields(); err != nil {
			return nil, err
		}
	}
	return o.act(a)
}

// noFields refuses a body with a field in it where none is needed.
func (a asked) noFields() error {
	if len(a.body) == 0 {
		return nil
	}
	body, err := given.Object(a.body)
	if err != nil {
		return err
	}
	return body.End()
}

func queried(raw string, known []string) (map[string]string, error) {
	values, err := url.ParseQuery(raw)
	if err != nil {
		return nil, rules.Refuse(rules.Malformed, "the query can't be read")
	}
	query := map[string]string{}
	for name, given := range values {
		if !slices.Contains(known, name) {
			return nil, rules.Refuse(rules.Malformed, "'%s' is not a query parameter here", name)
		}
		if len(given) != 1 {
			return nil, rules.Refuse(rules.Malformed, "give %s once", name)
		}
		if !utf8.ValidString(given[0]) {
			return nil, rules.Refuse(rules.Malformed, "%s is not in UTF-8; write é as %%C3%%A9", name)
		}
		query[name] = given[0]
	}
	return query, nil
}

// oneOf reads a query parameter that takes a few words; left out, it is empty.
func (a asked) oneOf(name string, words ...string) (string, error) {
	word, ok := a.query[name]
	if ok && !slices.Contains(words, word) {
		return "", rules.Refuse(rules.Malformed, "%s must be one of %v, not '%s'", name, words, word)
	}
	return word, nil
}

func problem(w http.ResponseWriter, status int, code rules.Code, message string) {
	type fault struct {
		Code    rules.Code `json:"code"`
		Message string     `json:"message"`
		Details struct{}   `json:"details"`
	}
	write(w, status, map[string]fault{"error": {Code: code, Message: message}})
}

func write(w http.ResponseWriter, status int, answer any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	out := json.NewEncoder(w)
	out.SetEscapeHTML(false)
	if err := out.Encode(answer); err != nil {
		log.Printf("an answer was not sent: %v", err)
	}
}
