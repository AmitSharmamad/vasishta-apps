package rules

// Beginning is how a home is when its data begins.
type Beginning struct {
	Start       Moment
	Name        string
	Electricity Electricity
	Devices     []NewDevice
	// Days is the meter's use in Wh on each day before Start, oldest first.
	Days []int64
}

// NewDevice is a device when the data begins; a kind uses only its own fields.
type NewDevice struct {
	Name        string
	Room        string
	Kind        string
	Battery     int
	Temperature Tenths
	Target      Tenths
	Humidity    int64
	On          bool
	Brightness  int
	Locked      bool
	EnergyWh    int64
}

// Begin makes a home and takes its first readings.
func Begin(from Beginning) (*Home, error) {
	if from.Start%step != 0 {
		return nil, Refuse(BadTime, "start must be a full or half hour")
	}
	h := &Home{
		Start: from.Start, Now: from.Start, Name: from.Name, Electricity: from.Electricity,
		Standing: map[string]bool{}, Numbers: map[string]int{}, Readings: map[string][]Reading{},
	}
	var energy int64
	meters := 0
	for _, one := range from.Devices {
		d := Device{
			ID: h.number("dv"), Name: one.Name, Room: one.Room, Kind: one.Kind, ReportedAt: from.Start,
			Really: State{
				Battery: one.Battery, Target: one.Target, On: one.On, Brightness: one.Brightness, Locked: one.Locked,
			},
			Air: one.Temperature, Damp: one.Humidity, Energy: one.EnergyWh * wattHour,
		}
		if d.Kind == WashingMachine {
			d.Really.Washing = idle
		}
		if d.Kind == Meter {
			energy = one.EnergyWh
			meters++
		}
		d.Reported = d.Really
		h.Devices = append(h.Devices, d)
	}
	if meters > 1 {
		return nil, Refuse(Malformed, "a home has one meter at most")
	}
	if err := h.countBack(from.Days, energy); err != nil {
		return nil, err
	}
	h.readAll()
	return h, nil
}

// countBack works out what the meter showed at each midnight before the beginning.
func (h *Home) countBack(days []int64, energy int64) error {
	if len(days) > 0 && h.Start != h.Start.midnight(0) {
		return Refuse(BadTime, "with days, start must be midnight in Berlin")
	}
	for _, used := range days {
		energy -= used
	}
	if energy < 0 {
		return Refuse(Malformed, "the days used more than the meter shows")
	}
	for at, used := range days {
		h.Counts = append(h.Counts, Count{h.Start.midnight(at - len(days)), energy})
		energy += used
	}
	h.Counts = append(h.Counts, Count{h.Start, energy})
	return nil
}
