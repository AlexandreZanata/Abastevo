//go:build integration

package adapters_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
)

// B-BR-FIS-210, 211 and 214. One establishment numbers both models at the same
// time. The same series, number and lot never meet, and no record moves to
// the other model.
func TestFiscalNFCeBesideNFe(t *testing.T) {
	x := expenseSplitFixture(t)
	invoice := goodsRequest(t, x, "55")
	entity, site := invoice["legal_entity_id"].(string), invoice["establishment_id"].(string)
	receipt := goodsAt(t, x, "65", entity, site)
	goodsDeclaration(t, x, 0, "94033000", "Mesa & suporte")
	w, other, p, _ := nfeWorkers(t, x)
	ctx, org := t.Context(), p.Scope.OrgID().String()
	left, right := nfeApproval(t, x, invoice, 42), nfeApproval(t, x, receipt, 42)
	// B-BR-FIS-241. Force the 65 attempt to sort first so that a model
	// filter applied after the one-row page would hide the 55 attempt.
	if left.a.OperationID < right.a.OperationID {
		left.a.OperationID, right.a.OperationID = right.a.OperationID, left.a.OperationID
	}
	if left.in.Series != right.in.Series || left.in.Number != right.in.Number || left.a.Lot != right.a.Lot || left.key == right.key {
		t.Fatal("the fixture must repeat series, number and lot")
	}
	done := make(chan error, 2)
	start := make(chan struct{})
	for _, run := range []struct {
		w fiscal.NFeWorker
		c nfeCommand
	}{{w, left}, {other, right}} {
		go func() {
			<-start
			replay, err := run.c.reserve(ctx, run.w, p)
			if replay {
				err = errors.New("unexpected replay")
			}
			done <- err
		}()
	}
	close(start)
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal("one model blocked the numbering of the other", err)
		}
	}
	nfeJournalCounts(t, x, [5]int{2, 2, 2, 2, 2})
	list, err := w.Numbers(ctx, p)
	want := []fiscal.JournalSeries{
		{EstablishmentID: site, Model: "55", Series: 1, First: 7, Last: 7, Reserved: 1, Open: 1, UnusedNumbers: []int64{}},
		{EstablishmentID: site, Model: "65", Series: 1, First: 7, Last: 7, Reserved: 1, Open: 1, UnusedNumbers: []int64{}},
	}
	if err != nil || !reflect.DeepEqual(list, want) {
		t.Fatalf("number report mixed the models: %+v %v", list, err)
	}
	open, more, err := w.Open(ctx, p)
	if err != nil || more || len(open) != 2 || open[0].Model == open[1].Model {
		t.Fatal("open report mixed the models", open, err)
	}
	due, err := w.Due(ctx, p.Scope, "", 1)
	if err != nil || len(due) != 1 || due[0].OperationID != left.a.OperationID {
		t.Fatal("the NF-e operator must see only model 55 before pagination", err)
	}
	due, err = w.Due(ctx, p.Scope, left.a.OperationID, 1)
	if err != nil || len(due) != 0 {
		t.Fatal("unexpected second NF-e page", err)
	}

	// The next number of each model follows its own counters.
	in := goodsAt(t, x, "65", entity, site)
	in["number"] = 8
	nfeReserve(t, w, p, nfeApproval(t, x, in, 43))
	in = goodsAt(t, x, "55", entity, site)
	in["number"] = 9
	if replay, err := nfeApproval(t, x, in, 44).reserve(ctx, w, p); replay || !errors.Is(err, app.ErrConflict) {
		t.Fatal("model 65 consumed a number of model 55", err)
	}

	// The database keeps one key per establishment and model, and a release
	// that omits the column still names 55.
	issuer := `INSERT INTO org_fiscal_nfe_issuers(org_id,issuer_key,establishment_id,first_lot`
	if code := journalSQL(t, w.Store.Pool, p, issuer+`) VALUES($1,repeat('a',64),$2,1)`, org, site); code != "23505" {
		t.Fatal("a second key for model 55 was stored", code)
	}
	if code := journalSQL(t, w.Store.Pool, p, issuer+`,model) VALUES($1,repeat('a',64),$2,1,'57')`, org, site); code != "23514" {
		t.Fatal("an unknown model was stored", code)
	}

	// A row that claims the other model opens nothing, signs nothing.
	if _, err = x.f.Admin.Exec(ctx, `ALTER TABLE org_fiscal_nfe_issuers DROP CONSTRAINT org_fiscal_nfe_issuers_model;
		UPDATE org_fiscal_nfe_issuers SET model=CASE model WHEN '55' THEN '65' ELSE '55' END`); err != nil {
		t.Fatal("simulate exchanged models", err)
	}
	for _, c := range []nfeCommand{left, right} {
		if _, err := w.Advance(context.WithoutCancel(ctx), p, c.a.OperationID); !errors.Is(err, app.ErrUnavailable) {
			t.Fatal("a record opened under the other model", c.in.Model, err)
		}
	}
	nfeJournalCounts(t, x, [5]int{2, 2, 3, 3, 3})
}

// B-BR-FIS-209 and 210. Both models take the establishment that made the
// sale. Each establishment then numbers its own invoices from the same
// first number and lot.
func TestFiscalNFCeOfTheSellingEstablishment(t *testing.T) {
	x := expenseSplitFixture(t)
	entity, home, branch := twoPlaces(t, x)
	goodsAt(t, x, "55", entity, home) // The ledger must know the product first.
	goodsDeclaration(t, x, 0, "94033000", "Mesa & suporte")
	w, _, p, _ := nfeWorkers(t, x)
	ctx := t.Context()
	places := []string{home, branch}
	for _, model := range []string{"55", "65"} {
		for i, place := range places {
			c := nfeApproval(t, x, goodsAt(t, x, model, entity, place), 42)
			elsewhere := c
			elsewhere.in.EstablishmentID = places[1-i]
			if replay, err := elsewhere.reserve(ctx, w, p); replay || !errors.Is(err, app.ErrMissing) {
				t.Fatal("an establishment numbered the sale of another", model, err)
			}
			nfeReserve(t, w, p, c)
		}
	}
	nfeJournalCounts(t, x, [5]int{4, 4, 4, 4, 4})
	list, err := w.Numbers(ctx, p)
	if err != nil || len(list) != 4 {
		t.Fatal("number report", list, err)
	}
	for _, s := range list {
		if s.EstablishmentID != home && s.EstablishmentID != branch || s.First != 7 || s.Reserved != 1 {
			t.Fatalf("one establishment took a number of the other: %+v", s)
		}
	}
}
