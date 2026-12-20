package app

import (
	"crypto/tls"
	"net/http/httptest"
	"strings"
	"testing"
)

// Rule 29: the stream address a ticket gives keeps the scheme the page came on, since a page served
// over https may not open an http stream.
func TestTicketKeepsTheScheme(t *testing.T) {
	for _, c := range []struct {
		name, forwarded string
		tls             bool
		want            string
	}{
		{"plain", "", false, "http://quill.example/stream?ticket="},
		{"tls", "", true, "https://quill.example/stream?ticket="},
		{"proxy ends tls", "https", false, "https://quill.example/stream?ticket="},
		{"proxy chain", "HTTPS, http", false, "https://quill.example/stream?ticket="},
		{"proxy without tls", "http", false, "http://quill.example/stream?ticket="},
	} {
		r := httptest.NewRequest("POST", "http://quill.example/stream/tickets", nil)
		if c.forwarded != "" {
			r.Header.Set("X-Forwarded-Proto", c.forwarded)
		}
		if c.tls {
			r.TLS = &tls.ConnectionState{}
		}
		got, err := (&server{}).ticket(asked{Request: r})
		if err != nil {
			t.Fatal(err)
		}
		if url := got.(map[string]any)["url"].(string); !strings.HasPrefix(url, c.want) {
			t.Errorf("%s: %s, want %s…", c.name, url, c.want)
		}
	}
}
