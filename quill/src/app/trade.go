package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"unicode/utf8"
)

// Fault is an error the API answers as it is.
type Fault struct {
	Status        int
	Code, Message string
}

func (f *Fault) Error() string { return f.Message }

// Asked is an order as it was sent.
type Asked struct {
	Side          string `json:"side"`
	Type          string `json:"type"`
	Symbol        string `json:"symbol"`
	Shares        int64  `json:"shares"`
	Limit         *Cents `json:"limit"`
	Until         string `json:"until"`
	ClientOrderID string `json:"client_order_id"`
}

// write brings the world to the clock and does a change under the lock, in one transaction.
func (w *World) write(ctx context.Context, change func(tx *sql.Tx) error) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.advance(ctx, w.target(), true); err != nil {
		return err
	}
	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := change(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	w.reload(ctx)
	return nil
}

// Place places an order, or gives back the one placed before with the same client_order_id.
func (w *World) Place(ctx context.Context, account string, a Asked) (Order, bool, error) {
	text, _ := json.Marshal(a)
	var placed Order
	made := false
	err := w.write(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx, "SELECT "+orderColumns+" FROM orders WHERE account = ? AND client_order_id = ?", account, a.ClientOrderID)
		before, err := scanOrder(row)
		if err == nil {
			if before.asked != string(text) {
				return &Fault{409, "reused_id", "client_order_id " + a.ClientOrderID + " was used for another order"}
			}
			placed = before
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		k := w.walk.find(a.Symbol)
		if k == nil {
			return &Fault{404, "not_found", "there is no stock " + a.Symbol}
		}
		a2, err := w.account(ctx, tx, account)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "SELECT cash FROM accounts WHERE id = ? FOR UPDATE", account); err != nil {
			return err
		}
		held := held(a, k.last)
		if a.Side == "buy" {
			if held > a2.Free {
				return &Fault{422, "not_enough", fmt.Sprintf("the order holds %s and %s is free", euro(held), euro(a2.Free))}
			}
		} else {
			var have, selling int64
			err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT shares FROM positions WHERE account = ? AND symbol = ? FOR UPDATE), 0),
				(SELECT COALESCE(SUM(shares), 0) FROM orders WHERE account = ? AND symbol = ? AND side = 'sell' AND status = 'open')`,
				account, a.Symbol, account, a.Symbol).Scan(&have, &selling)
			if err != nil {
				return err
			}
			if a.Shares > have-selling {
				return &Fault{422, "not_enough", fmt.Sprintf("%d shares of %s are free to sell", max(have-selling, 0), a.Symbol)}
			}
		}
		var expires *Moment
		if a.Until == "day" {
			c := closeOf(w.now + 1)
			expires = &c
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO orders (account, client_order_id, side, type, symbol, shares, lim, until, status,
			held, placed_at, expires_at, asked) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'open', ?, ?, ?, ?)`,
			account, a.ClientOrderID, a.Side, a.Type, a.Symbol, a.Shares, a.Limit, a.Until, held, w.now, expires, text)
		if err != nil {
			return err
		}
		n, err := res.LastInsertId()
		if err != nil {
			return err
		}
		placed, err = scanOrder(tx.QueryRowContext(ctx, "SELECT "+orderColumns+" FROM orders WHERE n = ?", n))
		made = true
		return err
	})
	return placed, made, err
}

// held is what a buy holds of the cash until it is filled: at its limit, or for a market buy at a
// tenth above the last price, with the fee. A sell holds no cash.
func held(a Asked, last Cents) Cents {
	if a.Side != "buy" {
		return 0
	}
	each := (last*110 + 99) / 100
	if a.Type == "limit" {
		each = *a.Limit
	}
	value := Cents(a.Shares) * each
	return value + fee(value)
}

// checkOrder says what is wrong with an order, as the API or the starting data gives it.
func checkOrder(o Asked) error {
	switch {
	case o.Side != "buy" && o.Side != "sell":
		return malformed("side is buy or sell")
	case o.Type != "market" && o.Type != "limit" && o.Type != "stop":
		return malformed("type is market, limit or stop")
	case o.Type == "stop" && o.Side == "buy":
		return malformed("a stop order only sells")
	case o.Shares < 1 || o.Shares > 100_000:
		return malformed("shares is a whole number from 1 to 100,000")
	case o.Symbol == "":
		return malformed("symbol is needed")
	case utf8.RuneCountInString(o.ClientOrderID) < 1 || utf8.RuneCountInString(o.ClientOrderID) > 64:
		return malformed("client_order_id is 1 to 64 characters")
	case o.Type == "market" && o.Limit != nil:
		return malformed("a market order has no limit")
	case o.Type != "market" && o.Limit == nil:
		return malformed("a " + o.Type + " order needs limit, in euros")
	case o.Limit != nil && (*o.Limit <= 0 || *o.Limit > 100_000_000):
		return malformed("limit is a price in euros from 0.01 to 1,000,000")
	case o.Until != "day" && o.Until != "cancelled":
		return malformed("until is day or cancelled")
	}
	return nil
}

func euro(c Cents) string { b, _ := c.MarshalJSON(); return "€" + string(b) }

// Cancel cancels an open order.
func (w *World) Cancel(ctx context.Context, id string) error {
	n, ok := number(id, "or_")
	if !ok {
		return &Fault{404, "not_found", "there is no order " + id}
	}
	return w.write(ctx, func(tx *sql.Tx) error {
		var status string
		if err := tx.QueryRowContext(ctx, "SELECT status FROM orders WHERE n = ? FOR UPDATE", n).Scan(&status); errors.Is(err, sql.ErrNoRows) {
			return &Fault{404, "not_found", "there is no order " + id}
		} else if err != nil {
			return err
		}
		if status != "open" {
			return &Fault{409, "not_open", "order " + id + " is " + status}
		}
		_, err := tx.ExecContext(ctx, "UPDATE orders SET status = 'cancelled', done_at = ? WHERE n = ?", w.now, n)
		return err
	})
}

// match fills the open orders that a second's prices reach, and sets off alerts.
func (w *World) match(ctx context.Context, s Moment, ticks []tick) error {
	if len(ticks) == 0 {
		return nil
	}
	price := map[string]Cents{}
	for _, t := range ticks {
		price[t.Symbol] = t.Price
	}
	changed := false
	for _, o := range w.orders {
		p, ok := price[o.symbol]
		if !ok || o.placedAt >= s {
			continue
		}
		reach := false
		switch {
		case o.kind == "market":
			reach = true
		case o.kind == "stop":
			reach = p <= o.limit
		case o.side == "buy":
			reach = p <= o.limit
		default:
			reach = p >= o.limit
		}
		if reach {
			if err := w.fill(ctx, o, p, s); err != nil {
				return err
			}
			changed = true
		}
	}
	for _, a := range w.alerts {
		p, ok := price[a.symbol]
		if !ok || a.madeAt >= s || !(a.above > 0 && p >= a.above || a.below > 0 && p <= a.below) {
			continue
		}
		if err := w.wentOff(ctx, a, p, s); err != nil {
			return err
		}
		changed = true
	}
	if changed {
		return w.load(ctx)
	}
	return nil
}

// fill makes one order happen at a price, whole, in one transaction.
func (w *World) fill(ctx context.Context, o *order, p Cents, s Moment) error {
	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Settling a second again after a failure must not fill an order twice.
	var status string
	if err := tx.QueryRowContext(ctx, "SELECT status FROM orders WHERE n = ? FOR UPDATE", o.n).Scan(&status); err != nil || status != "open" {
		return err
	}
	var cash Cents
	if err := tx.QueryRowContext(ctx, "SELECT cash FROM accounts WHERE id = ? FOR UPDATE", o.account).Scan(&cash); err != nil {
		return err
	}
	value := Cents(o.shares) * p
	f := fee(value)
	kind := "order.filled"
	if o.side == "buy" {
		if value+f > o.held {
			kind = "order.refused"
			why := fmt.Sprintf("the price rose to %s: the order would cost %s and held %s", euro(p), euro(value+f), euro(o.held))
			if _, err := tx.ExecContext(ctx, "UPDATE orders SET status = 'refused', reason = ?, done_at = ? WHERE n = ?", why, s, o.n); err != nil {
				return err
			}
		} else {
			cash -= value + f
			if _, err := tx.ExecContext(ctx, `INSERT INTO positions VALUES (?, ?, ?, ?)
				ON DUPLICATE KEY UPDATE shares = shares + VALUES(shares), cost = cost + VALUES(cost)`, o.account, o.symbol, o.shares, value+f); err != nil {
				return err
			}
		}
	} else {
		var have int64
		var cost Cents
		err := tx.QueryRowContext(ctx, "SELECT shares, cost FROM positions WHERE account = ? AND symbol = ? FOR UPDATE", o.account, o.symbol).Scan(&have, &cost)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if have < o.shares {
			// An order that can never be filled is refused, so that the second can be settled.
			kind = "order.refused"
			why := fmt.Sprintf("the account holds %d shares of %s and the order sells %d", have, o.symbol, o.shares)
			if _, err := tx.ExecContext(ctx, "UPDATE orders SET status = 'refused', reason = ?, done_at = ? WHERE n = ?", why, s, o.n); err != nil {
				return err
			}
			return w.finish(ctx, tx, kind, s, o.n)
		}
		cash += value - f
		part := (cost*Cents(o.shares) + Cents(have)/2) / Cents(have)
		if have == o.shares {
			_, err = tx.ExecContext(ctx, "DELETE FROM positions WHERE account = ? AND symbol = ?", o.account, o.symbol)
		} else {
			_, err = tx.ExecContext(ctx, "UPDATE positions SET shares = shares - ?, cost = cost - ? WHERE account = ? AND symbol = ?", o.shares, part, o.account, o.symbol)
		}
		if err != nil {
			return err
		}
	}
	if kind == "order.filled" {
		if _, err := tx.ExecContext(ctx, "UPDATE accounts SET cash = ? WHERE id = ?", cash, o.account); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE orders SET status = 'filled', done_at = ?, price = ?, fee = ? WHERE n = ?", s, p, f, o.n); err != nil {
			return err
		}
		amount := value - f
		if o.side == "buy" {
			amount = -value - f
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO activity (account, at, kind, symbol, shares, price, amount, fee, cash_after, order_n)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, o.account, s, o.side, o.symbol, o.shares, p, amount, f, cash, o.n); err != nil {
			return err
		}
	}
	return w.finish(ctx, tx, kind, s, o.n)
}

// finish tells the webhooks what became of an order and commits.
func (w *World) finish(ctx context.Context, tx *sql.Tx, kind string, s Moment, n int64) error {
	shown, err := scanOrder(tx.QueryRowContext(ctx, "SELECT "+orderColumns+" FROM orders WHERE n = ?", n))
	if err != nil {
		return err
	}
	if err := w.event(ctx, tx, kind, s, shown); err != nil {
		return err
	}
	return tx.Commit()
}

// wentOff marks an alert as gone off.
func (w *World) wentOff(ctx context.Context, a *alert, p Cents, s Moment) error {
	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, "UPDATE alerts SET went_off_at = ?, price = ? WHERE n = ? AND went_off_at IS NULL", s, p, a.n)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	shown, err := listAlertsWhere(ctx, tx, a.n)
	if err != nil {
		return err
	}
	if err := w.event(ctx, tx, "alert.went_off", s, shown); err != nil {
		return err
	}
	return tx.Commit()
}

func listAlertsWhere(ctx context.Context, q querier, n int64) (Alert, error) {
	all, err := listAlerts(ctx, q, 0, 1<<30)
	for _, a := range all {
		if a.ID == "al_"+strconv.FormatInt(n, 10) {
			return a, err
		}
	}
	return Alert{}, errors.Join(err, sql.ErrNoRows)
}

// expire ends the day orders still open at the close.
func (w *World) expire(ctx context.Context, s Moment) error {
	for _, o := range slices.Clone(w.orders) {
		if o.until != "day" || o.expiresAt > s {
			continue
		}
		tx, err := w.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, "UPDATE orders SET status = 'expired', done_at = ? WHERE n = ? AND status = 'open'", s, o.n)
		if err != nil {
			tx.Rollback()
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			tx.Rollback()
			if err != nil {
				return err
			}
			continue
		}
		shown, err := scanOrder(tx.QueryRowContext(ctx, "SELECT "+orderColumns+" FROM orders WHERE n = ?", o.n))
		if err == nil {
			err = w.event(ctx, tx, "order.expired", s, shown)
		}
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			tx.Rollback()
			return err
		}
	}
	return w.load(ctx)
}

// splitShares multiplies shares in every account and open order, and divides limits.
func splitShares(ctx context.Context, tx *sql.Tx, h happening) error {
	n := h.Number
	if _, err := tx.ExecContext(ctx, "UPDATE positions SET shares = shares * ? WHERE symbol = ?", n, h.Symbol); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE orders SET shares = shares * ?, lim = GREATEST(IF(side = 'buy', FLOOR(lim / ?), ROUND(lim / ?)), 1) WHERE symbol = ? AND status = 'open'", n, n, n, h.Symbol); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO activity (account, at, kind, symbol, shares, price, amount, fee, cash_after)
		SELECT p.account, ?, 'split', p.symbol, p.shares, 0, 0, 0, a.cash FROM positions p JOIN accounts a ON a.id = p.account
		WHERE p.symbol = ?`, h.At, h.Symbol)
	return err
}

// payDividend pays cents a share to every account that held the stock at the close before.
func payDividend(ctx context.Context, tx *sql.Tx, h happening) error {
	if _, err := tx.ExecContext(ctx, "UPDATE accounts a JOIN positions p ON p.account = a.id SET a.cash = a.cash + p.shares * ? WHERE p.symbol = ?", h.Number, h.Symbol); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO activity (account, at, kind, symbol, shares, price, amount, fee, cash_after)
		SELECT p.account, ?, 'dividend', p.symbol, p.shares, ?, p.shares * ?, 0, a.cash FROM positions p JOIN accounts a ON a.id = p.account
		WHERE p.symbol = ?`, h.At+1, h.Number, h.Number, h.Symbol)
	return err
}

// ResetPaper starts the paper account over with the cash given.
func (w *World) ResetPaper(ctx context.Context, cash Cents) (Account, error) {
	var shown Account
	err := w.write(ctx, func(tx *sql.Tx) error {
		steps := []struct {
			q    string
			args []any
		}{
			{"UPDATE orders SET status = 'cancelled', reason = 'the paper account started over', done_at = ? WHERE account = 'paper' AND status = 'open'", []any{w.now}},
			{"DELETE FROM positions WHERE account = 'paper'", nil},
			{"DELETE FROM activity WHERE account = 'paper'", nil},
			{"UPDATE accounts SET cash = ? WHERE id = 'paper'", []any{cash}},
			{"INSERT INTO activity (account, at, kind, shares, price, amount, fee, cash_after) VALUES ('paper', ?, 'start', 0, 0, ?, 0, ?)", []any{w.now, cash, cash}},
		}
		for _, step := range steps {
			if _, err := tx.ExecContext(ctx, step.q, step.args...); err != nil {
				return err
			}
		}
		var err error
		shown, err = w.account(ctx, tx, "paper")
		// No shares are left, so the whole account is its cash.
		shown.Total, shown.Now = shown.Cash, w.now
		return err
	})
	return shown, err
}

// AddAlert adds a price alert.
func (w *World) AddAlert(ctx context.Context, symbol string, above, below *Cents) (Alert, error) {
	var shown Alert
	err := w.write(ctx, func(tx *sql.Tx) error {
		if w.walk.find(symbol) == nil {
			return &Fault{404, "not_found", "there is no stock " + symbol}
		}
		res, err := tx.ExecContext(ctx, "INSERT INTO alerts (symbol, above, below, made_at) VALUES (?, ?, ?, ?)", symbol, above, below, w.now)
		if err != nil {
			return err
		}
		n, _ := res.LastInsertId()
		shown, err = listAlertsWhere(ctx, tx, n)
		return err
	})
	return shown, err
}

// Drop deletes an alert or a webhook by its id.
func (w *World) Drop(ctx context.Context, table, prefix, id string) error {
	n, ok := number(id, prefix)
	return w.write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE n = ?", n)
		if err != nil {
			return err
		}
		if gone, _ := res.RowsAffected(); !ok || gone == 0 {
			return &Fault{404, "not_found", "there is no " + id}
		}
		if table == "webhooks" {
			// Its deliveries can't be sent any more: they are given up, not left waiting.
			_, err = tx.ExecContext(ctx, "UPDATE deliveries SET state = 'given_up', answers = CONCAT(answers, 'webhook deleted;') WHERE webhook = ? AND state = 'waiting'", n)
		}
		return err
	})
}

// AddWebhook starts sending the events to an address, with a secret made for it.
func (w *World) AddWebhook(ctx context.Context, url string) (Webhook, error) {
	secret := make([]byte, 24)
	rand.Read(secret)
	h := Webhook{URL: url, Secret: "whsec_" + hex.EncodeToString(secret)}
	err := w.write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "INSERT INTO webhooks (url, secret, made_at) VALUES (?, ?, ?)", h.URL, h.Secret, w.now)
		if err != nil {
			return err
		}
		h.n, _ = res.LastInsertId()
		h.ID, h.MadeAt = "wh_"+strconv.FormatInt(h.n, 10), w.now
		return nil
	})
	return h, err
}
