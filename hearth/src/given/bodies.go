package given

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"hearth/src/rules"
)

const longestName = 100

// Needed reads a text that has to be there and whose form is checked elsewhere.
func (f *Fields) Needed(name string) string { return must(f, name, f.Word(name)) }

// Name reads a name that has to be there.
func (f *Fields) Name(name string) string { return must(f, name, f.Text(name, 1, longestName)) }

// Whole reads a whole number that has to be there.
func (f *Fields) Whole(name string, least, most int) int {
	return must(f, name, f.Number(name, least, most))
}

// Moment reads a time that has to be there.
func (f *Fields) Moment(name string) rules.Moment {
	const want = "a time with whole seconds and an offset, like 2027-03-22T09:00:00+01:00"
	return must(f, name, maybe(f, name, want, func(rules.Moment) bool { return true }))
}

// Tenths reads a number with at most one decimal.
func (f *Fields) Tenths(name, want string, fits func(rules.Tenths) bool) *rules.Tenths {
	return maybe(f, name, want, fits)
}

// Target reads the temperature a thermostat can be set to (5).
func (f *Fields) Target() rules.Tenths {
	return must(f, "target", f.Tenths("target", "5 to 30 °C in steps of 0.5", func(target rules.Tenths) bool {
		return target >= 50 && target <= 300 && target%5 == 0
	}))
}

// List reads a list, or nil when it is not given. A null in it is refused like any other (42).
func List[T any](f *Fields, name string) *[]T {
	read := maybe(f, name, "a list with no null in it", func(list []*T) bool { return !slices.Contains(list, nil) })
	if read == nil {
		return nil
	}
	list := []T{}
	for _, one := range *read {
		if one != nil {
			list = append(list, *one)
		}
	}
	return &list
}

// NeededList reads a list that has to be there.
func NeededList[T any](f *Fields, name string) []T { return must(f, name, List[T](f, name)) }

// Order reads what a device is asked to do. Each action takes only its own values (5).
func (f *Fields) Order() rules.Order {
	order := rules.Order{Action: must(f, "action", f.OneOf("action", rules.Actions...))}
	switch order.Action {
	case rules.SetTarget:
		target := f.Target()
		order.Target = &target
	case rules.SetLight:
		order.On, order.Brightness = f.Switch("on"), f.Number("brightness", 1, 100)
		if order.On == nil && order.Brightness == nil {
			f.fault("set_light", "needs on, brightness or both")
		}
	}
	return order
}

// Away reads an away period.
func (f *Fields) Away() (from, until rules.Moment, target rules.Tenths) {
	return f.Moment("from"), f.Moment("until"), f.Target()
}

// Rule reads a new alert rule: a measure beyond a limit, or an event (30, 33, 37).
func (f *Fields) Rule() rules.NewRule {
	rule := rules.NewRule{
		Name:     f.Name("name"),
		DeviceID: f.Word("device_id"),
		Measure:  f.OneOf("measure", rules.Measures...),
		Above:    f.limit("above"),
		Below:    f.limit("below"),
		Minutes:  f.Number("minutes", 0, 1440),
		Event:    f.OneOf("event", rules.EventTypes...),
	}
	onMeasure := rule.Measure != nil && rule.Minutes != nil && (rule.Above == nil) != (rule.Below == nil) && rule.Event == nil
	onEvent := rule.Event != nil && rule.Measure == nil && rule.Minutes == nil && rule.Above == nil && rule.Below == nil
	if !onMeasure && !onEvent {
		f.fault("the rule", "needs either measure, minutes and one of above and below, or event alone")
	}
	return rule
}

func (f *Fields) limit(name string) *rules.Tenths {
	const want = "a number from -50 to 1000000000 with at most one decimal"
	return f.Tenths(name, want, func(limit rules.Tenths) bool { return limit >= -500 && limit <= 10_000_000_000 })
}

// Webhook reads the address to tell and the secret to sign with.
func (f *Fields) Webhook() (address, secret string) {
	const wantURL = "a web address of at most 2000 characters, starting with http:// or https://"
	address = must(f, "url", maybe(f, "url", wantURL, func(text string) bool {
		read, err := url.Parse(text)
		return err == nil && (read.Scheme == "http" || read.Scheme == "https") && read.Hostname() != "" &&
			utf8.RuneCountInString(text) <= 2000 && !strings.ContainsRune(text, utf8.RuneError)
	}))
	const wantSecret = "8 to 200 plain letters, digits or signs, with no spaces"
	secret = must(f, "secret", maybe(f, "secret", wantSecret, func(text string) bool {
		odd := strings.ContainsFunc(text, func(sign rune) bool { return sign <= ' ' || sign > '~' })
		return !odd && len(text) >= 8 && len(text) <= 200
	}))
	return address, secret
}

// Raw reads a field that has to be there and leaves its form to another reader.
func (f *Fields) Raw(name string) json.RawMessage {
	raw, ok := f.take(name)
	if !ok {
		f.fault(name, "is missing")
	}
	return raw
}

// Happening reads the rest of what happens at a device; only turned has a target.
func (f *Fields) Happening(name string) rules.Happening {
	happening := rules.Happening{Name: name, DeviceID: f.Needed("device")}
	if !slices.Contains(rules.Happenings, name) {
		f.fault("'"+name+"'", "is not something that can happen here")
	}
	if name == rules.Turned {
		happening.Target = f.Target()
	}
	return happening
}

// Kind reads a kind of device.
func (f *Fields) Kind() string { return must(f, "kind", f.OneOf("kind", rules.Kinds()...)) }

// NeededSwitch reads true or false that has to be there.
func (f *Fields) NeededSwitch(name string) bool { return must(f, name, f.Switch(name)) }

// Temperature reads how warm a room is when the data begins.
func (f *Fields) Temperature() rules.Tenths {
	return must(f, "temperature", f.Tenths("temperature", "0 to 40 °C with at most one decimal", func(air rules.Tenths) bool {
		return air >= 0 && air <= 400
	}))
}
