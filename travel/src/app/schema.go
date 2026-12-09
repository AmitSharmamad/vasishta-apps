package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"skylark/src/rules"
)

// Schema is the part of JSON Schema that the API file and the test controls use. What they say of a
// request is what is checked, so a limit is written once.
type Schema struct {
	Ref           string             `json:"$ref"`
	Type          kinds              `json:"type"`
	Format        string             `json:"format"`
	Enum          []string           `json:"enum"`
	Required      []string           `json:"required"`
	Properties    map[string]*Schema `json:"properties"`
	Additional    *additional        `json:"additionalProperties"`
	Items         *Schema            `json:"items"`
	AnyOf         []*Schema          `json:"anyOf"`
	Minimum       *int64             `json:"minimum"`
	Maximum       *int64             `json:"maximum"`
	MinLength     *int               `json:"minLength"`
	MaxLength     *int               `json:"maxLength"`
	MinItems      *int               `json:"minItems"`
	MaxItems      *int               `json:"maxItems"`
	Discriminator *discriminator     `json:"discriminator"`
}

// discriminator picks a schema by the value of one field.
type discriminator struct {
	Property string            `json:"propertyName"`
	Mapping  map[string]string `json:"mapping"`
}

// kinds is one type or a list of them.
type kinds []string

// UnmarshalJSON reads either form.
func (k *kinds) UnmarshalJSON(text []byte) error {
	if text[0] == '[' {
		return json.Unmarshal(text, (*[]string)(k))
	}
	*k = kinds{""}
	return json.Unmarshal(text, &(*k)[0])
}

// additional is false, or the schema of every other field.
type additional struct{ schema *Schema }

// UnmarshalJSON reads either form.
func (a *additional) UnmarshalJSON(text []byte) error {
	if text[0] != '{' {
		return nil
	}
	return json.Unmarshal(text, &a.schema)
}

// File is an OpenAPI file, or only the schemas of one.
type File struct {
	Paths      map[string]map[string]*Operation `json:"paths"`
	Components struct {
		Schemas map[string]*Schema `json:"schemas"`
	} `json:"components"`
}

// Operation is one call of the API.
type Operation struct {
	Parameters []struct {
		Name   string  `json:"name"`
		In     string  `json:"in"`
		Schema *Schema `json:"schema"`
	} `json:"parameters"`
	RequestBody *content            `json:"requestBody"`
	Responses   map[string]*content `json:"responses"`
}

type content struct {
	Content map[string]struct {
		Schema *Schema `json:"schema"`
	} `json:"content"`
}

// Schema is for a JSON body; with no content it allows only an empty object.
func (c *content) Schema() *Schema {
	if c == nil || c.Content == nil {
		return &Schema{Type: kinds{"object"}, Additional: &additional{}}
	}
	return c.Content["application/json"].Schema
}

// Read takes a file apart.
func Read(text []byte) (*File, error) {
	file := &File{}
	return file, json.Unmarshal(text, file)
}

const reference = "#/components/schemas/"

func (f *File) named(ref string) *Schema {
	return f.Components.Schemas[strings.TrimPrefix(ref, reference)]
}

// Take reads a body under its schema into a value.
func (f *File) Take(body []byte, schema *Schema, into any) error {
	if len(bytes.TrimSpace(body)) == 0 {
		body = []byte("{}")
	}
	if faults := f.Faults(body, schema); len(faults) > 0 {
		return rules.Refuse("malformed", "%s", strings.Join(faults, "; "))
	}
	return json.Unmarshal(body, into)
}

// Query checks the query parameters of an operation and gives their values.
func (f *File) Query(operation *Operation, given url.Values) (map[string]string, error) {
	values, left := map[string]string{}, maps.Clone(given)
	for _, parameter := range operation.Parameters {
		if found := given[parameter.Name]; parameter.In == "query" && len(found) == 1 {
			if faults := f.check(found[0], parameter.Schema, parameter.Name); len(faults) > 0 {
				return nil, rules.Refuse("malformed", "%s", strings.Join(faults, "; "))
			}
			values[parameter.Name] = found[0]
			delete(left, parameter.Name)
		}
	}
	if len(left) > 0 {
		names := slices.Sorted(maps.Keys(left))
		return nil, rules.Refuse("malformed", "%s: not a query parameter of this call, or given twice", names[0])
	}
	return values, nil
}

// Faults is everything that is wrong with a JSON text under the schema.
func (f *File) Faults(text []byte, schema *Schema) []string {
	if !utf8.Valid(text) {
		return []string{"the body is not UTF-8"}
	}
	decoder := json.NewDecoder(bytes.NewReader(text))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return []string{"the body is not JSON: " + err.Error()}
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return []string{"the body is more than one JSON value"}
	}
	if halfCharacter(text) {
		return []string{"the body has half a character: a \\u escape from d800 to dfff that is not part of a pair"}
	}
	return f.check(value, schema, "body")
}

// halfCharacter looks in good JSON for one half of a surrogate pair alone. Go reads every such half
// as the same character, so texts that differ would become equal.
func halfCharacter(text []byte) bool {
	for at := 0; at < len(text); at++ {
		if text[at] != '\\' {
			continue
		}
		at++
		if first := escaped(text[at:]); utf16.IsSurrogate(first) {
			second := text[at+5:]
			if second[0] != '\\' || utf16.DecodeRune(first, escaped(second[1:])) == utf8.RuneError {
				return true
			}
			at += 6
		}
	}
	return false
}

// escaped is the code after a backslash, or 0 when it is not one of u and four digits.
func escaped(text []byte) rune {
	if text[0] != 'u' {
		return 0
	}
	code, err := strconv.ParseUint(string(text[1:5]), 16, 16)
	if err != nil {
		panic(err)
	}
	return rune(code)
}

func (f *File) check(value any, schema *Schema, at string) []string {
	if schema.Ref != "" {
		return f.check(value, f.named(schema.Ref), at)
	}
	if schema.AnyOf != nil {
		return f.checkAny(value, schema.AnyOf, at)
	}
	if kind := kindOf(value); schema.Type != nil && !slices.Contains(schema.Type, kind) {
		return []string{fmt.Sprintf("%s: must be %s, not %s", at, strings.Join(schema.Type, " or "), kind)}
	}
	switch value := value.(type) {
	case string:
		return checkText(value, schema, at)
	case json.Number:
		return checkNumber(value, schema, at)
	case []any:
		return f.checkList(value, schema, at)
	case map[string]any:
		return f.checkObject(value, schema, at)
	}
	return nil
}

func (f *File) checkAny(value any, schemas []*Schema, at string) []string {
	var faults []string
	for _, one := range schemas {
		if faults = f.check(value, one, at); len(faults) == 0 {
			return nil
		}
	}
	return faults
}

func kindOf(value any) string {
	switch value := value.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case string:
		return "string"
	case []any:
		return "array"
	case json.Number:
		if _, err := strconv.ParseInt(value.String(), 10, 32); err == nil {
			return "integer"
		}
		return "number"
	}
	return "object"
}

func checkText(value string, schema *Schema, at string) []string {
	if schema.Enum != nil && !slices.Contains(schema.Enum, value) {
		return []string{fmt.Sprintf("%s: must be one of %s", at, strings.Join(schema.Enum, ", "))}
	}
	if schema.Format == "date" {
		if _, err := time.Parse(time.DateOnly, value); err != nil {
			return []string{at + ": must be a day like 2027-04-07"}
		}
	}
	return within(int64(utf8.RuneCountInString(value)), wide(schema.MinLength), wide(schema.MaxLength), at, "characters")
}

func checkNumber(value json.Number, schema *Schema, at string) []string {
	// A number that is too large for 64 bits was already refused as not an integer.
	count, err := value.Int64()
	if err != nil {
		return []string{at + ": must be a whole number"}
	}
	return within(count, schema.Minimum, schema.Maximum, at, "as its value")
}

func wide(limit *int) *int64 {
	if limit == nil {
		return nil
	}
	long := int64(*limit)
	return &long
}

func within(count int64, least, most *int64, at, what string) []string {
	if least != nil && count < *least {
		return []string{fmt.Sprintf("%s: needs at least %d %s", at, *least, what)}
	}
	if most != nil && count > *most {
		return []string{fmt.Sprintf("%s: takes at most %d %s", at, *most, what)}
	}
	return nil
}

func (f *File) checkList(value []any, schema *Schema, at string) []string {
	faults := within(int64(len(value)), wide(schema.MinItems), wide(schema.MaxItems), at, "entries")
	for index, one := range value {
		faults = append(faults, f.check(one, schema.Items, fmt.Sprintf("%s.%d", at, index))...)
	}
	return faults
}

func (f *File) checkObject(value map[string]any, schema *Schema, at string) []string {
	if chosen := schema.Discriminator; chosen != nil {
		name, _ := value[chosen.Property].(string)
		ref, found := chosen.Mapping[name]
		if !found {
			names := slices.Sorted(maps.Keys(chosen.Mapping))
			return []string{fmt.Sprintf("%s.%s: must be one of %s", at, chosen.Property, strings.Join(names, ", "))}
		}
		return f.check(value, f.named(ref), at)
	}
	faults := []string{}
	for _, name := range schema.Required {
		if _, found := value[name]; !found {
			faults = append(faults, at+"."+name+": is missing")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(value)) {
		inner := schema.Properties[name]
		if inner == nil && schema.Additional != nil {
			inner = schema.Additional.schema
			if inner == nil {
				faults = append(faults, at+"."+name+": is not a field of this call")
			}
		}
		if inner != nil {
			faults = append(faults, f.check(value[name], inner, at+"."+name)...)
		}
	}
	return faults
}
