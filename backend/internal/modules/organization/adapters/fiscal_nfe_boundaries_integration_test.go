//go:build integration

package adapters_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"testing"

	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestFiscalNFeBoundaries(t *testing.T) {
	x := expenseSplitFixture(t)
	m := goodsRequest(t, x, "55")
	goodsDeclaration(t, x, 0, "94033000", "Mesa & suporte")
	w, other, p, _ := nfeWorkers(t, x)
	ctx := t.Context()
	c := nfeApproval(t, x, m, 42)
	// The QR option has no field in the sealed record, and neither the wire
	// nor the serializer can offer it for the approved model 55 sale.
	flagged := maps.Clone(m)
	flagged["include_qr_preview"] = true
	x.call(t, x.owner, goodsPath, flagged, 422, "VALIDATION_FAILED", "")
	raw, err := json.Marshal(flagged)
	var sealed app.GoodsPreviewInput
	if err != nil || httpapi.DecodeJSON(raw, &sealed) == nil {
		t.Fatal("frozen model 55 declarations accepted the QR option")
	}
	consumer := c.in
	consumer.Model = "65"
	if replay, err := w.Reserve(ctx, p, c.a, consumer); replay || !errors.Is(err, app.ErrInvalid) {
		t.Fatal("model 55 worker accepted model 65 declarations")
	}
	nfeJournalCounts(t, x, [5]int{})
	nfeReserve(t, w, p, c)
	id := c.a.OperationID
	blocked := other
	blocked.Authorize = func(context.Context, pgx.Tx, app.Principal, fiscal.NFeApproval, app.GoodsPreviewInput, string) error {
		return app.ErrLegalDenied
	}
	if _, err := blocked.Advance(ctx, p, id); !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("revoked operator could sign")
	}
	another := x
	another.owner = x.as(t, "OWNER", "ORG")
	_, different := previewAuthority(another)
	if _, err := other.Advance(ctx, different, id); !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("different member could sign")
	}
	nfeJournalCounts(t, x, [5]int{1, 1, 1, 1, 1})

	// The stale worker cannot append even if both signers return the same
	// bytes. The second operator does not need to wait on a database lock.
	stale := w
	stale.Sign = func(call context.Context, s goods.Snapshot, unsigned []byte) ([]byte, error) {
		nfeProgress(t, other, p, id, dispatch.Signing)
		ageNFe(t, x, id)
		nfeProgress(t, other, p, id, dispatch.Signed)
		return nfeTestSign(call, s, unsigned)
	}
	if _, err := stale.Advance(ctx, p, id); !errors.Is(err, app.ErrConflict) {
		t.Fatal("stale signature not fenced", err)
	}
	sends, checks := 0, 0
	w.Submit = func(_ context.Context, raw []byte) ([]byte, error) {
		sends++
		if !bytes.Equal(raw, c.batch()) {
			t.Fatal("wrong batch submitted")
		}
		return nfeTestSOAP(c.key, c.ref, false), nil
	}
	got := nfeProgress(t, w, p, id, dispatch.Matched)
	if got.Checks != 0 || got.Revision != 6 || nfeProgress(t, other, p, id, dispatch.Matched) != got || sends != 1 {
		t.Fatal("synchronous receipt replay")
	}
	next := func(number int) nfeCommand {
		t.Helper()
		in := goodsAt(t, x, "55", c.in.EntityID, c.in.EstablishmentID)
		in["number"] = number
		command := nfeApproval(t, x, in, 42+int64(number-7))
		nfeReserve(t, w, p, command)
		return command
	}
	c = next(8)
	id = c.a.OperationID
	nfeProgress(t, w, p, id, dispatch.Signed)
	// An incorrect digest, absent peer identity, different operation and
	// timeout only consume bounded checks. None can authorize another send.
	w.Submit = func(_ context.Context, raw []byte) ([]byte, error) {
		sends++
		if !bytes.Equal(raw, c.batch()) {
			t.Fatal("wrong second batch")
		}
		return nfeTestSOAP(c.key, "AAAAAAAAAAAAAAAAAAAAAAAAAAA=", false), nil
	}
	w.Lookup = func(_ context.Context, k, d string) ([]byte, [32]byte, error) {
		checks++
		if k != c.key || d != c.ref {
			t.Fatal("unbound lookup")
		}
		switch checks {
		case 1:
			return nfeTestSOAP(k, d, true), [32]byte{}, nil
		case 2:
			return nfeTestSOAP(k, d, false), nfeTestPeer, nil
		default:
			return nil, [32]byte{}, context.DeadlineExceeded
		}
	}
	nfeProgress(t, w, p, id, dispatch.Uncertain)
	for n := 1; n <= 3; n++ {
		if got := nfeProgress(t, w, p, id, dispatch.Uncertain); got.Checks != n-1 || checks != n-1 {
			t.Fatal("premature inquiry")
		}
		ageNFe(t, x, id)
		if got := nfeProgress(t, w, p, id, dispatch.Uncertain); got.Checks != n || checks != n {
			t.Fatal("missing durable inquiry")
		}
	}
	ageNFe(t, x, id)
	nfeProgress(t, w, p, id, dispatch.Review)
	nfeProgress(t, other, p, id, dispatch.Review)
	if sends != 2 || checks != 3 {
		t.Fatal("automatic resend or unbounded inquiry")
	}
	for _, test := range []struct{ sql, code string }{
		{`INSERT INTO org_fiscal_nfe_steps(org_id,operation_id,revision,actor_membership_id,stage,checks,prior_revision,prior_stage,prior_checks)
		 SELECT org_id,operation_id,revision+1,actor_membership_id,'SENDING',checks,revision,stage,checks
		 FROM org_fiscal_nfe_steps WHERE operation_id=$1 AND stage='REVIEW'`, "23514"},
		{`DELETE FROM org_fiscal_nfe_steps WHERE operation_id=$1`, "42501"},
		{`UPDATE org_fiscal_nfe_jobs SET nfe_no=nfe_no+1 WHERE operation_id=$1`, "42501"},
	} {
		err := database.WithOrgTx(ctx, w.Store.Pool, p.Scope, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, test.sql, id)
			return err
		})
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != test.code {
			t.Fatal("unexpected protection against rewritten NF-e history")
		}
	}

	// Correction before dispatch and a new product revision before signing
	// both require a new independent review. Neither may trigger any I/O.
	c = next(9)
	nfeProgress(t, w, p, c.a.OperationID, dispatch.Signed)
	x.call(t, x.owner, fiscalPost, productBody{"schema_version": 1, "operation_id": onboardingID(t), "kind": "RETURN", "original_id": c.in.SaleID}, 200, "", "")
	if _, err := w.Advance(ctx, p, c.a.OperationID); !errors.Is(err, app.ErrMissing) {
		t.Fatal("closed sale submitted", err)
	}
	c = next(10)
	goodsDeclaration(t, x, 1, "94033000", "Changed item")
	w.Sign = func(context.Context, goods.Snapshot, []byte) ([]byte, error) {
		t.Fatal("attempted signature for revised product")
		return nil, app.ErrConflict
	}
	if _, err := w.Advance(ctx, p, c.a.OperationID); !errors.Is(err, app.ErrConflict) {
		t.Fatal("revised product was not blocked", err)
	}
	if sends != 2 || checks != 3 {
		t.Fatal("revised source caused external work")
	}
}

// Fail at the return boundary. The invalid signature must not count as
// SIGNED. An unavailable observer must not reopen the send opportunity.
func TestFiscalNFeObservationRevocation(t *testing.T) {
	x := expenseSplitFixture(t)
	m := goodsRequest(t, x, "55")
	goodsDeclaration(t, x, 0, "94033000", "Mesa & suporte")
	w, other, p, _ := nfeWorkers(t, x)
	ctx := t.Context()
	c := nfeApproval(t, x, m, 42)
	id := c.a.OperationID
	nfeReserve(t, w, p, c)
	invalid := w
	invalid.Sign = func(context.Context, goods.Snapshot, []byte) ([]byte, error) {
		return bytes.Replace(c.signed, []byte("<X509Certificate>"), []byte("<X509Certificate>AAAA"), 1), nil
	}
	if _, err := invalid.Advance(ctx, p, id); !errors.Is(err, app.ErrUnavailable) {
		t.Fatal("unbound leaf was accepted")
	}
	nfeProgress(t, w, p, id, dispatch.Signing)
	ageNFe(t, x, id)
	nfeProgress(t, other, p, id, dispatch.Signed)
	sends, checks := 0, 0
	w.Authorize = func(_ context.Context, _ pgx.Tx, _ app.Principal, _ fiscal.NFeApproval, _ app.GoodsPreviewInput, action string) error {
		if action == "OBSERVE" {
			return app.ErrLegalDenied
		}
		return nil
	}
	w.Submit = func(context.Context, []byte) ([]byte, error) { sends++; return nfeTestSOAP(c.key, c.ref, false), nil }
	if _, err := w.Advance(ctx, p, id); !errors.Is(err, app.ErrLegalDenied) || sends != 1 {
		t.Fatal("revoked observer could finalize")
	}
	nfeProgress(t, other, p, id, dispatch.Sending)
	ageNFe(t, x, id)
	other.Submit = w.Submit
	other.Lookup = func(_ context.Context, key, digest string) ([]byte, [32]byte, error) {
		checks++
		return nfeTestSOAP(key, digest, true), nfeTestPeer, nil
	}
	nfeProgress(t, other, p, id, dispatch.Matched)
	if sends != 1 || checks != 1 {
		t.Fatal("duplicate submission after observation failure")
	}
}
