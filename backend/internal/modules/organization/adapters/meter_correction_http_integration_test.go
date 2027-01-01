//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"fmt"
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

// EMP-METER-004 "Done when": example B end to end through the actual composed
// company routes, with the DRIVER, the supervisor of another unit and another
// organization refused, and the history showing the chain.
func TestMeterCorrectionExampleBThroughComposedCompanyHTTP(t *testing.T) {
	// The deployed role: the decision's approved-parent port reads the current
	// fueling review (000315) and the trips that carry the reading.
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	fx := legalFixture(t)
	_ = assignmentStore(t, fx)
	_ = meterStore(t, fx)
	accounts := &account.Service{Clock: onboardingClock{time.Now().UTC().Truncate(time.Second)}, Store: accountpg.NewPGStore(fx.f.Admin), Hasher: accountdomain.SHA256Hasher{}, IDGen: jobs.NewUUIDv4, TokenGen: accountdomain.GenerateToken, KeyGen: accountdomain.GenerateAccountKey}
	key, err := accounts.CreateKeyAccount(t.Context(), "synmetercorrection")
	if err != nil {
		t.Fatal(err)
	}
	auth, err := accounts.LoginWithKey(t.Context(), key.Key)
	if err != nil {
		t.Fatal(err)
	}
	const origin = "https://company.example.invalid"
	router := chi.NewRouter()
	if err := enterprisesuite.Register(router, enterprisesuite.Options{Enabled: true, Origin: origin, CursorSecret: bytes.Repeat([]byte{7}, 32), Pool: fx.f.Runtime, Accounts: accounts}); err != nil {
		t.Fatal("actual meter correction composition failed", err)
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
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: got %d want %d: %s", label, w.Code, want, w.Body.String())
		}
		if w.Code >= 400 && (strings.Contains(w.Body.String(), "Synthetic") || strings.Contains(w.Body.String(), "Dígitos")) {
			t.Fatal("private reading content entered a refusal")
		}
		var result map[string]any
		if json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatal("invalid response")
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
		result := call("organization creation", "/v1/org-access/organizations/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "name": "Synthetic correction organization", "time_zone": "America/Cuiaba", "kinds": []string{"OTHER"}, "unit_name": "Synthetic Norte", "terms": map[string]any{"version": d.SyntheticTermsVersion, "digest": d.SyntheticTermsDigest, "accepted": true}}, 201)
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
	base := "/v1/orgs/" + org + "/fleet/assets"
	created := call("draft", base+"/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": "IMPLEMENT", "name": "Synthetic corrected implement", "plate": "COR1A23", "usage_basis": "DISTANCE", "category": map[string]any{"new_label": "Synthetic correction category"}, "unit_id": norte}, 201)
	asset := created["asset_id"].(string)
	opening := time.Now().UTC().Truncate(time.Second).Add(-10 * 24 * time.Hour)
	installed := call("install", base+"/"+asset+"/meters/install", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1, "opening_reading_id": onboardingID(t), "kind": "ODOMETER",
		"label": "Synthetic corrected odometer", "opening_value": "183000000", "method": "TYPED", "occurred_at": opening.Format(time.RFC3339Nano), "entry_zone": "America/Cuiaba", "device_offset_seconds": -14400}, 201)
	meterID := installed["meter_id"].(string)
	segment := installed["segment_id"].(string)
	call("activate", base+"/"+asset+"/activate", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 2}, 200)
	// Field readings as the signed intake classifies them (METER-003), written
	// through the real observation and history guards.
	var session string
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT id::text FROM company_web_sessions WHERE account_id=$1 ORDER BY created_at DESC LIMIT 1`, auth.Account.ID).Scan(&session); err != nil {
		t.Fatal(err)
	}
	seed := func(value int64, at time.Duration, state, flags string) string {
		t.Helper()
		id, op := onboardingID(t), onboardingID(t)
		if err := inScope(org, `INSERT INTO org_meter_readings(org_id,id,meter_id,segment_id,value,occurred_at,occurred_submicro,entry_zone,device_offset_seconds,author_membership_id,capture_kind,web_session_id,operation_id,request_hash,origin,method,state)
VALUES($1,$2,$3,$4,$5,$6,0,'America/Cuiaba',-14400,$7,'WEB_SESSION',$8,$9,repeat('a',64),'FUELING','TYPED',$10)`, org, id, meterID, segment, value, opening.Add(at), organization["membership_id"], session, op, state); err != nil {
			t.Fatal(err)
		}
		if err := inScope(org, `INSERT INTO org_meter_reading_states(org_id,meter_id,reading_id,revision,state,flags,cause,operation_id) VALUES($1,$2,$3,1,$4,COALESCE(string_to_array(NULLIF($5,''),'+'),'{}'),'INTAKE',$6)`, org, meterID, id, state, flags, op); err != nil {
			t.Fatal(err)
		}
		return id
	}
	seed(183_400_000, 47*time.Hour, "VALID", "")
	if call("short sample", base+"/"+asset+"/meters/"+meterID+"/latest", map[string]any{}, 200)["service_window"] != nil {
		t.Fatal("forecast used less than seven days of history")
	}
	r2 := seed(183_932_000, 7*24*time.Hour, "VALID", "")
	r4 := seed(148_190_000, 8*24*time.Hour, "SUSPECT", "READING_BELOW_PREVIOUS")
	readings := base + "/" + asset + "/meters/" + meterID + "/readings"
	suspects := call("suspect list", readings+"/suspect/list", map[string]any{"limit": 10}, 200)
	items := suspects["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["id"] != r4 || items[0].(map[string]any)["previous_reading_id"] != r2 || items[0].(map[string]any)["flags"].([]any)[0] != "READING_BELOW_PREVIOUS" {
		t.Fatal("suspect list", suspects)
	}
	// B-BR-EMP-699: the neighbours come with their values and instants.
	if near, ok := items[0].(map[string]any)["previous_valid"].(map[string]any); !ok || near["id"] != r2 || near["value"] != "183932000" || near["occurred_at"] == "" || items[0].(map[string]any)["next_valid"] != nil {
		t.Fatal("suspect neighbours", suspects)
	}
	// Members: a DRIVER (SELF), a SUPERVISOR of the Norte unit and one of Sul.
	type person struct{ family, token, member string }
	member := func(roleName, scopeType, target string) person {
		t.Helper()
		key, err := accounts.CreateKeyAccount(t.Context(), "synmcr"+strings.ToLower(roleName[:3])+onboardingID(t)[:6])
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
			{`INSERT INTO org_role_assignments(org_id,id,membership_id,role,scope_type,scope_target,valid_from,assigned_by,reason)VALUES($1,$2,$3,$4,$5,$6,clock_timestamp()-interval '1 minute',$7,'Synthetic correction member')`, []any{org, onboardingID(t), membership, roleName, scopeType, target, organization["membership_id"]}},
			{`UPDATE org_memberships SET state='ACTIVE',revision=revision+1 WHERE org_id=$1 AND id=$2`, []any{org, membership}},
		} {
			if err := inScope(org, statement.sql, statement.args...); err != nil {
				t.Fatal(roleName, err)
			}
		}
		return person{login.Session.FamilyID, login.Session.AccessToken, membership}
	}
	driver, norteSupervisor, sulSupervisor := member("DRIVER", "SELF", ""), member("SUPERVISOR", "UNIT", norte), member("SUPERVISOR", "UNIT", sul)
	correction := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1, "decision": "SUPERSEDE", "reason": "Dígitos trocados", "kind": "ODOMETER", "value": "184190000"}
	login(driver.family, driver.token)
	if c := code(call("driver decides", readings+"/"+r4+"/decide", correction, 403)); c != "FORBIDDEN" {
		t.Fatal("DRIVER decision", c)
	}
	call("driver reads unassigned history", readings+"/list", map[string]any{}, 403)
	login(sulSupervisor.family, sulSupervisor.token)
	if c := code(call("supervisor of another unit decides", readings+"/"+r4+"/decide", correction, 403)); c != "FORBIDDEN" {
		t.Fatal("other-unit supervisor decision", c)
	}
	login(norteSupervisor.family, norteSupervisor.token)
	call("another organization's path", "/v1/orgs/"+otherOrg+"/fleet/assets/"+asset+"/meters/"+meterID+"/readings/"+r4+"/decide", correction, 404)
	missing := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1, "decision": "VOID", "reason": ""}
	if c := code(call("missing reason", readings+"/"+r4+"/decide", missing, 422)); c != "VALIDATION_FAILED" {
		t.Fatal("missing reason", c)
	}
	last := func() map[string]any {
		return call("latest", base+"/"+asset+"/meters/"+meterID+"/latest", map[string]any{}, 200)
	}
	before := last()["service_window"].(map[string]any)
	if before["from_m"] != "183000000" || before["to_m"] != "183932000" {
		t.Fatal("suspect reading affected service estimate", before)
	}
	decided := call("supervisor corrects", readings+"/"+r4+"/decide", correction, 200)
	reading, replacement := decided["reading"].(map[string]any), decided["replacement"].(map[string]any)
	if decided["replayed"] != false || reading["state"] != "VOIDED" || reading["revision"] != float64(2) || replacement["state"] != "VALID" || decided["decision"] != "SUPERSEDE" {
		t.Fatal("example B correction", decided)
	}
	if again := call("replay", readings+"/"+r4+"/decide", correction, 200); again["replayed"] != true || again["replacement"].(map[string]any)["reading_id"] != replacement["reading_id"] {
		t.Fatal("replay", again)
	}
	second := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 2, "decision": "SUPERSEDE", "reason": "Second correction", "kind": "ODOMETER", "value": "184190001"}
	if c := code(call("second correction", readings+"/"+r4+"/decide", second, 409)); c != "READING_ALREADY_SUPERSEDED" {
		t.Fatal("second correction", c)
	}
	history := call("history", readings+"/list", map[string]any{"limit": 10}, 200)
	chain := map[string]map[string]any{}
	for _, item := range history["items"].([]any) {
		v := item.(map[string]any)
		chain[v["id"].(string)] = v
	}
	if len(chain) != 5 || chain[r4]["state"] != "VOIDED" || chain[r4]["recorded_state"] != "SUSPECT" || chain[r4]["superseded_by"] != replacement["reading_id"] || chain[r4]["reason"] != "Dígitos trocados" || chain[replacement["reading_id"].(string)]["supersedes"] != r4 {
		t.Fatal("history chain", history)
	}
	near := func(id, side string) any {
		if v, ok := chain[id][side].(map[string]any); ok {
			return v["id"]
		}
		return nil
	}
	if fixed := replacement["reading_id"].(string); near(r4, "previous_valid") != r2 || near(r2, "next_valid") != fixed || near(fixed, "previous_valid") != r2 || near(fixed, "next_valid") != nil || chain[r2]["next_valid"].(map[string]any)["value"] != "184190000" {
		t.Fatal("history neighbours", history)
	}
	after := last()
	window := after["service_window"].(map[string]any)
	if window["from_m"] != "183000000" || window["to_m"] != "184190000" || window["end_day"] == before["end_day"] {
		t.Fatal("service estimate not corrected", window)
	}
	latest := after["latest"].(map[string]any)
	if latest["id"] != replacement["reading_id"] || latest["value"] != "184190000" {
		t.Fatal("the correction is not the current value", latest)
	}
	login(auth.Session.FamilyID, auth.Session.AccessToken)
	path := "/v1/orgs/" + org + "/maintenance/plans/save"
	plan := call("service plan", path, map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "SAVE", "asset_id": asset,
		"name": "Synthetic inspection", "distance_interval_m": 10000000, "distance_lead_m": 1000000, "baseline_day": before["start_day"],
		"baseline_odometer_m": 183000000, "eval_day": window["end_day"], "current_odometer_m": 184190000, "rebase_rule": "ACTUAL"}, 200)["result"].(map[string]any)
	project := func(w map[string]any, end int64) map[string]any {
		return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "RECOMPUTE", "plan_id": plan["plan_id"], "occurrence_id": plan["occurrence_id"], "revision": 1,
			"service_meter_id": meterID, "reading_revision": w["revision"], "eval_day": w["end_day"], "current_odometer_m": end, "window_start_day": w["start_day"], "window_start_odom": 183000000}
	}
	if window["revision"] == nil || window["revision"] == before["revision"] {
		t.Fatal("meter revision unchanged after correction")
	}
	call("stale projection", path, project(before, 183932000), 409)
	call("mismatched value", path, project(window, 184190001), 409)
	call("current projection", path, project(window, 184190000), 200)
	closed := call("service performed", path, map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "COMPLETE_OCCURRENCE",
		"occurrence_id": plan["occurrence_id"], "revision": 2, "plan_id": plan["plan_id"], "eval_day": window["end_day"], "current_odometer_m": 184190000}, 200)["result"].(map[string]any)
	next := project(window, 184190000)
	next["occurrence_id"] = closed["next_occurrence_id"]
	call("next projection", path, next, 200)
	active := call("active plan", "/v1/orgs/"+org+"/maintenance/plans/list", map[string]any{"asset_id": asset}, 200)["plans"].([]any)[0].(map[string]any)
	// The next service counts from this one, and no reading came after it yet.
	if active["due_odometer_m"] != float64(194190000) || active["remaining_m"] != nil || fmt.Sprint(active["insufficient_triggers"]) != "[DISTANCE]" {
		t.Fatal("forecast retained the previous odometer baseline", active)
	}
	t.Logf("actual meter correction HTTP request assertions: %d", requests)
}
