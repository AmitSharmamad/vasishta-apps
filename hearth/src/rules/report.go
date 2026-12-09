package rules

import (
	"encoding/json"
	"slices"
)

// The types of event.
const (
	Opened         = "opened"
	Closed         = "closed"
	Locked         = "locked"
	Unlocked       = "unlocked"
	TargetChanged  = "target_changed"
	LightChanged   = "light_changed"
	WaterFound     = "water_found"
	WaterGone      = "water_gone"
	WashingStarted = "washing_started"
	WashingPaused  = "washing_paused"
	WashingResumed = "washing_resumed"
	WashingDone    = "washing_done"
	BatteryLow     = "battery_low"
	DeviceLost     = "device_lost"
	DeviceBack     = "device_back"
)

// EventTypes lists them.
var EventTypes = []string{
	Opened, Closed, Locked, Unlocked, TargetChanged, LightChanged, WaterFound, WaterGone,
	WashingStarted, WashingPaused, WashingResumed, WashingDone, BatteryLow, DeviceLost, DeviceBack,
}

// nobody lists the events that no person makes.
var nobody = []string{WaterFound, WaterGone, WashingDone, BatteryLow, DeviceLost, DeviceBack}

// Event is one thing a device told of, as it is also published.
type Event struct {
	ID       string          `json:"id"`
	Type     string          `json:"type"`
	DeviceID string          `json:"device_id"`
	Device   string          `json:"device"`
	Room     string          `json:"room"`
	At       Moment          `json:"at"`
	By       string          `json:"by"`
	State    json.RawMessage `json:"state"`
}

// Reading is what a device measured at one moment, as it is also published.
type Reading struct {
	ID          string  `json:"id"`
	DeviceID    string  `json:"device_id"`
	Device      string  `json:"device"`
	Room        string  `json:"room"`
	MeasuredAt  Moment  `json:"measured_at"`
	Temperature *Tenths `json:"temperature,omitempty"`
	Humidity    *int64  `json:"humidity,omitempty"`
	EnergyWh    *int64  `json:"energy_wh,omitempty"`
	// ReceivedAt is the time of the first record that told of it.
	ReceivedAt Moment `json:"-"`
}

// value is one measure in tenths.
func (r Reading) value(measure string) Tenths {
	switch measure {
	case Temperature:
		return *r.Temperature
	case Humidity:
		return Tenths(*r.Humidity * 10)
	default:
		return Tenths(*r.EnergyWh * 10)
	}
}

// report tells of everything that is not as the device last reported, if it can be reached.
func (h *Home) report(d *Device, byCommand bool) {
	if !d.Online() {
		return
	}
	was := d.Reported
	d.Reported = d.Really
	for _, event := range differences(was, d.Really) {
		by := "hand"
		if byCommand {
			by = "command"
		}
		h.event(d, event, by)
	}
}

// differences names the events between two states, in the order of rule 13.
func differences(was, is State) []string {
	var found []string
	add := func(differs bool, event string) {
		if differs {
			found = append(found, event)
		}
	}
	add(was.Battery > lowBattery && is.Battery <= lowBattery, BatteryLow)
	add(was.Locked && !is.Locked, Unlocked)
	add(!was.Open && is.Open, Opened)
	add(was.Open && !is.Open, Closed)
	add(!was.Locked && is.Locked, Locked)
	add(was.Target != is.Target, TargetChanged)
	add(was.On != is.On || was.Brightness != is.Brightness, LightChanged)
	add(!was.Water && is.Water, WaterFound)
	add(was.Water && !is.Water, WaterGone)
	started := is.StartedAt != was.StartedAt && is.Washing != idle
	add(started, WashingStarted)
	if !started && was.Washing != is.Washing {
		add(true, map[string]string{running: WashingResumed, paused: WashingPaused, idle: WashingDone}[is.Washing])
	}
	return found
}

func (h *Home) event(d *Device, event, by string) {
	if slices.Contains(nobody, event) {
		by = "device"
	}
	d.ReportedAt = h.Now
	state, err := json.Marshal(d.state(d.Reported))
	if err != nil {
		panic(err) // A state is plain numbers and words.
	}
	made := Event{h.number("ev"), event, d.ID, d.Name, d.Room, h.Now, by, state}
	h.Events = append(h.Events, made)
	h.tell(Events, d.ID, made)
	h.judgeEvent(d, made)
}

// receive takes a reading that a device sends for the first time.
func (h *Home) receive(d *Device, reading Reading) {
	reading.ReceivedAt = h.Now
	d.Last, d.ReportedAt = &reading, h.Now
	h.Readings[d.ID] = append(h.Readings[d.ID], reading)
	h.tell(Readings, d.ID, reading)
	h.judgeReading(d, reading)
}

// Remember takes a reading from a record that told of it. One that was sent twice is the last one.
func (h *Home) Remember(reading Reading) {
	known := h.Readings[reading.DeviceID]
	if len(known) == 0 || known[len(known)-1].ID != reading.ID {
		h.Readings[reading.DeviceID] = append(known, reading)
	}
}

// lose is the moment a device can no longer be reached (9).
func (h *Home) lose(d *Device) {
	reported := d.ReportedAt
	h.event(d, DeviceLost, "")
	d.OfflineSince, d.ReportedAt = h.Now, reported
}

// back is the moment it can be reached again (10).
func (h *Home) back(d *Device) {
	d.OfflineSince = 0
	h.event(d, DeviceBack, "")
	unsent := d.Unsent
	d.Unsent = nil
	for _, reading := range unsent {
		h.receive(d, reading)
	}
	h.report(d, false)
	for at := range h.Commands {
		if h.Commands[at].DeviceID == d.ID && h.Commands[at].Status == waiting {
			h.carryOut(d, &h.Commands[at])
		}
	}
}
