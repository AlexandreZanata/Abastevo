//go:build integration

package adapters_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"sync/atomic"
	"testing"
	"time"

	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/dpsvault"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

type syntheticExchange func(context.Context, []byte, bool) (dispatch.State, []byte)

func (f syntheticExchange) ExchangeDPS(c context.Context, b []byte, q bool) (dispatch.State, []byte) {
	return f(c, b, q)
}

func dpsApproval(t *testing.T, x splitFixture, m map[string]any, leaf []byte) (fiscal.DPSApproval, app.DPSPreviewInput) {
	t.Helper()
	view := x.call(t, x.owner, fiscalPreview, m, 200, "", "")
	b, err := json.Marshal(m)
	var in app.DPSPreviewInput
	if err != nil || json.Unmarshal(b, &in) != nil || !in.ValidReferences() {
		t.Fatal("invalid synthetic preview input")
	}
	return fiscal.DPSApproval{OperationID: onboardingID(t), ReviewerID: onboardingID(t), PreviewHash: view["sha256"].(string),
		LeafHash: fmt.Sprintf("%x", sha256.Sum256(leaf)), FirstNumber: 51, Expires: time.Now().Add(time.Hour).Unix()}, in
}

func syntheticDPSWorker(t *testing.T, x splitFixture) (fiscal.DPSWorker, app.Principal, []byte) {
	t.Helper()
	pool := dpsOperatorPool(t, x)
	g, p := previewAuthority(x)
	catalog, err := audit.NewCatalog(fiscal.DPSDefinitions())
	if err != nil {
		t.Fatal("operator audit catalog")
	}
	key := make([]byte, 32)
	rand.Read(key)
	vault, err := dpsvault.New(1, map[uint32][]byte{1: key})
	if err != nil {
		t.Fatal("vault")
	}
	signer, leaf := dpsKeys(t, previewProvider)
	return fiscal.DPSWorker{
		Store: fiscal.Store{Pool: pool, BetaWrites: true, Authority: g, Audit: auditpg.NewStore(pool, catalog)}, Vault: vault,
		LeafDER: leaf, Signer: signer, ApproveSignature: func(context.Context, []byte, []byte) error { return nil },
		Authorize: func(_ context.Context, _ pgx.Tx, actor app.Principal, _ fiscal.DPSApproval, _ app.DPSPreviewInput, _ string) error {
			if actor.Member != p.Member {
				return app.ErrLegalDenied
			}
			return nil
		},
	}, p, key
}

func ageDPS(t *testing.T, x splitFixture, id string) {
	t.Helper()
	// Advance only the disposable test's clock relative to the immutable events.
	tag, err := x.f.Admin.Exec(t.Context(), `UPDATE org_fiscal_dps_steps SET recorded_at=recorded_at-interval '10 minutes' WHERE org_id=$1 AND operation_id=$2`, x.scope.OrgID().String(), id)
	if err != nil || tag.RowsAffected() == 0 {
		t.Fatal("age disposable DPS")
	}
}

func dpsProgress(t *testing.T, w fiscal.DPSWorker, p app.Principal, id string, want dispatch.State) fiscal.DPSProgress {
	t.Helper()
	got, err := w.Advance(t.Context(), p, id)
	if err != nil || got.Stage != want {
		t.Fatalf("expected %s, got %s (%v)", want, got.Stage, err)
	}
	return got
}

// This is a transport correlation fixture. The separate pinned schema and
// local mTLS exercises check the full wire format and request verification.
func matchingInvoice(signed []byte) []byte {
	key := "510792522" + previewProvider + "0000000000001261200012TEST0"
	return []byte(`<NFSe xmlns="http://www.sped.fazenda.gov.br/nfse" versao="1.02"><infNFSe Id="NFS` + key + `"><nNFSe>1</nNFSe><ambGer>2</ambGer><tpEmis>1</tpEmis><cStat>100</cStat><emit><CNPJ>` + previewProvider + `</CNPJ></emit>` + string(signed) + `</infNFSe><Signature xmlns="http://www.w3.org/2000/09/xmldsig#"><SignedInfo><Reference URI="#NFS` + key + `"/></SignedInfo><SignatureValue>AA==</SignatureValue></Signature></NFSe>`)
}

func TestFiscalDPSJournalRecovery(t *testing.T) {
	x := expenseSplitFixture(t)
	m := previewInput(t, x)
	w, p, key := syntheticDPSWorker(t, x)
	ctx := t.Context()
	a, in := dpsApproval(t, x, m, w.LeafDER)
	id := a.OperationID
	bad := w
	bad.Store.BetaWrites = false
	if _, err := bad.Reserve(ctx, p, a, in); !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("sales stop ignored")
	}
	bad = w
	bad.Authorize = nil
	if _, err := bad.Reserve(ctx, p, a, in); !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("missing mandate")
	}
	bad = w
	bad.LeafDER = []byte("wrong")
	if _, err := bad.Reserve(ctx, p, a, in); !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("leaf mismatch")
	}
	modified := in
	modified.Description = "other"
	if _, err := w.Reserve(ctx, p, a, modified); !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("unapproved draft change")
	}
	first := make(chan bool, 2)
	for range 2 {
		go func() {
			replay, err := w.Reserve(ctx, p, a, in)
			if err != nil {
				t.Errorf("concurrent reservation: %v", err)
			}
			first <- replay
		}()
	}
	one, two := <-first, <-first
	if one == two {
		t.Fatal("duplicate reservation")
	}
	changed := a
	changed.Expires++
	if _, err := w.Reserve(ctx, p, changed, in); !errors.Is(err, app.ErrConflict) {
		t.Fatal("different command replay")
	}
	other := secondCheckoutCompany(t, x)
	_, foreign := previewAuthority(other)
	if _, err := w.Advance(ctx, foreign, id); !errors.Is(err, app.ErrMissing) {
		t.Fatal("cross-company visibility", err)
	}
	otherCmd, otherInput := dpsApproval(t, other, previewInput(t, other), w.LeafDER)
	competing := w
	competing.Authorize = func(context.Context, pgx.Tx, app.Principal, fiscal.DPSApproval, app.DPSPreviewInput, string) error {
		return nil
	}
	if _, err := competing.Reserve(ctx, foreign, otherCmd, otherInput); !errors.Is(err, app.ErrConflict) {
		t.Fatal("issuer space duplicated", err)
	}
	changed = a
	changed.OperationID = onboardingID(t)
	if _, err := w.Reserve(ctx, p, changed, in); !errors.Is(err, app.ErrConflict) {
		t.Fatal("duplicate number")
	}
	next := maps.Clone(m)
	next["number"] = 52
	second, sameDraft := dpsApproval(t, x, next, w.LeafDER)
	if _, err := w.Reserve(ctx, p, second, sameDraft); !errors.Is(err, app.ErrConflict) {
		t.Fatal("duplicate draft")
	}
	var signs atomic.Int32
	w.ApproveSignature = func(context.Context, []byte, []byte) error { signs.Add(1); return nil }
	dpsProgress(t, w, p, id, dispatch.Signed)
	var original []byte
	var sends, lookups atomic.Int32
	interrupted, cancel := context.WithCancel(ctx)
	defer cancel()
	w.Transport = syntheticExchange(func(_ context.Context, raw []byte, lookup bool) (dispatch.State, []byte) {
		if !lookup {
			sends.Add(1)
			original = bytes.Clone(raw)
			// No lock or transaction can span the authority call. Another operator
			// sees the committed SENDING before this worker loses its response.
			dpsProgress(t, w, p, id, dispatch.Sending)
			cancel()
			return dispatch.Matched, matchingInvoice(raw)
		}
		lookups.Add(1)
		if !bytes.Equal(raw, original) {
			t.Error("recovery changed signed bytes")
		}
		return dispatch.Matched, matchingInvoice(raw)
	})
	if _, err := w.Advance(interrupted, p, id); err == nil {
		t.Fatal("lost response committed")
	}
	if sends.Load() != 1 || len(original) == 0 {
		t.Fatal("missing initial POST")
	}
	dpsProgress(t, w, p, id, dispatch.Sending)
	ageDPS(t, x, id)
	// A restarted worker has no signer. The old archive key remains readable.
	newKey := make([]byte, 32)
	rand.Read(newKey)
	restart := w
	restart.Store.BetaWrites = false
	restart.Signer = nil
	restart.ApproveSignature = nil
	restart.Vault, _ = dpsvault.New(2, map[uint32][]byte{2: newKey})
	if _, err := restart.Advance(ctx, p, id); err == nil {
		t.Fatal("missing archive key")
	}
	restart.Vault, _ = dpsvault.New(2, map[uint32][]byte{2: newKey, 1: key})
	end := dpsProgress(t, restart, p, id, dispatch.Matched)
	if again := dpsProgress(t, restart, p, id, dispatch.Matched); again != end || end.Checks != 1 || end.Revision != 6 ||
		sends.Load() != 1 || lookups.Load() != 1 || signs.Load() != 1 {
		t.Fatal("unexpected exchange count or revision")
	}
	var evidence, src []byte
	var receipts, sales int
	org := p.Scope.OrgID().String()
	err := x.f.Admin.QueryRow(ctx, `SELECT j.source_box,s.evidence_box,
 (SELECT count(*) FROM org_audit_events WHERE org_id=j.org_id AND action='fiscal.dps.reserved'),
 (SELECT count(*) FROM org_fiscal_entries WHERE org_id=j.org_id)
 FROM org_fiscal_dps_jobs j JOIN org_fiscal_dps_steps s USING(org_id,operation_id)
 WHERE j.org_id=$1 AND j.operation_id=$2 AND stage='MATCHED'`, org, id).Scan(&src, &evidence, &receipts, &sales)
	if err != nil || receipts != 1 || sales != 1 || bytes.Contains(src, []byte(previewBuyer)) || bytes.Contains(evidence, []byte(previewProvider)) {
		t.Fatal("unexpected accounting or archive")
	}
	restored, e := restart.Vault.Open(org, id, "NFSE", evidence)
	if e != nil || !bytes.Equal(restored, matchingInvoice(original)) {
		t.Fatal("exact archive lost")
	}
	if err = database.WithOrgTx(ctx, w.Store.Pool, other.scope, func(tx pgx.Tx) error {
		var ok bool
		err := tx.QueryRow(ctx, `SELECT NOT EXISTS (SELECT FROM org_fiscal_dps_steps) AND NOT EXISTS(SELECT FROM org_fiscal_dps_series) AND NOT EXISTS(SELECT FROM org_fiscal_dps_jobs)`).Scan(&ok)
		if !ok || err != nil {
			t.Error("RLS failed to isolate protected entries")
		}
		return err
	}); err != nil {
		t.Fatal("scope check")
	}
}

func TestFiscalDPSJournalBoundaries(t *testing.T) {
	x := expenseSplitFixture(t)
	m := previewInput(t, x)
	w, p, _ := syntheticDPSWorker(t, x)
	ctx := t.Context()
	// One issuer, one series and distinct drafts. The reviewed number must
	// follow the last committed job even after a refusal or lost reply.
	reserve := func(n int) (fiscal.DPSApproval, app.DPSPreviewInput) {
		t.Helper()
		if n != 51 {
			sale, draft := onboardingID(t), onboardingID(t)
			x.call(t, x.owner, fiscalPost, map[string]any{"schema_version": 1, "operation_id": sale, "kind": "SERVICE", "amount_centavos": 12345}, 200, "", "")
			x.call(t, x.owner, "/fiscal/drafts/create", map[string]any{"schema_version": 1, "operation_id": draft, "sale_id": sale, "model": "NFSE"}, 200, "", "")
			m["sale_id"], m["draft_id"] = sale, draft
		}
		m["number"] = n + 1
		skipped, altered := dpsApproval(t, x, m, w.LeafDER)
		if _, err := w.Reserve(ctx, p, skipped, altered); !errors.Is(err, app.ErrConflict) {
			t.Fatal("skipped number accepted", err)
		}
		m["number"] = n
		a, in := dpsApproval(t, x, m, w.LeafDER)
		if replay, err := w.Reserve(ctx, p, a, in); err != nil || replay {
			t.Fatal("fresh reservation", err)
		}
		return a, in
	}
	a, _ := reserve(51)
	id := a.OperationID
	blocked := w
	blocked.Authorize = func(context.Context, pgx.Tx, app.Principal, fiscal.DPSApproval, app.DPSPreviewInput, string) error {
		return app.ErrLegalDenied
	}
	if _, err := blocked.Advance(ctx, p, id); !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("revocation ignored")
	}
	// Worker loses its signing lease while another generation finishes.
	first := w
	first.ApproveSignature = func(context.Context, []byte, []byte) error {
		dpsProgress(t, w, p, id, dispatch.Signing)
		ageDPS(t, x, id)
		dpsProgress(t, w, p, id, dispatch.Signed)
		return nil
	}
	if _, err := first.Advance(ctx, p, id); !errors.Is(err, app.ErrConflict) {
		t.Fatal("stale signature not fenced", err)
	}
	var posts, queries atomic.Int32
	refusal := []byte(`{"codes":["E0714"],"processed_at":"2026-12-01T10:00:00-04:00"}`)
	w.Transport = syntheticExchange(func(c context.Context, raw []byte, lookup bool) (dispatch.State, []byte) {
		if until, ok := c.Deadline(); !ok || until.After(time.Now().Add(time.Minute)) {
			t.Error("unbounded provider call")
		}
		if lookup {
			t.Error("unexpected inquiry")
		}
		posts.Add(1)
		return dispatch.Rejected, refusal
	})
	dpsProgress(t, w, p, id, dispatch.Rejected)
	dpsProgress(t, w, p, id, dispatch.Rejected)
	if posts.Load() != 1 {
		t.Fatal("replayed refusal")
	}
	var rejected []byte
	if err := x.f.Admin.QueryRow(ctx, `SELECT evidence_box FROM org_fiscal_dps_steps WHERE org_id=$1 AND operation_id=$2 AND stage='REJECTED'`, p.Scope.OrgID().String(), id).Scan(&rejected); err != nil {
		t.Fatal("missing refusal evidence")
	}
	if raw, e := w.Vault.Open(p.Scope.OrgID().String(), id, "REJECTION", rejected); e != nil || !bytes.Equal(raw, refusal) {
		t.Fatal("wrong refusal")
	}
	a, _ = reserve(52)
	id = a.OperationID
	dpsProgress(t, w, p, id, dispatch.Signed)
	w.Transport = syntheticExchange(func(_ context.Context, raw []byte, lookup bool) (dispatch.State, []byte) {
		if lookup {
			queries.Add(1)
			return dispatch.Rejected, refusal
		}
		posts.Add(1)
		// A superficially valid envelope with an altered embedded declaration.
		return dispatch.Matched, matchingInvoice(bytes.Replace(raw, []byte("123.45"), []byte("124.45"), 1))
	})
	dpsProgress(t, w, p, id, dispatch.Uncertain)
	for n := 1; n <= 3; n++ {
		if got := dpsProgress(t, w, p, id, dispatch.Uncertain); got.Checks != n-1 {
			t.Fatal("premature retry")
		}
		ageDPS(t, x, id)
		if got := dpsProgress(t, w, p, id, dispatch.Uncertain); got.Checks != n {
			t.Fatal("wrong lookup count")
		}
	}
	ageDPS(t, x, id)
	dpsProgress(t, w, p, id, dispatch.Review)
	dpsProgress(t, w, p, id, dispatch.Review)
	if posts.Load() != 2 || queries.Load() != 3 {
		t.Fatal("ambiguous document sent twice or lookup loop")
	}
	a, in := reserve(53)
	dpsProgress(t, w, p, a.OperationID, dispatch.Signed)
	x.call(t, x.owner, fiscalPost, map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": "RETURN", "original_id": in.SaleID}, 200, "", "")
	if _, err := w.Advance(ctx, p, a.OperationID); !errors.Is(err, app.ErrMissing) {
		t.Fatal("returned sale dispatched", err)
	}
	if posts.Load() != 2 {
		t.Fatal("corrected supply sent")
	}
	// Database rejects forged extra sends even for the limited operator.
	for _, stmt := range []string{
		`INSERT INTO org_fiscal_dps_steps(org_id,operation_id,revision,actor_membership_id,stage,checks,prior_revision,prior_stage,prior_checks)
    SELECT org_id,operation_id,revision+1,actor_membership_id,'SENDING',checks,revision,stage,checks FROM org_fiscal_dps_steps WHERE operation_id=$1 AND stage='REVIEW'`,
		`DELETE FROM org_fiscal_dps_steps WHERE operation_id=$1`,
		`UPDATE org_fiscal_dps_jobs SET dps_no=dps_no+1 WHERE operation_id=$1`,
	} {
		err := database.WithOrgTx(ctx, w.Store.Pool, p.Scope, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, stmt, id)
			return err
		})
		if err == nil {
			t.Fatal("operator overwrote protected history")
		}
	}
}
