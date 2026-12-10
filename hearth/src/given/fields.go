// Package given reads what is sent to the home. A missing or unknown name, a null and a wrong
// type are all refused, and all of a request's faults are told at once.
package given

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"hearth/src/rules"
)

// Fields is one JSON object, read name by name.
type Fields struct {
	raw    map[string]json.RawMessage
	faults []string
}

// Object opens a JSON object; nothing at all is not one.
func Object(text []byte) (*Fields, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(text, &raw); err != nil || raw == nil {
		return nil, rules.Refuse(rules.Malformed, "give one JSON object, like {\"name\": \"value\"}")
	}
	return &Fields{raw: raw}, nil
}

// End refuses the object if anything in it was wrong or never asked for.
func (f *Fields) End() error {
	for _, name := range slices.Sorted(maps.Keys(f.raw)) {
		f.fault(name, "is not a field here")
	}
	if len(f.faults) == 0 {
		return nil
	}
	return rules.Refuse(rules.Malformed, "%s", strings.Join(f.faults, "; "))
}

func (f *Fields) fault(name, what string) {
	f.faults = append(f.faults, name+" "+what)
}

// take gives a field's text and forgets it, so that what is left at the end is unknown.
func (f *Fields) take(name string) (json.RawMessage, bool) {
	raw, ok := f.raw[name]
	delete(f.raw, name)
	return raw, ok
}

// maybe reads a field that may be left out, as nil, but not null.
func maybe[T any](f *Fields, name, want string, fits func(T) bool) *T {
	raw, ok := f.take(name)
	if !ok {
		return nil
	}
	var value T
	if string(raw) == "null" || json.Unmarshal(raw, &value) != nil || !fits(value) {
		f.fault(name, "must be "+want)
	}
	return &value
}

// must reads a field that has to be there.
func must[T any](f *Fields, name string, value *T) T {
	if value == nil {
		f.fault(name, "is missing")
		var none T
		return none
	}
	return *value
}

// Text reads a text of some length in characters. Go reads a broken character as �, so a text with
// that sign is refused instead of being saved damaged.
func (f *Fields) Text(name string, least, most int) *string {
	want := fmt.Sprintf("a text of %d to %d characters in UTF-8, none of them broken", least, most)
	return maybe(f, name, want, func(text string) bool {
		size := utf8.RuneCountInString(text)
		return size >= least && size <= most && !strings.ContainsRune(text, utf8.RuneError)
	})
}

// Word reads a text whose form the rules check. A broken character is refused here, as in Text, so
// that it is malformed and not an id that is not found (42).
func (f *Fields) Word(name string) *string {
	return maybe(f, name, "a text in UTF-8, none of its characters broken", func(text string) bool {
		return !strings.ContainsRune(text, utf8.RuneError)
	})
}

// OneOf reads one of a few words.
func (f *Fields) OneOf(name string, words ...string) *string {
	want := "one of " + strings.Join(words, ", ")
	return maybe(f, name, want, func(word string) bool { return slices.Contains(words, word) })
}

// Number reads a whole number within limits. One written as 50.0 or 5e1 is whole too, as in the
// OpenAPI file's integer.
func (f *Fields) Number(name string, least, most int) *int {
	want := fmt.Sprintf("a whole number from %d to %d", least, most)
	read := maybe(f, name, want, func(number float64) bool {
		return number == math.Trunc(number) && number >= float64(least) && number <= float64(most)
	})
	if read == nil {
		return nil
	}
	whole := int(*read)
	return &whole
}

// Switch reads true or false.
func (f *Fields) Switch(name string) *bool {
	return maybe(f, name, "true or false", func(bool) bool { return true })
}

// Read opens an object, takes what is wanted and refuses the rest.
func Read(text []byte, take func(*Fields)) error {
	f, err := Object(text)
	if err != nil {
		return err
	}
	take(f)
	return f.End()
}
