package store

import "testing"

// The wanted text was worked out with openssl: printf '1803888000.{"id":"x"}' | openssl dgst -sha256 -hmac secret-key
func TestTheSignature(t *testing.T) {
	const want = "t=1803888000,v1=0160cedd476641c7f931bc6624b8241f8f578e4a8e4853c4b172d23ab07caa4e"
	if got := Signature("secret-key", 1803888000, `{"id":"x"}`); got != want {
		t.Fatal(got)
	}
}
