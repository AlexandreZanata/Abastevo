package domain

import (
	"slices"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
)

const (
	maximumOverrun = 1_000_000_000_000
	// ExceptionLines bounds one exception. No cost matches this many lines.
	ExceptionLines = 100
)

// OverrunRule says whether an approval may pass a budget line as an exception,
// and how far above its limit a line may stay, in centavos (B-BR-EMP-790). A
// zero maximum is none.
type OverrunRule struct {
	Allowed bool
	Maximum int64
}

func (r OverrunRule) Validate() error {
	if r.Maximum < 0 || r.Maximum > maximumOverrun || !r.Allowed && r.Maximum != 0 {
		return ErrInvalid
	}
	return nil
}

// Covers reports whether every line may stay this far above its limit.
func (r OverrunRule) Covers(lines []LineOverrun) bool {
	return r.Allowed && !slices.ContainsFunc(lines, func(l LineOverrun) bool { return r.Maximum > 0 && l.Over > r.Maximum })
}

// LineOverrun is one line and the amount above its limit after an approval.
type LineOverrun struct {
	LineID string `json:"line_id"`
	Over   int64  `json:"over_centavos,string"`
}

// Exception is what a person confirms to pass these lines (B-BR-EMP-791). The
// database compares it with the rule and the amounts of the moment.
type Exception struct {
	PolicyRevision int64         `json:"policy_revision"`
	Reason         string        `json:"reason"`
	Lines          []LineOverrun `json:"lines"`
}

func (e Exception) Validate() error {
	if e.PolicyRevision < 1 || !fleet.ValidReason(e.Reason) || len(e.Lines) == 0 || len(e.Lines) > ExceptionLines {
		return ErrInvalid
	}
	seen := make(map[string]bool, len(e.Lines))
	for _, line := range e.Lines {
		if !canonical(line.LineID) || line.Over < 1 || seen[line.LineID] {
			return ErrInvalid
		}
		seen[line.LineID] = true
	}
	return nil
}
