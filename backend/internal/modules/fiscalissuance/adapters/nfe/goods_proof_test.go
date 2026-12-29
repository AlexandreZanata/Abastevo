package nfe

import (
	"bytes"
	"crypto/sha256"
	"strings"
	"testing"
	"time"
)

// B-BR-FIS-032. Rebuild the signed target only from the reviewed snapshot.
// The verifier must not follow references or select a key from incoming XML.
func TestGoodsSignature(t *testing.T) {
	for _, model := range []string{"55", "65"} {
		t.Run(model, func(t *testing.T) {
			s := syntheticGoods(model)
			leaf, doc := signedSample(t, model)
			digest, err := checkSample(s, leaf, doc, s.IssuedAt)
			if err != nil || len(digest) != 28 || !bytes.Contains(doc, []byte("<DigestValue>"+digest+"</DigestValue>")) {
				t.Fatal("missing bound reference")
			}
			other := s
			other.AmountCentavos++
			if d, e := checkSample(other, leaf, doc, s.IssuedAt); d != "" || e != ErrInvalid {
				t.Fatal("rebound to changed sale")
			}
			for _, at := range []time.Time{s.IssuedAt.Add(-time.Second), s.IssuedAt.Add(2 * time.Hour), {}} {
				if d, e := checkSample(s, leaf, doc, at); d != "" || e != ErrInvalid {
					t.Fatal("accepted wrong clock")
				}
			}
			for _, pin := range [][]byte{nil, leaf[:len(leaf)-1], bytes.Repeat(leaf, 2)} {
				if d, e := checkSample(s, pin, doc, s.IssuedAt); d != "" || e != ErrInvalid {
					t.Fatal("accepted invalid pin")
				}
			}
			edits(t, model, doc, func(name string, changed []byte) {
				if sha256.Sum256(changed) == sha256.Sum256(doc) {
					t.Fatal("missing edit")
				}
				if d, e := checkSample(s, leaf, changed, s.IssuedAt); d != "" || e != ErrInvalid {
					t.Errorf("%s: changed evidence accepted", name)
				}
			})
		})
	}
}

func edits(t *testing.T, model string, doc []byte, check func(string, []byte)) {
	t.Helper()
	id := "NFe" + syntheticGoods(model).AccessKey()
	if model == "65" {
		supplementEdits(t, doc, check)
	} else if !bytes.Contains(doc, []byte("</infNFe><Signature ")) || bytes.Contains(doc, []byte("<infNFeSupl")) {
		t.Fatal("model 55 must not contain a supplement")
	}
	for _, p := range [][3]string{
		{"payload", "<vNF>123.45", "<vNF>123.46"},
		{"environment", "<tpAmb>2", "<tpAmb>1"},
		{"external-reference", "#" + id, "urn:synthetic:unavailable"},
		{"wrong-reference", "#" + id, "#absent"},
		{"duplicate-target", "<Signature ", "<infNFe Id=\"" + id + "\"/><Signature "},
		{"unexpected-supplement", "<Signature ", "<infNFeSupl/><Signature "},
		{"doctype", "<NFe ", "<!DOCTYPE NFe><NFe "},
		{"algorithm", "rsa-sha1", "rsa-sha256"},
	} {
		if bytes.Count(doc, []byte(p[1])) != 1 {
			t.Fatalf("%s: ambiguous mutation", p[0])
		}
		check(p[0], []byte(strings.Replace(string(doc), p[1], p[2], 1)))
	}
	for _, tag := range []string{"DigestValue", "SignatureValue", "X509Certificate"} {
		start := []byte("<" + tag + ">")
		at := bytes.Index(doc, start)
		if at < 0 || at+len(start) >= len(doc) {
			t.Fatal("missing signature field")
		}
		changed := bytes.Clone(doc)
		i := at + len(start)
		if changed[i] == 'A' {
			changed[i] = 'B'
		} else {
			changed[i] = 'A'
		}
		check(tag, changed)
	}
}

// B-BR-FIS-048. Keep the signed subtree and the complete XMLDSig bytes
// untouched in every control. Both verifiers must detect sibling edits.
func supplementEdits(t *testing.T, doc []byte, check func(string, []byte)) {
	t.Helper()
	const key = "512612ZZTEST00000101650010000000071482615370"
	const qr = "<qrCode>https://example.invalid/qr?p=" + key + "|3|2</qrCode>"
	const lookup = "<urlChave>https://example.invalid/consulta</urlChave>"
	const group = "<infNFeSupl>" + qr + lookup + "</infNFeSupl>"
	prefix, suffix, ok := strings.Cut(string(doc), group)
	if !ok || !strings.HasSuffix(prefix, "</infNFe>") || !strings.HasPrefix(suffix, "<Signature ") ||
		bytes.Count(doc, []byte("<infNFeSupl")) != 1 {
		t.Fatal("missing or misplaced exact NFC-e supplement")
	}
	for _, edit := range [][2]string{
		{"qr-omitted", ""},
		{"qr-duplicate", group + group},
		{"qr-order", "<infNFeSupl>" + lookup + qr + "</infNFeSupl>"},
		{"qr-host", strings.Replace(group, "example.invalid/qr", "altered.invalid/qr", 1)},
		{"qr-key", strings.Replace(group, key, key[:43]+"1", 1)},
		{"qr-environment", strings.Replace(group, "|3|2", "|3|1", 1)},
		{"qr-version", strings.Replace(group, "|3|2", "|9|2", 1)},
		{"qr-extra", strings.Replace(group, "|3|2", "|3|2|0", 1)},
		{"qr-lookup", strings.Replace(group, "/consulta", "/alterada", 1)},
		{"qr-encoded", strings.Replace(group, "|3|2", "|3|&#50;", 1)},
	} {
		if edit[1] == group {
			t.Fatal("ineffective NFC-e supplement mutation")
		}
		check(edit[0], []byte(prefix+edit[1]+suffix))
	}
}
