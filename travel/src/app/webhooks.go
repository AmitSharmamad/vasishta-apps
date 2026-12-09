package app

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"

	"skylark/src/rules"
)

const answerWithin = 10 * time.Second

// Webhook is an address that asked to be told.
type Webhook struct {
	ID     string   `json:"id"`
	URL    string   `json:"url"`
	Secret string   `json:"secret"`
	Events []string `json:"events"`
}

// WebhookView is a webhook without its secret.
type WebhookView struct {
	ID     string   `json:"id"`
	URL    string   `json:"url"`
	Events []string `json:"events"`
}

func (w Webhook) view() WebhookView { return WebhookView{ID: w.ID, URL: w.URL, Events: w.Events} }

func shown(hooks map[string]Webhook) map[string]WebhookView {
	views := map[string]WebhookView{}
	for id, hook := range hooks {
		views[id] = hook.view()
	}
	return views
}

// Try is one time a delivery was sent; the status is null when no answer came.
type Try struct {
	At     time.Time `json:"at"`
	Status *int      `json:"status"`
}

// Delivery is one notice on its way to one address.
type Delivery struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Webhook string `json:"webhook"`
	URL     string `json:"url"`
	// State is held, waiting, delivered, given_up, stopped when its webhook was deleted, or false
	// for one signed with a wrong secret.
	State  string `json:"state"`
	Tries  []Try  `json:"tries"`
	secret string
	body   []byte
	// failed counts the tries that decide about the next one; a repeat from outside is not one.
	failed int
}

// Sender sends deliveries one by one, and each that fails again after the waits given.
type Sender struct {
	lock  sync.Mutex
	real  func() time.Time
	again []time.Duration
	newID func() string
	all   []*Delivery
	queue []*Delivery
	// last is the newest one that went out, false ones left aside.
	last    *Delivery
	holding bool
	sending bool
	client  http.Client
	// until ends with the next reset, and forget ends it: a try on its way would hold up what comes after.
	until  context.Context
	forget context.CancelFunc
}

// NewSender has nothing to send yet.
func NewSender(real func() time.Time, again []time.Duration, newID func() string) *Sender {
	until, forget := context.WithCancel(context.Background())
	// The machine's proxy may not reach the address, and its answer would count as the address's own.
	direct := http.DefaultTransport.(*http.Transport).Clone()
	direct.Proxy = nil
	return &Sender{
		real: real, again: again, newID: newID,
		client: http.Client{Transport: direct, Timeout: answerWithin, CheckRedirect: stay},
		until:  until, forget: forget,
	}
}

// stay takes a redirect as the answer, which is no 2xx.
func stay(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// Tell makes one delivery for each webhook that wants this type.
func (s *Sender) Tell(hooks map[string]Webhook, notice rules.Notice) {
	s.lock.Lock()
	defer s.lock.Unlock()
	for _, id := range slices.SortedFunc(maps.Keys(hooks), byLengthThenText) {
		hook := hooks[id]
		if !slices.Contains(hook.Events, notice.Type) {
			continue
		}
		one := s.add(hook.ID, hook.URL, hook.Secret, notice.Type)
		one.body = asJSON(struct {
			ID string `json:"id"`
			rules.Notice
		}{one.ID, notice})
		if s.holding {
			one.State = "held"
		} else {
			s.send(one)
		}
	}
}

// RandomID never comes again, not after a reset or a restart either, so that a receiver that drops
// repeats never drops a new event.
func RandomID() string {
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		panic(err)
	}
	return "del_" + hex.EncodeToString(random)
}

func (s *Sender) add(hook, url, secret, kind string) *Delivery {
	one := &Delivery{
		ID: s.newID(), Type: kind, Webhook: hook, URL: url,
		State: "waiting", Tries: []Try{}, secret: secret,
	}
	s.all = append(s.all, one)
	return one
}

// send puts a delivery in the line, and starts the line if it stands still.
func (s *Sender) send(one *Delivery) {
	s.queue = append(s.queue, one)
	if !s.sending {
		s.sending = true
		go s.run()
	}
}

func (s *Sender) run() {
	s.lock.Lock()
	defer s.lock.Unlock()
	for len(s.queue) > 0 {
		one := s.queue[0]
		s.queue = s.queue[1:]
		if one.State != "waiting" || s.post(one) || one.State != "waiting" {
			continue
		}
		if one.failed < len(s.again) {
			time.AfterFunc(s.again[one.failed], func() { s.retry(one) })
		} else {
			one.State = "given_up"
		}
		one.failed++
	}
	s.sending = false
}

// retry sends a delivery again, unless it arrived meanwhile or a reset has forgotten it.
func (s *Sender) retry(one *Delivery) {
	s.lock.Lock()
	defer s.lock.Unlock()
	if one.State == "waiting" && slices.Contains(s.all, one) {
		s.send(one)
	}
}

// post tries once, with the lock open while it waits for the answer.
func (s *Sender) post(one *Delivery) bool {
	at, until := s.real(), s.until
	if one.State != "false" {
		s.last = one
	}
	s.lock.Unlock()
	status := s.answer(until, one, at)
	s.lock.Lock()
	one.Tries = append(one.Tries, Try{At: at.UTC(), Status: status})
	good := status != nil && *status >= 200 && *status < 300
	if good && one.State != "false" {
		one.State = "delivered"
	}
	return good
}

func (s *Sender) answer(until context.Context, one *Delivery, at time.Time) *int {
	request, err := http.NewRequestWithContext(until, http.MethodPost, one.URL, bytes.NewReader(one.body))
	if err != nil {
		return nil
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Skylark-Event", one.Type)
	request.Header.Set("X-Skylark-Delivery", one.ID)
	request.Header.Set("X-Skylark-Signature", Proof(one.secret, at, one.body))
	answer, err := s.client.Do(request)
	if err != nil {
		return nil
	}
	if err := answer.Body.Close(); err != nil {
		return nil
	}
	return &answer.StatusCode
}

// Proof signs the real time and the raw body.
func Proof(secret string, at time.Time, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "%d.%s", at.Unix(), body)
	return fmt.Sprintf("t=%d,v1=%s", at.Unix(), hex.EncodeToString(mac.Sum(nil)))
}

// Hold keeps deliveries back from now on.
func (s *Sender) Hold() {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.holding = true
}

// Release sends what was held, those named first and in that order, and ends the holding.
func (s *Sender) Release(order []string) error {
	s.lock.Lock()
	defer s.lock.Unlock()
	going := []*Delivery{}
	for _, id := range order {
		at := slices.IndexFunc(s.all, func(one *Delivery) bool { return one.ID == id && one.State == "held" })
		if at < 0 || slices.Contains(going, s.all[at]) {
			return rules.Refuse("not_found", "no delivery '%s' is held, or it is named twice", id)
		}
		going = append(going, s.all[at])
	}
	for _, one := range s.all {
		if one.State == "held" && !slices.Contains(going, one) {
			going = append(going, one)
		}
	}
	s.holding = false
	for _, one := range going {
		one.State = "waiting"
		s.send(one)
	}
	return nil
}

// Repeat sends the last delivery once more.
func (s *Sender) Repeat() error {
	s.lock.Lock()
	defer s.lock.Unlock()
	if s.last == nil {
		return nothingYet()
	}
	s.post(s.last)
	return nil
}

func nothingYet() error { return rules.Refuse("not_found", "nothing has been delivered yet") }

// Lie sends the last delivery's body under a new id, signed with a wrong secret.
func (s *Sender) Lie() error {
	s.lock.Lock()
	defer s.lock.Unlock()
	if s.last == nil {
		return nothingYet()
	}
	one := s.add(s.last.Webhook, s.last.URL, "not "+s.last.secret, s.last.Type)
	one.body, one.State = s.last.body, "false"
	s.post(one)
	return nil
}

// Log is every delivery so far, oldest first.
func (s *Sender) Log() []Delivery {
	s.lock.Lock()
	defer s.lock.Unlock()
	log := []Delivery{}
	for _, one := range s.all {
		entry := *one
		entry.Tries = slices.Clone(one.Tries)
		log = append(log, entry)
	}
	return log
}

// Stop ends what is held or waiting for a webhook that was deleted.
func (s *Sender) Stop(webhook string) {
	s.lock.Lock()
	defer s.lock.Unlock()
	for _, one := range s.all {
		if one.Webhook == webhook && (one.State == "held" || one.State == "waiting") {
			one.State = "stopped"
		}
	}
}

// Clear forgets everything, what is on its way or waits for another try too.
func (s *Sender) Clear() {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.forget()
	s.until, s.forget = context.WithCancel(context.Background())
	s.all, s.queue, s.last, s.holding = nil, nil, nil, false
}
