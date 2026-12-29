//go:build integration

package adapters_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/dpsvault"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
	"github.com/jackc/pgx/v5"
)

const (
	nfeTestNS      = "http://www.portalfiscal.inf.br/nfe"
	nfeTestReceipt = "2026-12-22T11:01:00-04:00"
)

var nfeTestPeer = sha256.Sum256([]byte("synthetic lookup mTLS pin"))

func nfeTestProtocol(key, ref string) string {
	return `<protNFe versao="4.00"><infProt Id="ID151260000000001"><tpAmb>2</tpAmb><verAplic>MTTEST</verAplic><chNFe>` +
		key + `</chNFe><dhRecbto>` + nfeTestReceipt + `</dhRecbto><nProt>151260000000001</nProt><digVal>` +
		ref + `</digVal><cStat>100</cStat><xMotivo>Teste</xMotivo></infProt></protNFe>`
}

func nfeTestSOAP(key, ref string, lookup bool) []byte {
	service, root, status, at, extra := "NFeAutorizacao4", "retEnviNFe", "104", nfeTestReceipt, ""
	if lookup {
		service, root, status, at, extra = "NFeConsultaProtocolo4", "retConsSitNFe", "100", "2026-12-22T11:10:00-04:00", "<chNFe>"+key+"</chNFe>"
	}
	return []byte(`<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body><nfeResultMsg xmlns="` +
		nfeTestNS + "/wsdl/" + service + `"><` + root + ` xmlns="` + nfeTestNS + `" versao="4.00"><tpAmb>2</tpAmb><verAplic>MTTEST</verAplic><cStat>` +
		status + `</cStat><xMotivo>Teste</xMotivo><cUF>51</cUF><dhRecbto>` + at + `</dhRecbto>` + extra +
		nfeTestProtocol(key, ref) + "</" + root + "></nfeResultMsg></s:Body></s:Envelope>")
}

type nfeTestPolicy struct {
	denied bool
	peer   [32]byte
}

func (nfeTestPolicy) VerifyOriginal(ctx context.Context, sale goods.Snapshot, lot uint64, signed []byte) (string, error) {
	if ctx.Err() != nil || lot == 0 || sale.IssuerCNPJ != previewProvider && sale.IssuerCNPJ != previewBranch {
		return "", nfe.ErrInvalid
	}
	return nfe.VerifyCompact55(sale, signed, nfeTestLeafDER())
}

func (p nfeTestPolicy) VerifyEvidence(_ context.Context, s nfe.Scope, lot uint64, lookup bool, soap, processed []byte) error {
	var peer [32]byte
	if lookup {
		peer = p.peer
		if peer == [32]byte{} {
			peer = nfeTestPeer
		}
	}
	if p.denied || lot == 0 || s.Model != "55" || s.Municipality != "5107925" ||
		s.CertificateDigest != peer ||
		!bytes.Equal(soap, nfeTestSOAP(s.AccessKey, s.Digest, lookup)) ||
		!bytes.HasSuffix(processed, []byte(nfeTestProtocol(s.AccessKey, s.Digest)+"</nfeProc>")) {
		return nfe.ErrInvalid
	}
	return nil
}

func nfePermit(context.Context, pgx.Tx, app.Principal, fiscal.NFeApproval, app.GoodsPreviewInput, string) error {
	return nil
}

func nfeWorkers(t *testing.T, x splitFixture) (fiscal.NFeWorker, fiscal.NFeWorker, app.Principal, []byte) {
	t.Helper()
	_, actor := previewAuthority(x)
	key := make([]byte, 32)
	rand.Read(key)
	create := func() fiscal.NFeWorker {
		vault, err := dpsvault.NewGoods(1, map[uint32][]byte{1: key})
		if err != nil {
			t.Fatal("initialize synthetic NF-e vault")
		}
		leaf := nfeTestLeafDER()
		if len(leaf) == 0 {
			t.Fatal("initialize synthetic NF-e leaf")
		}
		return fiscal.NFeWorker{Store: nfeOperatorStore(t, x), Vault: vault, LeafDER: leaf,
			Authorize: nfePermit, Sign: nfeTestSign, Policy: nfeTestPolicy{}}
	}
	return create(), create(), actor, key
}

type nfeCommand struct {
	a                fiscal.NFeApproval
	in               app.GoodsPreviewInput
	key, ref         string
	unsigned, signed []byte
}

func nfeApproval(t *testing.T, x splitFixture, m productBody, lot int64) nfeCommand {
	t.Helper()
	c := nfeUnsignedApproval(t, x, m, lot)
	c.signed, c.ref = nfeTestProof(c.unsigned, c.key)
	if len(c.signed) == 0 || c.ref == "" {
		t.Fatal("unexpected synthetic NF-e profile")
	}
	return c
}

// The restoration drill cannot prepare a signature before the worker
// commits SIGNING. Keep the exact bytes returned by the company API.
func nfeUnsignedApproval(t *testing.T, x splitFixture, m productBody, lot int64) nfeCommand {
	t.Helper()
	view := x.call(t, x.owner, goodsPath, m, 200, "", "")
	b, err := json.Marshal(m)
	var in app.GoodsPreviewInput
	if err != nil || json.Unmarshal(b, &in) != nil || !in.ValidReferences() {
		t.Fatal("invalid synthetic goods declarations")
	}
	raw := view["xml"].(string)
	_, tail, ok := strings.Cut(raw, `Id="NFe`)
	key, _, end := strings.Cut(tail, `"`)
	if !ok || !end || len(key) != 44 {
		t.Fatal("missing synthetic NF-e identity")
	}
	leaf := nfeTestLeafDER()
	if len(leaf) == 0 || view["sha256"] != fmt.Sprintf("%x", sha256.Sum256([]byte(raw))) {
		t.Fatal("synthetic leaf or preview digest unavailable")
	}
	return nfeCommand{a: fiscal.NFeApproval{OperationID: onboardingID(t), ReviewerID: onboardingID(t),
		PreviewHash: view["sha256"].(string), LeafHash: fmt.Sprintf("%x", sha256.Sum256(leaf)),
		FirstNumber: 7, FirstLot: 42, Lot: lot, Expires: time.Now().Add(time.Hour).Unix()},
		in: in, key: key, unsigned: []byte(raw)}
}

func (c nfeCommand) batch() []byte {
	return []byte(`<enviNFe xmlns="` + nfeTestNS + `" versao="4.00"><idLote>` + strconv.FormatInt(c.a.Lot, 10) +
		"</idLote><indSinc>1</indSinc>" + string(c.signed) + "</enviNFe>")
}

func (c nfeCommand) processed() []byte {
	return []byte(`<nfeProc xmlns="` + nfeTestNS + `" versao="4.00">` + string(c.signed) + nfeTestProtocol(c.key, c.ref) + "</nfeProc>")
}

func nfeReserve(t *testing.T, w fiscal.NFeWorker, p app.Principal, c nfeCommand) {
	t.Helper()
	if replay, err := w.Reserve(t.Context(), p, c.a, c.in); err != nil || replay {
		t.Fatal("could not reserve a fresh NF-e journal entry", err)
	}
}

func nfeProgress(t *testing.T, w fiscal.NFeWorker, p app.Principal, id string, want dispatch.State) fiscal.NFeProgress {
	t.Helper()
	got, err := w.Advance(t.Context(), p, id)
	if err != nil || got.Stage != want {
		t.Fatalf("expected %s, got %s (%v)", want, got.Stage, err)
	}
	return got
}
