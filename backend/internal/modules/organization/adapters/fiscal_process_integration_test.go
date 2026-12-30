//go:build integration

package adapters_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/dpsvault"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/process"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/rehearsal"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/rehearsal/rehearsaltest"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/jackc/pgx/v5"
)

const (
	nfeSteps = "org_fiscal_nfe_steps"
	dpsSteps = "org_fiscal_dps_steps"
)

// processCase holds one company, the person who reserves with a session and
// the keys that the process shares.
type processCase struct {
	x            splitFixture
	goods        fiscal.NFeWorker
	services     dpsCase
	p            app.Principal
	entity, site string
	credential   *rehearsal.Credential
	n            int
	log          bytes.Buffer
}

type processJob struct {
	nfe, key, dps, declaration string
	goods                      nfeCommand
	approval                   fiscal.DPSApproval
	input                      app.DPSPreviewInput
}

func newProcessCase(t *testing.T) *processCase {
	t.Helper()
	x := expenseSplitFixture(t)
	c := &processCase{x: x}
	c.entity, c.site = previewCompany(t, x)
	var err error
	c.credential, err = rehearsal.NewCredential(t.Context(), rehearsaltest.Material(t, previewProvider, rehearsal.Organization, time.Now()), time.Now)
	if err != nil {
		t.Fatal("synthetic credential")
	}
	secret := make([]byte, 64)
	rand.Read(secret)
	goodsVault, err := dpsvault.NewGoods(1, map[uint32][]byte{1: secret[:32]})
	if err != nil {
		t.Fatal("goods vault")
	}
	serviceVault, err := dpsvault.New(1, map[uint32][]byte{1: secret[32:]})
	if err != nil {
		t.Fatal("service vault")
	}
	store := nfeOperatorStore(t, x)
	login := store.Pool.Config().ConnConfig.User
	if _, err := x.f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT ON public.org_fiscal_dps_series,public.org_fiscal_dps_jobs,public.org_fiscal_dps_steps TO "+
		pgx.Identifier{login}.Sanitize()); err != nil {
		t.Fatal("grant service custody")
	}
	journalPermit(t, x.f.Admin, login, "DPS", "", "", "")
	_, c.p = previewAuthority(x)
	c.goods = fiscal.NFeWorker{Store: store, Vault: goodsVault, LeafDER: c.credential.Leaf(), Authorize: nfePermit, Policy: c.credential}
	catalog, err := audit.NewCatalog(fiscal.DPSDefinitions())
	if err != nil {
		t.Fatal("service catalog")
	}
	store.Audit = auditpg.NewStore(store.Pool, catalog)
	c.services = dpsCase{x: x, m: previewInputAt(t, x, c.entity, c.site), p: c.p, w: fiscal.DPSWorker{Store: store, Vault: serviceVault, LeafDER: c.credential.Leaf(),
		Authorize: func(context.Context, pgx.Tx, app.Principal, fiscal.DPSApproval, app.DPSPreviewInput, string) error {
			return nil
		}}}
	return c
}

// reserve is the decision of a person. It takes the next number of each.
func (c *processCase) reserve(t *testing.T) processJob {
	t.Helper()
	doc := c.review(t)
	nfeReserve(t, c.goods, c.p, doc)
	a, in := c.services.reserve(t, 51+c.n)
	c.n++
	return processJob{nfe: doc.a.OperationID, key: doc.key, dps: a.OperationID, goods: doc, approval: a, input: in,
		declaration: fmt.Sprintf("DPS51079252%s%05d%015d", previewProvider, in.Series, in.Number)}
}

// review approves the next NF-e without a reservation.
func (c *processCase) review(t *testing.T) nfeCommand {
	t.Helper()
	m := goodsAt(t, c.x, "55", c.entity, c.site)
	if c.n == 0 { // a product exists from its first movement
		goodsDeclaration(t, c.x, 0, "94033000", "Mesa & suporte")
	}
	m["number"] = 7 + c.n
	doc := nfeUnsignedApproval(t, c.x, m, int64(42+c.n))
	doc.a.LeafHash = fmt.Sprintf("%x", sha256.Sum256(c.credential.Leaf()))
	return doc
}

func (c *processCase) process(t *testing.T, outcome rehearsal.Outcome, billed bool) (*app.Process, *rehearsal.Authority) {
	t.Helper()
	authority, err := rehearsal.NewAuthority(outcome, time.Now)
	if err != nil {
		t.Fatal("synthetic authority")
	}
	server := httptest.NewServer(authority)
	t.Cleanup(server.Close)
	exchange, err := rehearsal.NewExchange(server.URL)
	if err != nil {
		t.Fatal("loopback exchange")
	}
	t.Cleanup(exchange.Close)
	p, err := process.New(process.Options{Pool: c.goods.Store.Pool, Scope: c.p.Scope, Credential: c.credential, Goods: c.goods.Vault, Services: c.services.w.Vault,
		Exchange: exchange, TestBilling: billed, Log: slog.New(slog.NewTextHandler(&c.log, nil)), Poll: time.Second, Batch: 2, StepTimeout: 30 * time.Second})
	if err != nil {
		t.Fatal("operator process", err)
	}
	return p, authority
}

func processOnce(t *testing.T, p *app.Process, want app.ProcessCounts) {
	t.Helper()
	got, err := p.Once(t.Context())
	if err != nil || got["NFE"] != want || got["DPS"] != want {
		t.Fatalf("expected %+v for both journals, got %+v (%v)", want, got, err)
	}
}

func (c *processCase) history(t *testing.T, j processJob, want string) {
	t.Helper()
	if a, b := journalSteps(t, c.x, nfeSteps, j.nfe), journalSteps(t, c.x, dpsSteps, j.dps); a != want || b != want {
		t.Fatalf("expected %q, got %q and %q", want, a, b)
	}
}

func (c *processCase) age(t *testing.T, j processJob) {
	t.Helper()
	ageNFe(t, c.x, j.nfe)
	ageDPS(t, c.x, j.dps)
}

func (c *processCase) state(t *testing.T, state, reason string) {
	t.Helper()
	if _, err := c.x.f.Admin.Exec(t.Context(), `UPDATE organizations SET state=$2,suspension_reason=$3,revision=revision+1 WHERE org_id=$1`,
		c.x.scope.OrgID().String(), state, reason); err != nil {
		t.Fatal("change company state", err)
	}
}

const processSent = "RESERVED0 SIGNING0 SIGNED0 SENDING0 "

// B-BR-FIS-240 to 242. The process alone moves a reserved document through
// every stage. The authority never sees the same identity twice.
func TestFiscalProcessStages(t *testing.T) {
	c := newProcessCase(t)
	once := func(j processJob, a *rehearsal.Authority) {
		t.Helper()
		if a.Submissions(j.key) != 1 || a.Submissions(j.declaration) != 1 {
			t.Fatal("a document must be submitted exactly once")
		}
	}

	job := c.reserve(t)
	p, authority := c.process(t, rehearsal.Authorize, false)
	processOnce(t, p, app.ProcessCounts{Seen: 1, Stepped: 1})
	c.history(t, job, "RESERVED0 SIGNING0 SIGNED0")
	processOnce(t, p, app.ProcessCounts{Seen: 1, Stepped: 1, Matched: 1})
	c.history(t, job, processSent+"MATCHED0")
	processOnce(t, p, app.ProcessCounts{})
	once(job, authority)

	job = c.reserve(t)
	p, authority = c.process(t, rehearsal.Refuse, false)
	processOnce(t, p, app.ProcessCounts{Seen: 1, Stepped: 1})
	processOnce(t, p, app.ProcessCounts{Seen: 1, Stepped: 1, Rejected: 1})
	c.history(t, job, processSent+"REJECTED0")
	once(job, authority)

	job = c.reserve(t)
	p, authority = c.process(t, rehearsal.Late, false)
	processOnce(t, p, app.ProcessCounts{Seen: 1, Stepped: 1})
	processOnce(t, p, app.ProcessCounts{Seen: 1, Stepped: 1, Uncertain: 1})
	processOnce(t, p, app.ProcessCounts{Seen: 1, Waiting: 1})
	c.age(t, job)
	processOnce(t, p, app.ProcessCounts{Seen: 1, Stepped: 1, Matched: 1})
	c.history(t, job, processSent+"UNCERTAIN0 CHECKING1 MATCHED1")
	once(job, authority)

	job = c.reserve(t)
	p, authority = c.process(t, rehearsal.Lost, false)
	processOnce(t, p, app.ProcessCounts{Seen: 1, Stepped: 1})
	processOnce(t, p, app.ProcessCounts{Seen: 1, Stepped: 1, Uncertain: 1})
	for range 3 {
		c.age(t, job)
		processOnce(t, p, app.ProcessCounts{Seen: 1, Stepped: 1, Uncertain: 1})
	}
	c.age(t, job)
	processOnce(t, p, app.ProcessCounts{Seen: 1, Stepped: 1, Review: 1})
	processOnce(t, p, app.ProcessCounts{})
	c.history(t, job, processSent+"UNCERTAIN0 CHECKING1 UNCERTAIN1 CHECKING2 UNCERTAIN2 CHECKING3 UNCERTAIN3 REVIEW3")
	once(job, authority)
	// The stuck case of each journal raises its own signal, one time.
	rows, err := c.x.f.Admin.Query(t.Context(), `SELECT signal||cases FROM public.fiscal_health() WHERE signal LIKE 'nfe_%' OR signal LIKE 'dps_%'`)
	if err != nil {
		t.Fatal("read fiscal health")
	}
	signals, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || strings.Join(signals, " ") != "nfe_review1 nfe_stuck0 dps_review1 dps_stuck0" {
		t.Fatal("each stuck case needs one signal", signals)
	}

	// Two processes compete for one job. The lease or the revision decides.
	job = c.reserve(t)
	p, authority = c.process(t, rehearsal.Authorize, false)
	processOnce(t, p, app.ProcessCounts{Seen: 1, Stepped: 1})
	exchange, group := p.Journals, sync.WaitGroup{}
	for range 3 {
		rival := &app.Process{Journals: exchange, Leases: p.Leases, Log: slog.New(slog.DiscardHandler), Poll: p.Poll, Batch: p.Batch, StepTimeout: p.StepTimeout}
		group.Go(func() {
			if _, err := rival.Once(t.Context()); err != nil {
				t.Error("rival process", err)
			}
		})
	}
	group.Wait()
	processOnce(t, p, app.ProcessCounts{})
	c.history(t, job, processSent+"MATCHED0")
	once(job, authority)

	for _, private := range []string{c.p.Scope.OrgID().String(), c.p.Member, c.p.Actor.AccountID, job.nfe, job.key, previewProvider} {
		if strings.Contains(c.log.String(), private) {
			t.Fatal("process log names a company, person or document")
		}
	}
}

// B-BR-FIS-243. Suspension and a term that ended stop every new effect, and
// only the lookup of a document that was already sent may finish.
func TestFiscalProcessLookupOnly(t *testing.T) {
	c := newProcessCase(t)
	late, _ := c.process(t, rehearsal.Late, false)
	sent := []processJob{c.reserve(t), c.reserve(t), c.reserve(t)}
	for range 2 {
		for range sent {
			if _, err := late.Once(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
	}
	unsent := c.reserve(t)
	for _, j := range sent {
		c.history(t, j, processSent+"UNCERTAIN0")
	}

	// The same person with a session follows the same rule.
	forbidden := func(name string, err error) {
		t.Helper()
		if err == nil || errors.Is(err, app.ErrConflict) {
			t.Fatal("suspended company could", name, err)
		}
	}
	probe := c.goods
	probe.Lookup = func(context.Context, string, string) ([]byte, [32]byte, error) {
		t.Error("lookup of an unsent document")
		return nil, [32]byte{}, app.ErrUnavailable
	}
	probe.Submit = func(context.Context, []byte) ([]byte, error) {
		t.Error("submission")
		return nil, app.ErrUnavailable
	}
	probe.Sign = c.credential.SignNFe
	if _, err := probe.Recover(t.Context(), c.p, unsent.nfe); !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("recovery touched an unsent document", err)
	}
	if _, err := c.services.w.Recover(t.Context(), c.p, unsent.dps); !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("recovery touched an unsent declaration", err)
	}
	c.state(t, "SUSPENDED", "SECURITY")
	_, err := probe.Advance(t.Context(), c.p, unsent.nfe)
	forbidden("sign", err)
	_, err = probe.Advance(t.Context(), c.p, sent[0].nfe)
	forbidden("advance with the full rights", err)
	_, err = probe.Abandon(t.Context(), c.p, journalCommand(t, unsent.nfe, "operator_request", 1))
	forbidden("abandon", err)
	_, err = probe.Reopen(t.Context(), c.p, journalCommand(t, sent[0].nfe, "authority_recovered", 5))
	forbidden("reopen", err)
	c.history(t, unsent, "RESERVED0")

	c.age(t, sent[0])
	processOnce(t, late, app.ProcessCounts{Seen: 4, Waiting: 2, Stepped: 1, Refused: 1, Matched: 1})
	c.history(t, sent[0], processSent+"UNCERTAIN0 CHECKING1 MATCHED1")
	c.state(t, "ARCHIVED", "SECURITY")
	c.age(t, sent[1])
	processOnce(t, late, app.ProcessCounts{Seen: 3, Waiting: 1, Stepped: 1, Refused: 1, Matched: 1})
	c.state(t, "ACTIVE", "")

	// No signed payment exists, so the test billing leaves the company
	// read-only. Keep the documents of the same authority.
	billed, _ := c.process(t, rehearsal.Late, true)
	for i := range late.Journals {
		switch j := late.Journals[i].(type) {
		case process.NFe:
			own := billed.Journals[i].(process.NFe)
			own.Worker.Lookup, own.Worker.Submit = j.Worker.Lookup, j.Worker.Submit
			billed.Journals[i] = own
		case process.DPS:
			own := billed.Journals[i].(process.DPS)
			own.Worker.Transport = j.Worker.Transport
			billed.Journals[i] = own
		}
	}
	c.age(t, sent[2])
	processOnce(t, billed, app.ProcessCounts{Seen: 2, Stepped: 1, Refused: 1, Matched: 1})
	c.history(t, unsent, "RESERVED0")
}

// B-BR-FIS-242. The process has no rights of its own. It loses them with the
// person who reserved, and with the local permit.
func TestFiscalProcessLosesRights(t *testing.T) {
	c := newProcessCase(t)
	job := c.reserve(t)
	p, _ := c.process(t, rehearsal.Late, false)
	refused := app.ProcessCounts{Seen: 1, Refused: 1}
	ctx := t.Context()
	change := func(sql string, args ...any) {
		t.Helper()
		if tag, err := c.x.f.Admin.Exec(ctx, sql, args...); err != nil || tag.RowsAffected() == 0 {
			t.Fatal("change fixture", err)
		}
	}
	change(`UPDATE accounts SET status='suspended' WHERE id=$1`, c.p.Actor.AccountID)
	processOnce(t, p, refused)
	change(`UPDATE accounts SET status='active' WHERE id=$1`, c.p.Actor.AccountID)
	processOnce(t, p, app.ProcessCounts{Seen: 1, Stepped: 1})
	processOnce(t, p, app.ProcessCounts{Seen: 1, Stepped: 1, Uncertain: 1})
	c.age(t, job)

	// Even a lookup needs the membership. A process that names a session or
	// a session that names no process are both refused before any query.
	principal := app.Principal{Scope: c.p.Scope, Member: c.p.Member, Actor: c.p.Actor}
	worker := p.Journals[0].(process.NFe).Worker
	if _, err := worker.Recover(ctx, principal, job.nfe); !errors.Is(err, app.ErrUnavailable) {
		t.Fatal("process accepted a session", err)
	}
	principal.Actor.SessionID = ""
	if _, err := c.goods.Recover(ctx, principal, job.nfe); !errors.Is(err, app.ErrUnavailable) {
		t.Fatal("session path accepted a process", err)
	}
	member := func(state, origin string) {
		t.Helper()
		if err := unitSchemaExec(t, c.x.legalFixtureState, `UPDATE org_memberships SET state=$3,suspension_origin=$4,revision=revision+1 WHERE org_id=$1 AND id=$2`,
			c.p.Scope.OrgID().String(), c.p.Member, state, origin); err != nil {
			t.Fatal("change membership", err)
		}
	}
	member("SUSPENDED", "MANAGER")
	processOnce(t, p, refused)
	member("ACTIVE", "")

	login := c.goods.Store.Pool.Config().ConnConfig.User
	journalRevoke(t, c.x.f.Admin, login, "NFE")
	journalRevoke(t, c.x.f.Admin, login, "DPS")
	processOnce(t, p, app.ProcessCounts{Failed: 1})
	c.history(t, job, processSent+"UNCERTAIN0")
}
