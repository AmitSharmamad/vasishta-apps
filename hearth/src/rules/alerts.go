package rules

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Rule says when an alert goes off: a measure beyond a limit for some minutes, or an event.
type Rule struct {
	ID string `json:"id"`
	NewRule
}

// NewRule is a rule without its number. DeviceID nil means every device that has it.
type NewRule struct {
	Name     string  `json:"name"`
	DeviceID *string `json:"device_id"`
	Measure  *string `json:"measure"`
	Above    *Tenths `json:"above"`
	Below    *Tenths `json:"below"`
	Minutes  *int    `json:"minutes"`
	Event    *string `json:"event"`
}

// Raised is an alert that went off, as it is published.
type Raised struct {
	ID       string `json:"id"`
	RuleID   string `json:"rule_id"`
	Rule     string `json:"rule"`
	DeviceID string `json:"device_id"`
	Device   string `json:"device"`
	Room     string `json:"room"`
	At       Moment `json:"at"`
	Text     string `json:"text"`
	Cause    string `json:"cause"`
}

// Alert also knows when it was marked as seen.
type Alert struct {
	Raised
	SeenAt *Moment `json:"seen_at"`
}

var units = map[string]string{Temperature: "°C", Humidity: "%", EnergyWh: "Wh"}

var measureNames = map[string]string{Temperature: "temperature", Humidity: "humidity", EnergyWh: "meter count"}

// AddRule adds a rule that some device can fulfil (37).
func (h *Home) AddRule(rule NewRule) (Rule, error) {
	fits := func(d *Device) bool {
		if rule.Event != nil {
			return d.tells(*rule.Event)
		}
		return d.has(*rule.Measure)
	}
	if rule.DeviceID != nil {
		d, err := h.device(*rule.DeviceID)
		if err != nil {
			return Rule{}, err
		}
		if !fits(d) {
			return Rule{}, Refuse(CannotDo, "%s is a %s and does not have this measure or event", d.Name, d.Kind)
		}
	} else if !slices.ContainsFunc(h.Devices, func(d Device) bool { return fits(&d) }) {
		return Rule{}, Refuse(CannotDo, "no device has this measure or event")
	}
	made := Rule{h.number("ru"), rule}
	h.Rules = append(h.Rules, made)
	return made, nil
}

// DeleteRule deletes a rule and keeps its alerts (35).
func (h *Home) DeleteRule(id string) error {
	at := slices.IndexFunc(h.Rules, func(one Rule) bool { return one.ID == id })
	if at < 0 {
		return Refuse(NotFound, "there is no alert rule '%s'; GET /home lists them", id)
	}
	h.Rules = slices.Delete(h.Rules, at, at+1)
	maps.DeleteFunc(h.Standing, func(key string, _ bool) bool { return strings.HasPrefix(key, id+" ") })
	return nil
}

// See marks an alert as seen (36).
func (h *Home) See(id string) (Alert, error) {
	at := slices.IndexFunc(h.Alerts, func(one Alert) bool { return one.ID == id })
	if at < 0 {
		return Alert{}, Refuse(NotFound, "there is no alert '%s'; GET /alerts lists them", id)
	}
	if h.Alerts[at].SeenAt == nil {
		now := h.Now
		h.Alerts[at].SeenAt = &now
	}
	return h.Alerts[at], nil
}

func (r Rule) on(d *Device) bool { return r.DeviceID == nil || *r.DeviceID == d.ID }

// beyond is whether a value is past the limit; equal is not (30).
func (r Rule) beyond(value Tenths) bool {
	if r.Above != nil {
		return value > *r.Above
	}
	return value < *r.Below
}

func (h *Home) judgeEvent(d *Device, event Event) {
	for _, rule := range h.Rules {
		if rule.Event != nil && *rule.Event == event.Type && rule.on(d) {
			h.raise(rule, d, event.ID, fmt.Sprintf("%s: %s", d.Name, strings.ReplaceAll(event.Type, "_", " ")))
		}
	}
}

// judgeReading sets off each rule that becomes true by this reading (30 to 32).
func (h *Home) judgeReading(d *Device, reading Reading) {
	for _, rule := range h.Rules {
		if rule.Measure == nil || !d.has(*rule.Measure) || !rule.on(d) {
			continue
		}
		key := rule.ID + " " + d.ID
		value := reading.value(*rule.Measure)
		switch {
		case !rule.beyond(value):
			delete(h.Standing, key)
		case reading.MeasuredAt == h.Now && !h.Standing[key] && rule.unbroken(h.Readings[d.ID]):
			h.Standing[key] = true
			h.raise(rule, d, reading.ID, rule.text(d, value))
		}
	}
}

// unbroken is whether the last readings are all beyond the limit, back to one that is old enough. None
// is missing among them: an offline device keeps as many as the longest rule looks at.
func (r Rule) unbroken(readings []Reading) bool {
	last := readings[len(readings)-1].MeasuredAt
	for back := 0; ; back++ {
		at := len(readings) - 1 - back
		if at < 0 || !r.beyond(readings[at].value(*r.Measure)) {
			return false
		}
		if last-readings[at].MeasuredAt >= Moment(*r.Minutes*minute) {
			return true
		}
	}
}

func (r Rule) text(d *Device, value Tenths) string {
	side, limit := "above", r.Above
	if limit == nil {
		side, limit = "below", r.Below
	}
	unit := units[*r.Measure]
	text := fmt.Sprintf("%s: %s %s %s, %s %s %s", d.Name, measureNames[*r.Measure], value, unit, side, *limit, unit)
	if *r.Minutes > 0 {
		text += fmt.Sprintf(" for at least %d minutes", *r.Minutes)
	}
	return text
}

func (h *Home) raise(rule Rule, d *Device, cause, text string) {
	raised := Raised{h.number("al"), rule.ID, rule.Name, d.ID, d.Name, d.Room, h.Now, text, cause}
	h.Alerts = append(h.Alerts, Alert{Raised: raised})
	h.tell(Alerts, d.ID, raised)
}
