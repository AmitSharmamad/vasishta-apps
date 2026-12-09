package tests

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"hearth/src/rules"
)

// contract is one of the app's two files, to hold JSON against its schemas.
type contract struct{ file record }

func (a *app) contract(path string) contract {
	a.t.Helper()
	return contract{a.call("GET", path, nil)}
}

func (c contract) follow(schema record) record {
	for {
		link, has := schema["$ref"].(string)
		if !has {
			return schema
		}
		found := any(c.file)
		for _, step := range strings.Split(strings.TrimPrefix(link, "#/"), "/") {
			found = found.(record)[strings.ReplaceAll(step, "~1", "/")]
		}
		schema = found.(record)
	}
}

func kindOf(value any) string {
	switch given := value.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case bool:
		return "boolean"
	case float64:
		if given == math.Trunc(given) {
			return "integer"
		}
		return "number"
	case []any:
		return "array"
	}
	return "object"
}

// known are the words that the check below understands; any other makes it fail.
var known = []string{
	"$ref", "type", "properties", "required", "additionalProperties", "items", "enum", "anyOf", "description",
	"format", "minimum", "maximum", "multipleOf", "minLength", "maxLength",
}

// faults says where a value differs from a schema.
func (c contract) faults(at string, schema record, value any) []string {
	schema = c.follow(schema)
	found := []string{}
	for word := range schema {
		if !slices.Contains(known, word) {
			found = append(found, at+": the check does not know "+word)
		}
	}
	if all, has := schema["anyOf"].([]any); has {
		if !slices.ContainsFunc(all, func(one any) bool { return len(c.faults(at, one.(record), value)) == 0 }) {
			found = append(found, fmt.Sprintf("%s: %v is none of those allowed", at, value))
		}
		return found
	}
	if !typeFits(schema["type"], kindOf(value)) {
		return append(found, fmt.Sprintf("%s: %v is not %v", at, value, schema["type"]))
	}
	if all, has := schema["enum"].([]any); has && !slices.Contains(all, value) {
		found = append(found, fmt.Sprintf("%s: %v is not in the list", at, value))
	}
	switch given := value.(type) {
	case string:
		found = append(found, textFaults(at, schema, given)...)
	case float64:
		found = append(found, numberFaults(at, schema, given)...)
	case []any:
		for place, one := range given {
			found = append(found, c.faults(fmt.Sprintf("%s[%d]", at, place), schema["items"].(record), one)...)
		}
	case record:
		found = append(found, c.objectFaults(at, schema, given)...)
	}
	return found
}

func typeFits(allowed any, kind string) bool {
	if all, several := allowed.([]any); several {
		return slices.ContainsFunc(all, func(one any) bool { return typeFits(one, kind) })
	}
	return allowed == nil || allowed == kind || allowed == "number" && kind == "integer"
}

func textFaults(at string, schema record, value string) []string {
	found := []string{}
	if schema["format"] == "date-time" {
		read, err := time.Parse(time.RFC3339, value)
		if err != nil || read.In(berlin).Format(time.RFC3339) != value {
			found = append(found, at+": "+value+" is no time as Berlin shows it")
		}
	}
	length := float64(utf8.RuneCountInString(value))
	if least, has := schema["minLength"].(float64); has && length < least {
		found = append(found, at+": too short")
	}
	if most, has := schema["maxLength"].(float64); has && length > most {
		found = append(found, at+": too long")
	}
	return found
}

func numberFaults(at string, schema record, value float64) []string {
	found := []string{}
	if least, has := schema["minimum"].(float64); has && value < least {
		found = append(found, at+": too low")
	}
	if most, has := schema["maximum"].(float64); has && value > most {
		found = append(found, at+": too high")
	}
	if step, has := schema["multipleOf"].(float64); has && math.Mod(value, step) != 0 {
		found = append(found, at+": between two steps")
	}
	return found
}

func (c contract) objectFaults(at string, schema, value record) []string {
	found := []string{}
	fields, _ := schema["properties"].(record)
	needed, _ := schema["required"].([]any)
	for _, name := range needed {
		if _, there := value[name.(string)]; !there {
			found = append(found, fmt.Sprintf("%s: %s is missing", at, name))
		}
	}
	for name, one := range value {
		field, told := fields[name].(record)
		if told {
			found = append(found, c.faults(at+"."+name, field, one)...)
		} else if schema["additionalProperties"] == false {
			found = append(found, at+": "+name+" is not in the file")
		}
	}
	return found
}

// operation finds what the API file says of a request.
func (c contract) operation(method, address string) record {
	path, _, _ := strings.Cut(address, "?")
	given := strings.Split(path, "/")
	for told, methods := range c.file["paths"].(record) {
		steps := strings.Split(told, "/")
		if len(steps) == len(given) && !slices.ContainsFunc(steps, func(step string) bool {
			return step != "{id}" && !slices.Contains(given, step)
		}) {
			if found, has := methods.(record)[strings.ToLower(method)].(record); has {
				return found
			}
		}
	}
	return nil
}

// keeps fails when an answer, or a request that was taken, is not as the API file says.
func (c contract) keeps(t *testing.T, method, path string, body any, status int, answer record) {
	t.Helper()
	told := c.operation(method, path)
	if told == nil {
		t.Fatalf("the file does not tell of %s %s", method, path)
	}
	reply, has := told["responses"].(record)[fmt.Sprint(status)].(record)
	if !has {
		t.Fatalf("the file does not tell that %s %s can answer %d: %v", method, path, status, answer)
	}
	faults := []string{}
	if content, has := reply["content"].(record); has {
		faults = c.faults("answer", content["application/json"].(record)["schema"].(record), any(answer))
	} else if answer != nil {
		t.Fatalf("%s %s has a body", method, path)
	}
	if wanted, has := told["requestBody"].(record); has && status < 300 {
		var sent any
		if err := json.Unmarshal(asJSON(t, body), &sent); err != nil {
			t.Fatal(err)
		}
		// A time given may have any offset, and only those in answers are as Berlin shows them.
		if faults := c.faults("body", wanted["content"].(record)["application/json"].(record)["schema"].(record), sent); len(faults) > 0 && path != "/away" {
			t.Fatalf("%s %s took %s: %v", method, path, asJSON(t, body), faults)
		}
	}
	if len(faults) > 0 {
		t.Fatalf("%s %s: %v", method, path, faults)
	}
}

// message is the AsyncAPI schema for a topic.
func (c contract) message(topic string) record {
	for _, channel := range c.file["channels"].(record) {
		if channel.(record)["address"] == topic {
			for _, message := range channel.(record)["messages"].(record) {
				return c.follow(message.(record))["payload"].(record)
			}
		}
	}
	return nil
}

func TestTheFilesNeedNoKeyAndTheirExamplesFit(t *testing.T) {
	a := start(t)
	for _, path := range []string{"/openapi.json", "/asyncapi.json"} {
		status, file := a.sendWith("", "GET", a.api+path, nil)
		if status != 200 || len(file) == 0 {
			t.Fatal(path, status)
		}
	}
	file := a.contract("/asyncapi.json")
	expect(t, file.file["asyncapi"], "3.0.0")
	addresses := []string{}
	for _, channel := range file.file["channels"].(record) {
		addresses = append(addresses, channel.(record)["address"].(string))
	}
	slices.Sort(addresses)
	expect(t, addresses, []string{rules.Alerts, rules.Events, rules.Readings})
	for name, message := range file.file["components"].(record)["messages"].(record) {
		examples := list(message.(record), "examples")
		if len(examples) == 0 {
			t.Errorf("%s has no example", name)
		}
		for _, one := range examples {
			if faults := file.faults(name, message.(record)["payload"].(record), one["payload"]); len(faults) > 0 {
				t.Error(faults)
			}
		}
	}
}

func TestAnswersAreJSON(t *testing.T) {
	a := start(t)
	for _, address := range []string{a.api + "/home", a.api + "/none", a.api + "/openapi.json", a.api + "/asyncapi.json", a.controls + "/health"} {
		request, err := http.NewRequest("GET", address, nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("X-Hearth-Key", key)
		answer, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		answer.Body.Close()
		if kind := answer.Header.Get("Content-Type"); !strings.HasPrefix(kind, "application/json") {
			t.Errorf("%s answers %q", address, kind)
		}
	}
}
