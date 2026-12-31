package domain_test

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The models are in contracts/lean/Abastevo/Rules/AccessApi.lean: times are seconds.

func TestLeanAccessAPIScopes(t *testing.T) {
	type in struct{ Parent, Child []string }
	leancontract.Replay(t, "access/api-scopes", func(c in) bool { return domain.IsSubsetScopes(c.Parent, c.Child) })
}

func TestLeanAccessAPITerm(t *testing.T) {
	type in struct {
		Contract        string
		PaidPlan, Bound bool
		Start, End      int64
		Refunded, Price int64
		Now             int64
	}
	type out struct {
		Active bool
		State  string
	}
	leancontract.Replay(t, "access/api-term", func(c in) out {
		plans, start := []string{domain.PlanDeveloper, "", "unknown"}, time.Time{}
		if c.PaidPlan {
			plans = []string{domain.PlanStarter, domain.PlanBusiness, domain.PlanScale}
		}
		if c.Start != 0 {
			start = time.Unix(c.Start, 0)
		}
		var got out
		for i, plan := range plans {
			for _, cancelling := range []bool{false, true} {
				s := domain.SubscriptionAccess(c.Contract, plan, c.Bound, cancelling, start, time.Unix(c.End, 0), c.Refunded, c.Price, time.Unix(c.Now, 0))
				want := domain.PlanDeveloper
				if s.Active {
					want = plan
				}
				if s.PlanCode != want {
					t.Errorf("%+v: active %v with the plan %q", c, s.Active, s.PlanCode)
				}
				one := out{Active: s.Active, State: s.State}
				if i > 0 && one != got {
					t.Errorf("%+v: %s answers %+v, another plan %+v", c, plan, one, got)
				}
				got = one
			}
		}
		return got
	})
}

func TestLeanAccessAPIHistory(t *testing.T) {
	type in struct{ Today, Plan string }
	leancontract.Replay(t, "access/api-history", func(c in) string {
		plan, err := domain.LookupPlan(c.Plan)
		if err != nil {
			t.Fatal(err)
		}
		today, err := time.Parse(time.DateOnly, c.Today)
		if err != nil {
			t.Fatal(err)
		}
		first, last := plan.HistoryFloor(today), plan.HistoryFloor(today.Add(24*time.Hour-time.Second))
		if first != last {
			t.Errorf("%+v: the floor moves during the day: %s and %s", c, first, last)
		}
		return first
	})
}
