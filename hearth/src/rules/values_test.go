package rules

import (
	"encoding/json"
	"testing"
)

func TestMomentsAreReadStrictlyAndWrittenAsInBerlin(t *testing.T) {
	for text, want := range map[string]string{
		"2027-03-22T08:00:00Z":      "2027-03-22T09:00:00+01:00",
		"2027-03-22T13:30:00+05:30": "2027-03-22T09:00:00+01:00",
		"2027-03-28T01:00:00Z":      "2027-03-28T03:00:00+02:00",
		"2099-12-31T23:59:59+01:00": "2099-12-31T23:59:59+01:00",
	} {
		if got, err := ReadMoment(text); err != nil || got.String() != want {
			t.Errorf("%s is read as %s, %v", text, got, err)
		}
	}
	for _, text := range []string{
		"", "2027-03-22", "2027-03-22T08:00:00", "2027-03-22T08:00:00.5Z", "2027-03-22T8:00:00Z", "2027-02-29T08:00:00Z",
		"2027-03-22 08:00:00Z", "2027-03-22T08:00:00,0Z", "1999-12-31T22:00:00Z", "2100-01-01T00:00:00+01:00",
		"2027-03-22T24:00:00Z", "2027-03-22T08:00:00.5000Z", "2027-03-22T08:00:00,0000Z",
	} {
		if got, err := ReadMoment(text); err == nil {
			t.Errorf("%s is read as %s", text, got)
		}
	}
}

func TestADayIsTheOneInBerlin(t *testing.T) {
	for text, hours := range map[string]Moment{
		"2027-03-27T12:00:00+01:00": 24, "2027-03-28T12:00:00+02:00": 23, "2027-10-31T12:00:00+01:00": 25,
	} {
		at, err := ReadMoment(text)
		if err != nil {
			t.Fatal(err)
		}
		if got := (at.midnight(1) - at.midnight(0)) / hour; got != hours {
			t.Errorf("%s has %d hours", text, got)
		}
	}
}

func TestTenths(t *testing.T) {
	for text, want := range map[string]Tenths{"21.5": 215, "21": 210, "-0.5": -5, "2.15e1": 215, "0.3": 3, "1000000000": 10_000_000_000} {
		if got, err := ReadTenths([]byte(text)); err != nil || got != want {
			t.Errorf("%s is read as %d, %v", text, got, err)
		}
	}
	for _, text := range []string{"21.55", `"21"`, "true", "1e300", "0.01"} {
		if got, err := ReadTenths([]byte(text)); err == nil {
			t.Errorf("%s is read as %d", text, got)
		}
	}
	if text, err := json.Marshal([]Tenths{215, 210, -5, 184127300}); err != nil || string(text) != "[21.5,21,-0.5,18412730]" {
		t.Errorf("%s, %v", text, err)
	}
}

func TestAHalfIsRoundedUpwards(t *testing.T) {
	for _, one := range [][3]int64{{5, 2, 3}, {4, 2, 2}, {10, 3, 3}, {11, 3, 4}, {-5, 2, -2}, {-7, 2, -3}, {-11, 3, -4}, {0, 4, 0}} {
		if got := divided(one[0], one[1]); got != one[2] {
			t.Errorf("%d / %d gave %d and not %d", one[0], one[1], got, one[2])
		}
	}
}
