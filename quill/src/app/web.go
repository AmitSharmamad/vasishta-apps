package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed openapi.json
var openapi []byte

// asked is a request with what the API reads from it.
type asked struct {
	*http.Request
	rw    http.ResponseWriter
	scope string
}

// handler answers one operation: an answer is written as JSON with the status, nil as 204.
type handler func(a asked) (any, error)

// server is the API and the controls of one world.
type server struct {
	w       *World
	origins []string
	tickets sync.Map
}

// fail writes an error in the one shape every error has.
func fail(rw http.ResponseWriter, status int, code, message string) {
	type fault struct {
		Code    string   `json:"code"`
		Message string   `json:"message"`
		Details struct{} `json:"details"`
	}
	write(rw, status, map[string]fault{"error": {code, message, struct{}{}}})
}

func write(rw http.ResponseWriter, status int, answer any) {
	rw.Header().Set("Content-Type", "application/json")
	rw.WriteHeader(status)
	if answer != nil {
		json.NewEncoder(rw).Encode(answer)
	}
}

// date sets an answer's Date, the app's time.
func (s *server) date(rw http.ResponseWriter) {
	rw.Header().Set("Date", s.w.Now().Time().UTC().Format(http.TimeFormat))
}

// dated gives every answer the app's time, those the mux makes by itself too.
func (s *server) dated(mux http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		s.date(rw)
		mux.ServeHTTP(rw, r)
	})
}

// run answers with what an operation gave, its status for success.
func (s *server) run(status int, scope string, h handler) http.HandlerFunc {
	return func(rw http.ResponseWriter, r *http.Request) {
		a := asked{Request: r, rw: rw}
		if scope != "" {
			got, ok, err := s.signedIn(r)
			if err != nil {
				broken(rw, err)
				return
			}
			if !ok {
				fail(rw, 401, "not_signed_in", "send Authorization: Bearer with a token from POST /oauth/token")
				return
			}
			if scope == "trade" && !strings.Contains(got, "trade") {
				fail(rw, 403, "not_allowed", "this token may read only; ask for the scope read trade")
				return
			}
			a.scope = got
		}
		answer, err := h(a)
		// The operation may have moved the time.
		s.date(rw)
		var f *Fault
		switch {
		case errors.As(err, &f):
			fail(rw, f.Status, f.Code, f.Message)
		case errors.Is(err, errStreamed):
		case err != nil:
			broken(rw, err)
		case answer == nil:
			rw.WriteHeader(http.StatusNoContent)
		default:
			code := status
			if c, ok := answer.(created); ok {
				code, answer = c.status, c.answer
			}
			write(rw, code, answer)
		}
	}
}

// broken answers what failed in the app itself.
func broken(rw http.ResponseWriter, err error) {
	log.Print(err)
	fail(rw, 500, "broken", "something went wrong in Quill")
}

// created is an answer whose status is not the operation's usual one.
type created struct {
	status int
	answer any
}

var errStreamed = errors.New("answered as a stream")

// missing answers what no pattern takes: 405 with the methods there are when the path is known
// with others, 404 when it is not known at all.
func missing(mux *http.ServeMux, what string) handler {
	return func(a asked) (any, error) {
		var allowed []string
		for _, method := range []string{"GET", "POST", "PUT", "DELETE"} {
			other := a.Request.Clone(a.Context())
			other.Method = method
			if _, pattern := mux.Handler(other); method != a.Method && pattern != "/" && pattern != "" {
				allowed = append(allowed, method)
			}
		}
		if len(allowed) > 0 {
			a.rw.Header().Set("Allow", strings.Join(allowed, ", "))
			return nil, &Fault{405, "wrong_method", a.URL.Path + " takes " + strings.Join(allowed, " or ") + ", not " + a.Method}
		}
		return nil, &Fault{404, "not_found", a.Method + " " + a.URL.Path + " is not " + what}
	}
}

func malformed(message string) error { return &Fault{400, "malformed", message} }

// signedIn reads the token, and gives its scope; an error says that it could not be looked up.
func (s *server) signedIn(r *http.Request) (string, bool, error) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || token == "" {
		return "", false, nil
	}
	var scope, id string
	err := s.w.db.QueryRowContext(r.Context(), "SELECT scope, client FROM tokens WHERE token = ? AND expires > ?", token, realNow().Unix()).Scan(&scope, &id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	// Tokens outlive a reset; the clients are the data's, so a token is only as good as its client now.
	c, ok := s.w.client(id)
	if !ok {
		return "", false, nil
	}
	if !slices.Contains(c.Scopes, "trade") {
		scope = "read"
	}
	return scope, true, nil
}

// body reads a JSON object into v, refusing names it does not know.
func (a asked) body(v any) error {
	text, err := io.ReadAll(io.LimitReader(a.Body, 1<<20))
	if err != nil {
		return malformed("the body can't be read")
	}
	d := json.NewDecoder(bytes.NewReader(text))
	d.DisallowUnknownFields()
	d.UseNumber()
	if err := d.Decode(v); err != nil {
		return malformed("the body is not the JSON object this call takes: " + err.Error())
	}
	if _, err := d.Token(); err != io.EOF {
		return malformed("the body has more after its JSON object")
	}
	return nil
}

// query reads the names a call takes and refuses others.
func (a asked) query(names ...string) (map[string]string, error) {
	found := map[string]string{}
	for name, values := range a.URL.Query() {
		if !slices.Contains(names, name) || len(values) != 1 {
			return nil, malformed("the query takes " + strings.Join(names, ", ") + " once each, not " + name)
		}
		found[name] = values[0]
	}
	return found, nil
}

func page(q map[string]string) (int, error) {
	if q["page"] == "" {
		return 1, nil
	}
	p, err := strconv.Atoi(q["page"])
	if err != nil || p < 1 || p > 1_000_000 {
		return 0, malformed("page is 1 to 1,000,000")
	}
	return p, nil
}

func (s *server) account(a asked) (string, error) {
	id := a.PathValue("account")
	if id != "depot" && id != "paper" {
		return "", &Fault{404, "not_found", "there is no account " + id + "; there are depot and paper"}
	}
	return id, nil
}

// API is what the agent calls.
func API(w *World, origins []string) http.Handler {
	s := &server{w: w, origins: origins}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /openapi.json", func(rw http.ResponseWriter, _ *http.Request) {
		rw.Header().Set("Content-Type", "application/json")
		rw.Write(openapi)
	})
	mux.HandleFunc("POST /oauth/token", s.run(200, "", s.token))
	mux.HandleFunc("GET /market", s.run(200, "read", s.market))
	mux.HandleFunc("GET /stocks", s.run(200, "read", s.stocks))
	mux.HandleFunc("GET /stocks/{symbol}/candles", s.run(200, "read", s.candles))
	mux.HandleFunc("GET /stream", s.stream)
	mux.HandleFunc("POST /stream/tickets", s.run(201, "read", s.ticket))
	mux.HandleFunc("GET /accounts/{account}", s.run(200, "read", s.showAccount))
	mux.HandleFunc("GET /accounts/{account}/positions", s.run(200, "read", s.positions))
	mux.HandleFunc("POST /accounts/{account}/orders", s.run(201, "trade", s.place))
	mux.HandleFunc("GET /accounts/{account}/orders", s.run(200, "read", s.orders))
	mux.HandleFunc("DELETE /orders/{id}", s.run(204, "trade", s.cancel))
	mux.HandleFunc("GET /accounts/{account}/activity", s.run(200, "read", s.activity))
	mux.HandleFunc("POST /accounts/paper/reset", s.run(200, "trade", s.resetPaper))
	mux.HandleFunc("GET /alerts", s.run(200, "read", s.alerts))
	mux.HandleFunc("POST /alerts", s.run(201, "trade", s.addAlert))
	mux.HandleFunc("DELETE /alerts/{id}", s.run(204, "trade", func(a asked) (any, error) { return nil, s.w.Drop(a.Context(), "alerts", "al_", a.PathValue("id")) }))
	mux.HandleFunc("POST /webhooks", s.run(201, "trade", s.addWebhook))
	mux.HandleFunc("DELETE /webhooks/{id}", s.run(204, "trade", func(a asked) (any, error) { return nil, s.w.Drop(a.Context(), "webhooks", "wh_", a.PathValue("id")) }))
	mux.HandleFunc("/", s.run(404, "", missing(mux, "a call of Quill")))
	return s.dated(mux)
}

// tokenLife is long, since Vasishta keeps the token it was given and does not ask again.
const tokenLife = 30 * 24 * time.Hour

// token gives a token for a client and a scope.
func (s *server) token(a asked) (any, error) {
	var form url.Values
	if strings.HasPrefix(a.Header.Get("Content-Type"), "application/json") {
		var j map[string]string
		if err := a.body(&j); err != nil {
			return nil, err
		}
		form = url.Values{}
		for k, v := range j {
			form.Set(k, v)
		}
	} else {
		if err := a.ParseForm(); err != nil {
			return nil, malformed("the body is not a form")
		}
		form = a.PostForm
	}
	id, secret := form.Get("client_id"), form.Get("client_secret")
	if u, p, ok := a.BasicAuth(); ok {
		id, secret = u, p
	}
	if form.Get("grant_type") != "client_credentials" {
		return nil, malformed("grant_type is client_credentials")
	}
	c, ok := s.w.client(id)
	if !ok || c.Secret != secret {
		return nil, &Fault{401, "not_signed_in", "unknown client or wrong secret"}
	}
	scope := strings.Join(strings.Fields(form.Get("scope")), " ")
	switch scope {
	case "":
		scope = strings.Join(c.Scopes, " ")
	case "read", "read trade", "trade read":
	default:
		return nil, malformed("scope is read, or read trade")
	}
	if strings.Contains(scope, "trade") {
		if !slices.Contains(c.Scopes, "trade") {
			return nil, &Fault{403, "not_allowed", "this client may only read"}
		}
		scope = "read trade"
	}
	raw := make([]byte, 24)
	rand.Read(raw)
	token := hex.EncodeToString(raw)
	if _, err := s.w.db.ExecContext(a.Context(), "INSERT INTO tokens VALUES (?, ?, ?, ?)", token, id, scope, realNow().Add(tokenLife).Unix()); err != nil {
		return nil, err
	}
	return map[string]any{"access_token": token, "token_type": "Bearer", "expires_in": int(tokenLife / time.Second), "scope": scope}, nil
}

func (w *World) client(id string) (Client, bool) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	c, ok := w.clients[id]
	return c, ok
}

func (s *server) market(a asked) (any, error) {
	if _, err := a.query(); err != nil {
		return nil, err
	}
	now := s.w.Now()
	today := midnight(now)
	next := nextOpen(now)
	if open(now) {
		next = nextOpen(closeOf(now) + 1)
	}
	return map[string]any{
		"now": now, "open": open(now), "trading_day": tradingDay(today), "next_open": next,
		"closes_at": closeOf(now), "hours": "09:00:00 to 17:29:59, Berlin, on trading days",
	}, nil
}

// Stock is a stock as the API shows it.
type Stock struct {
	Symbol        string  `json:"symbol"`
	Name          string  `json:"name"`
	Sector        string  `json:"sector"`
	Price         Cents   `json:"price"`
	Open          Cents   `json:"open"`
	High          Cents   `json:"high"`
	Low           Cents   `json:"low"`
	PreviousClose Cents   `json:"previous_close"`
	Change        Cents   `json:"change"`
	ChangePercent float64 `json:"change_percent"`
	Volume        int64   `json:"volume"`
	HaltedUntil   *Moment `json:"halted_until"`
}

func (w *World) stocks() (Moment, []Stock) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.stocksHeld()
}

// stocksHeld is stocks for one who holds the lock.
func (w *World) stocksHeld() (Moment, []Stock) {
	all := []Stock{}
	today := midnight(w.now)
	for _, k := range w.walk.stocks {
		st := Stock{Symbol: k.Symbol, Name: k.Name, Sector: k.Sector, Price: k.last, Open: k.dayOpen, High: k.high, Low: k.low, PreviousClose: k.prior, Volume: k.volume}
		if !k.day.Equal(today) {
			// Before today's first price: yesterday's close is the price, and nothing traded yet.
			st.Open, st.High, st.Low, st.Volume, st.PreviousClose = k.last, k.last, k.last, 0, k.last
		}
		st.Change = st.Price - st.PreviousClose
		st.ChangePercent = math.Round(float64(st.Change)/float64(st.PreviousClose)*10000) / 100
		if k.haltedUntil > w.now {
			h := k.haltedUntil
			st.HaltedUntil = &h
		}
		all = append(all, st)
	}
	return w.now, all
}

func (s *server) stocks(a asked) (any, error) {
	if _, err := a.query(); err != nil {
		return nil, err
	}
	now, all := s.w.stocks()
	return map[string]any{"now": now, "stocks": all}, nil
}

func (s *server) candles(a asked) (any, error) {
	q, err := a.query("per", "from", "to")
	if err != nil {
		return nil, err
	}
	symbol := a.PathValue("symbol")
	s.w.mu.RLock()
	known, d := s.w.walk.find(symbol) != nil, s.w.data
	s.w.mu.RUnlock()
	if !known {
		return nil, &Fault{404, "not_found", "there is no stock " + symbol}
	}
	if q["per"] != "minute" && q["per"] != "day" {
		return nil, malformed("per is minute or day")
	}
	from, err1 := moment(q["from"])
	to, err2 := moment(q["to"])
	if err1 != nil || err2 != nil {
		return nil, malformed("from and to are times with an offset, such as 2027-03-22T09:00:00+01:00")
	}
	if to < from {
		return nil, &Fault{422, "bad_range", "to is before from"}
	}
	if q["per"] == "minute" {
		if to-from > 7*86400 {
			return nil, &Fault{422, "bad_range", "minute candles cover at most 7 days at once"}
		}
		if days := previousDays(d.Start, max(d.History.MinuteDays, 1)); d.History.MinuteDays > 0 && from < Moment(days[0].Unix()) || d.History.MinuteDays == 0 && from < d.Start {
			return nil, &Fault{422, "bad_range", "minute candles begin " + strconv.Itoa(d.History.MinuteDays) + " trading days before the start"}
		}
	} else if to-from > 800*86400 {
		return nil, &Fault{422, "bad_range", "day candles cover at most 800 days at once"}
	}
	s.w.mu.Lock()
	err = s.w.flush(a.Context())
	s.w.mu.Unlock()
	if err != nil {
		return nil, err
	}
	found, err := s.w.prices.candles(a.Context(), symbol, q["per"], from, to)
	return map[string]any{"symbol": symbol, "per": q["per"], "candles": found}, err
}

// stream checks the token or the ticket and the stocks asked for, then streams.
func (s *server) stream(rw http.ResponseWriter, r *http.Request) {
	origin := ""
	if o := r.Header.Get("Origin"); o != "" && slices.Contains(s.origins, o) {
		origin = o
	}
	if origin != "" {
		rw.Header().Set("Access-Control-Allow-Origin", origin)
	}
	q := r.URL.Query()
	for name := range q {
		if name != "symbols" && name != "ticket" {
			fail(rw, 400, "malformed", "the query takes symbols and ticket")
			return
		}
	}
	// A ticket is checked first and used up last, so that a stream refused for its stocks leaves it.
	ticket := q.Get("ticket")
	if ticket != "" {
		until, ok := s.tickets.Load(ticket)
		if !ok || realNow().After(until.(time.Time)) {
			fail(rw, 401, "not_signed_in", "the ticket is unknown, used or older than 60 seconds")
			return
		}
	} else if _, ok, err := s.signedIn(r); err != nil {
		broken(rw, err)
		return
	} else if !ok {
		fail(rw, 401, "not_signed_in", "send Authorization: Bearer, or ticket= from POST /stream/tickets")
		return
	}
	_, all := s.w.stocks()
	var symbols []string
	for _, st := range all {
		symbols = append(symbols, st.Symbol)
	}
	if list := q.Get("symbols"); list != "" {
		asked := strings.Split(list, ",")
		for _, one := range asked {
			if !slices.Contains(symbols, one) {
				fail(rw, 404, "not_found", "there is no stock "+one)
				return
			}
		}
		symbols = asked
	}
	if _, ok := s.tickets.LoadAndDelete(ticket); ticket != "" && !ok {
		fail(rw, 401, "not_signed_in", "the ticket was used just now")
		return
	}
	s.w.Stream(rw, r, symbols, origin)
}

func (s *server) ticket(a asked) (any, error) {
	raw := make([]byte, 18)
	rand.Read(raw)
	t := hex.EncodeToString(raw)
	s.tickets.Range(func(old, until any) bool {
		if realNow().After(until.(time.Time)) {
			s.tickets.Delete(old)
		}
		return true
	})
	s.tickets.Store(t, realNow().Add(60*time.Second))
	// The page opens this address itself, so it keeps the scheme the request came on: a page served
	// over https may not open an http stream. Behind a proxy that ends TLS, the proxy says so.
	scheme := "http"
	forwarded, _, _ := strings.Cut(a.Header.Get("X-Forwarded-Proto"), ",")
	if a.TLS != nil || strings.EqualFold(strings.TrimSpace(forwarded), "https") {
		scheme = "https"
	}
	return map[string]any{"ticket": t, "url": scheme + "://" + a.Host + "/stream?ticket=" + t, "expires_in": 60}, nil
}

func (s *server) showAccount(a asked) (any, error) {
	id, err := s.account(a)
	if err != nil {
		return nil, err
	}
	if _, err := a.query(); err != nil {
		return nil, err
	}
	// The cash, the positions and the prices are read under the lock, so that no fill comes between.
	s.w.mu.RLock()
	defer s.w.mu.RUnlock()
	shown, err := s.w.account(a.Context(), s.w.db, id)
	if err != nil {
		return nil, err
	}
	held, err := s.w.valued(a.Context(), id)
	for _, p := range held {
		shown.SharesValue += p.Value
	}
	shown.Total, shown.Now = shown.Cash+shown.SharesValue, s.w.now
	return shown, err
}

// valued is an account's positions at the prices now, for one who holds the lock.
// Today's change of a position is what it is worth now, less what the shares held at the close
// before were worth then, less what was paid for shares bought today, plus what sold ones brought.
// Fees are not in it: they are in the gain.
func (w *World) valued(ctx context.Context, account string) ([]Position, error) {
	held, err := positions(ctx, w.db, account)
	if err != nil {
		return nil, err
	}
	now, all := w.stocksHeld()
	from := midnight(now).Unix()
	// Today's splits: shares traded before one count as split, as the position and the close are.
	type split struct {
		at Moment
		n  int64
	}
	splits := map[string][]split{}
	rows, err := w.db.QueryContext(ctx, "SELECT symbol, at, number FROM happenings WHERE kind = 'split' AND done AND at >= ?", from)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var symbol string
		var s split
		if err := rows.Scan(&symbol, &s.at, &s.n); err != nil {
			rows.Close()
			return nil, err
		}
		splits[symbol] = append(splits[symbol], s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = w.db.QueryContext(ctx, `SELECT symbol, kind, at, shares, shares * price FROM activity
		WHERE account = ? AND at >= ? AND kind IN ('buy', 'sell')`, account, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type traded struct{ shares, value int64 }
	today := map[string]traded{}
	for rows.Next() {
		var symbol, kind string
		var at Moment
		var t traded
		if err := rows.Scan(&symbol, &kind, &at, &t.shares, &t.value); err != nil {
			return nil, err
		}
		for _, s := range splits[symbol] {
			if s.at >= at {
				t.shares *= s.n
			}
		}
		if kind == "sell" {
			t.shares, t.value = -t.shares, -t.value
		}
		before := today[symbol]
		today[symbol] = traded{before.shares + t.shares, before.value + t.value}
	}
	for i, p := range held {
		for _, st := range all {
			if st.Symbol == p.Symbol {
				t := today[p.Symbol]
				held[i].Name, held[i].Price = st.Name, st.Price
				held[i].Value = Cents(p.Shares) * st.Price
				held[i].Gain = held[i].Value - p.Cost
				held[i].Today = held[i].Value - Cents(p.Shares-t.shares)*st.PreviousClose - Cents(t.value)
			}
		}
	}
	return held, rows.Err()
}

func (s *server) positions(a asked) (any, error) {
	id, err := s.account(a)
	if err != nil {
		return nil, err
	}
	if _, err := a.query(); err != nil {
		return nil, err
	}
	s.w.mu.RLock()
	defer s.w.mu.RUnlock()
	held, err := s.w.valued(a.Context(), id)
	return map[string]any{"now": s.w.now, "account": id, "positions": held}, err
}

func (s *server) place(a asked) (any, error) {
	id, err := s.account(a)
	if err != nil {
		return nil, err
	}
	var raw struct {
		Side          string       `json:"side"`
		Type          string       `json:"type"`
		Symbol        string       `json:"symbol"`
		Shares        json.Number  `json:"shares"`
		Limit         *json.Number `json:"limit"`
		Until         string       `json:"until"`
		ClientOrderID string       `json:"client_order_id"`
	}
	if err := a.body(&raw); err != nil {
		return nil, err
	}
	o := Asked{Side: raw.Side, Type: raw.Type, Symbol: raw.Symbol, Until: raw.Until, ClientOrderID: raw.ClientOrderID}
	// A number that isn't whole is left at 0, which the check refuses.
	o.Shares, _ = strconv.ParseInt(raw.Shares.String(), 10, 64)
	if raw.Limit != nil {
		c, err := euros(raw.Limit.String())
		if err != nil {
			return nil, malformed("limit is a price in euros with at most two decimals")
		}
		o.Limit = &c
	}
	if o.Until == "" {
		o.Until = "day"
	}
	if err := checkOrder(o); err != nil {
		return nil, err
	}
	placed, made, err := s.w.Place(a.Context(), id, o)
	if err != nil || made {
		return placed, err
	}
	return created{200, placed}, nil
}

func (s *server) orders(a asked) (any, error) {
	id, err := s.account(a)
	if err != nil {
		return nil, err
	}
	q, err := a.query("status", "page")
	if err != nil {
		return nil, err
	}
	if st := q["status"]; st != "" && !slices.Contains([]string{"open", "filled", "cancelled", "expired", "refused"}, st) {
		return nil, malformed("status is open, filled, cancelled, expired or refused")
	}
	p, err := page(q)
	if err != nil {
		return nil, err
	}
	found, err := listOrders(a.Context(), s.w.db, id, q["status"], (p-1)*50, 51)
	return listing("orders", found, p), err
}

func listing[T any](name string, found []T, p int) map[string]any {
	more := len(found) > 50
	if more {
		found = found[:50]
	}
	return map[string]any{name: found, "page": p, "more": more}
}

func (s *server) cancel(a asked) (any, error) { return nil, s.w.Cancel(a.Context(), a.PathValue("id")) }

func (s *server) activity(a asked) (any, error) {
	id, err := s.account(a)
	if err != nil {
		return nil, err
	}
	q, err := a.query("page")
	if err != nil {
		return nil, err
	}
	p, err := page(q)
	if err != nil {
		return nil, err
	}
	found, err := listActivity(a.Context(), s.w.db, id, (p-1)*50, 51)
	return listing("activity", found, p), err
}

func (s *server) resetPaper(a asked) (any, error) {
	var b struct {
		Cash json.Number `json:"cash"`
	}
	if err := a.body(&b); err != nil {
		return nil, err
	}
	c, err := euros(b.Cash.String())
	if err != nil || c < 10_000 || c > 100_000_000 {
		return nil, malformed("cash is €100 to €1,000,000, in euros")
	}
	return s.w.ResetPaper(a.Context(), c)
}

func (s *server) alerts(a asked) (any, error) {
	q, err := a.query("page")
	if err != nil {
		return nil, err
	}
	p, err := page(q)
	if err != nil {
		return nil, err
	}
	found, err := listAlerts(a.Context(), s.w.db, (p-1)*50, 51)
	return listing("alerts", found, p), err
}

func (s *server) addAlert(a asked) (any, error) {
	var b struct {
		Symbol string       `json:"symbol"`
		Above  *json.Number `json:"above"`
		Below  *json.Number `json:"below"`
	}
	if err := a.body(&b); err != nil {
		return nil, err
	}
	if (b.Above == nil) == (b.Below == nil) {
		return nil, malformed("give above or below, one of them")
	}
	read := func(n *json.Number) (*Cents, error) {
		if n == nil {
			return nil, nil
		}
		c, err := euros(n.String())
		if err != nil || c <= 0 {
			return nil, malformed("above and below are prices in euros")
		}
		return &c, nil
	}
	above, err1 := read(b.Above)
	below, err2 := read(b.Below)
	if err := errors.Join(err1, err2); err != nil {
		return nil, err
	}
	return s.w.AddAlert(a.Context(), b.Symbol, above, below)
}

func (s *server) addWebhook(a asked) (any, error) {
	var b struct {
		URL string `json:"url"`
	}
	if err := a.body(&b); err != nil {
		return nil, err
	}
	u, err := url.Parse(b.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(b.URL) > 2000 {
		return nil, malformed("url is an http or https address")
	}
	return s.w.AddWebhook(a.Context(), b.URL)
}
