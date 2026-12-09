package given

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"clock/src/rules"
)

const (
	longestLabel = 100
	longestNotes = 1000
)

// Alarm reads the body that creates an alarm.
func Alarm(text []byte) (rules.NewAlarm, error) {
	f, err := Object(text)
	if err != nil {
		return rules.NewAlarm{}, err
	}
	alarm := rules.NewAlarm{
		Kind:  must(f, "kind", f.OneOf("kind", "alarm", "reminder")),
		Label: must(f, "label", f.Text("label", 1, longestLabel)),
		Time:  must(f, "time", f.Word("time")),
		Date:  must(f, "date", f.Word("date")),
	}
	if notes := f.Text("notes", 0, longestNotes); notes != nil {
		alarm.Notes = *notes
	}
	if repeat := f.repeat(); repeat != nil {
		alarm.Repeat = *repeat
	}
	return alarm, f.End()
}

// AlarmChange reads the body that changes an alarm, which names at least one field.
func AlarmChange(text []byte) (rules.AlarmChange, error) {
	f, err := Object(text)
	if err != nil {
		return rules.AlarmChange{}, err
	}
	change := rules.AlarmChange{
		Label:    f.Text("label", 1, longestLabel),
		Notes:    f.Text("notes", 0, longestNotes),
		Time:     f.Word("time"),
		Date:     f.Word("date"),
		Repeat:   f.repeat(),
		On:       f.Switch("on"),
		SkipNext: f.Switch("skip_next"),
	}
	if err := f.End(); err != nil {
		return rules.AlarmChange{}, err
	}
	if change == (rules.AlarmChange{}) {
		return change, rules.Refuse(rules.Malformed, "nothing to change; give at least one of "+
			"label, notes, time, date, repeat, on and skip_next")
	}
	return change, nil
}

// repeat is nil when not given, and leads to nil when given as null.
func (f *Fields) repeat() **rules.Repeat {
	raw, ok := f.take("repeat")
	if !ok {
		return nil
	}
	var repeat *rules.Repeat
	if string(raw) == "null" {
		return &repeat
	}
	inner, err := Object(raw)
	if err != nil {
		f.fault("repeat", "must be an object with every, interval, weekdays and until, or null")
		return &repeat
	}
	inner.inside = "repeat."
	repeat = &rules.Repeat{
		Every:    must(inner, "every", inner.OneOf("every", "day", "week", "month")),
		Interval: 1,
	}
	if interval := inner.Number("interval", 1, 90); interval != nil {
		repeat.Interval = *interval
	}
	if string(inner.raw["weekdays"]) == "null" {
		inner.take("weekdays")
	}
	weekdays := maybe(inner, "weekdays", "a list of days from monday to sunday, or null", func(days []string) bool {
		return !slices.ContainsFunc(days, func(day string) bool { return !slices.Contains(rules.Weekdays, day) })
	})
	if weekdays != nil {
		repeat.Weekdays = *weekdays
	}
	if string(inner.raw["until"]) == "null" {
		inner.take("until")
	}
	repeat.Until = inner.Word("until")
	if inner.End() != nil {
		f.faults = append(f.faults, inner.faults...)
	}
	return &repeat
}

// Timer reads the body that starts a timer.
func Timer(text []byte) (label string, seconds int, err error) {
	f, err := Object(text)
	if err != nil {
		return "", 0, err
	}
	label = must(f, "label", f.Text("label", 1, longestLabel))
	seconds = must(f, "seconds", f.Number("seconds", 1, 86400))
	return label, seconds, f.End()
}

// TimerState reads the body that pauses or resumes a timer.
func TimerState(text []byte) (string, error) {
	f, err := Object(text)
	if err != nil {
		return "", err
	}
	state := must(f, "state", f.OneOf("state", rules.Paused, rules.Running))
	return state, f.End()
}

// Minutes reads how long to snooze.
func (f *Fields) Minutes() int { return must(f, "minutes", f.Number("minutes", 1, 60)) }

// Needed reads a text that has to be there and whose form the rules check.
func (f *Fields) Needed(name string) string { return must(f, name, f.Word(name)) }

// NeededSwitch reads true or false that has to be there.
func (f *Fields) NeededSwitch(name string) bool { return must(f, name, f.Switch(name)) }

// Inner reads a field that is an object, and leaves its form to another reader.
func (f *Fields) Inner(name string) json.RawMessage {
	raw, ok := f.take(name)
	if !ok {
		f.fault(name, "is missing")
	}
	return raw
}

// List reads a list, or nil when it is not given.
func List[T any](f *Fields, name string) *[]T {
	return maybe(f, name, "a list", func([]T) bool { return true })
}

// Webhook reads the address to tell and the token to send along.
func Webhook(text []byte) (address, token string, err error) {
	f, err := Object(text)
	if err != nil {
		return "", "", err
	}
	address = must(f, "url", maybe(f, "url", "a web address starting with http:// or https://", func(text string) bool {
		read, err := url.Parse(text)
		return err == nil && (read.Scheme == "http" || read.Scheme == "https") && read.Host != "" &&
			!strings.ContainsRune(text, utf8.RuneError)
	}))
	token = must(f, "token", maybe(f, "token", "8 to 200 letters, digits or signs, with no spaces", func(text string) bool {
		odd := strings.ContainsFunc(text, func(sign rune) bool { return sign <= ' ' || sign > '~' })
		return !odd && len(text) >= 8 && len(text) <= 200
	}))
	return address, token, f.End()
}
