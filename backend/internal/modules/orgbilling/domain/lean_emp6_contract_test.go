package domain

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	capability "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	payment "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The models are Emp6Billing.lean, Emp6Plan.lean and Emp6Settlement.lean in contracts/lean/Abastevo/Rules.
// They count seconds and name things by number; zero is an absent instant or an empty name.

func emp6At(second int64) time.Time {
	if second == 0 {
		return time.Time{}
	}
	return time.Unix(second, 0).UTC()
}

func emp6UUID(n int64) string { return fmt.Sprintf("7b0e2a54-0000-4000-8000-%012d", n) }

func emp6Scope(t *testing.T, n int64) kernel.OrgScope {
	t.Helper()
	id, err := kernel.ParseOrgID(emp6UUID(n))
	if err != nil {
		t.Fatal(err)
	}
	scope, err := kernel.NewOrgScope(id)
	if err != nil {
		t.Fatal(err)
	}
	return scope
}

func emp6Plan(p [3]int64) PlanKey {
	return PlanKey{Product: fmt.Sprintf("product-%d", p[0]), Plan: fmt.Sprintf("plan-%d", p[1]), Revision: p[2]}
}

type emp6Sub struct {
	Plan                        [3]int64
	State, Prior                SubscriptionState
	Start, Stop, Revision, Last int64
}

func (s emp6Sub) snapshot(t *testing.T) SubscriptionSnapshot {
	return SubscriptionSnapshot{Scope: emp6Scope(t, 1), SubscriptionID: emp6UUID(2), Plan: emp6Plan(s.Plan),
		State: s.State, PriorState: s.Prior, Period: Period{Start: emp6At(s.Start), End: emp6At(s.Stop)},
		Revision: s.Revision, LastEventAt: emp6At(s.Last)}
}

func (s emp6Sub) subscription(t *testing.T) Subscription {
	t.Helper()
	value := s.snapshot(t)
	sub, err := NewSubscription(value.Scope, value.SubscriptionID, value.Plan)
	if s.State != "" {
		sub, err = RestoreSubscription(value)
	}
	if err != nil {
		t.Fatalf("%+v: %v", s, err)
	}
	return sub
}

func TestLeanEmp6Subscription(t *testing.T) {
	type in struct {
		Sub       emp6Sub
		Own       bool
		Expected  int64
		Kind      EventKind
		Source    EvidenceSource
		At        int64
		Reference bool
		Term      *[2]int64
		Plan      *[3]int64
	}
	type out struct {
		Error string
		Sub   *emp6Sub
	}
	leancontract.Replay(t, "emp6/subscription", func(c in) out {
		sub := c.Sub.subscription(t)
		event := LifecycleEvent{Scope: emp6Scope(t, 1), SubscriptionID: emp6UUID(2), ExpectedRevision: c.Expected,
			Kind: c.Kind, Source: c.Source, At: emp6At(c.At), Reference: "evidence-1"}
		if !c.Reference {
			event.Reference = ""
		}
		plan := c.Sub.Plan
		if c.Term != nil {
			event.Period = Period{Start: emp6At(c.Term[0]), End: emp6At(c.Term[1])}
		}
		if c.Plan != nil {
			event.PlanChange = emp6Plan(*c.Plan)
		}
		if !c.Own {
			other := event
			other.Scope = emp6Scope(t, 9)
			if _, _, err := sub.Apply(other); !errors.Is(err, ErrUnboundEvidence) {
				t.Errorf("the fact of another company answers %v", err)
			}
			event.SubscriptionID = emp6UUID(9)
		}
		next, trail, err := sub.Apply(event)
		if err != nil {
			if next != (Subscription{}) || trail != (Transition{}) {
				t.Errorf("%+v: a refused fact left %+v", c, next)
			}
			for code, want := range map[string]error{"UNBOUND": ErrUnboundEvidence, "STALE": ErrStaleSubscription,
				"INVALID": ErrInvalidTransition} {
				if errors.Is(err, want) {
					return out{Error: code}
				}
			}
			return out{Error: err.Error()}
		}
		got := next.Snapshot()
		if c.Plan != nil && got.Plan == emp6Plan(*c.Plan) {
			plan = *c.Plan
		} else if got.Plan != emp6Plan(plan) {
			t.Errorf("%+v: the plan is %+v", c, got.Plan)
		}
		if trail.From != c.Sub.State || trail.To != got.State || trail.Revision != got.Revision ||
			trail.Kind != c.Kind || trail.Source != c.Source || trail.Period != got.Period || got.Scope != event.Scope {
			t.Errorf("%+v: the trail says %+v", c, trail)
		}
		return out{Sub: &emp6Sub{Plan: plan, State: got.State, Prior: got.PriorState, Start: got.Period.Start.Unix(),
			Stop: got.Period.End.Unix(), Revision: got.Revision, Last: got.LastEventAt.Unix()}}
	})
}

func TestLeanEmp6SubscriptionRecord(t *testing.T) {
	leancontract.Replay(t, "emp6/subscription-record", func(c emp6Sub) bool {
		_, err := RestoreSubscription(c.snapshot(t))
		return err == nil
	})
}

func TestLeanEmp6PlanRight(t *testing.T) {
	type in struct {
		Own, Same, Includes bool
		Sub                 emp6Sub
		Now                 int64
	}
	known, err := capability.NewCatalog([]string{"organizations", "reports"})
	if err != nil {
		t.Fatal(err)
	}
	leancontract.Replay(t, "emp6/plan-right", func(c in) bool {
		scope, key, code := emp6Scope(t, 1), emp6Plan(c.Sub.Plan), "organizations"
		if !c.Own {
			scope = emp6Scope(t, 9)
		}
		if !c.Same {
			key.Revision++
		}
		if !c.Includes {
			code = "reports"
		}
		plan, err := NewPlan(key, "Synthetic", []string{"organizations"}, nil, known)
		if err != nil {
			t.Fatal(err)
		}
		return CapabilityAllowed(scope, c.Sub.subscription(t), plan, code, emp6At(c.Now))
	})
}

func TestLeanEmp6PlanIncrease(t *testing.T) {
	type in struct {
		Ceiling    *int64
		Used, More int64
	}
	known, err := capability.NewCatalog([]string{"organizations"})
	if err != nil {
		t.Fatal(err)
	}
	leancontract.Replay(t, "emp6/plan-increase", func(c in) string {
		answers := map[string]bool{}
		for _, meter := range []Meter{ActiveVehicles, ActiveStations, StorageBytes, APICalls} {
			limits := map[Meter]int64{}
			if c.Ceiling != nil {
				limits[meter] = *c.Ceiling
			}
			plan, err := NewPlan(emp6Plan([3]int64{1, 1, 1}), "Synthetic", nil, limits, known)
			if err != nil {
				t.Fatal(err)
			}
			switch err := plan.CheckIncrease(meter, c.Used, c.More); {
			case err == nil:
				answers[""] = true
			case errors.Is(err, ErrInvalidUsage):
				answers["USAGE"] = true
			case errors.Is(err, ErrLimitUndefined):
				answers["UNDEFINED"] = true
			case errors.Is(err, ErrLimitReached):
				answers["REACHED"] = true
			}
		}
		for answer := range answers {
			if len(answers) == 1 {
				return answer
			}
		}
		return fmt.Sprintf("the resources disagree: %v", answers)
	})
}

func TestLeanEmp6PlanRevision(t *testing.T) {
	type limit struct {
		Meter   Meter
		Ceiling int64
	}
	type in struct {
		Product, Plan, Name string
		Revision            int64
		Capabilities        []string
		Limits              []limit
	}
	type out struct {
		Capabilities []string
		Limits       [4]*int64
	}
	known, err := capability.NewCatalog([]string{"organizations", "reports"})
	if err != nil {
		t.Fatal(err)
	}
	leancontract.Replay(t, "emp6/plan-revision", func(c in) *out {
		limits := map[Meter]int64{}
		for _, one := range c.Limits {
			limits[one.Meter] = one.Ceiling
		}
		key := PlanKey{Product: c.Product, Plan: c.Plan, Revision: c.Revision}
		plan, err := NewPlan(key, c.Name, c.Capabilities, limits, known)
		if err != nil {
			return nil
		}
		if plan.Key() != key || plan.Name() != c.Name {
			t.Errorf("%+v: the plan is %+v", c, plan)
		}
		answer := out{Capabilities: plan.Capabilities()}
		for i, meter := range []Meter{ActiveVehicles, ActiveStations, StorageBytes, APICalls} {
			if ceiling, err := plan.Limit(meter); err == nil {
				answer.Limits[i] = &ceiling
			}
		}
		return &answer
	})
}

func TestLeanEmp6PlanSelection(t *testing.T) {
	type in struct {
		Active, Keep []int64
		Limit        int64
	}
	names := func(ids []int64) []string {
		out := make([]string, 0, len(ids))
		for _, id := range ids {
			out = append(out, emp6UUID(id))
		}
		return out
	}
	leancontract.Replay(t, "emp6/plan-selection", func(c in) *[]int64 {
		leave, err := SelectPlanArchives(names(c.Active), names(c.Keep), c.Limit)
		if err != nil {
			return nil
		}
		ids := []int64{}
		for _, name := range leave {
			for _, id := range c.Active {
				if emp6UUID(id) == name {
					ids = append(ids, id)
				}
			}
		}
		return &ids
	})
}

func TestLeanEmp6PlanCorrection(t *testing.T) {
	type in struct {
		Kind     AdjustmentKind
		Currency string
		Centavos int64
	}
	leancontract.Replay(t, "emp6/plan-correction", func(c in) *int64 {
		delta, err := AdjustmentDelta(c.Kind, payment.Money{Centavos: c.Centavos, Currency: c.Currency})
		if err != nil {
			return nil
		}
		return &delta
	})
}

func TestLeanEmp6Settlement(t *testing.T) {
	type notice struct {
		Pix                                    bool
		Environment, Merchant, Event, Resource int64
	}
	type in struct {
		Binding struct {
			Approved                                           bool
			Channel                                            payment.Channel
			Environment, Merchant, Offer, Price                int64
			Org, Subscription, Customer, Contract, Start, Stop int64
			Reference                                          *[2]int64
		}
		Notice notice
		Fact   struct {
			Notice                                       notice
			Org, Subscription, Customer, Contract, Offer int64
			Reference                                    *[2]int64
			PaidOn                                       int64 `json:"paid_on"`
			Channel                                      payment.Channel
			Resource, Charge                             int64
			Settled                                      bool
			At, Gross                                    int64
			Brl                                          bool
			Start, Stop                                  int64
		}
		Now int64
	}
	type out struct {
		Error string
		At    int64
	}
	name := func(n int64) string {
		if n == 0 {
			return ""
		}
		return fmt.Sprintf("name-%d", n)
	}
	environment := func(n int64) payment.Environment {
		return map[int64]payment.Environment{1: payment.EnvironmentTest, 2: payment.EnvironmentProduction}[n]
	}
	reference := func(r *[2]int64) string {
		switch {
		case r == nil:
			return ""
		case r[0] == 0:
			return fmt.Sprintf("personal-%d", r[1])
		}
		return "abv_org:" + emp6UUID(r[0]) + ":" + emp6UUID(r[1])
	}
	read := func(n notice) BillingNotice {
		provider := payment.ProviderStripe
		if n.Pix {
			provider = payment.ProviderAsaas
		}
		return BillingNotice{Provider: provider, Environment: environment(n.Environment), Merchant: name(n.Merchant),
			EventID: name(n.Event), PayloadHash: strings.Repeat("a", 64), ResourceRef: name(n.Resource)}
	}
	leancontract.Replay(t, "emp6/settlement", func(c in) out {
		b, f := c.Binding, c.Fact
		binding := BillingBinding{Scope: emp6Scope(t, b.Org), SubscriptionID: emp6UUID(b.Subscription),
			Offer: BillingOffer{Plan: emp6Plan([3]int64{1, 1, 1}), Channel: b.Channel,
				Environment: environment(b.Environment),
				Merchant:    name(b.Merchant), ProviderOfferRef: name(b.Offer), Price: payment.BRL(b.Price),
				Term: payment.TermMonthly},
			ProviderCustomerRef: name(b.Customer), ProviderContractRef: name(b.Contract),
			AsaasExternalRef: reference(b.Reference),
			ExpectedTerm:     Period{Start: emp6At(b.Start), End: emp6At(b.Stop)}}
		if b.Approved {
			binding.Offer.ApprovalRef = "review-1"
		}
		fact := CanonicalBillingFact{Notice: read(f.Notice), Scope: emp6Scope(t, f.Org),
			SubscriptionID: emp6UUID(f.Subscription),
			CustomerRef:    name(f.Customer), ContractRef: name(f.Contract), ProviderOfferRef: name(f.Offer),
			AsaasExternalRef: reference(f.Reference), ProviderPaidOn: emp6At(f.PaidOn), Channel: f.Channel,
			ResourceRef: name(f.Resource), ChargeRef: name(f.Charge), Outcome: BillingUnsettled, At: emp6At(f.At),
			Gross: payment.BRL(f.Gross), PaidTerm: Period{Start: emp6At(f.Start), End: emp6At(f.Stop)}}
		if f.Settled {
			fact.Outcome = BillingSettled
		}
		if !f.Brl {
			fact.Gross.Currency = "USD"
		}
		event, err := binding.SettlementEvent(read(c.Notice), fact, 4, emp6At(c.Now))
		var future FutureTermError
		switch {
		case err == nil:
			if event.Kind != ConfirmSettlement || event.Source != VerifiedBilling || event.Scope != binding.Scope ||
				event.SubscriptionID != binding.SubscriptionID || event.Period != binding.ExpectedTerm ||
				event.ExpectedRevision != 4 || event.PlanChange != (PlanKey{}) {
				t.Errorf("%+v: the fact is %+v", c, event)
			}
			return out{At: event.At.Unix()}
		case event != (LifecycleEvent{}):
			t.Errorf("%+v: a refused payment left %+v", c, event)
		case errors.As(err, &future):
			return out{Error: "FUTURE", At: future.EffectiveAt.Unix()}
		}
		for _, one := range []struct {
			code string
			err  error
		}{{"UNAPPROVED", ErrOfferUnapproved}, {"AFTER_TERM", ErrSettlementAfterTerm},
			{"UNSETTLED", ErrBillingUnsettled},
			{"AMOUNT", payment.ErrAmountMismatch}, {"BINDING", ErrBillingBinding}} {
			if errors.Is(err, one.err) {
				return out{Error: one.code}
			}
		}
		return out{Error: err.Error()}
	})
}
