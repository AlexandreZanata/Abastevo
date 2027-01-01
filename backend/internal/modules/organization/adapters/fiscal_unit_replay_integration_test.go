//go:build integration

package adapters_test

import (
	"errors"
	"maps"
	"testing"

	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	reviewpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/adapters"
)

// B-BR-FIS-002, 007 and 207. An old receipt follows the establishment
// of the committed record, even when the member still holds the same role.
func TestFiscalUnitReplayAfterReassignment(t *testing.T) {
	x := expenseSplitFixture(t)
	_, home, branch := twoPlaces(t, x)
	local := x.as(t, "FINANCE", "UNIT")
	assign := func(place string) {
		t.Helper()
		if err := unitSchemaExec(t, x.legalFixtureState, `UPDATE org_units SET establishment_id=$2,revision=revision+1 WHERE org_id=$1 AND id=$3`,
			x.scope.OrgID().String(), place, x.unit); err != nil {
			t.Fatal(err)
		}
		x.call(t, local, fiscalRead, at(place, fiscalBody{}), 200, "", "")
	}
	assign(branch)
	sale := fiscalCommand(t, at(branch, fiscalBody{"kind": "SERVICE", "amount_centavos": 900}))
	id := sale["operation_id"]
	const reference = "SYNTHETIC-UNIT-207"
	paid := fiscalCommand(t, fiscalBody{"kind": "SETTLE", "entry_id": id, "revision": 1, "amount_centavos": 900, "method": "PIX", "reference": reference})
	commands := []struct {
		path string
		body fiscalBody
	}{
		{fiscalPost, sale},
		{"/fiscal/drafts/create", fiscalCommand(t, fiscalBody{"sale_id": id, "model": "NFSE"})},
		{fiscalSchedule, fiscalCommand(t, fiscalBody{"entry_id": id, "revision": 1, "schedule_revision": 0,
			"installments": []fiscalBody{{"due_date": "2099-12-31", "amount_centavos": 900}}})},
		{fiscalCashRecord, paid},
		{fiscalCashReconcile, statementBatch(t, fiscalBody{"entry_id": id, "original_id": paid["operation_id"], "revision": 2,
			"reference": reference, "amount_centavos": 900, "direction": "IN"})},
	}
	check := func(replay bool) {
		t.Helper()
		for _, c := range commands {
			got := x.call(t, local, c.path, c.body, 200, "", "")
			if got["replayed"] != replay || got["operation_id"] != c.body["operation_id"] {
				t.Fatal("unexpected receipt", c.path)
			}
		}
	}
	check(false)
	check(true)
	assign(home)
	x.call(t, local, fiscalRead, at(branch, fiscalBody{}), 404, "NOT_FOUND", "")
	for _, c := range commands {
		t.Run(c.path, func(t *testing.T) {
			status, code := 404, "NOT_FOUND"
			if c.path == fiscalCashReconcile {
				// A statement batch hides the reason a line cannot be matched.
				status, code = 409, "CONFLICT"
			}
			fresh := maps.Clone(c.body)
			fresh["operation_id"] = onboardingID(t)
			x.call(t, local, c.path, fresh, status, code, "")
			x.call(t, local, c.path, c.body, status, code, "")
		})
	}
	assign(branch)
	check(true)
}

// B-BR-FIS-201, 205, 206 and 207. The old company role cannot authorize
// another establishment through the first side of a composite command.
func TestFiscalUnitReplayAfterScopeReduction(t *testing.T) {
	x := expenseSplitFixture(t)
	entity, home := previewCompany(t, x)
	branch := x.branch(t, entity, previewBranch)
	member := x.as(t, "FINANCE", "ORG")
	choice := fiscalCommand(t, fiscalBody{"establishment_id": home})
	x.call(t, member, fiscalDefault, choice, 200, "", "")
	const sku = "REPLAY"
	x.fiscalEntry(t, at(home, fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": "UN", "quantity_milli": 3000, "amount_centavos": 3000}))
	order := fiscalCommand(t, move(home, branch, sku, 1000, 1))
	undo := fiscalCommand(t, fiscalBody{"kind": "REVERSAL", "original_id": order["operation_id"]})
	for _, cmd := range []fiscalBody{order, undo} {
		x.call(t, member, fiscalPost, cmd, 200, "", "")
	}
	line := func(place, reference string) fiscalBody {
		entry := x.fiscalEntry(t, at(place, fiscalBody{"kind": "SERVICE", "amount_centavos": 500}))
		return statementFlow(t, x, entry, "SETTLE", "IN", reference, 500, 1)
	}
	batch := statementBatch(t, line(home, "SYNTHETIC-UNIT-01"), line(branch, "SYNTHETIC-UNIT-02"))
	x.call(t, member, fiscalCashReconcile, batch, 200, "", "")
	if err := unitSchemaExec(t, x.legalFixtureState, `UPDATE org_units SET establishment_id=$2,revision=revision+1 WHERE org_id=$1 AND id=$3`,
		x.scope.OrgID().String(), home, x.unit); err != nil {
		t.Fatal(err)
	}
	matrixAssign(t, x.deviceFixtureState, member, "FINANCE", "UNIT", "ACTIVE")
	x.call(t, member, fiscalRead, at(home, fiscalBody{}), 200, "", "")
	for _, c := range []struct {
		path             string
		body             fiscalBody
		status           int
		code, permission string
	}{
		{fiscalDefault, choice, 403, "FORBIDDEN", "fiscal.ledger.manage"},
		{fiscalPost, order, 404, "NOT_FOUND", ""},
		{fiscalPost, undo, 404, "NOT_FOUND", ""},
		{fiscalCashReconcile, batch, 409, "CONFLICT", ""},
	} {
		t.Run(c.path, func(t *testing.T) {
			x.call(t, member, c.path, c.body, c.status, c.code, c.permission)
		})
	}
	matrixAssign(t, x.deviceFixtureState, member, "FINANCE", "ORG", "ACTIVE")
	for _, cmd := range []fiscalBody{order, undo} {
		if x.call(t, member, fiscalPost, cmd, 200, "", "")["replayed"] != true {
			t.Fatal("transfer receipt unavailable after restoring both sides")
		}
	}
	if x.call(t, member, fiscalCashReconcile, batch, 200, "", "")["replayed"] != true {
		t.Fatal("batch receipt unavailable after restoring both sides")
	}
}

// B-BR-FIS-143. ADMIN retains the ledger but cannot recover a cash opening.
func TestFiscalUnitReplayAfterFinanceLoss(t *testing.T) {
	x := expenseSplitFixture(t)
	member := x.as(t, "FINANCE", "ORG")
	opening := fiscalCommand(t, fiscalBody{"kind": "OPENING_CASH", "amount_centavos": 750})
	undo := fiscalCommand(t, fiscalBody{"kind": "REVERSAL", "original_id": opening["operation_id"]})
	for _, cmd := range []fiscalBody{opening, undo} {
		x.call(t, member, fiscalPost, cmd, 200, "", "")
	}
	matrixAssign(t, x.deviceFixtureState, member, "ADMIN", "ORG", "ACTIVE")
	for _, cmd := range []fiscalBody{opening, undo} {
		t.Run(cmd["kind"].(string), func(t *testing.T) {
			x.call(t, member, fiscalPost, cmd, 403, "FORBIDDEN", "fin.payment.record")
		})
	}
}

// B-BR-FIS-250. Keeping the ledger alone cannot recover a draft receipt.
func TestFiscalUnitReplayAfterPreparationLoss(t *testing.T) {
	x := expenseSplitFixture(t)
	catalog, err := audit.NewCatalog(fiscal.Definitions())
	if err != nil {
		t.Fatal(err)
	}
	authority, p := previewAuthority(x)
	store := fiscal.Store{Pool: x.f.Runtime, BetaWrites: true, Periods: reviewpg.PeriodGate{}, Authority: authority, Audit: auditpg.NewStore(x.f.Runtime, catalog)}
	amount := int64(500)
	sale, draft := onboardingID(t), onboardingID(t)
	if _, err := store.Post(t.Context(), p, sale, app.Input{Kind: "SERVICE", Amount: &amount}); err != nil {
		t.Fatal(err)
	}
	in := app.Prepare{SaleID: sale, Model: "NFSE"}
	if _, err := store.PrepareDraft(t.Context(), p, draft, in); err != nil {
		t.Fatal(err)
	}
	store.Authority = refusesStep{authority, app.PrepareDocument}
	if replay, err := store.PrepareDraft(t.Context(), p, draft, in); replay || !errors.Is(err, app.ErrDocumentDenied) {
		t.Fatal("draft receipt recovered after preparation right ended", replay, err)
	}
}
