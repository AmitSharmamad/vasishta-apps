// Package app is Quill: a made-up market of invented stocks, and two accounts that trade on it.
package app

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
)

// berlin is the market's clock.
var berlin, _ = time.LoadLocation("Europe/Berlin")

// Cents is money, and prices, in euro cents. It is written as euros with two decimals.
type Cents int64

// MarshalJSON writes 1234 as 12.34.
func (c Cents) MarshalJSON() ([]byte, error) {
	sign, v := "", int64(c)
	if v < 0 {
		sign, v = "-", -v
	}
	return []byte(fmt.Sprintf("%s%d.%02d", sign, v/100, v%100)), nil
}

// UnmarshalJSON reads euros with at most two decimals.
func (c *Cents) UnmarshalJSON(b []byte) error {
	v, err := euros(string(b))
	*c = v
	return err
}

// euros reads 12.3 or 12.34 exactly; more decimals are refused.
func euros(text string) (Cents, error) {
	text = strings.TrimSpace(text)
	if text == "" || strings.ContainsAny(text, "eE+") {
		return 0, fmt.Errorf("%q is not an amount in euros", text)
	}
	whole, part, _ := strings.Cut(text, ".")
	if len(part) > 2 {
		return 0, fmt.Errorf("%s has more than two decimals", text)
	}
	negative := strings.HasPrefix(whole, "-")
	w, err := strconv.ParseInt(strings.TrimPrefix(whole, "-"), 10, 64)
	if err != nil || w > 1e12 {
		return 0, fmt.Errorf("%q is not an amount in euros", text)
	}
	p := int64(0)
	if part != "" {
		if p, err = strconv.ParseInt(part, 10, 64); err != nil || part[0] == '-' {
			return 0, fmt.Errorf("%q is not an amount in euros", text)
		}
		if len(part) == 1 {
			p *= 10
		}
	}
	v := Cents(w*100 + p)
	if negative {
		v = -v
	}
	return v, nil
}

// fee is €1 plus 0.1% of a value, the 0.1% rounded to the cent, half up.
func fee(value Cents) Cents { return 100 + (value+500)/1000 }

// cents rounds a price in euros as a float to the cent.
func cents(price float64) Cents { return Cents(math.Round(price * 100)) }

// Moment is a second of the app's time, as Unix seconds.
type Moment int64

const layout = "2006-01-02T15:04:05-07:00"

func (m Moment) Time() time.Time { return time.Unix(int64(m), 0).In(berlin) }

// MarshalJSON writes it as Berlin shows it, with the offset.
func (m Moment) MarshalJSON() ([]byte, error) { return json.Marshal(m.Time().Format(layout)) }

// UnmarshalJSON reads a time with an offset or Z, whole seconds, in the years 2000 to 2099.
func (m *Moment) UnmarshalJSON(b []byte) error {
	var text string
	if err := json.Unmarshal(b, &text); err != nil {
		return err
	}
	v, err := moment(text)
	*m = v
	return err
}

func moment(text string) (Moment, error) {
	t, err := time.Parse(time.RFC3339, text)
	if err != nil || t.Nanosecond() != 0 || t.Year() < 2000 || t.Year() > 2099 {
		return 0, fmt.Errorf("%q is not a time with an offset, in whole seconds, from 2000 to 2099", text)
	}
	return Moment(t.Unix()), nil
}

// day reads a date such as 2027-03-24 as Berlin's midnight.
func day(text string) (time.Time, error) {
	return time.ParseInLocation("2006-01-02", text, berlin)
}
