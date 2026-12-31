package domain_test

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is in contracts/lean/Abastevo/Rules/Emp2Trail.lean. The digest is
// not in the model: here every different entry must have a different one.
func TestLeanEmp2TrailEntry(t *testing.T) {
	type in struct {
		Category                                                         audit.AccessCategory
		Stage                                                            audit.AccessStage
		Account, Membership, Target, Grant, Request, Binding, Delegation string
	}
	type out struct {
		Stored                                                         bool
		Operation, Actor, Delegation, Action, Target, TargetID, Reason string
	}
	org, err := kernel.ParseOrgID("7b0e2a54-0000-4000-8000-0000000000aa")
	if err != nil {
		t.Fatal(err)
	}
	scope, err := kernel.NewOrgScope(org)
	if err != nil {
		t.Fatal(err)
	}
	digests := map[string]in{}
	leancontract.Replay(t, "emp2/trail-entry", func(c in) out {
		access := audit.SensitiveAccess{Category: c.Category, Stage: c.Stage, AccountID: c.Account, MembershipID: c.Membership,
			TargetID: c.Target, AccessID: c.Grant, RequestID: c.Request, Binding: c.Binding, DelegationID: c.Delegation}
		event, err := access.Event(scope)
		if (err == nil) != (access.Validate() == nil) {
			t.Errorf("%+v: the entry and its event disagree", c)
		}
		if err != nil {
			return out{}
		}
		// The delegation has its own column and is not under this digest.
		facts := c
		facts.Delegation = ""
		if other, seen := digests[event.RequestHash]; seen && other != facts {
			t.Errorf("%+v and %+v have one digest", facts, other)
		}
		digests[event.RequestHash] = facts
		return out{Stored: true, Operation: event.OperationID, Actor: event.ActorID, Delegation: event.DelegationID,
			Action: event.Action, Target: event.TargetType, TargetID: event.TargetID, Reason: event.ReasonCode}
	})
}
