package domain_test

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The models are in contracts/lean/Abastevo/Rules/AccessTrail.lean.

func TestLeanAccessSensitiveRead(t *testing.T) {
	type in struct{ Category, Stage string }
	type out struct{ Permission, Target, Action string }
	leancontract.Replay(t, "access/sensitive-read", func(c in) out {
		category := domain.AccessCategory(c.Category)
		action, err := category.Action(domain.AccessStage(c.Stage))
		if (err != nil) != (action == "") {
			t.Fatalf("%+v: action %q with error %v", c, action, err)
		}
		return out{category.Permission(), category.TargetType(), action}
	})
}

func TestLeanAccessTrailEvent(t *testing.T) {
	type definition struct {
		Action, Target string
		Reasons        []string
		ReasonRequired bool
	}
	type in struct {
		Vocabulary                                                             []definition
		Operation, Actor, Delegation, Action, Target, TargetID, Reason, Digest string
	}
	leancontract.Replay(t, "access/trail-event", func(c in) string {
		var definitions []domain.Definition
		for _, d := range c.Vocabulary {
			definitions = append(definitions, domain.Definition{Action: d.Action, TargetType: d.Target, Reasons: d.Reasons, RequireReason: d.ReasonRequired})
		}
		catalog, err := domain.NewCatalog(definitions)
		if err != nil {
			return "vocabulary"
		}
		if catalog.Validate(domain.Event{OperationID: c.Operation, ActorID: c.Actor, DelegationID: c.Delegation, Action: c.Action,
			TargetType: c.Target, TargetID: c.TargetID, ReasonCode: c.Reason, RequestHash: c.Digest}) != nil {
			return "refused"
		}
		return "stored"
	})
}
