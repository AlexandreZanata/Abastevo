package application_test

import (
	"errors"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/application"
	amend "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgamend/domain"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
)

// B-BR-EMP-653: only an approved record leaves the totals, once, with a reason,
// by someone else and while its period accepts changes.
func TestVoidNeedsAnApprovedRecordAReasonAnotherPersonAndAnOpenPeriod(t *testing.T) {
	const record, actor = "7b0e2a54-0000-4000-8000-000000000701", "7b0e2a54-0000-4000-8000-000000000702"
	view := app.ReviewView{RevisionEvidence: app.RevisionEvidence{Revision: 2},
		ReviewItem: app.ReviewItem{ReviewStatus: app.ReviewStatus{Sequence: 6, State: review.Approved}, FuelingID: record, ReportingDay: "2026-12-01"}}
	other := review.Facts{Actor: review.Identity{Employees: []string{"7f086807-79c0-412a-8b54-4f0fa4983500"}}, Author: review.Identity{Employees: []string{"7f086807-79c0-412a-8b54-4f0fa4983501"}}, Permitted: true}
	own := other
	own.Author = own.Actor
	open, locked := amend.Period{State: amend.PeriodOpen}, amend.Period{State: amend.PeriodLocked}
	valid := app.VoidInput{ExpectedSequence: 6, Reason: "Synthetic wrong vehicle"}
	for name, tc := range map[string]struct {
		edit  func(*app.ReviewView, *app.VoidInput)
		facts review.Facts
		in    amend.Period
		want  error
	}{
		"accepted":       {nil, other, open, nil},
		"own record":     {nil, own, open, review.ErrSelfApproval},
		"locked period":  {nil, other, locked, app.ErrPeriodLocked},
		"no reason":      {func(_ *app.ReviewView, v *app.VoidInput) { v.Reason = " " }, other, open, review.ErrReasonRequired},
		"stale":          {func(_ *app.ReviewView, v *app.VoidInput) { v.ExpectedSequence = 5 }, other, open, review.ErrConflict},
		"no sequence":    {func(_ *app.ReviewView, v *app.VoidInput) { v.ExpectedSequence = 0 }, other, open, review.ErrInvalid},
		"still open":     {func(v *app.ReviewView, _ *app.VoidInput) { v.State = review.InReview }, other, open, review.ErrConflict},
		"already voided": {func(v *app.ReviewView, _ *app.VoidInput) { v.State = app.Voided }, other, open, review.ErrConflict},
	} {
		t.Run(name, func(t *testing.T) {
			view, input := view, valid
			if tc.edit != nil {
				tc.edit(&view, &input)
			}
			if err := app.CheckVoid(view, tc.facts, tc.in, actor, time.Unix(1_800_000_000, 0), input); !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
		})
	}
}

func TestVoidedHistoryStaysReadableAndTakesNoOtherDecision(t *testing.T) {
	approved := []review.Entry{{Kind: review.Submit, Revision: 1, State: review.Submitted}, {Kind: review.Open, Revision: 1, State: review.InReview}, {Kind: review.Approve, Revision: 1, State: review.Approved}}
	voided := append(approved[:3:3], review.Entry{Kind: app.Void, Revision: 1, State: app.Voided, Reason: "Synthetic"})
	if revision, state, err := app.Standing(voided); err != nil || revision != 1 || state != app.Voided {
		t.Fatal("voided history", revision, state, err)
	}
	if _, state, err := app.Standing(approved); err != nil || state != review.Approved {
		t.Fatal("approved history", state, err)
	}
	for _, broken := range [][]review.Entry{nil, voided[3:], append(voided[:4:4], voided[3])} {
		if _, _, err := app.Standing(broken); err == nil {
			t.Fatal("broken history accepted", len(broken))
		}
	}
	facts := review.Facts{Actor: review.Identity{Employees: []string{"7f086807-79c0-412a-8b54-4f0fa4983500"}}, Author: review.Identity{Employees: []string{"7f086807-79c0-412a-8b54-4f0fa4983501"}}, Permitted: true}
	if _, err := app.ApplyReview(voided, facts, nil, false, app.ReviewInput{Kind: review.Open, ExpectedSequence: 4}); !errors.Is(err, review.ErrConflict) {
		t.Fatal("a voided fueling was reviewed again", err)
	}
	if _, err := (app.AuthorChange{Kind: review.Cancel, Revision: 1}).Next(voided, facts); !errors.Is(err, review.ErrConflict) {
		t.Fatal("a voided fueling was cancelled by its author", err)
	}
	if _, err := app.ParseState("VOID"); err == nil {
		t.Fatal("unknown state accepted")
	}
}
