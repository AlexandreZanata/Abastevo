// Package rehearsaltest generates ephemeral synthetic credentials for tests.
package rehearsaltest

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"math/big"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/rehearsal"
)

// Material makes one anchor, one company leaf and one empty revocation list.
// Nothing is written and no key survives the test.
func Material(t testing.TB, issuer, organization string, now time.Time) rehearsal.Material {
	t.Helper()
	anchorKey, leafKey := key(t), key(t)
	anchor := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Synthetic anchor", Organization: []string{organization}},
		NotBefore: now.AddDate(-1, 0, 0), NotAfter: now.AddDate(1, 0, 0), BasicConstraintsValid: true, IsCA: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign}
	rootDER := must(x509.CreateCertificate(rand.Reader, anchor, anchor, &anchorKey.PublicKey, anchorKey))(t)
	root := must(x509.ParseCertificate(rootDER))(t)
	type otherName struct {
		Type  asn1.ObjectIdentifier
		Value []byte `asn1:"explicit,tag:0"`
	}
	san := must(asn1.Marshal(struct {
		Other otherName `asn1:"tag:0"`
	}{otherName{asn1.ObjectIdentifier{2, 16, 76, 1, 3, 3}, []byte(issuer)}}))(t)
	leaf := &x509.Certificate{SerialNumber: big.NewInt(77), Subject: pkix.Name{CommonName: "Synthetic holder"},
		NotBefore: now.AddDate(0, -6, 0), NotAfter: now.AddDate(0, 6, 0), BasicConstraintsValid: true,
		KeyUsage:        x509.KeyUsageDigitalSignature | x509.KeyUsageContentCommitment,
		ExtraExtensions: []pkix.Extension{{Id: asn1.ObjectIdentifier{2, 5, 29, 17}, Value: san}}}
	list := &x509.RevocationList{Number: big.NewInt(1), ThisUpdate: now.Add(-time.Hour), NextUpdate: now.AddDate(0, 0, 7)}
	return rehearsal.Material{Issuer: issuer, Anchor: rootDER,
		Leaf:       must(x509.CreateCertificate(rand.Reader, leaf, root, &leafKey.PublicKey, anchorKey))(t),
		Key:        must(x509.MarshalPKCS8PrivateKey(leafKey))(t),
		Revocation: must(x509.CreateRevocationList(rand.Reader, list, root, anchorKey))(t)}
}

func key(t testing.TB) *rsa.PrivateKey {
	t.Helper()
	return must(rsa.GenerateKey(rand.Reader, 2048))(t)
}

func must[T any](v T, err error) func(testing.TB) T {
	return func(t testing.TB) T {
		t.Helper()
		if err != nil {
			t.Fatal("generate synthetic credential")
		}
		return v
	}
}
