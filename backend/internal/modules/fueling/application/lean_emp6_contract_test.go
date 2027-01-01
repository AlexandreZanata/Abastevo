package application_test

import (
	"errors"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/application"
	amend "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgamend/domain"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp6Fueling.lean.

func emp6Refusal(err error) string {
	for _, known := range []struct {
		err  error
		code string
	}{
		{review.ErrInvalid, "INVALID"}, {review.ErrConflict, "CONFLICT"}, {review.ErrForbidden, "FORBIDDEN"},
		{review.ErrSelfApproval, "SELF_APPROVAL"}, {review.ErrReasonRequired, "REASON_REQUIRED"},
		{app.ErrPeriodLocked, "PERIOD_LOCKED"}, {app.ErrUnavailable, "UNAVAILABLE"},
	} {
		if errors.Is(err, known.err) {
			return known.code
		}
	}
	return err.Error()
}

// emp6People puts the actor of a case beside the author and the responsible employee.
func emp6People(who string, permitted bool) review.Facts {
	ids := map[string]string{"AUTHOR": "7b0e2a54-0000-4000-8000-000000000801",
		"RESPONSIBLE": "7b0e2a54-0000-4000-8000-000000000802",
		"OTHER":       "7b0e2a54-0000-4000-8000-000000000803"}
	person := func(who string) review.Identity { return review.Identity{Employees: []string{ids[who]}} }
	responsible := person("RESPONSIBLE")
	return review.Facts{Actor: person(who), Author: person("AUTHOR"), Beneficiary: &responsible, Permitted: permitted}
}

func TestLeanEmp6FuelingChange(t *testing.T) {
	type entry struct {
		Kind     review.Kind
		Revision int64
		State    review.State
	}
	type in struct {
		History     []entry
		Kind        review.Kind
		Revision    int64
		Reason, Who string
		Permitted   bool
	}
	type out struct {
		Answer   string
		Revision int64
		State    review.State
	}
	leancontract.Replay(t, "emp6/fueling-change", func(c in) out {
		history := []review.Entry{}
		for _, e := range c.History {
			stored := review.Entry{Kind: e.Kind, Revision: e.Revision, State: e.State}
			if e.Kind.ReasonPolicy() == review.ReasonRequired {
				stored.Reason = "Synthetic"
			}
			history = append(history, stored)
		}
		change := app.AuthorChange{Kind: c.Kind, Revision: c.Revision, Reason: c.Reason}
		next, err := change.Next(history, emp6People(c.Who, c.Permitted))
		if err != nil {
			return out{Answer: emp6Refusal(err)}
		}
		if next.Kind != c.Kind || next.Reason != c.Reason {
			t.Errorf("the entry is not the command: %+v", next)
		}
		return out{Answer: "DONE", Revision: next.Revision, State: next.State}
	})
}

func TestLeanEmp6FuelingVoid(t *testing.T) {
	type in struct {
		Named, Current, Waiting, Permitted bool
		State                              review.State
		Who, Month, Reason                 string
	}
	const record, actor = "7b0e2a54-0000-4000-8000-000000000811", "7b0e2a54-0000-4000-8000-000000000812"
	months := map[string]amend.Period{
		"OPEN":   {State: amend.PeriodOpen},
		"LOCKED": {State: amend.PeriodLocked},
		"REOPENED": {State: amend.PeriodReopened,
			Reopening: &amend.Reopening{AuthorityProven: true, Reason: "Synthetic"}},
		"REOPENED_WITHOUT_PROOF": {State: amend.PeriodReopened, Reopening: &amend.Reopening{Reason: "Synthetic"}},
	}
	leancontract.Replay(t, "emp6/fueling-void", func(c in) string {
		view := app.ReviewView{RevisionEvidence: app.RevisionEvidence{Revision: 2}, ReviewItem: app.ReviewItem{
			ReviewStatus: app.ReviewStatus{Sequence: 6, State: c.State}, FuelingID: record, ReportingDay: "2026-12-01"}}
		if c.Waiting {
			view.Amendments = []app.Amendment{{State: app.AmendmentPending}}
		}
		input := app.VoidInput{ExpectedSequence: 6, Reason: c.Reason}
		if !c.Current {
			input.ExpectedSequence = 5
		}
		if !c.Named {
			input.ExpectedSequence = 0
		}
		if err := app.CheckVoid(view, emp6People(c.Who, c.Permitted), months[c.Month], actor,
			time.Unix(1_800_000_000, 0), input); err != nil {
			return emp6Refusal(err)
		}
		return ""
	})
}
