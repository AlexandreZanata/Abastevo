// Package domain decides what hostile use looks like and what may be done
// about it (B-BR-DEF, docs/security/active-defense.md). It is pure: time, names
// and thresholds come from outside, and nothing here reads a request.
package domain

import "slices"

// Mode is what the defence may do. A higher mode includes the lower ones.
type Mode uint8

// Modes, in order.
const (
	Off Mode = iota
	Observe
	Suggest
	Act
)

var modeNames = [...]string{"off", "observe", "suggest", "act"}

func (m Mode) String() string {
	if int(m) < len(modeNames) {
		return modeNames[m]
	}
	return modeNames[Off]
}

// ParseMode reads a mode name.
func ParseMode(name string) (Mode, bool) {
	i := slices.Index(modeNames[:], name)
	return Mode(max(i, 0)), i >= 0
}

// Severity orders incidents.
type Severity uint8

// Severities, in order.
const (
	Low Severity = iota
	Medium
	High
	Critical
)

var severityNames = [...]string{"low", "medium", "high", "critical"}

func (s Severity) String() string { return severityNames[min(int(s), len(severityNames)-1)] }

// Group is a kind of request that one client may do more slowly.
type Group uint8

// Groups. NoGroup is everything that is only watched.
const (
	NoGroup Group = iota
	Reads         // anonymous public reads
	Proofs        // attempts to prove an identity
	groups
)

// Rule names one count that is compared with the private policy.
type Rule string

// Rules.
const (
	Flood          Rule = "flood"
	Harvest        Rule = "harvest"
	Guessing       Rule = "guessing"
	WriteAbuse     Rule = "write_abuse"
	Probing        Rule = "probing"
	FloodSpread    Rule = "flood_spread"
	Overload       Rule = "overload"
	GuessingSpread Rule = "guessing_spread"
	SignupBurst    Rule = "signup_burst"
	WebhookForgery Rule = "webhook_forgery"
	AdminAttempt   Rule = "admin_attempt"
	Failures       Rule = "failures"
)

// Signal is what one request showed. A request can show several.
type Signal uint16

// Signals.
const (
	Read           Signal = 1 << iota // a public read that the shared cache did not answer
	RecordRead                        // a public record read with success
	ProofRefused                      // a proof of identity that failed
	WriteRefused                      // a refused write
	UnknownRoute                      // no such address
	RoomFull                          // refused for lack of room
	AccountMade                       // a new account or a code sent by e-mail
	WebhookRefused                    // a payment or store call that failed its check
	AdminRefused                      // a refused entry to the backoffice
	ServerFailed                      // our own error
)

type definition struct {
	rule      Rule
	signal    Signal
	severity  Severity
	perClient bool
	group     Group // what may be slowed down
}

// definitions is the whole of the detection. The first ones count one client.
var definitions = [...]definition{
	{Flood, Read, High, true, Reads},
	{Harvest, RecordRead, Medium, true, Reads},
	{Guessing, ProofRefused, Medium, true, Proofs},
	{WriteAbuse, WriteRefused, Medium, true, NoGroup},
	{Probing, UnknownRoute, Low, true, NoGroup},
	{FloodSpread, Read, High, false, NoGroup},
	{Overload, RoomFull, High, false, NoGroup},
	{GuessingSpread, ProofRefused, High, false, NoGroup},
	{SignupBurst, AccountMade, Medium, false, NoGroup},
	{WebhookForgery, WebhookRefused, Medium, false, NoGroup},
	{AdminAttempt, AdminRefused, High, false, NoGroup},
	{Failures, ServerFailed, Medium, false, NoGroup},
}

const perClientRules = 5

// Rules lists every rule in the order of the documents.
func Rules() []Rule {
	out := make([]Rule, 0, len(definitions))
	for _, d := range definitions {
		out = append(out, d.rule)
	}
	return out
}

func define(rule Rule) (int, definition, bool) {
	for i, d := range definitions {
		if d.rule == rule {
			return i, d, true
		}
	}
	return 0, definition{}, false
}

// CanSlow reports whether the rule has something to offer besides a notice.
func (r Rule) CanSlow() bool {
	_, d, _ := define(r)
	return d.group != NoGroup
}
