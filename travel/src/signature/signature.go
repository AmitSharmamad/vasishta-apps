// Package signature checks requests signed with AWS Signature Version 4 in the Authorization header.
package signature

import (
	"cmp"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"
)

const (
	algorithm  = "AWS4-HMAC-SHA256"
	ending     = "aws4_request"
	stamp      = "20060102T150405Z"
	dateHeader = "x-amz-date"
	hashHeader = "x-amz-content-sha256"
	tolerance  = 5 * time.Minute
	unreserved = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_.~"
)

// Key is the one key that may sign, and what it signs for.
type Key struct {
	ID, Secret, Region, Service string
}

// authorization is the header taken apart.
type authorization struct {
	credential, signature string
	signed                []string
}

// Check says why a request is not signed as it should be; nil when it is.
func (k Key) Check(request *http.Request, body []byte, now time.Time) error {
	given, err := parse(request.Header.Get("Authorization"))
	if err != nil {
		return err
	}
	at, err := time.Parse(stamp, request.Header.Get(dateHeader))
	if err != nil {
		return errors.New("send the time of signing in X-Amz-Date, like 20270322T080000Z")
	}
	if given.credential != k.ID+"/"+k.scope(at) {
		return errors.New("the credential must be your access key id, then /" + k.scope(at))
	}
	// X-Amz-Date has whole seconds, so the real time is compared at whole seconds too: five minutes
	// apart is still in.
	if apart := now.Truncate(time.Second).Sub(at); apart > tolerance || apart < -tolerance {
		return errors.New("X-Amz-Date is more than five minutes from the real time; sign again")
	}
	if err := covered(request.Header, given.signed); err != nil {
		return err
	}
	if sent := request.Header.Values(hashHeader); len(sent) > 0 && !slices.Equal(sent, []string{digest(body)}) {
		return errors.New("X-Amz-Content-Sha256 is not the SHA-256 of the body")
	}
	if !hmac.Equal([]byte(k.sign(at, canonical(request, given.signed, body))), []byte(given.signature)) {
		return errors.New("the signature does not match the request and the secret access key")
	}
	return nil
}

func (k Key) scope(at time.Time) string {
	return strings.Join([]string{at.Format("20060102"), k.Region, k.Service, ending}, "/")
}

func (k Key) sign(at time.Time, request string) string {
	key := []byte("AWS4" + k.Secret)
	for _, part := range strings.Split(k.scope(at), "/") {
		key = code(key, part)
	}
	text := strings.Join([]string{algorithm, at.Format(stamp), k.scope(at), digest([]byte(request))}, "\n")
	return hex.EncodeToString(code(key, text))
}

func code(key []byte, text string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(text))
	return mac.Sum(nil)
}

func digest(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func parse(header string) (authorization, error) {
	fields, found := strings.CutPrefix(header, algorithm+" ")
	if !found {
		return authorization{}, errors.New("send an Authorization header that starts with " + algorithm)
	}
	parts := map[string]string{}
	for _, part := range strings.Split(fields, ",") {
		name, value, _ := strings.Cut(strings.TrimSpace(part), "=")
		parts[name] = value
	}
	given := authorization{
		credential: parts["Credential"], signature: parts["Signature"], signed: strings.Split(parts["SignedHeaders"], ";"),
	}
	if len(parts) != 3 || given.credential == "" || given.signature == "" || parts["SignedHeaders"] == "" {
		return authorization{}, errors.New("the Authorization header needs Credential, SignedHeaders and Signature")
	}
	return given, nil
}

// covered checks that the headers that matter were signed, and that they are listed in order.
func covered(headers http.Header, signed []string) error {
	needed := []string{"host"}
	for name := range headers {
		if lower := strings.ToLower(name); strings.HasPrefix(lower, "x-amz-") {
			needed = append(needed, lower)
		}
	}
	for _, name := range needed {
		if !slices.Contains(signed, name) {
			return errors.New("sign the header " + name + " too")
		}
	}
	if !slices.IsSorted(signed) || strings.ToLower(strings.Join(signed, ";")) != strings.Join(signed, ";") {
		return errors.New("SignedHeaders must be in small letters and in order")
	}
	return nil
}

// canonical is the request written in the one way that both sides sign.
func canonical(request *http.Request, signed []string, body []byte) string {
	sent, query, _ := strings.Cut(request.RequestURI, "?")
	lines := []string{request.Method, canonicalPath(sent), canonicalQuery(query)}
	for _, name := range signed {
		values := request.Header.Values(name)
		if name == "host" {
			values = []string{request.Host}
		}
		trimmed := []string{}
		for _, value := range values {
			trimmed = append(trimmed, strings.Join(strings.Fields(value), " "))
		}
		lines = append(lines, name+":"+strings.Join(trimmed, ","))
	}
	return strings.Join(append(lines, "", strings.Join(signed, ";"), digest(body)), "\n")
}

// canonicalPath is the path as it was sent, without empty or dotted parts, and encoded once more.
func canonicalPath(sent string) string {
	clean := path.Clean("/" + sent)
	if clean != "/" && strings.HasSuffix(sent, "/") {
		clean += "/"
	}
	parts := strings.Split(clean, "/")
	for at, part := range parts {
		parts[at] = encode(part)
	}
	return strings.Join(parts, "/")
}

func canonicalQuery(sent string) string {
	pairs := [][2]string{}
	for _, pair := range strings.Split(sent, "&") {
		if name, value, _ := strings.Cut(pair, "="); pair != "" {
			pairs = append(pairs, [2]string{encode(decode(name)), encode(decode(value))})
		}
	}
	slices.SortFunc(pairs, func(one, other [2]string) int {
		return cmp.Or(cmp.Compare(one[0], other[0]), cmp.Compare(one[1], other[1]))
	})
	written := []string{}
	for _, pair := range pairs {
		written = append(written, pair[0]+"="+pair[1])
	}
	return strings.Join(written, "&")
}

// decode leaves a text that is not well encoded as it is; its signature then can't match.
func decode(text string) string {
	plain, err := url.QueryUnescape(text)
	if err != nil {
		return text
	}
	return plain
}

func encode(text string) string {
	var out strings.Builder
	for _, one := range []byte(text) {
		if strings.IndexByte(unreserved, one) >= 0 {
			out.WriteByte(one)
		} else {
			out.WriteString("%" + strings.ToUpper(hex.EncodeToString([]byte{one})))
		}
	}
	return out.String()
}
