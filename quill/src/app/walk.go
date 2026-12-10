package app

import (
	"math"
	"time"
)

// Trading seconds in a day and in a year.
const (
	session = closes - opens + 1
	year    = 252 * session
)

// draw is a standard normal number that depends on nothing but the seed, a stream and a count, so
// that every price can be made again in the same order.
func draw(seed, stream uint64, n int64) float64 {
	u1 := float64(mix(seed^mix(stream*0x9e3779b97f4a7c15^uint64(n)))>>11) / (1 << 53)
	u2 := float64(mix(seed^mix(stream*0xbf58476d1ce4e5b9^uint64(n)^0x94d049bb133111eb))>>11) / (1 << 53)
	if u1 < 1e-300 {
		u1 = 1e-300
	}
	return math.Sqrt(-2*math.Log(u1)) * math.Cos(2*math.Pi*u2)
}

// uniform is a number from 0 to 1 in the same way.
func uniform(seed, stream uint64, n int64) float64 {
	return float64(mix(seed^mix(stream*0xd6e8feb86659fd93^uint64(n)))>>11) / (1 << 53)
}

// mix is SplitMix64's finaliser.
func mix(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

// The streams of draws.
const (
	marketStream    = 1_000_000
	overnightStream = 2_000_000
	volumeStream    = 3_000_000
	historyStream   = 4_000_000
)

// stock is one stock as the walk keeps it.
type stock struct {
	Symbol, Name, Sector string
	volatility, market   float64
	drift                float64
	fair, gap            float64
	// Today's session: its day, open, high, low, volume, and the close before it.
	day                             time.Time
	dayOpen, high, low, last, prior Cents
	volume                          int64
	haltedUntil                     Moment
	// pushed is the next price, when the controls ask for one.
	pushed Cents
}

// tick is one stock's price in one second.
type tick struct {
	At     Moment
	Symbol string
	Price  Cents
	Volume int64
}

// notice is something the stream tells besides prices.
type notice struct {
	At     Moment `json:"at"`
	Kind   string `json:"kind"`
	Symbol string `json:"symbol,omitempty"`
	Until  Moment `json:"until,omitempty"`
}

// walk is every stock's price, second by second.
type walk struct {
	seed   uint64
	stocks []*stock
}

func newWalk(seed int64, given []StockData) *walk {
	w := &walk{seed: uint64(seed)}
	for _, g := range given {
		w.stocks = append(w.stocks, &stock{
			Symbol: g.Symbol, Name: g.Name, Sector: g.Sector, volatility: g.Volatility, market: g.Market,
			drift: g.Drift, fair: float64(g.Price) / 100, last: g.Price, prior: g.Price, dayOpen: g.Price,
			high: g.Price, low: g.Price,
		})
	}
	return w
}

func (w *walk) find(symbol string) *stock {
	for _, s := range w.stocks {
		if s.Symbol == symbol {
			return s
		}
	}
	return nil
}

// step moves every stock that trades by one second of an open market, and gives its prices and
// what happened besides.
func (w *walk) step(s Moment) ([]tick, []notice) {
	today := midnight(s)
	m := draw(w.seed, marketStream, int64(s))
	var ticks []tick
	var notices []notice
	if s == at(today, opens) {
		notices = append(notices, notice{At: s, Kind: "open"})
	}
	for i, k := range w.stocks {
		if !k.day.Equal(today) && k.newDay(w.seed, i, today) {
			notices = append(notices, notice{At: s, Kind: "resumed", Symbol: k.Symbol})
		}
		if k.haltedUntil > s {
			continue
		}
		if k.haltedUntil == s {
			notices = append(notices, notice{At: s, Kind: "resumed", Symbol: k.Symbol})
			k.haltedUntil = 0
		}
		sd := k.volatility / math.Sqrt(year)
		z := math.Sqrt(k.market)*m + math.Sqrt(1-k.market)*draw(w.seed, uint64(i), int64(s))
		k.gap = k.gap*(1-math.Ln2/(5*session)) + sd*z
		k.fair *= math.Exp(k.drift / year)
		pushed := k.pushed > 0
		if pushed {
			k.gap = math.Log(float64(k.pushed) / 100 / k.fair)
			k.pushed = 0
		}
		price := k.fair * math.Exp(k.gap)
		first := k.volume == 0
		if !first {
			if limit := float64(k.dayOpen) / 100; price >= limit*1.08 || price <= limit*0.92 {
				// The walk stops at the limit; a price the controls pushed is that price, and halts there.
				switch {
				case pushed:
				case price > limit:
					price = limit * 1.08
				default:
					price = limit * 0.92
				}
				k.gap = math.Log(price / k.fair)
				k.haltedUntil = min(s+300, at(today, closes)+1)
				notices = append(notices, notice{At: s, Kind: "halted", Symbol: k.Symbol, Until: k.haltedUntil})
			}
		}
		c := max(cents(price), 1)
		if first {
			k.dayOpen, k.high, k.low = c, c, c
		}
		k.last, k.high, k.low = c, max(k.high, c), min(k.low, c)
		v := 1 + int64(uniform(w.seed, volumeStream+uint64(i), int64(s))*400)
		k.volume += v
		ticks = append(ticks, tick{s, k.Symbol, c, v})
	}
	if s == at(today, closes) {
		notices = append(notices, notice{At: s, Kind: "closed"})
	}
	return ticks, notices
}

// newDay starts a session: the last price becomes the close before it, and the gap moves once,
// by at most 3%. It says whether a halt that ran to a close ended with it.
func (k *stock) newDay(seed uint64, i int, today time.Time) bool {
	k.day, k.prior, k.volume = today, k.last, 0
	ended := k.haltedUntil != 0 && k.haltedUntil < at(today, opens)
	if ended {
		k.haltedUntil = 0
	}
	k.dayOpen, k.high, k.low = k.last, k.last, k.last
	move := draw(seed, overnightStream+uint64(i), today.Unix()) * k.volatility / math.Sqrt(252) * 0.5
	k.gap += math.Max(-math.Log(1.03), math.Min(math.Log(1.03), move))
	return ended
}

// split divides every price kept by n.
func (k *stock) split(n int64) {
	k.fair /= float64(n)
	if k.pushed > 0 {
		k.pushed = max((k.pushed+Cents(n)/2)/Cents(n), 1)
	}
	for _, c := range []*Cents{&k.dayOpen, &k.high, &k.low, &k.last, &k.prior} {
		*c = max((*c+Cents(n)/2)/Cents(n), 1)
	}
}

// history is the made-up past before the start: four prices a minute for the last minuteDays
// trading days, and four a day before them, scaled so that the last close is each stock's price
// at the start.
func history(seed int64, given []StockData, start Moment, days, minuteDays int) []tick {
	var all []tick
	m := newWalk(seed, given)
	for i, k := range m.stocks {
		from := len(all)
		k.fair, k.gap = 1, 0
		price := 1.0
		for d, today := range previousDays(start, days) {
			move := draw(m.seed, historyStream+overnightStream+uint64(i), today.Unix()) * k.volatility / math.Sqrt(252) * 0.5
			k.gap += math.Max(-math.Log(1.03), math.Min(math.Log(1.03), move))
			detailed := d >= days-minuteDays
			var open, high, low float64
			var volume int64
			for minute := 0; minute < session/60; minute++ {
				for q := 0; q < 4; q++ {
					n := int64(d)*100_000 + int64(minute)*4 + int64(q)
					sd := k.volatility / math.Sqrt(252*510*4)
					z := math.Sqrt(k.market)*draw(m.seed, historyStream+marketStream, n) + math.Sqrt(1-k.market)*draw(m.seed, historyStream+uint64(i), n)
					k.gap = k.gap*(1-math.Ln2/(5*510*4)) + sd*z
					k.fair *= math.Exp(k.drift / (252 * 510 * 4))
					price = k.fair * math.Exp(k.gap)
					v := 1 + int64(uniform(m.seed, historyStream+volumeStream+uint64(i), n)*6000)
					if minute == 0 && q == 0 {
						open, high, low = price, price, price
					}
					high, low, volume = math.Max(high, price), math.Min(low, price), volume+v
					if detailed {
						all = append(all, tick{at(today, opens+minute*60+q*15), k.Symbol, Cents(math.Float64bits(price)), v})
					}
				}
			}
			if !detailed {
				each := volume / 4
				for _, t := range []struct {
					second int
					p      float64
				}{{opens, open}, {11 * 3600, high}, {13 * 3600, low}, {closes - 59, price}} {
					all = append(all, tick{at(today, t.second), k.Symbol, Cents(math.Float64bits(t.p)), each})
				}
			}
		}
		scale := float64(given[i].Price) / 100 / price
		for j := from; j < len(all); j++ {
			all[j].Price = max(cents(math.Float64frombits(uint64(all[j].Price))*scale), 1)
		}
		// The last close is the price at the start, exactly.
		if len(all) > from {
			all[len(all)-1].Price = given[i].Price
		}
	}
	return all
}
