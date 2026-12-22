package domain

import (
	"slices"
	"strings"
)

var Pages = []string{"home", "pauta", "prices", "guide", "other"}
var states = strings.Fields("AC AL AP AM BA CE DF ES GO MA MT MS MG PA PB PR PE PI RJ RN RS RO RR SC SP SE TO")

func State(value string) bool { return slices.Contains(states, value) }
func WebEvent(event, page string) bool {
	return (event == "visit" || event == "play_click") && slices.Contains(Pages, page)
}

func (s Step) overview() bool {
	switch s {
	case "errors_5xx", "checkouts", "editions":
		return true
	}
	kind, value, ok := strings.Cut(string(s), ":")
	if !ok {
		return false
	}
	switch kind {
	case "requests", "visits", "accounts":
		return value == "unknown" || State(value)
	default:
		return WebEvent(kind, value)
	}
}
