//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	adminpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters"
	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	adminapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// The same synthetic import path must supply the batch selected by the company.
// No raw file, source account or transaction identifier may cross to Support.
func supportBatch(t *testing.T, fx deviceFixtureState, router chi.Router, owner matrixPerson) string {
	t.Helper()
	ctx := t.Context()
	org, approval, source, connection, batch := fx.scope.OrgID().String(), onboardingID(t), onboardingID(t), onboardingID(t), onboardingID(t)
	if _, err := fx.f.Admin.Exec(ctx, `INSERT INTO org_capabilities(org_id,capability,enabled) VALUES ($1,'integrations',true) ON CONFLICT (org_id,capability) DO UPDATE SET enabled=true`, org); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.f.Admin.Exec(ctx, `INSERT INTO org_connector_approvals
  (org_id,id,revision,kind,provider_code,resource_id,maximum_bytes,maximum_items,decision,decision_ref,ready_at)
 VALUES ($1,$2,1,'FUEL_CARD_STATEMENT','synthetic-card',$3,4096,3,'APPROVED','synthetic-statement-v1',clock_timestamp())`, org, approval, source); err != nil {
		t.Fatal(err)
	}
	root := "/v1/orgs/" + org + "/integrations/connections/"
	call := func(path string, body any) map[string]any {
		t.Helper()
		return matrixCall(t, fx, router, owner, root+path, body, 200, "", "", nil)
	}
	configured := call("configure", map[string]any{"schema_version": 1, "operation_id": connection, "approval_id": approval, "approval_revision": 1, "label": "Synthetic support"})
	connection = configured["connection"].(map[string]any)["id"].(string)
	call(connection+"/activate", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": configured["connection"].(map[string]any)["revision"]})
	csv := "transaction_id,fueling_id,occurred_at,currency,paid_centavos\n" + onboardingID(t) + ",,2026-11-10T12:00:00Z,BRL,97350\n"
	data := map[string]any{"schema_version": 1, "operation_id": batch, "source_account_id": source, "csv": csv}
	data["preview_token"] = call(connection+"/fuel-card/preview", data)["preview_token"]
	call(connection+"/fuel-card/confirm", data)
	return batch
}
func TestSupportScopedConsentAcrossCompanyAndAdminHTTP(t *testing.T) {
	x, router, owner := budgetHTTP(t)
	fx := x.deviceFixtureState
	ctx := t.Context()
	org := fx.scope.OrgID().String()
	base := "/v1/orgs/" + org + "/support/"
	company := func(path string, body any, status int, code string) map[string]any {
		t.Helper()
		return matrixCall(t, fx, router, owner, base+path, body, status, code, "", nil)
	}
	var loginRole string
	var elevated bool
	if err := fx.f.Runtime.QueryRow(ctx, `SELECT current_user,has_table_privilege('org_support_operator_grants','INSERT, UPDATE, DELETE, TRUNCATE') OR has_table_privilege('org_support_events','UPDATE, DELETE, TRUNCATE')`).Scan(&loginRole, &elevated); err != nil || elevated {
		t.Fatal("unsafe operator binding or audit privileges", err)
	}
	list := func() map[string]any { t.Helper(); return company("list", map[string]any{}, 200, "") }
	if len(list()["items"].([]any)) != 0 {
		t.Fatal("initial support history")
	}
	auditor := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, auditor, "AUDITOR", "ORG", "ACTIVE")
	matrixCall(t, fx, router, auditor, base+"list", map[string]any{}, 403, "FORBIDDEN", "back.support.approve", nil)
	batch := supportBatch(t, fx, router, owner)
	runner := adminpg.NewStore(fx.f.Runtime)
	key := admindomain.KeyPrefix + base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{81}, 32))
	hash := admindomain.HashKey(key)
	service := &adminapp.Service{Store: runner, Keys: []admindomain.ConfiguredKey{{Hash: hash, Fingerprint: admindomain.Fingerprint(hash)}}, Clock: time.Now, NewID: jobs.NewUUIDv4}
	login := func() (adminapp.LoginResult, adminapp.Session) {
		t.Helper()
		credentials, e := service.Login(ctx, key, admindomain.HashKey("synthetic-ip"), "synthetic-request")
		if e != nil {
			t.Fatal(e)
		}
		session, e := service.Authenticate(ctx, credentials.Token)
		if e != nil {
			t.Fatal(e)
		}
		return credentials, session
	}
	credentials, session := login()
	h := &adminhttp.Handler{Service: service, Origin: deviceTestOrigin, ClientIP: func(*http.Request) (string, error) { return "198.51.100.12", nil }}
	admin := chi.NewRouter()
	if err := enterprisesuite.RegisterAdmin(admin, enterprisesuite.Options{Enabled: true, Pool: fx.f.Runtime}, h); err != nil {
		t.Fatal(err)
	}
	send := func(auth adminapp.LoginResult, orgID, action, key string, body any, status int) map[string]any {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, deviceTestOrigin+"/v1/admin/organizations/"+orgID+"/support/"+action, bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", deviceTestOrigin)
		r.Header.Set("X-Admin-CSRF", auth.CSRFToken)
		r.Header.Set("Idempotency-Key", key)
		if auth.Token != "" {
			r.AddCookie(&http.Cookie{Name: "__Host-abv_admin", Value: auth.Token})
		} else {
			r.AddCookie(owner.cookie)
		}
		w := httptest.NewRecorder()
		admin.ServeHTTP(w, r)
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("admin %s got %d cache %q want %d", action, w.Code, w.Header().Get("Cache-Control"), status)
		}
		var out map[string]any
		if json.Unmarshal(w.Body.Bytes(), &out) != nil || (status != 200 && (out["total"] != nil || out["request_id"] != nil)) {
			t.Fatal("diagnostic response boundary")
		}
		return out
	}
	request := map[string]any{"schema_version": 1, "revision": 1, "category": "FUEL_CARD_IMPORT", "duration_minutes": 120, "reason": "CARD_IMPORT_EXCEPTIONS"}
	id := onboardingID(t)
	send(adminapp.LoginResult{}, org, "request", id, request, 401)
	send(credentials, org, "request", id, request, 404)
	staff, err := fx.accounts.CreateKeyAccount(ctx, "syn"+onboardingID(t)[:8])
	if err != nil {
		t.Fatal(err)
	}
	proof, err := fx.accounts.LoginWithKey(ctx, staff.Key)
	if err != nil {
		t.Fatal(err)
	}
	assignment, grant := onboardingID(t), onboardingID(t)
	exec := func(stmt string, args ...any) {
		t.Helper()
		if _, err := fx.f.Admin.Exec(ctx, stmt, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO staff_assignments(id,account_id,role,state,start_at,reason,created_session_id)
 VALUES($1,$2,'support_agent','ACTIVE',clock_timestamp(),'Synthetic support assignment',$3)`, assignment, proof.Account.ID, session.ID)
	send(credentials, org, "request", id, request, 404)
	exec(`INSERT INTO org_support_operator_grants(org_id,id,admin_session_id,staff_assignment_id)VALUES($1,$2,$3,$4)`, org, grant, session.ID, assignment)
	send(credentials, onboardingID(t), "request", id, request, 404)
	for _, field := range []string{"document_id", "coordinates", "batch_id"} {
		request[field] = onboardingID(t)
		send(credentials, org, "request", id, request, 400)
		delete(request, field)
	}
	request["category"] = "DOCUMENTS"
	send(credentials, org, "request", id, request, 422)
	request["category"] = "FUEL_CARD_IMPORT"
	for range 2 {
		if out := send(credentials, org, "request", id, request, 200); out["request_id"] != id || len(out) != 1 {
			t.Fatal("request acknowledgement")
		}
	}
	read := map[string]any{"schema_version": 1, "revision": 2, "category": "FUEL_CARD_IMPORT", "duration_minutes": 120, "reason": "CARD_IMPORT_EXCEPTIONS", "request_id": id}
	view := func(status int) { t.Helper(); send(credentials, org, "read", onboardingID(t), read, status) }
	view(404)
	result := list()
	if len(result["items"].([]any)) != 1 || result["batches"].([]any)[0].(map[string]any)["batch_id"] != batch {
		t.Fatal("requested import or batch")
	}
	approve := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "request_id": id, "revision": 1, "decision": "APPROVE", "batch_id": onboardingID(t)}
	company("decide", approve, 404, "NOT_FOUND")
	approve["batch_id"] = batch
	for _, replay := range []bool{false, true} {
		if company("decide", approve, 200, "")["replayed"] != replay {
			t.Fatal("approval replay")
		}
	}
	other, _ := login()
	send(other, org, "read", onboardingID(t), read, 404)
	token := onboardingID(t)
	diag := send(credentials, org, "read", token, read, 200)
	if len(diag) != 6 || diag["request_id"] != id || diag["total"] != float64(1) || diag["linked"] != float64(0) || diag["unmatched"] != float64(1) || diag["category"] != "FUEL_CARD_IMPORT" || diag["expires_at"] == nil {
		t.Fatal("diagnostic outside scope")
	}
	send(credentials, org, "read", token, read, 409)
	var cached []byte
	if err := fx.f.Admin.QueryRow(ctx, "SELECT response_body FROM admin_idempotency WHERE session_id=$1 AND key=$2", session.ID, token).Scan(&cached); err != nil || string(cached) != `{"request_id":"`+id+`"}` {
		t.Fatal("diagnostic in replay cache", err)
	}
	role := pgx.Identifier{loginRole}.Sanitize()
	exec("REVOKE INSERT ON org_audit_events FROM " + role)
	view(503)
	exec("GRANT INSERT ON org_audit_events TO " + role)
	exec("REVOKE INSERT ON admin_audit_events FROM " + role)
	view(503)
	exec("GRANT INSERT ON admin_audit_events TO " + role)
	if item := list()["items"].([]any)[0].(map[string]any); item["views"] != float64(1) || item["state"] != "ACTIVE" {
		t.Fatal("unaudited or duplicate access")
	}
	end := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "request_id": id, "revision": 2, "decision": "END"}
	company("decide", end, 200, "")
	view(404)
	send(credentials, org, "read", token, read, 409)
	// Two racing company decisions cannot both complete.
	second := onboardingID(t)
	send(credentials, org, "request", second, request, 200)
	start := make(chan struct{})
	done := make(chan int, 2)
	for _, action := range []string{"APPROVE", "DENY"} {
		body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "request_id": second, "revision": 1, "decision": action}
		if action == "APPROVE" {
			body["batch_id"] = batch
		}
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, deviceTestOrigin+base+"decide", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", deviceTestOrigin)
		req.AddCookie(owner.cookie)
		req.Header.Set("X-CSRF", owner.csrf)
		go func() { <-start; w := httptest.NewRecorder(); router.ServeHTTP(w, req); done <- w.Code }()
	}
	close(start)
	a, b := <-done, <-done
	if (a != 200 || b != 409) && (a != 409 || b != 200) {
		t.Fatalf("racing decisions %d %d", a, b)
	}
	third := onboardingID(t)
	send(credentials, org, "request", third, request, 200)
	deny := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "request_id": third, "revision": 1, "decision": "DENY"}
	company("decide", deny, 200, "")
	read["request_id"] = third
	view(404)
	// Every read checks the live operator. Each loss closes the approved
	// window at once and its return never replays an earlier diagnostic.
	fourth := onboardingID(t)
	send(credentials, org, "request", fourth, request, 200)
	again := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "request_id": fourth, "revision": 1, "decision": "APPROVE", "batch_id": batch}
	company("decide", again, 200, "")
	read["request_id"] = fourth
	view(200)
	set := func(stmt string, id string) func() { return func() { t.Helper(); exec(stmt, id) } }
	for _, loss := range []struct {
		name         string
		lose, regain func()
	}{
		{"assignment ended", set(`UPDATE staff_assignments SET end_at=clock_timestamp() WHERE id=$1`, assignment), set(`UPDATE staff_assignments SET end_at=NULL WHERE id=$1`, assignment)},
		{"account suspended", set(`UPDATE accounts SET status='suspended' WHERE id=$1`, proof.Account.ID), set(`UPDATE accounts SET status='active' WHERE id=$1`, proof.Account.ID)},
		{"company suspended", set(`UPDATE organizations SET state='SUSPENDED',suspension_reason='BILLING',revision=revision+1 WHERE org_id=$1`, org), set(`UPDATE organizations SET state='ACTIVE',suspension_reason='',revision=revision+1 WHERE org_id=$1`, org)},
	} {
		loss.lose()
		view(404)
		loss.regain()
		view(200)
	}
	before := list()["items"].([]any)
	for _, raw := range before {
		if item := raw.(map[string]any); item["request_id"] == fourth && item["views"] != float64(4) {
			t.Fatal("refused reads were recorded as company data access", item["views"])
		}
	}
	// The end of the window is exclusive and needs no job. Shift the sealed
	// window into the past on the disposable database only.
	expire := func(id string) {
		t.Helper()
		tx, err := fx.f.Admin.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE org_support_events SET recorded_at=recorded_at-interval '3 hours',expires_at=expires_at-interval '3 hours' WHERE org_id=$1 AND request_id=$2`, org, id); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	state := func(id string) any {
		t.Helper()
		for _, raw := range list()["items"].([]any) {
			if item := raw.(map[string]any); item["request_id"] == id {
				return item["state"]
			}
		}
		return nil
	}
	expire(fourth)
	view(404)
	if state(fourth) != "EXPIRED" {
		t.Fatal("expired window not reported to the company", state(fourth))
	}
	company("decide", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "request_id": fourth, "revision": 2, "decision": "END"}, 409, "CONFLICT")
	late := onboardingID(t)
	send(credentials, org, "request", late, request, 200)
	expire(late)
	company("decide", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "request_id": late, "revision": 1, "decision": "APPROVE", "batch_id": batch}, 409, "CONFLICT")
	// Revoking the staff role or the binding is terminal for that session.
	fifth := onboardingID(t)
	send(credentials, org, "request", fifth, request, 200)
	company("decide", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "request_id": fifth, "revision": 1, "decision": "APPROVE", "batch_id": batch}, 200, "")
	read["request_id"] = fifth
	view(200)
	exec("UPDATE org_support_operator_grants SET revoked_at=clock_timestamp() WHERE org_id=$1 AND id=$2", org, grant)
	view(404)
	send(credentials, org, "request", onboardingID(t), request, 404)
	exec(`UPDATE admin_sessions SET revoked_at=clock_timestamp() WHERE id=$1`, session.ID)
	send(credentials, org, "read", onboardingID(t), read, 401)
}
