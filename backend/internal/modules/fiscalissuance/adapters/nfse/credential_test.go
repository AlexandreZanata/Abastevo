package nfse

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"math/big"
	"testing"
	"time"
)

const leafIssuer = "ZZTEST00000101"

// signingDER is a synthetic self-signed fixture. It never becomes a trust root.
func signingDER(t *testing.T, key *rsa.PrivateKey, issuer string, at time.Time) []byte {
	t.Helper()
	return leafDER(t, key, &key.PublicKey, leafTemplate(issuer, at))
}

func leafTemplate(issuer string, at time.Time) x509.Certificate {
	return x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Abastevo Fiscal synthetic DPS"},
		NotBefore:             at.Add(-time.Hour),
		NotAfter:              at.Add(time.Hour),
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageContentCommitment,
		ExtraExtensions: []pkix.Extension{{
			Id:    asn1.ObjectIdentifier{2, 5, 29, 17},
			Value: leafTLV(0x30, leafName(issuer)),
		}},
	}
}

func leafDER(t *testing.T, key *rsa.PrivateKey, public any, template x509.Certificate) []byte {
	t.Helper()
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, public, key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

func leafName(issuer string) []byte {
	oid := []byte{6, 5, 0x60, 0x4c, 1, 3, 3}
	return leafTLV(0xa0, oid, leafTLV(0xa0, leafTLV(4, []byte(issuer))))
}

// Only short test fields are encoded here, including intentionally malformed ones.
func leafTLV(tag byte, parts ...[]byte) []byte {
	body := bytes.Join(parts, nil)
	if len(body) >= 128 {
		panic("expected short DER test field")
	}
	return append([]byte{tag, byte(len(body))}, body...)
}

func TestSigningLeaf(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)
	der := signingDER(t, key, leafIssuer, at)
	before, after := at.Add(-time.Hour), at.Add(time.Hour)
	for _, tc := range []struct {
		name          string
		der           []byte
		issuedAt, now time.Time
		ok            bool
	}{
		{"valid", der, at, at, true},
		{"inclusive", der, before, after, true},
		{"future", der, at.Add(time.Nanosecond), at, false},
		{"too early at issue", der, before.Add(-time.Nanosecond), at, false},
		{"expired at signing", der, at, after.Add(time.Nanosecond), false},
		{"missing issue time", der, time.Time{}, at, false},
		{"missing clock", der, at, time.Time{}, false},
		{"missing DER", nil, at, at, false},
		{"truncated", der[:len(der)-1], at, at, false},
		{"wrong version", bytes.Replace(der, []byte{0xa0, 3, 2, 1, 2}, []byte{0xa0, 3, 2, 1, 1}, 1), at, at, false},
		{"two certificates", bytes.Repeat(der, 2), at, at, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pub, err := signingLeaf(tc.der, leafIssuer, tc.issuedAt, tc.now)
			if tc.ok {
				if err != nil || pub == nil || !key.PublicKey.Equal(pub) {
					t.Fatal("valid leaf did not return the exact public key")
				}
			} else if pub != nil || err != ErrInvalid {
				t.Fatal("invalid leaf did not fail closed")
			}
		})
	}
	reject := func(t *testing.T, d []byte, issuer string) {
		t.Helper()
		if pub, err := signingLeaf(d, issuer, at, at); pub != nil || err != ErrInvalid {
			t.Fatal("invalid credential did not fail closed")
		}
	}
	t.Run("direct owner only", func(t *testing.T) {
		reject(t, der, "ZZTEST00000020")
		for _, issuer := range []string{"", "00000000000000", "ZZTEST00000102", "zztest00000101", "ZZ.TEST.000/001-01"} {
			reject(t, signingDER(t, key, issuer, at), issuer)
		}
	})
	for name, change := range map[string]func(*x509.Certificate){
		"CA":                   func(c *x509.Certificate) { c.IsCA = true },
		"cert signing":         func(c *x509.Certificate) { c.KeyUsage |= x509.KeyUsageCertSign },
		"no commitment":        func(c *x509.Certificate) { c.KeyUsage = x509.KeyUsageDigitalSignature },
		"no digital signature": func(c *x509.Certificate) { c.KeyUsage = x509.KeyUsageContentCommitment },
		"no usage":             func(c *x509.Certificate) { c.KeyUsage = 0 },
		"unhandled critical": func(c *x509.Certificate) {
			c.ExtraExtensions = append(c.ExtraExtensions, pkix.Extension{Id: asn1.ObjectIdentifier{1, 2, 3, 4}, Critical: true, Value: asn1.NullBytes})
		},
		"critical mixed SAN": func(c *x509.Certificate) {
			c.ExtraExtensions[0].Critical = true
			c.ExtraExtensions[0].Value = leafTLV(0x30, leafName(leafIssuer), leafTLV(0x82, []byte("example.invalid")))
		},
		"duplicate SAN": func(c *x509.Certificate) {
			c.ExtraExtensions = append(c.ExtraExtensions, c.ExtraExtensions[0])
		},
		"common name alone": func(c *x509.Certificate) {
			c.ExtraExtensions = nil
			c.Subject.CommonName = leafIssuer
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := leafTemplate(leafIssuer, at)
			change(&c)
			reject(t, leafDER(t, key, &key.PublicKey, c), leafIssuer)
		})
	}
	t.Run("DER size bound", func(t *testing.T) {
		c := leafTemplate(leafIssuer, at)
		c.ExtraExtensions = append(c.ExtraExtensions, pkix.Extension{Id: asn1.ObjectIdentifier{1, 2, 3, 4}, Value: make([]byte, 16<<10)})
		size := len(leafDER(t, key, &key.PublicKey, c))
		padding := 2*(16<<10) - size
		c.ExtraExtensions[1].Value = make([]byte, padding)
		bounded := leafDER(t, key, &key.PublicKey, c)
		if pub, err := signingLeaf(bounded, leafIssuer, at, at); len(bounded) != 16<<10 || err != nil || pub == nil || !key.PublicKey.Equal(pub) {
			t.Fatal("valid leaf at DER limit rejected")
		}
		c.ExtraExtensions[1].Value = make([]byte, padding+1)
		reject(t, leafDER(t, key, &key.PublicKey, c), leafIssuer)
	})
	t.Run("keys", func(t *testing.T) {
		other, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		for _, pub := range []any{
			&other.PublicKey,
			&rsa.PublicKey{N: key.N, E: 3},
			&rsa.PublicKey{N: new(big.Int).SetBit(key.N, 0, 0), E: 65537},
			&rsa.PublicKey{N: new(big.Int).SetBit(big.NewInt(1), 2046, 1), E: 65537},
			&rsa.PublicKey{N: new(big.Int).SetBit(big.NewInt(1), 4096, 1), E: 65537},
		} {
			reject(t, leafDER(t, key, pub, leafTemplate(leafIssuer, at)), leafIssuer)
		}
	})
}

func TestSigningLeafOtherName(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 4096)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)
	name := leafName(leafIssuer)
	oid, value := name[2:9], name[11:]
	other := leafTLV(0xa0, []byte{6, 5, 0x60, 0x4c, 1, 3, 2}, leafTLV(0xa0, leafTLV(4, []byte("SYNTHETIC"))))
	names := func(parts ...[]byte) []byte { return leafTLV(0x30, parts...) }
	typed := func(tag byte) []byte { return leafTLV(0xa0, oid, leafTLV(0xa0, leafTLV(tag, []byte(leafIssuer)))) }
	for _, tc := range []struct {
		name string
		san  []byte
		ok   bool
	}{
		{"printable", names(typed(0x13)), true},
		{"other identities", names(other, name, leafTLV(0x82, []byte("example.invalid"))), true},
		{"missing", names(other), false},
		{"duplicate", names(name, name), false},
		{"duplicate different type", names(name, typed(0x13)), false},
		{"conflict", names(leafName("ZZTEST00000020"), name), false},
		{"malformed duplicate", names(name, leafTLV(0xa0, oid)), false},
		{"wrong class", names(name, leafTLV(0x20, name[2:])), false},
		{"invalid oid", names(name, leafTLV(0xa0, asn1.NullBytes, name[9:])), false},
		{"wrong oid with same value", names(leafTLV(0xa0, other[2:9], name[9:])), false},
		{"primitive otherName", names(leafTLV(0x80, name[2:])), false},
		{"nested SEQUENCE", names(leafTLV(0xa0, leafTLV(0x30, name[2:]))), false},
		{"missing explicit", names(leafTLV(0xa0, oid, value)), false},
		{"wrong explicit", names(leafTLV(0xa0, oid, leafTLV(0xa1, value))), false},
		{"primitive explicit", names(leafTLV(0xa0, oid, leafTLV(0x80, value))), false},
		{"unsupported UTF8", names(typed(12)), false},
		{"constructed value", names(typed(0x24)), false},
		{"context-specific value", names(typed(0x84)), false},
		{"trailing value", names(leafTLV(0xa0, oid, leafTLV(0xa0, value, asn1.NullBytes))), false},
		{"trailing otherName", names(leafTLV(0xa0, name[2:], asn1.NullBytes)), false},
		{"trailing SAN", append(names(name), asn1.NullBytes...), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := leafTemplate(leafIssuer, at)
			c.ExtraExtensions[0].Value = tc.san
			pub, err := signingLeaf(leafDER(t, key, &key.PublicKey, c), leafIssuer, at, at)
			if tc.ok {
				if err != nil || pub == nil || !key.PublicKey.Equal(pub) {
					t.Fatal("valid SAN rejected")
				}
			} else if pub != nil || err != ErrInvalid {
				t.Fatal("invalid SAN did not fail closed")
			}
		})
	}
}
