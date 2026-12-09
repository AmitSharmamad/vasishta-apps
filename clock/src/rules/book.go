package rules

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Book is everything the clock keeps. Each list stands by number, lowest first. A record is
// replaced, and what its pointers lead to is never changed, so copying the lists copies the book.
type Book struct {
	Now      time.Time      `json:"now"`
	TimeZone string         `json:"time_zone"`
	Alarms   []Alarm        `json:"alarms"`
	Timers   []Timer        `json:"timers"`
	Rings    []Ring         `json:"rings"`
	Webhooks []Webhook      `json:"webhooks"`
	Counts   map[string]int `json:"counts"`
}

// Webhook is an address that is told when something goes off.
type Webhook struct {
	ID    string `json:"id"`
	URL   string `json:"url"`
	Token string `json:"token"`
}

// NewBook is an empty clock at a local time.
func NewBook(local, zone string) (Book, error) {
	now, err := LocalMoment(local, zone)
	return Book{Now: now, TimeZone: zone, Counts: map[string]int{}}, err
}

// LocalMoment reads a local time with no offset in a named zone.
func LocalMoment(local, zone string) (time.Time, error) {
	where, err := Zone(zone)
	if err != nil {
		return time.Time{}, err
	}
	wall, err := time.Parse("2006-01-02T15:04:05", local)
	if err != nil || wall.Nanosecond() != 0 || wall.Before(firstDay) || wall.After(lastDay) {
		return time.Time{}, Refuse(BadTime, "'%s' must be a local time like 2027-03-22T09:00:00", local)
	}
	return Moment(wall, where), nil
}

// Copy is a book that can be changed with the first one left as it was.
func (b Book) Copy() Book {
	b.Alarms = slices.Clone(b.Alarms)
	b.Timers = slices.Clone(b.Timers)
	b.Rings = slices.Clone(b.Rings)
	b.Webhooks = slices.Clone(b.Webhooks)
	counts := make(map[string]int, len(b.Counts))
	for prefix, count := range b.Counts {
		counts[prefix] = count
	}
	b.Counts = counts
	return b
}

// AddWebhook starts telling an address.
func (b *Book) AddWebhook(url, token string) Webhook {
	hook := Webhook{ID: b.number("wh"), URL: url, Token: token}
	b.Webhooks = append(b.Webhooks, hook)
	return hook
}

// DeleteWebhook stops telling it.
func (b *Book) DeleteWebhook(id string) error {
	at := slices.IndexFunc(b.Webhooks, func(one Webhook) bool { return one.ID == id })
	if at < 0 {
		return Refuse(NotFound, "there is no webhook '%s'", id)
	}
	b.Webhooks = slices.Delete(b.Webhooks, at, at+1)
	return nil
}

// number gives the next id of a kind, never one that was used before (38).
func (b *Book) number(prefix string) string {
	b.Counts[prefix]++
	return prefix + "_" + strconv.Itoa(b.Counts[prefix])
}

// where is the user's time zone, which was checked when it was set.
func (b *Book) where() *time.Location {
	where, err := Zone(b.TimeZone)
	if err != nil {
		panic(fmt.Sprintf("the kept time zone is gone: %v", err))
	}
	return where
}

func found(q string, texts ...string) bool {
	return slices.ContainsFunc(texts, func(text string) bool {
		return strings.Contains(strings.ToLower(text), strings.ToLower(q))
	})
}
