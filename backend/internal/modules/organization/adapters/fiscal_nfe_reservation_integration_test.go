//go:build integration

package adapters_test

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"testing"
	"time"

	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

func nfeRace(t *testing.T, p app.Principal, a, b fiscal.NFeWorker, left, right nfeCommand, same bool) {
	t.Helper()
	type result struct {
		replay bool
		err    error
	}
	ready := make(chan struct{})
	done := make(chan result, 2)
	run := func(w fiscal.NFeWorker, c nfeCommand) {
		<-ready
		replay, err := c.reserve(t.Context(), w, p)
		done <- result{replay, err}
	}
	go run(a, left)
	go run(b, right)
	close(ready)
	first, second := <-done, <-done
	if first.err != nil || first.replay {
		first, second = second, first
	}
	if first.err != nil || first.replay || second.replay != same ||
		same && second.err != nil || !same && !errors.Is(second.err, app.ErrConflict) {
		t.Fatal("expected one reservation and one replay or conflict", first.err, second.err)
	}
}

// B-BR-FIS-039. A failed first step rolls back the issuer, both counters,
// the audited command and the job. Two independent operators then compete.
func TestFiscalNFeReservation(t *testing.T) { fiscalNFeReservation(t, "55") }

// The same scenario must hold for a consumer invoice (B-BR-FIS-210).
func TestFiscalNFCeReservation(t *testing.T) { fiscalNFeReservation(t, "65") }

func fiscalNFeReservation(t *testing.T, model string) {
	t.Helper()
	x := expenseSplitFixture(t)
	m := goodsRequest(t, x, model)
	goodsDeclaration(t, x, 0, "94033000", "Mesa & suporte")
	w, other, p, _ := nfeWorkers(t, x)
	ctx := t.Context()
	first := nfeApproval(t, x, m, 42)
	finance := x
	finance.owner = x.finance
	_, accountant := previewAuthority(finance)
	if replay, err := first.reserve(ctx, w, accountant); replay || !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("ledger access substituted for legal authority", err)
	}
	// Each entry point refuses the declarations of the other model.
	crossed := first
	crossed.in.Model = map[string]string{"55": "65", "65": "55"}[model]
	if replay, err := w.Reserve(ctx, p, first.a, app.GoodsPreviewInput{Model: "65"}); replay || !errors.Is(err, app.ErrInvalid) {
		t.Fatal("NFC-e reached the model 55 entry", err)
	}
	if replay, err := crossed.reserve(ctx, w, p); replay || err == nil {
		t.Fatal("reservation crossed models", err)
	}
	for _, change := range []func(*fiscal.NFeWorker, *nfeCommand){
		func(w *fiscal.NFeWorker, _ *nfeCommand) { w.Store.BetaWrites = false },
		func(w *fiscal.NFeWorker, _ *nfeCommand) { w.Authorize = nil },
		func(w *fiscal.NFeWorker, _ *nfeCommand) { w.Policy = nil },
		func(w *fiscal.NFeWorker, _ *nfeCommand) { w.Policy = (*nfeTestPolicy)(nil) },
		func(w *fiscal.NFeWorker, _ *nfeCommand) { w.Vault = nil },
		func(w *fiscal.NFeWorker, _ *nfeCommand) { w.LeafDER = []byte("other synthetic leaf") },
		// BR-FIS-006. A usable certificate that was not in the review.
		func(w *fiscal.NFeWorker, _ *nfeCommand) {
			key, der := nfeTestIdentity()
			if w.LeafDER = renewedLeaf(key, []byte(der)); !nfe.CompatibleLeaf55(w.LeafDER, time.Date(2026, 12, 22, 15, 0, 0, 0, time.UTC)) {
				t.Fatal("the renewed certificate must be usable")
			}
		},
		// A matching hash cannot authorize a certificate the signer cannot use.
		func(w *fiscal.NFeWorker, c *nfeCommand) {
			w.LeafDER = []byte("unparseable approved signing credential")
			c.a.LeafHash = fmt.Sprintf("%x", sha256.Sum256(w.LeafDER))
		},
		func(_ *fiscal.NFeWorker, c *nfeCommand) { c.a.ReviewerID = p.Actor.AccountID },
		func(_ *fiscal.NFeWorker, c *nfeCommand) { c.a.Expires = 1 },
		func(_ *fiscal.NFeWorker, c *nfeCommand) { c.in.IssuerStreet = "Other" },
	} {
		bad, c := w, first
		change(&bad, &c)
		if replay, err := c.reserve(ctx, bad, p); replay || !errors.Is(err, app.ErrLegalDenied) {
			t.Fatal("unapproved reservation admitted", err)
		}
	}
	// Intentionally revoke only the final INSERT on one private login.
	login := pgx.Identifier{w.Store.Pool.Config().ConnConfig.User}.Sanitize()
	if _, err := x.f.Admin.Exec(ctx, "REVOKE INSERT ON public.org_fiscal_nfe_steps FROM "+login); err != nil {
		t.Fatal("inject journal write failure")
	}
	if replay, err := first.reserve(ctx, w, p); replay || !errors.Is(err, app.ErrUnavailable) {
		t.Fatal("partial reservation survived a journal write failure", err)
	}
	nfeJournalCounts(t, x, [5]int{})
	if _, err := x.f.Admin.Exec(ctx, "GRANT INSERT ON public.org_fiscal_nfe_steps TO "+login); err != nil {
		t.Fatal("restore disposable operator")
	}
	nfeRace(t, p, w, other, first, first, true)
	nfeJournalCounts(t, x, [5]int{1, 1, 1, 1, 1})
	conflict := func(actor app.Principal, c nfeCommand) {
		t.Helper()
		if replay, err := c.reserve(ctx, other, actor); replay || !errors.Is(err, app.ErrConflict) {
			t.Fatal("reused operation, number, draft or lot", err)
		}
	}
	changed := first
	changed.a.Expires++
	conflict(p, changed)
	another := x
	another.owner = x.as(t, "OWNER", "ORG")
	_, actor := previewAuthority(another)
	conflict(actor, first)
	duplicated := maps.Clone(m)
	duplicated["number"] = 8
	conflict(p, nfeApproval(t, x, duplicated, 43))
	next := func() productBody {
		return goodsAt(t, x, model, first.in.EntityID, first.in.EstablishmentID)
	}
	order := next()
	order["issued_at"] = "2026-11-21T10:00:00-04:00"
	order["numeric_code"] = "90724521"
	conflict(p, nfeApproval(t, x, order, 43)) // same number under a new key
	order["number"] = 9
	conflict(p, nfeApproval(t, x, order, 43)) // gap in number
	order["number"] = 8
	conflict(p, nfeApproval(t, x, order, 44)) // gap in lot
	second := nfeApproval(t, x, order, 43)
	changed = second
	changed.a.FirstNumber = 8
	conflict(p, changed)
	changed = second
	changed.a.FirstLot = 43
	conflict(p, changed)
	nfeReserve(t, other, p, second)
	// Series counters are independent but one issuer has just one lot 44.
	left, right := next(), next()
	left["series"], right["series"] = 2, 3
	conflict(p, nfeApproval(t, x, left, 43))
	nfeRace(t, p, w, other, nfeApproval(t, x, left, 44), nfeApproval(t, x, right, 44), false)
	nfeJournalCounts(t, x, [5]int{1, 2, 3, 3, 3})

	// A different full establishment CNPJ gets independent counters.
	branch := x.call(t, x.owner, "/legal-entities/"+first.in.EntityID+"/establishments/create", productBody{
		"schema_version": 1, "operation_id": onboardingID(t), "revision": 1, "cnpj": previewBranch,
		"declared_role": "BRANCH", "municipality_code": "5107925"}, 201, "", "")
	site := branch["establishment_id"].(string)
	branchSale := goodsAt(t, x, model, first.in.EntityID, site)
	nfeReserve(t, w, p, nfeApproval(t, x, branchSale, 42))
	nfeJournalCounts(t, x, [5]int{2, 3, 4, 4, 4})

	// Re-declaring the original CNPJ elsewhere cannot create another
	// namespace, even through a different establishment ID and new series.
	foreign := secondCheckoutCompany(t, x)
	foreign.finance = foreign.as(t, "FINANCE", "ORG")
	cross := goodsRequest(t, foreign, model)
	cross["series"] = 4
	goodsDeclaration(t, foreign, 0, "94033000", "Mesa & suporte")
	_, foreignActor := previewAuthority(foreign)
	conflict(foreignActor, nfeApproval(t, foreign, cross, 42))
	if _, err := w.Advance(ctx, foreignActor, first.a.OperationID); !errors.Is(err, app.ErrMissing) {
		t.Fatal("reservation visible across organizations")
	}
	nfeJournalCounts(t, foreign, [5]int{})
	var isolated bool
	err := database.WithOrgTx(ctx, other.Store.Pool, foreign.scope, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT NOT EXISTS (SELECT FROM org_fiscal_nfe_issuers)
			AND NOT EXISTS (SELECT FROM org_fiscal_nfe_series)
			AND NOT EXISTS (SELECT FROM org_fiscal_nfe_jobs)
			AND NOT EXISTS (SELECT FROM org_fiscal_nfe_steps)`).Scan(&isolated)
	})
	if err != nil || !isolated {
		t.Fatal("operator RLS did not isolate all four NF-e tables")
	}
}
