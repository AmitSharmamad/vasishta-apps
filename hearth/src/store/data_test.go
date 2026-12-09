package store

import (
	"os"
	"testing"
)

func TestTheStartingDataFollowsTheRules(t *testing.T) {
	text, err := os.ReadFile("../../data/hearth.json")
	if err != nil {
		t.Fatal(err)
	}
	home, err := loaded(text)
	if err != nil {
		t.Fatal(err)
	}
	if home.Now.String() != "2027-03-22T09:00:00+01:00" {
		t.Fatal(home.Now)
	}
}
