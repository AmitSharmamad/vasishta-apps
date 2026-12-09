package rules

import (
	"slices"
	"strings"
)

// The actions.
const (
	SetTarget = "set_target"
	SetLight  = "set_light"
	LockIt    = "lock"
	UnlockIt  = "unlock"
	Pause     = "pause"
	Resume    = "resume"
)

// Actions lists them.
var Actions = []string{SetTarget, SetLight, LockIt, UnlockIt, Pause, Resume}

// The states of a command.
const (
	waiting  = "waiting"
	done     = "done"
	failed   = "failed"
	replaced = "replaced"
)

// Statuses lists them.
var Statuses = []string{waiting, done, failed, replaced}

// Who gave a command.
const (
	User   = "user"
	byAway = "away"
)

// patience is how long a command waits (3).
const patience = 60 * minute

// Order is what a device is asked to do, with the values its action takes.
type Order struct {
	Action     string  `json:"action"`
	Target     *Tenths `json:"target"`
	On         *bool   `json:"on"`
	Brightness *int    `json:"brightness"`
}

// Command is an order and what became of it.
type Command struct {
	ID       string `json:"id"`
	DeviceID string `json:"device_id"`
	Device   string `json:"device"`
	Order
	By         string  `json:"by"`
	Status     string  `json:"status"`
	AskedAt    Moment  `json:"asked_at"`
	WaitsUntil *Moment `json:"waits_until"`
	EndedAt    *Moment `json:"ended_at"`
	Reason     *string `json:"reason"`
}

// Command asks a device to do something (2 to 7).
func (h *Home) Command(id string, order Order, by string) (Command, error) {
	d, err := h.device(id)
	if err != nil {
		return Command{}, err
	}
	if can := kinds[d.Kind].actions; !slices.Contains(can, order.Action) {
		return Command{}, Refuse(CannotDo, "%s can't do %s, only: %s", d.Name, order.Action, orNothing(can))
	}
	if hindered := d.hindered(order.Action); d.Online() && hindered != "" {
		return Command{}, Refuse(NotNow, "%s", hindered)
	}
	for at := range h.Commands {
		if h.Commands[at].DeviceID == d.ID && h.Commands[at].Status == waiting {
			h.Commands[at].end(replaced, h.Now)
		}
	}
	until := h.Now + patience
	h.Commands = append(h.Commands, Command{
		ID: h.number("cm"), DeviceID: d.ID, Device: d.Name, Order: order,
		By: by, Status: waiting, AskedAt: h.Now, WaitsUntil: &until,
	})
	made := &h.Commands[len(h.Commands)-1]
	if d.Online() {
		h.carryOut(d, made)
	}
	return *made, nil
}

func orNothing(words []string) string {
	if len(words) == 0 {
		return "nothing, it only reports"
	}
	return strings.Join(words, ", ")
}

// hindered says why the device can't do this now, or nothing (6).
func (d *Device) hindered(action string) string {
	switch {
	case action == LockIt && d.Really.Open:
		return "the door is open; it has to be closed before it can be locked"
	case action == Pause && d.Really.Washing != running:
		return "the washing machine is " + d.Really.Washing + "; only a running one can be paused"
	case action == Resume && d.Really.Washing != paused:
		return "the washing machine is " + d.Really.Washing + "; only a paused one can be resumed"
	}
	return ""
}

func (h *Home) carryOut(d *Device, command *Command) {
	if hindered := d.hindered(command.Action); hindered != "" {
		command.end(failed, h.Now)
		command.Reason = &hindered
		return
	}
	d.obey(command.Order, h.Now)
	h.report(d, true)
	command.end(done, h.Now)
}

func (d *Device) obey(order Order, now Moment) {
	is := &d.Really
	switch order.Action {
	case SetTarget:
		is.Target = *order.Target
	case SetLight:
		if order.On != nil {
			is.On = *order.On
		}
		if order.Brightness != nil {
			is.Brightness = *order.Brightness
		}
	case LockIt, UnlockIt:
		is.Locked = order.Action == LockIt
	case Pause:
		is.Washing, is.SecondsLeft, is.EndsAt = paused, int64(is.EndsAt-now), 0
	case Resume:
		is.Washing, is.EndsAt, is.SecondsLeft = running, now+Moment(is.SecondsLeft), 0
	}
}

func (c *Command) end(status string, now Moment) {
	c.Status, c.WaitsUntil, c.EndedAt = status, nil, &now
}

// giveUp fails the commands that have waited long enough.
func (h *Home) giveUp() {
	for at := range h.Commands {
		command := &h.Commands[at]
		if command.Status == waiting && *command.WaitsUntil <= h.Now {
			command.end(failed, h.Now)
			reason := command.Device + " was offline for the whole 60 minutes"
			command.Reason = &reason
		}
	}
}
