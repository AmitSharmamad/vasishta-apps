package app

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// event writes one delivery of an event for each webhook, in the transaction of what it tells.
func (w *World) event(ctx context.Context, tx *sql.Tx, kind string, at Moment, data any) error {
	hooks, err := listWebhooks(ctx, tx)
	if err != nil || len(hooks) == 0 {
		return err
	}
	id := "ev_" + kind
	switch v := data.(type) {
	case Order:
		id = "ev_" + v.ID + "_" + strings.TrimPrefix(kind, "order.")
	case Alert:
		id = "ev_" + v.ID
	}
	body, err := json.Marshal(map[string]any{"id": id, "type": kind, "at": at, "data": data})
	if err != nil {
		return err
	}
	for _, h := range hooks {
		if _, err := tx.ExecContext(ctx, `INSERT INTO deliveries (webhook, event, type, body, tries, state, next_try, answers)
			VALUES (?, ?, ?, ?, 0, 'waiting', 0, '')`, h.n, id, kind, body); err != nil {
			return err
		}
	}
	return nil
}

// Seconds of real time before the second and the third try.
var again = []time.Duration{10 * time.Second, 60 * time.Second}

// send delivers what waits, until ctx ends.
func (w *World) send(ctx context.Context) {
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	slots := make(chan struct{}, 8)
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(300 * time.Millisecond):
		}
		all, read, err := w.due(ctx)
		if err != nil {
			log.Print(err)
			continue
		}
		for _, d := range all {
			slots <- struct{}{}
			// A delivery is sent by whoever claims it: never twice at once, and not one read before a reset.
			lease, ok := w.claim(ctx, d, read)
			if !ok {
				<-slots
				continue
			}
			go func() {
				defer func() { <-slots }()
				w.deliver(ctx, client, d, read, lease)
			}()
		}
	}
}

// due is one delivery to send now.
type due struct {
	n, nextTry        int64
	body, url, secret string
	tries             int
}

// due reads the deliveries to send now, and the reset they belong to.
func (w *World) due(ctx context.Context) ([]due, int64, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	rows, err := w.db.QueryContext(ctx, `SELECT d.n, d.next_try, d.body, d.tries, h.url, h.secret FROM deliveries d JOIN webhooks h ON h.n = d.webhook
		WHERE d.state = 'waiting' AND d.next_try <= ? ORDER BY d.n`, realNow().UnixMilli())
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var all []due
	for rows.Next() {
		var d due
		if err := rows.Scan(&d.n, &d.nextTry, &d.body, &d.tries, &d.url, &d.secret); err != nil {
			return nil, 0, err
		}
		all = append(all, d)
	}
	return all, w.epoch, rows.Err()
}

// lease is how long a claimed delivery is left to its sender before it is due again: far longer than
// a try (10 seconds) and a reset, so that only a sender that stopped loses it.
const lease = 5 * time.Minute

// claim takes a delivery for sending, if no reset came since it was read and it is still as it was,
// and gives the lease it holds it by.
func (w *World) claim(ctx context.Context, d due, read int64) (int64, bool) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.epoch != read {
		return 0, false
	}
	until := realNow().Add(lease).UnixMilli()
	res, err := w.db.ExecContext(ctx, "UPDATE deliveries SET next_try = ? WHERE n = ? AND state = 'waiting' AND next_try = ? AND tries = ?",
		until, d.n, d.nextTry, d.tries)
	if err != nil {
		log.Print(err)
		return 0, false
	}
	n, err := res.RowsAffected()
	return until, err == nil && n == 1
}

// deliver sends one delivery and writes how it went, unless a reset came in between: then the row
// of that number is another delivery.
func (w *World) deliver(ctx context.Context, client *http.Client, d due, epoch, lease int64) {
	t := strconv.FormatInt(realNow().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(d.secret))
	mac.Write([]byte(t + "." + d.body))
	answer := "no answer"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.url, bytes.NewReader([]byte(d.body)))
	ok := false
	if err == nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Quill-Signature", "t="+t+",v1="+hex.EncodeToString(mac.Sum(nil)))
		if got, err := client.Do(req); err == nil {
			got.Body.Close()
			answer, ok = got.Status, got.StatusCode/100 == 2
		} else {
			answer = err.Error()
		}
	}
	state, next := "delivered", int64(0)
	switch {
	case ok:
	case d.tries < len(again):
		state, next = "waiting", realNow().Add(again[d.tries]).UnixMilli()
	default:
		state = "given_up"
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.epoch != epoch {
		return
	}
	// Only while the lease holds: a sender whose lease ran out was followed by another, which writes.
	if _, err := w.db.ExecContext(ctx, "UPDATE deliveries SET tries = tries + 1, state = ?, next_try = ?, answers = CONCAT(answers, ?) WHERE n = ? AND state = 'waiting' AND next_try = ?",
		state, next, fmt.Sprintf("%s;", answer), d.n, lease); err != nil {
		log.Print(err)
	}
}

// Delivery is one event to one webhook, with its tries.
type Delivery struct {
	ID      string          `json:"id"`
	Webhook string          `json:"webhook"`
	Event   string          `json:"event"`
	Type    string          `json:"type"`
	Body    json.RawMessage `json:"body"`
	Tries   int             `json:"tries"`
	State   string          `json:"state"`
	Answers []string        `json:"answers"`
}

func (w *World) Deliveries(ctx context.Context) ([]Delivery, error) {
	rows, err := w.db.QueryContext(ctx, "SELECT n, webhook, event, type, body, tries, state, answers FROM deliveries ORDER BY n")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := []Delivery{}
	for rows.Next() {
		var d Delivery
		var n, hook int64
		var body, answers string
		if err := rows.Scan(&n, &hook, &d.Event, &d.Type, &body, &d.Tries, &d.State, &answers); err != nil {
			return nil, err
		}
		d.ID, d.Webhook, d.Body = "dl_"+strconv.FormatInt(n, 10), "wh_"+strconv.FormatInt(hook, 10), json.RawMessage(body)
		d.Answers = []string{}
		for _, a := range strings.Split(answers, ";") {
			if a != "" {
				d.Answers = append(d.Answers, a)
			}
		}
		found = append(found, d)
	}
	return found, rows.Err()
}
