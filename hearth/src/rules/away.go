package rules

// longestAway is how long an away period can be.
const longestAway = 366 * day

// Away is the one away period.
type Away struct {
	From   Moment `json:"from"`
	Until  Moment `json:"until"`
	Target Tenths `json:"target"`
	// BackTo is empty until it runs.
	Running bool   `json:"running"`
	BackTo  []Back `json:"back_to"`
}

// Back is the target a thermostat goes back to.
type Back struct {
	DeviceID string `json:"device_id"`
	Device   string `json:"device"`
	Target   Tenths `json:"target"`
}

func (a *Away) next() Moment {
	if a.Running {
		return a.Until
	}
	return a.From
}

// SetAway plans an away period, or changes the one there is (26 and 28).
func (h *Home) SetAway(from, until Moment, target Tenths) error {
	runs := h.Away != nil && h.Away.Running
	switch {
	case runs && from != h.Away.From:
		return Refuse(BadTime, "the away period already runs; its from stays %s", h.Away.From)
	case !runs && from < h.Now:
		return Refuse(BadTime, "from must be now, %s, or later", h.Now)
	case until <= from || until <= h.Now:
		return Refuse(BadTime, "until must be later than from and than now, %s", h.Now)
	case until-from > longestAway:
		return Refuse(BadTime, "an away period is 366 days long at most")
	}
	if !runs {
		h.Away = &Away{From: from, Until: until, Target: target}
		h.turnAway()
		return nil
	}
	was := h.Away.Target
	h.Away = &Away{from, until, target, true, h.Away.BackTo}
	if target != was {
		h.sendTo(func(Back) Tenths { return target })
	}
	return nil
}

// EndAway ends the period now, or drops the one planned (29).
func (h *Home) EndAway() error {
	if h.Away == nil {
		return Refuse(NotFound, "there is no away period")
	}
	if h.Away.Running {
		h.sendTo(func(back Back) Tenths { return back.Target })
	}
	h.Away = nil
	return nil
}

// turnAway begins or ends the period when its moment has come (27).
func (h *Home) turnAway() {
	if h.Away == nil || h.Away.next() > h.Now {
		return
	}
	if h.Away.Running {
		h.sendTo(func(back Back) Tenths { return back.Target })
		h.Away = nil
		return
	}
	var backTo []Back
	for _, d := range h.Devices {
		if d.Kind == Thermostat {
			backTo = append(backTo, Back{d.ID, d.Name, d.Reported.Target})
		}
	}
	target := h.Away.Target
	h.Away = &Away{h.Away.From, h.Away.Until, target, true, backTo}
	h.sendTo(func(Back) Tenths { return target })
}

func (h *Home) sendTo(target func(Back) Tenths) {
	for _, back := range h.Away.BackTo {
		to := target(back)
		if _, err := h.Command(back.DeviceID, Order{Action: SetTarget, Target: &to}, byAway); err != nil {
			panic(err) // A thermostat always takes a target.
		}
	}
}
