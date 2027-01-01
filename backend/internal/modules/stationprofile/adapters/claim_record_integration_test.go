//go:build integration

package adapters

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	stationprofile "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/stationprofile"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/application"
)

// claimDesk is one account that uses the private routes over the real stores.
type claimDesk struct {
	t       *testing.T
	pool    *pgxpool.Pool
	router  chi.Router
	station string
	storage *memoryProofBytes
}

const deskAccount = "11111111-1111-4111-8111-111111111111"

func newClaimDesk(t *testing.T) *claimDesk {
	t.Helper()
	pool, claims, station := freshClaimDB(t)
	d := &claimDesk{t: t, pool: pool, router: chi.NewRouter(), station: station, storage: &memoryProofBytes{}}
	sessions := func(context.Context, string, string) (string, error) { return deskAccount, nil }
	tx := Transactions{Pool: pool}
	ClaimHandler{Sessions: sessions, Ports: application.ClaimPorts{Store: claims, Tx: tx, Clock: time.Now, NewID: newReviewID,
		OperatorOf: func(context.Context, string) (string, string, bool, error) {
			return "04218406000104", "registry", true, nil
		},
	}}.RegisterRoutes(d.router)
	ProofHandler{Sessions: sessions, Ports: application.ProofPorts{Proofs: ProofStore{Q: stationprofile.New(pool)}, Claims: claims, Tx: tx,
		Clock: time.Now, NewID: newReviewID, Bytes: d.storage}}.RegisterRoutes(d.router)
	return d
}

func (d *claimDesk) post(path string, body map[string]any, want int) (answer map[string]any, raw string) {
	d.t.Helper()
	body["family_id"], body["access_token"] = "synthetic", "synthetic"
	payload, _ := json.Marshal(body)
	r := httptest.NewRequestWithContext(d.t.Context(), http.MethodPost, path, bytes.NewReader(payload))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	d.router.ServeHTTP(w, r)
	if w.Code != want {
		d.t.Fatalf("%s = %d, want %d: %s", path, w.Code, want, w.Body)
	}
	raw = w.Body.String()
	if err := json.Unmarshal([]byte(raw), &answer); err != nil {
		d.t.Fatal(err)
	}
	return answer, raw
}

func (d *claimDesk) open(station, key string) map[string]any {
	d.t.Helper()
	claim, _ := d.post("/v1/stations/"+station+"/claims", map[string]any{"role": "administrator", "scopes": []string{"profile.edit"}, "client_key": key}, 201)
	return claim
}

func (d *claimDesk) document(claim map[string]any, text string, want int) (map[string]any, string) {
	d.t.Helper()
	return d.post("/v1/profile/claims/"+claim["id"].(string)+"/proof", map[string]any{"declaration_id": claim["declaration_id"], "filename": "declaracao.pdf",
		"content_type": "application/pdf", "kind": "mandate", "content_base64": base64.StdEncoding.EncodeToString([]byte("%PDF-1.7\n" + text))}, want)
}

func (d *claimDesk) events() []string {
	d.t.Helper()
	rows, err := d.pool.Query(d.t.Context(), `SELECT concat_ws(' ',actor,action,reason,
		CASE WHEN target_id=claim_id THEN 'claim' WHEN EXISTS (SELECT 1 FROM claim_proofs p WHERE p.id=target_id AND p.claim_id=e.claim_id) THEN 'document'
			WHEN EXISTS (SELECT 1 FROM representation_grants g WHERE g.id=target_id AND g.claim_id=e.claim_id) THEN 'authority' END)
		FROM station_claim_events e ORDER BY occurred_at, action`)
	if err != nil {
		d.t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		d.t.Fatal(err)
	}
	return out
}

func (d *claimDesk) exec(sql string, args ...any) {
	d.t.Helper()
	if _, err := d.pool.Exec(d.t.Context(), sql, args...); err != nil {
		d.t.Fatal(err)
	}
}

// BR-CLAIM-038: what an account or the system does to a request leaves one
// record with the change, once however often it is repeated, and a refused step
// leaves none. Nobody changes a record afterwards.
func TestClaimStepsWithoutAReviewerAreAudited(t *testing.T) {
	d := newClaimDesk(t)
	check := func(step string, want ...string) {
		t.Helper()
		if got := d.events(); !slices.Equal(got, want) {
			t.Fatalf("%s: %q, want %q", step, got, want)
		}
	}
	const submitted, received, cancelled = "ACCOUNT claim.claim.submitted requested claim", "ACCOUNT claim.proof.received requested document", "ACCOUNT claim.claim.cancelled requested claim"
	claim := d.open(d.station, "first")
	d.post("/v1/stations/"+d.station+"/claims", map[string]any{"role": "administrator", "scopes": []string{"profile.edit"}, "client_key": "first"}, 200)
	check("open and repeat", submitted)
	d.document(claim, "mesmo documento", 201)
	d.document(claim, "mesmo documento", 200)
	check("document and repeat", submitted, received)
	d.document(claim, "/JavaScript", 400)
	check("refused document", submitted, received)
	path := "/v1/profile/claims/" + claim["id"].(string) + "/cancel"
	together(t, 4, application.ErrClaimClosed, func(int) error {
		return application.CancelClaim(t.Context(), ClaimStore{Q: stationprofile.New(d.pool)}, deskAccount, claim["id"].(string))
	})
	d.post(path, map[string]any{}, 409)
	check("cancellations at once", submitted, received, cancelled)

	// The deletion of the account ends an open request and a representation.
	second, third := d.open(d.station, "second"), d.open(anotherStation(t, d.pool), "third")
	d.exec(`UPDATE profile_claims SET state='approved' WHERE id=$1`, third["id"])
	d.exec(`WITH dec AS (INSERT INTO claim_decisions(id,claim_id,reviewer,decision,reason,policy_version) VALUES (gen_random_uuid(),$1,'owner','approved','conferido','profile-v1') RETURNING id)
		INSERT INTO representation_grants(id,account_id,station_id,operator_cnpj,role,scopes,claim_id,decision_id)
		SELECT gen_random_uuid(),c.account_id,c.station_id,c.operator_cnpj,c.role,c.scopes,c.id,dec.id FROM profile_claims c, dec WHERE c.id=$1`, third["id"])
	before := len(d.events())
	for range 2 {
		if err := pgx.BeginFunc(t.Context(), d.pool, func(tx pgx.Tx) error { return EraseAccount(t.Context(), tx, deskAccount) }); err != nil {
			t.Fatal(err)
		}
	}
	got := d.events()[before:]
	slices.Sort(got)
	if want := []string{"SYSTEM claim.authority.revoked account-deleted authority", "SYSTEM claim.claim.cancelled account-deleted claim"}; !slices.Equal(got, want) {
		t.Fatalf("deleted account with %v: %q, want %q", second["id"], got, want)
	}
	for _, change := range []string{`UPDATE station_claim_events SET reason='requested'`, `DELETE FROM station_claim_events`, `TRUNCATE station_claim_events`} {
		if _, err := d.pool.Exec(t.Context(), change); err == nil {
			t.Fatalf("%s changed the audit", change)
		}
	}
}

// BR-CLAIM-012: the sender sees kind, size, time and outcome of each document.
// The content, a CPF and the signer stay in the private storage: they are in no
// answer, no log and no row, which is where jobs, events and exports read from.
func TestSenderSeesTheDocumentButNeverItsContent(t *testing.T) {
	d := newClaimDesk(t)
	var logs bytes.Buffer
	kept := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(kept) })
	const signer, cpf = "Fulana Sintética de Tal", "529.982.247-25"
	content := "assinado por " + signer + " CPF " + cpf
	claim := d.open(d.station, "first")
	sent, rawSent := d.document(claim, content, 201)
	status, rawStatus := d.post("/v1/profile/claims/"+claim["id"].(string)+"/status", map[string]any{}, 200)
	_, rawMine := d.post("/v1/profile/claims/mine", map[string]any{}, 200)
	_, rawRefused := d.document(claim, content+" /JavaScript", 400)

	documents, _ := status["documents"].([]any)
	if len(documents) != 1 {
		t.Fatalf("documents %v", status["documents"])
	}
	document := documents[0].(map[string]any)
	size := float64(len("%PDF-1.7\n" + content))
	for name, answer := range map[string]map[string]any{"receipt": sent, "status": document} {
		received, err := time.Parse(time.RFC3339, fmt.Sprint(answer["received_at"]))
		if answer["kind"] != "mandate" || answer["bytes"] != size || answer["status"] != "received" || err != nil || time.Since(received) > time.Minute {
			t.Errorf("%s: %v", name, answer)
		}
	}
	d.exec(`UPDATE claim_proofs SET status='rejected'`)
	after, _ := d.post("/v1/profile/claims/"+claim["id"].(string)+"/status", map[string]any{}, 200)
	if got := after["documents"].([]any)[0].(map[string]any)["status"]; got != "rejected" {
		t.Errorf("outcome %v", got)
	}

	if len(d.storage.objects) != 1 {
		t.Fatalf("%d documents in the private storage", len(d.storage.objects))
	}
	var key string
	for key = range d.storage.objects {
	}
	private := []string{signer, cpf, "52998224725", base64.StdEncoding.EncodeToString([]byte(content))[:24]}
	for name, text := range map[string]string{"receipt": rawSent, "status": rawStatus, "list": rawMine, "refusal": rawRefused, "log": logs.String(), "database": everyRow(t, d.pool)} {
		for _, secret := range private {
			if strings.Contains(text, secret) {
				t.Errorf("%s has %q", name, secret)
			}
		}
		if name != "database" && (strings.Contains(text, key) || strings.Contains(text, "sha256") || strings.Contains(text, "declaracao.pdf")) {
			t.Errorf("%s tells where the document is: %s", name, text)
		}
	}
}

// everyRow is the whole database as text.
func everyRow(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	rows, err := pool.Query(t.Context(), `SELECT format('%I.%I',schemaname,tablename) FROM pg_tables WHERE schemaname NOT IN ('pg_catalog','information_schema','topology','tiger')`)
	if err != nil {
		t.Fatal(err)
	}
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(tables) < 100 {
		t.Fatal(len(tables), err)
	}
	var all strings.Builder
	for _, table := range tables {
		var text string
		if err := pool.QueryRow(t.Context(), `SELECT COALESCE(string_agg(r::text, E'\n'),'') FROM (SELECT * FROM `+table+` LIMIT 5000) r`).Scan(&text); err != nil {
			t.Fatal(table, err)
		}
		all.WriteString(text)
	}
	if !strings.Contains(all.String(), deskAccount) {
		t.Fatal("the rows of the request were not read")
	}
	return all.String()
}

// BR-CLAIM-036: a challenge that no document used is erased 24 hours after it
// expired. A younger one, and one that a document used, stay. The request goes
// on: its owner reads it, repeats it and asks for the next challenge.
func TestUnusedChallengesAreErasedAfterADay(t *testing.T) {
	d := newClaimDesk(t)
	old, young := d.open(d.station, "old"), d.open(anotherStation(t, d.pool), "young")
	used := d.open(anotherStation(t, d.pool), "used")
	d.document(used, "documento", 201)
	expire := func(claim map[string]any, hours float64) {
		t.Helper()
		d.exec(`UPDATE claim_declarations SET expires_at=now()-make_interval(secs=>$2*3600) WHERE claim_id=$1`, claim["id"], hours)
	}
	reissued, _ := d.post("/v1/profile/claims/"+old["id"].(string)+"/reissue", map[string]any{}, 200)
	expire(old, 24.01)
	expire(young, 23.99)
	expire(used, 48)
	left := func() string {
		t.Helper()
		var out string
		if err := d.pool.QueryRow(t.Context(), `SELECT string_agg(concat_ws(' ',c.client_key,d.version,d.state,d.declaration<>'',d.expected_digest<>'',d.nonce_digest NOT LIKE 'erased:%'),', ' ORDER BY c.client_key,d.version)
			FROM claim_declarations d JOIN profile_claims c ON c.id=d.claim_id`).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	store := ProofStore{Q: stationprofile.New(d.pool)}
	for i, want := range []int64{1, 1, 0} { // one at a time, and then nothing more
		if erased, err := store.EraseUnusedChallenges(t.Context(), 1); err != nil || erased != want {
			t.Fatalf("pass %d erased %d, %v", i, erased, err)
		}
	}
	const want = "old 1 superseded f f f, old 2 expired f f f, used 1 active t t t, young 1 active t t t"
	if got := left(); got != want {
		t.Fatalf("challenges %q, want %q", got, want)
	}
	again, _ := d.post("/v1/stations/"+d.station+"/claims", map[string]any{"role": "administrator", "scopes": []string{"profile.edit"}, "client_key": "old"}, 200)
	status, _ := d.post("/v1/profile/claims/"+old["id"].(string)+"/status", map[string]any{}, 200)
	for name, answer := range map[string]map[string]any{"repeat": again, "status": status} {
		if answer["id"] != old["id"] || answer["declaration_id"] != reissued["declaration_id"] || answer["declaration_state"] != "expired" || answer["declaration"] != "" {
			t.Errorf("%s: %v", name, answer)
		}
	}
	if next, _ := d.post("/v1/profile/claims/"+old["id"].(string)+"/reissue", map[string]any{}, 200); next["version"] != 3.0 || next["declaration"] == "" || next["declaration_state"] != "active" {
		t.Errorf("next challenge %v", next)
	}
}

// BR-CLAIM-003: a request for a station that the catalog does not have is
// refused, and nothing of it stays.
func TestClaimForAnUnknownStationIsRefused(t *testing.T) {
	d := newClaimDesk(t)
	d.post("/v1/stations/99999999-9999-4999-8999-999999999999/claims", map[string]any{"role": "administrator", "scopes": []string{"profile.edit"}, "client_key": "first"}, 400)
	d.post("/v1/stations/not-a-station/claims", map[string]any{"role": "administrator", "scopes": []string{"profile.edit"}, "client_key": "second"}, 400)
	var left string
	if err := d.pool.QueryRow(t.Context(), `SELECT concat_ws(' ',(SELECT count(*) FROM profile_claims),(SELECT count(*) FROM claim_declarations),(SELECT count(*) FROM station_claim_events),(SELECT count(*) FROM directory_stations))`).Scan(&left); err != nil || left != "0 0 0 1" {
		t.Fatalf("left %q, %v", left, err)
	}
}
