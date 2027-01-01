//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	account "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	accountd "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	orgd "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
	cap "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAccountContextsThroughActualCompanyHTTP(t *testing.T) {
	fx := legalFixture(t)
	if _, e := fx.f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT,UPDATE ON identity_rate_windows TO "+pgx.Identifier{fx.f.RuntimeRole}.Sanitize()); e != nil {
		t.Fatal(e)
	}
	accounts := &account.Service{Clock: onboardingClock{time.Now().UTC().Truncate(time.Second)}, Store: accountpg.NewPGStore(fx.f.Admin), Hasher: accountd.SHA256Hasher{}, IDGen: jobs.NewUUIDv4, TokenGen: accountd.GenerateToken, KeyGen: accountd.GenerateAccountKey}
	key, e := accounts.CreateKeyAccount(t.Context(), "syncontexthttp")
	if e != nil {
		t.Fatal(e)
	}
	auth, e := accounts.LoginWithKey(t.Context(), key.Key)
	if e != nil {
		t.Fatal(e)
	}
	const origin = "https://company.example.invalid"
	router := chi.NewRouter()
	if e := enterprisesuite.Register(router, enterprisesuite.Options{Enabled: true, Origin: origin, CursorSecret: bytes.Repeat([]byte{9}, 32), Pool: fx.f.Runtime, Accounts: accounts}); e != nil {
		t.Fatal(e)
	}
	var cookie *http.Cookie
	csrf := ""
	call := func(path string, body any, want int, edit func(*http.Request)) map[string]any {
		t.Helper()
		raw, e := json.Marshal(body)
		if e != nil {
			t.Fatal(e)
		}
		request := httptest.NewRequest(http.MethodPost, origin+path, bytes.NewReader(raw))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Origin", origin)
		if cookie != nil {
			request.AddCookie(cookie)
			request.Header.Set("X-CSRF", csrf)
		}
		if edit != nil {
			edit(request)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != want || response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("ETag") != "" {
			t.Fatalf("context HTTP policy/status got%d want%d", response.Code, want)
		}
		if response.Code >= 400 && (strings.Contains(response.Body.String(), "Synthetic") || strings.Contains(response.Body.String(), auth.Account.ID) || strings.Contains(response.Body.String(), "org_memberships")) {
			t.Fatal("private context metadata in error")
		}
		var result map[string]any
		if json.Unmarshal(response.Body.Bytes(), &result) != nil {
			t.Fatal("invalid context JSON")
		}
		if path == "/v1/org-access/session/login" && want == 200 {
			cookies := response.Result().Cookies()
			if len(cookies) != 1 {
				t.Fatal("missing context cookie")
			}
			cookie = cookies[0]
			csrf = result["csrf_token"].(string)
		}
		return result
	}
	empty := map[string]any{}
	call("/v1/org-access/contexts/list", empty, 401, nil)
	call("/v1/org-access/session/login", map[string]any{"family_id": auth.Session.FamilyID, "access_token": auth.Session.AccessToken}, 200, nil)
	page := call("/v1/org-access/contexts/list", empty, 200, nil)
	if page["account_id"] != auth.Account.ID || len(page["organizations"].([]any)) != 0 {
		t.Fatal("account context inferred unrelated organization")
	}
	created := call("/v1/org-access/organizations/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "name": "Synthetic Context HTTP", "time_zone": "America/Cuiaba", "kinds": []string{"OTHER"}, "unit_name": "Main", "terms": map[string]any{"version": orgd.SyntheticTermsVersion, "digest": orgd.SyntheticTermsDigest, "accepted": true}}, 201, nil)
	org, member := created["organization_id"].(string), created["membership_id"].(string)
	if _, e := fx.flags.Set(t.Context(), scopeFor(t, org), cap.Actor{AccountID: auth.Account.ID}, cap.Change{OperationID: onboardingID(t), Capability: "organizations", Enabled: true}); e != nil {
		t.Fatal(e)
	}
	page = call("/v1/org-access/contexts/list", map[string]any{"limit": 1}, 200, nil)
	organizations := page["organizations"].([]any)
	if len(organizations) != 1 || organizations[0].(map[string]any)["id"] != org || page["next_after_org_id"] != "" {
		t.Fatal("current own-account context not discovered")
	}
	// EMP-TRIP-005 (B-BR-EMP-380, EDR-244): only the read names the member's own employee record.
	if _, listed := organizations[0].(map[string]any)["employee_id"]; listed {
		t.Fatal("the context list disclosed an employee record")
	}
	var ownEmployee string
	if e := fx.f.Admin.QueryRow(t.Context(), `SELECT employee_id::text FROM org_memberships WHERE org_id=$1 AND id=$2`, org, member).Scan(&ownEmployee); e != nil {
		t.Fatal(e)
	}
	selected := map[string]any{"organization_id": org, "membership_id": member}
	view := call("/v1/org-access/contexts/read", selected, 200, nil)
	// The guide names a Fiscal activity only where the server mounts Fiscal.
	fiscalRoles := func(view map[string]any) (roles []string) {
		for role, rules := range view["role_guide"].(map[string]any) {
			for _, keys := range rules.(map[string]any) {
				if slices.ContainsFunc(keys.([]any), func(key any) bool { return strings.HasPrefix(key.(string), "fiscal.") }) {
					roles = append(roles, role)
				}
			}
		}
		slices.Sort(roles)
		return roles
	}
	if _, ok := view["features"]; ok || len(fiscalRoles(view)) != 0 || strings.Contains(fmt.Sprint(view), "fiscal") {
		t.Fatal("closed Fiscal announced to the panel", fiscalRoles(view))
	}
	// B-BR-FIS-190: the same session behind an open switch learns of Fiscal.
	closed := router
	router = chi.NewRouter()
	if e := enterprisesuite.Register(router, enterprisesuite.Options{Enabled: true, Fiscal: true, Origin: origin, CursorSecret: bytes.Repeat([]byte{9}, 32), Pool: fx.f.Runtime, Accounts: accounts}); e != nil {
		t.Fatal(e)
	}
	open := call("/v1/org-access/contexts/read", selected, 200, nil)
	if fmt.Sprint(open["features"]) != "[fiscal]" || !slices.Equal(fiscalRoles(open), []string{"ADMIN", "FINANCE", "OWNER"}) {
		t.Fatal("open Fiscal is not announced", open["features"], fiscalRoles(open))
	}
	if open["fiscal_document_preparation"] != true || slices.Contains(open["permissions"].([]any), any("fiscal.document.prepare")) {
		t.Fatal("fresh owner must get the dedicated preparation hint")
	}
	// B-BR-FIS-250: an owner reads, approves and exports. Nobody learns of a
	// right to issue or cancel.
	for _, permission := range []string{"fiscal.ledger.manage", "fiscal.ledger.read", "fiscal.document.read", "fiscal.document.approve", "fiscal.document.export"} {
		if !slices.Contains(open["permissions"].([]any), any(permission)) {
			t.Fatal("open Fiscal hides a held permission", permission)
		}
	}
	if text := fmt.Sprint(open); strings.Contains(text, "fiscal.document.issue") || strings.Contains(text, "fiscal.document.cancel") {
		t.Fatal("a closed permission reached the panel")
	}
	router = closed
	if view["account_id"] != auth.Account.ID || view["organization"].(map[string]any)["membership_id"] != member || len(view["invitation_grants"].([]any)) == 0 || view["invitation_validity_days"] != float64(7) {
		t.Fatal("selected context controls")
	}
	for _, permission := range []string{"org.structure.manage", "org.legal_entity.manage", "org.settings.manage", "org.lifecycle.manage", "org.ownership.transfer", "fleet.reservation.manage", "auth.role.assign", "auth.delegation.manage", "idn.membership.manage", "fleet.asset.manage", "fleet.asset.assign",
		"trip.mission.manage", "trip.trip.review", "meter.reading.correct", "fuel.fueling.review", "exp.expense.review", "check.template.manage", "check.incident.manage", "exp.expense.read", "exp.expense.record", "rpt.export.run", "import.batch.run", "fin.period.reopen", "trip.trip.read", "fuel.fueling.read", "integ.connection.manage", "budg.budget.manage", "fleet.supplier.manage", "fin.period.close", "fin.payment.record", "maint.workorder.review", "back.support.approve"} {
		if !slices.Contains(view["permissions"].([]any), any(permission)) {
			t.Fatal("fresh owner is missing a panel control", permission)
		}
	}
	guide, ok := view["role_guide"].(map[string]any)
	if !ok || len(guide) != 10 || guide["STATION_ADMIN"] != nil ||
		!slices.Contains(guide["ADMIN"].(map[string]any)["assigned"].([]any), any("auth.role.assign")) ||
		!slices.Contains(guide["DRIVER"].(map[string]any)["own"].([]any), any("trip.trip.start")) {
		t.Fatal("manager needs the fleet catalog, with scope and own records distinguished")
	}
	// B-BR-EMP-846: the zone that decides the company's today, only on the read.
	var zone string
	if e := fx.f.Admin.QueryRow(t.Context(), `SELECT time_zone FROM organizations WHERE org_id=$1`, org).Scan(&zone); e != nil {
		t.Fatal(e)
	}
	if _, listed := organizations[0].(map[string]any)["time_zone"]; listed || zone == "" || view["time_zone"] != zone {
		t.Fatal("the context read did not name the time zone of the company", zone, view["time_zone"])
	}
	if view["employee_id"] != ownEmployee {
		t.Fatal("the context read did not name the requesting membership's own employee record")
	}
	for _, tc := range []struct {
		edit func(*http.Request)
		want int
	}{{func(r *http.Request) { r.Header.Del("Cookie") }, 401}, {func(r *http.Request) { r.Header.Del("X-CSRF") }, 403}, {func(r *http.Request) { r.Header.Set("Origin", "https://foreign.example.invalid") }, 403}, {func(r *http.Request) { r.Header.Set("Cookie", "__Host-abv_admin=synthetic") }, 401}, {func(r *http.Request) { r.Header.Set("Authorization", "Bearer synthetic") }, 401}, {func(r *http.Request) { r.Header.Set("Signature", "synthetic") }, 401}} {
		call("/v1/org-access/contexts/list", empty, tc.want, tc.edit)
	}
	for _, field := range []string{"account_id", "family_id", "access_token", "roles", "permission", "session_id"} {
		call("/v1/org-access/contexts/list", map[string]any{field: "synthetic"}, 400, nil)
	}
	call("/v1/org-access/contexts/list", map[string]any{"limit": 0}, 400, nil)
	call("/v1/org-access/contexts/list", map[string]any{"after_org_id": "INVALID"}, 400, nil)
	call("/v1/org-access/contexts/list", map[string]any{"after_org_id": strings.Repeat("x", 17*1024)}, 400, nil)
	call("/v1/org-access/contexts/list?limit=1", empty, 400, nil)
	call("/v1/org-access/contexts/read", map[string]any{"organization_id": fx.scope.OrgID().String(), "membership_id": fx.member}, 404, nil)
	call("/v1/org-access/contexts/read", map[string]any{"organization_id": org, "membership_id": onboardingID(t)}, 404, nil)
	if _, e := fx.f.Admin.Exec(t.Context(), `UPDATE company_web_sessions SET authenticated_at=clock_timestamp()-interval '16 minutes',created_at=clock_timestamp()-interval '16 minutes',expires_at=clock_timestamp()+interval '7 hours' WHERE account_id=$1`, auth.Account.ID); e != nil {
		t.Fatal(e)
	}
	view = call("/v1/org-access/contexts/read", selected, 200, nil)
	if _, ok := view["role_guide"]; ok {
		t.Fatal("role guide after loss of fresh proof")
	}
	// A stale proof retains operational expense correction and current employee,
	// document, plan, Data usage and fleet panels and the management,
	// operations and agreement reads; no fresh-only control survives.
	wantReadHints := []any{"idn.employee.read", "doc.document.view_content", "subs.plan.read", "data.usage.read", "fleet.asset.read", "kpi.dashboard.read", "find.finding.read", "audit.event.read", "maint.plan.manage", "maint.workorder.manage", "stock.tank.manage", "stock.movement.record", "gps.location.read_live", "gps.track.read", "gps.geofence.manage", "route.plan.manage", "org.structure.manage", "org.legal_entity.manage", "org.settings.manage", "trip.mission.manage", "trip.trip.review", "fuel.fueling.review", "exp.expense.review", "check.template.manage", "check.incident.manage", "trip.trip.read", "fuel.fueling.read", "integ.connection.manage", "budg.budget.manage", "fleet.supplier.manage", "fin.period.close", "fin.payment.record", "maint.workorder.review", "back.support.approve", "trip.trip.close_for_other", "org.settings.read", "exp.expense.read", "agree.agreement.manage", "agree.authorization.issue", "exp.expense.record"}
	if hints := view["permissions"].([]any); !slices.Equal(hints, wantReadHints) || len(view["invitation_grants"].([]any)) != 0 {
		t.Fatal("stale proof enabled private management", hints)
	}
	if view["employee_id"] != ownEmployee {
		t.Fatal("a stale-proof read lost the member's own employee record")
	}
	if _, e := fx.f.Admin.Exec(t.Context(), `UPDATE account_session_families SET revoked_at=clock_timestamp() WHERE id=$1`, auth.Session.FamilyID); e != nil {
		t.Fatal(e)
	}
	call("/v1/org-access/contexts/list", empty, 401, nil)
}
