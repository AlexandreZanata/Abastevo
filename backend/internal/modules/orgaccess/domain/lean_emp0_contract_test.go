package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp0Access.lean.
func TestLeanEmp0RolePeriod(t *testing.T) {
	const company, role, member = "7b0e2a54-0000-4000-8000-000000000301", "7b0e2a54-0000-4000-8000-000000000302",
		"7b0e2a54-0000-4000-8000-000000000303"
	id, err := kernel.ParseOrgID(company)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := kernel.NewOrgScope(id)
	if err != nil {
		t.Fatal(err)
	}
	type in struct {
		Since, Revision, Expected, At, Now int64
		Until, Ended                       *int64
	}
	type out struct {
		Refusal       string
		Before, After bool
		Ended         *int64
		Revision      int64
	}
	instant := func(seconds *int64) time.Time {
		if seconds == nil {
			return time.Time{}
		}
		return time.Unix(*seconds, 0).UTC()
	}
	leancontract.Replay(t, "emp0/role-period", func(c in) out {
		assignment, err := d.RehydrateAssignment(scope, d.AssignmentSnapshot{OrgID: id, ID: role,
			MembershipID: member, AssignedBy: member,
			Role: d.FleetManager, Scope: d.OrgScope, TargetID: company, ValidFrom: instant(&c.Since),
			ValidTo: instant(c.Until), EndedAt: instant(c.Ended),
			Reason: "synthetic", Revision: c.Revision})
		if err != nil {
			t.Fatal(err)
		}
		live := func(a d.Assignment) bool {
			ok, err := a.ValidAt(scope, instant(&c.Now))
			if err != nil {
				t.Fatal(err)
			}
			return ok
		}
		answer := out{Before: live(assignment)}
		next, err := assignment.End(scope, c.Expected, instant(&c.At))
		switch {
		case errors.Is(err, d.ErrAssignmentEnded):
			answer.Refusal, next = "ended", assignment
		case errors.Is(err, d.ErrAssignmentConflict):
			answer.Refusal, next = "conflict", assignment
		case err != nil:
			t.Fatal(err)
		}
		v, err := next.Snapshot(scope)
		if err != nil {
			t.Fatal(err)
		}
		answer.After, answer.Revision = live(next), v.Revision
		if !v.EndedAt.IsZero() {
			seconds := v.EndedAt.Unix()
			answer.Ended = &seconds
		}
		return answer
	})
}
