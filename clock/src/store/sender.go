package store

import (
	"context"
	"io"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"clock/src/rules"
)

const (
	answersWithin = 5 * time.Second
	wrongToken    = "not-the-token"
)

// client goes straight to an address: a transport of its own has none of the machine's proxies.
var client = &http.Client{
	Transport:     &http.Transport{IdleConnTimeout: time.Minute},
	Timeout:       answersWithin,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Send delivers until it is told to stop, one after another.
func (s *Store) Send(ctx context.Context) {
	for {
		turn, stop := context.WithCancel(ctx)
		one, wait := s.due(time.Now(), stop)
		if one == nil {
			stop()
			select {
			case <-ctx.Done():
				return
			case <-s.wake:
			case <-time.After(wait):
			}
			continue
		}
		try := post(turn, *one)
		stop()
		if ctx.Err() != nil {
			return
		}
		if err := s.tried(one.ID, try, true); err != nil {
			log.Printf("delivery %s was sent, but that was not saved: %v", one.ID, err)
			return
		}
	}
}

// due is the delivery whose turn it is, or how long until there can be one. A reset calls stop, so
// that a slow address from before it holds up nothing after it.
func (s *Store) due(now time.Time, stop context.CancelFunc) (*Delivery, time.Duration) {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.stop = stop
	var next *Delivery
	for _, one := range s.deliveries {
		if one.State == waiting && (next == nil || one.NextTry.Before(next.NextTry)) {
			next = &one
		}
	}
	if next == nil {
		return nil, time.Hour
	}
	if next.NextTry.After(now) {
		return nil, next.NextTry.Sub(now)
	}
	return next, 0
}

// post sends a delivery once. Only an answer that came whole and in time has a status.
func post(ctx context.Context, one Delivery) Try {
	try := Try{At: time.Now().UTC()}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, one.URL, strings.NewReader(one.Body))
	if err != nil {
		return try
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Clock-Token", one.Token)
	request.Header.Set("X-Clock-Event", RingStarted)
	request.Header.Set("X-Clock-Delivery", one.ID)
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

// tried keeps a try. One that was the delivery's own turn also decides what comes next; a reset
// may have taken the delivery away meanwhile.
func (s *Store) tried(id string, try Try, turn bool) error {
	s.lock.Lock()
	defer s.lock.Unlock()
	for _, one := range s.deliveries {
		if one.ID != id {
			continue
		}
		one.Tries = append(one.Tries[:len(one.Tries):len(one.Tries)], try)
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
		return s.keepDeliveries(one)
	}
	return nil
}

// Repeat sends the last delivery once more, with the same id.
func (s *Store) Repeat(ctx context.Context) error {
	last, err := s.last()
	if err != nil {
		return err
	}
	return s.tried(last.ID, post(ctx, last), false)
}

// SendFalse sends the last delivery with a new id and a token that is wrong. It is not kept when a
// reset took the last one away meanwhile.
func (s *Store) SendFalse(ctx context.Context) error {
	last, err := s.last()
	if err != nil {
		return err
	}
	one := last
	one.ID, one.Token, one.False = randomID(), wrongToken, true
	try := post(ctx, one)
	one.Tries, one.State = []Try{try}, givenUp
	if try.arrived() {
		one.State = delivered
	}
	s.lock.Lock()
	defer s.lock.Unlock()
	if !slices.ContainsFunc(s.deliveries, func(kept Delivery) bool { return kept.ID == last.ID }) {
		return nil
	}
	one.Place = s.lastPlace() + 1
	return s.keepDeliveries(one)
}

// last is the delivery that was last sent for the first time.
func (s *Store) last() (Delivery, error) {
	s.lock.Lock()
	defer s.lock.Unlock()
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
