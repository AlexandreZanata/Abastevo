//go:build integration

package adapters_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// isolationSigned are the routes of the phone. They take no browser session;
// TestSyncIntakePopulatedTwoOrganizationIsolationAndReceiptOwnership and
// TestReferenceFeedSignedRouteRefusesForeignCursors cross them with a signature.
var isolationSigned = []string{"/devices/check", "/devices/contact", "/devices/enroll", "/documents/{document_id}/content/upload",
	"/sync/attachments", "/sync/operations", "/sync/reference", "/sync/review-results"}

// isolationEnds would close or hand over company A before it is attacked.
var isolationEnds = regexp.MustCompile(`/(lifecycle|ownership-transfer|offboarding|leave|suspend|archive|revoke|end|cancel|withdraw|release|void|retire|dispose|remove|delete|reject|decline|fiscal)(/|$)`)

// isolationIDs says where a record of company A is found for each name of a
// path or of a body.
var isolationIDs = map[string]string{"asset_id": "org_assets", "membership_id": "org_memberships", "trip_id": "org_trips", "employee_id": "org_employee_identities",
	"expense_id": "org_expenses", "fueling_id": "org_fuelings", "review_item_id": "org_sync_review_items", "team_id": "org_teams", "advance_id": "org_advance_entries",
	"mission_id": "org_trip_missions", "invitation_id": "org_invitations", "legal_entity_id": "org_legal_entities", "meter_id": "org_meters", "document_id": "org_documents",
	"assignment_id": "org_asset_assignments", "cost_centre_id": "org_cost_centres", "unit_id": "org_units", "connection_id": "org_connections", "payable_id": "org_payable_entries",
	"template_id": "org_checklist_templates", "agreement_id": "org_station_agreements", "device_id": "org_device_enrollments", "reservation_id": "org_asset_reservations",
	"supplier_id": "org_suppliers", "delegation_id": "org_delegations", "establishment_id": "org_establishments", "line_id": "org_budget_lines", "block_id": "org_asset_blocks",
	"geofence_id": "org_tracking_geofences", "export_id": "org_export_jobs", "report_id": "org_incident_reports", "reading_id": "org_meter_readings", "authorization_id": "org_fuel_authorizations", "owner_id": "org_trip_missions",
	"key_id": "org_data_api_keys", "watch_id": "org_data_watchlists", "import_id": "org_fueling_imports", "attachment_id": "org_asset_implement_attachments", "transfer_id": "org_asset_transfers",
	"run_id": "org_checklist_runs", "notice_id": "org_notification_notices", "tank_id": "org_fuel_tanks", "work_order_id": "org_work_orders", "powered_asset_id": "org_assets",
	"receiver_membership_id": "org_memberships", "target_membership_id": "org_memberships", "recipient_membership_id": "org_memberships", "assignee_employee_id": "org_employee_identities",
	"survivor_id": "org_employee_identities", "category_id": "org_expense_categories", "proposal_id": "org_advance_proposals", "other_fueling_id": "org_fuelings", "enrollment_id": "org_device_enrollments",
	"amendment_id": "org_fueling_amendments", "incident_id": "org_incident_reports", "entry_id": "org_advance_entries"}

type isolationWalk struct {
	delegationState
	bodies map[string]any
	routes []string
	// paged are the lists that take the place where the last page ended.
	paged []string
}

func isolationWalkHTTP(t *testing.T) isolationWalk {
	t.Helper()
	x := isolationWalk{delegationState: delegationHTTP(t), bodies: map[string]any{}}
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("test location")
	}
	document, err := openapi3.NewLoader().LoadFromFile(filepath.Join(filepath.Dir(source), "../../../../../contracts/openapi/v1.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	const prefix = "/v1/orgs/{org_id}"
	if err := chi.Walk(x.router, func(method, path string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		tail, company := strings.CutPrefix(path, prefix)
		if !company || slices.Contains(isolationSigned, tail) {
			return nil
		}
		item := document.Paths.Find(path)
		if method != http.MethodPost || item == nil || item.Post == nil {
			return fmt.Errorf("company route outside the contract: %s %s", method, path)
		}
		x.routes = append(x.routes, tail)
		var body any = map[string]any{}
		if item.Post.RequestBody != nil {
			media := item.Post.RequestBody.Value.Content.Get("application/json")
			if media != nil && media.Example != nil {
				body = media.Example
			} else if media != nil && len(media.Examples) > 0 {
				body = media.Examples[slices.Sorted(maps.Keys(media.Examples))[0]].Value.Value
			} else if media != nil && media.Schema != nil && media.Schema.Value.Example != nil {
				body = media.Schema.Value.Example
			}
			if media != nil && media.Schema != nil && media.Schema.Value.Properties["cursor"] != nil && media.Schema.Value.Properties["limit"] != nil {
				x.paged = append(x.paged, tail)
			}
		}
		x.bodies[tail] = body
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	slices.Sort(x.routes)
	// The contract has another body for the first and no example of the second.
	x.bodies["/lifecycle/open-items"] = map[string]any{}
	x.bodies["/routes/plans/read"] = map[string]any{"owner_kind": "MISSION", "owner_id": onboardingID(t)}
	return x
}

// fill writes the identifiers of one company where a route or a body asks for
// them, and a new operation.
func isolationFill(t *testing.T, v any, ids map[string]string) any {
	t.Helper()
	switch v := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, item := range v {
			if _, text := item.(string); text && k == "operation_id" {
				out[k] = onboardingID(t)
			} else if text && ids[k] != "" && item != "" {
				out[k] = ids[k]
			} else if list, many := item.([]any); many && len(list) > 0 && ids[strings.TrimSuffix(k, "s")] != "" {
				out[k] = []any{ids[strings.TrimSuffix(k, "s")]}
			} else {
				out[k] = isolationFill(t, item, ids)
			}
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i := range v {
			out[i] = isolationFill(t, v[i], ids)
		}
		return out
	}
	return v
}

type isolationAnswer struct {
	status          int
	code            string
	request, answer string
}

func (x isolationWalk) post(t *testing.T, who matrixPerson, org, route string, ids map[string]string) isolationAnswer {
	t.Helper()
	path := regexp.MustCompile(`\{(\w+)\}`).ReplaceAllStringFunc(route, func(name string) string {
		name = strings.Trim(name, "{}")
		if name == "period" {
			return "2026-12"
		}
		if ids[name] == "" {
			return onboardingID(t)
		}
		return ids[name]
	})
	if route == "/documents/uploads/create" {
		// Here the caller names a new document.
		ids = maps.Clone(ids)
		ids["document_id"] = onboardingID(t)
	}
	raw, err := json.Marshal(isolationFill(t, x.bodies[route], ids))
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, deviceTestOrigin+"/v1/orgs/"+org+path, strings.NewReader(string(raw)))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", deviceTestOrigin)
	r.AddCookie(who.cookie)
	r.Header.Set("X-CSRF", who.csrf)
	w := httptest.NewRecorder()
	x.router.ServeHTTP(w, r)
	if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("ETag") != "" {
		t.Error("an answer of a company may be stored", route)
	}
	var failure struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &failure)
	return isolationAnswer{w.Code, failure.Error.Code, path + string(raw), w.Body.String()}
}

// isolationRow stores one record of a company without its checks and triggers:
// only its identity and its company matter here.
func isolationRow(t *testing.T, admin *pgxpool.Pool, org, table string) {
	t.Helper()
	tx, err := admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	var checks, columns, values string
	if err := tx.QueryRow(t.Context(), `SELECT COALESCE((SELECT string_agg(format('ALTER TABLE %I DROP CONSTRAINT %I',$1::text,conname),';') FROM pg_constraint WHERE conrelid=to_regclass('public.'||$1) AND contype='c'),''),
 string_agg(quote_ident(column_name),',' ORDER BY ordinal_position),string_agg(CASE WHEN column_name='org_id' THEN quote_literal($2)||'::uuid'
  ELSE CASE data_type WHEN 'uuid' THEN 'gen_random_uuid()' WHEN 'boolean' THEN 'false' WHEN 'date' THEN 'current_date' WHEN 'timestamp with time zone' THEN 'clock_timestamp()' WHEN 'jsonb' THEN '''{}'''
   WHEN 'USER-DEFINED' THEN 'ST_GeomFromText(''POLYGON((0 0,0 1,1 1,0 0))'',4326)' WHEN 'ARRAY' THEN '''{}''' WHEN 'bytea' THEN '''x''' WHEN 'text' THEN '''synthetic''' ELSE '1' END END,',' ORDER BY ordinal_position)
 FROM information_schema.columns WHERE table_schema='public' AND table_name=$1 AND is_generated='NEVER' AND is_identity='NO' AND(column_name IN('id','org_id') OR is_nullable='NO' AND column_default IS NULL)`, table, org).Scan(&checks, &columns, &values); err != nil {
		t.Fatal(table, err)
	}
	for _, statement := range []string{checks, `SET LOCAL session_replication_role=replica`, `INSERT INTO ` + table + `(` + columns + `) VALUES(` + values + `)`} {
		if _, err := tx.Exec(t.Context(), statement); err != nil {
			t.Fatal(table, statement, err)
		}
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(table, err)
	}
}

// company is the content of every table of one organization, and the
// identifiers that only it has.
func (x isolationWalk) company(t *testing.T, org string) (map[string]string, []string) {
	t.Helper()
	rows, err := x.f.Admin.Query(t.Context(), `SELECT c.table_name,bool_or(c.column_name='id' AND c.data_type='uuid') FROM information_schema.columns c JOIN information_schema.tables t USING(table_schema,table_name)
 WHERE c.table_schema='public' AND t.table_type='BASE TABLE' GROUP BY 1 HAVING bool_or(c.column_name='org_id' AND c.data_type='uuid') ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	type table struct {
		Name string
		ID   bool
	}
	tables, err := pgx.CollectRows(rows, pgx.RowToStructByPos[table])
	if err != nil || len(tables) < 200 {
		t.Fatal("company tables", len(tables), err)
	}
	content, ids := map[string]string{}, []string{}
	for _, item := range tables {
		name := pgx.Identifier{item.Name}.Sanitize()
		if item.Name == "company_web_sessions" {
			continue
		}
		var digest string
		if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*)||' '||COALESCE(md5(string_agg(r::text,'|' ORDER BY r::text)),'') FROM `+name+` r WHERE org_id=$1`, org).Scan(&digest); err != nil {
			t.Fatal(item.Name, err)
		}
		content[item.Name] = digest
		if item.ID {
			var found []string
			if err := x.f.Admin.QueryRow(t.Context(), `SELECT COALESCE(array_agg(DISTINCT id::text),'{}') FROM `+name+` WHERE org_id=$1`, org).Scan(&found); err != nil {
				t.Fatal(item.Name, err)
			}
			ids = append(ids, found...)
		}
	}
	return content, append(ids, org)
}

// VAL-02 over every company route of the router. Company A has a trip, a
// fueling, a cost, a document, what its owner creates through the routes and
// one record of every other kind. An owner of company B asks each route inside
// A, and inside B with the identifiers of A; an owner of a third company, equal
// to B, asks the same with identifiers that nobody has. Nothing of A is shown,
// A is not changed, a record of A and an unknown one have the same answer, and
// B cannot go on with a page of A.
func TestEveryCompanyRouteHidesTheOtherCompany(t *testing.T) {
	x := isolationWalkHTTP(t)
	d := x.syncFixtureState
	trips := tripFixtureOn(t, x.selfIntakeState)
	x.vehicle = trips.vehicle
	start := trips.startOp(t, d, trips.declaredNow(t), nil)
	for _, op := range []protocol.Operation{start, x.op(t, d, x.declaredNow(t), tank(tripOf(start), "184330000")), x.directOp(t, d, x.declaredNow(t), nil)} {
		if ack := x.signed.dispatch(t, op, 200); ack.Result() != protocol.Accepted {
			t.Fatal("fixture operation", op.Snapshot().Type, ack.Result(), ack.Code())
		}
	}
	grantF7AgreementTables(t, x.f)
	grantStationReads(t, x.f)
	matrixStoredDocument(t, x.deviceFixtureState, x.router, x.owner)
	x.give(t, x.ana, x.joao, nil)
	records := func() map[string]string {
		t.Helper()
		ids := map[string]string{}
		for name, table := range isolationIDs {
			var installed bool
			if err := x.f.Admin.QueryRow(t.Context(), `SELECT to_regclass('public.'||$1) IS NOT NULL`, table).Scan(&installed); err != nil || !installed {
				t.Error("no such table", table, err)
				continue
			}
			var id string
			err := x.f.Admin.QueryRow(t.Context(), `SELECT id::text FROM `+table+` WHERE org_id=$1 ORDER BY id LIMIT 1`, x.org).Scan(&id)
			if err != nil && err != pgx.ErrNoRows {
				t.Error(table, err)
			}
			ids[name] = id
		}
		ids["asset_id"], ids["membership_id"] = x.vehicle.AssetID, d.source.MembershipID
		return ids
	}
	made := 0
	for range 2 {
		ids := records()
		for _, route := range x.routes {
			if isolationEnds.MatchString(route) || !regexp.MustCompile(`/(create|request|save|propose|issue)$`).MatchString(route) {
				continue
			}
			if x.post(t, x.owner, x.org, route, ids).status < 300 {
				made++
			}
		}
	}
	for name, id := range records() {
		if id == "" {
			isolationRow(t, x.f.Admin, x.org, isolationIDs[name])
		}
	}
	ids := records()
	for name, id := range ids {
		if id == "" {
			t.Error("company A has no", name)
		}
	}
	t.Log("routes", len(x.routes), "records made by routes", made, "kinds of identifier", len(ids))
	// A second record of each kind that may have one, so that more lists have a second page.
	if _, err := x.f.Admin.Exec(t.Context(), `DO $$DECLARE k text; BEGIN
 SET LOCAL session_replication_role='replica';
 FOR k IN SELECT table_name FROM information_schema.columns JOIN information_schema.tables USING(table_schema,table_name) WHERE table_schema='public' AND table_type='BASE TABLE' AND table_name<>'organizations' GROUP BY 1
  HAVING bool_or(column_name='org_id') AND bool_or(column_name='id' AND data_type='uuid') LOOP
  BEGIN
   EXECUTE format('INSERT INTO %1$I SELECT (jsonb_populate_record(r,jsonb_build_object(''id'',gen_random_uuid()))).* FROM %1$I r WHERE r.org_id=$1 LIMIT 1',k) USING '`+x.org+`'::uuid;
  EXCEPTION WHEN OTHERS THEN NULL;
  END;
 END LOOP;
END$$`); err != nil {
		t.Fatal(err)
	}

	rivals := make([]deviceFixtureState, 2)
	for i := range rivals {
		rivals[i] = x.deviceFixtureState
		rivals[i].legalFixtureState = legalFixtureFor(t, x.f, x.onboarding, x.actor, x.flags)
		if _, _, err := rivals[i].onboarding.Repository.ActivateOrganization(t.Context(), rivals[i].scope, rivals[i].actor, rivals[i].member, onboardingID(t), 1); err != nil {
			t.Fatal(err)
		}
	}
	_, private := x.company(t, x.org)
	// An identifier that the request itself carried is no leak.
	leaks := func(a isolationAnswer) bool {
		return slices.ContainsFunc(private, func(id string) bool { return strings.Contains(a.answer, id) && !strings.Contains(a.request, id) })
	}
	// The same requests of the owner of A show what there is to leak.
	shown, reads := 0, regexp.MustCompile(`/(read|list|search|get|summary|dashboard|history|detail|queue)$`)
	for _, route := range x.routes {
		if reads.MatchString(route) && leaks(x.post(t, x.owner, x.org, route, ids)) {
			shown++
		}
	}
	if shown < 40 {
		t.Fatal("company A has too little to leak", shown)
	}
	// The place where a page of A ended, for each list with a second page.
	cursors, reader := map[string]string{}, matrixNewPerson(t, x.deviceFixtureState, x.router)
	matrixAssign(t, x.deviceFixtureState, reader, "OWNER", "ORG", "ACTIVE")
	for _, route := range x.paged {
		if route == "/lifecycle/open-items" {
			continue // The server takes no page here, whatever the contract says.
		}
		var page struct {
			Next string `json:"next_cursor"`
		}
		// Without a filter where the route asks for none.
		filtered, _ := x.bodies[route].(map[string]any)
		filtered = maps.Clone(filtered)
		delete(filtered, "cursor")
		filtered["limit"] = 1
		for _, body := range []map[string]any{{"limit": 1}, filtered} {
			x.bodies[route] = body
			got := x.post(t, reader, x.org, route, ids)
			if got.status != 200 {
				continue
			}
			if err := json.Unmarshal([]byte(got.answer), &page); err == nil && page.Next != "" {
				cursors[route] = page.Next
			}
			break
		}
	}
	if len(cursors) < 10 {
		t.Fatal("lists of company A with a second page", len(cursors), "of", len(x.paged))
	}
	t.Log("lists with a cursor", len(x.paged), "with a second page", len(cursors), slices.Sorted(maps.Keys(cursors)))
	before, _ := x.company(t, x.org)
	owners, calls := make([]matrixPerson, 2), make([]int, 2)
	attack := func(rival int, org, route string, ids map[string]string) isolationAnswer {
		t.Helper()
		// A fresh owner before the hourly limit of one account.
		if calls[rival]%50 == 0 {
			owners[rival] = matrixNewPerson(t, rivals[rival], x.router)
			matrixAssign(t, rivals[rival], owners[rival], "OWNER", "ORG", "ACTIVE")
		}
		calls[rival]++
		if org == "" {
			org = rivals[rival].scope.OrgID().String()
		}
		return x.post(t, owners[rival], org, route, ids)
	}
	counts, one := map[string]int{}, regexp.MustCompile(`\{\w+_id\}`)
	for _, route := range x.routes {
		got := attack(0, x.org, route, ids)
		if got.status != 404 || got.code != "NOT_FOUND" || leaks(got) {
			t.Error("inside A", route, got.status, got.code)
		}
		// The second company asks the same with identifiers that nobody has.
		unknown, same := map[string]string{}, map[string]string{}
		for name, id := range ids {
			if same[id] == "" {
				same[id] = onboardingID(t)
			}
			unknown[name] = same[id]
		}
		got, nobody := attack(0, "", route, ids), attack(1, "", route, unknown)
		counts[fmt.Sprint(got.status, " ", got.code)]++
		// Here the fiscal module has no provider and a report no storage.
		if got.status >= 500 && !strings.HasPrefix(route, "/fiscal/") && route != "/reports/schedules/save" {
			t.Error("inside B", route, "did not reach its check", got.status)
		}
		if got.status != nobody.status || got.code != nobody.code {
			t.Error("inside B", route, "tells a record of A from an unknown one", got.status, got.code, nobody.status, nobody.code)
		}
		if leaks(got) {
			t.Error("inside B", route, got.status, "shows an identifier of A")
		}
		if one.MatchString(route) && got.status < 400 {
			t.Error("inside B", route, got.status, "accepted a record of A")
		}
	}
	t.Log("answers inside B", counts)
	for _, route := range slices.Sorted(maps.Keys(cursors)) {
		x.bodies[route].(map[string]any)["cursor"] = cursors[route]
		if got := attack(0, "", route, ids); got.status < 400 || got.status >= 500 || leaks(got) {
			t.Error("inside B", route, "took a cursor of A", got.status, got.code)
		}
	}
	after, _ := x.company(t, x.org)
	for table, digest := range before {
		if after[table] != digest {
			t.Error("company B changed", table, "of company A")
		}
	}
}
