//go:build integration

package adapters_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
)

// Return the synthetic reply to the fixture shape before its exact policy.
type nfeAlertPolicy struct {
	nfeTestPolicy
	edit *strings.Replacer
}

func (p nfeAlertPolicy) VerifyEvidence(ctx context.Context, s nfe.Scope, lot uint64, lookup bool, soap, processed []byte) error {
	plain := func(raw []byte) []byte { return []byte(p.edit.Replace(string(raw))) }
	return p.nfeTestPolicy.VerifyEvidence(ctx, s, lot, lookup, plain(soap), plain(processed))
}

// B-BR-FIS-102. Codes 120 and 150 end the same journal state as 100. The v1
// receipt keeps its layout, so evidence stored before this rule still opens.
func TestFiscalNFeAuthorizedReplies(t *testing.T) { fiscalNFeAuthorizedReplies(t, "55") }

// The same scenario must hold for a consumer invoice (B-BR-FIS-210).
func TestFiscalNFCeAuthorizedReplies(t *testing.T) { fiscalNFeAuthorizedReplies(t, "65") }

func fiscalNFeAuthorizedReplies(t *testing.T, model string) {
	t.Helper()
	const alert = "<cMsg>0123</cMsg><xMsg>Alerta sintético</xMsg>"
	const plain = "<cStat>100</cStat><xMotivo>Teste</xMotivo></infProt>"
	for _, tc := range []struct {
		name, reply string
		lookup      bool
	}{
		{"stored v1 send", plain, false},
		{"stored v1 lookup", plain, true},
		{"late", "<cStat>150</cStat><xMotivo>Teste</xMotivo></infProt>", false},
		{"alerts", "<cStat>120</cStat><xMotivo>Teste</xMotivo>" + alert + alert + "</infProt>", false},
		{"late lookup with alert", "<cStat>150</cStat><xMotivo>Teste</xMotivo>" + alert + "</infProt>", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := expenseSplitFixture(t)
			m := goodsRequest(t, x, model)
			goodsDeclaration(t, x, 0, "94033000", "Mesa & suporte")
			w, other, p, _ := nfeWorkers(t, x)
			policy := nfeAlertPolicy{edit: strings.NewReplacer(tc.reply, plain)}
			w.Policy, other.Policy = policy, policy
			c := nfeApproval(t, x, m, 42)
			id, org := c.a.OperationID, p.Scope.OrgID().String()
			nfeReserve(t, w, p, c)
			nfeProgress(t, w, p, id, dispatch.Signed)
			answer := func(lookup bool) []byte {
				return []byte(strings.Replace(string(nfeTestSOAP(c.key, c.ref, lookup)), plain, tc.reply, 1))
			}
			sends := 0
			w.Submit = func(context.Context, []byte) ([]byte, error) {
				sends++
				if tc.lookup {
					return nil, context.DeadlineExceeded
				}
				return answer(false), nil
			}
			var pin [32]byte
			if tc.lookup {
				if _, err := w.Advance(t.Context(), p, id); err != nil {
					t.Fatal("lost reply", err)
				}
				ageNFe(t, x, id)
				pin = nfeTestPeer
				w.Lookup = func(context.Context, string, string) ([]byte, [32]byte, error) { return answer(true), nfeTestPeer, nil }
			}
			nfeProgress(t, w, p, id, dispatch.Matched)
			// Rebuild the version 1 receipt by hand and reopen it elsewhere.
			var box []byte
			if err := x.f.Admin.QueryRow(t.Context(), `SELECT evidence_box FROM org_fiscal_nfe_steps
				WHERE org_id=$1 AND operation_id=$2 AND stage='MATCHED'`, org, id).Scan(&box); err != nil {
				t.Fatal("missing receipt")
			}
			got, err := w.Vault.ForModel(model).Open(org, id, "MATCHED", box)
			soap := answer(tc.lookup)
			want := append([]byte{1}, pin[:]...)
			want = binary.BigEndian.AppendUint32(want, uint32(len(soap)))
			want = append(want, soap...)
			want = append(want, bytes.Replace(c.processed(), []byte(plain), []byte(tc.reply), 1)...)
			if err != nil || !bytes.Equal(got, want) {
				t.Fatal("version 1 receipt changed")
			}
			nfeProgress(t, other, p, id, dispatch.Matched)
			if sends != 1 {
				t.Fatal("authorized reply caused another submission")
			}
			// A stored receipt edited to an unlisted code never opens.
			code, _, _ := strings.Cut(tc.reply, "</cStat>")
			for _, status := range []string{"101", "110", "151"} {
				edited := bytes.ReplaceAll(got, []byte(code+"</cStat>"), []byte("<cStat>"+status+"</cStat>"))
				sealed, err := w.Vault.ForModel(model).Seal(org, id, "MATCHED", edited)
				if err != nil || bytes.Equal(edited, got) {
					t.Fatal("prepare unlisted code")
				}
				if tag, err := x.f.Admin.Exec(t.Context(), `UPDATE org_fiscal_nfe_steps SET evidence_box=$3
					WHERE org_id=$1 AND operation_id=$2 AND stage='MATCHED'`, org, id, sealed); err != nil || tag.RowsAffected() != 1 {
					t.Fatal("store unlisted code")
				}
				if _, err := other.Advance(t.Context(), p, id); err == nil {
					t.Fatal("unlisted code opened", status)
				}
			}
		})
	}
}
