//go:build integration

package adapters_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	intelligence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	expensepg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/adapters"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

type splitFixture struct {
	levelsFixture
	owner, finance matrixPerson
}

func expenseSplitFixture(t *testing.T) splitFixture {
	t.Helper()
	x := approvalLevelsFixture(t)
	return splitFixture{levelsFixture: x, owner: x.as(t, "OWNER", "ORG"), finance: x.as(t, "FINANCE", "ORG")}
}

// truck adds an active vehicle; a draft one was never put to use.
func (x splitFixture) truck(t *testing.T, name, plate string, active bool) string {
	t.Helper()
	id := x.call(t, x.owner, "/fleet/assets/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": "VEHICLE", "name": name, "plate": plate, "unit_id": x.unit,
		"usage_basis": "DISTANCE", "category": map[string]any{"new_label": "Synthetic " + plate}, "tanks": []any{map[string]any{"role": "MAIN", "capacity_milli": "300000", "products": []string{"DIESEL_S10"}}}}, 201, "", "")["asset_id"].(string)
	if !active {
		return id
	}
	x.call(t, x.owner, "/fleet/assets/"+id+"/meters/install", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1, "opening_reading_id": onboardingID(t), "kind": "ODOMETER", "label": "Synthetic odometer",
		"opening_value": "10000000", "method": "TYPED", "occurred_at": time.Now().UTC().Add(-time.Hour).Format(time.RFC3339), "entry_zone": "America/Cuiaba", "device_offset_seconds": -14400}, 201, "", "")
	x.call(t, x.owner, "/fleet/assets/"+id+"/activate", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 2}, 200, "", "")
	return id
}

// approved is an expense whose review ended with an approval in full.
func (x splitFixture) approved(t *testing.T, amount string) string {
	t.Helper()
	id := x.underReview(t, x.finance, amount, amount)
	x.call(t, x.finance, "/expenses/"+id+"/review/decide", x.decision(t, "APPROVE", 2), 200, "", "")
	return id
}

func parted(pairs ...string) []any {
	parts := []any{}
	for i := 0; i < len(pairs); i += 2 {
		parts = append(parts, map[string]any{"target_id": pairs[i], "amount_centavos": pairs[i+1]})
	}
	return parts
}

func splitBody(t *testing.T, version int, dimension string, pairs ...string) map[string]any {
	t.Helper()
	return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 3, "split_version": version, "dimension": dimension, "parts": parted(pairs...), "reason": "One policy for two trucks"}
}

func (x splitFixture) save(t *testing.T, p matrixPerson, id string, body map[string]any, status int, code string) map[string]any {
	t.Helper()
	permission := ""
	if code == "FORBIDDEN" {
		permission = "exp.expense.review"
	}
	return x.valid(t, map[bool]string{true: "EnterpriseExpenseSplitSaved", false: "EnterpriseError"}[status == 200], x.call(t, p, "/expenses/"+id+"/split/save", body, status, code, permission))
}

func (x splitFixture) read(t *testing.T, p matrixPerson, id string) map[string]any {
	t.Helper()
	return x.valid(t, "EnterpriseExpenseSplitView", x.call(t, p, "/expenses/"+id+"/split/read", map[string]any{}, 200, "", ""))
}

// inEffect lists the parts that count now, as place and amount.
func inEffect(view map[string]any) (out []string) {
	for _, v := range view["versions"].([]any) {
		if version := v.(map[string]any); version["in_effect"] == true {
			for _, p := range version["parts"].([]any) {
				out = append(out, p.(map[string]any)["name"].(string)+" "+p.(map[string]any)["amount_centavos"].(string))
			}
		}
	}
	return out
}

func (x splitFixture) stored(t *testing.T, id string) (versions, parts int) {
	t.Helper()
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM org_expense_splits WHERE expense_id=$1),(SELECT count(*) FROM org_expense_split_parts WHERE expense_id=$1)`, id).Scan(&versions, &parts); err != nil {
		t.Fatal(err)
	}
	return versions, parts
}

// line opens one budget line for the days around the fixture.
func (x splitFixture) line(t *testing.T, dimension, target, limit string) string {
	t.Helper()
	day := x.declaredNow(t).In(time.FixedZone("synthetic", -4*3600))
	body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "period_start": day.AddDate(0, 0, -1).Format(time.DateOnly), "period_end": day.AddDate(0, 0, 2).Format(time.DateOnly), "dimension": dimension, "limit_centavos": limit}
	if target != "" {
		body["target_id"] = target
	}
	return x.call(t, x.owner, "/budgets/lines/create", body, 200, "", "")["line_id"].(string)
}

func (x splitFixture) consumed(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, v := range x.call(t, x.owner, "/budgets/lines/list", map[string]any{}, 200, "", "")["lines"].([]any) {
		line := v.(map[string]any)
		out[line["line_id"].(string)] = line["consumed_centavos"].(string)
	}
	return out
}

func (x splitFixture) consumes(t *testing.T, when string, want map[string]string) {
	t.Helper()
	if got := x.consumed(t); !maps.Equal(got, want) {
		t.Fatalf("%s: consumed %v, want %v", when, got, want)
	}
}

// EMP-EXP-006, B-BR-EMP-800 to 804: who divides, what a split may be, its
// versions and what each reader still receives.
func TestExpenseSplitThroughCompanyHTTP(t *testing.T) {
	x := expenseSplitFixture(t)
	norte, sul := x.truck(t, "Truck north", "NOR1T01", true), x.truck(t, "Truck south", "SUL1T02", true)
	works := allocationCentre(t, x.legalFixtureState, "WORKS")
	farm := allocationCentre(t, x.legalFixtureState, "FARM")
	id := x.underReview(t, x.finance, "7430", "6010")
	if view := x.read(t, x.owner, id); view["state"] != "IN_REVIEW" || view["amount_centavos"] != nil || view["split_version"] != float64(0) || len(view["versions"].([]any)) != 0 || view["asset"].(map[string]any)["id"] != x.vehicle.AssetID || view["cost_centre"] != nil {
		t.Fatal("before the approval", view)
	}
	early := splitBody(t, 0, "ASSET", norte, "3000", sul, "3010")
	early["revision"] = 2
	x.save(t, x.finance, id, early, 409, "CONFLICT")
	x.call(t, x.finance, "/expenses/"+id+"/review/decide", x.partial(t, 2, "5001"), 200, "", "")
	if view := x.read(t, x.finance, id); view["amount_centavos"] != "5001" || view["sequence"] != float64(3) {
		t.Fatal("the split starts from the approved amount", view)
	}
	reviewFields, authorFields := fieldNames(x.expenseView(t, x.finance, id)), ""
	author := incidentLogin(t, x.syncFixtureState.person, x.router)
	own := func() string {
		t.Helper()
		return fieldNames(x.call(t, author, "/expenses/"+id+"/mine/read", map[string]any{}, 200, "", ""))
	}
	authorFields = own()

	// The parts add up to the approved amount or nothing is kept.
	for name, body := range map[string]map[string]any{
		"submitted share":  splitBody(t, 0, "ASSET", norte, "3000", sul, "3010"),
		"one centavo less": splitBody(t, 0, "ASSET", norte, "2500", sul, "2500"),
		"one centavo more": splitBody(t, 0, "ASSET", norte, "2501", sul, "2501"),
		"one part":         splitBody(t, 0, "ASSET", norte, "5001"),
		"no part":          splitBody(t, 0, "ASSET"),
		"empty part":       splitBody(t, 0, "ASSET", norte, "5001", sul, "0"),
		"negative part":    splitBody(t, 0, "ASSET", norte, "5002", sul, "-1"),
		"fraction":         splitBody(t, 0, "ASSET", norte, "2500.5", sul, "2500.5"),
		"repeated place":   splitBody(t, 0, "ASSET", norte, "2500", norte, "2501"),
		"other kind":       splitBody(t, 0, "ASSET", norte, "2500", works, "2501"),
		"unknown place":    splitBody(t, 0, "ASSET", norte, "2500", onboardingID(t), "2501"),
		"not a place":      splitBody(t, 0, "ASSET", norte, "2500", "north", "2501"),
		"dimension":        splitBody(t, 0, "UNIT", x.unit, "2500", norte, "2501"),
		"parts of nothing": splitBody(t, 0, "NONE", norte, "2500", sul, "2501"),
	} {
		t.Run(name, func(t *testing.T) { x.save(t, x.finance, id, body, 422, "VALIDATION_FAILED") })
	}
	for name, edit := range map[string]func(map[string]any){
		"no reason":    func(b map[string]any) { b["reason"] = "" },
		"blank reason": func(b map[string]any) { b["reason"] = "  " },
		"long reason":  func(b map[string]any) { b["reason"] = strings.Repeat("a", 281) },
		"no version":   func(b map[string]any) { delete(b, "split_version") },
		"no parts":     func(b map[string]any) { delete(b, "parts") },
	} {
		t.Run(name, func(t *testing.T) {
			body := splitBody(t, 0, "ASSET", norte, "2500", sul, "2501")
			edit(body)
			x.save(t, x.finance, id, body, 422, "VALIDATION_FAILED")
		})
	}
	x.save(t, x.finance, id, splitBody(t, 0, "NONE"), 409, "CONFLICT")
	if versions, parts := x.stored(t, id); versions != 0 || parts != 0 {
		t.Fatal("a refused split was kept", versions, parts)
	}

	// Divided, delivered again and used again for something else.
	first := splitBody(t, 0, "ASSET", norte, "2501", sul, "2500")
	if got := x.save(t, x.finance, id, first, 200, ""); got["split_version"] != float64(1) || got["replayed"] != false {
		t.Fatal("split", got)
	}
	if got := x.save(t, x.finance, id, first, 200, ""); got["split_version"] != float64(1) || got["replayed"] != true {
		t.Fatal("replay", got)
	}
	reused := maps.Clone(first)
	reused["parts"] = parted(norte, "2500", sul, "2501")
	x.save(t, x.finance, id, reused, 409, "OPERATION_ID_REUSED")
	if got := inEffect(x.read(t, x.owner, id)); !slices.Equal(got, []string{"Truck north 2501", "Truck south 2500"}) {
		t.Fatal("parts in effect", got)
	}

	// Corrected by another person into cost centres, from the version on screen.
	stale := splitBody(t, 0, "COST_CENTRE", works, "5000", farm, "1")
	x.save(t, x.owner, id, stale, 409, "CONFLICT")
	other := splitBody(t, 1, "COST_CENTRE", works, "5000", farm, "1")
	other["revision"] = 2
	x.save(t, x.owner, id, other, 409, "CONFLICT")
	second := splitBody(t, 1, "COST_CENTRE", works, "5000", farm, "1")
	second["reason"] = "It is a cost of two contracts"
	x.save(t, x.owner, id, second, 200, "")
	view := x.read(t, x.finance, id)
	versions := view["versions"].([]any)
	if got := inEffect(view); !slices.Equal(got, []string{"Synthetic centre WORKS 5000", "Synthetic centre FARM 1"}) || len(versions) != 2 || view["split_version"] != float64(2) {
		t.Fatal("corrected split", view)
	}
	earlier := versions[0].(map[string]any)
	if earlier["in_effect"] != false || earlier["reason"] != "One policy for two trucks" || len(earlier["parts"].([]any)) != 2 || earlier["parts"].([]any)[0].(map[string]any)["code"] != "NOR1T01" {
		t.Fatal("the earlier split is no longer readable", earlier)
	}
	// Given back to the recorded vehicle.
	x.save(t, x.owner, id, splitBody(t, 2, "NONE"), 200, "")
	if view := x.read(t, x.finance, id); inEffect(view) != nil || len(view["versions"].([]any)) != 3 {
		t.Fatal("ended split", view)
	}
	x.save(t, x.owner, id, splitBody(t, 3, "NONE"), 409, "CONFLICT")
	x.save(t, x.owner, id, splitBody(t, 3, "ASSET", norte, "1", sul, "5000"), 200, "")
	if n, parts := x.stored(t, id); n != 4 || parts != 6 {
		t.Fatal("stored versions", n, parts)
	}

	// The installed apps and the review panel receive what they know.
	if got := fieldNames(x.expenseView(t, x.finance, id)); got != reviewFields {
		t.Fatal("the review answer changed", got)
	}
	if got := own(); got != authorFields {
		t.Fatal("the answer of the author changed", got)
	}
	var actions, amounts int
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*),count(*) FILTER(WHERE to_jsonb(a)::text ~ '[^0-9a-f.-]5001[^0-9a-f.-]' OR to_jsonb(a)::text LIKE '%policy for%') FROM org_audit_events a WHERE target_id=$1 AND action='expense.split.changed' AND target_type='expense.split'`, id).Scan(&actions, &amounts); err != nil || actions != 4 || amounts != 0 {
		t.Fatal("audit", actions, amounts, err)
	}
}

// B-BR-EMP-800 and 808: who may not divide, whatever else they may do.
func TestExpenseSplitNeedsTheWholeCompany(t *testing.T) {
	x := expenseSplitFixture(t)
	org := x.scope.OrgID().String()
	norte, sul := x.truck(t, "Truck north", "NOR1T01", true), x.truck(t, "Truck south", "SUL1T02", true)
	id := x.approved(t, "4310")
	body := func() map[string]any { return splitBody(t, 0, "ASSET", norte, "4000", sul, "310") }
	reads := func(p matrixPerson, status int, code, permission string) {
		t.Helper()
		x.call(t, p, "/expenses/"+id+"/split/read", map[string]any{}, status, code, permission)
	}
	// One vehicle, one unit: they review this expense and do not move its cost.
	one := matrixNewPerson(t, x.deviceFixtureState, x.router)
	if err := unitSchemaExec(t, x.legalFixtureState, `INSERT INTO org_role_assignments(org_id,id,membership_id,role,scope_type,scope_target,valid_from,assigned_by,reason) VALUES($1,$2,$3,'APPROVER','ASSET',$4,$5,$6,'Synthetic approver of one vehicle')`,
		org, onboardingID(t), one.member, x.vehicle.AssetID, time.Now().UTC(), x.deviceFixtureState.member); err != nil {
		t.Fatal(err)
	}
	unit := x.as(t, "FINANCE", "UNIT")
	for _, p := range []matrixPerson{one, unit} {
		x.expenseView(t, p, id)
		reads(p, 403, "FORBIDDEN", "exp.expense.review")
		x.save(t, p, id, body(), 403, "FORBIDDEN")
	}
	for _, role := range []string{"AUDITOR", "FLEET_MANAGER", "SUPERVISOR", "OPERATIONS_STAFF", "DRIVER"} {
		p := x.as(t, role, "ORG")
		reads(p, 403, "FORBIDDEN", "exp.expense.review")
		x.save(t, p, id, body(), 403, "FORBIDDEN")
	}
	// Who recorded the expense, although they review the whole company.
	author := incidentLogin(t, x.syncFixtureState.person, x.router)
	matrixAssign(t, x.deviceFixtureState, author, "FINANCE", "ORG", "ACTIVE")
	reads(author, 200, "", "")
	x.save(t, author, id, body(), 409, "SELF_APPROVAL")
	// Nor somebody with the right of the author.
	helper := matrixNewPerson(t, x.deviceFixtureState, x.router)
	var source string
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT id::text FROM org_role_assignments WHERE org_id=$1 AND membership_id=$2 AND ended_at IS NULL`, org, author.member).Scan(&source); err != nil {
		t.Fatal(err)
	}
	x.call(t, author, "/delegations/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "assignment_id": source, "membership_id": helper.member, "role": "FINANCE", "scope": "ORG", "target_id": org,
		"valid_to": time.Now().UTC().Add(time.Hour).Format(time.RFC3339), "reason": "Synthetic holiday"}, 201, "", "")
	x.save(t, helper, id, body(), 409, "SELF_APPROVAL")
	// Another company does not learn that the expense exists.
	other := devicesFixtureOn(t, legalFixtureFor(t, x.f, x.onboarding, x.actor, x.flags))
	outsider := x.owner
	outsider.employee, outsider.member = teamDriver(t, other.legalFixtureState, x.owner.account)
	matrixAssign(t, other, outsider, "OWNER", "ORG", "ACTIVE")
	for path, in := range map[string]map[string]any{"read": {}, "save": body()} {
		matrixCall(t, x.deviceFixtureState, x.router, outsider, "/v1/orgs/"+other.scope.OrgID().String()+"/expenses/"+id+"/split/"+path, in, 404, "NOT_FOUND", "", nil)
	}
	x.call(t, x.owner, "/expenses/"+onboardingID(t)+"/split/read", map[string]any{}, 404, "NOT_FOUND", "")
	x.save(t, x.owner, onboardingID(t), body(), 404, "NOT_FOUND")
	if versions, _ := x.stored(t, id); versions != 0 {
		t.Fatal("a refused person divided the expense")
	}
	x.save(t, x.finance, id, body(), 200, "")
}

// B-BR-EMP-804 and 805: places that no longer receive costs, and a locked month.
func TestExpenseSplitPlacesAndLockedMonth(t *testing.T) {
	x := expenseSplitFixture(t)
	norte, draft := x.truck(t, "Truck north", "NOR1T01", true), x.truck(t, "Truck draft", "DRF1T03", false)
	works, closed, farm := allocationCentre(t, x.legalFixtureState, "WORKS"), allocationCentre(t, x.legalFixtureState, "CLOSED"), allocationCentre(t, x.legalFixtureState, "FARM")
	id := x.approved(t, "4310")
	x.save(t, x.finance, id, splitBody(t, 0, "ASSET", norte, "4000", draft, "310"), 422, "VALIDATION_FAILED")
	x.save(t, x.finance, id, splitBody(t, 0, "COST_CENTRE", works, "4000", closed, "310"), 200, "")
	// A place with a part is archived as before, and its name stays.
	x.call(t, x.owner, "/cost-centres/"+closed+"/archive", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 200, "", "")
	if got := inEffect(x.read(t, x.owner, id)); !slices.Equal(got, []string{"Synthetic centre WORKS 4000", "Synthetic centre CLOSED 310"}) {
		t.Fatal("an archived place left the split", got)
	}
	x.save(t, x.finance, id, splitBody(t, 1, "COST_CENTRE", works, "4001", closed, "309"), 422, "VALIDATION_FAILED")
	x.save(t, x.finance, id, splitBody(t, 1, "COST_CENTRE", works, "4001", farm, "309"), 200, "")
	x.save(t, x.finance, id, splitBody(t, 2, "ASSET", norte, "4001", x.vehicle.AssetID, "309"), 200, "")
	for _, step := range []struct {
		path     string
		revision int
	}{{"deactivate", 3}, {"archive", 4}} {
		body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": step.revision}
		if step.path == "deactivate" {
			body["reason"] = "Synthetic sale"
		}
		if step.path == "archive" {
			x.save(t, x.finance, id, splitBody(t, 3, "ASSET", norte, "4002", x.vehicle.AssetID, "308"), 200, "")
			x.call(t, x.owner, "/fleet/assets/"+norte+"/dispose", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 4, "kind": "SALE", "reason": "Synthetic sale", "disposed_at": time.Now().UTC().Format(time.RFC3339Nano)}, 200, "", "")
			body["revision"] = 5
		}
		x.call(t, x.owner, "/fleet/assets/"+norte+"/"+step.path, body, 200, "", "")
	}
	x.save(t, x.finance, id, splitBody(t, 4, "ASSET", norte, "4003", x.vehicle.AssetID, "307"), 422, "VALIDATION_FAILED")
	if got := inEffect(x.read(t, x.owner, id)); len(got) != 2 || got[0] != "Truck north 4002" {
		t.Fatal("an archived vehicle left the split", got)
	}

	// A locked month keeps the split that it closed with.
	month := x.declaredNow(t).In(time.FixedZone("synthetic", -4*3600)).Format("2006-01")
	x.call(t, x.owner, "/finance/periods/"+month+"/close", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 200, "", "")
	x.save(t, x.finance, id, splitBody(t, 4, "NONE"), 409, "PERIOD_LOCKED")
	x.save(t, x.finance, id, splitBody(t, 4, "COST_CENTRE", works, "4000", farm, "310"), 409, "PERIOD_LOCKED")
	if len(inEffect(x.read(t, x.owner, id))) != 2 {
		t.Fatal("a locked month lost its split")
	}
}

// B-BR-EMP-802 and 806: the parts reach only the lines of their dimension, and
// no line passes its limit because of a split.
func TestExpenseSplitInTheBudget(t *testing.T) {
	x := expenseSplitFixture(t)
	norte, sul := x.truck(t, "Truck north", "NOR1T01", true), x.truck(t, "Truck south", "SUL1T02", true)
	works, farm := allocationCentre(t, x.legalFixtureState, "WORKS"), allocationCentre(t, x.legalFixtureState, "FARM")
	company, unit := x.line(t, "ORGANIZATION", "", "100000"), x.line(t, "UNIT", x.unit, "100000")
	recorded, north, south := x.line(t, "ASSET", x.vehicle.AssetID, "5000"), x.line(t, "ASSET", norte, "2500"), x.line(t, "ASSET", sul, "9000")
	centre := x.line(t, "COST_CENTRE", works, "3000")
	want := func(all, vehicle, a, b, c string) map[string]string {
		return map[string]string{company: all, unit: all, recorded: vehicle, north: a, south: b, centre: c}
	}
	id := x.approved(t, "5000")
	x.consumes(t, "approved", want("5000", "5000", "0", "0", "0"))
	x.save(t, x.finance, id, splitBody(t, 0, "ASSET", norte, "2501", sul, "2499"), 409, "BUDGET_EXCEEDED")
	if versions, parts := x.stored(t, id); versions != 0 || parts != 0 {
		t.Fatal("a split above the budget was kept", versions, parts)
	}
	refused := splitBody(t, 0, "ASSET", norte, "2501", sul, "2499")
	x.save(t, x.finance, id, refused, 409, "BUDGET_EXCEEDED")
	refused["parts"] = parted(norte, "2500", sul, "2500")
	x.save(t, x.finance, id, refused, 200, "") // The refusal left no operation behind.
	x.consumes(t, "between vehicles", want("5000", "0", "2500", "2500", "0"))

	// The recorded vehicle is free again, so another cost takes its place.
	next := x.approved(t, "4999")
	x.consumes(t, "next cost", want("9999", "4999", "2500", "2500", "0"))
	// Giving the first one back would pass the line of the recorded vehicle.
	x.save(t, x.finance, id, splitBody(t, 1, "NONE"), 409, "BUDGET_EXCEEDED")
	// Between cost centres the vehicle gets it back as well.
	x.save(t, x.finance, id, splitBody(t, 1, "COST_CENTRE", works, "1000", farm, "4000"), 409, "BUDGET_EXCEEDED")
	x.save(t, x.finance, next, splitBody(t, 0, "ASSET", sul, "4998", x.vehicle.AssetID, "1"), 200, "")
	x.save(t, x.finance, id, splitBody(t, 1, "COST_CENTRE", works, "1000", farm, "4000"), 409, "BUDGET_EXCEEDED")
	x.save(t, x.finance, next, splitBody(t, 1, "COST_CENTRE", works, "3001", farm, "1998"), 409, "BUDGET_EXCEEDED")
	x.consumes(t, "refused changes", want("9999", "1", "2500", "7498", "0"))

	// A line above its limit for another reason only refuses what adds to it.
	tight := x.line(t, "ASSET", sul, "10")
	x.save(t, x.finance, next, splitBody(t, 1, "ASSET", sul, "4000", x.vehicle.AssetID, "999"), 200, "")
	x.save(t, x.finance, next, splitBody(t, 2, "ASSET", sul, "4001", x.vehicle.AssetID, "998"), 409, "BUDGET_EXCEEDED")
	all := want("9999", "999", "2500", "6500", "0")
	all[tight] = "6500"
	x.consumes(t, "smaller part", all)
	x.save(t, x.finance, id, splitBody(t, 1, "NONE"), 409, "BUDGET_EXCEEDED")
	x.save(t, x.finance, next, splitBody(t, 2, "ASSET", norte, "0", sul, "4999"), 422, "VALIDATION_FAILED")
	// The approval guard reads the parts too: 4001 are left on the vehicle.
	late := x.underReview(t, x.finance, "4002", "4002")
	x.call(t, x.finance, "/expenses/"+late+"/review/decide", x.decision(t, "APPROVE", 2), 409, "BUDGET_EXCEEDED", "")
	x.call(t, x.finance, "/expenses/"+late+"/review/decide", x.partial(t, 2, "4001"), 200, "", "")
}

// B-BR-EMP-807: two people at once. One split stays, complete, and a budget
// line never takes two costs that fit only one at a time.
func TestConcurrentExpenseSplits(t *testing.T) {
	x := expenseSplitFixture(t)
	norte, sul := x.truck(t, "Truck north", "NOR1T01", true), x.truck(t, "Truck south", "SUL1T02", true)
	type attempt struct {
		who  matrixPerson
		id   string
		body map[string]any
	}
	together := func(attempts ...attempt) []int {
		t.Helper()
		statuses := make([]int, len(attempts))
		start := make(chan struct{})
		var wait sync.WaitGroup
		for i, a := range attempts {
			wait.Go(func() {
				<-start
				statuses[i] = levelsPost(x.router, a.who, x.base+"/expenses/"+a.id+"/split/save", a.body)
			})
		}
		close(start)
		wait.Wait()
		return statuses
	}
	id := x.approved(t, "3000")
	for version := range 4 {
		got := together(attempt{x.finance, id, splitBody(t, version, "ASSET", norte, "2000", sul, "1000")}, attempt{x.owner, id, splitBody(t, version, "ASSET", norte, "500", sul, "2500")})
		if got[0]+got[1] != 200+409 {
			t.Fatal("two splits at once", got)
		}
		want := []string{"Truck north 2000", "Truck south 1000"}
		if got[1] == 200 {
			want = []string{"Truck north 500", "Truck south 2500"}
		}
		if got := inEffect(x.read(t, x.owner, id)); !slices.Equal(got, want) {
			t.Fatal("the split that stayed", got, want)
		}
	}
	twice := splitBody(t, 4, "ASSET", norte, "1", sul, "2999")
	if got := together(attempt{x.finance, id, twice}, attempt{x.finance, id, twice}); got[0] != 200 || got[1] != 200 {
		t.Fatal("a repeated delivery", got)
	}
	if versions, parts := x.stored(t, id); versions != 5 || parts != 10 {
		t.Fatal("stored versions", versions, parts)
	}
	// 1 is used; each of the two new parts fits alone.
	north := x.line(t, "ASSET", norte, "2001")
	one, two := x.approved(t, "2100"), x.approved(t, "2200")
	got := together(attempt{x.finance, one, splitBody(t, 0, "ASSET", norte, "2000", sul, "100")}, attempt{x.owner, two, splitBody(t, 0, "ASSET", norte, "1999", sul, "201")})
	if got[0]+got[1] != 200+409 {
		t.Fatal("the last amount of a line", got)
	}
	if used := x.consumed(t)[north]; used != "2001" && used != "2000" {
		t.Fatal("the line passed its limit", used)
	}
}

// B-BR-EMP-802 and 803: the indicators by vehicle use the parts at the instant
// that they describe, the ones of the company count the cost once, and a part
// of an approval that is gone never counts.
func TestExpenseSplitInTheIndicators(t *testing.T) {
	x := expenseSplitFixture(t)
	norte, sul := x.truck(t, "Truck north", "NOR1T01", true), x.truck(t, "Truck south", "SUL1T02", true)
	works, farm := allocationCentre(t, x.legalFixtureState, "WORKS"), allocationCentre(t, x.legalFixtureState, "FARM")
	figure := func(query map[string]any) string {
		t.Helper()
		query["include_pending"] = false
		for _, entry := range x.call(t, x.owner, "/intelligence/kpis/overview", query, 200, "", "")["overview"].(map[string]any)["values"].([]any) {
			if item := entry.(map[string]any); item["indicator_id"] == "IND-008" {
				return fmt.Sprint(item["display_value"], " in ", item["approved_count"])
			}
		}
		t.Fatal("no operating cost")
		return ""
	}
	asset := func(id string) string { return figure(map[string]any{"dimension": "ASSET", "dimension_id": id}) }
	expect := func(when, all, recorded, north, south string) {
		t.Helper()
		if got := []string{figure(map[string]any{"dimension": "ORG"}), figure(map[string]any{"dimension": "UNIT", "dimension_id": x.unit}), asset(x.vehicle.AssetID), asset(norte), asset(sul)}; !slices.Equal(got, []string{all, all, recorded, north, south}) {
			t.Fatal(when, got)
		}
	}
	id := x.approved(t, "5001")
	other := x.approved(t, "710")
	expect("whole", "5711 in 2", "5711 in 2", "0 in 0", "0 in 0")
	x.save(t, x.finance, id, splitBody(t, 0, "ASSET", norte, "2501", sul, "2500"), 200, "")
	expect("divided", "5711 in 2", "710 in 1", "2501 in 1", "2500 in 1")
	// A figure of an earlier instant does not know the split.
	var before, after time.Time
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT recorded_at-interval '1 microsecond',recorded_at FROM org_expense_splits WHERE expense_id=$1`, id).Scan(&before, &after); err != nil {
		t.Fatal(err)
	}
	for cutoff, want := range map[time.Time]int{before: 0, after: 2} {
		if err := database.WithOrgTx(t.Context(), x.f.Runtime, x.scope, func(tx pgx.Tx) error {
			parts, err := intelligence.New(tx).CostParts(t.Context(), intelligence.CostPartsParams{OrgID: x.scope.OrgID().String(), Cutoff: pgtype.Timestamptz{Time: cutoff, Valid: true}})
			if len(parts) != want {
				t.Error("parts at the cutoff", len(parts), want)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	x.save(t, x.finance, other, splitBody(t, 0, "COST_CENTRE", works, "700", farm, "10"), 200, "")
	expect("the other one between cost centres", "5711 in 2", "710 in 1", "2501 in 1", "2500 in 1")
	north, vehicle := x.line(t, "ASSET", norte, "9000"), x.line(t, "ASSET", x.vehicle.AssetID, "9000")
	x.consumes(t, "divided", map[string]string{north: "2501", vehicle: "710"})

	// No way of the product opens an approved expense again. Were a later entry
	// to appear, the parts of the earlier approval would not count.
	if _, err := x.f.Admin.Exec(t.Context(), `BEGIN;SET LOCAL session_replication_role=replica;
 INSERT INTO org_expense_review_entries(org_id,expense_id,operation_id,sequence,revision,kind,state,reason,actor_membership_id,category,payer,paid_centavos,company_centavos,recorded_at)
 SELECT org_id,expense_id,gen_random_uuid(),4,revision,'APPROVE','APPROVED','Synthetic later version',actor_membership_id,category,payer,paid_centavos,4000,clock_timestamp() FROM org_expense_review_entries WHERE expense_id='`+id+`' AND sequence=3;COMMIT`); err != nil {
		t.Fatal(err)
	}
	expect("a later approval", "4710 in 2", "4710 in 2", "0 in 0", "0 in 0")
	x.consumes(t, "a later approval", map[string]string{north: "0", vehicle: "4710"})
}

const (
	rawSplit = `INSERT INTO org_expense_splits(org_id,expense_id,operation_id,version,review_sequence,dimension,company_centavos,reason,actor_membership_id) VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,$6,$7,'Synthetic split',$8::uuid)`
	rawPart  = `INSERT INTO org_expense_split_parts(org_id,expense_id,version,line,asset_id,cost_centre_id,company_centavos) VALUES($1::uuid,$2::uuid,$3,$4,$5::uuid,$6::uuid,$7)`
)

// divided writes one split below every rule of the application.
func (x expenseState) divided(t *testing.T, account, member, id string, version, sequence int, dimension string, total int64, parts func(ctx context.Context, tx pgx.Tx) error) error {
	t.Helper()
	catalog, err := audit.NewCatalog(expensepg.SplitAuditDefinitions())
	if err != nil {
		t.Fatal(err)
	}
	operation := onboardingID(t)
	event := audit.Event{OperationID: operation, ActorID: account, Action: "expense.split.changed", TargetType: "expense.split", TargetID: id, RequestHash: strings.Repeat("b", 64)}
	return database.WithOrgTx(t.Context(), x.f.Runtime, x.scope, func(tx pgx.Tx) error {
		_, err := auditpg.NewStore(x.f.Runtime, catalog).RecordChangeTx(t.Context(), tx, x.scope, event, func(ctx context.Context, tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, rawSplit, x.scope.OrgID().String(), id, operation, version, sequence, dimension, total, member); err != nil {
				return err
			}
			return parts(ctx, tx)
		})
		return err
	})
}

// The database refuses by itself each split that the rules refuse.
func TestTheDatabaseHoldsTheSplit(t *testing.T) {
	x := expenseSplitFixture(t)
	org := x.scope.OrgID().String()
	norte, sul, draft := x.truck(t, "Truck north", "NOR1T01", true), x.truck(t, "Truck south", "SUL1T02", true), x.truck(t, "Truck draft", "DRF1T03", false)
	works := allocationCentre(t, x.legalFixtureState, "WORKS")
	id, open := x.approved(t, "3000"), x.underReview(t, x.finance, "3100", "3100")
	type part struct {
		asset, centre any
		amount        int64
	}
	parts := func(version int, all ...part) func(context.Context, pgx.Tx) error {
		return func(ctx context.Context, tx pgx.Tx) error {
			for i, p := range all {
				if _, err := tx.Exec(ctx, rawPart, org, id, version, i+1, p.asset, p.centre, p.amount); err != nil {
					return err
				}
			}
			return nil
		}
	}
	both := parts(1, part{norte, nil, 1000}, part{sul, nil, 2000})
	refused := func(name string, err error, code, constraint string) {
		t.Helper()
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || pe.Code != code || constraint != "" && pe.ConstraintName != constraint {
			t.Fatalf("%s: got %v, want %s %s", name, err, code, constraint)
		}
	}
	p, author := x.finance, x.syncFixtureState.person
	refused("under review", x.divided(t, p.account, p.member, open, 1, 2, "ASSET", 3100, both), "23514", "")
	refused("another sequence", x.divided(t, p.account, p.member, id, 1, 2, "ASSET", 3000, both), "23514", "")
	refused("another amount", x.divided(t, p.account, p.member, id, 1, 3, "ASSET", 2999, both), "23514", "")
	refused("a gap", x.divided(t, p.account, p.member, id, 2, 3, "ASSET", 3000, both), "23514", "")
	refused("nothing to end", x.divided(t, p.account, p.member, id, 1, 3, "NONE", 3000, parts(1)), "23514", "")
	refused("the author", x.divided(t, author.auth.Account.ID, author.member, id, 1, 3, "ASSET", 3000, both), "23514", "")
	refused("another actor", x.divided(t, x.owner.account, p.member, id, 1, 3, "ASSET", 3000, both), "23514", "")
	refused("no part", x.divided(t, p.account, p.member, id, 1, 3, "ASSET", 3000, parts(1)), "23514", "org_expense_split_total")
	refused("one part", x.divided(t, p.account, p.member, id, 1, 3, "ASSET", 3000, parts(1, part{norte, nil, 3000})), "23514", "org_expense_split_total")
	refused("one centavo less", x.divided(t, p.account, p.member, id, 1, 3, "ASSET", 3000, parts(1, part{norte, nil, 1000}, part{sul, nil, 1999})), "23514", "org_expense_split_total")
	refused("one centavo more", x.divided(t, p.account, p.member, id, 1, 3, "ASSET", 3000, parts(1, part{norte, nil, 1000}, part{sul, nil, 2001})), "23514", "")
	refused("repeated place", x.divided(t, p.account, p.member, id, 1, 3, "ASSET", 3000, parts(1, part{norte, nil, 1000}, part{norte, nil, 2000})), "23505", "")
	refused("another dimension", x.divided(t, p.account, p.member, id, 1, 3, "ASSET", 3000, parts(1, part{norte, nil, 1000}, part{nil, works, 2000})), "23514", "")
	refused("both places", x.divided(t, p.account, p.member, id, 1, 3, "ASSET", 3000, parts(1, part{norte, works, 1000}, part{sul, nil, 2000})), "23514", "")
	refused("draft", x.divided(t, p.account, p.member, id, 1, 3, "ASSET", 3000, parts(1, part{norte, nil, 1000}, part{draft, nil, 2000})), "23503", "")
	x.line(t, "ASSET", norte, "999")
	refused("budget", x.divided(t, p.account, p.member, id, 1, 3, "ASSET", 3000, both), "23514", "org_budget_limit")
	if err := x.divided(t, p.account, p.member, id, 1, 3, "ASSET", 3000, parts(1, part{norte, nil, 999}, part{sul, nil, 2001})); err != nil {
		t.Fatal("a valid split", err)
	}
	// Nothing enters a version that is complete, and nothing changes.
	if code := sqlState(t, x.legalFixtureState, x.scope, rawPart, org, id, 1, 3, x.vehicle.AssetID, nil, 1); code != "23514" {
		t.Fatal("a part entered a closed split", code)
	}
	for _, statement := range []string{`UPDATE org_expense_splits SET company_centavos=1`, `DELETE FROM org_expense_splits`, `UPDATE org_expense_split_parts SET company_centavos=1`, `DELETE FROM org_expense_split_parts`} {
		if code := sqlState(t, x.legalFixtureState, x.scope, statement); code != "42501" {
			t.Fatal("the runtime changes the history", statement, code)
		}
		if _, err := x.f.Admin.Exec(t.Context(), statement); err == nil || !strings.Contains(err.Error(), "55000") {
			t.Fatal("the history accepts", statement, err)
		}
	}
	var forced int
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM pg_class WHERE relname IN('org_expense_splits','org_expense_split_parts') AND relrowsecurity AND relforcerowsecurity`).Scan(&forced); err != nil || forced != 2 {
		t.Fatal("row security", forced, err)
	}
	other := legalFixtureFor(t, x.f, x.onboarding, x.actor, x.flags)
	var seen int
	if err := database.WithOrgTx(t.Context(), x.f.Runtime, other.scope, func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM org_expense_splits)+(SELECT count(*) FROM org_expense_split_parts)`).Scan(&seen)
	}); err != nil || seen != 0 {
		t.Fatal("another company reads the split", seen, err)
	}
}

// A failed upgrade leaves the previous view and functions, the budget reads the
// same before and after it, and the previous image accepts the new head.
func TestExpenseSplitUpgradeKeepsTheBudget(t *testing.T) {
	const migration = "000354_organization_expense_splits.sql"
	previous := migrationsBefore(t, migration)
	f := orgtest.NewWithMigrations(t, previous)
	ctx := t.Context()
	_, _, onboarding, actor, flags := onboardingOnFixture(t, f)
	x := expenseFixtureFrom(t, fuelingFixtureOn(t, selfIntakeFixtureOn(t, syncFixtureOn(t, devicesFixtureOn(t, legalFixtureFor(t, f, onboarding, actor, flags)))), nil))
	role, org := pgx.Identifier{f.RuntimeRole}.Sanitize(), x.scope.OrgID().String()
	if _, err := f.Admin.Exec(ctx, "GRANT SELECT,INSERT ON org_expense_review_entries,org_approval_steps,org_approval_policies,org_audit_events TO "+role+
		";GRANT SELECT,INSERT,UPDATE ON org_budget_lines TO "+role+";GRANT SELECT ON org_finance_periods,org_budget_facts,org_budget_exceptions,org_settings_heads,org_settings_versions,org_delegations TO "+role+
		";GRANT EXECUTE ON FUNCTION org_approval_levels(uuid,bigint),org_approval_giver(uuid,uuid),org_approval_people(uuid,text,uuid,bigint) TO "+role); err != nil {
		t.Fatal(err)
	}
	entry := func(id, kind, state string, sequence int) {
		t.Helper()
		if err := x.recorded(t, x.actor.AccountID, "expense.review", id, kind, rawEntry, sequence, kind, state, "", x.legalFixtureState.member, 2000); err != nil {
			t.Fatal(kind, err)
		}
	}
	closed, open := x.submitted(t, "2500", "2000"), x.submitted(t, "2500", "2000")
	entry(closed, "OPEN", "IN_REVIEW", 2)
	entry(closed, "APPROVE", "APPROVED", 3)
	entry(open, "OPEN", "IN_REVIEW", 2)
	if _, err := f.Admin.Exec(ctx, `BEGIN;SET LOCAL session_replication_role=replica;
 INSERT INTO org_budget_lines(org_id,id,actor_membership_id,period_start,period_end,dimension,asset_id,limit_centavos)
 SELECT '`+org+`',gen_random_uuid(),'`+x.legalFixtureState.member+`','2000-01-01','2100-01-01',v.dimension,v.asset,90000 FROM (VALUES('ORGANIZATION',NULL::uuid),('ASSET','`+x.vehicle.AssetID+`')) v(dimension,asset);COMMIT`); err != nil {
		t.Fatal(err)
	}
	facts := func() (v string) {
		t.Helper()
		if err := f.Admin.QueryRow(ctx, `SELECT jsonb_agg(to_jsonb(b) ORDER BY line_id,expense_id)::text FROM org_budget_facts b`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	schema := func() (v string) {
		t.Helper()
		if err := f.Admin.QueryRow(ctx, `SELECT string_agg(md5(pg_get_functiondef(p.oid)),',' ORDER BY p.proname)||md5(pg_get_viewdef('org_budget_facts'::regclass))||COALESCE(to_regclass('org_expense_splits')::text,'') FROM pg_proc p WHERE p.proname IN('org_asset_current_usage','org_cost_centre_current_usage')`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	before, source := facts(), schema()
	if strings.Count(before, `"company_centavos": 2000`) != 4 {
		t.Fatal("budget of the fixture", before)
	}
	dsn := migratorRole(t, f, "_split", `GRANT USAGE,CREATE ON SCHEMA public TO $role;GRANT SELECT,INSERT ON schema_migrations TO $role
 ;GRANT REFERENCES ON org_expenses,org_audit_events,org_memberships,org_cost_centres,org_assets TO $role
 ;GRANT SELECT ON org_budget_lines,org_expenses,org_fuelings,org_expense_review_entries,org_fueling_review_entries TO $role
 ;ALTER VIEW org_budget_facts OWNER TO $role;ALTER FUNCTION org_asset_current_usage(uuid,uuid) OWNER TO $role;ALTER FUNCTION org_cost_centre_current_usage(uuid,uuid) OWNER TO $role`)
	raw, err := fs.ReadFile(migrations.Files, migration)
	if err != nil {
		t.Fatal(err)
	}
	broken := fstest.MapFS{migration: &fstest.MapFile{Data: append(append([]byte{}, raw...), []byte("\nSELECT 1/0;\n")...)}}
	if _, err := migratetest.Apply(ctx, dsn, broken); err == nil || !strings.Contains(err.Error(), "SQLSTATE 22012") {
		t.Fatalf("forced failure did not occur after the migration: %v", err)
	}
	if schema() != source || facts() != before {
		t.Fatal("the failed migration changed the prior image")
	}
	current := fstest.MapFS{migration: &fstest.MapFile{Data: raw}}
	maps.Copy(current, previous)
	if applied, err := migratetest.Apply(ctx, dsn, current); err != nil || len(applied) != 1 || applied[0] != "000354" {
		t.Fatalf("populated recovery failed: %v %v", applied, err)
	}
	if err := migrate.Check(ctx, f.Admin, previous); err != nil {
		t.Fatal("the previous image does not accept the new head", err)
	}
	if schema() == source || facts() != before {
		t.Fatal("the upgrade changed the budget of stored expenses")
	}
	// An expense approved before the upgrade is divided after it, and one that
	// was open is still approved.
	if _, err := f.Admin.Exec(ctx, "GRANT SELECT,INSERT ON org_expense_splits,org_expense_split_parts TO "+role); err != nil {
		t.Fatal(err)
	}
	grantCostCentreTables(t, x.legalFixtureState)
	centres := []string{allocationCentre(t, x.legalFixtureState, "WORKS"), allocationCentre(t, x.legalFixtureState, "FARM")}
	if err := x.divided(t, x.actor.AccountID, x.legalFixtureState.member, closed, 1, 3, "COST_CENTRE", 2000, func(ctx context.Context, tx pgx.Tx) error {
		for i, id := range centres {
			if _, err := tx.Exec(ctx, rawPart, org, closed, 1, i+1, nil, id, 1000); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal("a split after the upgrade", err)
	}
	if facts() != before {
		t.Fatal("a split between cost centres changed a line of a vehicle or of the company")
	}
	entry(open, "APPROVE", "APPROVED", 3)
}
