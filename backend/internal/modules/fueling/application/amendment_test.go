package application_test

import (
	"errors"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/application"
	amend "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgamend/domain"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
)

const (
	amendedFueling = "7b0e2a54-0000-4000-8000-000000000711"
	amendingActor  = "7b0e2a54-0000-4000-8000-000000000712"
	openProposal   = "7b0e2a54-0000-4000-8000-000000000713"
)

var amendmentInstant = time.Unix(1_800_000_000, 0)

func approvedFueling() app.ReviewView {
	return app.ReviewView{RevisionEvidence: app.RevisionEvidence{Revision: 2, Fill: "FULL"},
		ReviewItem: app.ReviewItem{ReviewStatus: app.ReviewStatus{Sequence: 6, State: review.Approved}, FuelingID: amendedFueling, ReportingDay: "2026-12-01", Quantity: 148000, PaidCentavos: 90000}}
}

func proposedFueling() app.ReviewView {
	view := approvedFueling()
	view.Amendments = []app.Amendment{
		{ID: openProposal, State: app.AmendmentPending, Sequence: 6, Quantity: 108000, PaidCentavos: 90000, Fill: "FULL", Warnings: []string{"OVER_CAPACITY"}},
		{ID: "7b0e2a54-0000-4000-8000-000000000714", State: app.AmendmentRefused, Sequence: 6},
	}
	return view
}

// B-BR-EMP-760, 764: one proposal, over the approved version on screen, that
// changes something and gives a reason, while the month accepts changes.
func TestProposalNeedsTheApprovedVersionAChangeAndAReason(t *testing.T) {
	open, locked := amend.Period{State: amend.PeriodOpen}, amend.Period{State: amend.PeriodLocked}
	valid := app.AmendmentInput{ExpectedSequence: 6, Quantity: 108000, PaidCentavos: 90000, Fill: "FULL", Reason: "Synthetic receipt shows 108"}
	for name, tc := range map[string]struct {
		edit func(*app.ReviewView, *app.AmendmentInput)
		in   amend.Period
		want error
	}{
		"accepted":           {nil, open, nil},
		"only the amount":    {func(_ *app.ReviewView, v *app.AmendmentInput) { v.Quantity, v.PaidCentavos = 148000, 80000 }, open, nil},
		"only the level":     {func(_ *app.ReviewView, v *app.AmendmentInput) { v.Quantity, v.Fill = 148000, "PARTIAL" }, open, nil},
		"nothing changes":    {func(_ *app.ReviewView, v *app.AmendmentInput) { v.Quantity = 148000 }, open, review.ErrInvalid},
		"no reason":          {func(_ *app.ReviewView, v *app.AmendmentInput) { v.Reason = " " }, open, review.ErrReasonRequired},
		"locked month":       {nil, locked, app.ErrPeriodLocked},
		"stale":              {func(_ *app.ReviewView, v *app.AmendmentInput) { v.ExpectedSequence = 5 }, open, review.ErrConflict},
		"no sequence":        {func(_ *app.ReviewView, v *app.AmendmentInput) { v.ExpectedSequence = 0 }, open, review.ErrInvalid},
		"under review":       {func(v *app.ReviewView, _ *app.AmendmentInput) { v.State = review.InReview }, open, review.ErrConflict},
		"voided":             {func(v *app.ReviewView, _ *app.AmendmentInput) { v.State = app.Voided }, open, review.ErrConflict},
		"another one open":   {func(v *app.ReviewView, _ *app.AmendmentInput) { v.Amendments = proposedFueling().Amendments }, open, review.ErrConflict},
		"after a refusal":    {func(v *app.ReviewView, _ *app.AmendmentInput) { v.Amendments = proposedFueling().Amendments[1:] }, open, nil},
		"amount on the card": {func(v *app.ReviewView, i *app.AmendmentInput) { v.AmountLocked, i.PaidCentavos = true, 80000 }, open, review.ErrConflict},
		"volume on the card": {func(v *app.ReviewView, _ *app.AmendmentInput) { v.AmountLocked = true }, open, nil},
	} {
		t.Run(name, func(t *testing.T) {
			view, input := approvedFueling(), valid
			if tc.edit != nil {
				tc.edit(&view, &input)
			}
			if err := app.CheckProposal(view, tc.in, amendingActor, amendmentInstant, input); !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
		})
	}
}

func TestProposalValuesAreReadLikeACorrection(t *testing.T) {
	if got, err := app.ParseAmendment(6, "108000", "0", "PARTIAL", "Synthetic"); err != nil || got != (app.AmendmentInput{ExpectedSequence: 6, Quantity: 108000, Fill: "PARTIAL", Reason: "Synthetic"}) {
		t.Fatal("values", got, err)
	}
	for _, bad := range [][3]string{{"0", "1", "FULL"}, {"-1", "1", "FULL"}, {"1.5", "1", "FULL"}, {"1", "-1", "FULL"}, {"1", "01", "FULL"}, {"1", "1000000000001", "FULL"}, {"1000000001", "1", "FULL"}, {"1", "1", "EMPTY"}, {"", "", ""}} {
		if _, err := app.ParseAmendment(6, bad[0], bad[1], bad[2], "Synthetic"); !errors.Is(err, review.ErrInvalid) {
			t.Fatal("accepted", bad, err)
		}
	}
}

// B-BR-EMP-762..764: another person decides the proposal on screen, answers
// its warnings to approve and gives a reason to refuse.
func TestDecisionOfAProposal(t *testing.T) {
	open, locked := amend.Period{State: amend.PeriodOpen}, amend.Period{State: amend.PeriodLocked}
	other := review.Facts{Actor: review.Identity{Employees: []string{"7f086807-79c0-412a-8b54-4f0fa4983500"}}, Author: review.Identity{Employees: []string{"7f086807-79c0-412a-8b54-4f0fa4983501"}}, Permitted: true}
	own := other
	own.Author = own.Actor
	proposer := []string{"7f086807-79c0-412a-8b54-4f0fa4983500"}
	approve := app.AmendmentDecision{ID: openProposal, ExpectedSequence: 6, Decision: app.ApproveAmendment, WarningNotes: map[string]string{"OVER_CAPACITY": "Synthetic second tank"}}
	refuse := app.AmendmentDecision{ID: openProposal, ExpectedSequence: 6, Decision: app.RefuseAmendment, Reason: "Synthetic receipt differs"}
	for name, tc := range map[string]struct {
		input  app.AmendmentDecision
		edit   func(*app.ReviewView, *app.AmendmentDecision)
		facts  review.Facts
		people []string
		in     amend.Period
		want   error
	}{
		"approved":               {approve, nil, other, nil, open, nil},
		"refused":                {refuse, nil, other, nil, open, nil},
		"author approves":        {approve, nil, own, nil, open, review.ErrSelfApproval},
		"author refuses":         {refuse, nil, own, nil, open, review.ErrSelfApproval},
		"proposer approves":      {approve, nil, other, proposer, open, review.ErrSelfApproval},
		"proposer refuses":       {refuse, nil, other, proposer, open, review.ErrSelfApproval},
		"approved while locked":  {approve, nil, other, nil, locked, app.ErrPeriodLocked},
		"refused while locked":   {refuse, nil, other, nil, locked, app.ErrPeriodLocked},
		"refused without reason": {refuse, func(_ *app.ReviewView, v *app.AmendmentDecision) { v.Reason = "" }, other, nil, open, review.ErrReasonRequired},
		"approved with bad text": {approve, func(_ *app.ReviewView, v *app.AmendmentDecision) { v.Reason = "a\x00b" }, other, nil, open, review.ErrReasonRequired},
		"warning without a note": {approve, func(_ *app.ReviewView, v *app.AmendmentDecision) { v.WarningNotes = nil }, other, nil, open, app.ErrWarningNotesRequired},
		"note of another warning": {approve, func(_ *app.ReviewView, v *app.AmendmentDecision) {
			v.WarningNotes = map[string]string{"LATE_ENTRY": "x"}
		}, other, nil, open, app.ErrWarningNotesRequired},
		"notes in a refusal": {refuse, func(_ *app.ReviewView, v *app.AmendmentDecision) { v.WarningNotes = approve.WarningNotes }, other, nil, open, review.ErrInvalid},
		"unknown decision":   {approve, func(_ *app.ReviewView, v *app.AmendmentDecision) { v.Decision = "RETURN" }, other, nil, open, review.ErrInvalid},
		"stale sequence":     {approve, func(_ *app.ReviewView, v *app.AmendmentDecision) { v.ExpectedSequence = 5 }, other, nil, open, review.ErrConflict},
		"another proposal":   {approve, func(_ *app.ReviewView, v *app.AmendmentDecision) { v.ID = amendedFueling }, other, nil, open, review.ErrConflict},
		"ended proposal": {approve, func(v *app.ReviewView, i *app.AmendmentDecision) {
			v.Amendments = v.Amendments[1:]
			i.ID = v.Amendments[0].ID
		}, other, nil, open, review.ErrConflict},
		"amount on the card": {approve, func(v *app.ReviewView, _ *app.AmendmentDecision) {
			v.AmountLocked, v.Amendments[0].PaidCentavos = true, 1
		}, other, nil, open, review.ErrConflict},
		"refused with the card": {refuse, func(v *app.ReviewView, _ *app.AmendmentDecision) {
			v.AmountLocked, v.Amendments[0].PaidCentavos = true, 1
		}, other, nil, open, nil},
	} {
		t.Run(name, func(t *testing.T) {
			view, input := proposedFueling(), tc.input
			if tc.edit != nil {
				tc.edit(&view, &input)
			}
			if _, err := app.CheckAmendmentDecision(view, tc.facts, tc.people, tc.in, amendmentInstant, input); !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
		})
	}
}

func TestOnlyTheProposerWithdraws(t *testing.T) {
	open := amend.Period{State: amend.PeriodOpen}
	view := proposedFueling()
	if err := app.CheckWithdrawal(view, open, openProposal, 6); !errors.Is(err, review.ErrForbidden) {
		t.Fatal("another person withdrew it", err)
	}
	view.Amendments[0].Mine = true
	if err := app.CheckWithdrawal(view, open, openProposal, 6); err != nil {
		t.Fatal("the proposer cannot withdraw", err)
	}
	if err := app.CheckWithdrawal(view, amend.Period{State: amend.PeriodLocked}, openProposal, 6); !errors.Is(err, app.ErrPeriodLocked) {
		t.Fatal("locked month", err)
	}
	for _, sequence := range []int64{5, 7} {
		if err := app.CheckWithdrawal(view, open, openProposal, sequence); !errors.Is(err, review.ErrConflict) {
			t.Fatal("stale withdrawal", err)
		}
	}
	if err := app.CheckWithdrawal(view, open, view.Amendments[1].ID, 6); !errors.Is(err, review.ErrConflict) {
		t.Fatal("an ended proposal was withdrawn", err)
	}
}

// A void and a proposal never change the same fueling together.
func TestVoidWaitsForTheOpenProposal(t *testing.T) {
	other := review.Facts{Actor: review.Identity{Employees: []string{"7f086807-79c0-412a-8b54-4f0fa4983500"}}, Author: review.Identity{Employees: []string{"7f086807-79c0-412a-8b54-4f0fa4983501"}}, Permitted: true}
	input := app.VoidInput{ExpectedSequence: 6, Reason: "Synthetic wrong vehicle"}
	view := proposedFueling()
	if err := app.CheckVoid(view, other, amend.Period{State: amend.PeriodOpen}, amendingActor, amendmentInstant, input); !errors.Is(err, review.ErrConflict) {
		t.Fatal("voided with an open proposal", err)
	}
	view.Amendments = view.Amendments[1:]
	if err := app.CheckVoid(view, other, amend.Period{State: amend.PeriodOpen}, amendingActor, amendmentInstant, input); err != nil {
		t.Fatal("a refused proposal blocks the void", err)
	}
}

// B-BR-EMP-761, 766: each approved proposal is one more approved entry, and a
// late change from a device answers a conflict, which the intake holds.
func TestAmendedHistoryIsReadAndTakesNoOtherDecision(t *testing.T) {
	approved := []review.Entry{{Kind: review.Submit, Revision: 1, State: review.Submitted}, {Kind: review.Open, Revision: 1, State: review.InReview}, {Kind: review.Approve, Revision: 1, State: review.Approved}}
	amended := append(approved[:3:3], review.Entry{Kind: app.Amend, Revision: 2, State: review.Approved}, review.Entry{Kind: app.Amend, Revision: 3, State: review.Approved})
	voided := append(amended[:5:5], review.Entry{Kind: app.Void, Revision: 3, State: app.Voided, Reason: "Synthetic"})
	if revision, state, err := app.Standing(amended); err != nil || revision != 3 || state != review.Approved {
		t.Fatal("amended history", revision, state, err)
	}
	if revision, state, err := app.Standing(voided); err != nil || revision != 3 || state != app.Voided {
		t.Fatal("amended and voided history", revision, state, err)
	}
	for name, broken := range map[string][]review.Entry{
		"no approval":      append(approved[:2:2], amended[3]),
		"skipped version":  append(approved[:3:3], amended[4]),
		"same version":     append(approved[:3:3], review.Entry{Kind: app.Amend, Revision: 1, State: review.Approved}),
		"another state":    append(approved[:3:3], review.Entry{Kind: app.Amend, Revision: 2, State: review.Submitted}),
		"after a void":     append(voided[:6:6], review.Entry{Kind: app.Amend, Revision: 4, State: review.Approved}),
		"void of a review": append(approved[:2:2], voided[5]),
	} {
		if _, _, err := app.Standing(broken); err == nil {
			t.Fatal("broken history accepted", name)
		}
	}
	facts := review.Facts{Actor: review.Identity{Employees: []string{"7f086807-79c0-412a-8b54-4f0fa4983500"}}, Author: review.Identity{Employees: []string{"7f086807-79c0-412a-8b54-4f0fa4983501"}}, Permitted: true}
	for _, kind := range []review.Kind{review.Open, review.Approve, review.Return} {
		if _, err := app.ApplyReview(amended, facts, nil, false, app.ReviewInput{Kind: kind, ExpectedSequence: 5, Reason: "Synthetic"}); !errors.Is(err, review.ErrConflict) {
			t.Fatal("an amended fueling was reviewed again", kind, err)
		}
	}
	for _, change := range []app.AuthorChange{{Kind: review.Cancel, Revision: 3}, {Kind: review.Resubmit, Revision: 1}} {
		if _, err := change.Next(amended, facts); !errors.Is(err, review.ErrConflict) {
			t.Fatal("an amended fueling was changed by its author", change.Kind, err)
		}
	}
}
