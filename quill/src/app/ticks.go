package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// prices is ClickHouse, over its HTTP port: the ticks, and the candles that views make of them.
type prices struct {
	address, user, password string
	client                  *http.Client
}

// The tables. Each tick lands in ticks; the two views fold it into minute and day candles.
var schema = []string{
	`CREATE TABLE IF NOT EXISTS made (data String) ENGINE = TinyLog`,
	`CREATE TABLE IF NOT EXISTS ticks (symbol LowCardinality(String), at DateTime('UTC'), price Int64, volume UInt32)
	 ENGINE = MergeTree ORDER BY (symbol, at)`,
	`CREATE TABLE IF NOT EXISTS candles_minute (symbol LowCardinality(String), minute DateTime('UTC'),
	 open AggregateFunction(argMin, Int64, DateTime('UTC')), high SimpleAggregateFunction(max, Int64),
	 low SimpleAggregateFunction(min, Int64), close AggregateFunction(argMax, Int64, DateTime('UTC')),
	 volume SimpleAggregateFunction(sum, UInt64))
	 ENGINE = AggregatingMergeTree ORDER BY (symbol, minute)`,
	`CREATE MATERIALIZED VIEW IF NOT EXISTS candles_minute_view TO candles_minute AS
	 SELECT symbol, toStartOfMinute(at) AS minute, argMinState(price, at) AS open, max(price) AS high,
	 min(price) AS low, argMaxState(price, at) AS close, sum(toUInt64(volume)) AS volume
	 FROM ticks GROUP BY symbol, minute`,
	`CREATE TABLE IF NOT EXISTS candles_day (symbol LowCardinality(String), day Date,
	 open AggregateFunction(argMin, Int64, DateTime('UTC')), high SimpleAggregateFunction(max, Int64),
	 low SimpleAggregateFunction(min, Int64), close AggregateFunction(argMax, Int64, DateTime('UTC')),
	 volume SimpleAggregateFunction(sum, UInt64))
	 ENGINE = AggregatingMergeTree ORDER BY (symbol, day)`,
	`CREATE MATERIALIZED VIEW IF NOT EXISTS candles_day_view TO candles_day AS
	 SELECT symbol, toDate(at, 'Europe/Berlin') AS day, argMinState(price, at) AS open, max(price) AS high,
	 min(price) AS low, argMaxState(price, at) AS close, sum(toUInt64(volume)) AS volume
	 FROM ticks GROUP BY symbol, day`,
}

func (p *prices) do(ctx context.Context, query string, body io.Reader) ([]byte, error) {
	u := p.address + "/?" + url.Values{"query": {query}, "date_time_input_format": {"best_effort"}, "output_format_json_quote_64bit_integers": {"0"}}.Encode()
	if body == nil {
		body = strings.NewReader("")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, body)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(p.user, p.password)
	answer, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ClickHouse: %w", err)
	}
	defer answer.Body.Close()
	out, err := io.ReadAll(answer.Body)
	if answer.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ClickHouse answered %s: %s", answer.Status, bytes.TrimSpace(out))
	}
	return out, err
}

func (p *prices) setUp(ctx context.Context) error {
	for _, statement := range schema {
		if _, err := p.do(ctx, statement, nil); err != nil {
			return err
		}
	}
	return nil
}

// remake drops every tick and candle and writes a history, then the name of the data it was made
// from: only a history written whole is named.
func (p *prices) remake(ctx context.Context, from string, past []tick) error {
	for _, table := range []string{"made", "ticks", "candles_minute", "candles_day"} {
		if _, err := p.do(ctx, "TRUNCATE TABLE "+table, nil); err != nil {
			return err
		}
	}
	if _, err := p.add(ctx, past); err != nil {
		return err
	}
	_, err := p.do(ctx, "INSERT INTO made FORMAT TabSeparated", strings.NewReader(from+"\n"))
	return err
}

// made is the name of the data the history was made from, or nothing.
func (p *prices) made(ctx context.Context) (string, error) {
	out, err := p.do(ctx, "SELECT any(data) FROM made", nil)
	return strings.TrimSpace(string(out)), err
}

// add writes ticks, a hundred thousand at a time, each part whole, and says how many it wrote.
func (p *prices) add(ctx context.Context, ticks []tick) (int, error) {
	written := 0
	for written < len(ticks) {
		n := min(len(ticks)-written, 100_000)
		var b bytes.Buffer
		for _, t := range ticks[written : written+n] {
			fmt.Fprintf(&b, "%s\t%d\t%d\t%d\n", t.Symbol, t.At, t.Price, t.Volume)
		}
		if _, err := p.do(ctx, "INSERT INTO ticks FORMAT TabSeparated", &b); err != nil {
			return written, err
		}
		written += n
	}
	return written, nil
}

// last is the second of the newest tick after the start, or 0.
func (p *prices) last(ctx context.Context, after Moment) (Moment, error) {
	out, err := p.do(ctx, fmt.Sprintf("SELECT toUnixTimestamp(max(at)) FROM ticks WHERE at > toDateTime(%d)", after), nil)
	if err != nil {
		return 0, err
	}
	var s int64
	_, err = fmt.Sscan(string(out), &s)
	return Moment(s), err
}

// Candle is one minute or one day of a stock.
type Candle struct {
	At     Moment `json:"at"`
	Open   Cents  `json:"open"`
	High   Cents  `json:"high"`
	Low    Cents  `json:"low"`
	Close  Cents  `json:"close"`
	Volume int64  `json:"volume"`
}

// candles reads them from the views, from and to inclusive.
func (p *prices) candles(ctx context.Context, symbol, per string, from, to Moment) ([]Candle, error) {
	key, table, start := "minute", "candles_minute", "toUnixTimestamp(minute)"
	bounds := fmt.Sprintf("minute >= toDateTime(%d) AND minute <= toDateTime(%d)", from, to)
	if per == "day" {
		key, table, start = "day", "candles_day", "toUnixTimestamp(toDateTime(day, 'Europe/Berlin'))"
		bounds = fmt.Sprintf("day >= toDate(toDateTime(%d), 'Europe/Berlin') AND day <= toDate(toDateTime(%d), 'Europe/Berlin')", from, to)
	}
	query := fmt.Sprintf(`SELECT %s AS at, argMinMerge(open) AS open, max(high) AS high, min(low) AS low,
		argMaxMerge(close) AS close, sum(volume) AS volume FROM %s WHERE symbol = '%s' AND %s
		GROUP BY %s ORDER BY %s FORMAT JSONEachRow`, start, table, symbol, bounds, key, key)
	out, err := p.do(ctx, query, nil)
	if err != nil {
		return nil, err
	}
	found := []Candle{}
	lines := bufio.NewScanner(bytes.NewReader(out))
	lines.Buffer(make([]byte, 1<<20), 1<<20)
	for lines.Scan() {
		var row struct {
			At                     int64 `json:"at"`
			Open, High, Low, Close int64
			Volume                 json.Number
		}
		if err := json.Unmarshal(lines.Bytes(), &row); err != nil {
			return nil, err
		}
		v, _ := row.Volume.Int64()
		found = append(found, Candle{Moment(row.At), Cents(row.Open), Cents(row.High), Cents(row.Low), Cents(row.Close), v})
	}
	return found, lines.Err()
}

// since reads the ticks after a second, up to another, for a stream that comes back.
func (p *prices) since(ctx context.Context, after, upTo Moment, symbols []string) ([]tick, error) {
	query := fmt.Sprintf(`SELECT toUnixTimestamp(at), symbol, price, volume FROM ticks
		WHERE at > toDateTime(%d) AND at <= toDateTime(%d) AND symbol IN ('%s') ORDER BY at, symbol FORMAT TabSeparated`,
		after, upTo, strings.Join(symbols, "','"))
	out, err := p.do(ctx, query, nil)
	if err != nil {
		return nil, err
	}
	var found []tick
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		var t tick
		var s int64
		if _, err := fmt.Sscanf(line, "%d\t%s\t%d\t%d", &s, &t.Symbol, &t.Price, &t.Volume); err != nil {
			return nil, err
		}
		t.At = Moment(s)
		found = append(found, t)
	}
	return found, nil
}

func newPrices(address, user, password string) *prices {
	return &prices{address: strings.TrimRight(address, "/"), user: user, password: password, client: &http.Client{Timeout: 2 * time.Minute}}
}
