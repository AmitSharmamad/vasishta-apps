package rules

import "slices"

// The things that happen at a device.
const (
	Water        = "water"
	Dry          = "dry"
	Turned       = "turned"
	Offline      = "offline"
	Online       = "online"
	ReadingTwice = "reading_twice"
)

// Happenings lists what can happen at a device; some are named like the event they make.
var Happenings = []string{
	Water, Dry, Opened, Closed, Locked, Unlocked, Turned, WashingStarted, Offline, Online, BatteryLow, ReadingTwice,
}

// happens lists the kinds that a thing can happen to; those not named here happen to any.
var happens = map[string][]string{
	Water:          {WaterSensor},
	Dry:            {WaterSensor},
	Opened:         {Lock, WindowContact},
	Closed:         {Lock, WindowContact},
	Locked:         {Lock},
	Unlocked:       {Lock},
	Turned:         {Thermostat},
	WashingStarted: {WashingMachine},
	ReadingTwice:   {Thermostat, Meter},
}

// Happening is one of them at one device; only turned has a target.
type Happening struct {
	Name     string
	DeviceID string
	Target   Tenths
}

// Happen makes something happen at a device that no command asked for.
func (h *Home) Happen(what Happening) error {
	name := what.Name
	d, err := h.device(what.DeviceID)
	if err != nil {
		return err
	}
	if !canHappen(name, d) {
		return Refuse(CannotDo, "'%s' can't happen to %s, a %s", name, d.Name, d.Kind)
	}
	if !possible(name, d) {
		return Refuse(NotNow, "'%s' can't happen to %s as it is now", name, d.Name)
	}
	is := &d.Really
	switch name {
	case Offline:
		h.lose(d)
	case Online:
		h.back(d)
	case ReadingTwice:
		d.ReportedAt = h.Now
		h.tell(Readings, d.ID, *d.Last)
	case Water, Dry:
		is.Water = name == Water
	case Opened, Closed:
		is.Open = name == Opened
		is.Locked = is.Locked && !is.Open
	case Locked, Unlocked:
		is.Locked = name == Locked
	case Turned:
		is.Target = what.Target
	case WashingStarted:
		is.Washing, is.StartedAt, is.EndsAt = running, h.Now, h.Now+programme
	case BatteryLow:
		is.Battery = fallenTo
	}
	h.report(d, false)
	return nil
}

func canHappen(name string, d *Device) bool {
	if name == BatteryLow {
		return d.Really.Battery > 0
	}
	wanted, limited := happens[name]
	return !limited || slices.Contains(wanted, d.Kind)
}

// possible is whether it is not so already, and nothing stands in its way.
func possible(name string, d *Device) bool {
	is := d.Really
	return map[string]bool{
		Water: !is.Water, Dry: is.Water,
		Opened: !is.Open, Closed: is.Open,
		Locked: !is.Locked && !is.Open, Unlocked: is.Locked,
		Turned: true, WashingStarted: is.Washing == idle,
		Offline: d.Online(), Online: !d.Online(), ReadingTwice: d.Online(),
		BatteryLow: is.Battery > lowBattery,
	}[name]
}
