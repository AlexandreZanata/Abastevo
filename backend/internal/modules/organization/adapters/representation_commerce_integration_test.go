//go:build integration

package adapters_test

import (
	"context"
	"testing"
	"time"

	billpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgbilling/adapters"
	billing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgbilling/domain"
	capability "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	paypg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/adapters"
	profileadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// representationFacts is everything that a commercial event must leave alone:
// the claim, its decisions, the representation with its validity, the roles of
// the company and the public badge.
func representationFacts(t *testing.T, pool *pgxpool.Pool, org, station string) string {
	t.Helper()
	var facts string
	if err := pool.QueryRow(t.Context(), `SELECT jsonb_build_object(
		'claims',(SELECT jsonb_agg(to_jsonb(c) ORDER BY c.id) FROM profile_claims c WHERE c.station_id=$1),
		'decisions',(SELECT jsonb_agg(to_jsonb(d) ORDER BY d.id) FROM claim_decisions d JOIN profile_claims c ON c.id=d.claim_id WHERE c.station_id=$1),
		'grants',(SELECT jsonb_agg(to_jsonb(g) ORDER BY g.id) FROM representation_grants g WHERE g.station_id=$1),
		'team',(SELECT jsonb_agg(to_jsonb(r) ORDER BY r.id) FROM org_role_assignments r WHERE r.org_id=$2))::text`, station, org).Scan(&facts); err != nil {
		t.Fatal(err)
	}
	badge, err := (profileadapters.ReviewDecisions{Pool: pool}).HasRepresentation(t.Context(), station, "04218406000104",
		func(context.Context, string) (bool, error) { return true, nil },
		func(context.Context, string) (bool, error) { return true, nil })
	if err != nil || !badge {
		t.Fatal("the badge left the station", badge, err)
	}
	return facts
}

// BR-CLAIM-026: trial, payment, delay, suspension, cancellation and the personal
// Premium of the representative leave the representation as it was.
func TestPlanAndPaymentLeaveTheRepresentationAlone(t *testing.T) {
	x := agreementHTTP(t)
	ctx, org, station := t.Context(), x.org, x.stationID
	before := representationFacts(t, x.f.Admin, org, station)
	same := func(step string) {
		t.Helper()
		if now := representationFacts(t, x.f.Admin, org, station); now != before {
			t.Fatalf("%s changed the representation\n%s\n%s", step, before, now)
		}
	}
	payments := paypg.NewStore(x.f.Runtime)
	order := createPersonalPremiumFixture(t, payments, x.station.account)
	same("a paid Premium")
	if err := payments.RevokeGrant(ctx, order, lifecycleDBNow(t, x.legalFixtureState)); err != nil {
		t.Fatal(err)
	}
	same("a revoked Premium")

	known, err := capability.NewCatalog(enterprisesuite.CapabilityCodes())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := x.f.Admin.Exec(ctx, `INSERT INTO enterprise_plan_catalog(product_code,plan_code,revision,display_name,capabilities,active_vehicles)
		VALUES('fleet','commerce',1,'Synthetic commerce',ARRAY['organizations'],10)`); err != nil {
		t.Fatal(err)
	}
	ledger, key := billpg.SubscriptionLedger{Capabilities: known}, billing.PlanKey{Product: "fleet", Plan: "commerce", Revision: 1}
	at := lifecycleDBNow(t, x.legalFixtureState)
	paid := billing.Period{Start: at, End: at.Add(time.Hour)}
	subscription := onboardingID(t)
	for i, step := range []struct {
		kind   billing.EventKind
		source billing.EvidenceSource
		period billing.Period
		want   billing.SubscriptionState
	}{
		{billing.StartTrial, billing.TrialPolicy, paid, billing.Trialing},
		{billing.ConfirmSettlement, billing.VerifiedBilling, paid, billing.Active},
		{billing.ReportPastDue, billing.VerifiedBilling, billing.Period{}, billing.PastDue},
		{billing.SuspendAccess, billing.ReviewedOperator, billing.Period{}, billing.Suspended},
		{billing.RestoreAccess, billing.ReviewedOperator, billing.Period{}, billing.PastDue},
		{billing.ScheduleCancellation, billing.VerifiedBilling, billing.Period{}, billing.Cancelling},
		{billing.ConfirmCancellation, billing.VerifiedBilling, billing.Period{}, billing.Cancelled},
	} {
		event := billing.LifecycleEvent{Scope: x.scope, SubscriptionID: subscription, ExpectedRevision: int64(i), Kind: step.kind, Source: step.source,
			At: lifecycleDBNow(t, x.legalFixtureState), Reference: "synthetic-commerce", Period: step.period}
		opening := func(pgx.Tx) error { return nil }
		if i == 0 {
			event.At = at
			opening = x.f.PrepareSubscriptionOpening(t, key, event)
		}
		if err := database.WithOrgTx(ctx, x.f.Runtime, x.scope, func(tx pgx.Tx) error {
			applied, err := ledger.ApplyTx(ctx, tx, key, event)
			if err == nil && applied.To != step.want {
				t.Fatalf("%s went to %s, want %s", step.kind, applied.To, step.want)
			}
			if err != nil {
				return err
			}
			return opening(tx)
		}); err != nil {
			t.Fatal(step.kind, err)
		}
		same(string(step.kind))
	}
}

// BR-CLAIM-026: neither does the life of a fuel agreement with that station.
func TestAgreementLeavesTheRepresentationAlone(t *testing.T) {
	x := agreementHTTP(t)
	before := representationFacts(t, x.f.Admin, x.org, x.stationID)
	same := func(step string) {
		t.Helper()
		if now := representationFacts(t, x.f.Admin, x.org, x.stationID); now != before {
			t.Fatalf("%s changed the representation\n%s\n%s", step, before, now)
		}
	}
	agreement := x.proposed(t)
	same("a proposal")
	if code := x.decide(t, agreement, "accept"); code != 200 {
		t.Fatal("the station did not accept", code)
	}
	same("an accepted agreement")
	for i, step := range []string{"suspend", "end"} {
		x.command(t, "/station-agreements/"+agreement+"/"+step, map[string]any{"revision": i + 2, "reason": "Synthetic review"})
		same(step)
	}
}
