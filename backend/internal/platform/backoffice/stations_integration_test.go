//go:build integration

package backoffice

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	dbstationprofile "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/stationprofile"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage"
	stationpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/adapters"
	stationapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/application"
)

const registeredCNPJ = "11222333000181"

type fakeDocuments struct {
	mu     sync.Mutex
	stored map[string][]byte
	reads  int
	during func() // what happens while the storage answers
	fails  error
}

func (f *fakeDocuments) Get(_ context.Context, key string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	if f.during != nil {
		f.during()
	}
	if f.fails != nil {
		return nil, f.fails
	}
	body, ok := f.stored[key]
	if !ok {
		return nil, fmt.Errorf("absent: %s", key)
	}
	return body, nil
}

func requester(n int) string { return fmt.Sprintf("aaaaaaaa-0000-4000-8000-0000000001%02d", n) }
func claimID(n int) string   { return fmt.Sprintf("dddddddd-0000-4000-8000-0000000000%02d", n) }
func proofID(n int) string   { return fmt.Sprintf("eeeeeeee-0000-4000-8000-0000000000%02d", n) }

// request stores one open request, with a document unless hours is zero.
func (p *panel) request(docs *fakeDocuments, n int, station, cnpj string, hours int) {
	p.t.Helper()
	p.exec(`INSERT INTO accounts(id,alias,status) VALUES ($1,$2,'active')`, requester(n), fmt.Sprintf("requester%02d", n))
	p.exec(`INSERT INTO profile_claims(id,account_id,station_id,operator_cnpj,operator_source,role,scopes,state,created_at)
		VALUES ($1,$2,$3,$4,'registry','administrator','profile.edit,reply.official','in_review',now()-make_interval(hours=>$5))`, claimID(n), requester(n), station, cnpj, 100-n)
	p.exec(`INSERT INTO claim_declarations(id,claim_id,nonce_digest,expected_digest,declaration,expires_at) VALUES ($1,$2,$3,'d','declaração',now()+interval '30 minutes')`, proofID(n), claimID(n), claimID(n))
	if hours == 0 {
		return
	}
	body := fmt.Appendf(nil, "%%PDF-1.7 documento %d", n)
	sum := sha256.Sum256(body)
	key := "claims/" + claimID(n) + "/x.pdf"
	docs.stored[key] = body
	p.exec(`INSERT INTO claim_proofs(id,claim_id,declaration_id,sha256,bytes_size,evidence_kind,object_key,expires_at)
		VALUES ($1,$2,$1,$3,$4,'authorization',$5,now()+make_interval(hours=>$6))`, proofID(n), claimID(n), hex.EncodeToString(sum[:]), len(body), key, hours)
}

func newStations(t *testing.T) (*panel, *fakeDocuments) {
	docs := &fakeDocuments{stored: map[string][]byte{}}
	p := newPanel(t, func(s *Suite) { s.Documents = docs })
	for i, id := range []string{station, "aaaaaaaa-0000-4000-8000-000000000002"} {
		p.exec(`INSERT INTO directory_stations(id,display_name,address,municipality_code,state,status) VALUES ($1,$2,'{"street":"Rua Sintética"}','5103403','MT','ACTIVE')`, id, fmt.Sprintf("Posto %d", i+1))
	}
	p.exec(`INSERT INTO directory_identifiers(id,station_id,kind,normalized_value) VALUES (gen_random_uuid(),$1,'CNPJ',$2)`, station, registeredCNPJ)
	return p, docs
}

func decision(kind string) map[string]any {
	return map[string]any{"decision": kind, "reason": "conferido com a Receita", "checks": map[string]any{"identity": true, "authority": true, "registry": true}}
}

// reviewed is a decision over request n as the owner reads it now (BR-CLAIM-015).
func (p *panel) reviewed(n int, kind string) map[string]any {
	p.t.Helper()
	body := decision(kind)
	body["snapshot"] = p.call(p.owner, "GET", "/v1/admin/station-claims/"+claimID(n), nil, 200)["claim"].(map[string]any)["snapshot"]
	return body
}

func TestStationClaims_BO30_BO31_QueueDetailAndDocument(t *testing.T) {
	p, docs := newStations(t)
	p.request(docs, 1, station, registeredCNPJ, 5)
	p.request(docs, 2, station, "", 0)
	p.request(docs, 3, "aaaaaaaa-0000-4000-8000-000000000002", "", 5)
	who := p.employee("Análise", "", "claims.read", "claims.documents")
	list := "/v1/admin/station-claims"
	ids := func(view string) (out []string) {
		for cursor := ""; ; {
			page := p.call(who, "GET", query(list, "view", view, "limit", "1", "cursor", cursor), nil, 200)
			for _, item := range page["items"].([]any) {
				out = append(out, item.(map[string]any)["id"].(string))
			}
			if cursor = page["next_cursor"].(string); cursor == "" {
				return out
			}
		}
	}
	if got := ids("ready"); !slices.Equal(got, []string{claimID(1), claimID(3)}) {
		t.Fatalf("ready %v", got)
	}
	if got := ids("open"); !slices.Equal(got, []string{claimID(1), claimID(2), claimID(3)}) {
		t.Fatalf("open %v", got)
	}
	if got := ids("closed"); len(got) != 0 {
		t.Fatalf("closed %v", got)
	}
	p.refused(who, "GET", query(list, "view", "all"), nil, 400, "admin.invalid")
	first := p.call(who, "GET", list, nil, 200)["items"].([]any)[0].(map[string]any)
	if first["competing"] != true || first["documents"] != 1.0 {
		t.Fatalf("first %v", first)
	}
	got := p.call(who, "GET", list+"/"+claimID(1), nil, 200)
	claim := got["claim"].(map[string]any)
	if claim["registered_cnpj"] != registeredCNPJ || len(got["documents"].([]any)) != 1 || len(got["competing"].([]any)) != 1 || len(got["allowed"].([]any)) != 0 {
		t.Fatalf("detail %v", got)
	}
	if raw := p.send(who, "GET", list+"/"+claimID(1), nil).Body.String(); strings.Contains(raw, "claims/") || strings.Contains(raw, "sha256") {
		t.Fatalf("storage details leave the server: %s", raw)
	}

	open := list + "/" + claimID(1) + "/documents/" + proofID(1)
	reason := map[string]any{"reason": "análise do pedido"}
	p.key = "77777777-0000-4000-8000-000000000001"
	w := p.send(who, "POST", open, reason)
	if w.Code != 200 || w.Body.String() != "%PDF-1.7 documento 1" {
		t.Fatalf("document %d %q", w.Code, w.Body)
	}
	for name, want := range map[string]string{"Content-Type": "application/pdf", "Cache-Control": "no-store", "Content-Security-Policy": "default-src 'none'; sandbox", "X-Content-Type-Options": "nosniff"} {
		if w.Header().Get(name) != want {
			t.Errorf("%s = %q", name, w.Header().Get(name))
		}
	}
	opened := `SELECT count(*)::text FROM admin_audit_events WHERE action='admin.station-claim.document'`
	if p.scan(opened) != "1" {
		t.Fatal("opening is not in the audit")
	}
	// One key opens one document once: repeating it shows nothing, because the
	// audit would not know (B-BR-BO-10, B-BR-BO-31).
	second := "eeeeeeee-0000-4000-8000-000000000099"
	p.exec(`INSERT INTO claim_declarations(id,claim_id,nonce_digest,expected_digest,declaration,expires_at,state) VALUES ($1,$2,'other','d','declaração',now()+interval '30 minutes','consumed')`, second, claimID(1))
	p.exec(`INSERT INTO claim_proofs(id,claim_id,declaration_id,sha256,bytes_size,evidence_kind,object_key,expires_at)
		SELECT $1,claim_id,$1,md5('other')||md5('other'),bytes_size,evidence_kind,object_key||'2',expires_at FROM claim_proofs WHERE id=$2`, second, proofID(1))
	other := sha256.Sum256([]byte("%PDF-1.7 outro"))
	docs.stored["claims/"+claimID(1)+"/x.pdf2"] = []byte("%PDF-1.7 outro")
	p.exec(`UPDATE claim_proofs SET sha256=$2 WHERE id=$1`, second, hex.EncodeToString(other[:]))
	for _, path := range []string{open, list + "/" + claimID(1) + "/documents/" + second} {
		if w := p.send(who, "POST", path, reason); w.Code == 200 || strings.Contains(w.Body.String(), "%PDF") {
			t.Fatalf("a repeated key opened a document: %d", w.Code)
		}
	}
	p.key = ""
	if p.scan(opened) != "1" {
		t.Fatal("a repeated key changed the audit")
	}
	// Another request's document, an expired one and changed bytes stay closed.
	p.refused(who, "POST", list+"/"+claimID(3)+"/documents/"+proofID(1), reason, 404, "admin.not-found")
	docs.stored["claims/"+claimID(3)+"/x.pdf"] = []byte("%PDF-1.7 trocado")
	p.refused(who, "POST", list+"/"+claimID(3)+"/documents/"+proofID(3), reason, 503, "station-claim.document-unavailable")
	p.exec(`UPDATE claim_proofs SET expires_at=now()-interval '1 second' WHERE id=$1`, proofID(1))
	p.refused(who, "POST", open, reason, 404, "admin.not-found")
	if p.scan(opened) != "1" {
		t.Fatal("a refused opening was recorded as opened")
	}
	reader := p.employee("Só fila", "", "claims.read")
	reads := docs.reads
	p.refused(reader, "POST", list+"/"+claimID(3)+"/documents/"+proofID(3), reason, 403, "admin.forbidden")
	if docs.reads != reads {
		t.Fatal("storage was read before the permission")
	}
}

// The document is checked again when the opening is written: one that stopped
// being available while the storage answered is not shown (B-BR-BO-31).
func TestStationClaims_BO31_DocumentThatEndsWhileItIsRead(t *testing.T) {
	p, docs := newStations(t)
	p.request(docs, 1, station, registeredCNPJ, 5)
	who := p.employee("Análise", "", "claims.read", "claims.documents")
	open, reason := "/v1/admin/station-claims/"+claimID(1)+"/documents/"+proofID(1), map[string]any{"reason": "análise do pedido"}
	opened := `SELECT count(*)::text FROM admin_audit_events WHERE action='admin.station-claim.document'`
	p.key = "77777777-0000-4000-8000-000000000002"
	for what, change := range map[string]struct{ end, restore string }{
		"expired":  {`UPDATE claim_proofs SET expires_at=now()-interval '1 second' WHERE id=$1`, `UPDATE claim_proofs SET expires_at=now()+interval '1 hour' WHERE id=$1`},
		"rejected": {`UPDATE claim_proofs SET status='rejected' WHERE id=$1`, `UPDATE claim_proofs SET status='received' WHERE id=$1`},
		"decided": {`UPDATE profile_claims SET state='denied' WHERE id=(SELECT claim_id FROM claim_proofs WHERE id=$1)`,
			`UPDATE profile_claims SET state='in_review' WHERE id=(SELECT claim_id FROM claim_proofs WHERE id=$1)`},
	} {
		reads := docs.reads
		docs.during = func() { p.exec(change.end, proofID(1)) }
		w := p.send(who, "POST", open, reason)
		if w.Code != 404 || !strings.Contains(w.Body.String(), "admin.not-found") || strings.Contains(w.Body.String(), "%PDF") || docs.reads != reads+1 {
			t.Errorf("%s while it was read: %d %q after %d reads", what, w.Code, w.Body, docs.reads-reads)
		}
		if got := p.scan(opened); got != "0" {
			t.Errorf("%s while it was read: %s openings in the audit", what, got)
		}
		p.exec(change.restore, proofID(1))
	}
	// The refusals spent nothing: the same key opens the available document.
	docs.during = nil
	if w := p.send(who, "POST", open, reason); w.Code != 200 || w.Body.String() != "%PDF-1.7 documento 1" || p.scan(opened) != "1" {
		t.Fatalf("available document: %d %q", w.Code, w.Body)
	}
}

// B-BR-BO-32: the answer is the same for changed bytes and for a storage that
// does not give the document; the log tells them apart and names neither the
// document nor the company.
func TestStationClaims_BO32_TheLogTellsTheCause(t *testing.T) {
	p, docs := newStations(t)
	p.request(docs, 1, station, registeredCNPJ, 5)
	who := p.employee("Análise", "", "claims.read", "claims.documents")
	list, key := "/v1/admin/station-claims", "claims/"+claimID(1)+"/x.pdf"
	open, reason := list+"/"+claimID(1)+"/documents/"+proofID(1), map[string]any{"reason": "análise do pedido"}
	causes := p.causes()
	docs.stored[key] = []byte("%PDF-1.7 trocado")
	p.refused(who, "POST", open, reason, 503, "station-claim.document-unavailable")
	causes.only("mismatch")
	docs.fails = storage.ErrTooLarge
	p.refused(who, "POST", open, reason, 503, "station-claim.document-unavailable")
	causes.only("mismatch")
	docs.fails = nil
	delete(docs.stored, key)
	p.refused(who, "POST", open, reason, 503, "station-claim.document-unavailable")
	causes.only("storage")
	p.refused(who, "POST", list+"/"+claimID(1)+"/documents/"+proofID(9), reason, 404, "admin.not-found")
	causes.only()
	// The reads of the queue leave the class of the database.
	p.exec(`ALTER TABLE representation_grants RENAME TO synthetic_grants`)
	for _, path := range []string{list + "/" + claimID(1), "/v1/admin/station-representations"} {
		p.refused(who, "GET", path, nil, 503, "admin.unavailable")
		causes.database("42P01")
	}
	p.exec(`ALTER TABLE claim_proofs RENAME TO synthetic_proofs`)
	p.refused(who, "GET", list, nil, 503, "admin.unavailable")
	causes.database("42P01")
	p.refused(who, "POST", open, reason, 503, "admin.unavailable")
	causes.database("42P01")
}

func TestStationClaims_BO33_BO36_ApprovalAndRepresentation(t *testing.T) {
	p, docs := newStations(t)
	p.request(docs, 1, station, registeredCNPJ, 5)
	p.request(docs, 2, station, "", 5)
	who := p.employee("Análise", "", "claims.read", "claims.decide", "claims.authority")
	path := "/v1/admin/station-claims/" + claimID(1) + "/decide"

	missing := decision("approved")
	missing["checks"] = map[string]any{"identity": true, "authority": true, "registry": false}
	p.refused(who, "POST", path, missing, 400, "station-claim.checks-required")
	p.refused(who, "POST", path, decision("maybe"), 400, "admin.invalid")
	p.exec(`UPDATE claim_proofs SET expires_at=now()-interval '1 second' WHERE id=$1`, proofID(1))
	p.refused(who, "POST", path, p.reviewed(1, "approved"), 409, "station-claim.no-document")
	p.exec(`UPDATE claim_proofs SET expires_at=now()+interval '1 hour' WHERE id=$1`, proofID(1))
	p.exec(`UPDATE directory_identifiers SET normalized_value='11444777000161' WHERE station_id=$1`, station)
	p.refused(who, "POST", path, p.reviewed(1, "approved"), 409, "station-claim.registry-changed")
	p.exec(`UPDATE directory_identifiers SET normalized_value=$2 WHERE station_id=$1`, station, registeredCNPJ)
	p.exec(`UPDATE accounts SET status='deleted' WHERE id=$1`, requester(1))
	p.refused(who, "POST", path, p.reviewed(1, "approved"), 409, "station-claim.account-inactive")
	p.exec(`UPDATE accounts SET status='active' WHERE id=$1`, requester(1))
	if got := p.scan(`SELECT concat_ws(' ',(SELECT count(*) FROM claim_decisions),(SELECT count(*) FROM representation_grants),(SELECT count(*) FROM admin_audit_events WHERE action LIKE 'admin.station%'))`); got != "0 0 0" {
		t.Fatalf("refusals left %q", got)
	}

	if got := p.call(who, "GET", "/v1/admin/station-claims/"+claimID(1), nil, 200); !slices.Equal(got["allowed"].([]any), []any{"approved", "needs_information", "denied"}) {
		t.Fatalf("allowed %v", got["allowed"])
	}
	done := p.call(who, "POST", path, p.reviewed(1, "approved"), 200)
	grant := done["representation_id"].(string)
	if got := p.scan(`SELECT concat_ws(' ',g.status,g.operator_cnpj,g.role,o.cnpj,o.source,c.state) FROM representation_grants g
		JOIN station_operator_revisions o ON o.station_id=g.station_id AND o.valid_to IS NULL JOIN profile_claims c ON c.id=g.claim_id WHERE g.id=$1`, grant); got != "active 11222333000181 administrator 11222333000181 review approved" {
		t.Fatalf("grant %q", got)
	}
	p.refused(who, "POST", path, decision("denied"), 409, "station-claim.closed")
	// The evidence closes with the decision, also before the sweep erases it (BR-CLAIM-012).
	reviewer := p.employee("Documentos", "", "claims.read", "claims.documents")
	closed := func(n int) {
		t.Helper()
		request := "/v1/admin/station-claims/" + claimID(n)
		if got := p.scan(`SELECT (count(*) FILTER (WHERE status='received' AND expires_at>now()))::text FROM claim_proofs WHERE claim_id=$1`, claimID(n)); got != "1" {
			t.Fatalf("request %d keeps %s live documents", n, got)
		}
		if got := p.call(reviewer, "GET", request, nil, 200)["documents"].([]any)[0].(map[string]any)["state"]; got != "CLOSED" {
			t.Fatalf("document of the decided request %d is %v", n, got)
		}
		reads := docs.reads
		p.refused(reviewer, "POST", request+"/documents/"+proofID(n), map[string]any{"reason": "análise do pedido"}, 404, "admin.not-found")
		if docs.reads != reads {
			t.Fatalf("the evidence of the decided request %d was read", n)
		}
	}
	closed(1)

	state := func(action string, want int, code string) {
		t.Helper()
		body := map[string]any{"action": action, "reason": "motivo do teste", "message": "A representação parou. Escreva para contestar."}
		if code == "" {
			p.call(who, "POST", "/v1/admin/station-representations/"+grant+"/state", body, want)
			return
		}
		p.refused(who, "POST", "/v1/admin/station-representations/"+grant+"/state", body, want, code)
	}
	badge := func(want bool) {
		t.Helper()
		got, err := (stationpg.ReviewDecisions{Pool: p.suite.Pool}).HasRepresentation(t.Context(), station, registeredCNPJ, func(context.Context, string) (bool, error) { return true, nil }, func(context.Context, string) (bool, error) { return true, nil })
		if err != nil || got != want {
			t.Fatalf("representation shown %v, %v", got, err)
		}
	}
	badge(true)
	state("reactivate", 409, "station-claim.representation-state")
	state("suspend", 200, "")
	badge(false)
	// A new request never lifts the suspension (B-BR-BO-36).
	p.exec(`INSERT INTO profile_claims(id,account_id,station_id,operator_cnpj,operator_source,role,scopes,state) SELECT $1,account_id,station_id,operator_cnpj,operator_source,role,scopes,'in_review' FROM profile_claims WHERE id=$2`, claimID(9), claimID(1))
	p.exec(`INSERT INTO claim_declarations(id,claim_id,nonce_digest,expected_digest,declaration,expires_at) VALUES ($1,$2,'ninth','d','declaração',now()+interval '30 minutes')`, proofID(9), claimID(9))
	p.exec(`INSERT INTO claim_proofs(id,claim_id,declaration_id,sha256,bytes_size,evidence_kind,object_key,expires_at) SELECT $1,$2,$1,sha256,bytes_size,evidence_kind,object_key||'9',expires_at FROM claim_proofs WHERE id=$3`, proofID(9), claimID(9), proofID(1))
	p.refused(who, "POST", "/v1/admin/station-claims/"+claimID(9)+"/decide", p.reviewed(9, "approved"), 409, "station-claim.representation-state")
	badge(false)
	p.exec(`DELETE FROM claim_proofs WHERE claim_id=$1`, claimID(9))
	p.exec(`DELETE FROM claim_declarations WHERE claim_id=$1`, claimID(9))
	p.exec(`DELETE FROM profile_claims WHERE id=$1`, claimID(9))
	p.exec(`UPDATE directory_identifiers SET normalized_value='11444777000161' WHERE station_id=$1`, station)
	state("reactivate", 409, "station-claim.registry-changed")
	p.exec(`UPDATE directory_identifiers SET normalized_value=$2 WHERE station_id=$1`, station, registeredCNPJ)
	state("reactivate", 200, "")
	badge(true)
	state("end", 200, "")
	badge(false)
	state("reactivate", 409, "station-claim.representation-state")
	state("erase", 400, "admin.invalid")
	items := p.call(who, "GET", query("/v1/admin/station-representations", "status", "revoked"), nil, 200)["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["valid_to"] == nil {
		t.Fatalf("ended %v", items)
	}

	// Asking for more keeps the request open; denial shortens the documents.
	other := "/v1/admin/station-claims/" + claimID(2) + "/decide"
	p.exec(`UPDATE claim_proofs SET expires_at=now()+interval '2 years' WHERE id=$1`, proofID(2))
	p.call(who, "POST", other, decision("needs_information"), 200)
	p.call(who, "POST", other, decision("denied"), 200)
	if got := p.scan(`SELECT concat_ws(' ',(SELECT string_agg(decision,',' ORDER BY decided_at) FROM claim_decisions WHERE claim_id=$1),
		(SELECT expires_at < now()+interval '25 hours' FROM claim_proofs WHERE claim_id=$1))`, claimID(2)); got != "needs_information,denied t" {
		t.Fatalf("denial %q", got)
	}
	closed(2)
	if closed := p.call(who, "GET", query("/v1/admin/station-claims", "view", "closed"), nil, 200)["items"].([]any); len(closed) != 2 {
		t.Fatalf("closed %v", closed)
	}
}

func TestStationClaims_BO04_BO35_PowersAndOwnRequest(t *testing.T) {
	p, docs := newStations(t)
	p.request(docs, 1, station, registeredCNPJ, 5)
	reader := p.employee("Leitura", "", "claims.read")
	self := p.employee("Própria", requester(1), "claims.read", "claims.decide", "claims.authority")
	stranger := p.employee("Uso", "", "usage.read")
	one := "/v1/admin/station-claims/" + claimID(1)
	p.refused(stranger, "GET", "/v1/admin/station-claims", nil, 403, "admin.forbidden")
	p.refused(stranger, "GET", "/v1/admin/station-representations", nil, 403, "admin.forbidden")
	p.refused(reader, "POST", one+"/decide", decision("denied"), 403, "admin.forbidden")
	for _, kind := range []string{"approved", "denied", "needs_information"} {
		p.refused(self, "POST", one+"/decide", decision(kind), 403, "station-claim.own-request")
	}
	if got := p.call(self, "GET", one, nil, 200); len(got["allowed"].([]any)) != 0 {
		t.Fatalf("own request allows %v", got["allowed"])
	}
	grant := p.call(p.owner, "POST", one+"/decide", p.reviewed(1, "approved"), 200)["representation_id"].(string)
	body := map[string]any{"action": "suspend", "reason": "motivo do teste", "message": "A representação parou."}
	p.refused(self, "POST", "/v1/admin/station-representations/"+grant+"/state", body, 403, "station-claim.own-request")
	p.refused(reader, "POST", "/v1/admin/station-representations/"+grant+"/state", body, 403, "admin.forbidden")
	if items := p.call(reader, "GET", "/v1/admin/overview", nil, 200)["items"].([]any); len(items) != 1 || items[0].(map[string]any)["count"] != 0.0 {
		t.Fatalf("overview %v", items)
	}
}

// One decision, one cancellation and one deletion race for the same request:
// whatever wins, a cancelled request or a deleted account never keeps power.
func TestStationClaims_BO33_ConcurrentDecisionCancelAndDeletion(t *testing.T) {
	p, docs := newStations(t)
	for n := 1; n <= 6; n++ {
		p.request(docs, n, station, registeredCNPJ, 5)
	}
	var wait sync.WaitGroup
	for n := 1; n <= 6; n++ {
		for _, kind := range []string{"approved", "denied"} {
			body := p.reviewed(n, kind)
			wait.Go(func() {
				if w := p.send(p.owner, "POST", "/v1/admin/station-claims/"+claimID(n)+"/decide", body); w.Code != http.StatusOK && w.Code != http.StatusConflict {
					t.Errorf("request %d: %d %s", n, w.Code, w.Body)
				}
			})
		}
		wait.Go(func() {
			if n%2 == 0 {
				_, _ = p.f.Admin.Exec(t.Context(), `UPDATE profile_claims SET state='cancelled' WHERE id=$1 AND state='in_review'`, claimID(n))
				return
			}
			err := pgx.BeginFunc(t.Context(), p.suite.Pool, func(tx pgx.Tx) error {
				if _, err := tx.Exec(t.Context(), `UPDATE accounts SET status='deleted' WHERE id=$1`, requester(n)); err != nil {
					return err
				}
				return stationpg.EraseAccount(t.Context(), tx, requester(n))
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
	wait.Wait()
	if got := p.scan(`SELECT concat_ws(' ',
		(SELECT count(*) FROM representation_grants g JOIN accounts a ON a.id=g.account_id WHERE g.status='active' AND a.status='deleted'),
		(SELECT count(*) FROM representation_grants g JOIN profile_claims c ON c.id=g.claim_id WHERE c.state<>'approved'),
		(SELECT count(*) FROM (SELECT claim_id FROM claim_decisions GROUP BY claim_id HAVING count(*)>1) twice),
		(SELECT count(*) FROM claim_proofs f JOIN profile_claims c ON c.id=f.claim_id JOIN accounts a ON a.id=c.account_id WHERE a.status='deleted' AND f.expires_at>now()))`); got != "0 0 0 0" {
		t.Fatalf("invariants %q", got)
	}
}

// BR-CLAIM-015: an approval stands on what the reviewer read. Another document,
// another company or another step of the request in between refuses it, also
// when the document arrives during the decision, and nothing is written.
func TestStationClaims_BR_CLAIM_015_ApprovalOverWhatWasRead(t *testing.T) {
	p, docs := newStations(t)
	p.request(docs, 1, station, registeredCNPJ, 5)
	who := p.employee("Análise", "", "claims.read", "claims.decide")
	path := "/v1/admin/station-claims/" + claimID(1) + "/decide"
	// second arrives as the product stores it: a new declaration, its document
	// and, when the delivery is confirmed, the request back in review.
	second := `WITH d AS (INSERT INTO claim_declarations(id,claim_id,version,nonce_digest,expected_digest,declaration,expires_at,state)
			VALUES ($1::uuid,$2::uuid,(SELECT max(version)+1 FROM claim_declarations WHERE claim_id=$2::uuid),$1::uuid::text,'d','declaração',now()+interval '30 minutes','consumed') RETURNING id)
		INSERT INTO claim_proofs(id,claim_id,declaration_id,sha256,bytes_size,evidence_kind,object_key,expires_at)
		SELECT $1::uuid,$2::uuid,d.id,md5($1::uuid::text)||md5($1::uuid::text),10,'mandate','claims/'||$1::uuid::text,now()+interval '5 hours' FROM d`
	nothing := func(what string) {
		t.Helper()
		if got := p.scan(`SELECT concat_ws(' ',(SELECT count(*) FROM claim_decisions),(SELECT count(*) FROM representation_grants),(SELECT state FROM profile_claims WHERE id=$1))`, claimID(1)); got != "0 0 in_review" {
			t.Fatalf("%s left %q", what, got)
		}
	}
	p.refused(who, "POST", path, decision("approved"), 409, "station-claim.changed")
	nothing("an approval that names nothing")
	for _, c := range []struct {
		what, sql string
		args      []any
	}{
		{"a document", second, []any{proofID(20), claimID(1)}},
		{"a document that left", `UPDATE claim_proofs SET status='rejected' WHERE id=$1`, []any{proofID(20)}},
		{"a step of the request", `UPDATE profile_claims SET updated_at=now() WHERE id=$1`, []any{claimID(1)}},
		{"the company asked for", `UPDATE profile_claims SET operator_cnpj='' WHERE id=$1`, []any{claimID(1)}},
	} {
		read := p.reviewed(1, "approved")
		p.exec(c.sql, c.args...)
		p.refused(who, "POST", path, read, 409, "station-claim.changed")
		read["decision"] = "denied"
		p.refused(who, "POST", path, read, 409, "station-claim.changed")
		nothing(c.what)
	}

	// The document arrives while the decision waits for the request.
	read := p.reviewed(1, "approved")
	tx, err := p.f.Admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(t.Context())) }()
	if _, err := tx.Exec(t.Context(), second, proofID(21), claimID(1)); err != nil {
		t.Fatal(err)
	}
	answer := make(chan int, 1)
	go func() { answer <- p.send(who, "POST", path, read).Code }()
	waiting := `SELECT (count(*)>0)::text FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'`
	for deadline := time.Now().Add(10 * time.Second); p.scan(waiting) != "true"; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the decision did not wait for the document")
		}
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if code := <-answer; code != 409 {
		t.Fatalf("a document that arrived during the decision: %d", code)
	}
	nothing("a document during the decision")

	// Who reads again decides over all of them.
	p.call(who, "POST", path, p.reviewed(1, "approved"), 200)
	if got := p.scan(`SELECT concat_ws(' ',state,(SELECT status FROM representation_grants)) FROM profile_claims WHERE id=$1`, claimID(1)); got != "approved active" {
		t.Fatalf("approval %q", got)
	}
}

// BR-CLAIM-020: who suspends says why to the person. The internal reason never
// leaves the back office, and a return shows the decision again.
func TestStationClaims_BR_CLAIM_020_ThePersonReadsWhyItStopped(t *testing.T) {
	p, docs := newStations(t)
	p.request(docs, 1, station, registeredCNPJ, 5)
	who := p.employee("Análise", "", "claims.read", "claims.decide", "claims.authority")
	grant := p.call(who, "POST", "/v1/admin/station-claims/"+claimID(1)+"/decide", p.reviewed(1, "approved"), 200)["representation_id"].(string)
	path := "/v1/admin/station-representations/" + grant + "/state"
	told := func(status, message string) {
		t.Helper()
		store := stationpg.ClaimStore{Q: dbstationprofile.New(p.suite.Pool)}
		claim, err := stationapp.ClaimStatus(t.Context(), store, requester(1), claimID(1))
		if err != nil || claim.RepresentationStatus != status || claim.ReviewMessage != message {
			t.Fatalf("the person reads %q %q, want %q %q: %v", claim.RepresentationStatus, claim.ReviewMessage, status, message, err)
		}
	}
	const internal, message = "denúncia interna 77", "Suspensa: a empresa do posto pediu. Conteste por aqui."
	told("active", "conferido com a Receita")
	p.refused(who, "POST", path, map[string]any{"action": "suspend", "reason": internal}, 400, "station-claim.message-required")
	p.refused(who, "POST", path, map[string]any{"action": "suspend", "reason": internal, "message": "  "}, 400, "station-claim.message-required")
	p.refused(who, "POST", path, map[string]any{"action": "suspend", "reason": internal, "message": strings.Repeat("a", 501)}, 400, "admin.invalid")
	told("active", "conferido com a Receita")
	p.call(who, "POST", path, map[string]any{"action": "suspend", "reason": internal, "message": message}, 200)
	told("suspended", message)
	p.call(who, "POST", path, map[string]any{"action": "reactivate", "reason": internal}, 200)
	told("active", "conferido com a Receita")
	p.call(who, "POST", path, map[string]any{"action": "end", "reason": internal}, 200)
	told("revoked", "conferido com a Receita")
}

// VAL-17: two people ask for one station at the same minute and both send a
// document. Nobody has an authority before a decision, one approval gives one
// to who was approved and nothing to the other, and the decision that lost the
// race is a conflict. A representation belongs to an account, not to a company.
func TestStationClaims_VAL_17_TwoPeopleAskForOneStation(t *testing.T) {
	p, docs := newStations(t)
	p.request(docs, 1, station, registeredCNPJ, 5)
	p.request(docs, 2, station, registeredCNPJ, 5)
	authority := func(n int) bool {
		t.Helper()
		_, found, err := (stationpg.ReviewDecisions{Pool: p.suite.Pool}).ActiveGrant(t.Context(), requester(n), station)
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	if authority(1) || authority(2) {
		t.Fatal("an authority before any decision")
	}
	reviewers := []person{p.employee("Ana", "", "claims.read", "claims.decide"), p.employee("Beto", "", "claims.read", "claims.decide")}
	path := "/v1/admin/station-claims/" + claimID(1) + "/decide"
	body := p.reviewed(1, "approved")
	codes := make([]int, len(reviewers))
	var wait sync.WaitGroup
	for i, who := range reviewers {
		wait.Go(func() { codes[i] = p.send(who, "POST", path, body).Code })
	}
	wait.Wait()
	slices.Sort(codes)
	if !slices.Equal(codes, []int{200, 409}) {
		t.Fatalf("two decisions at once: %v", codes)
	}
	if !authority(1) || authority(2) {
		t.Fatalf("authorities %t and %t, want one and none", authority(1), authority(2))
	}
	got := p.scan(`SELECT concat_ws(' ',(SELECT state FROM profile_claims WHERE id=$1),(SELECT count(*) FROM claim_decisions),
		(SELECT count(*) FROM admin_audit_events e JOIN admin_sessions s ON s.id=e.session_id WHERE e.target_id=$2::text AND s.member_id IS NOT NULL))`, claimID(2), claimID(1))
	if got != "in_review 1 1" {
		t.Fatalf("the other request, the decisions and their audit: %q", got)
	}
}
