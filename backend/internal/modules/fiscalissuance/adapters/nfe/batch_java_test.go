package nfe

import (
	"bytes"
	"strings"
	"testing"
)

// B-BR-FIS-038. Verify the signature in the final DOM, including inherited
// namespace context. An intact signature alone cannot validate the protocol.
func TestGoodsSignatureBatchJava(t *testing.T) {
	requireJavaGoods(t)
	const nested = "--nfe-proc"
	der, _, _, processed := sampleBatch55(t)
	checkJavaGoods(t, der, processed, true, nested)
	doc := string(processed)
	start, end := strings.Index(doc, "<NFe "), strings.Index(doc, "<protNFe ")
	if start < 0 || end <= start {
		t.Fatal("missing synthetic document or protocol")
	}
	original := []byte(doc[start:end])
	s := syntheticGoods("55")
	ref, err := checkSample(s, der, original, s.IssuedAt)
	if err != nil {
		t.Fatal("invalid signed original")
	}
	t.Run("explicit-mode", func(t *testing.T) {
		checkJavaGoods(t, der, processed, false)
		checkJavaGoods(t, der, original, false, nested)
	})
	other, receipt := signedSample(t, "65")
	t.Run("different-pin", func(t *testing.T) { checkJavaGoods(t, other, processed, false, nested) })
	// B-BR-FIS-212. The journal keeps this form of 65 too. The supplement is
	// outside the signature, so an edit of it must fail on its own.
	t.Run("model-65", func(t *testing.T) {
		s65 := syntheticGoods("65")
		digest, err := checkSample(s65, other, receipt, s65.IssuedAt)
		if err != nil {
			t.Fatal("invalid synthetic receipt")
		}
		prot := strings.NewReplacer(s.AccessKey(), s65.AccessKey(), ref, digest).Replace(doc[end:])
		whole := doc[:start] + string(receipt) + prot
		checkJavaGoods(t, other, []byte(whole), true, nested)
		checkJavaGoods(t, other, []byte(whole), false)
		for _, change := range [][2]string{
			{"|3|2</qrCode>", "|3|1</qrCode>"},
			{"<urlChave>https://example.invalid", "<urlChave>https://other.invalid"},
			{"<chNFe>" + s65.AccessKey(), "<chNFe>" + s.AccessKey()},
			{"<digVal>" + digest, "<digVal>" + ref},
			{"<cStat>100", "<cStat>204"},
		} {
			if strings.Count(whole, change[0]) != 1 {
				t.Fatal("ambiguous synthetic edit")
			}
			checkJavaGoods(t, other, []byte(strings.Replace(whole, change[0], change[1], 1)), false, nested)
		}
	})
	for _, change := range [][3]string{
		{"inherited-namespace", "<nfeProc ", `<nfeProc xmlns:extra="urn:synthetic" `},
		{"protocol-namespace", "<protNFe ", `<protNFe xmlns="urn:synthetic" `},
		{"duplicate-target", "<Signature ", `<infNFe Id="NFe` + s.AccessKey() + `"/><Signature `},
		{"reference-to-protocol", "#NFe" + s.AccessKey(), "#ID" + protocol},
		{"signed-total", "<vNF>123.45", "<vNF>123.46"},
		{"protocol-key", "<chNFe>" + s.AccessKey(), "<chNFe>" + syntheticGoods("65").AccessKey()},
		{"protocol-digest", "<digVal>" + ref, "<digVal>" + dg},
		{"protocol-environment", "<tpAmb>2</tpAmb><verAplic>", "<tpAmb>1</tpAmb><verAplic>"},
		{"wrong-receipt-time", "2026-12-22T11:01:00-04:00", "2026-12-22T10:59:00-04:00"},
		{"protocol-id", "ID" + protocol, "ID151260000000002"},
		{"protocol-number", "<nProt>" + protocol, "<nProt>151260000000002"},
		{"batch-status", "<cStat>100", "<cStat>104"},
		{"extra-protocol-data", "</infProt>", "<cMsg>1</cMsg><xMsg>Teste</xMsg></infProt>"},
	} {
		t.Run(change[0], func(t *testing.T) {
			if strings.Count(doc, change[1]) != 1 {
				t.Fatal("ambiguous synthetic edit")
			}
			changed := strings.Replace(doc, change[1], change[2], 1)
			checkJavaGoods(t, der, []byte(changed), false, nested)
		})
	}
	t.Run("signature-value", func(t *testing.T) {
		const tag = "<SignatureValue>"
		changed := bytes.Clone(processed)
		i := bytes.Index(changed, []byte(tag))
		if i < 0 || i+len(tag) >= len(changed) {
			t.Fatal("missing synthetic signature")
		}
		i += len(tag)
		if changed[i] == 'A' {
			changed[i] = 'B'
		} else {
			changed[i] = 'A'
		}
		checkJavaGoods(t, der, changed, false, nested)
	})
}

// Keep the signed invoice attached to its ancestors. Adding a prefix on
// the envelope changes inclusive C14N even with identical invoice bytes.
func TestGoodsSignatureSOAPJava(t *testing.T) {
	requireJavaGoods(t)
	der, batch, _, _ := sampleBatch55(t)
	const mode = "--soap-batch"
	wire := `<Envelope xmlns="` + soapNS + `"><Body><nfeDadosMsg xmlns="` + batchService + `">` + string(batch) + `</nfeDadosMsg></Body></Envelope>`
	checkJavaGoods(t, der, []byte(wire), true, mode)
	retail, p, _ := newSample65(t)
	consumer, err := retail.Prepare(t.Context())
	if err != nil {
		t.Fatal("model 65 batch")
	}
	wire65 := strings.Replace(wire, string(batch), string(consumer), 1)
	checkJavaGoods(t, p.pin, []byte(wire65), true, mode)
	checkJavaGoods(t, p.pin, []byte(strings.Replace(wire65, "|3|2</qrCode>", "|3|1</qrCode>", 1)), false, mode)
	prefixed := strings.NewReplacer("<Envelope xmlns=", "<s:Envelope xmlns:s=", "<Body>", "<s:Body>", "</Body>", "</s:Body>", "</Envelope>", "</s:Envelope>").Replace(wire)
	for name, changed := range map[string]string{
		"ancestor-prefix":  prefixed,
		"lot":              strings.Replace(wire, "<idLote>42", "<idLote>43", 1),
		"service":          strings.Replace(wire, batchService, batchService+"Other", 1),
		"body":             strings.Replace(wire, "</Body>", "<Body/></Body>", 1),
		"missing-envelope": string(batch),
	} {
		t.Run(name, func(t *testing.T) { checkJavaGoods(t, der, []byte(changed), false, mode) })
	}
}
