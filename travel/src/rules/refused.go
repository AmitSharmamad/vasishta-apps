package rules

import "fmt"

// Refused is the one way a request is turned down: a code, and what to do about it.
type Refused struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details"`
}

func (r *Refused) Error() string { return r.Code + ": " + r.Message }

// Refuse makes a refusal with no details.
func Refuse(code, message string, parts ...any) *Refused {
	return &Refused{Code: code, Message: fmt.Sprintf(message, parts...), Details: map[string]any{}}
}

func soldOut(what string, left int) *Refused {
	refused := Refuse("sold_out", "%s has only %d left; search again for something else", what, left)
	refused.Details["left"] = left
	return refused
}
