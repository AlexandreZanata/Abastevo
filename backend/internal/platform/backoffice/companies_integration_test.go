//go:build integration

package backoffice

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

const (
	companiesPath = "/v1/admin/organizations"
	companyReason = "Conferido com a empresa por telefone"
)

// newCompanyPanel adds the company commands to the panel, as the server does.
func newCompanyPanel(t *testing.T) *panel {
	t.Helper()
	p := newPanel(t, func(s *Suite) { s.Companies = true })
	if err := enterprisesuite.RegisterAdmin(p.router, enterprisesuite.Options{Enabled: true, Pool: p.suite.Pool}, p.suite.Admin); err != nil {
		t.Fatal(err)
	}
	return p
}

func companyID(n int) string { return fmt.Sprintf("cccccccc-0000-4000-8000-%012d", n) }

type seededCompany struct {
	name, state, reason string
	pilot, approved     bool
	// age is the distance to the newest possible date.
	age time.Duration
}

// seedStored writes rows as they are stored. The guards of the owning
// commands are tested by their module, so this fixture skips them.
func seedStored(t *testing.T, pool *pgxpool.Pool, run func(pgx.Tx) error) {
	t.Helper()
	if err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role=replica`); err != nil {
			return err
		}
		return run(tx)
	}); err != nil {
		t.Fatal(err)
	}
}

func (p *panel) company(n int, c seededCompany) string {
	p.t.Helper()
	id := companyID(n)
	created := time.Date(2026, 12, 1, 12, 0, 0, 123456000, time.UTC).Add(-c.age)
	seedStored(p.t, p.f.Admin, func(tx pgx.Tx) error {
		if _, err := tx.Exec(p.t.Context(), `INSERT INTO organizations(org_id,has_snapshot,display_name,time_zone,kind_tags,state,revision,suspension_reason,created_at,updated_at)
			VALUES($1,TRUE,$2,'America/Cuiaba','{OTHER}',$3,2,$4,$5,$5)`, id, c.name, c.state, c.reason, created); err != nil {
			return err
		}
		_, err := tx.Exec(p.t.Context(), `INSERT INTO org_platform_index(org_id,state,pilot,approved,requested_at) VALUES($1,$2,$3,$4,$5)`, id, c.state, c.pilot, c.approved, created)
		return err
	})
	return id
}

func (p *panel) member(org, state string) {
	p.t.Helper()
	seedStored(p.t, p.f.Admin, func(tx pgx.Tx) error {
		_, err := tx.Exec(p.t.Context(), `INSERT INTO org_memberships(org_id,id,employee_id,account_id,access_model,state,suspension_origin,created_at,started_at)
			VALUES($1,gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),'EXISTING_ACCOUNT',$2,CASE WHEN $2='SUSPENDED' THEN 'MANAGER' ELSE '' END,now(),now())`, org, state)
		return err
	})
}

func (p *panel) asset(org, plate, state string) {
	p.t.Helper()
	seedStored(p.t, p.f.Admin, func(tx pgx.Tx) error {
		_, err := tx.Exec(p.t.Context(), `INSERT INTO org_assets(org_id,id,kind,category_id,name,plate,plate_key,usage_basis,state,revision)
			VALUES($1,gen_random_uuid(),'VEHICLE',gen_random_uuid(),'Caminhão Particular',$2,$2,'DISTANCE',$3,1)`, org, plate, state)
		return err
	})
}

func (p *panel) companies(who person, pairs ...string) ([]map[string]any, string) {
	p.t.Helper()
	out := p.call(who, http.MethodGet, query(companiesPath, pairs...), nil, http.StatusOK)
	items := []map[string]any{}
	for _, item := range out["items"].([]any) {
		items = append(items, item.(map[string]any))
	}
	return items, out["next_cursor"].(string)
}

// B-BR-EMP-686: the answer has these keys and nothing else, whatever the
// company stores.
func TestCompanyListShowsOnlyReviewedFacts(t *testing.T) {
	p := newCompanyPanel(t)
	active := p.company(1, seededCompany{name: "Transportes Açaí", state: "ACTIVE", pilot: true, approved: true})
	waiting := p.company(2, seededCompany{name: "", state: "PENDING_SETUP", pilot: true, age: time.Hour})
	p.company(3, seededCompany{name: "Demonstração", state: "PENDING_SETUP", age: 2 * time.Hour})
	p.company(4, seededCompany{name: "Parada", state: "SUSPENDED", reason: "LEGAL", age: 3 * time.Hour})
	for _, state := range []string{"ACTIVE", "ACTIVE", "SUSPENDED"} {
		p.member(active, state)
	}
	for plate, state := range map[string]string{"ABC1D23": "ACTIVE", "ABC1D24": "ACTIVE", "ABC1D25": "ACTIVE", "ABC1D26": "INACTIVE", "ABC1D27": "DRAFT"} {
		p.asset(active, plate, state)
	}
	p.member(waiting, "ACTIVE")

	w := p.send(p.owner, http.MethodGet, companiesPath, nil)
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("ETag") != "" {
		t.Fatalf("list %d, headers %v", w.Code, w.Header())
	}
	for _, private := range []string{"ABC1D", "Caminhão", "America/Cuiaba", "account", "employee"} {
		if strings.Contains(w.Body.String(), private) {
			t.Fatalf("the list shows %q", private)
		}
	}
	items, next := p.companies(p.owner)
	if next != "" || len(items) != 4 {
		t.Fatalf("%d companies, next %q: the two records without a setup are not companies", len(items), next)
	}
	want := []string{"active_members", "assets_in_use", "awaiting_approval", "created_at", "data_mode", "name", "organization_id", "revision", "state", "suspension_reason"}
	for _, item := range items {
		if got := slices.Sorted(maps.Keys(item)); !slices.Equal(got, want) {
			t.Fatalf("keys %v", got)
		}
	}
	facts := func(item map[string]any) string {
		return fmt.Sprint(item["name"], "|", item["state"], "|", item["suspension_reason"], "|", item["data_mode"], "|", item["awaiting_approval"], "|", item["revision"], "|", item["active_members"], "|", item["assets_in_use"])
	}
	for i, line := range []string{
		"Transportes Açaí|ACTIVE||PILOT|false|2|2|3",
		"|PENDING_SETUP||PILOT|true|2|1|0",
		"Demonstração|PENDING_SETUP||SYNTHETIC|false|2|0|0",
		"Parada|SUSPENDED|LEGAL|SYNTHETIC|false|2|0|0",
	} {
		if got := facts(items[i]); got != line {
			t.Fatalf("company %d = %s, want %s", i, got, line)
		}
	}
	if items[0]["organization_id"] != active || items[0]["created_at"] != "2026-12-01T12:00:00.123456Z" {
		t.Fatalf("reference and date: %v", items[0])
	}
	// B-BR-EMP-689: the scope of the last company left with the transaction,
	// and the login of the server still reads no company without one.
	var scope string
	var visible int
	if err := p.suite.Pool.QueryRow(t.Context(), `SELECT COALESCE(current_setting('anpfuel.org_id',true),''),(SELECT count(*) FROM organizations)`).Scan(&scope, &visible); err != nil || scope != "" || visible != 0 {
		t.Fatalf("scope %q, %d companies visible, err=%v", scope, visible, err)
	}
}

// B-BR-EMP-686: only companies.read opens the list, and it opens no command.
func TestCompanyListAuthorization(t *testing.T) {
	p := newCompanyPanel(t)
	org := p.company(1, seededCompany{name: "Transportes Sul", state: "ACTIVE"})
	command := map[string]any{"schema_version": 1, "revision": 2, "reason_category": "TERMS", "reason": companyReason}
	reader := p.employee("Leitura", "", string(admindomain.CompaniesRead))
	for _, held := range admindomain.Permissions {
		p.exec(`UPDATE backoffice_roles SET permissions=ARRAY[$1::text] WHERE name='Leitura'`, string(held))
		if held == admindomain.CompaniesRead {
			p.call(reader, http.MethodGet, companiesPath, nil, http.StatusOK)
		} else {
			p.refused(reader, http.MethodGet, companiesPath, nil, http.StatusForbidden, "admin.forbidden")
		}
		if held != admindomain.CompaniesManage {
			for _, action := range []string{"suspend", "reactivate", "approve"} {
				p.refused(reader, http.MethodPost, companiesPath+"/"+org+"/"+action, command, http.StatusForbidden, "admin.forbidden")
			}
		}
	}
	p.refused(person{}, http.MethodGet, companiesPath, nil, http.StatusUnauthorized, "admin.denied")
	forged := p.owner
	forged.csrf = "forged"
	p.refused(forged, http.MethodPost, companiesPath+"/"+org+"/suspend", command, http.StatusForbidden, "admin.csrf")
	if got := p.scan(`SELECT state||revision FROM organizations WHERE org_id=$1`, org); got != "ACTIVE2" {
		t.Fatalf("a refused command changed the company: %s", got)
	}
	if got := p.scan(`SELECT count(*)::text FROM admin_audit_events WHERE action LIKE 'admin.organization.%'`); got != "0" {
		t.Fatalf("%s refused commands in the audit", got)
	}
	// ADM-08: outside the network fence nothing exists.
	fenced, suite := *p.suite.Admin, p.suite
	fenced.AllowedCIDRs = []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")}
	suite.Admin, p.router = &fenced, chi.NewRouter()
	suite.RegisterRoutes(p.router)
	if err := enterprisesuite.RegisterAdmin(p.router, enterprisesuite.Options{Enabled: true, Pool: suite.Pool}, &fenced); err != nil {
		t.Fatal(err)
	}
	for method, path := range map[string]string{http.MethodGet: companiesPath, http.MethodPost: companiesPath + "/" + org + "/suspend"} {
		if w := p.send(p.owner, method, path, command); w.Code != http.StatusNotFound {
			t.Fatalf("outside the fence %s %s answered %d", method, path, w.Code)
		}
	}
}

// B-BR-EMP-686, B-BR-EMP-687: every page size walks every company once, also
// when the dates are equal and when a company is created during the walk.
func TestCompanyListPagesWithoutGapsOrRepeats(t *testing.T) {
	p := newCompanyPanel(t)
	states := []string{"ACTIVE", "ACTIVE", "SUSPENDED", "ARCHIVED", "CLOSED"}
	const total = 123
	for n := range total {
		c := seededCompany{name: fmt.Sprintf("Empresa %03d", n), state: states[n%len(states)], age: time.Duration(n/10) * time.Hour}
		if c.state == "SUSPENDED" {
			c.reason = "BILLING"
		}
		p.company(1000+n, c)
	}
	expected := func(state string) []string {
		return strings.Fields(p.scan(`SELECT COALESCE(string_agg(org_id::text,' ' ORDER BY requested_at DESC,org_id DESC),'') FROM org_platform_index WHERE state<>'UNINITIALIZED' AND ($1='' OR state=$1)`, state))
	}
	extra := 5000
	walk := func(limit int, state string, disturb bool) []string {
		t.Helper()
		seen, cursor := []string{}, ""
		for {
			items, next := p.companies(p.owner, "limit", fmt.Sprint(limit), "state", state, "cursor", cursor)
			for _, item := range items {
				if state != "" && item["state"] != state {
					t.Fatalf("%v in the list of %s", item["state"], state)
				}
				seen = append(seen, item["organization_id"].(string))
			}
			if next == "" {
				return seen
			}
			if len(items) != limit {
				t.Fatalf("a page of %d has %d companies and a next one", limit, len(items))
			}
			if disturb {
				extra++
				p.company(extra, seededCompany{name: "Nova", state: "ACTIVE", age: -time.Duration(extra) * time.Minute})
			}
			cursor = next
		}
	}
	for _, limit := range []int{7, 41, 50, 100} {
		if got := walk(limit, "", false); !slices.Equal(got, expected("")) {
			t.Fatalf("pages of %d gave %d companies", limit, len(got))
		}
	}
	for _, state := range companyStates {
		if got := walk(9, state, false); !slices.Equal(got, expected(state)) {
			t.Fatalf("%s gave %d companies", state, len(got))
		}
	}
	before := expected("")
	if got := walk(20, "", true); !slices.Equal(got, before) {
		t.Fatalf("a walk with new companies gave %d of %d", len(got), len(before))
	}
	_, next := p.companies(p.owner, "limit", "5")
	for name, path := range map[string]string{
		"another filter": query(companiesPath, "state", "ACTIVE", "cursor", next),
		"another name":   query(companiesPath, "name", "empresa", "cursor", next),
		"forged cursor":  query(companiesPath, "cursor", next+"A"),
		"unknown state":  query(companiesPath, "state", "UNINITIALIZED"),
		"no limit":       query(companiesPath, "limit", "0"),
		"long name":      query(companiesPath, "name", strings.Repeat("a", 121)),
		"control":        query(companiesPath, "name", "a\x00b"),
	} {
		t.Run(name, func(t *testing.T) {
			p.refused(p.owner, http.MethodGet, path, nil, http.StatusBadRequest, "admin.invalid")
		})
	}
}

// B-BR-EMP-687: a search opens a bounded number of companies and says where
// to continue; the order comes from an index and never from a sort.
func TestCompanySearchIsBounded(t *testing.T) {
	p := newCompanyPanel(t)
	seedStored(t, p.f.Admin, func(tx pgx.Tx) error {
		for _, statement := range []string{
			`INSERT INTO organizations(org_id,has_snapshot,display_name,time_zone,kind_tags,state,revision,suspension_reason,created_at)
			 SELECT ('cccccccc-0000-4000-8000-'||lpad(n::text,12,'0'))::uuid,TRUE,'Frota '||n,'America/Cuiaba','{OTHER}',CASE WHEN n%4=0 THEN 'ARCHIVED' ELSE 'ACTIVE' END,2,'',timestamptz '2026-11-01'+n*interval '1 minute' FROM generate_series(1,5000) n`,
			`INSERT INTO org_platform_index(org_id,state,requested_at) SELECT org_id,state,created_at FROM organizations WHERE has_snapshot`,
			`UPDATE organizations SET display_name='Comércio São João' WHERE org_id='cccccccc-0000-4000-8000-000000004990'`,
			`UPDATE organizations SET display_name='SAO JOAO Transportes' WHERE org_id='cccccccc-0000-4000-8000-000000004750'`,
		} {
			if _, err := tx.Exec(t.Context(), statement); err != nil {
				return err
			}
		}
		return nil
	})
	p.exec(`ANALYZE org_platform_index`)
	recorder := &queryRecorder{}
	config := p.suite.Pool.Config()
	config.ConnConfig.Tracer = recorder
	traced, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer traced.Close()
	suite := p.suite
	suite.Pool = traced
	found, cursor, pages := []string{}, companyPlace{pgtype.Timestamptz{Time: time.Now(), Valid: true}, zeroUUID()}, 0
	for pages < 2 {
		recorder.reset()
		items, next, err := suite.companies(t.Context(), companyFilter{name: foldName(" são  JOÃO "), limit: 20}, cursor)
		if err != nil || next == nil {
			t.Fatalf("page %d: next %v err=%v", pages, next, err)
		}
		if opened := recorder.count("FROM organizations"); opened != companyReach {
			t.Fatalf("one request opened %d companies", opened)
		}
		if sizes := recorder.count("org_memberships"); sizes != len(items) {
			t.Fatalf("%d companies counted for %d shown", sizes, len(items))
		}
		for _, item := range items {
			found = append(found, item.Name)
		}
		cursor, pages = *next, pages+1
	}
	if !slices.Equal(found, []string{"Comércio São João", "SAO JOAO Transportes"}) {
		t.Fatalf("found %v", found)
	}
	recorder.reset()
	if items, _, err := suite.companies(t.Context(), companyFilter{state: "ARCHIVED", limit: 20}, cursor); err != nil || len(items) != 20 || recorder.count("FROM organizations") != 20 {
		t.Fatalf("a plain page opened %d companies, err=%v", recorder.count("FROM organizations"), err)
	}
	stateful := recorder.first("org_platform_index")
	recorder.reset()
	if _, _, err := suite.companies(t.Context(), companyFilter{limit: 20}, cursor); err != nil {
		t.Fatal(err)
	}
	for index, asked := range map[string]pgx.TraceQueryStartData{"org_platform_by_state_idx": stateful, "org_platform_by_date_idx": recorder.first("org_platform_index")} {
		var raw []byte
		if err := p.f.Admin.QueryRow(t.Context(), "EXPLAIN (FORMAT JSON) "+asked.SQL, asked.Args...).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		plan := string(raw)
		if !strings.Contains(plan, index) || !strings.Contains(plan, `"Limit"`) || strings.Contains(plan, `"Sort"`) || strings.Contains(plan, `"Seq Scan"`) {
			t.Fatalf("%s is not used: %s", index, plan)
		}
	}
}

// B-BR-EMP-688, BUC-EMP-369: from the list to the command and back.
func TestCompanySuspensionFromTheList(t *testing.T) {
	p := newCompanyPanel(t)
	org := p.company(1, seededCompany{name: "Transportes Sul", state: "ACTIVE", pilot: true, approved: true})
	other := p.company(2, seededCompany{name: "Transportes Norte", state: "ACTIVE", age: time.Hour})
	carla := p.employee("Empresas", "", string(admindomain.CompaniesRead), string(admindomain.CompaniesManage))
	path := companiesPath + "/" + org
	body := func(revision int, category string) map[string]any {
		return map[string]any{"schema_version": 1, "revision": revision, "reason_category": category, "reason": companyReason}
	}
	shown := func() string {
		t.Helper()
		items, _ := p.companies(carla)
		if len(items) != 2 || items[1]["organization_id"] != other || items[1]["state"] != "ACTIVE" || items[1]["revision"] != float64(2) {
			t.Fatalf("another company changed: %v", items)
		}
		return fmt.Sprint(items[0]["state"], items[0]["suspension_reason"], items[0]["revision"])
	}
	// The write that the company makes: its own guard decides (BR-ORG-030).
	write := func() string {
		t.Helper()
		err := pgx.BeginFunc(t.Context(), p.suite.Pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), `SELECT set_config('anpfuel.org_id',$1,true)`, org); err != nil {
				return err
			}
			_, err := tx.Exec(t.Context(), `INSERT INTO org_suppliers(org_id,id,kinds,name,created_by) VALUES($1,gen_random_uuid(),'{OTHER}','Oficina',gen_random_uuid())`, org)
			return err
		})
		if err == nil {
			t.Fatal("a supplier without an audit entry was accepted")
		}
		return err.Error()
	}
	const blocked = "organization does not accept suppliers"
	if got := write(); strings.Contains(got, blocked) {
		t.Fatalf("an active company is blocked: %s", got)
	}
	p.refused(carla, http.MethodPost, path+"/suspend", body(1, "TERMS"), http.StatusConflict, "organization.conflict")
	p.refused(carla, http.MethodPost, path+"/suspend", body(2, "BORED"), http.StatusUnprocessableEntity, "organization.invalid")
	p.refused(carla, http.MethodPost, path+"/reactivate", body(2, "TERMS"), http.StatusConflict, "organization.conflict")
	if got := shown(); got != "ACTIVE2" {
		t.Fatalf("a refused command changed the company: %s", got)
	}

	p.key = "7b0e2a54-0000-4000-8000-000000000901"
	first := p.call(carla, http.MethodPost, path+"/suspend", body(2, "TERMS"), http.StatusOK)
	replay := p.call(carla, http.MethodPost, path+"/suspend", body(2, "TERMS"), http.StatusOK)
	if first["period_id"] == "" || first["period_id"] != replay["period_id"] || first["effective_at"] != replay["effective_at"] {
		t.Fatalf("the replay is another suspension: %v and %v", first, replay)
	}
	p.refused(carla, http.MethodPost, path+"/suspend", body(3, "TERMS"), http.StatusConflict, "admin.conflict")
	p.key = ""
	if got := shown(); got != "SUSPENDEDTERMS3" {
		t.Fatalf("list after the suspension: %s", got)
	}
	if got := write(); !strings.Contains(got, blocked) {
		t.Fatalf("a suspended company still writes: %s", got)
	}
	// The old screen of a colleague, and a reason that is not the open one.
	p.refused(p.owner, http.MethodPost, path+"/suspend", body(2, "TERMS"), http.StatusConflict, "organization.conflict")
	p.refused(p.owner, http.MethodPost, path+"/reactivate", body(3, "LEGAL"), http.StatusConflict, "organization.conflict")
	p.call(carla, http.MethodPost, path+"/reactivate", body(3, "TERMS"), http.StatusOK)
	if got := shown(); got != "ACTIVE4" {
		t.Fatalf("list after the reactivation: %s", got)
	}
	if got := write(); strings.Contains(got, blocked) {
		t.Fatalf("a reactivated company is blocked: %s", got)
	}
	if got := p.scan(`SELECT string_agg(e.action||':'||s.member_id::text||':'||e.reason,',' ORDER BY e.id) FROM admin_audit_events e JOIN admin_sessions s ON s.id=e.session_id WHERE e.target_id=$1`, org); got !=
		"admin.organization.suspend:"+carla.id+":"+companyReason+",admin.organization.reactivate:"+carla.id+":"+companyReason {
		t.Fatalf("audit %s", got)
	}
}

// B-BR-EMP-688: commands that race leave one result for each revision, and a
// permission that leaves first wins.
func TestCompanySuspensionRaces(t *testing.T) {
	p := newCompanyPanel(t)
	org := p.company(1, seededCompany{name: "Transportes Sul", state: "ACTIVE"})
	carla := p.employee("Empresas", "", string(admindomain.CompaniesRead), string(admindomain.CompaniesManage))
	path := companiesPath + "/" + org
	body := func(revision int) map[string]any {
		return map[string]any{"schema_version": 1, "revision": revision, "reason_category": "SECURITY", "reason": companyReason}
	}
	race := func(commands ...func() int) map[int]int {
		codes, group := make([]int, len(commands)), sync.WaitGroup{}
		for i, command := range commands {
			group.Go(func() { codes[i] = command() })
		}
		group.Wait()
		count := map[int]int{}
		for _, code := range codes {
			count[code]++
		}
		return count
	}
	command := func(who person, action string, revision int) func() int {
		return func() int { return p.send(who, http.MethodPost, path+"/"+action, body(revision)).Code }
	}
	if got := race(command(carla, "suspend", 2), command(p.owner, "suspend", 2), command(carla, "suspend", 2), command(p.owner, "reactivate", 2)); got[200] != 1 || got[409] != 3 {
		t.Fatalf("suspend against suspend: %v", got)
	}
	if got := race(command(carla, "reactivate", 3), command(p.owner, "suspend", 3), command(p.owner, "reactivate", 3), command(carla, "suspend", 3)); got[200] != 1 || got[409] != 3 {
		t.Fatalf("reactivate against suspend: %v", got)
	}
	// Both orders are valid here: the second command needs the first.
	got := race(command(carla, "suspend", 4), command(p.owner, "reactivate", 5))
	if got[200]+got[409] != 2 || got[200] == 0 {
		t.Fatalf("suspend and its reactivation: %v", got)
	}
	want := fmt.Sprint(4 + got[200])
	if state := p.scan(`SELECT revision||':'||state||':'||(SELECT count(*) FROM org_suspension_periods s WHERE s.org_id=o.org_id AND s.ended_at IS NULL)||':'||(SELECT count(*) FROM org_suspension_notices n WHERE n.org_id=o.org_id)
		FROM organizations o WHERE org_id=$1`, org); state != map[int]string{1: want + ":SUSPENDED:1:3", 2: want + ":ACTIVE:0:4"}[got[200]] {
		t.Fatalf("after the races: %s with %v", state, got)
	}

	revision := 4 + got[200]
	action := map[int]string{1: "reactivate", 2: "suspend"}[got[200]]
	edit, err := p.f.Admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = edit.Rollback(context.Background()) }()
	if _, err := edit.Exec(t.Context(), `UPDATE backoffice_roles SET permissions='{companies.read}' WHERE name='Empresas'`); err != nil {
		t.Fatal(err)
	}
	type answer struct {
		status int
		body   string
	}
	done := make(chan answer, 1)
	go func() {
		w := p.send(carla, http.MethodPost, path+"/"+action, body(revision))
		done <- answer{w.Code, w.Body.String()}
	}()
	select {
	case early := <-done:
		t.Fatalf("the command did not wait for the role edit: %d", early.status)
	case <-time.After(300 * time.Millisecond):
	}
	if err := edit.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if late := <-done; late.status != http.StatusForbidden || !strings.Contains(late.body, "admin.forbidden") {
		t.Fatalf("a removed permission answered %d %s", late.status, late.body)
	}
	if state := p.scan(`SELECT revision::text FROM organizations WHERE org_id=$1`, org); state != fmt.Sprint(revision) {
		t.Fatalf("a removed permission changed the company to revision %s", state)
	}
}

// B-BR-EMP-689: a company of the index that its own scope does not show has its
// own cause in the log, apart from a database that refuses.
func TestCompanyListTellsItsCause(t *testing.T) {
	p := newCompanyPanel(t)
	p.company(1, seededCompany{name: "Frota Sintética", state: "ACTIVE"})
	seedStored(t, p.f.Admin, func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), `INSERT INTO org_platform_index(org_id,state,requested_at) VALUES($1,'ACTIVE',now())`, companyID(2))
		return err
	})
	causes := p.causes()
	p.refused(p.owner, http.MethodGet, companiesPath, nil, http.StatusServiceUnavailable, "admin.unavailable")
	causes.only("company-index-mismatch")
	seedStored(t, p.f.Admin, func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), `DELETE FROM org_platform_index WHERE org_id=$1`, companyID(2))
		return err
	})
	p.call(p.owner, http.MethodGet, companiesPath, nil, http.StatusOK)
	causes.only()
	p.exec(`ALTER TABLE org_platform_index RENAME TO synthetic_index`)
	p.refused(p.owner, http.MethodGet, companiesPath, nil, http.StatusServiceUnavailable, "admin.unavailable")
	causes.database("42P01")
}

// Without Abastevo Empresas there is no list.
func TestCompanyListNeedsTheEnterpriseSwitch(t *testing.T) {
	p := newPanel(t, nil)
	if w := p.send(p.owner, http.MethodGet, companiesPath, nil); w.Code != http.StatusNotFound {
		t.Fatalf("the list answered %d", w.Code)
	}
}

const companiesMigration = "000343_organization_platform_list.sql"

// Populated previous head → 342: a failed attempt leaves nothing, the next one
// recovers, no stored row changes and the previous image stays compatible.
func TestCompanyListPopulatedUpgrade(t *testing.T) {
	version := strings.SplitN(companiesMigration, "_", 2)[0]
	previous, current := fstest.MapFS{}, fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() || entry.Name() != "schema_min_supported" && (entry.Name() > companiesMigration || !strings.HasSuffix(entry.Name(), ".sql")) {
			continue
		}
		raw, err := fs.ReadFile(migrations.Files, entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		current[entry.Name()] = &fstest.MapFile{Data: raw}
		if entry.Name() != companiesMigration {
			previous[entry.Name()] = &fstest.MapFile{Data: raw}
		}
	}
	f := orgtest.NewWithMigrations(t, previous)
	p := &panel{t: t, f: f}
	p.company(1, seededCompany{name: "Transportes Sul", state: "ACTIVE", pilot: true, approved: true})
	p.company(2, seededCompany{name: "Transportes Norte", state: "SUSPENDED", reason: "TERMS", age: time.Hour})
	stored := func() string {
		return p.scan(`SELECT (SELECT jsonb_agg(to_jsonb(x) ORDER BY org_id) FROM org_platform_index x)::text||(SELECT jsonb_agg(to_jsonb(o) ORDER BY org_id) FROM organizations o)::text`)
	}
	before := stored()
	broken := maps.Clone(current)
	broken[companiesMigration] = &fstest.MapFile{Data: append(slices.Clone(current[companiesMigration].Data), []byte("\nSELECT 1/0;\n")...)}
	if _, err := migratetest.Apply(t.Context(), f.AdminDSN, broken); err == nil {
		t.Fatal("broken migration applied")
	}
	if got := p.scan(`SELECT (to_regclass('org_platform_by_date_idx') IS NULL AND to_regclass('org_platform_by_state_idx') IS NULL AND NOT EXISTS(SELECT 1 FROM schema_migrations WHERE version=$1))::text`, version); got != "true" {
		t.Fatal("the failed migration left something behind")
	}
	if applied, err := migratetest.Apply(t.Context(), f.AdminDSN, current); err != nil || len(applied) != 1 || applied[0] != version {
		t.Fatal("recovery", applied, err)
	}
	if err := migrate.Check(t.Context(), f.Admin, previous); err != nil {
		t.Fatal("previous image", err)
	}
	if stored() != before {
		t.Fatal("the migration rewrote stored rows")
	}
	items, next, err := Suite{Pool: f.Admin}.companies(t.Context(), companyFilter{limit: 1}, companyPlace{pgtype.Timestamptz{Time: time.Now(), Valid: true}, zeroUUID()})
	if err != nil || len(items) != 1 || items[0].Name != "Transportes Sul" || next == nil {
		raw, _ := json.Marshal(items)
		t.Fatalf("list after the upgrade: %s next %v err=%v", raw, next, err)
	}
}

// queryRecorder keeps the statements of one pool.
type queryRecorder struct {
	mu    sync.Mutex
	asked []pgx.TraceQueryStartData
}

func (q *queryRecorder) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.asked = append(q.asked, data)
	return ctx
}

func (q *queryRecorder) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (q *queryRecorder) reset() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.asked = nil
}

func (q *queryRecorder) count(part string) (n int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, data := range q.asked {
		if strings.Contains(data.SQL, part) {
			n++
		}
	}
	return n
}

func (q *queryRecorder) first(part string) pgx.TraceQueryStartData {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, data := range q.asked {
		if strings.Contains(data.SQL, part) {
			return data
		}
	}
	return pgx.TraceQueryStartData{}
}
