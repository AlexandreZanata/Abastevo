//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	account "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	accountdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
	cap "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// BUC-EMP-366 through the actual composed company-cookie entry: the unit a
// member covers follows the asset, the destination is not asked for authority
// and refusals never disclose a foreign record.
func TestFleetTransfersThroughComposedCompanyHTTP(t *testing.T) {
	fx := legalFixture(t)
	grantCostCentreTables(t, fx)
	_ = reservationStore(t, fx)
	_ = meterStore(t, fx)
	role := pgx.Identifier{fx.f.RuntimeRole}.Sanitize()
	if _, err := fx.f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT,UPDATE ON identity_rate_windows TO "+role+"; GRANT SELECT ON org_work_orders,org_work_order_past_holds,org_maintenance_plans,org_maintenance_occurrences TO "+role+";GRANT SELECT,INSERT,UPDATE ON org_asset_transfers TO "+role+";GRANT UPDATE,DELETE ON org_asset_unit_periods,org_asset_cost_centre_periods TO "+role); err != nil {
		t.Fatal(err)
	}
	accounts := &account.Service{Clock: onboardingClock{time.Now().UTC().Truncate(time.Second)}, Store: accountpg.NewPGStore(fx.f.Admin), Hasher: accountdomain.SHA256Hasher{}, IDGen: jobs.NewUUIDv4, TokenGen: accountdomain.GenerateToken, KeyGen: accountdomain.GenerateAccountKey}
	key, err := accounts.CreateKeyAccount(t.Context(), "syntransferhttp")
	if err != nil {
		t.Fatal("synthetic account creation failed")
	}
	auth, err := accounts.LoginWithKey(t.Context(), key.Key)
	if err != nil {
		t.Fatal("synthetic account login failed")
	}
	const origin = "https://company.example.invalid"
	router := chi.NewRouter()
	if err := enterprisesuite.Register(router, enterprisesuite.Options{Enabled: true, Origin: origin, CursorSecret: bytes.Repeat([]byte{7}, 32), Pool: fx.f.Runtime, Accounts: accounts}); err != nil {
		t.Fatal("actual transfer composition failed", err)
	}
	var cookie *http.Cookie
	csrf, requests := "", 0
	call := func(label, path string, body any, want int) map[string]any {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, origin+path, bytes.NewReader(raw))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			r.AddCookie(cookie)
			r.Header.Set("X-CSRF", csrf)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		requests++
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("ETag") != "" {
			t.Fatalf("%s: private transfer HTTP got %d want %d: %s", label, w.Code, want, w.Body.String())
		}
		if w.Code >= 400 && strings.Contains(w.Body.String(), "Synthetic") {
			t.Fatal("private transfer content entered refusal")
		}
		var result map[string]any
		if json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatal("invalid private transfer response")
		}
		if path == "/v1/org-access/session/login" && want == 200 {
			cookie = w.Result().Cookies()[0]
			csrf = result["csrf_token"].(string)
		}
		return result
	}
	code := func(v map[string]any) string { return v["error"].(map[string]any)["code"].(string) }
	login := func(familyID, token string) {
		cookie, csrf = nil, ""
		call("company login", "/v1/org-access/session/login", map[string]any{"family_id": familyID, "access_token": token}, 200)
	}
	login(auth.Session.FamilyID, auth.Session.AccessToken)
	createOrg := func() map[string]any {
		t.Helper()
		result := call("organization creation", "/v1/org-access/organizations/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "name": "Synthetic transfer organization", "time_zone": "America/Cuiaba", "kinds": []string{"OTHER"}, "unit_name": "Synthetic Norte", "terms": map[string]any{"version": d.SyntheticTermsVersion, "digest": d.SyntheticTermsDigest, "accepted": true}}, 201)
		id := result["organization_id"].(string)
		if _, err := fx.flags.Set(t.Context(), scopeFor(t, id), cap.Actor{AccountID: auth.Account.ID}, cap.Change{OperationID: onboardingID(t), Capability: "organizations", Enabled: true}); err != nil {
			t.Fatal(err)
		}
		call("organization activation", "/v1/orgs/"+id+"/organization/activate", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 200)
		return result
	}
	organization, other := createOrg(), createOrg()
	org, otherOrg := organization["organization_id"].(string), other["organization_id"].(string)
	inScope := func(scope string, sql string, args ...any) error {
		return database.WithOrgTx(t.Context(), fx.f.Runtime, scopeFor(t, scope), func(tx pgx.Tx) error { _, err := tx.Exec(t.Context(), sql, args...); return err })
	}
	norte, sul := organization["unit_id"].(string), onboardingID(t)
	if err := inScope(org, `INSERT INTO org_units(org_id,id,name,code,time_zone,state) VALUES($1,$2,'Synthetic Sul','SUL','UTC','ACTIVE')`, org, sul); err != nil {
		t.Fatal(err)
	}
	base, otherBase := "/v1/orgs/"+org+"/fleet/assets", "/v1/orgs/"+otherOrg+"/fleet/assets"
	asset := func(prefix, unit, plate string) string {
		t.Helper()
		created := call("draft", prefix+"/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": "IMPLEMENT", "name": "Synthetic attached implement", "plate": plate, "usage_basis": "HOURS", "category": map[string]any{"new_label": "Synthetic transfer category"}, "unit_id": unit}, 201)
		id := created["asset_id"].(string)
		call("activate", prefix+"/"+id+"/activate", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 200)
		return id
	}
	moving := asset(base, norte, "TRF1A23")
	foreign := asset(otherBase, other["unit_id"].(string), "TRF1A23")
	type person struct{ family, token, employee, member string }
	member := func(roleName, scopeType, target string) person {
		t.Helper()
		key, err := accounts.CreateKeyAccount(t.Context(), "syntrf"+strings.ToLower(roleName[:3])+onboardingID(t)[:6])
		if err != nil {
			t.Fatal(err)
		}
		login, err := accounts.LoginWithKey(t.Context(), key.Key)
		if err != nil {
			t.Fatal(err)
		}
		membership, employee := onboardingID(t), onboardingID(t)
		if scopeType == "SELF" {
			target = membership
		}
		for _, statement := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO org_employee_identities(org_id,id,state)VALUES($1,$2,'ACTIVE')`, []any{org, employee}},
			{`INSERT INTO org_memberships(org_id,id,employee_id,account_id,access_model,state)VALUES($1,$2,$3,$4,'EXISTING_ACCOUNT','INVITED')`, []any{org, membership, employee, login.Account.ID}},
			{`INSERT INTO org_role_assignments(org_id,id,membership_id,role,scope_type,scope_target,valid_from,assigned_by,reason)VALUES($1,$2,$3,$4,$5,$6,clock_timestamp()-interval '1 minute',$7,'Synthetic transfer member')`, []any{org, onboardingID(t), membership, roleName, scopeType, target, organization["membership_id"]}},
			{`UPDATE org_memberships SET state='ACTIVE',revision=revision+1 WHERE org_id=$1 AND id=$2`, []any{org, membership}},
		} {
			if err := inScope(org, statement.sql, statement.args...); err != nil {
				t.Fatal(roleName, "synthetic membership setup failed", err)
			}
		}
		return person{login.Session.FamilyID, login.Session.AccessToken, employee, membership}
	}
	norteFleet, sulFleet := member("FLEET_MANAGER", "UNIT", norte), member("FLEET_MANAGER", "UNIT", sul)
	path := base + "/" + moving + "/transfers/"
	body := func(unit, expected string) map[string]any {
		return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "unit_id": unit, "cost_centre_id": "", "reason": "Synthetic move", "expected_transfer_id": expected}
	}
	unitOf := func(label string, want int) any {
		t.Helper()
		return call(label, base+"/"+moving+"/read", map[string]any{}, want)["unit_id"]
	}
	login(sulFleet.family, sulFleet.token)
	if c := code(call("manager of the destination", path+"create", body(sul, ""), 403)); c != "FORBIDDEN" {
		t.Fatal("destination authority moved the asset", c)
	}
	login(norteFleet.family, norteFleet.token)
	for _, missing := range []string{"cost_centre_id", "expected_transfer_id"} {
		partial := body(sul, "")
		delete(partial, missing)
		if c := code(call("without "+missing, path+"create", partial, 422)); c != "VALIDATION_FAILED" {
			t.Fatal(missing, c)
		}
	}
	if c := code(call("foreign destination", path+"create", body(other["unit_id"].(string), ""), 422)); c != "VALIDATION_FAILED" {
		t.Fatal("foreign unit", c)
	}
	call("caller-selected state", path+"create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "unit_id": sul, "cost_centre_id": "", "reason": "x", "expected_transfer_id": "", "state": "APPLIED"}, 400)
	call("foreign asset hidden", base+"/"+foreign+"/transfers/create", body(sul, ""), 404)
	// Scheduled, listed, withdrawn by the member who covers the current unit.
	scheduled := body(sul, "")
	scheduled["effective_at"] = time.Now().UTC().Add(time.Hour).Truncate(time.Second).Format(time.RFC3339Nano)
	plan := call("schedule", path+"create", scheduled, 201)
	if plan["effective_at"] != scheduled["effective_at"] || plan["replayed"] != false || unitOf("before the instant", 200) != norte {
		t.Fatal("scheduled transfer", plan)
	}
	items := call("scheduled list", path+"list", map[string]any{"limit": 10}, 200)["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["state"] != "SCHEDULED" || items[0].(map[string]any)["cost_centre_id"] != nil {
		t.Fatal("scheduled item", items)
	}
	if c := code(call("stale screen", path+"create", body(sul, ""), 409)); c != "CONFLICT" {
		t.Fatal("stale", c)
	}
	cancel := path + plan["transfer_id"].(string) + "/cancel"
	call("empty withdrawal reason", cancel, map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "reason": ""}, 422)
	call("unknown transfer", path+onboardingID(t)+"/cancel", map[string]any{"schema_version": 1, "operation_id": onboardingID(t)}, 404)
	withdrawal := map[string]any{"schema_version": 1, "operation_id": onboardingID(t)}
	call("withdraw", cancel, withdrawal, 200)
	if again := call("withdraw replay", cancel, withdrawal, 200); again["replayed"] != true {
		t.Fatal("withdrawal replay", again)
	}
	if c := code(call("withdraw twice", cancel, map[string]any{"schema_version": 1, "operation_id": onboardingID(t)}, 409)); c != "CONFLICT" {
		t.Fatal("second withdrawal", c)
	}
	// The move ends the author's coverage and starts the other manager's.
	move := body(sul, "")
	call("move", path+"create", move, 201)
	unitOf("author after the move", 403)
	if c := code(call("author repeats after the move", path+"create", move, 403)); c != "FORBIDDEN" {
		t.Fatal("author kept authority", c)
	}
	login(sulFleet.family, sulFleet.token)
	if unitOf("new manager", 200) != sul {
		t.Fatal("asset did not move")
	}
	page := call("new manager list", path+"list", map[string]any{"limit": 1}, 200)
	if first := page["items"].([]any)[0].(map[string]any); first["state"] != "APPLIED" || first["transfer_id"] != move["operation_id"] || page["next_cursor"] == "" {
		t.Fatal("transfer page", page)
	}
	page = call("older page", path+"list", map[string]any{"limit": 1, "cursor": page["next_cursor"]}, 200)
	if older := page["items"].([]any)[0].(map[string]any); older["state"] != "CANCELLED" || page["next_cursor"] != "" {
		t.Fatal("older transfer page", page)
	}
	t.Logf("actual private transfer HTTP request assertions: %d", requests)
}
