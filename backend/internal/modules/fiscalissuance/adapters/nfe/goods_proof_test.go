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
