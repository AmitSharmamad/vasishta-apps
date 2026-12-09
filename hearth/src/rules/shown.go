package rules

import "slices"

// The states of each kind, as everyone sees them.
type (
	thermostatState struct {
		Target      Tenths  `json:"target"`
		Temperature *Tenths `json:"temperature"`
		Humidity    *int64  `json:"humidity"`
		MeasuredAt  Moment  `json:"measured_at"`
	}
	lightState struct {
		On         bool `json:"on"`
		Brightness int  `json:"brightness"`
	}
	lockState struct {
		Locked   bool `json:"locked"`
		DoorOpen bool `json:"door_open"`
	}
	waterState struct {
		Water bool `json:"water"`
	}
	windowState struct {
		Open bool `json:"open"`
	}
	washingState struct {
		Washing     string  `json:"washing"`
		StartedAt   *Moment `json:"started_at"`
		EndsAt      *Moment `json:"ends_at"`
		SecondsLeft *int64  `json:"seconds_left"`
	}
	meterState struct {
		EnergyWh   *int64 `json:"energy_wh"`
		MeasuredAt Moment `json:"measured_at"`
	}
)

// state is what the device reported or what it really is, in its kind's own form. What it measures
// is always from the last reading it sent.
func (d *Device) state(s State) any {
	switch d.Kind {
	case Thermostat:
		return thermostatState{s.Target, d.Last.Temperature, d.Last.Humidity, d.Last.MeasuredAt}
	case Light:
		return lightState{s.On, s.Brightness}
	case Lock:
		return lockState{s.Locked, s.Open}
	case WaterSensor:
		return waterState{s.Water}
	case WindowContact:
		return windowState{s.Open}
	case WashingMachine:
		return washingState{s.Washing, unlessZero(s.StartedAt), unlessZero(s.EndsAt), unlessZero(s.SecondsLeft)}
	default:
		return meterState{d.Last.EnergyWh, d.Last.MeasuredAt}
	}
}

func unlessZero[T comparable](value T) *T {
	var zero T
	if value == zero {
		return nil
	}
	return &value
}

// ShownDevice is a device as the API shows it.
type ShownDevice struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Room           string   `json:"room"`
	Kind           string   `json:"kind"`
	Online         bool     `json:"online"`
	OfflineSince   *Moment  `json:"offline_since"`
	Battery        *int     `json:"battery"`
	ReportedAt     Moment   `json:"reported_at"`
	State          any      `json:"state"`
	Commands       []string `json:"commands"`
	WaitingCommand *Command `json:"waiting_command"`
}

// ShownAway is the away period as the API shows it.
type ShownAway struct {
	From   Moment `json:"from"`
	Until  Moment `json:"until"`
	Target Tenths `json:"target"`
	State  string `json:"state"`
	BackTo []Back `json:"back_to"`
}

// ShownWebhook is a webhook without its secret.
type ShownWebhook struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

// ShownHome is the whole home as the API shows it.
type ShownHome struct {
	Name        string         `json:"name"`
	Now         Moment         `json:"now"`
	Electricity Electricity    `json:"electricity"`
	Away        *ShownAway     `json:"away"`
	Devices     []ShownDevice  `json:"devices"`
	Rules       []Rule         `json:"rules"`
	Webhooks    []ShownWebhook `json:"webhooks"`
}

// Show is the home with all it has.
func (h *Home) Show() ShownHome {
	shown := ShownHome{
		Name: h.Name, Now: h.Now, Electricity: h.Electricity, Away: h.ShowAway(),
		Devices: []ShownDevice{}, Rules: append([]Rule{}, h.Rules...), Webhooks: []ShownWebhook{},
	}
	for at := range h.Devices {
		shown.Devices = append(shown.Devices, h.show(&h.Devices[at]))
	}
	for _, hook := range h.Webhooks {
		shown.Webhooks = append(shown.Webhooks, hook.Show())
	}
	return shown
}

// ShowDevice is one device.
func (h *Home) ShowDevice(id string) (ShownDevice, error) {
	d, err := h.device(id)
	if err != nil {
		return ShownDevice{}, err
	}
	return h.show(d), nil
}

func (h *Home) show(d *Device) ShownDevice {
	shown := ShownDevice{
		ID: d.ID, Name: d.Name, Room: d.Room, Kind: d.Kind, Online: d.Online(),
		OfflineSince: unlessZero(d.OfflineSince), Battery: unlessZero(d.Reported.Battery),
		ReportedAt: d.ReportedAt, State: d.state(d.Reported), Commands: append([]string{}, kinds[d.Kind].actions...),
	}
	at := slices.IndexFunc(h.Commands, func(one Command) bool { return one.DeviceID == d.ID && one.Status == waiting })
	if at >= 0 {
		command := h.Commands[at]
		shown.WaitingCommand = &command
	}
	return shown
}

// ShowAway is the away period, or nil.
func (h *Home) ShowAway() *ShownAway {
	if h.Away == nil {
		return nil
	}
	shown := ShownAway{h.Away.From, h.Away.Until, h.Away.Target, "planned", append([]Back{}, h.Away.BackTo...)}
	if h.Away.Running {
		shown.State = "running"
	}
	return &shown
}

// Show leaves the secret out.
func (w Webhook) Show() ShownWebhook { return ShownWebhook{w.ID, w.URL} }

// KeptDevice is a device with what only the test controls tell: how it really is.
type KeptDevice struct {
	ShownDevice
	Really KeptState `json:"really"`
	Unsent []Reading `json:"unsent"`
}

// KeptState is what is so at a device, whatever it reported.
type KeptState struct {
	Battery *int `json:"battery"`
	State   any  `json:"state"`
}

// KeptDevices are all devices for the test controls. Their waiting commands are told on their own.
func (h *Home) KeptDevices() []KeptDevice {
	var kept []KeptDevice
	for at := range h.Devices {
		d := &h.Devices[at]
		really := *d
		if len(d.Unsent) > 0 {
			really.Last = &d.Unsent[len(d.Unsent)-1]
		}
		kept = append(kept, KeptDevice{
			h.show(d),
			KeptState{unlessZero(d.Really.Battery), really.state(d.Really)},
			append([]Reading{}, d.Unsent...),
		})
	}
	return kept
}
