package nfe

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
)

const (
	batchService = "http://www.portalfiscal.inf.br/nfe/wsdl/NFeAutorizacao4"
	receiptTime  = "2026-12-22T11:01:00-04:00"
)

type samplePolicy55 struct {
	testArchive
	denyOriginal, denyReply bool
}

func (p *samplePolicy55) VerifyOriginal(_ context.Context, sale goods.Snapshot, lot uint64, signed []byte) (string, error) {
	if p.denyOriginal || lot != 42 || sale != p.sale || sha256.Sum256(signed) != p.frozen {
		return "", ErrInvalid
	}
	digest, err := checkSample(sale, p.pin, signed, sale.IssuedAt)
	clear(signed)
	return digest, err
}

func (p *samplePolicy55) VerifyEvidence(_ context.Context, s Scope, lot uint64, lookup bool, soap, processed []byte) error {
	d, err := checkSample(p.sale, p.pin, p.original, p.sale.IssuedAt)
	if err != nil || p.denyReply || s.AccessKey != p.sale.AccessKey() || s.Issuer != p.sale.IssuerCNPJ || s.Model != "55" || s.Digest != d || lot != 42 ||
		s.Municipality != "5107925" || lookup != (s.CertificateDigest != [32]byte{}) || lookup != bytes.Contains(soap, []byte("retConsSitNFe")) || !bytes.Contains(processed, p.original) ||
		!bytes.Contains(soap, []byte(d)) {
		return ErrInvalid
	}
	clear(soap)
	clear(processed)
	return nil
}

func newSample55(t *testing.T) (*Batch55, *samplePolicy55, string) {
	t.Helper()
	sale := syntheticGoods("55")
	der, doc := signedSample(t, "55")
	digest, err := checkSample(sale, der, doc, sale.IssuedAt)
	if err != nil {
		t.Fatal("test document")
	}
	p := &samplePolicy55{testArchive: testArchive{sale: sale, pin: der, original: bytes.Clone(doc), frozen: sha256.Sum256(doc)}}
	b, err := NewBatch55(t.Context(), sale, 42, doc, p.frozen, sha256.Sum256(p.pin), p)
	if err != nil {
		t.Fatal("batch admission")
	}
	clear(doc)
	return b, p, digest
}

func sampleProtocol55(digest string) string {
	return `<protNFe versao="4.00"><infProt Id="ID` + protocol + `"><tpAmb>2</tpAmb><verAplic>MTTEST</verAplic><chNFe>` + syntheticGoods("55").AccessKey() + `</chNFe><dhRecbto>` + receiptTime + `</dhRecbto><nProt>` + protocol + `</nProt><digVal>` + digest + `</digVal><cStat>100</cStat><xMotivo>Teste</xMotivo></infProt></protNFe>`
}

func sampleResponse55(digest string) string {
	return `<retEnviNFe xmlns="` + nfeNS + `" versao="4.00"><tpAmb>2</tpAmb><verAplic>MTTEST</verAplic><cStat>104</cStat><xMotivo>Teste</xMotivo><cUF>51</cUF><dhRecbto>` + receiptTime + `</dhRecbto>` + sampleProtocol55(digest) + `</retEnviNFe>`
}

func soap55(reply string) []byte {
	return []byte(`<s:Envelope xmlns:s="` + soapNS + `"><s:Body><nfeResultMsg xmlns="` + batchService + `">` + reply + `</nfeResultMsg></s:Body></s:Envelope>`)
}

func sampleBatch55(t *testing.T) (der, batch, response, processed []byte) {
	t.Helper()
	b, p, d := newSample55(t)
	batch, err := b.Prepare(t.Context())
	if err != nil || string(batch) != `<enviNFe xmlns="`+nfeNS+`" versao="4.00"><idLote>42</idLote><indSinc>1</indSinc>`+string(p.original)+"</enviNFe>" {
		t.Fatal("wrong batch")
	}
	reply := sampleResponse55(d)
	raw := soap55(reply)
	archive, err := b.Match(t.Context(), raw)
	clear(raw)
	out := archive.Processed
	if err != nil || archive.Protocol.Number != protocol || archive.Protocol.ReceivedAt.Format("2006-01-02T15:04:05Z07:00") != receiptTime ||
		!bytes.Equal(archive.Protocol.XML, soap55(reply)) || string(out) != `<nfeProc xmlns="`+nfeNS+`" versao="4.00">`+string(p.original)+sampleProtocol55(d)+"</nfeProc>" {
		t.Fatal("incomplete private evidence")
	}
	for _, v := range []any{b, *b, archive, archive.Protocol} {
		data, err := json.Marshal(v)
		if err != nil || string(data) != "{}" || strings.Contains(fmt.Sprintf("%+v %#v", v, v), p.sale.IssuerCNPJ) {
			t.Fatal("private evidence leaked")
		}
	}
	return p.pin, batch, []byte(reply), out
}

func TestBatch55RoundTrip(t *testing.T) { sampleBatch55(t) }

func TestBatch55RejectsContradictions(t *testing.T) {
	b, _, d := newSample55(t)
	good := string(soap55(sampleResponse55(d)))
	key := syntheticGoods("55").AccessKey()
	for _, tc := range [][3]string{
		{"batch-only", "<cStat>100", "<cStat>104"},
		{"receipt-only", "<cStat>104", "<cStat>103"},
		{"wrong-status", "<cStat>104", "<cStat>100"},
		{"wrong-namespace", batchService, batchService + "Zip"},
		{"wrong-version", `versao="4.00"`, `versao="3.10"`},
		{"alternate-operation", "retEnviNFe", "retConsSitNFe"},
		{"async", "<protNFe", "<infRec/><protNFe"},
		{"missing", sampleProtocol55(d), ""},
		{"duplicate", sampleProtocol55(d), strings.Repeat(sampleProtocol55(d), 2)},
		{"foreign", key, key65},
		{"wrong-digest", d, dg},
		{"production", "<tpAmb>2", "<tpAmb>1"},
		{"state", "<cUF>51", "<cUF>35"},
		{"wrong-protocol", "ID" + protocol, "ID151260000000002"},
		{"absent-number", "<nProt>" + protocol + "</nProt>", ""},
		{"absent-digest", "<digVal>" + d + "</digVal>", ""},
		{"nested-production", "<tpAmb>2</tpAmb><verAplic>MTTEST</verAplic><chNFe>", "<tpAmb>1</tpAmb><verAplic>MTTEST</verAplic><chNFe>"},
		{"duplicate-status", "<cStat>100", "<cStat>204"},
		{"inherited-prefix", sampleProtocol55(d), strings.NewReplacer("<protNFe ", `<x:protNFe xmlns:x="`+nfeNS+`" `, "</protNFe>", "</x:protNFe>").Replace(sampleProtocol55(d))},
		{"extra-protocol-namespace", "<protNFe ", `<protNFe xmlns:x="urn:other" `},
		{"inner-late", "<cStat>100", "<cStat>150"},
		{"outer-before-receipt", receiptTime, "2026-12-22T11:00:58-04:00"},
		{"before-issue", receiptTime + "</dhRecbto><nProt>", "2026-12-22T10:59:59-04:00</dhRecbto><nProt>"},
		{"offset", receiptTime, "2026-12-22T15:01:00Z"},
		{"subsecond", receiptTime, strings.Replace(receiptTime, "00-04", "00.0-04", 1)},
		{"extra-protocol-field", "</infProt>", "<cMsg>1</cMsg></infProt>"},
		{"duplicate-id", "<infProt ", `<infProt Id="ID` + protocol + `" `},
		{"out-of-order", "<cStat>100</cStat><xMotivo>Teste</xMotivo>", "<xMotivo>Teste</xMotivo><cStat>100</cStat>"},
		{"wrong-order-top", "<cStat>104</cStat><xMotivo>Teste</xMotivo>", "<xMotivo>Teste</xMotivo><cStat>104</cStat>"},
		{"outside-binding", "</infProt>", "</infProt><Signature/>"},
		{"comment", "<chNFe>", "<!--test--><chNFe>"},
		{"empty-body", good, ""},
		{"oversize", "<s:Body>", "<s:Body>" + strings.Repeat(" ", maxReply)},
	} {
		t.Run(tc[0], func(t *testing.T) {
			if !strings.Contains(good, tc[1]) {
				t.Fatal("missing mutation target")
			}
			got, err := b.Match(t.Context(), []byte(strings.Replace(good, tc[1], tc[2], 1)))
			if err != ErrUncertain || len(got.Processed)+len(got.Protocol.XML) != 0 || got.Protocol.Number != "" {
				t.Fatal("returned ambiguous evidence")
			}
		})
	}
}

func TestBatch55Admission(t *testing.T) {
	b, p, d := newSample55(t)
	type input struct {
		sale   goods.Snapshot
		lot    uint64
		signed []byte
		frozen [32]byte
		policy BatchPolicy
	}
	for name, edit := range map[string]func(*input){
		"wrong model":      func(i *input) { i.sale = syntheticGoods("65") },
		"amount":           func(i *input) { i.sale.AmountCentavos++ },
		"zero lot":         func(i *input) { i.lot = 0 },
		"lot overflow":     func(i *input) { i.lot = 1_000_000_000_000_000 },
		"edited original":  func(i *input) { i.signed[1] ^= 1 },
		"missing original": func(i *input) { i.signed = nil },
		"wrong pin":        func(i *input) { i.frozen[0] ^= 1 },
		"missing policy":   func(i *input) { i.policy = (*samplePolicy55)(nil) },
		"unsigned":         func(i *input) { i.signed, _ = PrepareGoods(i.sale); i.frozen = sha256.Sum256(i.signed) },
		"oversized":        func(i *input) { i.signed = make([]byte, 16<<10+1); i.frozen = sha256.Sum256(i.signed) },
	} {
		t.Run(name, func(t *testing.T) {
			i := input{p.sale, 42, bytes.Clone(p.original), p.frozen, p}
			edit(&i)
			if got, err := NewBatch55(t.Context(), i.sale, i.lot, i.signed, i.frozen, sha256.Sum256(p.pin), i.policy); got != nil || err != ErrInvalid {
				t.Fatal("invalid batch admitted")
			}
		})
	}
	raw := soap55(sampleResponse55(d))
	p.denyReply = true
	if got, err := b.Match(t.Context(), raw); err != ErrUncertain || got.Processed != nil || got.Protocol.XML != nil {
		t.Fatal("untrusted response")
	}
	p.denyReply = false
	p.denyOriginal = true
	if doc, err := b.Prepare(t.Context()); err != ErrInvalid || doc != nil {
		t.Fatal("revoked original")
	}
	if got, err := b.Match(t.Context(), raw); err != ErrInvalid || got.Processed != nil {
		t.Fatal("revoked evidence")
	}
}
