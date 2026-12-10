package signature

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// published signs AWS's own examples; it is in their documentation and opens nothing.
var published = Key{
	ID: "AKIDEXAMPLE", Secret: "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY", Region: "us-east-1", Service: "service",
}

var then = time.Date(2015, 8, 30, 12, 36, 0, 0, time.UTC)

// read takes a request apart by hand, since some of the examples are written in ways that Go's
// server refuses before any signature is looked at.
func read(text string) (*http.Request, []byte) {
	head, body, _ := strings.Cut(text, "\n\n")
	lines := strings.Split(strings.ReplaceAll(head, "\n ", " "), "\n")
	method, rest, _ := strings.Cut(lines[0], " ")
	request := &http.Request{Method: method, RequestURI: strings.TrimSuffix(rest, " HTTP/1.1"), Header: http.Header{}}
	for _, line := range lines[1:] {
		name, value, _ := strings.Cut(line, ":")
		if strings.EqualFold(name, "host") {
			request.Host = value
		} else {
			request.Header.Add(name, value)
		}
	}
	return request, []byte(strings.TrimSuffix(body, "\n"))
}

// The examples are the signing test suite of github.com/awslabs/aws-c-auth (Apache 2.0), without the
// ones for services that do not tidy the path, and the one whose session token is not signed.
func TestAWSPublishedExamples(t *testing.T) {
	text, err := os.ReadFile("testdata/aws.json")
	if err != nil {
		t.Fatal(err)
	}
	var examples []struct{ Name, Request string }
	if err := json.Unmarshal(text, &examples); err != nil {
		t.Fatal(err)
	}
	for _, one := range examples {
		request, body := read(one.Request)
		if err := published.Check(request, body, then); err != nil {
			t.Errorf("%s: %s", one.Name, err)
		}
	}
	if len(examples) != 30 {
		t.Errorf("%d examples were read", len(examples))
	}
}

const signed = `POST /?Param1=value1 HTTP/1.1
Host:example.amazonaws.com
X-Amz-Date:20150830T123600Z
Authorization:AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/20150830/us-east-1/service/aws4_request, SignedHeaders=host;x-amz-date, Signature=28038455d6de14eafc1f9222cf5aa6f1a96197d7deb8263271d420d138af7f11

`

func TestWhatIsRefused(t *testing.T) {
	request, body := read(signed)
	if err := published.Check(request, body, then); err != nil {
		t.Fatal(err)
	}
	changes := map[string][2]string{
		"method":       {"POST", "PUT"},
		"path":         {"/?", "/other?"},
		"query":        {"value1", "value2"},
		"host":         {"example.amazonaws", "other.amazonaws"},
		"date":         {"T123600Z", "T123601Z"},
		"key id":       {"AKIDEXAMPLE", "AKIDEXAMPLF"},
		"scope date":   {"20150830/", "20150831/"},
		"region":       {"us-east-1", "eu-1"},
		"service":      {"/service/", "/other/"},
		"signature":    {"7f11", "7f12"},
		"no signature": {"Signature=", "Other="},
		"algorithm":    {"AWS4-HMAC-SHA256", "AWS4-HMAC-SHA1"},
		"no date":      {"X-Amz-Date:", "Date:"},
		"not signed":   {"Authorization:", "X-Amz-Other:1\nAuthorization:"},
		"wrong hash":   {"Authorization:", "X-Amz-Content-Sha256:UNSIGNED-PAYLOAD\nAuthorization:"},
		"body":         {"\n\n", "\n\nmore"},
	}
	for name, change := range changes {
		request, body := read(strings.Replace(signed, change[0], change[1], 1))
		if published.Check(request, body, then) == nil {
			t.Errorf("another %s was taken", name)
		}
	}
	other := published
	other.Secret = "other"
	if other.Check(request, body, then) == nil {
		t.Error("another secret was taken")
	}
}

func TestFiveMinutesAreIncluded(t *testing.T) {
	request, body := read(signed)
	for apart, good := range map[time.Duration]bool{
		5 * time.Minute: true, -5 * time.Minute: true,
		// The stamp has whole seconds; the real time does not.
		5*time.Minute + 900*time.Millisecond: true, -5*time.Minute + 900*time.Millisecond: true,
		5*time.Minute + time.Second: false, -5*time.Minute - time.Second: false,
	} {
		if err := published.Check(request, body, then.Add(apart)); (err == nil) != good {
			t.Errorf("%s apart: %v", apart, err)
		}
	}
}
