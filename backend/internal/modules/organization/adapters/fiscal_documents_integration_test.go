//go:build integration

package adapters_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/process"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/rehearsal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/settlement"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

// termBilling answers the settlement of one synthetic term.
type termBilling struct {
	app.Billing
	status app.Status
}

func (b *termBilling) StatusTx(context.Context, pgx.Tx, kernel.OrgScope) (app.Status, error) {
	return b.status, nil
}

// documentCase puts both journals under one Starter term.
type documentCase struct {
	*processCase
	term *termBilling
}

func newDocumentCase(t *testing.T) documentCase {
	t.Helper()
	c := documentCase{processCase: newProcessCase(t)}
	start := time.Now().Add(-time.Hour).Unix()
	c.term = &termBilling{status: app.Status{State: settlement.Active, Plan: "STARTER", CanWrite: true,
		TermStart: start, TermEnd: start + 30*86400, AccessEnd: start + 30*86400}}
	c.goods.Store.Billing, c.services.w.Store.Billing = c.term, c.term
	login := pgx.Identifier{c.goods.Store.Pool.Config().ConnConfig.User}.Sanitize()
	if _, err := c.x.f.Admin.Exec(t.Context(), "GRANT INSERT ON public.org_fiscal_documents TO "+login); err != nil {
		t.Fatal("grant document count")
	}
	return c
}

// expect reads the count as the serving login does.
func (c documentCase) expect(t *testing.T, confirmed, pending int64) {
	t.Helper()
	var got db.FiscalDocumentUseRow
	err := database.WithOrgTx(t.Context(), c.x.f.Runtime, c.p.Scope, func(tx pgx.Tx) (err error) {
		got, err = db.New(tx).FiscalDocumentUse(t.Context(), db.FiscalDocumentUseParams{OrgID: c.p.Scope.OrgID().String(), TermStart: c.term.status.TermStart})
		return err
	})
	if err != nil || got.Confirmed != confirmed || got.Pending != pending {
		t.Fatalf("expected %d confirmed and %d pending, got %+v %v", confirmed, pending, got, err)
	}
}

// reconcile compares the redacted copy with both journals, attempt by attempt.
func (c documentCase) reconcile(t *testing.T) {
	t.Helper()
	var wrong int
	err := c.x.f.Admin.QueryRow(t.Context(), `WITH journal AS (
	 SELECT DISTINCT ON (org_id,operation_id) org_id,operation_id,stage FROM (
	  SELECT org_id,operation_id,revision,stage FROM org_fiscal_nfe_steps UNION ALL SELECT org_id,operation_id,revision,stage FROM org_fiscal_dps_steps) s
	 ORDER BY org_id,operation_id,revision DESC
	), copy AS (SELECT DISTINCT ON (org_id,operation_id) org_id,operation_id,state FROM org_fiscal_document_states ORDER BY org_id,operation_id,revision DESC)
	SELECT count(*) FROM journal FULL JOIN copy USING(org_id,operation_id)
	WHERE state IS DISTINCT FROM CASE WHEN stage IN ('RESERVED','SIGNING','SIGNED') THEN 'PREPARING' WHEN stage IN ('SENDING','CHECKING','UNCERTAIN') THEN 'SENT' ELSE stage END`).Scan(&wrong)
	if err != nil || wrong != 0 {
		t.Fatal("the count does not agree with the journal", wrong, err)
	}
}

// B-BR-FIS-241 and 244. The shared allowance counts one place for an
// NFC-e even though the NF-e process cannot work on it.
func TestFiscalDocumentsIncludeConsumerOnce(t *testing.T) {
	c := newDocumentCase(t)
	ctx := t.Context()
	job := c.reserve(t)
	receipt := nfeUnsignedApproval(t, c.x, goodsAt(t, c.x, "65", c.entity, c.site), 42)
	receipt.a.LeafHash = job.goods.a.LeafHash
	for i := range 2 {
		if replay, err := receipt.reserve(ctx, c.goods, c.p); err != nil || replay != (i == 1) {
			t.Fatal("consumer reservation or replay", err)
		}
		c.expect(t, 0, 3)
	}
	p, _ := c.process(t, rehearsal.Authorize, false)
	operator := p.Journals[0].(process.NFe).Worker
	principal := c.p
	principal.Actor.SessionID = ""
	if _, err := operator.Advance(ctx, principal, receipt.a.OperationID); !errors.Is(err, app.ErrLegalDenied) {
		t.Error("the NF-e operator accepted a consumer receipt", err)
	}
	if got := journalSteps(t, c.x, nfeSteps, receipt.a.OperationID); got != "RESERVED0" {
		t.Fatal("the NF-e operator left an intent for a consumer receipt", got)
	}
	c.reconcile(t)
}

// B-BR-FIS-244. Reserve, confirm by the journal, keep the unknown pending and
// release what never became a document.
func TestFiscalDocumentsFollowTheJournal(t *testing.T) {
	c := newDocumentCase(t)
	ctx := t.Context()
	job := c.reserve(t)
	c.expect(t, 0, 2)
	// The same command again is the same document.
	for range 2 {
		if replay, err := c.goods.Reserve(ctx, c.p, job.goods.a, job.goods.in); err != nil || !replay {
			t.Fatal("repeated goods reservation", err)
		}
		if replay, err := c.services.w.Reserve(ctx, c.p, job.approval, job.input); err != nil || !replay {
			t.Fatal("repeated service reservation", err)
		}
	}
	c.expect(t, 0, 2)

	p, _ := c.process(t, rehearsal.Late, false)
	processOnce(t, p, app.ProcessCounts{Seen: 1, Stepped: 1})
	processOnce(t, p, app.ProcessCounts{Seen: 1, Stepped: 1, Uncertain: 1}) // the reply is lost
	c.expect(t, 0, 2)
	// The answer comes in the next term and still belongs to this one.
	paid := c.term.status
	c.renew()
	c.age(t, job)
	processOnce(t, p, app.ProcessCounts{Seen: 1, Stepped: 1, Matched: 1})
	c.expect(t, 0, 0)
	c.term.status = paid
	c.expect(t, 2, 0)
	processOnce(t, p, app.ProcessCounts{})
	if _, err := c.goods.Recover(ctx, c.p, job.nfe); err != nil {
		t.Fatal("repeated lookup", err)
	}
	c.expect(t, 2, 0)
	c.reconcile(t)

	// A refusal gives both places back. The successor takes a new one.
	job = c.reserve(t)
	c.expect(t, 2, 2)
	p, _ = c.process(t, rehearsal.Refuse, false)
	processOnce(t, p, app.ProcessCounts{Seen: 1, Stepped: 1})
	processOnce(t, p, app.ProcessCounts{Seen: 1, Stepped: 1, Rejected: 1})
	c.expect(t, 2, 0)
	c.services.m["number"] = 51 + c.n
	next, in := dpsApproval(t, c.x, c.services.m, c.services.w.LeafDER)
	next.Supersedes = job.dps
	if replay, err := c.services.w.Reserve(ctx, c.p, next, in); err != nil || replay {
		t.Fatal("successor", err)
	}
	c.expect(t, 2, 1)
	// Giving up before the send releases it.
	if _, err := c.services.w.Abandon(ctx, c.p, journalCommand(t, next.OperationID, "operator_request", 1)); err != nil {
		t.Fatal("abandon", err)
	}
	c.expect(t, 2, 0)

	// Without an answer the place stays taken, also in review.
	goods := c.review(t)
	nfeReserve(t, c.goods, c.p, goods)
	lost := c.goods
	lost.Sign = c.credential.SignNFe
	lost.Submit = func(context.Context, []byte) ([]byte, error) { return nil, errors.New("synthetic loss") }
	lost.Lookup = func(context.Context, string, string) ([]byte, [32]byte, error) {
		return nil, [32]byte{}, errors.New("synthetic loss")
	}
	for i := range 6 {
		if i > 1 {
			ageNFe(t, c.x, goods.a.OperationID)
		}
		if _, err := lost.Advance(ctx, c.p, goods.a.OperationID); err != nil {
			t.Fatal("lost attempt", i, err)
		}
		c.expect(t, 2, 1)
	}
	if got := journalSteps(t, c.x, nfeSteps, goods.a.OperationID); got[len(got)-7:] != "REVIEW3" {
		t.Fatal("expected a review", got)
	}
	c.reconcile(t)
	c.checkStatus(t, goods.a.OperationID)
}

// checkStatus reads the panel summary of the history above (B-BR-FIS-246).
func (c documentCase) checkStatus(t *testing.T, review string) {
	t.Helper()
	const path = "/fiscal/journal/read"
	x, ctx := c.x, t.Context()
	var since time.Time
	if err := x.f.Admin.QueryRow(ctx, `SELECT recorded_at FROM org_fiscal_document_states WHERE operation_id=$1 AND state='REVIEW'`, review).Scan(&since); err != nil {
		t.Fatal("read the review", err)
	}
	counts := func(matched, rejected, abandoned, review int64) app.JournalCounts {
		out := app.JournalCounts{Matched: matched, Rejected: rejected, Abandoned: abandoned, Review: review}
		if at := since.UTC(); review > 0 {
			out.WaitingSince = &at
		}
		return out
	}
	want := app.JournalStatus{Goods: counts(1, 1, 0, 1), Service: counts(1, 1, 1, 0)}
	// The open beta has no term, and the answer has nothing else to say.
	raw := x.valid(t, "EnterpriseFiscalJournalStatus", x.call(t, x.finance, path, map[string]any{}, 200, "", ""))
	encoded, err := json.Marshal(want)
	var plain map[string]any
	if err != nil || json.Unmarshal(encoded, &plain) != nil || !reflect.DeepEqual(raw, plain) {
		t.Fatal("unexpected status", raw)
	}
	for _, body := range []map[string]any{{"operation_id": review}, {"org_id": onboardingID(t)}, nil} {
		x.call(t, x.finance, path, body, 400, "MALFORMED", "")
	}
	x.call(t, x.as(t, "DRIVER", "ORG"), path, map[string]any{}, 403, "FORBIDDEN", "fiscal.ledger.manage")

	// With a term, the serving login adds the allowance and still sees counts only.
	authority, p := previewAuthority(x)
	viewer := c.goods.Store
	viewer.Pool, viewer.Authority = x.f.Runtime, authority
	s := c.term.status
	want.Term = app.DocumentUse{Enabled: true, Plan: "STARTER", TermStart: s.TermStart, TermEnd: s.TermEnd, Limit: 100, Confirmed: 2, Pending: 1}
	if got, err := viewer.JournalStatus(ctx, p); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected term %+v %v", got, err)
	}
	c.term.status.CanWrite = false
	want.Term = app.DocumentUse{}
	if got, err := viewer.JournalStatus(ctx, p); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("a read-only company lost its status %+v %v", got, err)
	}
	c.term.status.CanWrite = true
	// Another company has its own empty answer, never this one.
	other := expenseSplitFixture(t)
	if got := other.call(t, other.finance, path, map[string]any{}, 200, "", ""); got["goods"].(map[string]any)["matched"] != float64(0) {
		t.Fatal("another company reads the status", got)
	}
}

// renew starts the next term of the same plan.
func (c documentCase) renew() {
	s := &c.term.status
	s.TermStart, s.TermEnd, s.AccessEnd = s.TermEnd, s.TermEnd+30*86400, s.TermEnd+30*86400
}

// fill adds synthetic reservations of the current term, already confirmed.
func (c documentCase) fill(t *testing.T, documents int) {
	t.Helper()
	s := c.term.status
	tag, err := c.x.f.Admin.Exec(t.Context(), `WITH ids AS (SELECT gen_random_uuid() AS id FROM generate_series(1,$5)), events AS (
	 INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash)
	 SELECT $1::uuid,id,id,'fiscal.entry.posted','fiscal.entry',id,repeat('a',64) FROM ids RETURNING operation_id
	), documents AS (INSERT INTO org_fiscal_documents(org_id,operation_id,term_start,term_end,plan)
	 SELECT $1::uuid,operation_id,$2,$3,$4 FROM events RETURNING operation_id)
	INSERT INTO org_fiscal_document_states(org_id,operation_id,revision,kind,state,recorded_at)
	 SELECT $1::uuid,operation_id,1,'GOODS','MATCHED',clock_timestamp() FROM documents`, c.p.Scope.OrgID().String(), s.TermStart, s.TermEnd, s.Plan, documents)
	if err != nil || tag.RowsAffected() != int64(documents) {
		t.Fatal("fill the term", err)
	}
}

// B-BR-FIS-245. Both journals share the allowance, and the last place has one
// winner. The refused reservation leaves no number behind.
func TestFiscalDocumentAllowance(t *testing.T) {
	c := newDocumentCase(t)
	ctx, admin := t.Context(), c.x.f.Admin
	c.fill(t, 99)
	c.expect(t, 99, 0)
	goods := c.review(t)
	c.services.m["number"] = 51
	service, in := dpsApproval(t, c.x, c.services.m, c.services.w.LeafDER)
	var goodsErr, serviceErr error
	var group sync.WaitGroup
	group.Go(func() { _, goodsErr = c.goods.Reserve(ctx, c.p, goods.a, goods.in) })
	group.Go(func() { _, serviceErr = c.services.w.Reserve(ctx, c.p, service, in) })
	group.Wait()
	if (goodsErr == nil) == (serviceErr == nil) || !errors.Is(errors.Join(goodsErr, serviceErr), app.ErrQuota) {
		t.Fatal("the last place needs one winner", goodsErr, serviceErr)
	}
	c.expect(t, 99, 1)
	var jobs, audits, documents int
	if err := admin.QueryRow(ctx, `SELECT (SELECT count(*) FROM org_fiscal_nfe_jobs)+(SELECT count(*) FROM org_fiscal_dps_jobs),
	 (SELECT count(*) FROM org_audit_events WHERE operation_id IN ($1::uuid,$2::uuid)),
	 (SELECT count(*) FROM org_fiscal_documents WHERE operation_id IN ($1::uuid,$2::uuid))`,
		goods.a.OperationID, service.OperationID).Scan(&jobs, &audits, &documents); err != nil || jobs != 1 || audits != 1 || documents != 1 {
		t.Fatal("the refused reservation left something behind", jobs, audits, documents, err)
	}
	again := func() error {
		if goodsErr == nil {
			_, err := c.services.w.Reserve(ctx, c.p, service, in)
			return err
		}
		_, err := c.goods.Reserve(ctx, c.p, goods.a, goods.in)
		return err
	}
	if err := again(); !errors.Is(err, app.ErrQuota) {
		t.Fatal("full term accepted a document", err)
	}
	// The renewal grace still belongs to the paid term.
	paid := c.term.status
	c.term.status.State = settlement.Grace
	if err := again(); !errors.Is(err, app.ErrQuota) {
		t.Fatal("grace reopened the allowance", err)
	}
	for name, status := range map[string]app.Status{
		"no term":    {State: "NONE", CanWrite: true},
		"no plan":    {State: settlement.Active, CanWrite: true, TermStart: paid.TermStart, TermEnd: paid.TermEnd, AccessEnd: paid.TermEnd},
		"read only":  {State: settlement.Active, Plan: "SCALE", TermStart: paid.TermStart, TermEnd: paid.TermEnd, AccessEnd: paid.TermEnd},
		"other plan": {State: settlement.Active, Plan: "FREE", CanWrite: true, TermStart: paid.TermStart, TermEnd: paid.TermEnd, AccessEnd: paid.TermEnd},
	} {
		c.term.status = status
		if err := again(); !errors.Is(err, app.ErrLegalDenied) {
			t.Error("reserved without a valid term:", name, err)
		}
	}
	// A new term starts empty. The full one stays as it was.
	c.term.status = paid
	c.renew()
	if err := again(); err != nil {
		t.Fatal("new term", err)
	}
	c.expect(t, 0, 1)
	c.term.status = paid
	c.expect(t, 99, 1)
	c.reconcileJobs(t)

	// The serving login reads its own company and writes nothing. The operator
	// cannot forge a state, move a term or reserve without its permit.
	org, operator := c.p.Scope.OrgID().String(), c.goods.Store.Pool
	insert := `INSERT INTO org_fiscal_documents(org_id,operation_id,term_start,term_end,plan) SELECT '` + org + `',operation_id,1,2,'STARTER' FROM org_audit_events LIMIT 1`
	state := `INSERT INTO org_fiscal_document_states(org_id,operation_id,revision,kind,state,recorded_at) SELECT org_id,operation_id,9,'GOODS','MATCHED',clock_timestamp() FROM org_fiscal_documents LIMIT 1`
	for _, sql := range []string{insert, state, `UPDATE org_fiscal_documents SET plan='SCALE'`, `DELETE FROM org_fiscal_documents`,
		`UPDATE org_fiscal_document_states SET state='REJECTED'`, `DELETE FROM org_fiscal_document_states`} {
		if code := journalSQL(t, c.x.f.Runtime, c.p, sql); code != "42501" {
			t.Errorf("serving login: %s answered %q", sql, code)
		}
		if sql == insert {
			continue
		}
		if code := journalSQL(t, operator, c.p, sql); code != "42501" {
			t.Errorf("operator: %s answered %q", sql, code)
		}
	}
	other := fmt.Sprintf(`INSERT INTO org_fiscal_documents(org_id,operation_id,term_start,term_end,plan) VALUES('%s','%s',1,2,'STARTER')`, onboardingID(t), goods.a.OperationID)
	if code := journalSQL(t, operator, c.p, other); code != "42501" {
		t.Errorf("another company answered %q", code)
	}
	login := operator.Config().ConnConfig.User
	journalRevoke(t, admin, login, "NFE")
	journalRevoke(t, admin, login, "DPS")
	if code := journalSQL(t, operator, c.p, insert); code != "42501" {
		t.Errorf("operator without a permit answered %q", code)
	}
	foreign := newScope(t)
	var visible int
	if err := database.WithOrgTx(ctx, c.x.f.Runtime, foreign, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM org_fiscal_documents)+(SELECT count(*) FROM org_fiscal_document_states)`).Scan(&visible)
	}); err != nil || visible != 0 {
		t.Fatal("another company reads the count", visible, err)
	}
}

// reconcileJobs ignores the synthetic fill, which has no journal.
func (c documentCase) reconcileJobs(t *testing.T) {
	t.Helper()
	var missing int
	err := c.x.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM (SELECT org_id,operation_id FROM org_fiscal_nfe_jobs UNION ALL
	 SELECT org_id,operation_id FROM org_fiscal_dps_jobs) j WHERE NOT EXISTS (SELECT FROM org_fiscal_document_states s
	 WHERE (s.org_id,s.operation_id)=(j.org_id,j.operation_id)) OR NOT EXISTS (SELECT FROM org_fiscal_documents d WHERE (d.org_id,d.operation_id)=(j.org_id,j.operation_id))`).Scan(&missing)
	if err != nil || missing != 0 {
		t.Fatal("a reservation is missing in the count", missing, err)
	}
}

func newScope(t *testing.T) kernel.OrgScope {
	t.Helper()
	id, err := kernel.ParseOrgID(onboardingID(t))
	if err != nil {
		t.Fatal(err)
	}
	scope, err := kernel.NewOrgScope(id)
	if err != nil {
		t.Fatal(err)
	}
	return scope
}
