// Package rules holds the clock's rules: every read and change, whoever makes it.
// The numbers in the comments are the rules in RULES.md.
package rules

import "fmt"

// Code names why a request was turned down.
type Code string

const (
	Malformed     Code = "malformed"
	NotFound      Code = "not_found"
	BadTime       Code = "bad_time"
	BadRepeat     Code = "bad_repeat"
	NothingAhead  Code = "nothing_ahead"
	BadRange      Code = "bad_range"
	NotRinging    Code = "not_ringing"
	SnoozeLimit   Code = "snooze_limit"
	TimerDone     Code = "timer_done"
	NothingToSkip Code = "nothing_to_skip"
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
