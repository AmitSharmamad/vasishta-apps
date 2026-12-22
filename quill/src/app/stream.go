package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// hub hands each second's prices to the streams that are open.
type hub struct {
	mu      sync.Mutex
	clients map[chan piece]map[string]bool
	// recent are the notices of the last day, for a stream that comes back with Last-Event-ID, and
	// sent counts what was published.
	recent []notice
	sent   int64
}

// piece is what one publish sent to a stream, numbered.
type piece struct {
	n   int64
	out []byte
}

func newHub() *hub { return &hub{clients: map[chan piece]map[string]bool{}} }

// Price is one stock's price in one second, as the stream sends it.
type Price struct {
	Symbol string `json:"symbol"`
	Price  Cents  `json:"price"`
	Volume int64  `json:"volume"`
}

// frame is one server-sent event.
func frame(id Moment, event string, data any) []byte {
	b, _ := json.Marshal(data)
	if id == 0 {
		return []byte(fmt.Sprintf("event: %s\ndata: %s\n\n", event, b))
	}
	return []byte(fmt.Sprintf("id: %d\nevent: %s\ndata: %s\n\n", id, event, b))
}

func pricesFor(ticks []tick, want map[string]bool) []Price {
	found := []Price{}
	for _, t := range ticks {
		if want[t.Symbol] {
			found = append(found, Price{t.Symbol, t.Price, t.Volume})
		}
	}
	return found
}

// publish sends a second to every stream without waiting: one that can't keep up is closed, and
// comes back with Last-Event-ID.
func (h *hub) publish(s Moment, ticks []tick, notices []notice) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sent++
	h.recent = append(h.recent, notices...)
	for len(h.recent) > 0 && h.recent[0].At < s-86400 {
		h.recent = h.recent[1:]
	}
	for c, want := range h.clients {
		var out []byte
		for _, n := range notices {
			if n.Symbol == "" || want[n.Symbol] {
				out = append(out, frame(0, "market", n)...)
			}
		}
		if found := pricesFor(ticks, want); len(found) > 0 {
			out = append(out, frame(s, "prices", map[string]any{"at": s, "prices": found})...)
		}
		if len(out) == 0 {
			continue
		}
		select {
		case c <- piece{h.sent, out}:
		default:
			delete(h.clients, c)
			close(c)
		}
	}
}

// EndStreams closes every stream, for the end of the app.
func (w *World) EndStreams() { w.hub.end() }

// end closes every stream.
func (h *hub) end() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		delete(h.clients, c)
		close(c)
	}
	h.recent = nil
}

// since are the notices after a second for the stocks wanted, and the number of the last publish.
func (h *hub) since(after Moment, want map[string]bool) ([]notice, int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var found []notice
	for _, n := range h.recent {
		if n.At > after && (n.Symbol == "" || want[n.Symbol]) {
			found = append(found, n)
		}
	}
	return found, h.sent
}

// Stream answers GET /stream: what was missed after Last-Event-ID, then each second as it comes.
func (w *World) Stream(rw http.ResponseWriter, r *http.Request, symbols []string, origin string) {
	flusher, ok := rw.(http.Flusher)
	if !ok {
		http.Error(rw, "no streaming", http.StatusInternalServerError)
		return
	}
	want := map[string]bool{}
	for _, s := range symbols {
		want[s] = true
	}
	c := make(chan piece, 256)
	w.hub.mu.Lock()
	w.hub.clients[c] = want
	w.hub.mu.Unlock()
	defer func() {
		w.hub.mu.Lock()
		if _, ok := w.hub.clients[c]; ok {
			delete(w.hub.clients, c)
			close(c)
		}
		w.hub.mu.Unlock()
	}()
	h := rw.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	if origin != "" {
		h.Set("Access-Control-Allow-Origin", origin)
	}
	rw.WriteHeader(http.StatusOK)
	fmt.Fprint(rw, ": prices of Quill\n\n")
	sent := int64(0)
	if last, err := strconv.ParseInt(r.Header.Get("Last-Event-ID"), 10, 64); err == nil {
		if sent, err = w.catchUp(r.Context(), rw, Moment(last), symbols); err != nil {
			// Going on would skip what was missed: the client comes back for it.
			log.Print(err)
			return
		}
	}
	flusher.Flush()
	beat := time.NewTicker(15 * time.Second)
	defer beat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case p, open := <-c:
			if !open {
				return
			}
			// What the catch-up sent already, prices and notices, is left out.
			if p.n <= sent {
				continue
			}
			if _, err := rw.Write(p.out); err != nil {
				return
			}
		case <-beat.C:
			fmt.Fprint(rw, ": still here\n\n")
		}
		flusher.Flush()
	}
}

// catchUp sends every second after last, back to one day, prices and notices in their order, and
// gives the number of the last publish it covers: nothing published after it is in what it sent.
func (w *World) catchUp(ctx context.Context, rw http.ResponseWriter, last Moment, symbols []string) (int64, error) {
	want := map[string]bool{}
	for _, s := range symbols {
		want[s] = true
	}
	// Under the world's lock nothing is published: the time, the notices and the count agree.
	w.mu.Lock()
	now := w.now
	err := w.flush(ctx)
	if err == nil && w.stale {
		err = errors.New("ClickHouse lacks prices that are still to be written")
	}
	last = max(last, dayBack(now))
	notices, upTo := w.hub.since(last, want)
	w.mu.Unlock()
	if last >= now {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	ticks, err := w.prices.since(ctx, last, now, symbols)
	if err != nil {
		return 0, err
	}
	tell := func(through Moment) {
		for len(notices) > 0 && notices[0].At <= through {
			rw.Write(frame(0, "market", notices[0]))
			notices = notices[1:]
		}
	}
	for i := 0; i < len(ticks); {
		j := i
		for j < len(ticks) && ticks[j].At == ticks[i].At {
			j++
		}
		tell(ticks[i].At)
		rw.Write(frame(ticks[i].At, "prices", map[string]any{"at": ticks[i].At, "prices": pricesFor(ticks[i:j], want)}))
		i = j
	}
	tell(now)
	return upTo, nil
}
