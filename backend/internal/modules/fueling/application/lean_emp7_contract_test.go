package application_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/application"
	amend "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgamend/domain"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp7Amendment.lean. It numbers
// people and proposals, and a reason is its number of letters.

type emp7Values struct {
	Quantity, Paid int64
	Fill           string
}
type emp7View struct {
	Sequence, Revision  int64
	State               review.State
	Values              emp7Values
	Held                bool
	Author, Responsible int
	Proposals           []struct {
		ID              int
		Fate            app.AmendmentState
		Values          emp7Values
		Proposer, Giver int
		Warnings        []string
	}
}

var emp7Now = time.Unix(1_800_000_000, 0)

func emp7ID(n int) string { return fmt.Sprintf("7b0e2a54-0000-4000-8000-%012d", n) }
func emp7Period(locked bool) amend.Period {
	if locked {
		return amend.Period{State: amend.PeriodLocked}
	}
	return amend.Period{State: amend.PeriodOpen}
}

// read is the fueling as this member reads it.
func (v emp7View) read(member int) app.ReviewView {
	view := app.ReviewView{RevisionEvidence: app.RevisionEvidence{Revision: v.Revision, Fill: v.Values.Fill}, AmountLocked: v.Held,
		ReviewItem: app.ReviewItem{ReviewStatus: app.ReviewStatus{Sequence: v.Sequence, State: v.State}, FuelingID: emp7ID(500), ReportingDay: "2026-12-01",
			Quantity: v.Values.Quantity, PaidCentavos: v.Values.Paid}}
	for _, p := range v.Proposals {
		view.Amendments = append(view.Amendments, app.Amendment{ID: emp7ID(p.ID), State: p.Fate, Sequence: v.Sequence, Quantity: p.Values.Quantity,
			PaidCentavos: p.Values.Paid, Fill: p.Values.Fill, Reason: "synthetic", Mine: p.Proposer == member, Warnings: p.Warnings})
	}
	return view
}

// people is who has a part in one proposal.
func (v emp7View) people(proposal int) (people []string) {
	for _, p := range v.Proposals {
		if p.ID == proposal {
			people = append(people, emp7ID(p.Proposer))
			if p.Giver != 0 {
				people = append(people, emp7ID(p.Giver))
			}
		}
	}
	return people
}

func emp7Person(n int) review.Identity { return review.Identity{Employees: []string{emp7ID(n)}} }

func emp7Refusal(t *testing.T, err error) string {
	t.Helper()
	for code, refusal := range map[string]error{"INVALID": review.ErrInvalid, "FORBIDDEN": review.ErrForbidden, "SELF_APPROVAL": review.ErrSelfApproval, "CONFLICT": review.ErrConflict,
		"REASON_REQUIRED": review.ErrReasonRequired, "PERIOD_LOCKED": app.ErrPeriodLocked, "WARNING_NOTES_REQUIRED": app.ErrWarningNotesRequired} {
		if errors.Is(err, refusal) {
			return code
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	return ""
}

func TestLeanContractEmp7AmendmentPropose(t *testing.T) {
	type in struct {
		View     emp7View
		Locked   bool
		Sequence int64
		New      emp7Values
		Reason   int
	}
	leancontract.Replay(t, "emp7/amendment-propose", func(c in) string {
		return emp7Refusal(t, app.CheckProposal(c.View.read(9), emp7Period(c.Locked), emp7ID(9), emp7Now, app.AmendmentInput{ExpectedSequence: c.Sequence,
			Quantity: c.New.Quantity, PaidCentavos: c.New.Paid, Fill: c.New.Fill, Reason: strings.Repeat("a", c.Reason)}))
	})
}

func TestLeanContractEmp7AmendmentDecide(t *testing.T) {
	type in struct {
		View     emp7View
		Locked   bool
		Decision struct {
			ID        int
			Sequence  int64
			Approves  bool
			Reason    int
			Notes     map[string]int
			Actor     int
			Permitted bool
		}
	}
	type out struct {
		Answer string
		Values emp7Values
	}
	// The six entries behind an approved second version.
	history := []review.Entry{{Kind: review.Submit, Revision: 1, State: review.Submitted}, {Kind: review.Open, Revision: 1, State: review.InReview},
		{Kind: review.Return, Revision: 1, State: review.Returned, Reason: "synthetic"}, {Kind: review.Resubmit, Revision: 2, State: review.Submitted},
		{Kind: review.Open, Revision: 2, State: review.InReview}, {Kind: review.Approve, Revision: 2, State: review.Approved}}
	leancontract.Replay(t, "emp7/amendment-decide", func(c in) out {
		d, responsible := c.Decision, emp7Person(c.View.Responsible)
		view := c.View.read(d.Actor)
		input := app.AmendmentDecision{ID: emp7ID(d.ID), ExpectedSequence: d.Sequence, Decision: app.RefuseAmendment, Reason: strings.Repeat("a", d.Reason), WarningNotes: map[string]string{}}
		if d.Approves {
			input.Decision = app.ApproveAmendment
		}
		for code, letters := range d.Notes {
			input.WarningNotes[code] = strings.Repeat("a", letters)
		}
		facts := review.Facts{Actor: emp7Person(d.Actor), Author: emp7Person(c.View.Author), Beneficiary: &responsible, Permitted: d.Permitted}
		proposal, err := app.CheckAmendmentDecision(view, facts, c.View.people(d.ID), emp7Period(c.Locked), emp7Now, input)
		got := out{Answer: emp7Refusal(t, err), Values: c.View.Values}
		if err != nil || !d.Approves {
			return got
		}
		// The history takes the approval as the next version and no other.
		for revision, accepted := range map[int64]bool{view.Revision: false, view.Revision + 1: true, view.Revision + 2: false} {
			now, state, err := app.Standing(append(history[:6:6], review.Entry{Kind: app.Amend, Revision: revision, State: review.Approved}))
			if (err == nil) != accepted || accepted && (now != revision || state != review.Approved) {
				t.Errorf("revision %d after an approved proposal: %d %s %v", revision, now, state, err)
			}
		}
		got.Values = emp7Values{Quantity: proposal.Quantity, Paid: proposal.PaidCentavos, Fill: proposal.Fill}
		return got
	})
}

func TestLeanContractEmp7AmendmentWithdraw(t *testing.T) {
	type in struct {
		View     emp7View
		Locked   bool
		ID       int
		Sequence int64
		Actor    int
	}
	leancontract.Replay(t, "emp7/amendment-withdraw", func(c in) string {
		return emp7Refusal(t, app.CheckWithdrawal(c.View.read(c.Actor), emp7Period(c.Locked), emp7ID(c.ID), c.Sequence))
	})
}

func TestLeanContractEmp7AmendmentVoid(t *testing.T) {
	type in struct {
		View                emp7View
		Locked, Independent bool
		Sequence            int64
		Reason              int
	}
	leancontract.Replay(t, "emp7/amendment-void", func(c in) string {
		facts := review.Facts{Actor: emp7Person(9), Author: emp7Person(c.View.Author), Permitted: true}
		if !c.Independent {
			facts.Author = facts.Actor
		}
		return emp7Refusal(t, app.CheckVoid(c.View.read(9), facts, emp7Period(c.Locked), emp7ID(9), emp7Now, app.VoidInput{ExpectedSequence: c.Sequence, Reason: strings.Repeat("a", c.Reason)}))
	})
}
