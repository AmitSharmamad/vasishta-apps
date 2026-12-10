package tests

import (
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"testing"
)

// proxy passes everything to ClickHouse, but can let some writes through and fail the next ones.
type proxy struct {
	*httptest.Server
	mu      sync.Mutex
	pass    int // writes still let through before failing
	fail    int // writes to fail after those
	address string
}

func between(address string) *proxy {
	target, _ := url.Parse(address)
	forward := httputil.NewSingleHostReverseProxy(target)
	p := &proxy{address: address}
	p.Server = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Query().Get("query"), "INSERT INTO ticks") {
			p.mu.Lock()
			broken := false
			switch {
			case p.pass > 0:
				p.pass--
			case p.fail > 0:
				p.fail--
				broken = true
			}
			p.mu.Unlock()
			if broken {
				http.Error(rw, "made to fail by the test", http.StatusServiceUnavailable)
				return
			}
		}
		forward.ServeHTTP(rw, r)
	}))
	return p
}

// breakWrites lets pass writes through, then fails the next fail.
func (p *proxy) breakWrites(pass, fail int) {
	p.mu.Lock()
	p.pass, p.fail = pass, fail
	p.mu.Unlock()
}

func (p *proxy) failing() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.fail
}

// clickhouse asks ClickHouse itself, as the app's owner, and gives the answer's text.
func clickhouse(t *testing.T, query string) string {
	t.Helper()
	req, _ := http.NewRequest("POST", flaky.address, strings.NewReader(query))
	req.SetBasicAuth("quill", "quill-test-writer")
	got, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer got.Body.Close()
	var b strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := got.Body.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			break
		}
	}
	if got.StatusCode != 200 {
		t.Fatalf("ClickHouse: %s", b.String())
	}
	return strings.TrimSpace(b.String())
}
