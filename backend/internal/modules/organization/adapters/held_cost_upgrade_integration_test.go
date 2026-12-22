//go:build integration

package adapters_test

import (
	"bytes"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	expensepg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/adapters"
	fuelpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/adapters"
	heldpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/heldcost/adapters"
	heldcost "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/heldcost/application"
	orgpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	syncpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/adapters"
	syncapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	trippg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/jackc/pgx/v5"
)

// Costs held before this release become decidable: a failed upgrade changes
// nothing, recovery applies once and keeps every receipt, and a reviewer then
// accepts the older orphan.
func TestHeldCostUpgradeKeepsReceiptsAndOpensEarlierHolds(t *testing.T) {
	const migration = "000316_organization_held_costs.sql"
	previous := migrationsBefore(t, migration)
	f := orgtest.NewWithMigrations(t, previous)
	ctx := t.Context()
	_, _, onboarding, actor, flags := onboardingOnFixture(t, f)
	x := expenseFixtureFrom(t, fuelingFixtureOn(t, selfIntakeFixtureOn(t, syncFixtureOn(t, devicesFixtureOn(t, legalFixtureFor(t, f, onboarding, actor, flags)))), nil))
	role := pgx.Identifier{f.RuntimeRole}.Sanitize()
	if _, err := f.Admin.Exec(ctx, "GRANT SELECT,INSERT ON org_trip_cost_links,org_trip_orphan_costs,org_sync_review_items,org_sync_review_resolutions,org_sync_effects TO "+role+
		";GRANT SELECT ON org_trips,org_team_links,org_employee_profiles,org_held_fuelings,org_fueling_change_holds,org_meter_held_readings,org_trip_held_starts,org_memberships,org_device_enrollments,company_web_sessions TO "+role); err != nil {
		t.Fatal(err)
	}
	d := x.syncFixtureState
	direct, err := expensepg.NewIntakeHandler(x.expenseAuthority, x.meters, x.expenses, trippg.CostLinks{Store: &trippg.Store{Allocations: x.assets, NewID: func() (string, error) { return onboardingID(t), nil }}})
	if err != nil {
		t.Fatal(err)
	}
	config := expenseIntakeConfig(d)
	config.NoAsyncPlans[syncapp.OperationKey{Type: "expense.submit", Schema: 1}][protocol.AcceptedForReview] = syncapp.AtomicReview
	intake := syncpg.NewStore(config)
	process := func(op protocol.Operation) protocol.Acknowledgement {
		t.Helper()
		ack, err := intake.Process(ctx, d.source, op, protocol.DefaultLimits(), direct)
		if err != nil {
			t.Fatal("signed expense", err)
		}
		return ack
	}
	plain := x.directOp(t, d, x.declaredNow(t), nil)
	orphan := x.directOp(t, d, x.declaredNow(t), func(e, _ map[string]any) {
		e["soft_references"] = []any{map[string]any{"type": "trip", "id": onboardingID(t)}}
	})
	stored, held := process(plain), process(orphan)
	if stored.Result() != protocol.Accepted || held.Code() != "ORPHAN_REFERENCE" {
		t.Fatal("prior image", stored.Result(), held.Code())
	}

	owned := ""
	for _, function := range []string{"org_sync_review_source_valid(uuid,uuid,text,bigint)", "org_sync_review_resolution_source()", "org_sync_review_resolution_complete()", "org_sync_effect_source()",
		"org_meter_observation_guard()", "org_fueling_source()", "org_fueling_complete()", "org_expense_source()", "org_expense_complete()", "org_fueling_respect_held_identity()",
		"org_trip_orphan_reserve_identity()", "org_asset_current_usage(uuid,uuid)"} {
		owned += ";ALTER FUNCTION " + function + " OWNER TO $role"
	}
	dsn := migratorRole(t, f, "_held_cost", `GRANT USAGE,CREATE ON SCHEMA public TO $role;
 GRANT SELECT,INSERT ON schema_migrations TO $role;GRANT REFERENCES ON org_sync_review_items,org_assets TO $role`+owned)
	raw, err := fs.ReadFile(migrations.Files, migration)
	if err != nil {
		t.Fatal(err)
	}
	broken := fstest.MapFS{migration: &fstest.MapFile{Data: append(append([]byte{}, raw...), []byte("\nSELECT 1/0;\n")...)}}
	if _, err := migratetest.Apply(ctx, dsn, broken); err == nil || !strings.Contains(err.Error(), "SQLSTATE 22012") {
		t.Fatalf("forced failure did not occur after the migration: %v", err)
	}
	var proved bool
	if err := f.Admin.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM schema_migrations WHERE version='000316') AND to_regclass('org_held_costs') IS NULL
 AND to_regprocedure('org_sync_review_source_through_315(uuid,uuid,text,bigint)') IS NULL AND pg_get_functiondef('org_expense_source()'::regprocedure) NOT LIKE '%org_held_cost_receipt%'`).Scan(&proved); err != nil || !proved {
		t.Fatal("failed migration changed the prior image", err)
	}
	current := fstest.MapFS{}
	for name, file := range previous {
		current[name] = file
	}
	current[migration] = &fstest.MapFile{Data: raw}
	if applied, err := migratetest.Apply(ctx, dsn, current); err != nil || len(applied) != 1 || applied[0] != "000316" {
		t.Fatalf("populated recovery failed: %v %v", applied, err)
	}
	if applied, err := migratetest.Apply(ctx, dsn, current); err != nil || len(applied) != 0 {
		t.Fatal("migration rerun", err)
	}
	if err := migrate.Check(ctx, f.Admin, previous); err != nil {
		t.Fatal("the previous image does not accept the new head", err)
	}
	if _, err := f.Admin.Exec(ctx, "GRANT SELECT,INSERT ON org_held_costs TO "+role); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(process(plain).CanonicalBytes(), stored.CanonicalBytes()) || !bytes.Equal(process(orphan).CanonicalBytes(), held.CanonicalBytes()) {
		t.Fatal("upgrade changed a retained receipt")
	}

	catalog, err := audit.NewCatalog([]audit.Definition{{Action: "offl.review.resolved", TargetType: "offl.review"}})
	if err != nil {
		t.Fatal(err)
	}
	store := &heldpg.Store{Pool: f.Runtime, Audit: auditpg.NewStore(f.Runtime, catalog),
		Authority: orgpg.HeldCostAuthority{Memberships: x.legalFixtureState.store.Memberships, Roles: x.legalFixtureState.store.Roles, Capabilities: x.flags,
			Structure: &orgpg.ResourceStructure{Kind: orgpg.HeldCostStructure, Pool: f.Runtime}},
		Fuelings: fuelpg.HeldFuelings{Store: x.store, Readings: x.meters, Reviewed: x.meters.Reviews, Costs: x.expenses},
		Expenses: expensepg.HeldExpenses{Store: x.expenses, Lifecycle: x.meters}}
	owner := fleetActor(x.legalFixtureState)
	reviewer := heldcost.Actor{AccountID: owner.AccountID, SessionID: owner.SessionID}
	page, err := store.ListHeldCosts(ctx, x.scope, heldcost.Expenses, reviewer, x.legalFixtureState.member, heldcost.Filter{Limit: 10, State: heldcost.Open})
	if err != nil || len(page.Items) != 1 || page.Items[0].ReviewItemID != held.Snapshot().ReviewItemID || page.Items[0].Trip == nil || page.Items[0].Trip.Linkable {
		t.Fatal("earlier orphan is not in the queue", err, len(page.Items))
	}
	decision, err := heldcost.NewDecision(heldcost.DecisionInput{OperationID: onboardingID(t), ReviewItemID: page.Items[0].ReviewItemID, ExpectedRevision: 1, Decision: heldcost.Accept})
	if err != nil {
		t.Fatal(err)
	}
	if _, replay, err := store.ResolveHeldCost(ctx, x.scope, heldcost.Expenses, reviewer, x.legalFixtureState.member, decision); err != nil || replay {
		t.Fatal("earlier orphan was not accepted", err)
	}
	if err := f.Admin.QueryRow(ctx, `SELECT (SELECT count(*) FROM org_expenses WHERE review_state='SUBMITTED')=2 AND (SELECT count(*) FROM org_trip_cost_links)=0
 AND NOT EXISTS(SELECT 1 FROM org_held_costs) AND (SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid='org_held_costs'::regclass)`).Scan(&proved); err != nil || !proved {
		t.Fatal("accepted orphan facts", err)
	}
}
