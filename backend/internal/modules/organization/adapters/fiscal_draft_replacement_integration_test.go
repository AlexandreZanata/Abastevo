//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"sync"
	"testing"
)

const fiscalDraftCreate = "/fiscal/drafts/create"

// BUC-FIS-133. A sale prepared as NF-e becomes NFC-e and back. The report and
// the preview follow the current draft only.
func TestFiscalDraftReplacement(t *testing.T) {
	x := expenseSplitFixture(t)
	m := goodsRequest(t, x, "55")
	goodsDeclaration(t, x, 0, "94033000", "Mesa & suporte")
	sale, first := m["sale_id"].(string), m["draft_id"].(string)
	month, _ := x.fiscalMonth(t)
	swap := func(from, model string) fiscalBody {
		return fiscalCommand(t, fiscalBody{"sale_id": sale, "model": model, "replaces_id": from})
	}
	x.call(t, x.owner, goodsPath, m, 200, "", "")
	x.call(t, x.owner, fiscalDraftCreate, fiscalCommand(t, fiscalBody{"sale_id": sale, "model": "65"}), 409, "CONFLICT", "")
	x.call(t, x.owner, fiscalDraftCreate, swap(onboardingID(t), "65"), 409, "CONFLICT", "")
	x.call(t, x.owner, fiscalDraftCreate, swap(first, "55"), 409, "CONFLICT", "")
	x.call(t, x.owner, fiscalDraftCreate, swap(first, "NFSE"), 422, "VALIDATION_FAILED", "")
	x.call(t, x.as(t, "DRIVER", "ORG"), fiscalDraftCreate, swap(first, "65"), 403, "FORBIDDEN", "fiscal.ledger.manage")
	change := swap(first, "65")
	x.call(t, x.owner, fiscalDraftCreate, change, 200, "", "")
	if x.call(t, x.owner, fiscalDraftCreate, change, 200, "", "")["replayed"] != true {
		t.Fatal("replacement was repeated")
	}
	second := change["operation_id"].(string)
	x.call(t, x.owner, goodsPath, m, 404, "NOT_FOUND", "")
	x.call(t, x.owner, "/fiscal/products/read", fiscalBody{"draft_id": first}, 404, "NOT_FOUND", "")
	view := x.valid(t, "EnterpriseFiscalOverview", x.call(t, x.owner, "/fiscal/overview/read", fiscalBody{}, 200, "", ""))
	drafts := view["drafts"].([]any)
	if len(drafts) != 1 {
		t.Fatal("replaced draft still open", drafts)
	}
	wantFields(t, drafts[0].(fiscalBody), fiscalBody{"operation_id": second, "model": "65", "sale_id": sale})
	for _, raw := range view["entries"].([]any) {
		if e := raw.(fiscalBody); e["operation_id"] == sale {
			wantFields(t, e, fiscalBody{"draft_model": "65"})
		}
	}
	wantFields(t, x.call(t, x.owner, "/fiscal/report/read", fiscalBody{"month": month}, 200, "", ""), fiscalBody{"open_drafts": 1.0})
	x.call(t, x.owner, fiscalDraftCreate, swap(first, "65"), 409, "CONFLICT", "") // No longer current.

	// Three people change the same draft back. One succeeds.
	var group sync.WaitGroup
	start, codes := make(chan struct{}), make(chan int, 3)
	for i := range 3 {
		person := []matrixPerson{x.owner, x.finance, x.owner}[i]
		body, err := json.Marshal(swap(second, "55"))
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", deviceTestOrigin+x.base+fiscalDraftCreate, bytes.NewReader(body))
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
	if count[200] != 1 || count[409] != 2 {
		t.Fatal("competing replacements", count)
	}

	// A returned sale has no current draft to replace.
	x.fiscalEntry(t, fiscalBody{"kind": "RETURN", "original_id": sale})
	x.call(t, x.owner, fiscalDraftCreate, swap(second, "55"), 409, "CONFLICT", "")
	wantFields(t, x.call(t, x.owner, "/fiscal/report/read", fiscalBody{"month": month}, 200, "", ""), fiscalBody{"open_drafts": 0.0})
}

// B-BR-FIS-133. Once a numbered job uses the draft its model is fixed.
func TestFiscalDraftReplacementAfterReservation(t *testing.T) {
	x := expenseSplitFixture(t)
	m := goodsRequest(t, x, "55")
	goodsDeclaration(t, x, 0, "94033000", "Mesa & suporte")
	w, _, p, _ := nfeWorkers(t, x)
	nfeReserve(t, w, p, nfeApproval(t, x, m, 42))
	x.call(t, x.owner, fiscalDraftCreate, fiscalCommand(t, fiscalBody{"sale_id": m["sale_id"], "model": "65", "replaces_id": m["draft_id"]}), 409, "DRAFT_RESERVED", "")
	x.call(t, x.owner, goodsPath, m, 200, "", "")
	var rows int
	if err := x.f.Admin.QueryRow(t.Context(), "SELECT count(*) FROM org_fiscal_drafts WHERE org_id=$1", x.scope.OrgID().String()).Scan(&rows); err != nil || rows != 1 {
		t.Fatal("reserved draft replaced", rows, err)
	}
}
