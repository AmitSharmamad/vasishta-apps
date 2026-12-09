package rules

import (
	"maps"
	"slices"
)

// The kinds of device.
const (
	Thermostat     = "thermostat"
	Light          = "light"
	Lock           = "lock"
	WaterSensor    = "water_sensor"
	WindowContact  = "window_contact"
	WashingMachine = "washing_machine"
	Meter          = "meter"
)

// The states of a washing machine.
const (
	idle    = "idle"
	running = "running"
	paused  = "paused"
)

const (
	programme  = 90 * minute
	lowBattery = 15
	fallenTo   = 10
)

// The measures.
const (
	Temperature = "temperature"
	Humidity    = "humidity"
	EnergyWh    = "energy_wh"
)

// Measures lists them.
var Measures = []string{Temperature, Humidity, EnergyWh}

// kind is what a kind of device can do, measure and tell of.
type kind struct {
	actions  []string
	measures []string
	events   []string
}

var kinds = map[string]kind{
	Thermostat:     {[]string{SetTarget}, []string{Temperature, Humidity}, []string{TargetChanged}},
	Light:          {[]string{SetLight}, nil, []string{LightChanged}},
	Lock:           {[]string{LockIt, UnlockIt}, nil, []string{Opened, Closed, Locked, Unlocked}},
	WaterSensor:    {nil, nil, []string{WaterFound, WaterGone}},
	WindowContact:  {nil, nil, []string{Opened, Closed}},
	WashingMachine: {[]string{Pause, Resume}, nil, []string{WashingStarted, WashingPaused, WashingResumed, WashingDone}},
	Meter:          {nil, []string{EnergyWh}, nil},
}

// Kinds lists them.
func Kinds() []string { return slices.Sorted(maps.Keys(kinds)) }

// Device is one thing in the flat. Reported is what it last told of itself and Really what is so.
type Device struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Room         string `json:"room"`
	Kind         string `json:"kind"`
	OfflineSince Moment `json:"offline_since,omitempty"`
	ReportedAt   Moment `json:"reported_at"`
	Reported     State  `json:"reported"`
	Really       State  `json:"really"`
	// Air is the temperature at a thermostat, and Damp its own number for the humidity (23).
	Air  Tenths `json:"air,omitempty"`
	Damp int64  `json:"damp,omitempty"`
	// Energy is a meter's count in tenths of a watt-second.
	Energy int64 `json:"energy,omitempty"`
	// Last is the reading it last sent, if it measures, and Unsent are those it keeps while offline (12).
	Last   *Reading  `json:"last"`
	Unsent []Reading `json:"unsent"`
}

// State is what a device can tell of itself; a kind uses only its own fields. Battery 0 means none.
type State struct {
	Battery     int    `json:"battery,omitempty"`
	Target      Tenths `json:"target,omitempty"`
	On          bool   `json:"on,omitempty"`
	Brightness  int    `json:"brightness,omitempty"`
	Locked      bool   `json:"locked,omitempty"`
	Open        bool   `json:"open,omitempty"`
	Water       bool   `json:"water,omitempty"`
	Washing     string `json:"washing,omitempty"`
	StartedAt   Moment `json:"started_at,omitempty"`
	EndsAt      Moment `json:"ends_at,omitempty"`
	SecondsLeft int64  `json:"seconds_left,omitempty"`
}

// Online is whether it can be reached.
func (d *Device) Online() bool { return d.OfflineSince == 0 }

func (d *Device) has(measure string) bool { return slices.Contains(kinds[d.Kind].measures, measure) }

// tells is whether the device can tell of this type of event.
func (d *Device) tells(event string) bool {
	switch event {
	case DeviceLost, DeviceBack:
		return true
	case BatteryLow:
		return d.Really.Battery > 0
	default:
		return slices.Contains(kinds[d.Kind].events, event)
	}
}
