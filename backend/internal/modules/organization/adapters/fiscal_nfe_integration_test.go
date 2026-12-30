//go:build integration

package adapters_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"testing"
	"time"

	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/dpsvault"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	"github.com/jackc/pgx/v5"
)

func denyNFeLookup(_ context.Context, _ pgx.Tx, _ app.Principal, _ fiscal.NFeApproval, _ app.GoodsPreviewInput, stage string) error {
	if stage == "LOOKUP" {
		return app.ErrLegalDenied
	}
	return nil
}

// B-BR-FIS-039. Lose the response after the only submission. An independent
// operator can recover from the original key and digest after source reversal.
func TestFiscalNFeRecovery(t *testing.T) { fiscalNFeRecovery(t, "55") }

// The same scenario must hold for a consumer invoice (B-BR-FIS-210).
func TestFiscalNFCeRecovery(t *testing.T) { fiscalNFeRecovery(t, "65") }

func fiscalNFeRecovery(t *testing.T, model string) {
	t.Helper()
	x := expenseSplitFixture(t)
	m := goodsRequest(t, x, model)
	goodsDeclaration(t, x, 0, "94033000", "Mesa & suporte")
	w, other, p, key := nfeWorkers(t, x)
	c := nfeApproval(t, x, m, 42)
	ctx, id, org := t.Context(), c.a.OperationID, p.Scope.OrgID().String()
	nfeReserve(t, w, p, c)
	nfeProgress(t, w, p, id, dispatch.Signed)

	sends, checks := 0, 0
	lost, cancel := context.WithCancel(ctx)
	defer cancel()
	w.Submit = func(call context.Context, raw []byte) ([]byte, error) {
		sends++
		if deadline, ok := call.Deadline(); !ok || deadline.After(time.Now().Add(time.Minute)) || !bytes.Equal(raw, c.batch()) {
			t.Fatal("unbounded or changed submission")
		}
		// A second pool can see the committed intent during external work.
		nfeProgress(t, other, p, id, dispatch.Sending)
		cancel()
		return nfeTestSOAP(c.key, c.ref, false), nil
	}
	if _, err := w.Advance(lost, p, id); err == nil || sends != 1 {
		t.Fatal("interruption was not isolated")
	}
	nfeProgress(t, other, p, id, dispatch.Sending)
	x.call(t, x.owner, fiscalPost, productBody{"schema_version": 1, "operation_id": onboardingID(t), "kind": "RETURN", "original_id": c.in.SaleID}, 200, "", "")
	x.call(t, x.owner, goodsPath, m, 404, "NOT_FOUND", "")
	ageNFe(t, x, id)
	other.Sign = nil
	other.Store.BetaWrites = false
	other.Submit = w.Submit
	other.Lookup = func(call context.Context, k, d string) ([]byte, [32]byte, error) {
		checks++
		if deadline, ok := call.Deadline(); !ok || deadline.After(time.Now().Add(2*time.Minute)) || k != c.key || d != c.ref {
			t.Fatal("unbounded or rebound recovery")
		}
		nfeProgress(t, w, p, id, dispatch.Checking)
		return nfeTestSOAP(k, d, true), nfeTestPeer, nil
	}
	blocked := other
	blocked.Authorize = denyNFeLookup
	if _, err := blocked.Advance(ctx, p, id); !errors.Is(err, app.ErrLegalDenied) || checks != 0 {
		t.Fatal("missing current lookup grant")
	}
	nextKey := make([]byte, 32)
	rand.Read(nextKey)
	blocked = other
	var err error
	blocked.Vault, err = dpsvault.NewGoods(2, map[uint32][]byte{2: nextKey})
	if err != nil {
		t.Fatal("initialize NF-e ring without prior version")
	}
	if _, err := blocked.Advance(ctx, p, id); err == nil || checks != 0 {
		t.Fatal("looked up without the original archive key")
	}
	other.Vault, err = dpsvault.NewGoods(2, map[uint32][]byte{2: nextKey, 1: key})
	if err != nil {
		t.Fatal("rotate NF-e archive key")
	}
	end := nfeProgress(t, other, p, id, dispatch.Matched)
	if end.Revision != 6 || end.Checks != 1 || end != nfeProgress(t, other, p, id, dispatch.Matched) || sends != 1 || checks != 1 {
		t.Fatal("unexpected extra submission, lookup or observation")
	}
	out, err := json.Marshal(end)
	var fields map[string]any
	if err != nil || json.Unmarshal(out, &fields) != nil || len(fields) != 3 || bytes.Contains(out, []byte(previewProvider)) {
		t.Fatal("terminal progress exposed private data")
	}
	nfeJournalCounts(t, x, [5]int{1, 1, 1, 6, 1})
	var entries, netRevenue, cash, drafts, posted int
	err = x.f.Admin.QueryRow(ctx, `SELECT count(*),sum(revenue),
		(SELECT count(*) FROM org_fiscal_cash WHERE org_id=$1),
		(SELECT count(*) FROM org_fiscal_drafts WHERE org_id=$1),
		(SELECT count(*) FROM org_fiscal_nfe_steps WHERE org_id=$1 AND stage='SENDING')
		FROM org_fiscal_entries WHERE org_id=$1`, org).Scan(&entries, &netRevenue, &cash, &drafts, &posted)
	if err != nil || entries != 3 || netRevenue != 0 || cash != 0 || drafts != 1 || posted != 1 {
		t.Fatal("recovery changed the sale, return, cash, draft or submission count")
	}
	checkNFeArchive(t, x, other, p, c, key)
	if sends != 1 || checks != 1 {
		t.Fatal("archive read repeated external work")
	}
}

func checkNFeArchive(t *testing.T, x splitFixture, w fiscal.NFeWorker, p app.Principal, c nfeCommand, key []byte) {
	t.Helper()
	ctx, id, org := t.Context(), c.a.OperationID, p.Scope.OrgID().String()
	vault := w.Vault.ForModel(c.in.Model)
	var source, signed, matched []byte
	err := x.f.Admin.QueryRow(ctx, `SELECT j.source_box,s.evidence_box,m.evidence_box
		FROM org_fiscal_nfe_jobs j JOIN org_fiscal_nfe_steps s USING(org_id,operation_id)
		JOIN org_fiscal_nfe_steps m USING(org_id,operation_id)
		WHERE j.org_id=$1 AND j.operation_id=$2 AND s.stage='SIGNED' AND m.stage='MATCHED'`,
		org, id).Scan(&source, &signed, &matched)
	if err != nil {
		t.Fatal("missing durable NF-e evidence")
	}
	for _, box := range [][]byte{source, signed, matched} {
		if bytes.Contains(box, []byte(previewBuyer)) || bytes.Contains(box, []byte(previewProvider)) || bytes.Contains(box, []byte(c.ref)) {
			t.Fatal("private NF-e data persisted in plaintext")
		}
	}
	frozen, e1 := vault.Open(org, id, "UNSIGNED", source)
	original, e2 := vault.Open(org, id, "SIGNED", signed)
	evidence, e3 := vault.Open(org, id, "MATCHED", matched)
	if e1 != nil || e2 != nil || e3 != nil || !bytes.Contains(frozen, []byte(c.in.DraftID)) || !bytes.Contains(frozen, []byte("94033000")) ||
		!bytes.Equal(original, c.signed) || !bytes.Contains(evidence, nfeTestSOAP(c.key, c.ref, true)) ||
		!bytes.Contains(evidence, c.processed()) || !bytes.Contains(evidence, nfeTestPeer[:]) {
		t.Fatal("lost frozen source, original, lookup peer, SOAP or nfeProc")
	}
	if _, err = w.Vault.ForModel(map[string]string{"55": "65", "65": "55"}[c.in.Model]).Open(org, id, "SIGNED", signed); err == nil {
		t.Fatal("both models shared an authenticated context")
	}
	dps, err := dpsvault.New(1, map[uint32][]byte{1: key})
	if err != nil {
		t.Fatal("synthetic DPS ring")
	}
	if _, err = dps.Open(org, id, "SIGNED", signed); err == nil {
		t.Fatal("NF-e and DPS archives shared an authenticated context")
	}

	// A terminal read must verify the archived authority result again.
	blocked := w
	blocked.Policy = nfeTestPolicy{denied: true}
	if _, err = blocked.Advance(ctx, p, id); err == nil {
		t.Fatal("matched receipt returned despite withdrawn trust")
	}
	// The fixture owner models a damaged archive, including inconsistent
	// plaintext that has been re-sealed under the correct operation key.
	replace := func(box []byte) {
		t.Helper()
		tag, err := x.f.Admin.Exec(ctx, `UPDATE org_fiscal_nfe_steps SET evidence_box=$3
			WHERE org_id=$1 AND operation_id=$2 AND stage='MATCHED'`, org, id, box)
		if err != nil || tag.RowsAffected() != 1 {
			t.Fatal("simulate damaged NF-e evidence")
		}
		if _, err = w.Advance(ctx, p, id); err == nil {
			t.Fatal("damaged evidence retained a matched result")
		}
	}
	damaged := bytes.Clone(matched)
	damaged[len(damaged)-1] ^= 1
	replace(damaged)
	for _, target := range [][]byte{nfeTestSOAP(c.key, c.ref, true), c.processed()} {
		altered := bytes.Replace(target, []byte("<cStat>100"), []byte("<cStat>101"), 1)
		edited := bytes.Replace(evidence, target, altered, 1)
		if bytes.Equal(evidence, edited) {
			t.Fatal("missing status mutation")
		}
		box, err := vault.Seal(org, id, "MATCHED", edited)
		if err != nil {
			t.Fatal("prepare inconsistent NF-e evidence")
		}
		replace(box)
	}
}
