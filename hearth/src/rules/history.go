package rules

import "slices"

// How a history is put together.
const (
	PerReading = "reading"
	PerHour    = "hour"
	PerDay     = "day"
)

// Pers lists them.
var Pers = []string{PerReading, PerHour, PerDay}

// longest is how many days a history covers at most.
var longest = map[string]Moment{PerReading: 7, PerHour: 31, PerDay: 366}

// Asked is the history somebody wants: from is included and to is not.
type Asked struct {
	DeviceID string
	Measure  string
	Per      string
	From     Moment
	To       Moment
}

// History is one measure of a device over a period. Points are Points or Stretches.
type History struct {
	DeviceID string `json:"device_id"`
	Device   string `json:"device"`
	Room     string `json:"room"`
	Measure  string `json:"measure"`
	Unit     string `json:"unit"`
	Per      string `json:"per"`
	Now      Moment `json:"now"`
	Whole    any    `json:"whole"`
	Points   []any  `json:"points"`
}

// Point is one reading.
type Point struct {
	ReadingID  string `json:"reading_id"`
	MeasuredAt Moment `json:"measured_at"`
	ReceivedAt Moment `json:"received_at"`
	Value      Tenths `json:"value"`
}

// stretch is an hour, a day or a whole period, and how many of its readings there are.
type stretch struct {
	From     Moment `json:"from"`
	To       Moment `json:"to"`
	Readings int    `json:"readings"`
	Missing  int    `json:"missing"`
}

// Weather is a stretch of temperature or humidity.
type Weather struct {
	stretch
	Average *Tenths `json:"average"`
	Lowest  *Tenths `json:"lowest"`
	Highest *Tenths `json:"highest"`
}

// Use is a stretch of energy.
type Use struct {
	stretch
	UsedWh int64 `json:"used_wh"`
}

// History puts a history together from the readings, each once (15 to 20).
func (h *Home) History(asked Asked) (History, error) {
	d, err := h.device(asked.DeviceID)
	if err != nil {
		return History{}, err
	}
	if !d.has(asked.Measure) {
		return History{}, Refuse(CannotDo, "%s is a %s and does not measure %s", d.Name, d.Kind, asked.Measure)
	}
	if err := h.allowed(asked); err != nil {
		return History{}, err
	}
	// The reading of now is the first of a new stretch for the weather, and the last of one for use.
	sum, to := h.weather, min(asked.To, h.Now+1)
	if asked.Measure == EnergyWh {
		sum, to = h.use, min(asked.To, h.Now)
	}
	found := History{
		DeviceID: d.ID, Device: d.Name, Room: d.Room, Measure: asked.Measure, Unit: units[asked.Measure],
		Per: asked.Per, Now: h.Now, Whole: sum(d, asked.Measure, asked.From, to), Points: []any{},
	}
	if asked.Per == PerReading {
		for _, one := range between(h.Readings[d.ID], asked.From, asked.To) {
			found.Points = append(found.Points, Point{one.ID, one.MeasuredAt, one.ReceivedAt, one.value(asked.Measure)})
		}
		return found, nil
	}
	for begins := asked.From; begins < to; {
		ends := begins + hour
		if asked.Per == PerDay {
			ends = begins.midnight(1)
		}
		found.Points = append(found.Points, sum(d, asked.Measure, begins, min(ends, to)))
		begins = ends
	}
	return found, nil
}

// allowed checks the period (16).
func (h *Home) allowed(asked Asked) error {
	first := h.Start
	if asked.Measure == EnergyWh && asked.Per == PerDay {
		first = h.Counts[0].At
	}
	uneven := func(moment Moment) bool {
		return asked.Per == PerHour && moment%hour != 0 || asked.Per == PerDay && moment != moment.midnight(0)
	}
	switch {
	case asked.From >= asked.To:
		return Refuse(BadRange, "from must be before to")
	case asked.From >= h.Now:
		return Refuse(BadRange, "from must be before now, %s", h.Now)
	case asked.From < first && asked.Measure == EnergyWh:
		return Refuse(BadRange, "readings begin at %s; before that there is only per=day, from %s", h.Start, h.Counts[0].At)
	case asked.From < first:
		return Refuse(BadRange, "readings begin at %s", h.Start)
	case asked.To-asked.From > longest[asked.Per]*day+hour:
		return Refuse(BadRange, "per=%s covers %d days at most; ask for less, or for longer steps", asked.Per, longest[asked.Per])
	case asked.Per == PerHour && (uneven(asked.From) || uneven(asked.To)):
		return Refuse(BadRange, "with per=hour, from and to must be full hours")
	case uneven(asked.From) || uneven(asked.To):
		return Refuse(BadRange, "with per=day, from and to must be midnight in Berlin, like %s", asked.From.midnight(0))
	}
	return nil
}

// between are the readings from one moment on and before another.
func between(readings []Reading, from, to Moment) []Reading {
	place := func(moment Moment) int {
		at, _ := slices.BinarySearchFunc(readings, moment, func(one Reading, wanted Moment) int {
			return int(one.MeasuredAt - wanted)
		})
		return at
	}
	return readings[place(from):place(to)]
}

// expected is how many readings there should be from one moment on and before another.
func (h *Home) expected(from, to Moment) int {
	until := func(moment Moment) int { return int((moment + step - 1) / step) }
	return max(0, until(to)-until(max(from, h.Start)))
}

func (h *Home) weather(d *Device, measure string, from, to Moment) any {
	readings := between(h.Readings[d.ID], from, to)
	found := Weather{stretch: stretch{from, min(to, h.Now), len(readings), h.expected(from, to) - len(readings)}}
	if len(readings) == 0 {
		return found
	}
	var sum int64
	lowest, highest := readings[0].value(measure), readings[0].value(measure)
	for _, one := range readings {
		value := one.value(measure)
		sum += int64(value)
		lowest, highest = min(lowest, value), max(highest, value)
	}
	average := Tenths(divided(sum, int64(len(readings))))
	found.Average, found.Lowest, found.Highest = &average, &lowest, &highest
	return found
}

// use also needs the reading at its end (20).
func (h *Home) use(d *Device, _ string, from, to Moment) any {
	readings := len(between(h.Readings[d.ID], from, to+1))
	return Use{stretch{from, to, readings, h.expected(from, to+1) - readings}, h.counted(d, to) - h.counted(d, from)}
}

// counted is the meter's count at a moment: that of the last reading then or before (19).
func (h *Home) counted(d *Device, at Moment) int64 {
	if readings := between(h.Readings[d.ID], h.Start, at+1); len(readings) > 0 {
		return *readings[len(readings)-1].EnergyWh
	}
	count := h.Counts[0]
	for _, one := range h.Counts {
		if one.At <= at {
			count = one
		}
	}
	return count.EnergyWh
}
