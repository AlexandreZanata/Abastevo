//go:build integration

package adapters_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	orgpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters"
	exportpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/adapters"
	exportapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/application"
	mediapg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgmedia/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// syntheticPlanRows is a second test-only kind whose data permission
// (subs.plan.read) FLEET_MANAGER does not hold while FINANCE does (EMP-AUTH-011).
type syntheticPlanRows struct{ syntheticExportRows }

func (syntheticPlanRows) Kind() string                           { return "test.synthetic_plan_rows" }
func (syntheticPlanRows) ReadPermission() permissions.Permission { return "subs.plan.read" }

// auditorRouter mounts the complete enterprise suite with private document
// and export storage, both synthetic kinds and the runtime grants every
// routed module needs, and returns the production export build dispatcher.
func auditorRouter(t *testing.T, fx deviceFixtureState) (chi.Router, *jobs.Dispatcher) {
	t.Helper()
	grantEmployeeTables(t, fx.legalFixtureState)
	_ = attachmentStore(t, fx.legalFixtureState)
	grantChecklistTables(t, fx.legalFixtureState)
	grantMissionTables(t, fx.legalFixtureState)
	_ = meterStore(t, fx.legalFixtureState)
	fx.f.GrantMeterReviews(t)
	fx.f.GrantMembershipAccessCommands(t)
	periodGrant(t, fx.f)
	exportGrant(t, fx)
	documentGrants(t, fx)
	grantF6Tables(t, fx.f)
	role := pgx.Identifier{fx.f.RuntimeRole}.Sanitize()
	if _, err := fx.f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT ON org_settings_commands,org_role_commands TO "+role+"; GRANT SELECT,INSERT,UPDATE ON org_ownership_transfers,identity_rate_windows TO "+role+
		"; GRANT SELECT,INSERT ON org_notification_recipients,org_notification_deliveries,org_notification_commands TO "+role+
		"; GRANT SELECT,INSERT,UPDATE ON org_notification_requests,org_notification_notices,org_notification_preferences,org_notification_budgets TO "+role); err != nil {
		t.Fatal(err)
	}
	required := func(name string) string {
		t.Helper()
		value := os.Getenv(name)
		if value == "" {
			t.Fatalf("explicit disposable %s required", name)
		}
		return value
	}
	documents := mediapg.StorageConfig{Endpoint: required("ANPFUEL_TEST_STORAGE_ENDPOINT"), Bucket: required("ANPFUEL_TEST_STORAGE_BUCKET"), Region: required("ANPFUEL_TEST_STORAGE_REGION"),
		Credentials: storage.Credentials{AccessKeyID: required("ANPFUEL_TEST_STORAGE_ACCESS_KEY_ID"), SecretAccessKey: required("ANPFUEL_TEST_STORAGE_SECRET_ACCESS_KEY")}, AllowLoopback: true}
	runtimeAccounts := *fx.accounts
	runtimeAccounts.Store = accountpg.NewPGStore(fx.f.Runtime)
	options := enterprisesuite.Options{Enabled: true, Fiscal: true, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{67}, 32), Pool: fx.f.Runtime, Accounts: &runtimeAccounts,
		DocumentStorage: &documents, ScheduledWork: true, ExportStorage: exportStorageConfig(t), ExportFormats: []exportapp.Format{syntheticExportRows{}, syntheticPlanRows{}}}
	router := chi.NewRouter()
	if err := enterprisesuite.Register(router, options); err != nil {
		t.Fatal(err)
	}
	handlers, err := enterprisesuite.ExportHandlers(options)
	if err != nil || len(handlers) != 2 {
		t.Fatal("export queue handlers", err)
	}
	registered := map[string]jobs.Handler{}
	for _, h := range handlers {
		registered[h.Kind()] = h
	}
	return router, &jobs.Dispatcher{Queue: jobs.NewQueue(fx.f.Runtime), Handlers: registered, WorkerID: "auditor-http-test", Kind: exportpg.BuildKind, LeaseTTL: time.Minute, RetryDelay: time.Millisecond}
}

// auditorAddRole adds one more ORG assignment without ending the others, so a
// member can hold the union of two roles (BR-AUTH-003).
func auditorAddRole(t *testing.T, fx deviceFixtureState, actor matrixPerson, role string) string {
	t.Helper()
	id, org := onboardingID(t), fx.scope.OrgID().String()
	if err := unitSchemaExec(t, fx.legalFixtureState, `INSERT INTO org_role_assignments(org_id,id,membership_id,role,scope_type,scope_target,valid_from,assigned_by,reason) VALUES($1,$2,$3,$4,'ORG',$1,$5,$6,'Synthetic auditor gating')`, org, id, actor.member, role, time.Now().UTC(), fx.member); err != nil {
		t.Fatal(err)
	}
	return id
}

func auditorEndRole(t *testing.T, fx deviceFixtureState, assignment string) {
	t.Helper()
	if err := unitSchemaExec(t, fx.legalFixtureState, `UPDATE org_role_assignments SET ended_at=clock_timestamp(),revision=revision+1 WHERE org_id=$1 AND id=$2 AND ended_at IS NULL`, fx.scope.OrgID().String(), assignment); err != nil {
		t.Fatal(err)
	}
}

// auditorStoredDocument declares an owner document and uploads its real bytes
// through the capability ingress, so content routes serve actual bytes.
func auditorStoredDocument(t *testing.T, fx deviceFixtureState, router chi.Router, owner matrixPerson) (string, []byte) {
	t.Helper()
	raw, err := os.ReadFile("../../evidence/adapters/media/testdata/valid-4x4.jpg")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	base := "/v1/orgs/" + fx.scope.OrgID().String() + "/documents/"
	id := onboardingID(t)
	declaration := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "document_id": id, "kind": "RECEIPT", "original": map[string]any{"sha256": hex.EncodeToString(sum[:]), "bytes": len(raw), "media_type": "image/jpeg"}}
	created := matrixCall(t, fx, router, owner, base+"uploads/create", declaration, 201, "", "", nil)
	capability, _ := created["upload"].(map[string]any)["capability"].(string)
	r := httptest.NewRequest(http.MethodPost, deviceTestOrigin+base+id+"/content/upload", bytes.NewReader(raw))
	r.Header.Set("Content-Type", "image/jpeg")
	r.Header.Set(orgapi.DocumentCapabilityHeader, capability)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatal("owner document upload", w.Code)
	}
	return id, raw
}

// auditorExtraState digests every other organization table a routed write
// could touch (structure, legal, invitations, identity, devices, lifecycle,
// settings heads, capabilities, notices, outbox and the roots), extending the
// shared matrix snapshot for the auditor walk.
func auditorExtraState(t *testing.T, fx deviceFixtureState) string {
	t.Helper()
	var parts []string
	for _, table := range []string{"organizations", "org_capabilities", "org_settings_heads", "org_units", "org_unit_commands", "org_cost_centres", "org_cost_centre_codes", "org_cost_centre_commands",
		"org_teams", "org_team_links", "org_team_commands", "org_legal_entities", "org_establishments", "org_legal_commands", "org_invitations", "org_invitation_commands",
		"org_employee_identities", "org_employee_commands", "org_employee_merge_commands", "org_employee_rehire_commands", "org_membership_access_commands", "org_offboarding_commands",
		"org_device_enrollments", "org_device_commands", "org_asset_lifecycle_events", "org_asset_unit_periods", "org_asset_cost_centre_periods", "org_notification_notices",
		"org_notification_preferences", "org_event_intents"} {
		var digest string
		query := `SELECT md5(COALESCE(string_agg(to_jsonb(x)::text, '|' ORDER BY to_jsonb(x)::text), ''))||':'||count(*) FROM ` + pgx.Identifier{table}.Sanitize() + ` x`
		if err := fx.f.Admin.QueryRow(t.Context(), query).Scan(&digest); err != nil {
			t.Fatal(table, err)
		}
		parts = append(parts, table+"="+digest)
	}
	return strings.Join(parts, ",")
}

type auditorRoute struct {
	permission, template string
	write                bool
	example              map[string]any
}

// auditorRoutes reads every normal routed organization route of the
// independent inventory with its OpenAPI write flag and request example.
func auditorRoutes(t *testing.T) []auditorRoute {
	t.Helper()
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("auditor test location unavailable")
	}
	contracts := filepath.Join(filepath.Dir(source), "../../../../../contracts")
	raw, err := os.ReadFile(filepath.Join(contracts, "testdata", "enterprise", "authorization-routes-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var inventory struct {
		Permissions []struct {
			Permission, Status string
			Routes             []string `json:"routes"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(raw, &inventory); err != nil {
		t.Fatal(err)
	}
	document, err := openapi3.NewLoader().LoadFromFile(filepath.Join(contracts, "openapi", "v1.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var routes []auditorRoute
	for _, entry := range inventory.Permissions {
		if entry.Status != "ROUTED" {
			continue
		}
		for _, route := range entry.Routes {
			template := strings.TrimPrefix(route, "POST ")
			item := document.Paths.Value(template)
			if item == nil || item.Post == nil {
				t.Fatal("inventoried route absent from the contract", route)
			}
			var rule struct {
				Permission string `json:"permission"`
				Write      bool   `json:"write"`
			}
			encoded, err := json.Marshal(item.Post.Extensions["x-abastevo-organization"])
			if err != nil || json.Unmarshal(encoded, &rule) != nil || rule.Permission != entry.Permission {
				t.Fatal("contract rule and inventory disagree", route)
			}
			example := map[string]any{}
			if body := item.Post.RequestBody; body != nil && body.Value != nil {
				if media := body.Value.Content.Get("application/json"); media != nil && media.Example != nil {
					encoded, err := json.Marshal(media.Example)
					if err != nil || json.Unmarshal(encoded, &example) != nil {
						t.Fatal("contract request example", route)
					}
				}
			}
			routes = append(routes, auditorRoute{permission: entry.Permission, template: template, write: rule.Write, example: example})
		}
	}
	return routes
}

var (
	auditorTemplateParam = regexp.MustCompile(`\{[a-z_]+\}`)
	auditorCode          = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.]{0,63}$`)
)

// auditorPositiveRoutes is the independent literal of the routes the
// documented AUDITOR column grants at this head (B-BR-EMP-865): the audit trail
// and the personal answer to an ownership transfer.
var auditorPositiveRoutes = []string{
	"/v1/orgs/{org_id}/audit/events/list",
	"/v1/orgs/{org_id}/ownership-transfer/accept",
	"/v1/orgs/{org_id}/ownership-transfer/cancel",
	"/v1/orgs/{org_id}/ownership-transfer/read",
}

// The only positive AUDITOR write routes: the personal ownership consent
// (EDR-166).
var auditorPositiveWrites = []string{
	"/v1/orgs/{org_id}/ownership-transfer/accept",
	"/v1/orgs/{org_id}/ownership-transfer/cancel",
}

// auditorEventFields is the closed shape of one entry of the trail: codes,
// identifiers and an instant, never a value of the record. Only a registered
// reason code and the name of who acted (B-BR-EMP-869) may join them.
var auditorEventFields = []string{"action", "actor_id", "actor_kind", "category", "id", "occurred_at", "target_id", "target_type"}

// B-BR-EMP-865, BUC-EMP-428, EDR-455: the AUDITOR on every routed normal
// organization route of the actual composed company HTTP entry and ordinary
// runtime PostGIS, plus the personal boundaries and foreign records.
func TestAuditorReadsOnlyTheAuditTrailActualCompanyHTTP(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	_, oracle := matrixOracle(t)
	routes := auditorRoutes(t)
	fx := devicesFixture(t)
	router, dispatcher := auditorRouter(t, fx)
	org := fx.scope.OrgID().String()
	base := "/v1/orgs/" + org
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	auditor, target, colleague := matrixNewPerson(t, fx, router), matrixNewPerson(t, fx, router), matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, auditor, "AUDITOR", "ORG", "ACTIVE")
	matrixAssign(t, fx, colleague, "FINANCE", "ORG", "ACTIVE")
	other := legalFixtureFor(t, fx.f, fx.onboarding, fx.actor, fx.flags)
	if _, _, err := other.onboarding.Repository.ActivateOrganization(t.Context(), other.scope, other.actor, other.member, onboardingID(t), 1); err != nil {
		t.Fatal(err)
	}
	otherOrg := other.scope.OrgID().String()
	names := map[string]string{owner.account: "Synthetic Registered Owner"}
	for employee, name := range map[string]string{owner.employee: names[owner.account], target.employee: "Synthetic Unrelated Colleague"} {
		if err := unitSchemaExec(t, fx.legalFixtureState, `INSERT INTO org_employee_profiles(org_id,employee_id,display_name) VALUES($1,$2,$3)`, org, employee, name); err != nil {
			t.Fatal(err)
		}
	}

	// Real source records behind the refused reads, created by the owner.
	assetBody := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": "VEHICLE", "name": "Synthetic audited vehicle", "fleet_number": "AUD-01", "plate": "AUD1T23", "serial_number": "", "usage_basis": "DISTANCE",
		"category": map[string]any{"new_label": "Synthetic audited fleet"}, "tanks": []any{map[string]any{"role": "MAIN", "capacity_milli": "275000", "products": []string{"DIESEL_S10"}}}}
	asset, _ := matrixCall(t, fx, router, owner, base+"/fleet/assets/create", assetBody, 201, "", "", nil)["asset_id"].(string)
	installed := matrixCall(t, fx, router, owner, base+"/fleet/assets/"+asset+"/meters/install", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1, "opening_reading_id": onboardingID(t), "kind": "ODOMETER",
		"label": "Synthetic audited odometer", "opening_value": "123456", "method": "TYPED", "occurred_at": time.Now().UTC().Add(-time.Hour).Truncate(time.Second).Format(time.RFC3339Nano), "entry_zone": "America/Cuiaba", "device_offset_seconds": -14400}, 201, "", "", nil)
	meter, _ := installed["meter_id"].(string)
	document, _ := auditorStoredDocument(t, fx, router, owner)
	if asset == "" || meter == "" {
		t.Fatal("owner fixtures missing")
	}
	reading, _ := installed["opening_reading_id"].(string)
	values := map[string]string{"{org_id}": org, "{membership_id}": target.member, "{employee_id}": target.employee, "{asset_id}": asset, "{meter_id}": meter, "{reading_id}": reading, "{document_id}": document, "{period}": "2019-03"}
	fill := func(template string) string {
		return auditorTemplateParam.ReplaceAllStringFunc(template, func(name string) string {
			if value, ok := values[name]; ok {
				return value
			}
			return onboardingID(t) // A refused route never resolves its target.
		})
	}
	exercised := map[string]int{}
	call := func(template string, body any, want int, code, key string) map[string]any {
		t.Helper()
		exercised[template]++
		return matrixCall(t, fx, router, auditor, fill(template), body, want, code, key, nil)
	}

	// A recorded trip and a ready export of the owner, so that a refusal below
	// never stands for a record that does not exist.
	tracked := trackingFixtureOn(t, tripFixtureOn(t, selfIntakeFixtureOn(t, syncFixtureOn(t, fx))))
	tracked.recordedTrack(t)
	trackReadGrants(t, tracked)
	values["{trip_id}"] = tracked.trip
	export := matrixCall(t, fx, router, owner, base+"/reports/exports/request", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": "test.synthetic_rows", "parameters": map[string]any{"rows": 2}}, 202, "", "", nil)["export"].(map[string]any)["export_id"].(string)
	values["{export_id}"] = export
	if found, err := dispatcher.RunOnce(t.Context()); err != nil || !found {
		t.Fatal("owner export not dispatched", err)
	}
	matrixCall(t, fx, router, owner, base+"/reports/exports/"+export+"/access", map[string]any{}, 200, "", "", nil)

	// The trail is readable alone: it tells what the owner did, with codes,
	// identifiers and that name only, and reading it changes nothing.
	before, beforeExtra := matrixPrivateState(t, fx), auditorExtraState(t, fx)
	events, _ := call("/v1/orgs/{org_id}/audit/events/list", map[string]any{"limit": 100}, 200, "", "")["events"].([]any)
	told := map[string]bool{}
	for _, entry := range events {
		event := entry.(map[string]any)
		reason, _ := event["reason"].(string)
		delete(event, "reason")
		name, _ := event["actor_name"].(string)
		if want := names[event["actor_id"].(string)]; name != want && (name != "" || event["actor_kind"] == "PERSON") {
			t.Fatal("audit entry has another name", name, want)
		}
		delete(event, "actor_name")
		if fields := slices.Sorted(maps.Keys(event)); !slices.Equal(fields, auditorEventFields) {
			t.Fatal("audit entry fields changed: check what an auditor would read", fields)
		}
		if event["actor_id"] == owner.account {
			told[event["action"].(string)+"/"+event["target_id"].(string)] = true
		}
		for _, value := range []string{event["action"].(string), event["actor_kind"].(string), event["category"].(string), event["target_type"].(string), reason} {
			if value != "" && !auditorCode.MatchString(value) {
				t.Fatal("audit entry carries more than a code", value)
			}
		}
	}
	for _, want := range []string{"fleet.asset.created/" + asset, "rpt.export.requested/" + export} {
		if !told[want] {
			t.Fatal("the trail does not tell an action of the owner", want, slices.Sorted(maps.Keys(told)))
		}
	}
	if matrixPrivateState(t, fx) != before || auditorExtraState(t, fx) != beforeExtra {
		t.Fatal("reading the trail changed private source state")
	}

	// EDR-166: the consent key reaches only a proposal addressed to the
	// auditor; any other proposal is opaque NOT_FOUND and unchanged.
	propose := func(p matrixPerson) string {
		t.Helper()
		v := matrixCall(t, fx, router, owner, base+"/ownership-transfer/propose", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "target_membership_id": p.member, "step_down_to_admin": true}, 200, "", "", nil)
		return v["transfer"].(map[string]any)["transfer_id"].(string)
	}
	foreignProposal := propose(target)
	call("/v1/orgs/{org_id}/ownership-transfer/read", map[string]any{}, 404, "NOT_FOUND", "")
	call("/v1/orgs/{org_id}/ownership-transfer/read", map[string]any{"transfer_id": foreignProposal}, 404, "NOT_FOUND", "")
	call("/v1/orgs/{org_id}/ownership-transfer/accept", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "transfer_id": foreignProposal}, 404, "NOT_FOUND", "")
	call("/v1/orgs/{org_id}/ownership-transfer/cancel", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "transfer_id": foreignProposal}, 404, "NOT_FOUND", "")
	matrixCall(t, fx, router, owner, base+"/ownership-transfer/cancel", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "transfer_id": foreignProposal}, 200, "", "", nil)
	ownProposal := propose(auditor)
	if read := call("/v1/orgs/{org_id}/ownership-transfer/read", map[string]any{"transfer_id": ownProposal}, 200, "", ""); read["state"] != "PENDING" || read["target_membership_id"] != auditor.member {
		t.Fatal("auditor cannot see the proposal addressed to it", read["state"])
	}
	if declined := call("/v1/orgs/{org_id}/ownership-transfer/cancel", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "transfer_id": ownProposal}, 200, "", ""); declined["transfer"].(map[string]any)["state"] != "DECLINED" {
		t.Fatal("auditor could not decline its own proposal", declined["transfer"])
	}
	call("/v1/orgs/{org_id}/ownership-transfer/accept", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "transfer_id": ownProposal}, 409, "CONFLICT", "")
	var roles []string
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT array_agg(role ORDER BY role) FROM org_role_assignments WHERE org_id=$1 AND membership_id=$2 AND ended_at IS NULL`, org, auditor.member).Scan(&roles); err != nil || !slices.Equal(roles, []string{"AUDITOR"}) {
		t.Fatal("auditor role set changed", roles, err)
	}

	// Every other routed normal route: FORBIDDEN with the route key and an
	// unchanged private-state snapshot (checked by matrixCall), bodies taken
	// from the canonical contract examples.
	positive, denied, deniedWrites, deniedFiscal := 0, 0, 0, 0
	var oraclePositive []string
	for _, route := range routes {
		cell := oracle[route.permission]["AUDITOR"]
		if cell != "-" {
			positive++
			oraclePositive = append(oraclePositive, route.template)
			if exercised[route.template] == 0 {
				t.Fatal("documented auditor route lacks a delivered-record case", route.template)
			}
			if route.write && !slices.Contains(auditorPositiveWrites, route.template) {
				t.Fatal("documented auditor permission reaches an unexpected write route", route.template)
			}
			continue
		}
		if exercised[route.template] != 0 {
			t.Fatal("denied route exercised as positive", route.template)
		}
		t.Run("denied"+strings.TrimPrefix(route.template, "/v1/orgs/{org_id}"), func(t *testing.T) {
			extra := auditorExtraState(t, fx)
			matrixCall(t, fx, router, auditor, fill(route.template), route.example, 403, "FORBIDDEN", route.permission, nil)
			if auditorExtraState(t, fx) != extra {
				t.Fatal("refused auditor request changed another module's private state")
			}
		})
		denied++
		if strings.HasPrefix(route.template, "/v1/orgs/{org_id}/fiscal/") {
			deniedFiscal++
		}
		if route.write {
			deniedWrites++
		}
	}
	slices.Sort(oraclePositive)
	if !slices.Equal(oraclePositive, auditorPositiveRoutes) {
		t.Fatal("independent PSV and literal auditor route sets disagree", oraclePositive)
	}
	if len(routes) != 364 || positive != 4 || denied != 360 || deniedFiscal != 39 {
		t.Fatal("auditor route coverage drift", len(routes), positive, denied, deniedFiscal)
	}
	// No refused reading left a trace of access, neither to a document, a file
	// nor a track.
	var accesses int
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_sensitive_access_events WHERE org_id=$1 AND membership_id=$2`, org, auditor.member).Scan(&accesses); err != nil || accesses != 0 {
		t.Fatal("refused auditor reads recorded an access", accesses, err)
	}

	// BR-TEN-006: another organization stays NOT_FOUND for the auditor, and a
	// record of another organization or colleague stays NOT_FOUND for a member
	// who may read such records, while the auditor is refused before any lookup.
	var foreignEmployee string
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT employee_id::text FROM org_memberships WHERE org_id=$1 ORDER BY id LIMIT 1`, otherOrg).Scan(&foreignEmployee); err != nil {
		t.Fatal(err)
	}
	colleagueExport := matrixCall(t, fx, router, colleague, base+"/reports/exports/request", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": "test.synthetic_rows", "parameters": map[string]any{"rows": 1}}, 202, "", "", nil)["export"].(map[string]any)["export_id"].(string)
	for _, path := range []string{"/audit/events/list", "/employees/list", "/settings/read", "/reports/exports/" + export + "/read"} {
		for _, person := range []matrixPerson{auditor, colleague} {
			matrixCall(t, fx, router, person, "/v1/orgs/"+otherOrg+path, map[string]any{}, 404, "NOT_FOUND", "", nil)
		}
	}
	for path, key := range map[string]string{
		"/employees/" + foreignEmployee + "/read":           "idn.employee.read",
		"/fleet/assets/" + onboardingID(t) + "/read":        "fleet.asset.read",
		"/documents/" + onboardingID(t) + "/content/access": "doc.document.view_content",
		"/reports/exports/" + export + "/read":              "rpt.export.run",
		"/reports/exports/" + export + "/access":            "rpt.export.run",
	} {
		matrixCall(t, fx, router, colleague, base+path, map[string]any{}, 404, "NOT_FOUND", "", nil)
		matrixCall(t, fx, router, auditor, base+path, map[string]any{}, 403, "FORBIDDEN", key, nil)
	}
	matrixCall(t, fx, router, auditor, base+"/reports/exports/"+colleagueExport+"/read", map[string]any{}, 403, "FORBIDDEN", "rpt.export.run", nil)

	// Personal boundaries are role-independent: the auditor reaches its own
	// inbox and never another member's inbox, devices or leave.
	member := base + "/memberships/"
	matrixCall(t, fx, router, auditor, member+auditor.member+"/notifications/self/list", map[string]any{"limit": 20, "unread_only": false}, 200, "", "", nil)
	matrixCall(t, fx, router, auditor, member+auditor.member+"/notification-preferences/self/read", map[string]any{}, 200, "", "", nil)
	matrixCall(t, fx, router, auditor, member+auditor.member+"/notifications/self/count", map[string]any{}, 200, "", "", nil)
	matrixCall(t, fx, router, auditor, member+target.member+"/notifications/self/list", map[string]any{"limit": 20, "unread_only": false}, 404, "NOT_FOUND", "", nil)
	matrixCall(t, fx, router, auditor, member+target.member+"/notification-preferences/self/read", map[string]any{}, 404, "NOT_FOUND", "", nil)
	matrixCall(t, fx, router, auditor, member+target.member+"/notifications/self/count", map[string]any{}, 404, "NOT_FOUND", "", nil)
	matrixCall(t, fx, router, auditor, member+target.member+"/devices/self/list", map[string]any{"limit": 20}, 404, "NOT_FOUND", "", nil)
	matrixCall(t, fx, router, auditor, member+target.member+"/leave/read", map[string]any{}, 404, "NOT_FOUND", "", nil)
	t.Logf("AUDITOR over the actual composed HTTP entry: %d routed normal routes, %d documented positive (%d write-shaped: own consent), %d FORBIDDEN (%d writes, %d reads) with unchanged private state; foreign records/organizations NOT_FOUND; personal boundaries confined to the own membership",
		len(routes), positive, len(auditorPositiveWrites), denied, deniedWrites, denied-deniedWrites)
}

// B-BR-EMP-248/249/250, BUC-EMP-127: export and sensitive-content gates on
// the actual composed HTTP entry, the actual company authority and the
// production export worker.
func TestExportAndContentGatesActualCompanyHTTP(t *testing.T) {
	fx := devicesFixture(t)
	router, dispatcher := auditorRouter(t, fx)
	org := fx.scope.OrgID().String()
	base := "/v1/orgs/" + org
	exports := base + "/reports/exports"
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	reader, supervisor, unitReader, dual, revoked := matrixNewPerson(t, fx, router), matrixNewPerson(t, fx, router), matrixNewPerson(t, fx, router), matrixNewPerson(t, fx, router), matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, reader, "FLEET_MANAGER", "ORG", "ACTIVE")
	matrixAssign(t, fx, supervisor, "SUPERVISOR", "ORG", "ACTIVE")
	matrixAssign(t, fx, unitReader, "FLEET_MANAGER", "UNIT", "ACTIVE")
	matrixAssign(t, fx, dual, "FLEET_MANAGER", "ORG", "ACTIVE")
	matrixAssign(t, fx, revoked, "FLEET_MANAGER", "ORG", "ACTIVE")
	request := func(kind string, rows int) map[string]any {
		return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": kind, "parameters": map[string]any{"rows": rows}}
	}
	state := func(export string) (string, string, bool) {
		t.Helper()
		var current, failure string
		var object bool
		if err := fx.f.Admin.QueryRow(t.Context(), `SELECT state,COALESCE(failure_code,''),object_sha256 IS NOT NULL FROM org_export_jobs WHERE id=$1`, export).Scan(&current, &failure, &object); err != nil {
			t.Fatal(err)
		}
		return current, failure, object
	}
	run := func() {
		t.Helper()
		if found, err := dispatcher.RunOnce(t.Context()); err != nil || !found {
			t.Fatal("export build not dispatched", err)
		}
	}
	accepted := func(actor matrixPerson, body map[string]any) string {
		t.Helper()
		return matrixCall(t, fx, router, actor, exports+"/request", body, 202, "", "", nil)["export"].(map[string]any)["export_id"].(string)
	}

	// Broad read never implies export; export needs organization coverage.
	matrixCall(t, fx, router, supervisor, exports+"/request", request("test.synthetic_rows", 1), 403, "FORBIDDEN", "rpt.export.run", nil)
	matrixCall(t, fx, router, unitReader, exports+"/request", request("test.synthetic_rows", 1), 403, "FORBIDDEN", "rpt.export.run", nil)
	// rpt.export.run never implies the kind's data permission: refused in the
	// request transaction, nothing written (matrixCall compares the snapshot).
	matrixCall(t, fx, router, reader, exports+"/request", request("test.synthetic_plan_rows", 1), 403, "FORBIDDEN", "subs.plan.read", nil)
	stale := request("test.synthetic_rows", 1)
	if _, err := fx.f.Runtime.Exec(t.Context(), `UPDATE company_web_sessions SET authenticated_at=authenticated_at-interval '20 minutes',created_at=created_at-interval '20 minutes',expires_at=expires_at-interval '20 minutes' WHERE id=$1`, reader.session); err != nil {
		t.Fatal(err)
	}
	matrixCall(t, fx, router, reader, exports+"/request", stale, 401, "FRESH_AUTH_REQUIRED", "", nil)
	if _, err := fx.f.Runtime.Exec(t.Context(), `UPDATE company_web_sessions SET authenticated_at=authenticated_at+interval '20 minutes',created_at=created_at+interval '20 minutes',expires_at=expires_at+interval '20 minutes' WHERE id=$1`, reader.session); err != nil {
		t.Fatal(err)
	}

	// The union of FLEET_MANAGER and FINANCE holds both; losing only the data
	// permission before the worker attempt fails the job closed.
	finance := auditorAddRole(t, fx, dual, "FINANCE")
	lost := accepted(dual, request("test.synthetic_plan_rows", 1))
	auditorEndRole(t, fx, finance)
	run()
	if current, failure, object := state(lost); current != "FAILED" || failure != "EXPORT_RIGHTS_LOST" || object {
		t.Fatal("worker produced without the kind's data permission", current, failure)
	}
	// Losing the data permission after READY closes access and content.
	finance = auditorAddRole(t, fx, dual, "FINANCE")
	ready := accepted(dual, request("test.synthetic_plan_rows", 2))
	run()
	if current, _, _ := state(ready); current != "READY" {
		t.Fatal("export with both permissions not published", current)
	}
	capability := matrixCall(t, fx, router, dual, exports+"/"+ready+"/access", map[string]any{}, 200, "", "", nil)["capability"].(string)
	auditorEndRole(t, fx, finance)
	matrixCall(t, fx, router, dual, exports+"/"+ready+"/access", map[string]any{}, 403, "FORBIDDEN", "subs.plan.read", nil)
	matrixCall(t, fx, router, dual, exports+"/"+ready+"/content", map[string]any{"capability": capability}, 403, "FORBIDDEN", "subs.plan.read", nil)
	if read := matrixCall(t, fx, router, dual, exports+"/"+ready+"/read", map[string]any{}, 200, "", "", nil); read["state"] != "READY" {
		t.Fatal("job metadata needs rpt.export.run only", read["state"])
	}
	auditorAddRole(t, fx, dual, "FINANCE")
	content := matrixCall(t, fx, router, dual, exports+"/"+ready+"/content", map[string]any{"capability": capability}, 200, "", "", nil)
	if raw, err := base64.StdEncoding.DecodeString(content["content_base64"].(string)); err != nil || string(raw) != "row_id,value_centavos\n1,100\n2,200\n" {
		t.Fatal("restored permission did not serve the exact file", err)
	}
	var issued, served int
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT count(*) FILTER(WHERE stage='ISSUED'),count(*) FILTER(WHERE stage='SERVED') FROM org_sensitive_access_events WHERE category='EXPORT_FILE' AND membership_id=$1`, dual.member).Scan(&issued, &served); err != nil || issued != 1 || served != 1 {
		t.Fatal("refused delivery was recorded", issued, served)
	}

	// The role revoked between request and worker run: fails closed.
	gone := accepted(revoked, request("test.synthetic_rows", 1))
	matrixAssign(t, fx, revoked, "FLEET_MANAGER", "ORG", "NONE")
	run()
	if current, failure, object := state(gone); current != "FAILED" || failure != "EXPORT_RIGHTS_LOST" || object {
		t.Fatal("export of a revoked role processed", current, failure)
	}
	matrixCall(t, fx, router, revoked, exports+"/"+gone+"/read", map[string]any{}, 403, "FORBIDDEN", "rpt.export.run", nil)

	// B-BR-EMP-250: broad read authority never reaches document bytes.
	document, _ := auditorStoredDocument(t, fx, router, owner)
	matrixCall(t, fx, router, supervisor, base+"/documents/"+document+"/content/access", map[string]any{}, 403, "FORBIDDEN", "doc.document.view_content", nil)
	matrixCall(t, fx, router, unitReader, base+"/documents/"+document+"/content/access", map[string]any{}, 403, "FORBIDDEN", "doc.document.view_content", nil)
	matrixCall(t, fx, router, reader, base+"/documents/"+document+"/content/access", map[string]any{}, 200, "", "", nil)
	var supervisorRecords, readerRecords int
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT count(*) FILTER(WHERE membership_id=$2),count(*) FILTER(WHERE membership_id=$3) FROM org_sensitive_access_events WHERE org_id=$1 AND category='DOCUMENT_CONTENT'`, org, supervisor.member, reader.member).Scan(&supervisorRecords, &readerRecords); err != nil || supervisorRecords != 0 || readerRecords != 1 {
		t.Fatal("document content access not recorded exactly for its holder", supervisorRecords, readerRecords)
	}
}

// B-BR-EMP-867, BUC-EMP-429: the complete export stays with owners and
// administrators, whatever else a member may read, and every owner is told.
func TestCompleteExportStaysWithOwnersAndAdministrators(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	fx := devicesFixture(t)
	router, dispatcher := auditorRouter(t, fx)
	base := "/v1/orgs/" + fx.scope.OrgID().String()
	exports := base + "/reports/exports"
	owner, admin, auditor, dual := matrixNewPerson(t, fx, router), matrixNewPerson(t, fx, router), matrixNewPerson(t, fx, router), matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	matrixAssign(t, fx, admin, "ADMIN", "ORG", "ACTIVE")
	matrixAssign(t, fx, auditor, "AUDITOR", "ORG", "ACTIVE")
	// FINANCE brings rpt.export.run and AUDITOR brings audit.event.read.
	matrixAssign(t, fx, dual, "AUDITOR", "ORG", "ACTIVE")
	auditorAddRole(t, fx, dual, "FINANCE")
	request := func() map[string]any {
		return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": "org.full_export.zip", "parameters": map[string]any{}}
	}
	accepted := func(p matrixPerson, body map[string]any) string {
		t.Helper()
		return matrixCall(t, fx, router, p, exports+"/request", body, 202, "", "", nil)["export"].(map[string]any)["export_id"].(string)
	}
	run := func(export, state, failure string) {
		t.Helper()
		if found, err := dispatcher.RunOnce(t.Context()); err != nil || !found {
			t.Fatal("complete export not dispatched", err)
		}
		var current, code string
		if err := fx.f.Admin.QueryRow(t.Context(), `SELECT state,COALESCE(failure_code,'') FROM org_export_jobs WHERE id=$1`, export).Scan(&current, &code); err != nil || current != state || code != failure {
			t.Fatal("complete export outcome", current, code, err)
		}
	}
	told := func(p matrixPerson) int {
		t.Helper()
		items := matrixCall(t, fx, router, p, base+"/memberships/"+p.member+"/notifications/self/list", map[string]any{"limit": 20, "unread_only": false}, 200, "", "", nil)["notices"].([]any)
		n := 0
		for _, item := range items {
			if notice := item.(map[string]any); notice["kind"] == "rpt.full_export.requested" {
				if len(notice["params"].(map[string]any)) != 0 || notice["link_path"] != nil {
					t.Fatal("the notice carries more than the fact", notice)
				}
				n++
			}
		}
		return n
	}

	first := request()
	for i, p := range []matrixPerson{owner, admin} {
		body := request()
		if i == 0 {
			body = first
		}
		export := accepted(p, body)
		run(export, "READY", "")
		capability := matrixCall(t, fx, router, p, exports+"/"+export+"/access", map[string]any{}, 200, "", "", nil)["capability"].(string)
		content := matrixCall(t, fx, router, p, exports+"/"+export+"/content", map[string]any{"capability": capability}, 200, "", "", nil)
		if raw, err := base64.StdEncoding.DecodeString(content["content_base64"].(string)); err != nil || !bytes.HasPrefix(raw, []byte("PK")) {
			t.Fatal("complete export not delivered", err)
		}
		if told(owner) != i+1 || told(admin) != 0 {
			t.Fatal("owners told of each request", told(owner), told(admin))
		}
	}
	accepted(owner, first)
	if told(owner) != 2 {
		t.Fatal("a repeated request told the owners again")
	}

	matrixCall(t, fx, router, auditor, exports+"/request", request(), 403, "FORBIDDEN", "rpt.export.run", nil)
	matrixCall(t, fx, router, dual, exports+"/request", request(), 403, "FORBIDDEN", "org.settings.manage", nil)
	if told(owner) != 2 {
		t.Fatal("a refused request told the owners")
	}

	// The right is checked again by the worker and before the file is served.
	role := auditorAddRole(t, fx, dual, "ADMIN")
	lost := accepted(dual, request())
	auditorEndRole(t, fx, role)
	run(lost, "FAILED", "EXPORT_RIGHTS_LOST")
	role = auditorAddRole(t, fx, dual, "ADMIN")
	ready := accepted(dual, request())
	run(ready, "READY", "")
	capability := matrixCall(t, fx, router, dual, exports+"/"+ready+"/access", map[string]any{}, 200, "", "", nil)["capability"].(string)
	auditorEndRole(t, fx, role)
	matrixCall(t, fx, router, dual, exports+"/"+ready+"/access", map[string]any{}, 403, "FORBIDDEN", "org.settings.manage", nil)
	matrixCall(t, fx, router, dual, exports+"/"+ready+"/content", map[string]any{"capability": capability}, 403, "FORBIDDEN", "org.settings.manage", nil)
}

// B-BR-EMP-248/249, EDR-167: the actual export authority on ordinary runtime
// PostGIS fails closed for every input it does not fully prove.
func TestExportDataAuthorityFailsClosed(t *testing.T) {
	fx := devicesFixture(t)
	authority := &orgpg.ExportAuthority{Memberships: fx.store.Memberships, Roles: fx.store.Roles, Capabilities: fx.flags}
	person := func(role, scope string) matrixPerson {
		t.Helper()
		key, err := fx.accounts.CreateKeyAccount(t.Context(), "synauditor"+onboardingID(t)[:8])
		if err != nil {
			t.Fatal(err)
		}
		employee, member := teamDriver(t, fx.legalFixtureState, key.Account.ID)
		p := matrixPerson{account: key.Account.ID, member: member, employee: employee}
		matrixAssign(t, fx, p, role, scope, "ACTIVE")
		return p
	}
	reader, unitReader, other, auditor := person("FLEET_MANAGER", "ORG"), person("FLEET_MANAGER", "UNIT"), person("FINANCE", "ORG"), person("AUDITOR", "ORG")
	actor := func(p matrixPerson) exportapp.Actor {
		return exportapp.Actor{AccountID: p.account, SessionID: onboardingID(t)}
	}
	data := func(scope kernel.OrgScope, a exportapp.Actor, member string, read permissions.Permission) error {
		t.Helper()
		var result error
		if err := database.WithOrgTx(t.Context(), fx.f.Runtime, fx.scope, func(tx pgx.Tx) error {
			result = authority.CheckDataTx(t.Context(), tx, scope, a, member, read)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return result
	}
	requester := func(p matrixPerson, kind string, read permissions.Permission) error {
		t.Helper()
		var result error
		if err := database.WithOrgTx(t.Context(), fx.f.Runtime, fx.scope, func(tx pgx.Tx) error {
			result = authority.CheckRequesterTx(t.Context(), tx, fx.scope, exportapp.Requester{AccountID: p.account, MembershipID: p.member}, kind, read)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return result
	}
	denied := func(err error, key permissions.Permission) bool {
		var denial *permissions.PermissionDenial
		return errors.As(err, &denial) && denial.Permission() == key
	}
	if err := data(fx.scope, actor(reader), reader.member, "exp.expense.read"); err != nil {
		t.Fatal("documented read refused", err)
	}
	if err := data(fx.scope, actor(reader), reader.member, "subs.plan.read"); !denied(err, "subs.plan.read") {
		t.Fatal("undocumented data permission admitted", err)
	}
	// A structural grant never covers an organization-level export.
	if err := data(fx.scope, actor(unitReader), unitReader.member, "exp.expense.read"); !denied(err, "exp.expense.read") {
		t.Fatal("UNIT-scoped read covered an organization export", err)
	}
	for name, read := range map[string]permissions.Permission{"content": "doc.document.view_content", "export": "rpt.export.run", "track": "gps.track.read", "write": "fleet.asset.manage", "unknown": "invented.record.read"} {
		if err := data(fx.scope, actor(reader), reader.member, read); !errors.Is(err, exportapp.ErrUnavailable) {
			t.Fatal("non-data permission checked as export data:", name, err)
		}
	}
	if err := data(fx.scope, actor(reader), other.member, "exp.expense.read"); !errors.Is(err, access.ErrNoMembership) {
		t.Fatal("borrowed membership admitted", err)
	}
	if err := data(fx.scope, exportapp.Actor{}, reader.member, "exp.expense.read"); !errors.Is(err, exportapp.ErrUnauthenticated) {
		t.Fatal("missing actor admitted", err)
	}
	foreignID, err := kernel.ParseOrgID(onboardingID(t))
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := kernel.NewOrgScope(foreignID)
	if err != nil {
		t.Fatal(err)
	}
	if err := data(foreign, actor(reader), reader.member, "exp.expense.read"); !errors.Is(err, exportapp.ErrUnavailable) {
		t.Fatal("transaction of another organization admitted", err)
	}
	if err := requester(reader, "test.synthetic_rows", "exp.expense.read"); err != nil {
		t.Fatal("requester with both permissions refused", err)
	}
	if err := requester(reader, "test.synthetic_plan_rows", "subs.plan.read"); !errors.Is(err, exportapp.ErrRightsLost) {
		t.Fatal("requester without the data permission kept its rights", err)
	}
	if err := requester(reader, "test.synthetic_rows", "doc.document.view_content"); !errors.Is(err, exportapp.ErrUnavailable) {
		t.Fatal("content permission re-checked as export data", err)
	}
	if err := requester(unitReader, "test.synthetic_rows", "exp.expense.read"); !errors.Is(err, exportapp.ErrRightsLost) {
		t.Fatal("UNIT-scoped requester kept organization export rights", err)
	}
	// The complete export's second permission is checked like the read one, and
	// an auditor holds neither rpt.export.run nor any data permission but its own.
	for _, p := range []matrixPerson{reader, other, auditor} {
		if err := data(fx.scope, actor(p), p.member, "org.settings.manage"); !denied(err, "org.settings.manage") {
			t.Fatal("second permission of the complete export admitted", err)
		}
		if err := requester(p, "org.full_export.zip", "org.settings.manage"); !errors.Is(err, exportapp.ErrRightsLost) {
			t.Fatal("requester without the second permission kept its rights", err)
		}
	}
	if err := data(fx.scope, actor(auditor), auditor.member, "exp.expense.read"); !denied(err, "exp.expense.read") {
		t.Fatal("auditor reads company data", err)
	}
	if err := requester(auditor, "org.full_export.zip", "audit.event.read"); !errors.Is(err, exportapp.ErrRightsLost) {
		t.Fatal("auditor kept the export right", err)
	}
	if err := unitSchemaExec(t, fx.legalFixtureState, `UPDATE org_memberships SET state='SUSPENDED',suspension_origin='MANAGER',revision=revision+1 WHERE org_id=$1 AND id=$2`, fx.scope.OrgID().String(), reader.member); err != nil {
		t.Fatal(err)
	}
	if err := data(fx.scope, actor(reader), reader.member, "exp.expense.read"); !errors.Is(err, access.ErrNoMembership) {
		t.Fatal("suspended membership admitted", err)
	}
	if err := requester(reader, "test.synthetic_rows", "exp.expense.read"); !errors.Is(err, exportapp.ErrRightsLost) {
		t.Fatal("suspended requester kept its rights", err)
	}
}
