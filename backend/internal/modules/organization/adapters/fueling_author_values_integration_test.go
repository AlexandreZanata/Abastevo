//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	exportpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// B-BR-EMP-635, BUC-EMP-346. Fifty litres returned and corrected to 48 reach
// the dashboards, files, statement and duplicate check as one cost. Nobody
// else, in this company or in another one, can send the change.
func TestCorrectedFuelingReachesEveryReaderOnceAndOnlyFromItsAuthor(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	x := expenseFixture(t)
	fx, d := x.deviceFixtureState, x.syncFixtureState
	outside := d
	outside.deviceFixtureState = devicesFixtureOn(t, legalFixtureFor(t, fx.f, x.onboarding, x.actor, x.flags))
	accounts := *fx.accounts
	// The other company's sessions start later, under their own fixed clock.
	accounts.Store, accounts.Clock = accountpg.NewPGStore(fx.f.Runtime), outside.accounts.Clock
	opts := enterprisesuite.Options{Enabled: true, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{48}, 32), Pool: fx.f.Runtime, Accounts: &accounts, ExportStorage: exportStorageConfig(t)}
	router := chi.NewRouter()
	if err := enterprisesuite.Register(router, opts); err != nil {
		t.Fatal(err)
	}
	handlers, err := enterprisesuite.ExportHandlers(opts)
	if err != nil {
		t.Fatal(err)
	}
	active := map[string]jobs.Handler{}
	for _, h := range handlers {
		active[h.Kind()] = h
	}
	dispatcher := jobs.Dispatcher{Queue: jobs.NewQueue(fx.f.Runtime), Kind: exportpg.BuildKind, Handlers: active, WorkerID: "corrected-fueling-test", LeaseTTL: time.Minute, RetryDelay: time.Millisecond}
	server := httptest.NewTLSServer(router)
	t.Cleanup(server.Close)
	server.Client().Timeout = 12 * time.Second
	org := fx.scope.OrgID().String()
	base := "/v1/orgs/" + org
	signed := meterIntakeHTTPFixture{syncFixtureState: d, server: server, path: base + "/sync/operations"}
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	post := func(path string, body map[string]any, status int, code string) map[string]any {
		t.Helper()
		return matrixCall(t, fx, router, owner, base+path, body, status, code, "", nil)
	}
	now := x.declaredNow(t)
	purchase := func(at time.Time, quantity, paid, reading string) string {
		t.Helper()
		op := x.op(t, d, at, func(_, p map[string]any) {
			p["quantity"], p["paid_total"] = quantity, paid
			p["reading"].(map[string]any)["value"] = reading
		})
		if ack := signed.dispatch(t, op, 200); ack.Result() != protocol.Accepted {
			t.Fatal("purchase refused", ack.Result(), ack.Code())
		}
		return op.Snapshot().Entity.ID
	}
	decide := func(id, kind, reason string, sequence, status int, code string) {
		t.Helper()
		post("/fuelings/"+id+"/review/decide", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": sequence, "decision": kind, "reason": reason}, status, code)
	}
	change := func(from deviceFixtureState, enrollment, kind, id string, revision int, body map[string]any) protocol.Operation {
		t.Helper()
		return syncHTTPOperation(t, from, enrollment, func(raw map[string]any) {
			raw["type"] = kind
			raw["entity"] = map[string]any{"type": "fueling", "id": id, "expected_revision": revision}
			raw["occurred_at"] = time.Now().UTC().Format(time.RFC3339Nano)
			raw["payload"] = body
		})
	}
	values := map[string]any{"quantity": "48000", "paid_total": "31152", "fill": "PARTIAL", "receipt_document_id": nil}
	id := purchase(now, "50000", "32450", "184330000")
	decide(id, "OPEN", "", 1, 200, "")
	decide(id, "RETURN", "Synthetic pump photo shows 48 litres", 2, 200, "")

	// A colleague of the same company and a member of another company hold
	// valid sessions, devices and signatures, but not this fueling.
	colleague := d
	colleague.person = deviceNewPerson(t, fx)
	colleague.source = meterHistoricalSource(t, fx, colleague.person)
	intruder := meterIntakeHTTPFixture{syncFixtureState: colleague, server: server, path: base + "/sync/operations"}
	outside.source = meterHistoricalSource(t, outside.deviceFixtureState, outside.person)
	foreign := meterIntakeHTTPFixture{syncFixtureState: outside, server: server, path: "/v1/orgs/" + outside.scope.OrgID().String() + "/sync/operations"}
	for _, kind := range []string{"fueling.correct", "fueling.cancel"} {
		body := values
		if kind == "fueling.cancel" {
			body = map[string]any{"reason": "Synthetic intrusion"}
		}
		intruder.dispatch(t, change(colleague.deviceFixtureState, colleague.source.EnrollmentID, kind, id, 1, body), 404)
		foreign.dispatch(t, change(outside.deviceFixtureState, outside.source.EnrollmentID, kind, id, 1, body), 404)
	}

	if ack := signed.dispatch(t, change(fx, d.source.EnrollmentID, "fueling.correct", id, 1, values), 200); ack.Result() != protocol.Accepted {
		t.Fatal("correction refused", ack.Result(), ack.Code())
	}
	// A returned record gets fresh arithmetic against the same frozen
	// references. No station was declared for this purchase.
	var captured bool
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*)=4 AND count(DISTINCT c.reference_source)=4
 AND bool_and(c.paid_cents=31152 AND c.quantity_milli=48000 AND original.paid_cents=32450
 AND c.insufficiency_reason='PLACE_UNKNOWN' AND c.difference_cents IS NULL)
 FROM org_price_comparisons c JOIN org_price_comparisons original
 ON (original.org_id,original.id,original.reference_source)=(c.org_id,c.previous_comparison_id,c.reference_source)
 WHERE c.org_id=$1 AND c.fueling_id=$2 AND c.fueling_revision=2`, org, id).Scan(&captured); err != nil || !captured {
		t.Fatal("missing or rewritten author correction reference", err)
	}
	// The same day already has this quantity and amount. The check reads the
	// corrected values, and the author's cancellation clears it.
	twin := purchase(x.declaredNow(t), "48000", "31152", "184340000")
	decide(id, "OPEN", "", 4, 200, "")
	view := post("/fuelings/"+id+"/review/read", map[string]any{}, 200, "")
	if view["suspected_duplicate"] != true || view["quantity"] != "48000" || len(view["warnings"].([]any)) != 0 {
		t.Fatal("corrected values did not reach the duplicate and arithmetic checks")
	}
	decide(id, "APPROVE", "", 5, 409, "CONFLICT")
	// B-BR-EMP-651: the reviewer keeps both, bound to the versions compared.
	pairs := view["duplicates"].([]any)
	if len(pairs) != 1 {
		t.Fatal("similar fueling not listed", pairs)
	}
	if pair := pairs[0].(map[string]any); pair["fueling_id"] != twin || pair["revision"] != float64(1) || pair["quantity"] != "48000" ||
		pair["paid_centavos"] != "31152" || pair["state"] != "SUBMITTED" || pair["decided"] != false || pair["reason"] != "" {
		t.Fatal("similar fueling differs", pair)
	}
	keep := func(id, other, operation, reason string, sequence, revision, status int, code string) map[string]any {
		t.Helper()
		return post("/fuelings/"+id+"/review/keep-both", map[string]any{"schema_version": 1, "operation_id": operation, "revision": sequence,
			"other_fueling_id": other, "other_revision": revision, "reason": reason}, status, code)
	}
	both := onboardingID(t)
	keep(id, twin, onboardingID(t), "", 5, 1, 422, "VALIDATION_FAILED")
	keep(id, id, onboardingID(t), "Two trips", 5, 1, 422, "VALIDATION_FAILED")
	keep(id, onboardingID(t), onboardingID(t), "Two trips", 5, 1, 404, "NOT_FOUND")
	keep(id, twin, onboardingID(t), "Two trips", 4, 1, 409, "CONFLICT")
	keep(id, twin, onboardingID(t), "Two trips", 5, 2, 409, "CONFLICT")
	if result := keep(id, twin, both, "Two trips on the same day", 5, 1, 200, ""); result["sequence"] != float64(5) || result["state"] != "IN_REVIEW" || result["replayed"] != false {
		t.Fatal("decision changed the record", result)
	}
	if result := keep(id, twin, both, "Two trips on the same day", 5, 1, 200, ""); result["replayed"] != true {
		t.Fatal("retry repeated the decision", result)
	}
	keep(id, twin, both, "Another reason", 5, 1, 409, "OPERATION_ID_REUSED")
	keep(twin, id, onboardingID(t), "Decided from the other side", 1, 2, 409, "CONFLICT")
	// The database refuses a decision outside the audited command, and keeps
	// the recorded one.
	for _, statement := range []string{
		`INSERT INTO org_fueling_duplicate_decisions SELECT org_id,fueling_id,other_id,revision+1,other_revision+1,opened_id,opened_sequence,gen_random_uuid(),actor_membership_id,reason FROM org_fueling_duplicate_decisions`,
		`UPDATE org_fueling_duplicate_decisions SET reason='Rewritten'`, `DELETE FROM org_fueling_duplicate_decisions`,
	} {
		err := database.WithOrgTx(t.Context(), fx.f.Runtime, fx.scope, func(tx pgx.Tx) error {
			_, err := tx.Exec(t.Context(), statement)
			return err
		})
		var refused *pgconn.PgError
		if !errors.As(err, &refused) || refused.Code != "23514" && refused.Code != "42501" {
			t.Fatal("unaudited decision accepted", statement, err)
		}
	}
	var visible int
	if err := database.WithOrgTx(t.Context(), fx.f.Runtime, outside.scope, func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), `SELECT count(*) FROM org_fueling_duplicate_decisions`).Scan(&visible)
	}); err != nil || visible != 0 {
		t.Fatal("another company sees the decision", visible, err)
	}
	for from, to := range map[string]string{id: twin, twin: id} {
		view := post("/fuelings/"+from+"/review/read", map[string]any{}, 200, "")
		pair := view["duplicates"].([]any)[0].(map[string]any)
		if view["suspected_duplicate"] != false || pair["fueling_id"] != to || pair["decided"] != true || pair["reason"] != "Two trips on the same day" {
			t.Fatal("decision does not cover both records", view)
		}
	}
	// Two more similar purchases: one approved with its pair, and one whose
	// correction raises the suspicion again.
	third := purchase(x.declaredNow(t), "48000", "31152", "184350000")
	if view := post("/fuelings/"+id+"/review/read", map[string]any{}, 200, ""); view["suspected_duplicate"] != true || len(view["duplicates"].([]any)) != 2 {
		t.Fatal("a new similar fueling was covered by the old decision", view)
	}
	decide(third, "OPEN", "", 1, 200, "")
	keep(third, id, onboardingID(t), "Third trip", 2, 2, 200, "")
	keep(third, twin, onboardingID(t), "Third trip", 2, 1, 200, "")
	decide(third, "RETURN", "Synthetic receipt shows another amount", 2, 200, "")
	if ack := signed.dispatch(t, change(fx, d.source.EnrollmentID, "fueling.correct", third, 1, map[string]any{"quantity": "48000", "paid_total": "31153", "fill": "PARTIAL", "receipt_document_id": nil}), 200); ack.Result() != protocol.Accepted {
		t.Fatal("third correction refused", ack.Result(), ack.Code())
	}
	if view := post("/fuelings/"+id+"/review/read", map[string]any{}, 200, ""); view["suspected_duplicate"] != true {
		t.Fatal("a corrected fueling kept the decision of its earlier version")
	}
	if ack := signed.dispatch(t, change(fx, d.source.EnrollmentID, "fueling.cancel", third, 2, map[string]any{"reason": "Synthetic repeated entry"}), 200); ack.Result() != protocol.Accepted {
		t.Fatal("third cancellation refused", ack.Result(), ack.Code())
	}
	if view := post("/fuelings/"+id+"/review/read", map[string]any{}, 200, ""); view["suspected_duplicate"] != false {
		t.Fatal("cancelled fueling still blocks the approval")
	}
	if ack := signed.dispatch(t, change(fx, d.source.EnrollmentID, "fueling.cancel", twin, 1, map[string]any{"reason": "Synthetic repeated entry"}), 200); ack.Result() != protocol.Accepted {
		t.Fatal("cancellation refused", ack.Result(), ack.Code())
	}
	decide(id, "APPROVE", "", 5, 200, "")

	kpis := map[string]map[string]any{}
	overview := post("/intelligence/kpis/overview", map[string]any{"dimension": "ORG", "include_pending": true}, 200, "")["overview"].(map[string]any)
	for _, entry := range overview["values"].([]any) {
		item := entry.(map[string]any)
		kpis[item["indicator_id"].(string)] = item
	}
	if kpis["IND-001"]["display_value"] != "31152" || kpis["IND-008"]["display_value"] != "31152" || kpis["IND-008"]["approved_count"] != float64(1) || kpis["IND-008"]["pending_count"] != float64(0) {
		t.Fatal("dashboard kept the original, pending or cancelled amount", kpis["IND-001"], kpis["IND-008"])
	}
	download := func(kind string) []byte {
		t.Helper()
		request := post("/reports/exports/request", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": kind, "parameters": map[string]any{}}, 202, "")
		if found, err := dispatcher.RunOnce(t.Context()); err != nil || !found {
			t.Fatal("export worker", found, err)
		}
		path := "/reports/exports/" + request["export"].(map[string]any)["export_id"].(string)
		grant := post(path+"/access", map[string]any{}, 200, "")
		content := post(path+"/content", map[string]any{"capability": grant["capability"]}, 200, "")
		data, err := base64.StdEncoding.DecodeString(content["content_base64"].(string))
		if err != nil || len(data) == 0 {
			t.Fatal("missing private file", err)
		}
		return data
	}
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(download("fin.accounting_competence.csv")), "\ufeff"))).ReadAll()
	if err != nil || len(rows) != 2 || rows[1][7] != "31152" || rows[1][8] != "31152" || rows[1][9] != "APPROVED" {
		t.Fatal("accounting file repeated or lost the corrected cost", err, len(rows))
	}
	statement := download("rpt.fueling_statement.pdf")
	if !bytes.Contains(statement, []byte("qty=48000")) || !bytes.Contains(statement, []byte("cents=31152 ")) || bytes.Contains(statement, []byte("qty=50000")) || bytes.Count(statement, []byte("cents=")) != 1 || bytes.Contains(statement, []byte(twin)) {
		t.Fatal("statement file does not hold only the approved revision")
	}
	// The card charged the corrected amount. The original one finds no match.
	source, approval, connection := onboardingID(t), onboardingID(t), onboardingID(t)
	for _, stmt := range []string{
		`INSERT INTO org_capabilities(org_id,capability,enabled) VALUES($1,'integrations',true)`,
		`INSERT INTO org_connector_approvals(org_id,id,revision,kind,provider_code,resource_id,maximum_bytes,maximum_items,decision,decision_ref,ready_at)
 SELECT $1,'` + approval + `',1,'FUEL_CARD_STATEMENT','synthetic-card','` + source + `',4096,3,'APPROVED','synthetic-statement-v1',clock_timestamp()`,
	} {
		if _, err := fx.f.Admin.Exec(t.Context(), stmt, org); err != nil {
			t.Fatal(err)
		}
	}
	cards := "/integrations/connections/"
	post(cards+"configure", map[string]any{"schema_version": 1, "operation_id": connection, "approval_id": approval, "approval_revision": 1, "label": "Synthetic cards"}, 200, "")
	post(cards+connection+"/activate", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 200, "")
	for paid, want := range map[string]string{"31152": "LINKED", "32450": "REVIEW_REQUIRED"} {
		preview := post(cards+connection+"/fuel-card/preview", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "source_account_id": source,
			"csv": "transaction_id,fueling_id,occurred_at,currency,paid_centavos\n" + onboardingID(t) + "," + id + "," + now.Format(time.RFC3339Nano) + ",BRL," + paid + "\n"}, 200, "")
		if status := preview["rows"].([]any)[0].(map[string]any)["status"]; status != want {
			t.Fatal("statement compared the wrong revision", paid, status)
		}
	}
	// B-BR-EMP-653: the approved fueling turns out to be of another vehicle.
	void := func(operation, reason string, tank any, sequence, status int, code string) map[string]any {
		t.Helper()
		return post("/fuelings/"+id+"/void", map[string]any{"schema_version": 1, "operation_id": operation, "revision": sequence, "reason": reason, "fuel_entered_tank": tank}, status, code)
	}
	if view := post("/fuelings/"+id+"/review/read", map[string]any{}, 200, ""); view["voidable"] != true {
		t.Fatal("owner cannot void", view)
	}
	voiding := onboardingID(t)
	// The ledger itself refuses a void that no audited command recorded.
	direct, err := fx.f.Runtime.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = direct.Exec(t.Context(), `SELECT set_config('anpfuel.org_id',$1,true)`, org); err == nil {
		_, err = direct.Exec(t.Context(), `INSERT INTO org_fueling_review_entries(org_id,fueling_id,sequence,revision,kind,state,reason,operation_id,actor_membership_id,fuel_entered_tank)
SELECT org_id,fueling_id,7,revision,'VOID','VOIDED','Synthetic unaudited',$3,actor_membership_id,false FROM org_fueling_review_entries WHERE org_id=$1 AND fueling_id=$2 AND sequence=6`, org, id, onboardingID(t))
	}
	_ = direct.Rollback(t.Context())
	if err == nil || !strings.Contains(err.Error(), "fueling reviewer unavailable") {
		t.Fatal("unaudited void", err)
	}
	void(onboardingID(t), " ", false, 6, 422, "VALIDATION_FAILED")
	void(onboardingID(t), "Wrong vehicle", nil, 6, 422, "VALIDATION_FAILED")
	void(onboardingID(t), "Wrong vehicle", false, 5, 409, "CONFLICT")
	period := "/finance/periods/" + view["reporting_day"].(string)[:7]
	post(period+"/close", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 200, "")
	void(onboardingID(t), "Wrong vehicle", false, 6, 409, "PERIOD_LOCKED")
	post(period+"/reopen", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 2, "reason": "Synthetic correction of an approved fueling"}, 200, "")
	// Two people void it at once: one decision stands and the other conflicts.
	voids, answers := []string{voiding, onboardingID(t)}, make([]*httptest.ResponseRecorder, 2)
	var race sync.WaitGroup
	for n, operation := range voids {
		raw, err := json.Marshal(map[string]any{"schema_version": 1, "operation_id": operation, "revision": 6, "reason": "Wrong vehicle", "fuel_entered_tank": false})
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, deviceTestOrigin+base+"/fuelings/"+id+"/void", bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", deviceTestOrigin)
		r.Header.Set("X-CSRF", owner.csrf)
		r.AddCookie(owner.cookie)
		answers[n] = httptest.NewRecorder()
		race.Go(func() { router.ServeHTTP(answers[n], r) })
	}
	race.Wait()
	if answers[0].Code != 200 {
		voiding, answers[0], answers[1] = voids[1], answers[1], answers[0]
	}
	var voided map[string]any
	if json.Unmarshal(answers[0].Body.Bytes(), &voided) != nil || answers[0].Code != 200 || answers[1].Code != 409 ||
		voided["state"] != "VOIDED" || voided["sequence"] != float64(7) || voided["replayed"] != false {
		t.Fatal("concurrent voids", answers[0].Code, answers[1].Code, voided)
	}
	if result := void(voiding, "Wrong vehicle", false, 6, 200, ""); result["replayed"] != true || result["state"] != "VOIDED" {
		t.Fatal("void replay", result)
	}
	void(onboardingID(t), "Again", false, 7, 409, "CONFLICT")
	decide(id, "OPEN", "", 7, 409, "CONFLICT")
	view = post("/fuelings/"+id+"/review/read", map[string]any{}, 200, "")
	last := view["history"].([]any)[6].(map[string]any)
	if view["state"] != "VOIDED" || view["voidable"] != false || last["kind"] != "VOID" || last["reason"] != "Wrong vehicle" || last["fuel_entered_tank"] != false {
		t.Fatal("voided record", view)
	}
	if ack := signed.dispatch(t, change(fx, d.source.EnrollmentID, "fueling.cancel", id, 2, map[string]any{"reason": "Synthetic late cancellation"}), 200); ack.Result() == protocol.Accepted || !ack.IsFinal() {
		t.Fatal("author changed a voided fueling", ack.Result(), ack.Code())
	}
	for _, entry := range post("/intelligence/kpis/overview", map[string]any{"dimension": "ORG", "include_pending": true}, 200, "")["overview"].(map[string]any)["values"].([]any) {
		if item := entry.(map[string]any); item["indicator_id"] == "IND-008" && item["approved_count"] != float64(0) {
			t.Fatal("dashboard still counts the voided fueling", item)
		}
	}
	if rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(download("fin.accounting_competence.csv")), "\ufeff"))).ReadAll(); err != nil || len(rows) != 1 {
		t.Fatal("accounting file still holds the voided cost", err, len(rows))
	}
	if again := purchase(x.declaredNow(t), "48000", "31152", "184360000"); post("/fuelings/"+again+"/review/read", map[string]any{}, 200, "")["suspected_duplicate"] != false {
		t.Fatal("a voided fueling blocks the one recorded in its place")
	}
	var once bool
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM org_expenses WHERE org_id=$1)=4
 AND (SELECT count(*) FROM org_expenses WHERE org_id=$1 AND fueling_id=$2 AND paid_centavos=32450)=1
 AND (SELECT count(*) FROM org_fuelings WHERE org_id=$1)=4
 AND (SELECT count(*) FROM org_fueling_review_entries WHERE org_id=$1 AND fueling_id=$2)=7
 AND NOT EXISTS (SELECT 1 FROM org_fuelings WHERE org_id=$3)
 AND NOT EXISTS (SELECT 1 FROM org_sync_operations WHERE org_id=$3)`, org, id, outside.scope.OrgID().String()).Scan(&once); err != nil || !once {
		t.Fatal("a correction, cancellation or refused attempt added a record", err)
	}
}
