//go:build integration

package adapters_test

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
)

// queryCounter counts the statements of one pool.
type queryCounter struct{ count atomic.Int64 }

func (c *queryCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	c.count.Add(1)
	return ctx
}
func (c *queryCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (c *queryCounter) pool(t *testing.T, config *pgxpool.Config) *pgxpool.Pool {
	t.Helper()
	config.ConnConfig.Tracer = c
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// B-BR-EMP-868/869, BUC-EMP-430, EDR-456: the trail names who acted, through
// the composed company HTTP entry and the role the production grants provision.
func TestAuditTrailNamesWhoActedActualCompanyHTTP(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	fx := devicesFixture(t)
	accounts := *fx.accounts
	accounts.Store = accountpg.NewPGStore(fx.f.Runtime)
	statements := &queryCounter{}
	pool := statements.pool(t, fx.f.Runtime.Config())
	router := chi.NewRouter()
	if err := enterprisesuite.Register(router, enterprisesuite.Options{Enabled: true, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{35}, 32), Pool: pool, Accounts: &accounts}); err != nil {
		t.Fatal(err)
	}
	org := fx.scope.OrgID().String()
	exec := func(on legalFixtureState, query string, args ...any) {
		t.Helper()
		if err := unitSchemaExec(t, on, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	admin := func(query string, args ...any) {
		t.Helper()
		if _, err := fx.f.Admin.Exec(t.Context(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	// Every other column of the register holds a value that must never leave.
	register := func(on legalFixtureState, employee, name string) {
		t.Helper()
		mark := employee[:8]
		exec(on, `INSERT INTO org_employee_profiles(org_id,employee_id,display_name,registration_number,work_email,work_phone,job_title) VALUES($1,$2,$3,$4,$5,'+5566900000000',$6)`,
			on.scope.OrgID().String(), employee, name, "private-registration-"+mark, "private-"+mark+"@example.invalid", "private-title-"+mark)
	}
	person := func(name string) matrixPerson {
		t.Helper()
		p := matrixNewPerson(t, fx, router)
		if name != "" {
			register(fx.legalFixtureState, p.employee, name)
		}
		return p
	}
	owner, manager, auditor := person("Synthetic Owner"), person("Synthetic Manager"), person("Synthetic Auditor")
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	matrixAssign(t, fx, manager, "ADMIN", "ORG", "ACTIVE")
	matrixAssign(t, fx, auditor, "AUDITOR", "ORG", "ACTIVE")

	other := legalFixtureFor(t, fx.f, fx.onboarding, fx.actor, fx.flags)
	if _, _, err := other.onboarding.Repository.ActivateOrganization(t.Context(), other.scope, other.actor, other.member, onboardingID(t), 1); err != nil {
		t.Fatal(err)
	}

	// The same person works in two companies under two registered names.
	maria := person("Maria da Frota")
	mariaElsewhere, _ := teamDriver(t, other, maria.account)
	register(other, mariaElsewhere, "Private name in the other company")
	// Somebody of the other company alone acts on a record of this one.
	outsider := onboardingID(t)
	admin(`INSERT INTO accounts(id,alias,status) VALUES($1,'synthetic-outsider','active')`, outsider)
	outsiderEmployee, _ := teamDriver(t, other, outsider)
	register(other, outsiderEmployee, "Private name of an outsider")
	// Left the company; came back under a corrected record; was a duplicate.
	left := person("Synthetic Former Colleague")
	exec(fx.legalFixtureState, `UPDATE org_memberships SET state='ENDED',revision=revision+1,end_reason='OFFBOARDED' WHERE org_id=$1 AND id=$2`, org, left.member)
	back := person("Synthetic Old Record")
	exec(fx.legalFixtureState, `UPDATE org_memberships SET state='ENDED',revision=revision+1,end_reason='LEFT' WHERE org_id=$1 AND id=$2`, org, back.member)
	returned, _ := teamDriver(t, fx.legalFixtureState, back.account)
	register(fx.legalFixtureState, returned, "Synthetic Returned Colleague")
	duplicate := person("Synthetic Duplicate")
	exec(fx.legalFixtureState, `UPDATE org_memberships SET state='ENDED',revision=revision+1,end_reason='OFFBOARDED' WHERE org_id=$1 AND id=$2`, org, duplicate.member)
	survivor := onboardingID(t)
	exec(fx.legalFixtureState, `INSERT INTO org_employee_identities(org_id,id,state) VALUES($1,$2,'ACTIVE')`, org, survivor)
	register(fx.legalFixtureState, survivor, "Synthetic Surviving Record")
	exec(fx.legalFixtureState, `UPDATE org_employee_identities SET state='TERMINATED',merged_into=$3,revision=revision+1 WHERE org_id=$1 AND id=$2`, org, duplicate.employee, survivor)
	// An admission the company never confirmed, a person without a registered
	// name and one who erased the account.
	refused, refusedEmployee, refusedMember := onboardingID(t), onboardingID(t), onboardingID(t)
	admin(`INSERT INTO accounts(id,alias,status) VALUES($1,'synthetic-refused','active')`, refused)
	exec(fx.legalFixtureState, `INSERT INTO org_employee_identities(org_id,id,state) VALUES($1,$2,'ACTIVE')`, org, refusedEmployee)
	register(fx.legalFixtureState, refusedEmployee, "Private name of the invited person")
	exec(fx.legalFixtureState, `INSERT INTO org_memberships(org_id,id,employee_id,account_id,access_model,state) VALUES($1,$2,$3,$4,'EXISTING_ACCOUNT','INVITED')`, org, refusedMember, refusedEmployee, refused)
	exec(fx.legalFixtureState, `UPDATE org_memberships SET state='ENDED',revision=revision+1,end_reason='ADMISSION_ENDED' WHERE org_id=$1 AND id=$2`, org, refusedMember)
	nameless, erased := person(""), person("Private name of an erased account")

	definitions := []audit.Definition{{Action: "fleet.asset.changed", TargetType: "asset"}, {Action: "org.settings.changed", TargetType: "asset"},
		{Action: "fleet.reservation.missed", TargetType: "asset"}, {Action: "subs.billing.suspended", TargetType: "asset"},
		{Action: "data.watch.disable", TargetType: "asset", Reasons: []string{audit.WatchRetiredReason}}}
	catalog, err := audit.NewCatalog(definitions)
	if err != nil {
		t.Fatal(err)
	}
	trail := auditpg.NewStore(fx.f.Runtime, catalog)
	target := onboardingID(t)
	record := func(on legalFixtureState, actor, action, reason string) string {
		t.Helper()
		id := onboardingID(t)
		if _, err := trail.RecordChange(t.Context(), on.scope, audit.Event{OperationID: id, ActorID: actor, Action: action, TargetType: "asset", TargetID: target,
			ReasonCode: reason, RequestHash: strings.Repeat("ab", 32)}, func(context.Context, pgx.Tx) error { return nil }); err != nil {
			t.Fatal(err)
		}
		return id
	}
	type told struct{ kind, name string }
	want := map[string]told{}
	newest := []string{}
	add := func(actor, action, reason, kind, name string) {
		t.Helper()
		id := record(fx.legalFixtureState, actor, action, reason)
		want[id] = told{kind, name}
		newest = append([]string{id}, newest...)
	}
	add(owner.account, "org.settings.changed", "", "PERSON", "Synthetic Owner")
	add(maria.account, "fleet.asset.changed", "", "PERSON", "Maria da Frota")
	add(left.account, "fleet.asset.changed", "", "PERSON", "Synthetic Former Colleague")
	add(back.account, "fleet.asset.changed", "", "PERSON", "Synthetic Returned Colleague")
	add(duplicate.account, "fleet.asset.changed", "", "PERSON", "Synthetic Surviving Record")
	add(nameless.account, "fleet.asset.changed", "", "PERSON", "")
	add(refused, "fleet.asset.changed", "", "PERSON", "")
	add(outsider, "fleet.asset.changed", "", "PERSON", "")
	add(erased.account, "fleet.asset.changed", "", "PERSON", "Private name of an erased account")
	erasedEntry := newest[0]
	// The account in these entries belongs to somebody who did not do it.
	add(maria.account, "fleet.reservation.missed", "", "AUTOMATIC", "")
	add(maria.account, "data.watch.disable", audit.WatchRetiredReason, "AUTOMATIC", "")
	add(maria.account, "data.watch.disable", "", "PERSON", "Maria da Frota")
	add(owner.account, "subs.billing.suspended", "", "PLATFORM", "")
	foreign := record(other, maria.account, "fleet.asset.changed", "")

	path := "/v1/orgs/" + org + "/audit/events/list"
	page := func(actor matrixPerson, body map[string]any) []map[string]any {
		t.Helper()
		body["target_id"] = target
		raw := matrixCall(t, fx, router, actor, path, body, 200, "", "", nil)["events"].([]any)
		if encoded, err := json.Marshal(raw); err != nil || bytes.Contains(bytes.ToLower(encoded), []byte("private")) || bytes.Contains(encoded, []byte("+5566")) {
			t.Fatal("the trail carries more of the person than the name", err)
		}
		out := make([]map[string]any, len(raw))
		for i, entry := range raw {
			out[i] = entry.(map[string]any)
		}
		return out
	}
	check := func(events []map[string]any) {
		t.Helper()
		ids := []string{}
		for _, event := range events {
			id := event["id"].(string)
			ids = append(ids, id)
			name, present := event["actor_name"].(string)
			if got := (told{event["actor_kind"].(string), name}); got != want[id] || present != (name != "") {
				t.Errorf("%s by %s reads %+v, want %+v", event["action"], event["actor_id"], got, want[id])
			}
		}
		if !slices.Equal(ids, newest) {
			t.Fatal("the entries left their order or repeat", ids, newest)
		}
	}

	// The person erases the account: the name goes from the trail at once, also
	// from old entries, while the company keeps its own register.
	stored := func() string {
		t.Helper()
		var out string
		if err := fx.f.Admin.QueryRow(t.Context(), `SELECT jsonb_agg(to_jsonb(a) ORDER BY a.org_id,a.operation_id)::text FROM org_audit_events a`).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	before := stored()
	raw := matrixCall(t, fx, router, auditor, path, map[string]any{"target_id": target, "actor_id": erased.account}, 200, "", "", nil)["events"].([]any)
	if len(raw) != 1 || raw[0].(map[string]any)["actor_name"] != want[erasedEntry].name {
		t.Fatal("a current colleague has no name", raw)
	}
	admin(`UPDATE accounts SET status='deleted' WHERE id=$1`, erased.account)
	want[erasedEntry] = told{"PERSON", ""}
	var kept int
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_employee_profiles WHERE org_id=$1 AND employee_id=$2`, org, erased.employee).Scan(&kept); err != nil || kept != 1 {
		t.Fatal("the erasure changed the register of the company", kept, err)
	}

	// Whoever may read the trail reads the same page, whole or in parts.
	events := page(auditor, map[string]any{"limit": 100})
	check(events)
	for _, reader := range []matrixPerson{owner, manager} {
		if got := page(reader, map[string]any{"limit": 100}); !reflect.DeepEqual(got, events) {
			t.Fatal("two readers of the trail got different pages")
		}
	}
	if got := page(auditor, map[string]any{"limit": 3}); !reflect.DeepEqual(got, events[:3]) {
		t.Fatal("a shorter page is not the start of the longer one")
	}
	if got := page(auditor, map[string]any{"limit": 100, "actor_id": maria.account}); len(got) != 4 {
		t.Fatal("the filter by account changed", len(got))
	}
	for _, event := range events {
		if event["id"] == foreign {
			t.Fatal("the trail shows an entry of another company")
		}
	}
	// A name is not a filter, and the register stays closed to the auditor.
	matrixCall(t, fx, router, auditor, path, map[string]any{"actor_name": "Maria"}, 400, "MALFORMED", "", nil)
	matrixCall(t, fx, router, auditor, "/v1/orgs/"+org+"/employees/list", map[string]any{}, 403, "FORBIDDEN", "idn.employee.read", nil)

	// One statement per page, whatever its size.
	cost := func(limit int) int64 {
		t.Helper()
		start := statements.count.Load()
		if got := len(page(auditor, map[string]any{"limit": limit})); got != min(limit, len(newest)) {
			t.Fatal("unexpected page", got)
		}
		return statements.count.Load() - start
	}
	if one, all := cost(1), cost(100); one != all {
		t.Fatalf("a page of %d entries takes %d statements and a page of one takes %d", len(newest), all, one)
	}
	if stored() != before {
		t.Fatal("reading names changed the stored trail")
	}
}
