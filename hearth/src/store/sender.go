package store

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"hearth/src/rules"
)

const answersWithin = 10 * time.Second

// client goes straight to an address: a transport of its own has none of the machine's proxies.
var client = &http.Client{
	Transport:     &http.Transport{IdleConnTimeout: time.Minute},
	Timeout:       answersWithin,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// lane is what a delivery waits in: first tries wait for each other at their webhook, another try for
// nobody.
func (d Delivery) lane() string {
	if d.Failed == 0 {
		return d.WebhookID
	}
	return d.ID
}

// deliver sends what is due, one after another in each lane and side by side in several.
func (s *Store) deliver(ctx context.Context) {
	busy := map[string]bool{}
	free := make(chan string)
	for {
		due, wait := s.due(ctx, busy)
		for _, one := range due {
			busy[one.lane()] = true
			go func() {
				s.deliverOne(ctx, one)
				select {
				case free <- one.lane():
				case <-ctx.Done():
				}
			}()
		}
		select {
		case <-ctx.Done():
			return
		case lane := <-free:
			delete(busy, lane)
		case <-s.wake:
		case <-time.After(wait):
		}
	}
}

// dueDelivery also holds what ends with the next reset, so that a slow address from before it holds
// up nothing after it.
type dueDelivery struct {
	Delivery
	reset context.Context
}

// due is the next delivery of each lane that is not busy, and how long until there can be another.
func (s *Store) due(ctx context.Context, busy map[string]bool) ([]dueDelivery, time.Duration) {
	if err := s.enter(ctx); err != nil {
		return nil, time.Second
	}
	defer s.leave()
	next := map[string]Delivery{}
	for _, one := range s.deliveries {
		first, ok := next[one.lane()]
		if one.State == waiting && !busy[one.lane()] && (!ok || one.NextTry.Before(first.NextTry)) {
			next[one.lane()] = one
		}
	}
	var due []dueDelivery
	now, wait := time.Now(), time.Hour
	for _, one := range next {
		if one.NextTry.After(now) {
			wait = min(wait, one.NextTry.Sub(now))
		} else {
			due = append(due, dueDelivery{one, s.reset})
		}
	}
	return due, wait
}

func (s *Store) deliverOne(ctx context.Context, one dueDelivery) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	defer context.AfterFunc(one.reset, stop)()
	try := post(ctx, one.Delivery)
	if ctx.Err() != nil {
		return
	}
	if err := s.tried(ctx, one.ID, try, true); err != nil {
		log.Printf("delivery %s was sent, but that was not saved: %v", one.ID, err)
	}
}

// post sends a delivery once. Only an answer that came whole and in time has a status.
func post(ctx context.Context, one Delivery) Try {
	now := time.Now()
	try := Try{At: now.UTC()}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, one.URL, strings.NewReader(one.Body))
	if err != nil {
		return try
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Hearth-Event", AlertRaised)
	request.Header.Set("X-Hearth-Delivery", one.ID)
	request.Header.Set("X-Hearth-Signature", Signature(one.Secret, now.Unix(), one.Body))
	answer, err := client.Do(request)
	if err != nil {
		return try
	}
	defer answer.Body.Close()
	if _, err := io.Copy(io.Discard, answer.Body); err == nil {
		try.Status = &answer.StatusCode
	}
	return try
}

// Signature signs the real time in seconds and the body as it is sent.
func Signature(secret string, at int64, body string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "%d.%s", at, body)
	return fmt.Sprintf("t=%d,v1=%s", at, hex.EncodeToString(mac.Sum(nil)))
}

// tried keeps a try. One that was the delivery's own turn also decides what comes next; a reset
// may have taken the delivery away meanwhile.
func (s *Store) tried(ctx context.Context, id string, try Try, turn bool) error {
	if err := s.enter(ctx); err != nil {
		return err
	}
	defer s.leave()
	for _, one := range s.deliveries {
		if one.ID != id {
			continue
		}
		one.Tries = append(slices.Clone(one.Tries), try)
		if turn && one.State == waiting {
			switch {
			case try.arrived():
				one.State = delivered
			case one.Failed == len(s.again):
				one.State = givenUp
			default:
				one.NextTry = time.Now().Add(s.again[one.Failed])
			}
			if !try.arrived() {
				one.Failed++
			}
		}
		return s.keep(s.kept, nil, []Delivery{one})
	}
	return nil
}

// Repeat sends the last delivery once more, with the same id.
func (s *Store) Repeat(ctx context.Context) error {
	last, err := s.last(ctx)
	if err != nil {
		return err
	}
	return s.tried(ctx, last.ID, post(ctx, last), false)
}

// SendFalse sends the last delivery with a new id and a wrong signature. It is not kept when a reset
// took the last one away meanwhile.
func (s *Store) SendFalse(ctx context.Context) error {
	last, err := s.last(ctx)
	if err != nil {
		return err
	}
	one := last
	one.ID, one.Secret, one.False = randomID(), "not "+last.Secret, true
	// The id is the first thing in the body.
	one.Body = strings.Replace(last.Body, last.ID, one.ID, 1)
	try := post(ctx, one)
	one.Tries, one.State = []Try{try}, givenUp
	if try.arrived() {
		one.State = delivered
	}
	if err := s.enter(ctx); err != nil {
		return err
	}
	defer s.leave()
	if !slices.ContainsFunc(s.deliveries, func(kept Delivery) bool { return kept.ID == last.ID }) {
		return nil
	}
	one.Place = s.lastPlace() + 1
	return s.keep(s.kept, nil, []Delivery{one})
}

// last is the delivery that was last sent for the first time.
func (s *Store) last(ctx context.Context) (Delivery, error) {
	if err := s.enter(ctx); err != nil {
		return Delivery{}, err
	}
	defer s.leave()
	var last *Delivery
	for _, one := range s.deliveries {
		if !one.False && len(one.Tries) > 0 && (last == nil || !one.Tries[0].At.Before(last.Tries[0].At)) {
			last = &one
		}
	}
	if last == nil {
		return Delivery{}, rules.Refuse(rules.NotFound, "nothing has been sent yet")
	}
	return *last, nil
}
