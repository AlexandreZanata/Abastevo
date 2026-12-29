//go:build integration

package adapters_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"
	"time"

	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/dpsvault"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/event"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	eventTables      = "public.org_fiscal_event_jobs,public.org_fiscal_event_steps,public.org_fiscal_event_returns"
	eventNFeTables   = "public.org_fiscal_nfe_issuers,public.org_fiscal_nfe_series,public.org_fiscal_nfe_jobs,public.org_fiscal_nfe_steps"
	eventTestReason  = "Venda sintética desfeita"
	eventLetterField = "infAdic/infCpl"
)

// eventLogin creates one login of the disposable database.
func eventLogin(t *testing.T, x splitFixture, prefix string, grants func(role string) string) (*pgxpool.Pool, string) {
	t.Helper()
	var entropy [32]byte
	rand.Read(entropy[:])
	login, password := prefix+hex.EncodeToString(entropy[:8]), hex.EncodeToString(entropy[8:])
	role := pgx.Identifier{login}.Sanitize()
	if _, err := x.f.Admin.Exec(t.Context(), "CREATE ROLE "+role+" LOGIN INHERIT NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOREPLICATION PASSWORD '"+password+"'"); err != nil {
		t.Fatal("create isolated event operator")
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := x.f.Admin.Exec(cleanup, "DROP OWNED BY "+role+"; DROP ROLE "+role); err != nil {
			t.Error("remove isolated event operator")
		}
	})
	server := pgx.Identifier{x.f.Runtime.Config().ConnConfig.User}.Sanitize()
	if _, err := x.f.Admin.Exec(t.Context(), "GRANT "+server+" TO "+role+"; ALTER ROLE "+role+" SET lock_timeout='8s'; "+grants(role)); err != nil {
		t.Fatal("grant event custody", err)
	}
	return x.f.ScriptRuntimePool(t, login, password, 3), login
}

func eventStore(t *testing.T, x splitFixture, pool *pgxpool.Pool) fiscal.Store {
	t.Helper()
	authority, _ := previewAuthority(x)
	catalog, err := audit.NewCatalog(fiscal.EventDefinitions())
	if err != nil {
		t.Fatal("event audit catalog", err)
	}
	return fiscal.Store{Pool: pool, BetaWrites: true, Authority: authority, Audit: auditpg.NewStore(pool, catalog)}
}

// eventCase is one company with authorized synthetic invoices and two event
// operators that share the vault key.
type eventCase struct {
	x            splitFixture
	p            app.Principal
	authority    *eventAuthority
	invoices     fiscal.NFeWorker
	w, other     fiscal.EventWorker
	entity, site string
	number       int
	// facts is what the reviewed answers say from now on.
	facts func(fiscal.EventRequest) fiscal.EventFacts
}

type eventDocument struct{ id, key, sale, model string }

func newEventCase(t *testing.T) *eventCase {
	t.Helper()
	x := expenseSplitFixture(t)
	c := &eventCase{x: x, authority: newEventAuthority(t), number: 6}
	c.entity, c.site = previewCompany(t, x)
	_, der := eventTestIdentity()
	c.invoices, _, c.p, _ = nfeWorkers(t, x)
	c.invoices.LeafDER, c.invoices.Sign, c.invoices.Policy = der, eventSignInvoice, eventInvoicePolicy{a: c.authority}
	c.invoices.Submit = func(ctx context.Context, body []byte) ([]byte, error) {
		raw, _, err := c.authority.call(ctx, "/invoice", body)
		return raw, err
	}
	c.facts = eventFacts
	key := make([]byte, 32)
	rand.Read(key)
	create := func() fiscal.EventWorker {
		pool, login := eventLogin(t, x, "event_operator_", func(role string) string {
			return "GRANT SELECT ON " + eventNFeTables + " TO " + role + "; GRANT SELECT,INSERT ON " + eventTables + " TO " + role
		})
		// The same login reads invoices and can change none.
		journalPermit(t, x.f.Admin, login, "NFE", "", "", "")
		journalPermit(t, x.f.Admin, login, "EVENT", "", "", "")
		vault, err := dpsvault.NewEvents(1, map[uint32][]byte{1: key})
		if err != nil {
			t.Fatal(err)
		}
		return fiscal.EventWorker{Store: eventStore(t, x, pool), Vault: vault, Gate: nfe.SyntheticEventGate(), Policy: eventTestPolicy{c.authority}, LeafDER: der,
			Documents: fiscal.NFeWorker{Vault: c.invoices.Vault, Policy: c.invoices.Policy, Authorize: nfePermit},
			Authorize: eventPermit, Sign: eventSign, Submit: c.authority.submit, Lookup: c.authority.lookup,
			Facts: func(_ context.Context, _ pgx.Tx, _ app.Principal, _ fiscal.EventApproval, r fiscal.EventRequest) (fiscal.EventFacts, error) {
				return c.facts(r), nil
			}}
	}
	c.w, c.other = create(), create()
	return c
}

func eventPermit(context.Context, pgx.Tx, app.Principal, fiscal.EventApproval, fiscal.EventRequest, string) error {
	return nil
}

func eventFacts(r fiscal.EventRequest) fiscal.EventFacts {
	now := time.Now()
	rule := event.Rule{Kind: r.Kind, Model: "55", Window: 20 * time.Minute, MaxSequence: 1,
		Review: event.Review{Reference: "Synthetic reviewed rule", ReviewedAt: now.Add(-time.Hour), From: now.Add(-time.Hour), Until: now.Add(time.Hour)}}
	if r.Kind == event.Correct {
		rule.MaxSequence, rule.Fields = 20, []string{eventLetterField, "transp/vol/marca"}
	}
	return fiscal.EventFacts{Rule: rule, Circulated: event.No, Receivable: event.No, Blocked: event.No}
}

// retail answers for model 65, with the reviewed substitute, if any.
func (c *eventCase) retail(substitute *event.Original) {
	c.facts = func(r fiscal.EventRequest) fiscal.EventFacts {
		f := eventFacts(r)
		f.Rule.Model, f.Receivable = "65", event.Unknown
		if r.Kind == event.Replace {
			f.Unanswered, f.Substitute = event.Yes, substitute
		}
		return f
	}
}

// document numbers, signs and authorizes one invoice a few seconds ago.
func (c *eventCase) document(t *testing.T, model string) eventDocument {
	t.Helper()
	in := goodsAt(t, c.x, model, c.entity, c.site)
	if c.number == 6 { // The ledger must know the product first.
		goodsDeclaration(t, c.x, 0, "94033000", "Mesa & suporte")
	}
	issued := eventNow().Add(-2 * time.Second)
	c.number++
	in["issued_at"], in["scenario"], in["number"] = issued.Format("2006-01-02T15:04:05-07:00"), goods.ScenarioAt(issued), c.number
	cmd := nfeUnsignedApproval(t, c.x, in, int64(35+c.number))
	_, der := eventTestIdentity()
	cmd.a.LeafHash = fmt.Sprintf("%x", sha256.Sum256(der))
	nfeReserve(t, c.invoices, c.p, cmd)
	nfeProgress(t, c.invoices, c.p, cmd.a.OperationID, dispatch.Signed)
	nfeProgress(t, c.invoices, c.p, cmd.a.OperationID, dispatch.Matched)
	return eventDocument{id: cmd.a.OperationID, key: cmd.key, sale: cmd.in.SaleID, model: model}
}

func eventEnd(kind event.Kind) fiscal.EventRequest {
	return fiscal.EventRequest{Kind: kind, Sequence: 1, At: eventNow(), Reason: eventTestReason}
}

func eventLetter(sequence int, fields ...string) fiscal.EventRequest {
	r := fiscal.EventRequest{Kind: event.Correct, Sequence: sequence, At: eventNow()}
	for _, f := range fields {
		r.Corrections = append(r.Corrections, event.Correction{Path: f, Text: "Texto corrigido & revisto"})
	}
	return r
}

// approve previews the only admissible document and signs off its hash.
func (c *eventCase) approve(t *testing.T, d eventDocument, r fiscal.EventRequest, supersedes string) fiscal.EventApproval {
	t.Helper()
	raw, err := c.w.Preview(t.Context(), c.p, fiscal.EventApproval{DocumentID: d.id, Supersedes: supersedes}, r)
	if err != nil {
		t.Fatal("event preview", err)
	}
	return c.approval(t, d, raw, supersedes)
}

func (c *eventCase) approval(t *testing.T, d eventDocument, raw []byte, supersedes string) fiscal.EventApproval {
	t.Helper()
	return fiscal.EventApproval{OperationID: onboardingID(t), DocumentID: d.id, ReviewerID: onboardingID(t), Supersedes: supersedes,
		PreviewHash: fmt.Sprintf("%x", sha256.Sum256(raw)), LeafHash: fmt.Sprintf("%x", sha256.Sum256(c.w.LeafDER)), Expires: time.Now().Add(10 * time.Minute).Unix()}
}

func (c *eventCase) reserve(t *testing.T, d eventDocument, r fiscal.EventRequest, supersedes string) string {
	t.Helper()
	a := c.approve(t, d, r, supersedes)
	if replay, err := c.w.Reserve(t.Context(), c.p, a, r); err != nil || replay {
		t.Fatal("fresh event reservation", replay, err)
	}
	return a.OperationID
}

func (c *eventCase) progress(t *testing.T, w fiscal.EventWorker, id string, want dispatch.State) fiscal.EventProgress {
	t.Helper()
	got, err := w.Advance(t.Context(), c.p, id)
	if err != nil || got.Stage != want {
		t.Fatalf("expected %s, got %s (%v)", want, got.Stage, err)
	}
	return got
}

// register drives one event to its ordinary registration.
func (c *eventCase) register(t *testing.T, d eventDocument, r fiscal.EventRequest, supersedes string) string {
	t.Helper()
	id := c.reserve(t, d, r, supersedes)
	c.progress(t, c.w, id, dispatch.Signed)
	c.progress(t, c.w, id, dispatch.Matched)
	return id
}

// ageEvent moves the immutable steps back as the disposable owner.
func ageEvent(t *testing.T, x splitFixture, id string) {
	t.Helper()
	tag, err := x.f.Admin.Exec(t.Context(), `UPDATE org_fiscal_event_steps SET recorded_at=recorded_at-interval '10 minutes'
		WHERE org_id=$1 AND operation_id=$2`, x.scope.OrgID().String(), id)
	if err != nil || tag.RowsAffected() == 0 {
		t.Fatal("age disposable event journal", err)
	}
}

func (c *eventCase) count(t *testing.T, sql string) (n int) {
	t.Helper()
	if err := c.x.f.Admin.QueryRow(t.Context(), sql, c.x.scope.OrgID().String()).Scan(&n); err != nil {
		t.Fatal(sql, err)
	}
	return n
}

func (c *eventCase) stored(t *testing.T, want [3]int) {
	t.Helper()
	got := [3]int{c.count(t, "SELECT count(*) FROM org_fiscal_event_jobs WHERE org_id=$1"), c.count(t, "SELECT count(*) FROM org_fiscal_event_steps WHERE org_id=$1"),
		c.count(t, "SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND action='fiscal.event.reserved'")}
	if got != want {
		t.Fatalf("event job, step and audit counts %v, expected %v", got, want)
	}
}
