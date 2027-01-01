package domain_test

import (
	"testing"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/ClaimsCheck.lean.

// BR-CHECK-013: a run that blocks the vehicle blocks its next use, however many days later, until someone releases it.
func TestLeanClaimsReturnBlock(t *testing.T) {
	type in struct {
		To *int64
		At int64
	}
	leancontract.Replay(t, "claims/return-block", func(c in) fleet.HoldCode {
		facts := fleet.AvailabilityFacts{Lifecycle: fleet.Active,
			Checklists: []fleet.ChecklistBlockFact{{ID: leanID("run", 1), From: leanAt(0), To: leanEnd(c.To)}}}
		got, err := fleet.DecideStart(facts, fleet.Starter{EmployeeID: leanID("employee", 1), Assigned: true}, leanAt(c.At), leanAt(c.At))
		if err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
		if got.Admitted != (got.Code == "") {
			t.Errorf("%+v: admitted %t with %q", c, got.Admitted, got.Code)
		}
		return got.Code
	})
}
