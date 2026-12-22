package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// counted are the tables whose ids count up.
var counted = []string{"orders", "activity", "alerts", "webhooks", "deliveries", "happenings"}

// names are the tables a reset empties: all but the tokens, since a reset puts back data, not sign-ins.
var names = []string{"meta", "accounts", "positions", "orders", "activity", "alerts", "webhooks", "deliveries", "happenings", "first_rows"}

var tables = []string{
	`CREATE TABLE IF NOT EXISTS meta (k VARCHAR(20) PRIMARY KEY, v MEDIUMBLOB NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS accounts (id VARCHAR(10) PRIMARY KEY, name VARCHAR(100) NOT NULL, cash BIGINT NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS positions (account VARCHAR(10) NOT NULL, symbol VARCHAR(12) NOT NULL,
	 shares BIGINT NOT NULL, cost BIGINT NOT NULL, PRIMARY KEY (account, symbol))`,
	`CREATE TABLE IF NOT EXISTS orders (n BIGINT AUTO_INCREMENT PRIMARY KEY, account VARCHAR(10) NOT NULL,
	 client_order_id VARCHAR(64) COLLATE utf8mb4_0900_bin NOT NULL, side VARCHAR(4) NOT NULL, type VARCHAR(6) NOT NULL, symbol VARCHAR(12) NOT NULL,
	 shares BIGINT NOT NULL, lim BIGINT NULL, until VARCHAR(9) NOT NULL, status VARCHAR(9) NOT NULL, reason VARCHAR(200) NULL,
	 held BIGINT NOT NULL, placed_at BIGINT NOT NULL, expires_at BIGINT NULL, done_at BIGINT NULL, price BIGINT NULL,
	 fee BIGINT NULL, asked VARCHAR(600) NOT NULL, UNIQUE KEY (account, client_order_id), KEY (account, status))`,
	`CREATE TABLE IF NOT EXISTS activity (n BIGINT AUTO_INCREMENT PRIMARY KEY, account VARCHAR(10) NOT NULL, at BIGINT NOT NULL,
	 kind VARCHAR(10) NOT NULL, symbol VARCHAR(12) NULL, shares BIGINT NOT NULL, price BIGINT NOT NULL, amount BIGINT NOT NULL,
	 fee BIGINT NOT NULL, cash_after BIGINT NOT NULL, order_n BIGINT NULL, KEY (account, at))`,
	`CREATE TABLE IF NOT EXISTS alerts (n BIGINT AUTO_INCREMENT PRIMARY KEY, symbol VARCHAR(12) NOT NULL, above BIGINT NULL,
	 below BIGINT NULL, made_at BIGINT NOT NULL, went_off_at BIGINT NULL, price BIGINT NULL)`,
	`CREATE TABLE IF NOT EXISTS webhooks (n BIGINT AUTO_INCREMENT PRIMARY KEY, url VARCHAR(2000) NOT NULL,
	 secret VARCHAR(80) NOT NULL, made_at BIGINT NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS deliveries (n BIGINT AUTO_INCREMENT PRIMARY KEY, webhook BIGINT NOT NULL, event VARCHAR(64) NOT NULL,
	 type VARCHAR(20) NOT NULL, body TEXT NOT NULL, tries INT NOT NULL, state VARCHAR(10) NOT NULL, next_try BIGINT NOT NULL,
	 answers TEXT NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS happenings (n BIGINT AUTO_INCREMENT PRIMARY KEY, at BIGINT NOT NULL, kind VARCHAR(10) NOT NULL,
	 symbol VARCHAR(12) NOT NULL, number BIGINT NOT NULL, done BOOLEAN NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS tokens (token VARCHAR(64) COLLATE utf8mb4_bin PRIMARY KEY, client VARCHAR(64) NOT NULL, scope VARCHAR(20) NOT NULL,
	 expires BIGINT NOT NULL)`,
	// Ids and tokens are compared exactly, not as MySQL compares text by default, without case or accents.
	// The collation utf8mb4_bin would still leave out spaces at the end.
	// Tables made before are changed too.
	`ALTER TABLE orders MODIFY client_order_id VARCHAR(64) COLLATE utf8mb4_0900_bin NOT NULL`,
	`ALTER TABLE tokens MODIFY token VARCHAR(64) COLLATE utf8mb4_bin NOT NULL`,
	`CREATE TABLE IF NOT EXISTS first_rows (n INT PRIMARY KEY, kind VARCHAR(10) NOT NULL, id VARCHAR(40) NOT NULL, body TEXT NOT NULL)`,
}

// fill writes the starting data.
func fill(ctx context.Context, tx *sql.Tx, d *Data) error {
	for _, a := range d.Accounts {
		if _, err := tx.ExecContext(ctx, "INSERT INTO accounts VALUES (?, ?, ?)", a.ID, a.Name, a.Cash); err != nil {
			return err
		}
		for _, p := range a.Positions {
			if _, err := tx.ExecContext(ctx, "INSERT INTO positions VALUES (?, ?, ?, ?)", a.ID, p.Symbol, p.Shares, p.Cost); err != nil {
				return err
			}
		}
	}
	// Ids are given, from 1: a reset deletes in a transaction, which leaves the counters where they were.
	last := map[string]Cents{}
	for _, s := range d.Stocks {
		last[s.Symbol] = s.Price
	}
	for i, o := range d.Orders {
		// Stored as the API stores it, so that sending the same order again gives it back.
		a := o.asked()
		text, err := json.Marshal(a)
		if err != nil {
			return err
		}
		var expires *Moment
		if a.Until == "day" {
			c := closeOf(o.PlacedAt)
			expires = &c
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO orders (n, account, client_order_id, side, type, symbol, shares, lim, until,
			status, held, placed_at, expires_at, asked) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'open', ?, ?, ?, ?)`,
			i+1, o.Account, o.ClientOrderID, o.Side, o.Type, o.Symbol, o.Shares, a.Limit, a.Until, held(a, last[o.Symbol]), o.PlacedAt, expires, text); err != nil {
			return err
		}
	}
	for i, a := range d.Activity {
		value := Cents(a.Shares) * a.Price
		amount := map[string]Cents{"buy": -value - a.Fee, "sell": value - a.Fee, "dividend": value, "start": a.CashAfter, "split": 0}[a.Kind]
		if _, err := tx.ExecContext(ctx, `INSERT INTO activity (n, account, at, kind, symbol, shares, price, amount, fee, cash_after)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, i+1, a.Account, a.At, a.Kind, a.Symbol, a.Shares, a.Price, amount, a.Fee, a.CashAfter); err != nil {
			return err
		}
	}
	for i, v := range d.Dividends {
		on, _ := day(v.On)
		if _, err := tx.ExecContext(ctx, "INSERT INTO happenings (n, at, kind, symbol, number, done) VALUES (?, ?, 'dividend', ?, ?, FALSE)",
			i+1, at(on, opens)-1, v.Symbol, v.Cents); err != nil {
			return err
		}
	}
	return nil
}

// querier is the database or a transaction.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// Account is an account as the API shows it.
type Account struct {
	ID          string `json:"account"`
	Name        string `json:"name"`
	Cash        Cents  `json:"cash"`
	Held        Cents  `json:"held"`
	Free        Cents  `json:"free"`
	SharesValue Cents  `json:"shares_value"`
	Total       Cents  `json:"total"`
	Now         Moment `json:"now"`
}

// account reads one, with the cash its open buys hold.
func (w *World) account(ctx context.Context, q querier, id string) (Account, error) {
	a := Account{ID: id}
	err := q.QueryRowContext(ctx, `SELECT name, cash, (SELECT COALESCE(SUM(held), 0) FROM orders WHERE account = ? AND status = 'open')
		FROM accounts WHERE id = ?`, id, id).Scan(&a.Name, &a.Cash, &a.Held)
	a.Free = a.Cash - a.Held
	return a, err
}

// Position is shares of one stock in one account.
type Position struct {
	Symbol  string `json:"symbol"`
	Name    string `json:"name"`
	Shares  int64  `json:"shares"`
	Held    int64  `json:"held_by_orders"`
	Cost    Cents  `json:"cost"`
	Average Cents  `json:"average_price"`
	Price   Cents  `json:"price"`
	Value   Cents  `json:"value"`
	Gain    Cents  `json:"gain"`
	Today   Cents  `json:"change_today"`
}

func positions(ctx context.Context, q querier, account string) ([]Position, error) {
	rows, err := q.QueryContext(ctx, `SELECT p.symbol, p.shares, p.cost, (SELECT COALESCE(SUM(o.shares), 0) FROM orders o
		WHERE o.account = p.account AND o.symbol = p.symbol AND o.side = 'sell' AND o.status = 'open')
		FROM positions p WHERE p.account = ? ORDER BY p.symbol`, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := []Position{}
	for rows.Next() {
		var p Position
		if err := rows.Scan(&p.Symbol, &p.Shares, &p.Cost, &p.Held); err != nil {
			return nil, err
		}
		p.Average = (p.Cost + Cents(p.Shares)/2) / Cents(p.Shares)
		found = append(found, p)
	}
	return found, rows.Err()
}

// Order is an order as the API shows it.
type Order struct {
	ID            string  `json:"id"`
	Account       string  `json:"account"`
	ClientOrderID string  `json:"client_order_id"`
	Side          string  `json:"side"`
	Type          string  `json:"type"`
	Symbol        string  `json:"symbol"`
	Shares        int64   `json:"shares"`
	Limit         *Cents  `json:"limit"`
	Until         string  `json:"until"`
	Status        string  `json:"status"`
	Reason        *string `json:"reason"`
	Held          Cents   `json:"held"`
	PlacedAt      Moment  `json:"placed_at"`
	ExpiresAt     *Moment `json:"expires_at"`
	DoneAt        *Moment `json:"done_at"`
	Price         *Cents  `json:"price"`
	Fee           *Cents  `json:"fee"`
	Total         *Cents  `json:"total"`
	n             int64
	asked         string
}

const orderColumns = `n, account, client_order_id, side, type, symbol, shares, lim, until, status, reason, held, placed_at,
	expires_at, done_at, price, fee, asked`

func scanOrder(rows interface{ Scan(...any) error }) (Order, error) {
	var o Order
	err := rows.Scan(&o.n, &o.Account, &o.ClientOrderID, &o.Side, &o.Type, &o.Symbol, &o.Shares, &o.Limit, &o.Until, &o.Status,
		&o.Reason, &o.Held, &o.PlacedAt, &o.ExpiresAt, &o.DoneAt, &o.Price, &o.Fee, &o.asked)
	o.ID = "or_" + strconv.FormatInt(o.n, 10)
	if o.Price != nil && o.Fee != nil {
		t := Cents(o.Shares) * *o.Price
		if o.Side == "buy" {
			t += *o.Fee
		} else {
			t -= *o.Fee
		}
		o.Total = &t
	}
	if o.Status != "open" {
		o.Held = 0
	}
	return o, err
}

// listOrders is a page of orders, newest first; an empty account or status means any.
func listOrders(ctx context.Context, q querier, account, status string, offset, limit int) ([]Order, error) {
	where, args := []string{"TRUE"}, []any{}
	if account != "" {
		where, args = append(where, "account = ?"), append(args, account)
	}
	if status != "" {
		where, args = append(where, "status = ?"), append(args, status)
	}
	rows, err := q.QueryContext(ctx, fmt.Sprintf("SELECT %s FROM orders WHERE %s ORDER BY n DESC LIMIT %d OFFSET %d",
		orderColumns, strings.Join(where, " AND "), limit, offset), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := []Order{}
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		found = append(found, o)
	}
	return found, rows.Err()
}

// order is an open order as the matcher keeps it.
type order struct {
	n                   int64
	account, side, kind string
	symbol, until       string
	shares              int64
	limit               Cents
	held                Cents
	placedAt            Moment
	expiresAt           Moment
}

func openOrders(ctx context.Context, q querier) ([]*order, error) {
	rows, err := q.QueryContext(ctx, `SELECT n, account, side, type, symbol, until, shares, COALESCE(lim, 0), held, placed_at,
		COALESCE(expires_at, 0) FROM orders WHERE status = 'open' ORDER BY n`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found []*order
	for rows.Next() {
		var o order
		if err := rows.Scan(&o.n, &o.account, &o.side, &o.kind, &o.symbol, &o.until, &o.shares, &o.limit, &o.held, &o.placedAt, &o.expiresAt); err != nil {
			return nil, err
		}
		found = append(found, &o)
	}
	return found, rows.Err()
}

// Activity is one entry of an account's activity.
type Activity struct {
	ID        string  `json:"id"`
	Account   string  `json:"account"`
	At        Moment  `json:"at"`
	Kind      string  `json:"kind"`
	Symbol    *string `json:"symbol"`
	Shares    int64   `json:"shares"`
	Price     Cents   `json:"price"`
	Amount    Cents   `json:"amount"`
	Fee       Cents   `json:"fee"`
	CashAfter Cents   `json:"cash_after"`
	OrderID   *string `json:"order_id"`
}

func listActivity(ctx context.Context, q querier, account string, offset, limit int) ([]Activity, error) {
	where, args := "TRUE", []any{}
	if account != "" {
		where, args = "account = ?", append(args, account)
	}
	rows, err := q.QueryContext(ctx, fmt.Sprintf(`SELECT n, account, at, kind, symbol, shares, price, amount, fee, cash_after, order_n
		FROM activity WHERE %s ORDER BY at DESC, n DESC LIMIT %d OFFSET %d`, where, limit, offset), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := []Activity{}
	for rows.Next() {
		var a Activity
		var n int64
		var orderN *int64
		if err := rows.Scan(&n, &a.Account, &a.At, &a.Kind, &a.Symbol, &a.Shares, &a.Price, &a.Amount, &a.Fee, &a.CashAfter, &orderN); err != nil {
			return nil, err
		}
		a.ID = "ac_" + strconv.FormatInt(n, 10)
		if orderN != nil {
			id := "or_" + strconv.FormatInt(*orderN, 10)
			a.OrderID = &id
		}
		found = append(found, a)
	}
	return found, rows.Err()
}

// Alert is a price alert as the API shows it.
type Alert struct {
	ID        string  `json:"id"`
	Symbol    string  `json:"symbol"`
	Above     *Cents  `json:"above"`
	Below     *Cents  `json:"below"`
	MadeAt    Moment  `json:"made_at"`
	WentOffAt *Moment `json:"went_off_at"`
	Price     *Cents  `json:"price"`
}

// alert is a waiting one as the matcher keeps it.
type alert struct {
	n            int64
	symbol       string
	above, below Cents
	madeAt       Moment
}

func listAlerts(ctx context.Context, q querier, offset, limit int) ([]Alert, error) {
	rows, err := q.QueryContext(ctx, fmt.Sprintf(`SELECT n, symbol, above, below, made_at, went_off_at, price FROM alerts
		ORDER BY n DESC LIMIT %d OFFSET %d`, limit, offset))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := []Alert{}
	for rows.Next() {
		var a Alert
		var n int64
		if err := rows.Scan(&n, &a.Symbol, &a.Above, &a.Below, &a.MadeAt, &a.WentOffAt, &a.Price); err != nil {
			return nil, err
		}
		a.ID = "al_" + strconv.FormatInt(n, 10)
		found = append(found, a)
	}
	return found, rows.Err()
}

func waitingAlerts(ctx context.Context, q querier) ([]*alert, error) {
	rows, err := q.QueryContext(ctx, "SELECT n, symbol, COALESCE(above, 0), COALESCE(below, 0), made_at FROM alerts WHERE went_off_at IS NULL ORDER BY n")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found []*alert
	for rows.Next() {
		var a alert
		if err := rows.Scan(&a.n, &a.symbol, &a.above, &a.below, &a.madeAt); err != nil {
			return nil, err
		}
		found = append(found, &a)
	}
	return found, rows.Err()
}

// Webhook is an address that gets the events.
type Webhook struct {
	ID     string `json:"id"`
	URL    string `json:"url"`
	Secret string `json:"secret,omitempty"`
	MadeAt Moment `json:"made_at"`
	n      int64
}

func listWebhooks(ctx context.Context, q querier) ([]Webhook, error) {
	rows, err := q.QueryContext(ctx, "SELECT n, url, secret, made_at FROM webhooks ORDER BY n")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found []Webhook
	for rows.Next() {
		var h Webhook
		if err := rows.Scan(&h.n, &h.URL, &h.Secret, &h.MadeAt); err != nil {
			return nil, err
		}
		h.ID = "wh_" + strconv.FormatInt(h.n, 10)
		found = append(found, h)
	}
	return found, rows.Err()
}

// number reads the number after a prefix such as or_.
func number(id, prefix string) (int64, bool) {
	rest, ok := strings.CutPrefix(id, prefix)
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseInt(rest, 10, 64)
	return n, err == nil && n > 0 && strconv.FormatInt(n, 10) == rest
}
