// Package rules holds the home's rules: every read and change, whoever makes it.
// The numbers in the comments are the rules in RULES.md.
package rules

import "fmt"

// Code names why a request was turned down.
type Code string

const (
	Malformed   Code = "malformed"
	NotSignedIn Code = "not_signed_in"
	NotFound    Code = "not_found"
	NotNow      Code = "not_now"
	CannotDo    Code = "cannot_do"
	BadTime     Code = "bad_time"
	BadRange    Code = "bad_range"
	KafkaDown   Code = "kafka_down"
	KafkaBehind Code = "kafka_behind"
)

// Refused is the one way a request is turned down: its code, and what to do about it.
type Refused struct {
	Code    Code
	Message string
}

func (r *Refused) Error() string { return r.Message }

// Refuse makes a refusal from a format and its values.
func Refuse(code Code, format string, values ...any) error {
	return &Refused{code, fmt.Sprintf(format, values...)}
}
