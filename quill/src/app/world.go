package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"
	"time"
)

// World is everything: the money in MySQL, the prices in ClickHouse, and in memory the walk, the
// clock, the open orders and the waiting alerts. One lock lets one change happen at a time.
type World struct {
	mu     sync.RWMutex
	db     *sql.DB
	prices *prices
	data   *Data
	walk   *walk
	hub    *hub
	// now is the last second that has happened. The clock runs from base at real time since.
	now     Moment
	base    Moment
	since   time.Time
	running bool
	orders  []*order
	// unsettled is a second walked whose orders could not all be settled; it is settled again first.
	unsettled *second
	// stale says that ClickHouse lacks prices that repair has still to write; past is the history
	// it writes, made once, and repairAt when it tries next, repairWait later after each failure.
	stale      bool
	past       []tick
	repairAt   time.Time
	repairWait time.Duration
	// epoch counts the resets: a webhook sent before one must not write over a delivery after it.
	epoch int64
	// written is the last second whose prices ClickHouse already has, as a restart found it:
	// walking again writes only what comes after.
	written Moment
	alerts  []*alert
	// unread says that the orders and alerts in memory are not those kept: they are read before the next second.
	unread  bool
	ticks   []tick
	clients map[string]Client
	// first is the starting data the app was started with, for a reset with no body; text is
	// the data the world now runs on.
	first, text []byte
}

// Settings is what the world is opened with.
type Settings struct {
	MySQL              string
	ClickHouse         string
	ClickHouseUser     string
	ClickHousePassword string
	Data               []byte
	Origins            []string
}

var realNow = time.Now

// Open connects, makes the tables, and starts from what was kept, or from the starting data.
func Open(ctx context.Context, s Settings) (*World, error) {
	db, err := sql.Open("mysql", s.MySQL)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(16)
	w := &World{db: db, prices: newPrices(s.ClickHouse, s.ClickHouseUser, s.ClickHousePassword), hub: newHub(), first: s.Data}
	if err := w.wait(ctx); err != nil {
		return nil, err
	}
	if err := w.prices.setUp(ctx); err != nil {
		return nil, err
	}
	for _, statement := range tables {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return nil, fmt.Errorf("MySQL: %w", err)
		}
	}
	// A delivery claimed by a run that stopped is free again: a retry waits at most 60 seconds, so a
	// next try further off than that is a lease, which no sender holds any more.
	if _, err := db.ExecContext(ctx, "UPDATE deliveries SET next_try = 0 WHERE state = 'waiting' AND next_try > ?",
		realNow().Add(again[len(again)-1]+30*time.Second).UnixMilli()); err != nil {
		return nil, err
	}
	var kept []byte
	err = db.QueryRowContext(ctx, "SELECT v FROM meta WHERE k = 'data'").Scan(&kept)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		_, err = w.Reset(ctx, s.Data)
		return w, err
	case err != nil:
		return nil, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.resume(ctx, kept); err != nil && !w.stale {
		return nil, err
	} else if err != nil {
		// The world is walked; its prices are written when ClickHouse takes them.
		log.Print(err)
	}
	return w, nil
}

// wait gives both databases a minute to come up.
func (w *World) wait(ctx context.Context) error {
	var err error
	for range 60 {
		if err = w.db.PingContext(ctx); err == nil {
			if _, err = w.prices.do(ctx, "SELECT 1", nil); err == nil {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return err
}

func (w *World) Close() error { return w.db.Close() }

// Now is the app's time.
func (w *World) Now() Moment {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.now
}

// target is the second the clock has reached.
func (w *World) target() Moment {
	if !w.running {
		return w.now
	}
	return max(w.base+Moment(realNow().Sub(w.since)/time.Second), w.now)
}

// Run moves the world on with the clock until ctx ends.
func (w *World) Run(ctx context.Context) {
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	go w.send(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		w.mu.Lock()
		err := errors.Join(w.repair(ctx), w.advance(ctx, w.target(), true), w.flush(ctx))
		w.mu.Unlock()
		if err != nil {
			log.Print(err)
		}
	}
}

// Reset puts back the starting data, or loads the data given. A reset that fails leaves the world
// as it was: the money is changed in one transaction, and the prices are made again from the data
// the world had.
func (w *World) Reset(ctx context.Context, text []byte) (Moment, error) {
	d, err := readData(text)
	if err != nil {
		return 0, &Fault{400, "malformed", err.Error()}
	}
	past := history(d.Seed, d.Stocks, d.Start, d.History.Days, d.History.MinuteDays)
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.replace(ctx, d, text, past); err != nil {
		if w.text != nil {
			err = errors.Join(err, w.resume(ctx, w.text))
		}
		return 0, err
	}
	// Ids count from 1 again: MySQL lowers a counter to the highest id there is, plus one. A
	// counter left high only makes ids larger, so a failure here is told, not returned.
	for _, table := range counted {
		if _, err := w.db.ExecContext(ctx, "ALTER TABLE "+table+" AUTO_INCREMENT = 1"); err != nil {
			log.Print(err)
		}
	}
	w.epoch++
	w.start(d, text, d.Start, true)
	// Time went back: streams that came back with Last-Event-ID would wait for it, so all end.
	w.hub.end()
	w.reload(ctx)
	return w.now, nil
}

// replace writes new data and its history, all or nothing in MySQL.
func (w *World) replace(ctx context.Context, d *Data, text []byte, past []tick) error {
	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range names {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table); err != nil {
			return err
		}
	}
	if err := fill(ctx, tx, d); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO meta VALUES ('data', ?), ('now', ?), ('running', 'yes')", text, fmt.Sprint(d.Start)); err != nil {
		return err
	}
	if err := w.remember(ctx, tx); err != nil {
		return err
	}
	if err := w.prices.remake(ctx, made(text), past); err != nil {
		return err
	}
	return tx.Commit()
}

// made names the data a history was made from.
func made(text []byte) string {
	sum := sha256.Sum256(text)
	return hex.EncodeToString(sum[:])
}

// start puts the walk at the start and the clock at a second.
func (w *World) start(d *Data, text []byte, now Moment, running bool) {
	w.data, w.text, w.walk, w.now, w.ticks, w.written, w.unsettled, w.stale = d, text, newWalk(d.Seed, d.Stocks), d.Start, nil, 0, nil, false
	w.past, w.repairAt, w.repairWait = nil, time.Time{}, 0
	w.base, w.since, w.running = now, realNow(), running
	w.clients = map[string]Client{}
	for _, c := range d.Clients {
		w.clients[c.ID] = c
	}
}

// resume walks again from the start to the second that was kept, with the happenings that were
// done. The walk is in memory only, so it can't fail on ClickHouse; the prices ClickHouse lacks are
// written after, by repair, which the clock tries again until it succeeds.
func (w *World) resume(ctx context.Context, text []byte) error {
	d, err := readData(text)
	if err != nil {
		return err
	}
	var now Moment
	var running string
	if err := w.db.QueryRowContext(ctx, "SELECT (SELECT v FROM meta WHERE k = 'now'), (SELECT v FROM meta WHERE k = 'running')").Scan(&now, &running); err != nil {
		return err
	}
	w.start(d, text, now, running == "yes")
	if err := w.load(ctx); err != nil {
		return err
	}
	w.written = never
	if err := w.advance(ctx, now, false); err != nil {
		return err
	}
	w.stale = true
	return w.repair(ctx)
}

// never is a second no walk reaches: while prices are stale, none are kept, since repair makes them.
const never = Moment(1 << 62)

// repair writes the prices ClickHouse lacks, up to now: a whole new history when the one there was
// made from other data or not finished, and the seconds after the last one it has. It walks a
// second walk for them, so the world's own walk is left where it is.
func (w *World) repair(ctx context.Context) (err error) {
	if !w.stale || realNow().Before(w.repairAt) {
		return nil
	}
	// A repair that fails waits longer each time, up to a minute, so that while ClickHouse refuses
	// writes the world is not held up by trying.
	defer func() {
		if err != nil {
			w.repairWait = min(max(2*w.repairWait, time.Second), time.Minute)
			w.repairAt = realNow().Add(w.repairWait)
		}
	}()
	d := w.data
	again := &World{db: w.db, prices: w.prices, hub: newHub(), data: d, walk: newWalk(d.Seed, d.Stocks), now: d.Start}
	kept, err := w.prices.made(ctx)
	if err != nil {
		return err
	}
	if kept != made(w.text) {
		if w.past == nil {
			w.past = history(d.Seed, d.Stocks, d.Start, d.History.Days, d.History.MinuteDays)
		}
		if err := w.prices.remake(ctx, made(w.text), w.past); err != nil {
			return err
		}
	} else if again.written, err = w.prices.last(ctx, d.Start); err != nil {
		return err
	}
	if again.written < w.now {
		if err := again.advance(ctx, w.now, false); err != nil {
			return err
		}
		if err := again.flush(ctx); err != nil {
			return err
		}
	}
	// ClickHouse may hold seconds after now, written before a stop: the walk writes only after them.
	w.stale, w.written, w.past, w.repairWait = false, max(again.written, w.now), nil, 0
	return nil
}

// load reads the open orders and waiting alerts into memory.
func (w *World) load(ctx context.Context) (err error) {
	defer func() { w.unread = err != nil }()
	if w.orders, err = openOrders(ctx, w.db); err != nil {
		return err
	}
	w.alerts, err = waitingAlerts(ctx, w.db)
	return err
}

// reload is load after a change that is committed: it happened, whatever fails now.
func (w *World) reload(ctx context.Context) {
	if err := w.load(ctx); err != nil {
		log.Print(err)
	}
}

// advance makes every second up to `to` happen, in order. live is false when walking again after a
// restart: then only the prices move, since the money was kept.
func (w *World) advance(ctx context.Context, to Moment, live bool) error {
	if live && w.unsettled != nil {
		// A second whose prices were made but whose orders failed to settle: settle it again.
		u := w.unsettled
		if err := w.load(ctx); err != nil {
			return err
		}
		if err := w.settle(ctx, u.at, u.ticks, u.notices); err != nil {
			return err
		}
		w.unsettled = nil
	}
	if live && w.unread {
		if err := w.load(ctx); err != nil {
			return err
		}
	}
	steps, err := w.happenings(ctx, live)
	if err != nil {
		return err
	}
	for cur := w.now + 1; cur <= to; {
		for len(steps) > 0 && steps[0].At < cur {
			if err := w.apply(ctx, steps[0], live); err != nil {
				return err
			}
			steps = steps[1:]
		}
		if !open(cur) {
			next := min(nextOpen(cur), to+1)
			if len(steps) > 0 {
				next = min(next, steps[0].At+1)
			}
			w.now, cur = next-1, next
			continue
		}
		// The walk has moved by this second: whatever fails after, it is not walked again.
		ticks, notices := w.walk.step(cur)
		w.now = cur
		if cur > w.written {
			w.ticks = append(w.ticks, ticks...)
		}
		if live {
			if err := w.settle(ctx, cur, ticks, notices); err != nil {
				w.unsettled = &second{cur, ticks, notices}
				return err
			}
		}
		if len(w.ticks) >= 200_000 {
			if err := w.flush(ctx); err != nil {
				return err
			}
		}
		cur++
	}
	w.now = max(w.now, to)
	if !live {
		// A happening done at the second walked to came after it was settled: do it too.
		for _, h := range steps {
			if h.At <= to {
				if err := w.apply(ctx, h, false); err != nil {
					return err
				}
			}
		}
		return nil
	}
	// The prices are written by the caller: money and orders don't wait for ClickHouse.
	_, err = w.db.ExecContext(ctx, "UPDATE meta SET v = ? WHERE k = 'now'", fmt.Sprint(w.now))
	return err
}

// second is one second of the walk: its prices and what happened besides.
type second struct {
	at      Moment
	ticks   []tick
	notices []notice
}

// settle fills the orders a second's prices reach, sets off alerts, ends day orders at the close,
// and sends the second to the streams.
func (w *World) settle(ctx context.Context, s Moment, ticks []tick, notices []notice) error {
	if err := w.match(ctx, s, ticks); err != nil {
		return err
	}
	if s == at(midnight(s), closes) {
		if err := w.expire(ctx, s); err != nil {
			return err
		}
	}
	w.hub.publish(s, ticks, notices)
	return nil
}

// flush writes the prices made since the last time.
func (w *World) flush(ctx context.Context) error {
	if len(w.ticks) == 0 {
		return nil
	}
	// A write goes on when the one who asked goes away: cut off, it may land and be written twice.
	ctx = context.WithoutCancel(ctx)
	// What was written is dropped even when a later part failed, so that it is not written twice.
	written, err := w.prices.add(ctx, w.ticks)
	w.ticks = w.ticks[:copy(w.ticks, w.ticks[written:])]
	return err
}

// happening is something the controls or the data made happen at a second.
type happening struct {
	N      int64
	At     Moment
	Kind   string
	Symbol string
	Number int64
	Done   bool
}

// happenings are those still to come, or when walking again those done, in their order.
func (w *World) happenings(ctx context.Context, live bool) ([]happening, error) {
	rows, err := w.db.QueryContext(ctx, "SELECT n, at, kind, symbol, number, done FROM happenings WHERE done = ? AND at >= ? ORDER BY at, n", !live, w.now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found []happening
	for rows.Next() {
		var h happening
		if err := rows.Scan(&h.N, &h.At, &h.Kind, &h.Symbol, &h.Number, &h.Done); err != nil {
			return nil, err
		}
		found = append(found, h)
	}
	return found, rows.Err()
}

// apply does a happening: to the money when live, then to the prices. The money, the happening
// marked done and the time kept are written in one transaction, and the prices move only after it
// commits: a happening that fails is done again whole, never twice.
func (w *World) apply(ctx context.Context, h happening, live bool) error {
	if live && !h.Done {
		tx, err := w.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		switch h.Kind {
		case "split":
			err = splitShares(ctx, tx, h)
		case "dividend":
			err = payDividend(ctx, tx, h)
		}
		if err != nil {
			return err
		}
		if h.N == 0 {
			_, err = tx.ExecContext(ctx, "INSERT INTO happenings (at, kind, symbol, number, done) VALUES (?, ?, ?, ?, TRUE)", h.At, h.Kind, h.Symbol, h.Number)
		} else {
			_, err = tx.ExecContext(ctx, "UPDATE happenings SET done = TRUE WHERE n = ?", h.N)
		}
		if err != nil {
			return err
		}
		// Every second up to now is settled (Happen settles first), so a restart walks past this.
		if _, err := tx.ExecContext(ctx, "UPDATE meta SET v = ? WHERE k = 'now'", fmt.Sprint(w.now)); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	k := w.walk.find(h.Symbol)
	switch h.Kind {
	case "price":
		k.pushed = Cents(h.Number)
	case "halt":
		from := nextOpen(h.At + 1)
		k.haltedUntil = min(from+Moment(h.Number*60), at(midnight(from), closes)+1)
		if live {
			w.hub.publish(h.At, nil, []notice{{At: h.At, Kind: "halted", Symbol: h.Symbol, Until: k.haltedUntil}})
		}
	case "split":
		k.split(h.Number)
	}
	return nil
}

// Happen records a happening from the controls at the present second and does it.
func (w *World) Happen(ctx context.Context, kind, symbol string, number int64, on Moment) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	k := w.walk.find(symbol)
	if k == nil {
		return &Fault{404, "not_found", "there is no stock " + symbol}
	}
	// A second left unsettled is settled before anything happens after it.
	if err := w.advance(ctx, w.now, true); err != nil {
		return err
	}
	h := happening{At: w.now, Kind: kind, Symbol: symbol, Number: number}
	if kind == "dividend" {
		if on <= w.now {
			return &Fault{422, "bad_range", "a dividend is paid on a day after today"}
		}
		h.At = on
	}
	if kind == "dividend" {
		// Paid on its day: recorded now, done then.
		_, err := w.db.ExecContext(ctx, "INSERT INTO happenings (at, kind, symbol, number, done) VALUES (?, ?, ?, ?, FALSE)", h.At, h.Kind, h.Symbol, h.Number)
		return err
	}
	// h.N is 0: apply records it, in the transaction that does it, so a failure leaves nothing.
	if err := w.apply(ctx, h, true); err != nil {
		return err
	}
	w.reload(ctx)
	return nil
}

// Forward moves the time on; every second in between happens.
func (w *World) Forward(ctx context.Context, to Moment) (Moment, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if to < w.now || to > w.now+366*86400 {
		return 0, &Fault{422, "bad_range", "the time can go forward by up to 366 days only"}
	}
	err := errors.Join(w.advance(ctx, to, true), w.flush(ctx))
	// A move that failed part way may still have passed the clock, which goes on from there.
	if err == nil || w.now == w.target() {
		w.base, w.since = w.now, realNow()
	}
	if err != nil {
		return 0, err
	}
	return w.now, nil
}

// Clock stops the time or lets it run.
func (w *World) Clock(ctx context.Context, running bool) (Moment, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.advance(ctx, w.target(), true); err != nil {
		return 0, err
	}
	w.base, w.since, w.running = w.now, realNow(), running
	state := map[bool]string{true: "yes", false: "no"}[running]
	_, err := w.db.ExecContext(ctx, "UPDATE meta SET v = ? WHERE k = 'running'", state)
	return w.now, err
}

// Change is one record that is not as it was after the last reset.
type Change struct {
	Kind   string          `json:"kind"`
	ID     string          `json:"id"`
	Change string          `json:"change"`
	Before json.RawMessage `json:"before"`
	After  json.RawMessage `json:"after"`
}

// remember keeps every record as it is, for the changes, in the reset's transaction.
func (w *World) remember(ctx context.Context, tx *sql.Tx) error {
	all, err := w.records(ctx, tx)
	if err != nil {
		return err
	}
	for _, r := range all {
		if _, err := tx.ExecContext(ctx, "INSERT INTO first_rows VALUES (?, ?, ?, ?)", r.order, r.kind, r.id, r.body); err != nil {
			return err
		}
	}
	return nil
}

// Changes compares every record with how it was after the reset.
func (w *World) Changes(ctx context.Context) ([]Change, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	now, err := w.records(ctx, w.db)
	if err != nil {
		return nil, err
	}
	rows, err := w.db.QueryContext(ctx, "SELECT kind, id, body FROM first_rows ORDER BY n")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	before := map[string]string{}
	var order []string
	for rows.Next() {
		var kind, id, body string
		if err := rows.Scan(&kind, &id, &body); err != nil {
			return nil, err
		}
		before[kind+" "+id] = body
		order = append(order, kind+" "+id)
	}
	after := map[string]string{}
	found := []Change{}
	for _, r := range now {
		key := r.kind + " " + r.id
		after[key] = r.body
		switch old, ok := before[key]; {
		case !ok:
			found = append(found, Change{r.kind, r.id, "added", nil, json.RawMessage(r.body)})
		case old != r.body:
			found = append(found, Change{r.kind, r.id, "changed", json.RawMessage(old), json.RawMessage(r.body)})
		}
	}
	for _, key := range order {
		if _, ok := after[key]; !ok {
			kind, id, _ := strings.Cut(key, " ")
			found = append(found, Change{kind, id, "deleted", json.RawMessage(before[key]), nil})
		}
	}
	slices.SortStableFunc(found, func(a, b Change) int { return strings.Compare(a.Kind, b.Kind) })
	return found, rows.Err()
}

type record struct {
	order          int
	kind, id, body string
}

// records are every account, position, order, activity, alert and webhook as the API shows them.
func (w *World) records(ctx context.Context, q querier) ([]record, error) {
	var all []record
	add := func(kind, id string, v any) error {
		b, err := json.Marshal(v)
		all = append(all, record{len(all), kind, id, string(b)})
		return err
	}
	for _, id := range []string{"depot", "paper"} {
		a, err := w.account(ctx, q, id)
		if err != nil {
			return nil, err
		}
		if err := add("account", id, map[string]any{"cash": a.Cash, "name": a.Name}); err != nil {
			return nil, err
		}
		held, err := positions(ctx, q, id)
		if err != nil {
			return nil, err
		}
		for _, p := range held {
			if err := add("position", id+"/"+p.Symbol, map[string]any{"shares": p.Shares, "cost": p.Cost}); err != nil {
				return nil, err
			}
		}
	}
	orders, err := listOrders(ctx, q, "", "", 0, 1<<30)
	if err != nil {
		return nil, err
	}
	for _, o := range orders {
		if err := add("order", o.ID, o); err != nil {
			return nil, err
		}
	}
	activity, err := listActivity(ctx, q, "", 0, 1<<30)
	if err != nil {
		return nil, err
	}
	for _, a := range activity {
		if err := add("activity", a.ID, a); err != nil {
			return nil, err
		}
	}
	alerts, err := listAlerts(ctx, q, 0, 1<<30)
	if err != nil {
		return nil, err
	}
	for _, a := range alerts {
		if err := add("alert", a.ID, a); err != nil {
			return nil, err
		}
	}
	hooks, err := listWebhooks(ctx, q)
	for _, h := range hooks {
		if err := add("webhook", h.ID, map[string]any{"url": h.URL}); err != nil {
			return nil, err
		}
	}
	return all, err
}
