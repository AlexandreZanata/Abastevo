//go:build integration

package adapters_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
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
	nfeTestLeaf    = "NF-e journal synthetic leaf"
	nfeTestReceipt = "2026-12-22T11:01:00-04:00"
)

var nfeTestPeer = sha256.Sum256([]byte("synthetic lookup mTLS pin"))

// These are deterministic wire markers, not signatures. B-BR-FIS-038
// exercises real synthetic XMLDSig and independent XSD validation separately.
func nfeTestProof(unsigned []byte, key string) ([]byte, string) {
	binding := sha256.Sum256(unsigned)
	ref := base64.StdEncoding.EncodeToString(binding[:20])
	const ds = "http://www.w3.org/2000/09/xmldsig#"
	const c14n = "http://www.w3.org/TR/2001/REC-xml-c14n-20010315"
	proof := `<Signature xmlns="` + ds + `"><SignedInfo><CanonicalizationMethod Algorithm="` + c14n + `"/>` +
		`<SignatureMethod Algorithm="` + ds + `rsa-sha1"/><Reference URI="#NFe` + key + `"><Transforms>` +
		`<Transform Algorithm="` + ds + `enveloped-signature"/><Transform Algorithm="` + c14n + `"/></Transforms>` +
		`<DigestMethod Algorithm="` + ds + `sha1"/><DigestValue>` + ref + `</DigestValue></Reference></SignedInfo>` +
		`<SignatureValue>AA==</SignatureValue><KeyInfo><X509Data><X509Certificate>` +
		base64.StdEncoding.EncodeToString([]byte(nfeTestLeaf)) + `</X509Certificate></X509Data></KeyInfo></Signature></NFe>`
	return []byte(strings.TrimSuffix(string(unsigned), "</NFe>") + proof), ref
}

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

type nfeTestPolicy struct{ denied bool }

func (nfeTestPolicy) VerifyOriginal(_ context.Context, sale goods.Snapshot, lot uint64, signed []byte) (string, error) {
	unsigned, err := nfe.PrepareGoods(sale)
	want, ref := nfeTestProof(unsigned, sale.AccessKey())
	if err != nil || lot == 0 || !bytes.Equal(signed, want) {
		return "", nfe.ErrInvalid
	}
	return ref, nil
}

func (p nfeTestPolicy) VerifyEvidence(_ context.Context, s nfe.Scope, lot uint64, lookup bool, soap, processed []byte) error {
	var peer [32]byte
	if lookup {
		peer = nfeTestPeer
	}
	if p.denied || lot == 0 || s.Model != "55" || s.Municipality != "5107925" ||
		s.CertificateDigest != peer ||
		!bytes.Equal(soap, nfeTestSOAP(s.AccessKey, s.Digest, lookup)) ||
		!bytes.HasSuffix(processed, []byte(nfeTestProtocol(s.AccessKey, s.Digest)+"</nfeProc>")) {
		return nfe.ErrInvalid
	}
	return nil
}

func nfeTestSign(_ context.Context, s goods.Snapshot, unsigned []byte) ([]byte, error) {
	want, err := nfe.PrepareGoods(s)
	if err != nil || !bytes.Equal(unsigned, want) {
		return nil, nfe.ErrInvalid
	}
	signed, _ := nfeTestProof(unsigned, s.AccessKey())
	return signed, nil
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
		return fiscal.NFeWorker{Store: nfeOperatorStore(t, x), Vault: vault, LeafDER: []byte(nfeTestLeaf),
			Authorize: nfePermit, Sign: nfeTestSign, Policy: nfeTestPolicy{}}
	}
	return create(), create(), actor, key
}

type nfeCommand struct {
	a        fiscal.NFeApproval
	in       app.GoodsPreviewInput
	key, ref string
	signed   []byte
}

func nfeApproval(t *testing.T, x splitFixture, m productBody, lot int64) nfeCommand {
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
	signed, ref := nfeTestProof([]byte(raw), key)
	return nfeCommand{a: fiscal.NFeApproval{OperationID: onboardingID(t), ReviewerID: onboardingID(t),
		PreviewHash: view["sha256"].(string), LeafHash: fmt.Sprintf("%x", sha256.Sum256([]byte(nfeTestLeaf))),
		FirstNumber: 7, FirstLot: 42, Lot: lot, Expires: time.Now().Add(time.Hour).Unix()},
		in: in, key: key, ref: ref, signed: signed}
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
