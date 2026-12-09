package rules

import "slices"

// LongestStep is how far the time moves at once.
const LongestStep = 366 * day

// By the hour in Berlin: °C outside (22), percent more humidity (23), and the watts of the rest of
// the flat (24).
var (
	outside = [24]Tenths{5, 5, 4, 4, 4, 4, 4, 5, 6, 7, 9, 10, 11, 12, 12, 12, 11, 10, 9, 8, 7, 6, 6, 5}
	damper  = [24]int64{0, 0, 0, 0, 0, 0, 4, 8, 5, 2, 0, 0, 0, 0, 0, 0, 0, 1, 3, 4, 3, 2, 1, 0}
	watts   = [24]int64{
		60, 60, 60, 60, 60, 60, 60, 250, 250, 90, 90, 90, 90, 90, 90, 90, 90, 90, 330, 330, 330, 150, 150, 150,
	}
)

// What the air moves by in half an hour (21).
const (
	byWindow Tenths = 10
	warming  Tenths = 4
	cooling  Tenths = 2
)

// Energy is counted in tenths of a watt-second, so that it is always whole.
const (
	wattHour    = 10 * hour
	pump        = 10 * wattHour
	washingDraw = 600 * 10
)

// unsentMost is how many readings an offline device keeps (12).
const unsentMost = 48

// Forward moves the time; everything due on the way happens at its own moment (25).
func (h *Home) Forward(to Moment) error {
	if to < h.Now {
		return Refuse(BadTime, "the time only moves forward, and it is already %s", h.Now)
	}
	if to > h.Now+LongestStep || to > latest {
		return Refuse(BadTime, "move at most 366 days at once, and not past 2099")
	}
	for next := h.due(); next <= to; next = h.due() {
		h.move(next)
		if next%step == 0 {
			h.measure()
		}
		h.giveUp()
		h.finishWashing()
		h.turnAway()
	}
	h.move(to)
	return nil
}

// due is the next moment at which something happens by itself.
func (h *Home) due() Moment {
	next := h.Now - h.Now%step + step
	for _, command := range h.Commands {
		if command.Status == waiting {
			next = min(next, *command.WaitsUntil)
		}
	}
	for _, d := range h.Devices {
		if d.Really.Washing == running {
			next = min(next, d.Really.EndsAt)
		}
	}
	if h.Away != nil {
		next = min(next, h.Away.next())
	}
	return next
}

// move passes the time to a moment before which nothing happens, and counts the energy used (24).
// It never crosses a full hour, so one line of the table is enough.
func (h *Home) move(to Moment) {
	draw := watts[h.Now.Time().Hour()] * 10
	for _, d := range h.Devices {
		if d.Really.On {
			draw += int64(d.Really.Brightness)
		}
		if d.Really.Washing == running {
			draw += washingDraw
		}
	}
	h.count(draw * int64(to-h.Now))
	h.Now = to
}

func (h *Home) count(energy int64) {
	for at := range h.Devices {
		if h.Devices[at].Kind == Meter {
			h.Devices[at].Energy += energy
		}
	}
}

// measure moves the air and then takes the readings (21, 14).
func (h *Home) measure() {
	for at := range h.Devices {
		d := &h.Devices[at]
		switch {
		case d.Kind != Thermostat:
		case h.windowOpen(d.Room):
			d.Air = towards(d.Air, outside[h.Now.Time().Hour()]*10, byWindow, byWindow)
		default:
			if d.Air < d.Really.Target {
				h.count(pump)
			}
			d.Air = towards(d.Air, d.Really.Target, warming, cooling)
		}
	}
	h.readAll()
}

func (h *Home) windowOpen(room string) bool {
	return slices.ContainsFunc(h.Devices, func(one Device) bool {
		return one.Kind == WindowContact && one.Room == room && one.Really.Open
	})
}

func (h *Home) readAll() {
	for at := range h.Devices {
		d := &h.Devices[at]
		if len(kinds[d.Kind].measures) == 0 {
			continue
		}
		reading := Reading{ID: h.number("rd"), DeviceID: d.ID, Device: d.Name, Room: d.Room, MeasuredAt: h.Now}
		if d.Kind == Thermostat {
			air, humidity := d.Air, min(d.Damp+damper[h.Now.Time().Hour()], 100)
			reading.Temperature, reading.Humidity = &air, &humidity
		} else {
			energy := d.Energy / wattHour
			reading.EnergyWh = &energy
		}
		if d.Online() {
			h.receive(d, reading)
			continue
		}
		d.Unsent = append(d.Unsent, reading)
		d.Unsent = d.Unsent[max(0, len(d.Unsent)-unsentMost):]
	}
}

func (h *Home) finishWashing() {
	for at := range h.Devices {
		d := &h.Devices[at]
		if d.Really.Washing == running && d.Really.EndsAt <= h.Now {
			d.Really.Washing, d.Really.StartedAt, d.Really.EndsAt = idle, 0, 0
			h.report(d, false)
		}
	}
}
