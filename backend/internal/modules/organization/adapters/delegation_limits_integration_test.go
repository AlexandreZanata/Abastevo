//go:build integration

package adapters_test

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	accesspg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// together sends one command from each person at the same time.
func (x delegationState) together(t *testing.T, path string, who []matrixPerson, bodies []map[string]any) []int {
	t.Helper()
	codes := make([]int, len(bodies))
	var wait sync.WaitGroup
	for i := range bodies {
		wait.Go(func() { codes[i] = heldPost(t.Context(), x.router, who[i], x.base+path, bodies[i]) })
	}
	wait.Wait()
	return codes
}

func (x delegationState) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := x.f.Admin.QueryRow(t.Context(), sql, append([]any{x.org}, args...)...).Scan(&n); err != nil {
		t.Fatal(sql, err)
	}
	return n
}

// B-BR-EMP-722, 727: creations and ends that meet leave one result, and an
// end that returned is true for every request that starts after it.
func TestDelegationConcurrency(t *testing.T) {
	x := delegationHTTP(t)
	t.Run("the same command twice", func(t *testing.T) {
		body := x.command(t, x.ana, x.joao, map[string]any{"scope": "UNIT", "target_id": x.unit})
		codes := x.together(t, "/delegations/create", []matrixPerson{x.ana, x.ana}, []map[string]any{body, body})
		if codes[0] != 201 || codes[1] != 201 || x.count(t, `SELECT count(*) FROM org_delegations WHERE org_id=$1 AND id=$2`, body["operation_id"]) != 1 ||
			x.count(t, `SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND operation_id=$2`, body["operation_id"]) != 1 {
			t.Fatal("replay under concurrency", codes)
		}
		x.end(t, x.ana, body["operation_id"].(string))
	})
	t.Run("two equal delegations", func(t *testing.T) {
		codes := x.together(t, "/delegations/create", []matrixPerson{x.ana, x.ana}, []map[string]any{x.command(t, x.ana, x.joao, nil), x.command(t, x.ana, x.joao, nil)})
		if codes[0]+codes[1] != 201+409 || x.received(t, x.joao) != 1 {
			t.Fatal("two equal delegations", codes)
		}
	})
	t.Run("two ends", func(t *testing.T) {
		to := x.person(t, "", "")
		id := x.give(t, x.ana, to, nil)
		end := func() map[string]any {
			return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}
		}
		codes := x.together(t, "/delegations/"+id+"/revoke", []matrixPerson{x.ana, x.owner}, []map[string]any{end(), end()})
		if codes[0]+codes[1] != 200+409 || x.received(t, to) != 0 {
			t.Fatal("two ends", codes)
		}
	})
	t.Run("a creation meets the end of the role", func(t *testing.T) {
		for range 5 {
			from, to := x.person(t, "FLEET_MANAGER", "ORG"), x.person(t, "", "")
			source, body := x.source(t, from), x.command(t, from, to, nil)
			var wait sync.WaitGroup
			var code int
			wait.Go(func() { code = heldPost(t.Context(), x.router, from, x.base+"/delegations/create", body) })
			x.sql(t, `UPDATE org_role_assignments SET ended_at=clock_timestamp(),revision=revision+1 WHERE org_id=$1 AND id=$2`, x.org, source)
			wait.Wait()
			if code != 201 && code != 403 || x.received(t, to) != 0 {
				t.Fatal("a right without a source", code)
			}
		}
	})
	t.Run("an end during use", func(t *testing.T) {
		to := x.person(t, "", "")
		id := x.give(t, x.ana, to, map[string]any{"role": "FLEET_MANAGER"})
		var wait sync.WaitGroup
		stop := make(chan struct{})
		var lock sync.Mutex
		done, refused := 0, 0
		for range 4 {
			wait.Go(func() {
				for {
					select {
					case <-stop:
						return
					default:
					}
					code := heldPost(t.Context(), x.router, to, x.base+"/fleet/suppliers/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kinds": []string{"PARTS"}, "name": "Synthetic"})
					lock.Lock()
					switch code {
					case 201:
						done++
					case 403:
						refused++
					default:
						t.Errorf("unexpected answer %d", code)
					}
					lock.Unlock()
				}
			})
		}
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			lock.Lock()
			ready := done >= 8
			lock.Unlock()
			if ready {
				break
			}
		}
		x.end(t, x.ana, id)
		if x.reviews(t, to) != 403 {
			t.Error("a request after the end passed")
		}
		time.Sleep(100 * time.Millisecond)
		close(stop)
		wait.Wait()
		created := x.count(t, `SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND delegation_id=$2 AND actor_id=$3`, id, to.account)
		late := x.count(t, `SELECT count(*) FROM org_audit_events a JOIN org_delegations d ON(d.org_id,d.id)=(a.org_id,a.delegation_id) WHERE a.org_id=$1 AND d.id=$2 AND a.recorded_at>d.ended_at`, id)
		if done < 8 || refused == 0 || created != done || late != 0 {
			t.Fatal("use around the end", done, refused, created, late)
		}
	})
}

// B-BR-EMP-720: the limit is the one of the company at the time of creation.
func TestDelegationMaximumFollowsTheSettings(t *testing.T) {
	x := delegationHTTP(t)
	until := func(days int) map[string]any {
		return map[string]any{"valid_to": time.Now().UTC().Add(time.Duration(days)*24*time.Hour - time.Hour).Format(time.RFC3339)}
	}
	long := x.give(t, x.ana, x.joao, until(60))
	values := x.ask(t, x.owner, "/settings/read", map[string]any{}, 200, "", "")
	current := values["values"].(map[string]any)
	current["policies"].(map[string]any)["delegation_maximum_days"] = 5
	x.ask(t, x.owner, "/settings/change", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": values["revision"], "reason": "Synthetic", "values": current}, 200, "", "")
	if got := x.ask(t, x.ana, "/delegations/list", map[string]any{"options": true}, 200, "", "")["options"].(map[string]any)["maximum_days"]; got != float64(5) {
		t.Fatal("options", got)
	}
	to := x.person(t, "", "")
	if status, v := x.send(t, x.ana, x.base+"/delegations/create", x.command(t, x.ana, to, until(6))); status != 422 || !strings.Contains(fmt.Sprint(v), "BEYOND_MAXIMUM") {
		t.Fatal("above the company limit", status, v)
	}
	x.give(t, x.ana, to, until(5))
	if x.state(t, x.ana, long) != "ACTIVE" || x.reviews(t, x.joao) != 200 {
		t.Fatal("a lower limit ended a running delegation")
	}
}

// BR-ORG-001: a person who is in two companies takes nothing across.
func TestDelegationStaysInItsCompany(t *testing.T) {
	x := delegationHTTP(t)
	id := x.give(t, x.ana, x.joao, nil)
	other := x
	other.legalFixtureState = legalFixtureFor(t, x.f, x.onboarding, x.actor, x.flags)
	if _, _, err := x.onboarding.Repository.ActivateOrganization(t.Context(), other.scope, other.actor, other.legalFixtureState.member, onboardingID(t), 1); err != nil {
		t.Fatal(err)
	}
	other.org = other.scope.OrgID().String()
	other.base = "/v1/orgs/" + other.org
	join := func(p matrixPerson, role string) matrixPerson {
		t.Helper()
		p.employee, p.member = teamDriver(t, other.legalFixtureState, p.account)
		if role != "" {
			matrixAssign(t, other.deviceFixtureState, p, role, "ORG", "ACTIVE")
		}
		return p
	}
	ana, joao := join(x.ana, "OWNER"), join(x.joao, "")

	if x.reviews(t, x.joao) != 200 || other.reviews(t, joao) != 403 || other.state(t, ana, id) != "ABSENT" {
		t.Fatal("a delegation reaches another company")
	}
	for name, edit := range map[string]map[string]any{
		"assignment": {"assignment_id": x.source(t, x.ana)}, "member": {"membership_id": x.joao.member}, "place": {"scope": "UNIT", "target_id": x.unit}, "company": {"target_id": x.org},
	} {
		t.Run(name+" of another company", func(t *testing.T) {
			status, v := other.send(t, ana, other.base+"/delegations/create", other.command(t, ana, joao, edit))
			if want := map[string]int{"assignment": 403, "member": 404, "place": 404, "company": 422}[name]; status != want {
				t.Fatal("answer", status, v)
			}
		})
	}
	other.ask(t, ana, "/delegations/"+id+"/revoke", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 404, "NOT_FOUND", "")
	x.ask(t, x.person(t, "OWNER", "ORG"), "/delegations/"+other.give(t, ana, joao, nil)+"/revoke", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 404, "NOT_FOUND", "")
	other.ask(t, x.owner, "/delegations/list", map[string]any{}, 404, "NOT_FOUND", "")

	// Row security: without the company in the transaction there is nothing,
	// and with it only its own rows; no row can be written for another.
	visible := func(org string) (n int) {
		t.Helper()
		if err := pgx.BeginFunc(t.Context(), x.f.Runtime, func(tx pgx.Tx) error {
			if org != "" {
				if _, err := tx.Exec(t.Context(), `SELECT set_config('anpfuel.org_id',$1,true)`, org); err != nil {
					return err
				}
			}
			return tx.QueryRow(t.Context(), `SELECT count(*) FROM org_delegations`).Scan(&n)
		}); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if visible("") != 0 || visible(x.org) != 1 || visible(other.org) != 1 {
		t.Fatal("row security", visible(""), visible(x.org), visible(other.org))
	}
	err := pgx.BeginFunc(t.Context(), x.f.Runtime, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SELECT set_config('anpfuel.org_id',$1,true)`, other.org); err != nil {
			return err
		}
		tag, err := tx.Exec(t.Context(), `UPDATE org_delegations SET ended_at=clock_timestamp(),revision=2 WHERE org_id=$1`, x.org)
		if err == nil && tag.RowsAffected() != 0 {
			t.Error("another company's delegation was changed")
		}
		return err
	})
	if err != nil || x.reviews(t, x.joao) != 200 {
		t.Fatal("cross-company write", err)
	}
}

// Second wall: the runtime role cannot write what the application refuses.
func TestDelegationDatabaseGuard(t *testing.T) {
	x := delegationHTTP(t)
	id := x.give(t, x.ana, x.joao, map[string]any{"scope": "UNIT", "target_id": x.unit})
	run := func(sql string, args ...any) string {
		t.Helper()
		err := pgx.BeginFunc(t.Context(), x.f.Runtime, func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), `SELECT set_config('anpfuel.org_id',$1,true)`, x.org); err != nil {
				return err
			}
			_, err := tx.Exec(t.Context(), sql, args...)
			return err
		})
		if err == nil {
			return ""
		}
		var pe *pgconn.PgError
		if !errors.As(err, &pe) {
			t.Fatal(err)
		}
		return pe.Code
	}
	source, driver := x.source(t, x.ana), x.source(t, x.joao)
	insert := func(edit func(v map[string]any)) string {
		t.Helper()
		operation := onboardingID(t)
		if code := run(`INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,reason_code,request_hash) VALUES($1,$2,$3,'auth.delegation.created','delegation',$2,'',repeat('a',64))`, x.org, operation, x.ana.account); code != "" {
			t.Fatal("audit fixture", code)
		}
		v := map[string]any{"source": source, "from": x.ana.member, "to": x.joao.member, "role": "SUPERVISOR", "scope": "ORG", "target": x.org, "start": "0 seconds", "end": "2 days"}
		edit(v)
		return run(`INSERT INTO org_delegations(org_id,id,source_assignment_id,delegator_membership_id,delegate_membership_id,role,scope_type,scope_target,valid_from,valid_to,reason,request_hash)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,clock_timestamp()+$9::text::interval,clock_timestamp()+$10::text::interval,'Synthetic',repeat('a',64))`, x.org, operation, v["source"], v["from"], v["to"], v["role"], v["scope"], v["target"], v["start"], v["end"])
	}
	for name, tc := range map[string]struct {
		code string
		edit func(map[string]any)
	}{
		"owner":                {"23514", func(v map[string]any) { v["role"] = "OWNER" }},
		"driver":               {"23514", func(v map[string]any) { v["role"] = "DRIVER" }},
		"more than the source": {"23514", func(v map[string]any) { v["role"] = "FINANCE" }},
		"own records":          {"23514", func(v map[string]any) { v["scope"], v["target"] = "SELF", x.joao.member }},
		"a chain":              {"23514", func(v map[string]any) { v["source"], v["from"], v["to"] = id, x.joao.member, x.ana.member }},
		"somebody's source":    {"23514", func(v map[string]any) { v["from"] = x.owner.member }},
		"a driver's source":    {"23514", func(v map[string]any) { v["source"], v["from"], v["to"] = driver, x.joao.member, x.ana.member }},
		"oneself":              {"23514", func(v map[string]any) { v["to"] = x.ana.member }},
		"a year":               {"23514", func(v map[string]any) { v["end"] = "181 days" }},
		"yesterday":            {"23514", func(v map[string]any) { v["start"] = "-1 day" }},
		"end before start":     {"23514", func(v map[string]any) { v["start"] = "3 days" }},
		"unknown place":        {"23503", func(v map[string]any) { v["scope"], v["target"] = "TEAM", onboardingID(t) }},
		"the same again":       {"23505", func(v map[string]any) { v["scope"], v["target"] = "UNIT", x.unit }},
	} {
		t.Run(name, func(t *testing.T) {
			if got := insert(tc.edit); got != tc.code {
				t.Fatal("guard", got)
			}
		})
	}
	if got := insert(func(map[string]any) {}); got != "" {
		t.Fatal("a valid row was refused", got)
	}
	for name, sql := range map[string]string{
		"longer":     `UPDATE org_delegations SET valid_to=valid_to+interval '1 day',revision=2 WHERE org_id=$1 AND id=$2`,
		"wider":      `UPDATE org_delegations SET scope_type='ORG',scope_target=org_id,revision=2 WHERE org_id=$1 AND id=$2`,
		"unattended": `UPDATE org_delegations SET ended_at=clock_timestamp(),revision=2 WHERE org_id=$1 AND id=$2`,
		"deleted":    `DELETE FROM org_delegations WHERE org_id=$1 AND id=$2`,
	} {
		t.Run(name, func(t *testing.T) {
			if got := run(sql, x.org, id); got == "" {
				t.Fatal("history was rewritten")
			}
		})
	}
	x.end(t, x.ana, id)
	if got := run(`UPDATE org_delegations SET ended_at=NULL,ended_by=NULL,end_operation_id=NULL,revision=1 WHERE org_id=$1 AND id=$2`, x.org, id); got == "" {
		t.Fatal("an ended delegation came back")
	}
}

// BR-PRIV-014: deleting an account ends what it gave and received at once
// and leaves the row, which names nobody, as history.
func TestDelegationAccountErasure(t *testing.T) {
	x := delegationHTTP(t)
	giver, receiver, to := x.person(t, "FLEET_MANAGER", "ORG"), x.person(t, "", ""), x.person(t, "", "")
	given, received := x.give(t, giver, to, nil), x.give(t, x.ana, receiver, nil)
	if x.reviews(t, to) != 200 || x.reviews(t, receiver) != 200 {
		t.Fatal("no effect")
	}
	for _, account := range []string{giver.account, receiver.account} {
		if err := invitationDeleteAccount(t, x.f, account); err != nil {
			t.Fatal("account deletion", err)
		}
	}
	if x.reviews(t, to) != 403 || x.received(t, to) != 0 || x.state(t, x.owner, given) != "INEFFECTIVE" || x.state(t, x.owner, received) != "INEFFECTIVE" {
		t.Fatal("a delegation outlived the account")
	}
	if n := x.count(t, `SELECT count(*) FROM org_delegations d WHERE org_id=$1 AND(to_jsonb(d)::text LIKE '%'||$2::text||'%' OR to_jsonb(d)::text LIKE '%'||$3::text||'%')`, giver.account, receiver.account); n != 0 {
		t.Fatal("a delegation keeps an account identity", n)
	}
	x.end(t, x.owner, given)
}

const delegationMigration = "000346_organization_delegations.sql"

// Populated previous head → 346: a failed attempt changes nothing, the next
// one recovers, no stored role is rewritten, the previous image stays
// compatible and a member who already had a role has the same authority.
func TestDelegationPopulatedUpgradeIsAdditiveAndRecoverable(t *testing.T) {
	version := strings.SplitN(delegationMigration, "_", 2)[0]
	previous, current := fstest.MapFS{}, fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() || entry.Name() != "schema_min_supported" && (entry.Name() > delegationMigration || !strings.HasSuffix(entry.Name(), ".sql")) {
			continue
		}
		raw, err := fs.ReadFile(migrations.Files, entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		current[entry.Name()] = &fstest.MapFile{Data: raw}
		if entry.Name() != delegationMigration {
			previous[entry.Name()] = &fstest.MapFile{Data: raw}
		}
	}
	f := orgtest.NewWithMigrations(t, previous)
	_, _, onboarding, actor, flags := onboardingOnFixture(t, f)
	fx := legalFixtureFor(t, f, onboarding, actor, flags)
	if _, _, err := fx.onboarding.Repository.ActivateOrganization(t.Context(), fx.scope, fx.actor, fx.member, onboardingID(t), 1); err != nil {
		t.Fatal(err)
	}
	snapshot := func() string {
		t.Helper()
		var value string
		if err := f.Admin.QueryRow(t.Context(), `SELECT jsonb_build_array(
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_role_assignments x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,id) FROM org_memberships x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id) FROM organizations x),
 (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id,operation_id) FROM org_audit_events x))::text`).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	before := snapshot()
	broken := fstest.MapFS{}
	for name, file := range current {
		broken[name] = file
	}
	broken[delegationMigration] = &fstest.MapFile{Data: append(append([]byte{}, current[delegationMigration].Data...), []byte("\nSELECT 1/0;\n")...)}
	if _, err := migratetest.Apply(t.Context(), f.AdminDSN, broken); err == nil {
		t.Fatal("broken migration applied")
	}
	var clean bool
	if err := f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.org_delegations') IS NULL AND to_regproc('public.org_delegation_guard') IS NULL AND NOT EXISTS(SELECT 1 FROM schema_migrations WHERE version=$1)`, version).Scan(&clean); err != nil || !clean || snapshot() != before {
		t.Fatal("failed migration left something behind", clean, err)
	}
	if applied, err := migratetest.Apply(t.Context(), f.AdminDSN, current); err != nil || len(applied) != 1 || applied[0] != version {
		t.Fatal("recovery", applied, err)
	}
	if err := migrate.Check(t.Context(), f.Admin, previous); err != nil {
		t.Fatal("previous image", err)
	}
	if snapshot() != before {
		t.Fatal("the migration rewrote stored records")
	}
	var secured bool
	if err := f.Admin.QueryRow(t.Context(), `SELECT relrowsecurity AND relforcerowsecurity AND EXISTS(SELECT 1 FROM pg_policies WHERE tablename='org_delegations' AND policyname='org_delegations_scope')
 AND(SELECT count(*) FROM pg_trigger WHERE tgrelid=c.oid AND NOT tgisinternal)=2 AND NOT has_table_privilege('public',c.oid,'SELECT') FROM pg_class c WHERE c.oid='public.org_delegations'::regclass`).Scan(&secured); err != nil || !secured {
		t.Fatal("row security", secured, err)
	}
	if _, err := f.Admin.Exec(t.Context(), "GRANT SELECT ON org_delegations TO "+pgx.Identifier{f.RuntimeRole}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	assignments, err := accesspg.NewStore(f.Runtime).Candidates(t.Context(), fx.scope, fx.member)
	if err != nil || len(assignments) != 1 || assignments[0].Delegated() {
		t.Fatal("the authority of an existing member changed", len(assignments), err)
	}
}

// B-BR-EMP-726: opening a location or a document through a delegation names
// it; the same opening by the person who holds the role names none.
func TestDelegationIsNamedByPrivateReads(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	track := trackingFixture(t)
	fx := track.deviceFixtureState
	track.recordedTrack(t)
	trackReadGrants(t, track)
	router, _ := auditorRouter(t, fx)
	x := delegationState{org: track.scope.OrgID().String()}
	x.syncFixtureState.deviceFixtureState, x.router, x.base = fx, router, "/v1/orgs/"+x.org
	x.owner = x.person(t, "OWNER", "ORG")
	x.ana, x.joao = x.person(t, "FLEET_MANAGER", "ORG"), x.person(t, "", "")
	document, _ := auditorStoredDocument(t, fx, router, x.owner)
	id := x.give(t, x.ana, x.joao, map[string]any{"role": "FLEET_MANAGER"})
	for _, who := range []matrixPerson{x.joao, x.ana} {
		x.ask(t, who, "/trips/"+track.trip+"/location/live/read", map[string]any{}, 200, "", "")
		x.ask(t, who, "/trips/"+track.trip+"/track/replay", map[string]any{}, 200, "", "")
		grant := x.ask(t, who, "/documents/"+document+"/content/access", map[string]any{}, 200, "", "")["capability"]
		x.ask(t, who, "/documents/"+document+"/content/read", map[string]any{"capability": grant}, 200, "", "")
	}
	const events = `SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND actor_id=$2 AND action LIKE '%accessed' AND delegation_id IS NOT DISTINCT FROM NULLIF($3::text,'')::uuid`
	named, silent := x.count(t, events, x.joao.account, id), x.count(t, events, x.joao.account, "")
	own, wrong := x.count(t, events, x.ana.account, ""), x.count(t, events, x.ana.account, id)
	if named < 3 || silent != 0 || own != named || wrong != 0 {
		t.Fatal("private reads", named, silent, own, wrong)
	}
}
