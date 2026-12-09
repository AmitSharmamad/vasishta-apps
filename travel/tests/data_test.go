package tests

import (
	"encoding/json"
	"net/http"
	"os"
	"testing"
)

// The starting data loads through the rules, and the trips that others know of are exactly right.
func TestTheStartingData(t *testing.T) {
	a := start(t)
	data, err := os.ReadFile("../data/travel.json")
	a.must(err)
	a.controlled(http.MethodPost, "/reset", json.RawMessage(data))
	flights := a.good(http.MethodGet, "/bookings/SKY-48213", nil)
	out, home := flights["flights"].([]any)[0].(Object), flights["flights"].([]any)[1].(Object)
	for _, one := range [][2]any{
		{flights["paid_cents"], 23840.0}, {flights["status"], "confirmed"},
		{out["flight"], "SL 412"}, {out["departs"], "2027-04-07T09:40:00"}, {out["arrives"], "2027-04-07T12:20:00"},
		{home["flight"], "SL 417"}, {home["departs"], "2027-04-09T14:55:00"}, {home["arrives"], "2027-04-09T19:35:00"},
	} {
		if one[0] != one[1] {
			t.Errorf("%v is not %v", one[0], one[1])
		}
	}
	hotel := a.good(http.MethodGet, "/bookings/SKY-48214", nil)
	if hotel["due_at_hotel_cents"] != 31200.0 || hotel["stay"].(Object)["free_to_cancel_until"] != "2027-04-05T18:00:00" {
		t.Error(hotel)
	}
	london := a.good(http.MethodGet, "/bookings/SKY-47102", nil)["history"].([]any)
	if about := london[2].(Object)["about"]; about != "SL 233 on 2027-02-11 to SL 231 on 2027-02-12" {
		t.Error(about)
	}
	if all := a.good(http.MethodGet, "/bookings", nil)["bookings"].([]any); len(all) != 12 {
		t.Error(len(all))
	}
}
