//go:build integration

package main

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/cmd/internal/claimdocuments"
	dbstationprofile "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/stationprofile"
	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	profileadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/adapters"
	profileapplication "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// BUC-BO-05 on the real process, storage and database login: a signed person
// asks to represent a station and sends the document, the owner reads it in the
// panel and decides, and the person sees the reason and the badge. Every panel
// answer is checked against the contract.
func TestStationRequestFromThePhoneToThePanel(t *testing.T) {
	ctx := t.Context()
	f := orgtest.New(t)
	role, secret := f.ProvisionScriptRole(t)
	bucket := profileBucket(t)
	entropy := make([]byte, 32)
	_, _ = rand.Read(entropy)
	ownerKey := admindomain.KeyPrefix + base64.RawURLEncoding.EncodeToString(entropy)
	const origin = "https://admin.test.invalid"
	h, _ := startAPIProcess(t, runtimeLogin{role: role, secret: secret}.dsn(t, f.AdminDSN),
		"ANPFUEL_STATION_CLAIMS_ENABLED=true", "ANPFUEL_ADMIN_KEY_SHA256="+admindomain.HashKey(ownerKey), "ANPFUEL_ADMIN_ALLOWED_CIDRS=127.0.0.1/32", "ANPFUEL_ADMIN_ORIGIN="+origin,
		"ANPFUEL_R2_ENDPOINT="+bucket.Endpoint, "ANPFUEL_R2_BUCKET="+bucket.Bucket, "ANPFUEL_R2_REGION="+bucket.Region,
		"ANPFUEL_R2_ACCESS_KEY_ID="+bucket.AccessKeyID, "ANPFUEL_R2_SECRET_ACCESS_KEY="+bucket.SecretAccessKey)
	const station = "aaaaaaaa-0000-4000-8000-0000000000c1"
	if _, err := f.Admin.Exec(ctx, `INSERT INTO directory_stations(id,display_name,address,municipality_code,state,status) VALUES ($1,'Posto Sintético','{}','5103403','MT','ACTIVE')`, station); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Admin.Exec(ctx, `INSERT INTO directory_identifiers(id,station_id,kind,normalized_value) VALUES (gen_random_uuid(),$1,'CNPJ','11222333000181')`, station); err != nil {
		t.Fatal(err)
	}
	a, b := h.enroll(newAPIKey(t)), h.enroll(newAPIKey(t))
	owner, session := h.accountLogin("stationowner")
	other, otherSession := h.accountLogin("someoneelse")
	for account, key := range map[string]apiKey{owner: a, other: b} {
		if _, err := f.Admin.Exec(ctx, "INSERT INTO account_contributor_bindings(account_id,contributor_id,key_fingerprint) VALUES($1,$2,$3)", account, key.contributor, key.fp); err != nil {
			t.Fatal(err)
		}
	}
	body := func(session map[string]any, more map[string]any) []byte {
		out := map[string]any{"family_id": session["family_id"], "access_token": session["access_token"]}
		for k, v := range more {
			out[k] = v
		}
		raw, _ := json.Marshal(out)
		return raw
	}

	// The device's signature and the session must belong to the same account.
	open := "/v1/stations/" + station + "/claims"
	ask := body(session, map[string]any{"role": "administrator", "scopes": []string{"profile.edit"}, "client_key": "k1"})
	h.call(h.req("POST", open, ask), 401)
	h.call(h.signed(b, "POST", open, ask), 401)
	claim := h.call(h.signed(a, "POST", open, ask), 201)
	id := claim["id"].(string)
	pdf := append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte("documento sintético "), 180_000)...)
	proof := body(session, map[string]any{"declaration_id": claim["declaration_id"], "filename": "a.pdf", "content_type": "application/pdf", "kind": "scan", "content_base64": base64.StdEncoding.EncodeToString(pdf)})
	send := "/v1/profile/claims/" + id + "/proof"
	h.call(h.req("POST", send, proof), 401)
	h.call(h.signed(b, "POST", send, body(otherSession, map[string]any{"declaration_id": claim["declaration_id"], "filename": "a.pdf", "content_type": "application/pdf", "kind": "scan", "content_base64": base64.StdEncoding.EncodeToString(pdf)})), 404)
	document := h.call(h.signed(a, "POST", send, proof), 201)["id"].(string)
	if again := h.call(h.signed(a, "POST", send, proof), 200); again["id"] != document {
		t.Fatal("the same document was stored twice")
	}
	// The other routes of representation have no switch.
	h.call(h.signed(a, "POST", "/v1/stations/"+station+"/profile", body(session, nil)), 503)

	contract := contractDocument(t)
	var cookie, csrf string
	panel := func(method, route, path string, payload map[string]any, want int) (map[string]any, []byte) {
		t.Helper()
		var raw []byte
		if payload != nil {
			raw, _ = json.Marshal(payload)
		}
		req := h.req(method, path, raw)
		req.Header.Set("Origin", origin)
		req.Header.Set("Idempotency-Key", operationID(t))
		if cookie != "" {
			req.Header.Set("Cookie", "__Host-abv_admin="+cookie)
			req.Header.Set("X-Admin-CSRF", csrf)
		}
		response, err := h.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		answer, err := io.ReadAll(response.Body)
		if err != nil || response.StatusCode != want {
			t.Fatalf("%s %s = %d, want %d: %.300s (%v)", method, path, response.StatusCode, want, answer, err)
		}
		if err := documentedAnswer(contract.Paths.Value(route).GetOperation(method), response, answer); err != nil {
			t.Fatalf("%s %s: %v: %.300s", method, route, err, answer)
		}
		if set := response.Cookies(); len(set) > 0 && set[0].Value != "" {
			cookie = set[0].Value
		}
		var out map[string]any
		_ = json.Unmarshal(answer, &out)
		return out, answer
	}
	const claims, one = "/v1/admin/station-claims", "/v1/admin/station-claims/{id}"
	panel("GET", claims, claims, nil, 401)
	in, _ := panel("POST", "/v1/admin/session", "/v1/admin/session", map[string]any{"key": ownerKey}, 200)
	csrf = in["csrf_token"].(string)
	panel("GET", "/v1/admin/session", "/v1/admin/session", nil, 200)
	panel("GET", "/v1/admin/overview", "/v1/admin/overview", nil, 200)
	if queue, _ := panel("GET", claims, claims, nil, 200); len(queue["items"].([]any)) != 1 {
		t.Fatalf("queue %v", queue)
	}
	snapshot := func() any {
		t.Helper()
		read, _ := panel("GET", one, claims+"/"+id, nil, 200)
		return read["claim"].(map[string]any)["snapshot"]
	}
	stale := snapshot()
	reason := map[string]any{"reason": "análise do pedido"}
	if _, got := panel("POST", one+"/documents/{proof_id}", claims+"/"+id+"/documents/"+document, reason, 200); !bytes.Equal(got, pdf) {
		t.Fatal("the panel shows other bytes")
	}
	checks := map[string]any{"identity": true, "authority": true, "registry": true}
	panel("POST", one+"/decide", claims+"/"+id+"/decide", map[string]any{"decision": "needs_information", "reason": "envie a procuração completa"}, 200)
	status := h.call(h.signed(a, "POST", "/v1/profile/claims/"+id+"/status", body(session, nil)), 200)
	if status["state"] != "needs_information" || status["review_message"] != "envie a procuração completa" {
		t.Fatalf("status %v", status)
	}
	if received := status["documents"].([]any)[0].(map[string]any); received["id"] != document || received["kind"] != "scan" || received["bytes"] != float64(len(pdf)) || received["status"] != "received" {
		t.Fatalf("the sender reads %v", received)
	}
	panel("POST", one+"/decide", claims+"/"+id+"/decide", map[string]any{"decision": "approved", "checks": checks, "snapshot": stale, "reason": "conferido com a Receita"}, 409)
	approved, _ := panel("POST", one+"/decide", claims+"/"+id+"/decide", map[string]any{"decision": "approved", "checks": checks, "snapshot": snapshot(), "reason": "conferido com a Receita"}, 200)
	if profile := h.call(h.req("GET", "/v1/stations/"+station+"/profile", nil), 200); profile["has_badge"] != true {
		t.Fatalf("profile %v", profile)
	}
	const representations = "/v1/admin/station-representations"
	panel("GET", representations, representations, nil, 200)
	panel("POST", representations+"/{id}/state", representations+"/"+approved["representation_id"].(string)+"/state", map[string]any{"action": "end", "reason": "encerrado no teste"}, 200)
	if profile := h.call(h.req("GET", "/v1/stations/"+station+"/profile?again=1", nil), 200); profile["has_badge"] != false {
		t.Fatalf("an ended representation still shows: %v", profile)
	}
	if audit, _ := panel("GET", "/v1/admin/audit", "/v1/admin/audit?target_id="+id, nil, 200); len(audit["items"].([]any)) != 3 {
		t.Fatalf("audit %v", audit)
	}

	// The purge removes the bytes; the panel then has nothing to open.
	if _, err := f.Admin.Exec(ctx, `UPDATE claim_proofs SET expires_at=now()-interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	var key string
	if err := f.Admin.QueryRow(ctx, `SELECT object_key FROM claim_proofs WHERE id=$1`, document).Scan(&key); err != nil {
		t.Fatal(err)
	}
	storage := claimdocuments.Storage{Config: bucket}
	if got, err := storage.Get(ctx, key); err != nil || !bytes.Equal(got, pdf) || strings.Contains(key, owner) {
		t.Fatalf("stored document: %v", err)
	}
	if n, err := profileapplication.PurgeExpired(ctx, profileapplication.ProofPorts{Proofs: profileadapters.ProofStore{Q: dbstationprofile.New(f.Admin)}, Bytes: storage, Clock: time.Now}, 10); err != nil || n != 1 {
		t.Fatalf("purge %d, %v", n, err)
	}
	if _, err := storage.Get(ctx, key); err == nil {
		t.Fatal("a purged document is still stored")
	}
	panel("POST", one+"/documents/{proof_id}", claims+"/"+id+"/documents/"+document, reason, http.StatusNotFound)
}
