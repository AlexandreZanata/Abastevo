package adapters

import (
	"errors"
	"testing"
	"time"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	permission "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is in contracts/lean/Abastevo/Rules/Emp2Intake.lean. The cases
// count seconds.
func TestLeanEmp2IntakeRight(t *testing.T) {
	type grant struct {
		Role          permission.Role
		Scope         permission.ScopeType
		Created, From int
		To, Ended     *int
	}
	type span struct {
		From     int
		To       *int
		Disposal bool
	}
	type in struct {
		Producer           string
		Declared, Received int
		Grants             []grant
		Assigned           []span
	}
	rules := map[string]historyRule{"meter": meterHistoryRule, "fueling": fuelingHistoryRule(true), "fueling-of-another": fuelingHistoryRule(false)}
	base := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	at := func(seconds int) time.Time { return base.Add(time.Duration(seconds) * time.Second) }
	end := func(seconds *int) time.Time {
		if seconds == nil {
			return time.Time{}
		}
		return at(*seconds)
	}
	scope := meterHistoryScope(t)
	leancontract.Replay(t, "emp2/intake-right", func(c in) string {
		rule, ok := rules[c.Producer]
		if !ok {
			t.Fatal("unknown producer", c.Producer)
		}
		periods := []meterPermissionPeriod{}
		for i, g := range c.Grants {
			periods = append(periods, meterHistoryPeriod(t, scope, i+100, g.Role, g.Scope, at(g.Created), at(g.From), end(g.To), end(g.Ended)))
		}
		// No list of assets is an intake without a source of assignments.
		var assigned []meterAssignedPeriod
		if c.Assigned != nil {
			assigned = []meterAssignedPeriod{}
			for _, s := range c.Assigned {
				assigned = append(assigned, meterAssignedPeriod{from: at(s.From), to: end(s.To), disposalEnded: s.Disposal})
			}
		}
		got, err := historyDisposition(rule, scope, meterHistoryID(3), meterHistoryID(10), at(c.Declared), at(c.Received), periods, assigned)
		var denial *permission.PermissionDenial
		switch {
		case err == nil:
			return string(got)
		case errors.Is(err, permission.ErrPermissionDenied) && errors.As(err, &denial) && denial.Permission() == rule.permission:
			return "FORBIDDEN"
		case errors.Is(err, fleet.ErrUnavailable):
			return "UNAVAILABLE"
		}
		return err.Error()
	})
}
