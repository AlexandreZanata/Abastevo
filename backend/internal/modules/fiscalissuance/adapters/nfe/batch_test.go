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
		{"denied", "<cStat>100", "<cStat>110"},
		{"cancelled", "<cStat>100", "<cStat>101"},
		{"near-authorized", "<cStat>100", "<cStat>1500"},
		{"padded-status", "<cStat>100", "<cStat> 100"},
		{"outer-before-receipt", receiptTime, "2026-12-22T11:00:58-04:00"},
		{"before-issue", receiptTime + "</dhRecbto><nProt>", "2026-12-22T10:54:59-04:00</dhRecbto><nProt>"},
		{"offset", receiptTime, "2026-12-22T15:01:00Z"},
		{"subsecond", receiptTime, strings.Replace(receiptTime, "00-04", "00.0-04", 1)},
		{"lone-code", "</infProt>", "<cMsg>1</cMsg></infProt>"},
		{"lone-message", "</infProt>", "<xMsg>Teste</xMsg></infProt>"},
		{"reversed-message", "</infProt>", "<xMsg>Teste</xMsg><cMsg>1</cMsg></infProt>"},
		{"paired-codes", "</infProt>", "<cMsg>1</cMsg><cMsg>2</cMsg><xMsg>A</xMsg><xMsg>B</xMsg></infProt>"},
		{"six-messages", "</infProt>", strings.Repeat("<cMsg>1</cMsg><xMsg>Teste</xMsg>", 6) + "</infProt>"},
		{"message-before-status", "<cStat>100", "<cMsg>1</cMsg><xMsg>Teste</xMsg><cStat>100"},
		{"message-code", "</infProt>", "<cMsg>1A</cMsg><xMsg>Teste</xMsg></infProt>"},
		{"long-message-code", "</infProt>", "<cMsg>12345</cMsg><xMsg>Teste</xMsg></infProt>"},
		{"long-message", "</infProt>", "<cMsg>1</cMsg><xMsg>" + strings.Repeat("é", 256) + "</xMsg></infProt>"},
		{"padded-message", "</infProt>", "<cMsg>1</cMsg><xMsg> Teste</xMsg></infProt>"},
		{"empty-message", "</infProt>", "<cMsg>1</cMsg><xMsg></xMsg></infProt>"},
		{"message-on-batch", "<protNFe", "<cMsg>1</cMsg><xMsg>Teste</xMsg><protNFe"},
		{"unknown-after-message", "</infProt>", "<cMsg>1</cMsg><xMsg>Teste</xMsg><xObs>Teste</xObs></infProt>"},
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

// B-BR-FIS-102. Three codes authorize the document. The exact code and up to
// five ordered alerts stay in the evidence on send and on lookup.
func TestBatch55AuthorizedSet(t *testing.T) {
	b, p, d := newSample55(t)
	key := p.sale.AccessKey()
	pair := func(code, text string) string { return "<cMsg>" + code + "</cMsg><xMsg>" + text + "</xMsg>" }
	alerts := pair("0001", "Alerta &amp; teste") + pair("2", strings.Repeat("é", 255)) + pair("30", "C") + pair("4", "D") + pair("5", "E")
	for _, status := range []string{"100", "120", "150"} {
		for _, group := range []string{"", pair("7", "Teste"), alerts} {
			edit := strings.NewReplacer("<cStat>100</cStat>", "<cStat>"+status+"</cStat>", "</infProt>", group+"</infProt>")
			protocol55 := edit.Replace(sampleProtocol55(d))
			template := response("55", key)
			head, tail := template[:strings.Index(template, "<protNFe")], template[strings.Index(template, "</retConsSitNFe>"):]
			replies := map[string]string{"send": strings.Replace(string(soap55(sampleResponse55(d))), sampleProtocol55(d), protocol55, 1),
				"lookup": head + protocol55 + tail, "lookup same code": strings.Replace(head, "<cStat>100", "<cStat>"+status, 1) + protocol55 + tail}
			for name, raw := range replies {
				var got Archive55
				var err error
				if name == "send" {
					got, err = b.Match(t.Context(), []byte(raw))
				} else {
					got, err = b.MatchLookup(t.Context(), []byte(raw), [32]byte{1})
				}
				if err != nil || got.Protocol.Status != status || string(got.Protocol.XML) != raw || !bytes.Contains(got.Processed, []byte(protocol55)) ||
					len(got.Protocol.Messages) != strings.Count(group, "<cMsg>") {
					t.Fatal("authorized reply lost or changed", name, status, len(group))
				}
				if group == alerts && (got.Protocol.Messages[0] != (Message{Code: "0001", Text: "Alerta & teste"}) || got.Protocol.Messages[4] != (Message{Code: "5", Text: "E"})) {
					t.Fatal("alerts out of order")
				}
				if strings.Contains(fmt.Sprintf("%+v %#v", got.Protocol, got.Protocol.Messages), "Alerta") {
					t.Fatal("authority message disclosed")
				}
			}
		}
	}
	// The two levels of a lookup never disagree beyond the plain found code.
	template := response("55", key)
	for _, pair := range [][2]string{{"150", "100"}, {"120", "150"}, {"101", "100"}, {"104", "100"}, {"101", "101"}} {
		raw := strings.Replace(template[:strings.Index(template, "<protNFe")], "<cStat>100", "<cStat>"+pair[0], 1) +
			strings.Replace(sampleProtocol55(d), "<cStat>100", "<cStat>"+pair[1], 1) + template[strings.Index(template, "</retConsSitNFe>"):]
		if got, err := b.MatchLookup(t.Context(), []byte(raw), [32]byte{1}); err != ErrUncertain || got.Processed != nil {
			t.Fatal("contradictory lookup accepted", pair)
		}
	}
}

// B-BR-FIS-103. MOC B09-10 refuses a document issued more than five minutes
// after its reception, so an accepted one can carry up to that difference.
func TestBatch55ClockTolerance(t *testing.T) {
	b, p, d := newSample55(t)
	const stamp = receiptTime + "</dhRecbto><nProt>"
	template := response("55", p.sale.AccessKey())
	lookup := template[:strings.Index(template, "<protNFe")] + sampleProtocol55(d) + template[strings.Index(template, "</retConsSitNFe>"):]
	for _, tc := range []struct {
		at string
		ok bool
	}{
		{"2026-12-22T11:00:00-04:00", true},
		{"2026-12-22T10:59:59-04:00", true},
		{"2026-12-22T10:55:00-04:00", true},
		{"2026-12-22T09:55:00-05:00", true},
		{"2026-12-22T10:54:59-04:00", false},
		{"2026-12-22T09:54:59-05:00", false},
		{"2025-12-22T11:00:00-04:00", false},
	} {
		edit := strings.NewReplacer(stamp, tc.at+"</dhRecbto><nProt>")
		_, send := b.Match(t.Context(), []byte(edit.Replace(string(soap55(sampleResponse55(d))))))
		_, query := b.MatchLookup(t.Context(), []byte(edit.Replace(lookup)), [32]byte{1})
		if (send == nil) != tc.ok || (query == nil) != tc.ok {
			t.Fatal(tc.at, send, query)
		}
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
