package plan

import (
	"errors"
	"strings"
	"time"
)

var ErrQuoteRequired = errors.New("maintenance: a selected quote is required for this revision")

// QuoteReview is scoped to one locked order revision. A previous selection
// cannot authorize a revised quote or an approval after a return.
type QuoteReview struct {
	State                         WorkOrderState
	Requester, Selector, Reviewer string
	Selected, Approved            *int64
	ValidUntil                    *time.Time
	Decision, Reason              string
}

func (r QuoteReview) Decide(now time.Time) (WorkOrderState, error) {
	if r.State != WOStateRequested && r.State != WOStateQuoted {
		return "", ErrStateTransition
	}
	if r.Reviewer == r.Selector && r.Selector != "" {
		return "", ErrSelfApproval
	}
	if err := ValidateReview(r.Requester, r.Reviewer, nil, now); err != nil {
		return "", err
	}
	reason := strings.TrimSpace(r.Reason)
	if len([]rune(r.Reason)) > 500 {
		return "", ErrInvalidInput
	}
	switch r.Decision {
	case "REJECT":
		if reason == "" {
			return "", ErrInvalidInput
		}
		return WOStateRejected, nil
	case "RETURN", "APPROVE":
		if r.State != WOStateQuoted || r.Selected == nil || r.Selector == "" {
			return "", ErrQuoteRequired
		}
		if r.Decision == "RETURN" {
			if reason == "" {
				return "", ErrInvalidInput
			}
			return WOStateQuoted, nil
		}
		if *r.Selected < 0 || *r.Selected > 1000000000000 || r.Approved != nil && *r.Approved != *r.Selected {
			return "", ErrInvalidInput
		}
		if err := ValidateReview(r.Requester, r.Reviewer, r.ValidUntil, now); err != nil {
			return "", err
		}
		return WOStateApproved, nil
	default:
		return "", ErrInvalidInput
	}
}
