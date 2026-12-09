package rules

import (
	"maps"
	"slices"
)

// Electricity is the contract.
type Electricity struct {
	Supplier     string `json:"supplier"`
	Customer     string `json:"customer"`
	MonthlyCents int    `json:"monthly_cents"`
	CentsPerKWh  int    `json:"cents_per_kwh"`
}

// Home is everything that is kept. Each list stands by number, lowest first. A copy shares the
// readings and the events with the first one: they are only added to, and only one copy lives on.
type Home struct {
	Start       Moment      `json:"start"`
	Now         Moment      `json:"now"`
	Name        string      `json:"name"`
	Electricity Electricity `json:"electricity"`
	// Counts are the meter's counts at each midnight before Start, and at Start.
	Counts   []Count   `json:"counts"`
	Devices  []Device  `json:"devices"`
	Commands []Command `json:"commands"`
	Away     *Away     `json:"away"`
	Rules    []Rule    `json:"rules"`
	// Standing holds each rule on a measure that went off for a device and was not false since (31).
	Standing map[string]bool `json:"standing"`
	Alerts   []Alert         `json:"alerts"`
	Webhooks []Webhook       `json:"webhooks"`
	// Numbers are the last ones given for each kind of id.
	Numbers map[string]int `json:"numbers"`

	// Events and Readings, by device and by time, are kept as the records that told of them.
	Events   []Event              `json:"-"`
	Readings map[string][]Reading `json:"-"`
	// Told is what is to be published since it was last taken.
	Told []Record `json:"-"`
}

// Count is what the meter showed at a moment.
type Count struct {
	At       Moment `json:"at"`
	EnergyWh int64  `json:"energy_wh"`
}

// The topics.
const (
	Readings = "home.readings"
	Events   = "home.events"
	Alerts   = "home.alerts"
)

// Topics lists them.
var Topics = []string{Readings, Events, Alerts}

// Record is one thing to publish: a Reading, an Event or a Raised.
type Record struct {
	Topic    string
	DeviceID string
	At       Moment
	Body     any
}

// Webhook is an address that is told when an alert goes off.
type Webhook struct {
	ID     string `json:"id"`
	URL    string `json:"url"`
	Secret string `json:"secret"`
}

// Copy is a home that can be changed with the first one left as it was.
func (h *Home) Copy() *Home {
	c := *h
	c.Devices = slices.Clone(h.Devices)
	c.Commands = slices.Clone(h.Commands)
	c.Rules = slices.Clone(h.Rules)
	c.Standing = maps.Clone(h.Standing)
	c.Alerts = slices.Clone(h.Alerts)
	c.Webhooks = slices.Clone(h.Webhooks)
	c.Numbers = maps.Clone(h.Numbers)
	c.Readings = maps.Clone(h.Readings)
	c.Told = nil
	return &c
}

// number gives the next id of a kind, never one that was used before (43).
func (h *Home) number(prefix string) string {
	h.Numbers[prefix]++
	return numbered(prefix, h.Numbers[prefix])
}

func (h *Home) tell(topic, deviceID string, body any) {
	h.Told = append(h.Told, Record{topic, deviceID, h.Now, body})
}

// device finds one, to be read or changed in its place.
func (h *Home) device(id string) (*Device, error) {
	at := slices.IndexFunc(h.Devices, func(one Device) bool { return one.ID == id })
	if at < 0 {
		return nil, Refuse(NotFound, "there is no device '%s'; GET /home lists them", id)
	}
	return &h.Devices[at], nil
}

// AddWebhook starts telling an address.
func (h *Home) AddWebhook(url, secret string) Webhook {
	hook := Webhook{h.number("wh"), url, secret}
	h.Webhooks = append(h.Webhooks, hook)
	return hook
}

// DeleteWebhook stops telling it.
func (h *Home) DeleteWebhook(id string) error {
	at := slices.IndexFunc(h.Webhooks, func(one Webhook) bool { return one.ID == id })
	if at < 0 {
		return Refuse(NotFound, "there is no webhook '%s'", id)
	}
	h.Webhooks = slices.Delete(h.Webhooks, at, at+1)
	return nil
}
