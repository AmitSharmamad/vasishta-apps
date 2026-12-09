package tests

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// Signer is Signature Version 4 written from its description. Each test makes one part wrong.
type Signer struct {
	algorithm, keyID, secret, region, service, end, day, date string
	signed                                                    []string
	hash                                                      string
	separator                                                 string
}

func hexSHA(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func keyed(key []byte, message string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(message))
	return mac.Sum(nil)
}

func signer(at time.Time, body []byte) Signer {
	return Signer{
		algorithm: "AWS4-HMAC-SHA256", keyID: keyID, secret: secret, region: "eu-1", service: "skylark", end: "aws4_request",
		day: at.UTC().Format("20060102"), date: at.UTC().Format("20060102T150405Z"),
		signed: []string{"host", "x-amz-date"}, hash: hexSHA(body), separator: ", ",
	}
}

// put signs the request as it is now and sets its headers.
func (s Signer) put(request *http.Request) {
	request.Header.Set("X-Amz-Date", s.date)
	path := strings.ReplaceAll(request.URL.EscapedPath(), "%", "%25")
	canonical := []string{request.Method, path, strings.ReplaceAll(request.URL.Query().Encode(), "+", "%20")}
	for _, name := range s.signed {
		value := request.Host
		if name != "host" {
			value = strings.Join(strings.Fields(strings.Join(request.Header.Values(name), ",")), " ")
		}
		canonical = append(canonical, name+":"+value)
	}
	canonical = append(canonical, "", strings.Join(s.signed, ";"), s.hash)
	scope := strings.Join([]string{s.day, s.region, s.service, s.end}, "/")
	key := []byte("AWS4" + s.secret)
	for _, part := range []string{s.day, s.region, s.service, s.end} {
		key = keyed(key, part)
	}
	text := strings.Join([]string{s.algorithm, s.date, scope, hexSHA([]byte(strings.Join(canonical, "\n")))}, "\n")
	request.Header.Set("Authorization", s.algorithm+" "+strings.Join([]string{
		"Credential=" + s.keyID + "/" + scope, "SignedHeaders=" + strings.Join(s.signed, ";"), "Signature=" + hex.EncodeToString(keyed(key, text)),
	}, s.separator))
}

// attempt is one request: what is changed before it is signed, in how it is signed, and after.
type attempt struct {
	what   string
	before func(*http.Request)
	with   func(*Signer)
	after  func(*http.Request)
}

func (a *App) try(one attempt) Reply {
	a.t.Helper()
	request, body := a.request(http.MethodPost, "/flight-searches", Object{"from": "BER", "to": "LIS", "day": "2027-04-07", "passengers": 1})
	if one.before != nil {
		one.before(request)
	}
	how := signer(a.clock.Now(), body)
	if one.with != nil {
		one.with(&how)
	}
	how.put(request)
	if one.after != nil {
		one.after(request)
	}
	return a.send(request)
}

func header(name, value string) func(*http.Request) {
	return func(request *http.Request) { request.Header.Set(name, value) }
}

func replaced(part, with string) func(*http.Request) {
	return func(request *http.Request) {
		request.Header.Set("Authorization", strings.Replace(request.Header.Get("Authorization"), part, with, 1))
	}
}

func late(a *App, by time.Duration) func(*Signer) {
	return func(s *Signer) {
		at := a.clock.Now().Add(by)
		s.day, s.date = at.Format("20060102"), at.Format("20060102T150405Z")
	}
}

func alsoSigned(names ...string) func(*Signer) {
	return func(s *Signer) {
		s.signed = append(s.signed, names...)
		slices.Sort(s.signed)
	}
}

func TestSignInEveryRightSignatureWorks(t *testing.T) {
	a := start(t)
	body := text(t, Object{"from": "BER", "to": "LIS", "day": "2027-04-07", "passengers": 1})
	for _, one := range []attempt{
		{what: "the least"},
		{what: "exactly five minutes ago", with: late(a, -5*time.Minute)},
		{what: "exactly five minutes ahead", with: late(a, 5*time.Minute)},
		{what: "no spaces between the parts", with: func(s *Signer) { s.separator = "," }},
		{what: "the hash is sent", before: header("X-Amz-Content-Sha256", hexSHA(body)), with: alsoSigned("x-amz-content-sha256")},
		{what: "more signed headers", before: header("X-Amz-Note", "  two   words "), with: alsoSigned("content-type", "x-amz-note")},
		{what: "another header is not signed", after: header("X-Note", "hello")},
	} {
		t.Run(one.what, func(t *testing.T) { same(t, "status", a.try(one).Status, http.StatusAccepted) })
	}
}

func TestSignInEveryWrongSignatureIsRefused(t *testing.T) {
	a := start(t)
	body := []byte(`{"from":"BER","to":"LGW","day":"2027-04-07","passengers":1}`)
	sent := text(t, Object{"from": "BER", "to": "LIS", "day": "2027-04-07", "passengers": 1})
	hash := func(value string) func(*Signer) {
		return func(s *Signer) {
			alsoSigned("x-amz-content-sha256")(s)
			s.hash = value
		}
	}
	for _, one := range []attempt{
		{what: "no Authorization", after: func(r *http.Request) { r.Header.Del("Authorization") }},
		{what: "no date", after: func(r *http.Request) { r.Header.Del("X-Amz-Date") }},
		{what: "empty Authorization", after: header("Authorization", "")},
		{what: "a bearer token", after: header("Authorization", "Bearer "+secret)},
		{what: "name and password", after: func(r *http.Request) { r.SetBasicAuth(keyID, secret) }},
		{what: "the algorithm alone", after: header("Authorization", "AWS4-HMAC-SHA256")},
		{what: "parts with nothing in them", after: header("Authorization", "AWS4-HMAC-SHA256 Credential=, SignedHeaders=, Signature=")},
		{what: "another algorithm", with: func(s *Signer) { s.algorithm = "AWS4-HMAC-SHA1" }},
		{what: "another secret", with: func(s *Signer) { s.secret = "other-secret" }},
		{what: "an empty secret", with: func(s *Signer) { s.secret = "" }},
		{what: "another key", with: func(s *Signer) { s.keyID = "other-key" }},
		{what: "no key", with: func(s *Signer) { s.keyID = "" }},
		{what: "another region", with: func(s *Signer) { s.region = "us-east-1" }},
		{what: "another service", with: func(s *Signer) { s.service = "s3" }},
		{what: "another end", with: func(s *Signer) { s.end = "aws5_request" }},
		{what: "the scope of yesterday", with: func(s *Signer) { s.day = a.clock.Now().AddDate(0, 0, -1).Format("20060102") }},
		{what: "a date that is none", with: func(s *Signer) { s.date = "today" }},
		{what: "a second too old", with: late(a, -5*time.Minute-time.Second)},
		{what: "a second too early", with: late(a, 5*time.Minute+time.Second)},
		{what: "a day old", with: late(a, -24*time.Hour)},
		{what: "the app's own time", with: func(s *Signer) { s.day, s.date = "20270322", "20270322T080000Z" }},
		{what: "host is not signed", with: func(s *Signer) { s.signed = []string{"x-amz-date"} }},
		{what: "the date is not signed", with: func(s *Signer) { s.signed = []string{"host"} }},
		{what: "an x-amz- header is not signed", before: header("X-Amz-Note", "hello")},
		{what: "a token is not signed", after: header("X-Amz-Security-Token", "hello")},
		{what: "the sent hash is not signed", before: header("X-Amz-Content-Sha256", hexSHA(sent))},
		{what: "an unsigned body", before: header("X-Amz-Content-Sha256", "UNSIGNED-PAYLOAD"), with: hash("UNSIGNED-PAYLOAD")},
		{what: "an unsigned body that is not said", with: func(s *Signer) { s.hash = "UNSIGNED-PAYLOAD" }},
		{what: "the hash of another body", before: header("X-Amz-Content-Sha256", hexSHA(body)), with: hash(hexSHA(body))},
		{what: "a wrong hash is sent, the right one signed", before: header("X-Amz-Content-Sha256", hexSHA(body)), with: hash(hexSHA(sent))},
		{what: "the date was changed", after: func(r *http.Request) {
			r.Header.Set("X-Amz-Date", a.clock.Now().Add(time.Second).Format("20060102T150405Z"))
		}},
		{what: "a signed header was changed", before: header("X-Amz-Note", "one"), with: alsoSigned("x-amz-note"), after: header("X-Amz-Note", "two")},
		{what: "a signed header was taken out", before: header("X-Amz-Note", "one"), with: alsoSigned("x-amz-note"), after: func(r *http.Request) { r.Header.Del("X-Amz-Note") }},
		{what: "the host was changed", after: func(r *http.Request) { r.Host = "elsewhere.example" }},
		{what: "the path was changed", after: func(r *http.Request) { r.URL.Path = "/hotel-searches" }},
		{what: "the method was changed", after: func(r *http.Request) { r.Method = http.MethodPut }},
		{what: "a parameter was added", after: func(r *http.Request) { r.URL.RawQuery = "kind=flight" }},
		{what: "the body was changed", after: func(r *http.Request) {
			other, err := http.NewRequest(http.MethodPost, r.URL.String(), bytes.NewReader(body))
			a.must(err)
			r.Body, r.ContentLength = other.Body, other.ContentLength
		}},
		{what: "the signature is cut short", after: func(r *http.Request) {
			value := r.Header.Get("Authorization")
			r.Header.Set("Authorization", value[:len(value)-2])
		}},
		{what: "the signature is missing", after: func(r *http.Request) {
			value, _, _ := strings.Cut(r.Header.Get("Authorization"), ", Signature=")
			r.Header.Set("Authorization", value)
		}},
		{what: "the signature is zeros", after: func(r *http.Request) {
			value, _, _ := strings.Cut(r.Header.Get("Authorization"), "Signature=")
			r.Header.Set("Authorization", value+"Signature="+strings.Repeat("0", 64))
		}},
		{what: "the scope was changed", after: replaced("/eu-1/", "/eu-2/")},
		{what: "the list of headers was changed", after: replaced("SignedHeaders=host;x-amz-date", "SignedHeaders=x-amz-date;host")},
	} {
		t.Run(one.what, func(t *testing.T) {
			reply := a.try(one)
			if reply.Status != http.StatusUnauthorized || dig(t, reply.Body, "error", "code") != "not_signed_in" {
				t.Error(reply)
			}
		})
	}
	same(t, "searches", a.call(http.MethodGet, "/searches/search_1", nil).Status, http.StatusNotFound)
}

func TestSignInInTheQueryIsNotOffered(t *testing.T) {
	a := start(t)
	query := url.Values{
		"X-Amz-Algorithm": {"AWS4-HMAC-SHA256"}, "X-Amz-Credential": {keyID + "/20261208/eu-1/skylark/aws4_request"}, "X-Amz-Date": {"20261208T120000Z"},
		"X-Amz-Expires": {"300"}, "X-Amz-SignedHeaders": {"host"}, "X-Amz-Signature": {strings.Repeat("a", 64)},
	}
	request, _ := a.request(http.MethodGet, "/bookings?"+query.Encode(), nil)
	a.isRefusal(a.send(request), "not_signed_in")
}

func TestSignInIsNeededEverywhereButForTheAPIFile(t *testing.T) {
	a := start(t)
	operations := 0
	for path, methods := range a.file.Paths {
		for method := range methods {
			operations++
			request, _ := a.request(strings.ToUpper(method), strings.ReplaceAll(path, "{id}", "x"), nil)
			a.isRefusal(a.send(request), "not_signed_in")
		}
	}
	same(t, "operations", operations, 12)
	request, _ := a.request(http.MethodGet, "/openapi.json", nil)
	request.Header.Set("Authorization", "AWS4-HMAC-SHA256 nonsense")
	same(t, "the API file", a.send(request).Body["openapi"], "3.1.0")
}

// Escaped letters in the path and the query are signed as AWS's own signer and mine do it.
func TestSignInWithEscapedLetters(t *testing.T) {
	a := start(t)
	for path, code := range map[string]string{
		"/bookings/SKY%201": "not_found", "/bookings/S%C3%A9%2F": "not_found", "/bookings?status=a%20b%2F%C3%A9": "malformed",
		"/bookings?status=x&kind=a%3Db": "malformed",
	} {
		request, body := a.request(http.MethodGet, path, nil)
		a.sign(request, body)
		a.isRefusal(a.send(request), code)
		request, body = a.request(http.MethodGet, path, nil)
		signer(a.clock.Now(), body).put(request)
		a.isRefusal(a.send(request), code)
	}
}

func TestSignInOutlivesARestartAndAReset(t *testing.T) {
	a := start(t)
	a.restart()
	a.reset(nil)
	a.forward("2027-04-01T08:00:00Z")
	same(t, "status", a.try(attempt{}).Status, http.StatusAccepted)
}

// A signer makes a path clean before it signs it, so these are signed rightly; but there is no such path.
func TestAPathWithEmptyOrDottedPartsIsNotFound(t *testing.T) {
	a := start(t)
	a.book(a.oneWay("flex", "SL 1", "2027-04-07", 1), "card", ann)
	for _, one := range []struct{ method, clean, sent string }{
		{http.MethodGet, "/bookings", "//bookings"}, {http.MethodGet, "/bookings", "/x/../bookings"},
		{http.MethodPost, "/bookings/SKY-10001/cancel", "/bookings//SKY-10001/cancel"},
	} {
		request, body := a.request(one.method, one.clean, nil)
		a.sign(request, body)
		request.URL.Path = one.sent
		a.isRefusal(a.send(request), "not_found")
	}
	same(t, "status", a.get("SKY-10001")["status"], "confirmed")
}
