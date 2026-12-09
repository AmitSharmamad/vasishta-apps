package store

import (
	"encoding/json"
	"errors"
	"slices"

	"hearth/src/given"
	"hearth/src/rules"
)

// The most that the data's numbers can be.
const (
	mostWh       = 1_000_000_000
	mostWhInADay = 1_000_000
	mostCents    = 1_000_000
)

// loaded makes the home that the data begins with and plays its acts through the rules, so data that
// breaks one is refused.
func loaded(data []byte) (*rules.Home, error) {
	var begins rules.Beginning
	var now rules.Moment
	var contract json.RawMessage
	var devices, acts []json.RawMessage
	err := given.Read(data, func(f *given.Fields) {
		begins = rules.Beginning{Start: f.Moment("start"), Name: f.Name("name"), Days: given.NeededList[int64](f, "days")}
		now, contract = f.Moment("now"), f.Raw("electricity")
		devices = given.NeededList[json.RawMessage](f, "devices")
		acts = given.NeededList[json.RawMessage](f, "acts")
	})
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(begins.Days, func(used int64) bool { return used < 0 || used > mostWhInADay }) {
		return nil, rules.Refuse(rules.Malformed, "each of days must be from 0 to %d", mostWhInADay)
	}
	if err := given.Read(contract, func(f *given.Fields) { begins.Electricity = electricity(f) }); err != nil {
		return nil, err
	}
	for place, text := range devices {
		err := given.Read(text, func(f *given.Fields) { begins.Devices = append(begins.Devices, device(f)) })
		if err != nil {
			return nil, placed(err, "device", place)
		}
	}
	home, err := rules.Begin(begins)
	if err != nil {
		return nil, err
	}
	for place, text := range acts {
		if err := play(home, text); err != nil {
			return nil, placed(err, "act", place)
		}
	}
	if now > begins.Start+rules.LongestStep {
		return nil, rules.Refuse(rules.BadTime, "now must be at most 366 days after start")
	}
	return home, home.Forward(now)
}

func electricity(f *given.Fields) rules.Electricity {
	return rules.Electricity{
		Supplier:     f.Name("supplier"),
		Customer:     f.Name("customer"),
		MonthlyCents: f.Whole("monthly_cents", 0, mostCents),
		CentsPerKWh:  f.Whole("cents_per_kwh", 0, mostCents),
	}
}

func device(f *given.Fields) rules.NewDevice {
	made := rules.NewDevice{Name: f.Name("name"), Room: f.Name("room"), Kind: f.Kind()}
	if battery := f.Number("battery", 1, 100); battery != nil {
		made.Battery = *battery
	}
	switch made.Kind {
	case rules.Thermostat:
		made.Temperature, made.Target, made.Humidity = f.Temperature(), f.Target(), int64(f.Whole("humidity", 0, 100))
	case rules.Light:
		made.On, made.Brightness = f.NeededSwitch("on"), f.Whole("brightness", 1, 100)
	case rules.Lock:
		made.Locked = f.NeededSwitch("locked")
	case rules.Meter:
		made.EnergyWh = int64(f.Whole("energy_wh", 0, mostWh))
	}
	return made
}

// play moves the home to the moment of an act and does it.
func play(home *rules.Home, text []byte) error {
	var at rules.Moment
	var act func() error
	err := given.Read(text, func(f *given.Fields) { at, act = f.Moment("at"), doing(home, f) })
	if err != nil {
		return err
	}
	if err := home.Forward(at); err != nil {
		return err
	}
	return act()
}

// doing reads what an act does.
func doing(home *rules.Home, f *given.Fields) func() error {
	switch name := f.Needed("do"); name {
	case "command":
		device, order := f.Needed("device"), f.Order()
		return func() error { _, err := home.Command(device, order, rules.User); return err }
	case "away":
		from, until, target := f.Away()
		return func() error { return home.SetAway(from, until, target) }
	case "end_away":
		return home.EndAway
	case "add_rule":
		rule := f.Rule()
		return func() error { _, err := home.AddRule(rule); return err }
	case "delete_rule":
		id := f.Needed("id")
		return func() error { return home.DeleteRule(id) }
	case "seen":
		id := f.Needed("id")
		return func() error { _, err := home.See(id); return err }
	default:
		happening := f.Happening(name)
		return func() error { return home.Happen(happening) }
	}
}

// placed says which device or act was refused, counted from 1.
func placed(err error, what string, place int) error {
	var refused *rules.Refused
	if errors.As(err, &refused) {
		return rules.Refuse(refused.Code, "%s %d: %s", what, place+1, refused.Message)
	}
	return err
}
