//go:build integration

package adapters_test

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/rehearsal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// fiscalOwnTables are the only tables that a document or an event of a
// document may write, together with the audit.
const fiscalOwnTables = `^org_fiscal_((nfe|dps|event)_[a-z]+|documents|document_states)$`

// fiscalFacts digests each table of the database. With own it reads the
// journals. Without own it reads everything else but the audit: ledger,
// stock, cash, expenses, reviews, consultations, plans and the community.
func fiscalFacts(t *testing.T, admin *pgxpool.Pool, own bool) map[string]string {
	t.Helper()
	rows, err := admin.Query(t.Context(), `SELECT c.relname FROM pg_class c WHERE c.relnamespace='public'::regnamespace AND c.relkind='r'
	 AND c.relname<>'org_audit_events' AND (c.relname ~ $1)=$2`, fiscalOwnTables, own)
	if err != nil {
		t.Fatal("list tables", err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || own && len(names) != 12 || !own && len(names) < 300 {
		t.Fatal("unexpected tables", len(names), err)
	}
	batch, out := &pgx.Batch{}, make(map[string]string, len(names))
	for _, name := range names {
		batch.Queue(`SELECT count(*)||' '||md5(coalesce(string_agg(md5(x::text),'' ORDER BY md5(x::text)),'')) FROM public.` + pgx.Identifier{name}.Sanitize() + ` x`).
			QueryRow(func(row pgx.Row) error {
				var digest string
				err := row.Scan(&digest)
				out[name] = digest
				return err
			})
	}
	if err := admin.SendBatch(t.Context(), batch).Close(); err != nil {
		t.Fatal("digest tables", err)
	}
	return out
}

func sameFacts(t *testing.T, after string, before, now map[string]string) {
	t.Helper()
	for name, digest := range before {
		if now[name] != digest {
			t.Errorf("%s changed %s", after, name)
		}
	}
}

// BR-FIS-007 and BR-FIS-011. A document moves only its own journal, whatever
// its outcome. A payment, a stock movement, an expense, a review and a
// suspension never move a document, also not one that is already signed.
func TestFiscalFactsStayIndependent(t *testing.T) {
	c := newProcessCase(t)
	x, ctx := c.x, t.Context()
	rent := x.fiscalEntry(t, fiscalBody{"kind": "EXPENSE", "amount_centavos": 300})
	goods := c.review(t)
	service, input := dpsApproval(t, x, c.services.m, c.services.w.LeafDER)
	c.n++
	job := processJob{nfe: goods.a.OperationID, dps: service.OperationID}

	outside := fiscalFacts(t, x.f.Admin, false)
	nfeReserve(t, c.goods, c.p, goods)
	if replay, err := c.services.w.Reserve(ctx, c.p, service, input); err != nil || replay {
		t.Fatal("service reservation", err)
	}
	p, _ := c.process(t, rehearsal.Authorize, false)
	processOnce(t, p, app.ProcessCounts{Seen: 1, Stepped: 1})
	sameFacts(t, "a signature", outside, fiscalFacts(t, x.f.Admin, false))

	// Everything that a company does around a sale, without the authority.
	own := fiscalFacts(t, x.f.Admin, true)
	outside = fiscalFacts(t, x.f.Admin, false)
	x.fiscalCash(t, 200, "", fiscalBody{"kind": "SETTLE", "entry_id": input.SaleID, "revision": 1, "amount_centavos": 12345, "method": "PIX", "reference": "SYNTHETIC-1101"})
	// The cash line, and the session of the person who typed it.
	for _, name := range []string{"org_fiscal_cash", "company_web_sessions", "identity_rate_windows"} {
		delete(outside, name)
	}
	sameFacts(t, "a payment", outside, fiscalFacts(t, x.f.Admin, false))
	x.fiscalEntry(t, fiscalBody{"kind": "PURCHASE", "sku": "MESA-01", "unit": "M", "quantity_milli": 2000, "amount_centavos": 1500})
	x.fiscalEntry(t, fiscalBody{"kind": "REVERSAL", "original_id": rent})
	x.fiscalEntry(t, fiscalBody{"kind": "EXPENSE", "amount_centavos": 450})
	x.approved(t, "4310")
	c.state(t, "SUSPENDED", "SECURITY")
	c.state(t, "ACTIVE", "")
	sameFacts(t, "a payment, stock, an expense, a review or a suspension", own, fiscalFacts(t, x.f.Admin, true))
	c.history(t, job, "RESERVED0 SIGNING0 SIGNED0")

	outside = fiscalFacts(t, x.f.Admin, false)
	processOnce(t, p, app.ProcessCounts{Seen: 1, Stepped: 1, Matched: 1})
	c.history(t, job, processSent+"MATCHED0")
	sameFacts(t, "an authorization", outside, fiscalFacts(t, x.f.Admin, false))

	job = c.reserve(t)
	outside = fiscalFacts(t, x.f.Admin, false)
	p, _ = c.process(t, rehearsal.Refuse, false)
	processOnce(t, p, app.ProcessCounts{Seen: 1, Stepped: 1})
	processOnce(t, p, app.ProcessCounts{Seen: 1, Stepped: 1, Rejected: 1})
	c.history(t, job, processSent+"REJECTED0")
	sameFacts(t, "a refusal", outside, fiscalFacts(t, x.f.Admin, false))
}

// BR-FIS-005. A sale with an authorized document has no second original:
// not as a new attempt, a linked successor, another draft or another model.
func TestFiscalOneLiveOriginal(t *testing.T) {
	c := newProcessCase(t)
	x, ctx := c.x, t.Context()
	leaf := fmt.Sprintf("%x", sha256.Sum256(c.credential.Leaf()))
	m := goodsAt(t, x, "55", c.entity, c.site)
	goodsDeclaration(t, x, 0, "94033000", "Mesa & suporte")
	goods := nfeUnsignedApproval(t, x, m, 42)
	goods.a.LeafHash = leaf
	nfeReserve(t, c.goods, c.p, goods)
	service, _ := c.services.reserve(t, 51)
	p, _ := c.process(t, rehearsal.Authorize, false)
	processOnce(t, p, app.ProcessCounts{Seen: 1, Stepped: 1})
	processOnce(t, p, app.ProcessCounts{Seen: 1, Stepped: 1, Matched: 1})

	own := fiscalFacts(t, x.f.Admin, true)
	m["number"], m["numeric_code"] = 8, "90724521"
	for _, prior := range []string{"", goods.a.OperationID} {
		again := nfeUnsignedApproval(t, x, m, 43)
		again.a.LeafHash, again.a.Supersedes = leaf, prior
		if replay, err := again.reserve(ctx, c.goods, c.p); replay || !errors.Is(err, app.ErrConflict) {
			t.Errorf("second original of goods, linked %t: %v", prior != "", err)
		}
	}
	next := maps.Clone(c.services.m)
	next["number"] = 52
	for _, prior := range []string{"", service.OperationID} {
		again, in := dpsApproval(t, x, next, c.services.w.LeafDER)
		again.Supersedes = prior
		if replay, err := c.services.w.Reserve(ctx, c.p, again, in); replay || !errors.Is(err, app.ErrConflict) {
			t.Errorf("second original of a service, linked %t: %v", prior != "", err)
		}
	}
	x.call(t, x.owner, fiscalDraftCreate, fiscalCommand(t, fiscalBody{"sale_id": m["sale_id"], "model": "65"}), 409, "CONFLICT", "")
	x.call(t, x.owner, fiscalDraftCreate, fiscalCommand(t, fiscalBody{"sale_id": m["sale_id"], "model": "65", "replaces_id": m["draft_id"]}), 409, "DRAFT_RESERVED", "")
	x.call(t, x.owner, fiscalDraftCreate, fiscalCommand(t, fiscalBody{"sale_id": next["sale_id"], "model": "NFSE"}), 409, "CONFLICT", "")
	sameFacts(t, "a refused original", own, fiscalFacts(t, x.f.Admin, true))
}
