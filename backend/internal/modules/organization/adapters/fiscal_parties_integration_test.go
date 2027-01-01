//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	cap "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	"github.com/jackc/pgx/v5"
)

const (
	partyListPath   = "/fiscal/parties/list"
	partyReadPath   = "/fiscal/parties/read"
	partySavePath   = "/fiscal/parties/save"
	partyErasePath  = "/fiscal/parties/erase"
	partyDraftPath  = "/fiscal/parties/draft"
	partyChoosePath = "/fiscal/parties/choose"

	partyCPF   = "52998224725"
	partyBuyer = "ZZBUYER0000140"
)

func partyBody(edits productBody) productBody {
	out := productBody{"role": "CUSTOMER", "name": "Compradora sintética", "document": partyBuyer, "ie_indicator": "9", "state_registration": "",
		"street": "Rua do comprador", "street_number": "2", "complement": "", "district": "Centro", "postal_code": "78890000", "municipality_code": "5107925", "supplier_id": ""}
	maps.Copy(out, edits)
	return out
}

func partyCommand(t *testing.T, id string, revision int, edits productBody) productBody {
	t.Helper()
	return productBody{"schema_version": 1, "operation_id": onboardingID(t), "privacy_nonce": onboardingID(t), "party_id": id, "expected_revision": revision, "party": partyBody(edits)}
}

func (x splitFixture) party(t *testing.T, edits productBody) string {
	t.Helper()
	id := onboardingID(t)
	x.call(t, x.finance, partySavePath, partyCommand(t, id, 0, edits), 200, "", "")
	return id
}

func partyErasure(t *testing.T, id string, revision int) productBody {
	t.Helper()
	return productBody{"schema_version": 1, "operation_id": onboardingID(t), "party_id": id, "expected_revision": revision}
}

func partyChoice(t *testing.T, draft string, choice int, id string, revision int) productBody {
	t.Helper()
	out := productBody{"schema_version": 1, "operation_id": onboardingID(t), "draft_id": draft, "expected_choice": choice}
	if id != "" {
		out["party_id"], out["party_revision"] = id, revision
	}
	return out
}

// race sends every body at the same instant and counts the answers.
func (x splitFixture) race(t *testing.T, calls ...[2]any) map[int]int {
	t.Helper()
	var group sync.WaitGroup
	start, codes := make(chan struct{}), make(chan int, len(calls))
	for i, c := range calls {
		person := []matrixPerson{x.owner, x.finance}[i%2]
		raw, err := json.Marshal(c[1])
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", deviceTestOrigin+x.base+c[0].(string), bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", deviceTestOrigin)
		r.Header.Set("X-CSRF", person.csrf)
		r.AddCookie(person.cookie)
		group.Go(func() { <-start; w := httptest.NewRecorder(); x.router.ServeHTTP(w, r); codes <- w.Code })
	}
	close(start)
	group.Wait()
	close(codes)
	count := map[int]int{}
	for code := range codes {
		count[code]++
	}
	return count
}

// B-BR-FIS-230, 231, 232 and 235.
func TestFiscalPartyRegistry(t *testing.T) {
	x := expenseSplitFixture(t)
	read := func(id string, status int, code string) productBody {
		t.Helper()
		v := x.call(t, x.owner, partyReadPath, productBody{"party_id": id}, status, code, "")
		if status == 200 {
			x.valid(t, "EnterpriseFiscalPartyView", v)
		}
		return v
	}
	list := func(p matrixPerson, body productBody) []any {
		t.Helper()
		v := x.valid(t, "EnterpriseFiscalParties", x.call(t, p, partyListPath, body, 200, "", ""))
		return v["items"].([]any)
	}
	ana := onboardingID(t)
	first := partyCommand(t, ana, 0, productBody{"name": "Ana Fictícia", "document": partyCPF, "complement": "Sala 1"})
	for i := range 2 {
		if v := x.call(t, x.owner, partySavePath, first, 200, "", ""); v["replayed"] != (i == 1) || len(v) != 2 {
			t.Fatal("save receipt", v)
		}
	}
	// The nonce is part of the command. The same identifier cannot carry another.
	changed := maps.Clone(first)
	changed["privacy_nonce"] = onboardingID(t)
	x.call(t, x.owner, partySavePath, changed, 409, "OPERATION_ID_REUSED", "")
	x.call(t, x.owner, partySavePath, partyCommand(t, ana, 0, nil), 409, "CONFLICT", "")
	x.call(t, x.owner, partySavePath, partyCommand(t, onboardingID(t), 1, nil), 404, "NOT_FOUND", "")
	v := read(ana, 200, "")
	if v["revision"] != 1.0 || v["state"] != "ACTIVE" || v["document_kind"] != "CPF" || !reflect.DeepEqual(v["party"], first["party"]) {
		t.Fatal("first revision", v)
	}
	company := x.party(t, nil)
	x.call(t, x.owner, partySavePath, partyCommand(t, onboardingID(t), 0, productBody{"document": partyCPF}), 409, "PARTY_DOCUMENT_TAKEN", "")
	x.call(t, x.owner, partySavePath, partyCommand(t, company, 1, productBody{"document": partyCPF}), 409, "PARTY_DOCUMENT_TAKEN", "")
	for field, value := range (productBody{"role": "OTHER", "document": "52998224724", "ie_indicator": "1", "municipality_code": "5407925", "street": "", "name": "A"}) {
		x.call(t, x.owner, partySavePath, partyCommand(t, onboardingID(t), 0, productBody{field: value}), 422, "VALIDATION_FAILED", "")
	}

	rows := list(x.finance, productBody{"search": "ana fic"})
	if len(rows) != 1 {
		t.Fatal("search by name", rows)
	}
	row := rows[0].(productBody)
	raw, err := json.Marshal(rows)
	if err != nil || row["document_masked"] != "***.***.***-25" || len(row) != 7 || strings.Contains(string(raw), partyCPF) || strings.Contains(string(raw), "comprador") {
		t.Fatal("the list shows more than the name and a masked document", string(raw), err)
	}
	if rows := list(x.owner, productBody{"search": partyCPF}); len(rows) != 1 || rows[0].(productBody)["party_id"] != ana {
		t.Fatal("search by document", rows)
	}
	if rows := list(x.owner, productBody{"search": "%_"}); len(rows) != 0 {
		t.Fatal("search text became a pattern", rows)
	}
	if len(list(x.owner, productBody{"role": "SUPPLIER"})) != 0 || len(list(x.owner, productBody{"role": "CUSTOMER"})) != 2 {
		t.Fatal("role filter")
	}

	// A second revision replaces the first in the list and frees its document.
	x.call(t, x.finance, partySavePath, partyCommand(t, ana, 1, productBody{"name": "Ana Fictícia", "document": "", "role": "BOTH"}), 200, "", "")
	if v := read(ana, 200, ""); v["revision"] != 2.0 || v["document_kind"] != "" {
		t.Fatal("second revision", v)
	}
	if len(list(x.owner, productBody{"search": partyCPF})) != 0 || len(list(x.owner, productBody{"role": "SUPPLIER"})) != 1 || len(list(x.owner, productBody{})) != 2 {
		t.Fatal("an earlier revision is still listed")
	}
	x.call(t, x.finance, partySavePath, partyCommand(t, company, 1, productBody{"document": partyCPF}), 200, "", "")

	// Authority, session and body checks before any lookup.
	driver := x.as(t, "DRIVER", "ORG")
	for path, body := range map[string]productBody{partyListPath: {}, partyReadPath: {"party_id": ana}, partyDraftPath: {"draft_id": ana},
		partySavePath: partyCommand(t, ana, 2, nil), partyErasePath: partyErasure(t, ana, 2), partyChoosePath: partyChoice(t, ana, 0, ana, 2)} {
		x.call(t, driver, path, body, 403, "FORBIDDEN", "fiscal.ledger.manage")
		for _, header := range []string{"Origin", "X-CSRF", "Cookie"} {
			matrixCall(t, x.deviceFixtureState, x.router, x.owner, x.base+path, body, 401, "UNAUTHENTICATED", "", func(r *http.Request) { r.Header.Del(header) })
		}
		extra := maps.Clone(body)
		extra["org_id"] = onboardingID(t)
		x.call(t, x.owner, path, extra, 400, "MALFORMED", "")
	}

	// Another company sees nothing, and may hold the same person.
	other := secondCheckoutCompany(t, x)
	other.call(t, other.owner, partyReadPath, productBody{"party_id": ana}, 404, "NOT_FOUND", "")
	other.call(t, other.owner, partyErasePath, partyErasure(t, ana, 2), 404, "NOT_FOUND", "")
	other.call(t, other.owner, partySavePath, partyCommand(t, ana, 2, nil), 404, "NOT_FOUND", "")
	if v := other.call(t, other.owner, partyListPath, productBody{}, 200, "", ""); len(v["items"].([]any)) != 0 {
		t.Fatal("foreign parties listed")
	}
	other.call(t, other.owner, partySavePath, partyCommand(t, onboardingID(t), 0, productBody{"document": partyCPF}), 200, "", "")

	// Only a supplier in use of this company can be linked.
	supplier := func(c splitFixture, document string) string {
		t.Helper()
		id := onboardingID(t)
		c.call(t, c.owner, "/fleet/suppliers/create", map[string]any{"schema_version": 1, "operation_id": id, "kinds": []string{"PARTS"}, "name": "Peças Sul", "document": document}, 201, "", "")
		return id
	}
	mine, foreign := supplier(x, partyBuyer), supplier(other, partyBuyer)
	link := func(id string, edits productBody) productBody {
		return partyCommand(t, onboardingID(t), 0, mergeParty(edits, productBody{"supplier_id": id, "role": "SUPPLIER", "name": "Peças Sul"}))
	}
	x.call(t, x.owner, partySavePath, link(foreign, nil), 422, "VALIDATION_FAILED", "supplier_id:NOT_MATCHING")
	x.call(t, x.owner, partySavePath, link(mine, productBody{"document": partyCPF}), 409, "PARTY_DOCUMENT_TAKEN", "")
	x.call(t, x.owner, partySavePath, link(mine, productBody{"document": "11222333000181"}), 422, "VALIDATION_FAILED", "supplier_id:NOT_MATCHING")
	linked := link(mine, nil)
	x.call(t, x.owner, partySavePath, linked, 200, "", "")
	x.call(t, x.owner, "/fleet/suppliers/"+mine+"/archive", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 200, "", "")
	if v := read(linked["party_id"].(string), 200, ""); v["party"].(productBody)["supplier_id"] != mine {
		t.Fatal("lost supplier link", v)
	}
	x.call(t, x.owner, partySavePath, link(mine, productBody{"document": ""}), 422, "VALIDATION_FAILED", "supplier_id:NOT_MATCHING")

	// No party value reaches the audit, not even one that a guess could confirm.
	var stored string
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT string_agg(to_jsonb(a)::text,' ') FROM org_audit_events a WHERE org_id=$1 AND action LIKE 'fiscal.party.%'`,
		x.scope.OrgID().String()).Scan(&stored); err != nil || stored == "" {
		t.Fatal(err)
	}
	for _, private := range []string{partyCPF, partyBuyer, "Ana", "comprador", "78890000", first["privacy_nonce"].(string)} {
		if strings.Contains(stored, private) {
			t.Fatal("the audit holds a value of the person")
		}
	}

	// Simultaneous saves cannot give one document to two parties, nor write
	// one revision twice.
	const doc = "11222333000181"
	var same, twice [][2]any
	racing := x.party(t, productBody{"document": "", "name": "Empresa em corrida"})
	for range 4 {
		same = append(same, [2]any{partySavePath, partyCommand(t, onboardingID(t), 0, productBody{"document": doc})})
		twice = append(twice, [2]any{partySavePath, partyCommand(t, racing, 1, productBody{"document": ""})})
	}
	if got := x.race(t, same...); got[200] != 1 || got[409] != 3 {
		t.Fatal("same document", got)
	}
	if got := x.race(t, twice...); got[200] != 1 || got[409] != 3 {
		t.Fatal("same revision", got)
	}
}

func mergeParty(edits, base productBody) productBody {
	out := maps.Clone(base)
	maps.Copy(out, edits)
	return out
}

func TestFiscalPartyPages(t *testing.T) {
	x := expenseSplitFixture(t)
	const letters = "abcdefghijklmnopqrstuvwxyz"
	ids := map[string]bool{}
	for i := range 52 {
		ids[x.party(t, productBody{"document": "", "name": "Cliente " + strings.Repeat(letters[i%26:i%26+1], 1+i/26)})] = true
	}
	page := x.valid(t, "EnterpriseFiscalParties", x.call(t, x.owner, partyListPath, productBody{"role": "CUSTOMER"}, 200, "", ""))
	token := page["next_cursor"].(string)
	if page["more"] != true || len(page["items"].([]any)) != 50 || strings.Contains(token, "Cliente") {
		t.Fatal("first page", page["more"], len(page["items"].([]any)))
	}
	next := productBody{"role": "CUSTOMER", "cursor": token}
	rest := x.valid(t, "EnterpriseFiscalParties", x.call(t, x.owner, partyListPath, next, 200, "", ""))
	if rest["more"] != false || rest["next_cursor"] != "" || len(rest["items"].([]any)) != 2 {
		t.Fatal("last page", rest)
	}
	last := ""
	for _, raw := range append(page["items"].([]any), rest["items"].([]any)...) {
		row := raw.(productBody)
		if name := row["name"].(string); name <= last || !ids[row["party_id"].(string)] {
			t.Fatal("order or repetition", last, name)
		} else {
			last = name
		}
		delete(ids, row["party_id"].(string))
	}
	if len(ids) != 0 {
		t.Fatal("missing rows", len(ids))
	}
	x.call(t, x.owner, partyListPath, productBody{"cursor": token}, 400, "MALFORMED", "")
	x.call(t, x.finance, partyListPath, next, 400, "MALFORMED", "")
	// The position of a changed party still works. That of an erased one is gone.
	edge := page["items"].([]any)[49].(productBody)["party_id"].(string)
	x.call(t, x.owner, partySavePath, partyCommand(t, edge, 1, productBody{"document": "", "name": "Outro nome"}), 200, "", "")
	if v := x.call(t, x.owner, partyListPath, next, 200, "", ""); len(v["items"].([]any)) != 3 {
		t.Fatal("changed position", v)
	}
	x.call(t, x.owner, partyErasePath, partyErasure(t, edge, 2), 200, "", "")
	x.call(t, x.owner, partyListPath, next, 409, "CONFLICT", "")
}

// B-BR-FIS-233, 234 and 236.
func TestFiscalPartyFreezeAndErasure(t *testing.T) {
	x := expenseSplitFixture(t)
	org := x.scope.OrgID().String()
	m := goodsRequest(t, x, "55")
	goodsDeclaration(t, x, 0, "94033000", "Mesa & suporte")
	sale, draft := m["sale_id"].(string), m["draft_id"].(string)
	frozen := func() productBody {
		t.Helper()
		return x.valid(t, "EnterpriseFiscalPartyDraft", x.call(t, x.owner, partyDraftPath, productBody{"draft_id": draft}, 200, "", ""))
	}
	if v := frozen(); v["choice"] != 0.0 || v["reserved"] != false || v["model"] != "55" || v["frozen"] != nil {
		t.Fatal("draft without a choice", v)
	}
	before := x.call(t, x.owner, goodsPath, m, 200, "", "")["sha256"]
	buyer := x.party(t, nil)
	choose := partyChoice(t, draft, 0, buyer, 1)
	x.call(t, x.finance, partyChoosePath, choose, 200, "", "")
	if x.call(t, x.finance, partyChoosePath, choose, 200, "", "")["replayed"] != true {
		t.Fatal("choice repeated")
	}
	x.call(t, x.owner, partyChoosePath, partyChoice(t, draft, 0, buyer, 1), 409, "CONFLICT", "")
	x.call(t, x.owner, partyChoosePath, partyChoice(t, draft, 1, onboardingID(t), 1), 404, "NOT_FOUND", "")
	x.call(t, x.owner, partyChoosePath, partyChoice(t, draft, 1, buyer, 2), 409, "CONFLICT", "")
	x.call(t, x.owner, partyChoosePath, partyChoice(t, onboardingID(t), 0, buyer, 1), 404, "NOT_FOUND", "")
	seller := x.party(t, productBody{"role": "SUPPLIER", "document": ""})
	x.call(t, x.owner, partyChoosePath, partyChoice(t, draft, 1, seller, 1), 422, "VALIDATION_FAILED", "")
	if got := x.call(t, x.owner, goodsPath, m, 200, "", "")["sha256"]; got != before {
		t.Fatal("the choice changed the document")
	}

	// The registry moves on. The document keeps what was chosen.
	x.call(t, x.owner, partySavePath, partyCommand(t, buyer, 1, productBody{"street": "Rua nova"}), 200, "", "")
	v := frozen()
	kept := v["frozen"].(productBody)
	if v["choice"] != 1.0 || kept["revision"] != 1.0 || kept["party"].(productBody)["street"] != "Rua do comprador" {
		t.Fatal("the frozen revision moved", v)
	}
	x.call(t, x.owner, goodsPath, m, 200, "", "")
	moved := maps.Clone(m)
	moved["buyer_street"] = "Rua nova"
	x.call(t, x.owner, goodsPath, moved, 422, "VALIDATION_FAILED", "buyer:DIFFERS_FROM_PARTY")
	x.call(t, x.owner, partyChoosePath, partyChoice(t, draft, 1, buyer, 2), 200, "", "")
	x.call(t, x.owner, goodsPath, m, 422, "VALIDATION_FAILED", "buyer:DIFFERS_FROM_PARTY")
	x.call(t, x.owner, goodsPath, moved, 200, "", "")
	x.call(t, x.owner, partyChoosePath, partyChoice(t, draft, 2, "", 0), 200, "", "")
	if v := frozen(); v["choice"] != 3.0 || v["frozen"] != nil {
		t.Fatal("choice not removed", v)
	}
	x.call(t, x.owner, partyChoosePath, partyChoice(t, draft, 3, "", 0), 409, "CONFLICT", "")
	x.call(t, x.owner, goodsPath, m, 200, "", "")

	// Competing choices write one row.
	if got := x.race(t, [2]any{partyChoosePath, partyChoice(t, draft, 3, buyer, 2)}, [2]any{partyChoosePath, partyChoice(t, draft, 3, buyer, 2)},
		[2]any{partyChoosePath, partyChoice(t, draft, 3, buyer, 2)}); got[200] != 1 || got[409] != 2 {
		t.Fatal("competing choices", got)
	}

	// Another company cannot reach the draft or the party through a choice.
	other := secondCheckoutCompany(t, x)
	theirs := onboardingID(t)
	other.call(t, other.owner, partySavePath, partyCommand(t, theirs, 0, nil), 200, "", "")
	other.call(t, other.owner, partyDraftPath, productBody{"draft_id": draft}, 404, "NOT_FOUND", "")
	other.call(t, other.owner, partyChoosePath, partyChoice(t, draft, 4, theirs, 1), 404, "NOT_FOUND", "")
	x.call(t, x.owner, partyChoosePath, partyChoice(t, draft, 4, theirs, 1), 404, "NOT_FOUND", "")

	// Under the serving role, values cannot change or leave before the erasure.
	values := func(want int) {
		t.Helper()
		var n int
		if err := x.f.Admin.QueryRow(t.Context(), "SELECT count(*) FROM org_fiscal_party_details WHERE org_id=$1 AND party_id=$2", org, buyer).Scan(&n); err != nil || n != want {
			t.Fatal("stored values", n, want, err)
		}
	}
	direct := func(sql string, args ...any) (int64, error) {
		t.Helper()
		tx, err := x.f.Runtime.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(t.Context()) }()
		if _, err := tx.Exec(t.Context(), "SELECT set_config('anpfuel.org_id',$1,true)", org); err != nil {
			t.Fatal(err)
		}
		tag, err := tx.Exec(t.Context(), sql, args...)
		return tag.RowsAffected(), err
	}
	if n, err := direct("DELETE FROM org_fiscal_party_details"); err != nil || n != 0 {
		t.Fatal("deleted the values of an active party", n, err)
	}
	if n, err := direct("UPDATE org_fiscal_party_details SET name='x y'"); n != 0 {
		t.Fatal("changed a stored revision", n, err)
	}
	values(2)

	erase := partyErasure(t, buyer, 2)
	x.call(t, x.owner, partyErasePath, partyErasure(t, buyer, 1), 409, "CONFLICT", "")
	for i := range 2 {
		if v := x.call(t, x.owner, partyErasePath, erase, 200, "", ""); v["replayed"] != (i == 1) {
			t.Fatal("erasure receipt", v)
		}
	}
	values(0)
	v = x.valid(t, "EnterpriseFiscalPartyView", x.call(t, x.owner, partyReadPath, productBody{"party_id": buyer}, 200, "", ""))
	if v["state"] != "ERASED" || v["revision"] != 3.0 || v["party"] != nil {
		t.Fatal("an erased party still answers", v)
	}
	x.call(t, x.owner, partyErasePath, partyErasure(t, buyer, 3), 404, "NOT_FOUND", "")
	x.call(t, x.owner, partySavePath, partyCommand(t, buyer, 3, nil), 404, "NOT_FOUND", "")
	x.call(t, x.owner, partyChoosePath, partyChoice(t, draft, 4, buyer, 3), 404, "NOT_FOUND", "")
	if v := frozen(); v["choice"] != 4.0 || v["frozen"].(productBody)["state"] != "ERASED" || v["frozen"].(productBody)["party"] != nil {
		t.Fatal("the draft kept an erased person", v)
	}
	x.call(t, x.owner, goodsPath, moved, 422, "VALIDATION_FAILED", "buyer:PARTY_ERASED")
	if _, err := direct(`INSERT INTO org_fiscal_party_details(org_id,party_id,revision,role,name,document,ie_indicator,state_registration,street,street_number,complement,district,postal_code,municipality_code)
		VALUES($1,$2,1,'CUSTOMER','Ana','','9','','','','','','','')`, org, buyer); err == nil {
		t.Fatal("values returned to an erased party")
	}
	// The document is free again, and the draft can go on.
	x.call(t, x.owner, partySavePath, partyCommand(t, onboardingID(t), 0, nil), 200, "", "")
	x.call(t, x.owner, partyChoosePath, partyChoice(t, draft, 4, "", 0), 200, "", "")
	x.call(t, x.owner, goodsPath, m, 200, "", "")

	// An erasure and a change of the same revision cannot both succeed.
	raced := x.party(t, productBody{"document": ""})
	if got := x.race(t, [2]any{partyErasePath, partyErasure(t, raced, 1)}, [2]any{partySavePath, partyCommand(t, raced, 1, productBody{"document": ""})}); got[200] != 1 || got[409]+got[404] != 1 {
		t.Fatal("erasure against a change", got)
	}

	// The next draft of the sale starts without a choice and the old one ends.
	swap := productBody{"schema_version": 1, "operation_id": onboardingID(t), "sale_id": sale, "model": "65", "replaces_id": draft}
	x.call(t, x.owner, fiscalDraftCreate, swap, 200, "", "")
	x.call(t, x.owner, partyDraftPath, productBody{"draft_id": draft}, 404, "NOT_FOUND", "")
	x.call(t, x.owner, partyChoosePath, partyChoice(t, draft, 5, "", 0), 404, "NOT_FOUND", "")
	draft = swap["operation_id"].(string)
	if v := frozen(); v["choice"] != 0.0 || v["model"] != "65" {
		t.Fatal("the new draft inherited a choice", v)
	}
}

// B-BR-FIS-233. A numbered job fixes the buyer of its draft.
func TestFiscalPartyAfterReservation(t *testing.T) {
	x := expenseSplitFixture(t)
	m := goodsRequest(t, x, "55")
	goodsDeclaration(t, x, 0, "94033000", "Mesa & suporte")
	draft, buyer := m["draft_id"].(string), x.party(t, nil)
	x.call(t, x.owner, partyChoosePath, partyChoice(t, draft, 0, buyer, 1), 200, "", "")
	w, _, p, _ := nfeWorkers(t, x)
	nfeReserve(t, w, p, nfeApproval(t, x, m, 42))
	x.call(t, x.owner, partyChoosePath, partyChoice(t, draft, 1, "", 0), 409, "DRAFT_RESERVED", "")
	if v := x.call(t, x.owner, partyDraftPath, productBody{"draft_id": draft}, 200, "", ""); v["reserved"] != true || v["choice"] != 1.0 {
		t.Fatal("reserved draft", v)
	}
}

// B-BR-FIS-234. A service names its recipient too.
func TestFiscalPartyServicePreview(t *testing.T) {
	x := expenseSplitFixture(t)
	in := previewInput(t, x)
	recipient := productBody{"name": in["buyer_name"], "street": in["buyer_street"], "street_number": in["buyer_number"], "district": in["buyer_district"]}
	id := x.party(t, recipient)
	x.call(t, x.owner, partyChoosePath, partyChoice(t, in["draft_id"].(string), 0, id, 1), 200, "", "")
	checkPreview(t, x, in, previewProvider)
	wrong := maps.Clone(in)
	wrong["buyer_name"] = "Another buyer"
	x.call(t, x.owner, fiscalPreview, wrong, 422, "VALIDATION_FAILED", "buyer:DIFFERS_FROM_PARTY")

	// B-BR-FIS-264. The variant writes a CPF while the CNPJ is empty.
	person := syntheticLegalCPF(31)
	variant := productBody{"buyer_cpf": person, "iss_withheld_basis_points": 0, "unconditional_discount_centavos": 0}
	in["profile"], in["buyer_cnpj"], in["variant"] = "DOMESTIC_SIMPLES_SERVICE_V1", "", variant
	recipient["document"] = ""
	anonymous := x.party(t, recipient)
	x.call(t, x.owner, partyChoosePath, partyChoice(t, in["draft_id"].(string), 1, anonymous, 1), 200, "", "")
	x.call(t, x.owner, fiscalPreview, in, 422, "VALIDATION_FAILED", "buyer:DIFFERS_FROM_PARTY")
	recipient["document"] = person
	customer := x.party(t, recipient)
	x.call(t, x.owner, partyChoosePath, partyChoice(t, in["draft_id"].(string), 2, customer, 1), 200, "", "")
	answer := x.call(t, x.owner, fiscalPreview, in, 200, "", "")
	if !strings.Contains(answer["xml"].(string), "<toma><CPF>"+person+"</CPF>") || answer["signed"] != false {
		t.Fatal("the unsigned preview lost the frozen customer")
	}
	variant["buyer_cpf"] = syntheticLegalCPF(32)
	x.call(t, x.owner, fiscalPreview, in, 422, "VALIDATION_FAILED", "buyer:DIFFERS_FROM_PARTY")
}

// B-BR-FIS-034 and 236. Without a subscription nothing is recorded, but the
// request of a person can still be answered.
// B-BR-FIS-236: reading and erasing go on without the Fiscal subscription,
// without the company plan and while the company is suspended. Saving stops.
func TestFiscalPartyWithoutSubscription(t *testing.T) {
	for name, c := range map[string]struct {
		end  func(*testing.T, *splitFixture)
		code string
	}{
		"fiscal subscription": {func(t *testing.T, x *splitFixture) {
			x.router, _ = checkoutRouter(t, *x, x.f.RuntimePool(t, 4), fiscalCheckoutConfig(false))
		}, "ENTITLEMENT_REQUIRED"},
		"company plan": {func(t *testing.T, x *splitFixture) {
			var revision int64
			if err := x.f.Admin.QueryRow(t.Context(), "SELECT revision FROM org_capabilities WHERE org_id=$1 AND capability='organizations'", x.scope.OrgID().String()).Scan(&revision); err != nil {
				t.Fatal(err)
			}
			if _, err := x.flags.Set(t.Context(), x.scope, cap.Actor{AccountID: x.owner.account}, cap.Change{OperationID: onboardingID(t), Capability: "organizations", ExpectedRevision: revision}); err != nil {
				t.Fatal(err)
			}
		}, "ENTITLEMENT_REQUIRED"},
		"suspended company": {func(t *testing.T, x *splitFixture) {
			if _, err := x.f.Admin.Exec(t.Context(), "UPDATE organizations SET state='SUSPENDED',suspension_reason='SECURITY',revision=revision+1 WHERE org_id=$1", x.scope.OrgID().String()); err != nil {
				t.Fatal(err)
			}
		}, "ORG_SUSPENDED"},
	} {
		t.Run(name, func(t *testing.T) {
			x := expenseSplitFixture(t)
			id, driver := x.party(t, nil), x.as(t, "DRIVER", "ORG")
			c.end(t, &x)
			x.call(t, x.owner, partySavePath, partyCommand(t, id, 1, nil), 403, c.code, "")
			x.call(t, x.owner, partyReadPath, productBody{"party_id": id}, 200, "", "")
			x.call(t, driver, partyErasePath, partyErasure(t, id, 1), 403, "FORBIDDEN", "fiscal.ledger.manage")
			x.call(t, x.owner, partyErasePath, partyErasure(t, id, 1), 200, "", "")
			var n int
			if err := x.f.Admin.QueryRow(t.Context(), "SELECT count(*) FROM org_fiscal_party_details WHERE org_id=@org", pgx.NamedArgs{"org": x.scope.OrgID().String()}).Scan(&n); err != nil || n != 0 {
				t.Fatal("values left", n, err)
			}
		})
	}
}
