package nfe

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"math/big"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
)

type careless55 struct {
	*samplePolicy55
	ref string
}

func (p careless55) VerifyOriginal(context.Context, goods.Snapshot, uint64, []byte) (string, error) {
	return p.ref, nil
}

// B-BR-FIS-041. Approval and a new SHA-256 cannot repair a broken signature.
func TestCompact55PolicyAloneCannotAdmit(t *testing.T) {
	_, p, d := newSample55(t)
	edits(t, "55", p.original, func(name string, changed []byte) {
		b, e := NewBatch55(t.Context(), p.sale, 42, changed, sha256.Sum256(changed), sha256.Sum256(p.pin), careless55{p, d})
		if e != ErrInvalid || b != nil {
			t.Errorf("%s: changed document admitted", name)
		}
	})
}

func TestCompact55Binding(t *testing.T) {
	_, p, d := newSample55(t)
	if got, err := VerifyCompact55(p.sale, p.original, p.pin); err != nil || got != d {
		t.Fatal("wrong signed reference")
	}
	_, other, _ := newSample55(t)
	for _, leaf := range [][]byte{nil, p.pin[:len(p.pin)-1], other.pin, make([]byte, maxLeaf55+1)} {
		if got, e := VerifyCompact55(p.sale, p.original, leaf); got != "" || e != ErrInvalid {
			t.Fatal("accepted wrong signing certificate")
		}
		if b, e := NewBatch55(t.Context(), p.sale, 42, p.original, p.frozen, sha256.Sum256(leaf), careless55{p, d}); e != ErrInvalid || b != nil {
			t.Fatal("ignored approval pin")
		}
	}
	if b, e := NewBatch55(t.Context(), p.sale, 42, p.original, p.frozen, sha256.Sum256(p.pin), careless55{p, "AAAAAAAAAAAAAAAAAAAAAAAAAAA="}); e != ErrInvalid || b != nil {
		t.Fatal("ignored policy reference mismatch")
	}
	for _, delta := range []time.Duration{-2 * time.Hour, 2 * time.Hour} {
		s := p.sale
		s.IssuedAt = s.IssuedAt.Add(delta)
		if got, e := VerifyCompact55(s, p.original, p.pin); got != "" || e != ErrInvalid {
			t.Fatal("accepted different issue time")
		}
	}
	leaf, doc := signedSample(t, "65")
	if got, e := VerifyCompact55(syntheticGoods("65"), doc, leaf); got != "" || e != ErrInvalid {
		t.Fatal("admitted a different model")
	}
	for _, tag := range []string{"SignatureValue", "X509Certificate"} {
		prefix := []byte("<" + tag + ">")
		raw := bytes.Replace(p.original, prefix, append(prefix, '\n'), 1)
		if got, e := VerifyCompact55(p.sale, raw, p.pin); got != "" || e != ErrInvalid {
			t.Fatal("admitted a noncanonical base64 field")
		}
	}
}

// Reject an unsuitable credential before consuming a number.
func TestCompact55CredentialProfile(t *testing.T) {
	at := syntheticGoods("55").IssuedAt
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal("synthetic RSA key")
	}
	ec, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal("synthetic EC key")
	}
	tmpl := x509.Certificate{SerialNumber: big.NewInt(9), NotBefore: at.Add(-time.Hour), NotAfter: at.Add(time.Hour),
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature}
	leaf := func(c x509.Certificate, pub any) []byte {
		t.Helper()
		der, e := x509.CreateCertificate(rand.Reader, &c, &tmpl, pub, key)
		if e != nil {
			t.Fatal("synthetic certificate")
		}
		return der
	}
	valid := leaf(tmpl, &key.PublicKey)
	if !CompatibleLeaf55(valid, at) || CompatibleLeaf55(valid, time.Time{}) || CompatibleLeaf55(valid, at.Add(2*time.Hour)) ||
		CompatibleLeaf55(valid, at.Add(-2*time.Hour)) || CompatibleLeaf55(leaf(tmpl, &ec.PublicKey), at) {
		t.Fatal("certificate time or key screening")
	}
	for name, alter := range map[string]func(*x509.Certificate){
		"issuer": func(c *x509.Certificate) { c.IsCA = true },
		"usage":  func(c *x509.Certificate) { c.KeyUsage = x509.KeyUsageKeyEncipherment },
		"unknown critical extension": func(c *x509.Certificate) {
			c.ExtraExtensions = []pkix.Extension{{Id: asn1.ObjectIdentifier{1, 2, 3, 4}, Critical: true, Value: []byte{5, 0}}}
		},
	} {
		c := tmpl
		alter(&c)
		if CompatibleLeaf55(leaf(c, &key.PublicKey), at) {
			t.Errorf("accepted %s", name)
		}
	}
}
