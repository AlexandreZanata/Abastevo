package verify

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"testing"
	"time"
)

// P31-T01 independent declaration verification: exact content binding,
// chain building against injected roots, validity windows and explicit
// revocation knowledge. Unknown revocation stays indeterminate (never
// guessed); test roots never approve in production mode. Real
// ICP-Brasil/gov.br trust proof needs the provisioned environment —
// synthetic PKI proves logic only.

func TestValidChainBindsDeclaration(t *testing.T) {
	pki := testPKI(t)
	doc := append([]byte("SIGNED-DECLARATION:"+declarationText+"\n"), pki.leafPEM...)
	result := Verify(Input{
		Doc: doc, Declaration: declarationText, ExpectedDigest: digestOf(declarationText),
		CertPEMs: [][]byte{pki.leafPEM, pki.caPEM}, Roots: pki.roots,
		At: pki.validAt, Revocation: knownGood{},
	})
	if result.Outcome != OutcomeValid {
		t.Fatalf("result = %+v", result)
	}
	if result.Signer == "" {
		t.Fatal("valid result must name the signer")
	}
}

func TestTamperedDeclarationFails(t *testing.T) {
	pki := testPKI(t)
	doc := append([]byte("SIGNED-DECLARATION:tampered\n"), pki.leafPEM...)
	result := Verify(Input{
		Doc: doc, Declaration: declarationText, ExpectedDigest: digestOf(declarationText),
		CertPEMs: [][]byte{pki.leafPEM, pki.caPEM}, Roots: pki.roots,
		At: pki.validAt, Revocation: knownGood{},
	})
	if result.Outcome != OutcomeInvalid {
		t.Fatalf("result = %+v", result)
	}
}

func TestExpiredChainFails(t *testing.T) {
	pki := testPKI(t)
	doc := append([]byte("SIGNED-DECLARATION:"+declarationText+"\n"), pki.leafPEM...)
	result := Verify(Input{
		Doc: doc, Declaration: declarationText, ExpectedDigest: digestOf(declarationText),
		CertPEMs: [][]byte{pki.leafPEM, pki.caPEM}, Roots: pki.roots,
		At: pki.validAt.AddDate(10, 0, 0), Revocation: knownGood{},
	})
	if result.Outcome != OutcomeInvalid {
		t.Fatalf("result = %+v", result)
	}
}

func TestRevokedChainFails(t *testing.T) {
	pki := testPKI(t)
	doc := append([]byte("SIGNED-DECLARATION:"+declarationText+"\n"), pki.leafPEM...)
	result := Verify(Input{
		Doc: doc, Declaration: declarationText, ExpectedDigest: digestOf(declarationText),
		CertPEMs: [][]byte{pki.leafPEM, pki.caPEM}, Roots: pki.roots,
		At: pki.validAt, Revocation: revokedSerial(pki.leafSerial),
	})
	if result.Outcome != OutcomeInvalid {
		t.Fatalf("result = %+v", result)
	}
}

func TestUnknownRevocationIsIndeterminate(t *testing.T) {
	pki := testPKI(t)
	doc := append([]byte("SIGNED-DECLARATION:"+declarationText+"\n"), pki.leafPEM...)
	result := Verify(Input{
		Doc: doc, Declaration: declarationText, ExpectedDigest: digestOf(declarationText),
		CertPEMs: [][]byte{pki.leafPEM, pki.caPEM}, Roots: pki.roots,
		At: pki.validAt, Revocation: unknownRevocation{},
	})
	if result.Outcome != OutcomeIndeterminate {
		t.Fatalf("result = %+v", result)
	}
}

func TestForgedChainFails(t *testing.T) {
	pki := testPKI(t)
	attacker := testPKI(t)
	doc := append([]byte("SIGNED-DECLARATION:"+declarationText+"\n"), attacker.leafPEM...)
	result := Verify(Input{
		Doc: doc, Declaration: declarationText, ExpectedDigest: digestOf(declarationText),
		CertPEMs: [][]byte{attacker.leafPEM, attacker.caPEM}, Roots: pki.roots,
		At: pki.validAt, Revocation: knownGood{},
	})
	if result.Outcome != OutcomeInvalid {
		t.Fatalf("result = %+v", result)
	}
}

func TestTestRootsNeverApproveInProduction(t *testing.T) {
	pki := testPKI(t)
	doc := append([]byte("SIGNED-DECLARATION:"+declarationText+"\n"), pki.leafPEM...)
	result := Verify(Input{
		Doc: doc, Declaration: declarationText, ExpectedDigest: digestOf(declarationText),
		CertPEMs: [][]byte{pki.leafPEM, pki.caPEM}, Roots: systemRoots(t),
		At: pki.validAt, Revocation: knownGood{}, Production: true,
	})
	if result.Outcome != OutcomeInvalid {
		t.Fatalf("result = %+v (test chain must not validate against system roots)", result)
	}
}

func TestMissingMaterialIsIndeterminate(t *testing.T) {
	result := Verify(Input{Doc: []byte("x"), Declaration: "y", ExpectedDigest: digestOf("y")})
	if result.Outcome != OutcomeIndeterminate {
		t.Fatalf("result = %+v", result)
	}
}

type knownGood struct{}

func (knownGood) Revoked(_ string) (revoked, known bool) { return false, true }

type unknownRevocation struct{}

func (unknownRevocation) Revoked(_ string) (revoked, known bool) { return false, false }

type revokedSerial string

func (s revokedSerial) Revoked(serial string) (revoked, known bool) {
	return serial == string(s), true
}

var _ = x509.ErrUnsupportedAlgorithm

// serials answers for each serial number: true when it is revoked. Others are unknown.
type serials map[string]bool

func (s serials) Revoked(serial string) (bool, bool) {
	revoked, known := s[serial]
	return revoked, known
}

// certificate signs one certificate; without a parent it signs itself.
func certificate(t *testing.T, serial int64, parent *x509.Certificate, parentKey *ecdsa.PrivateKey, edit func(*x509.Certificate)) (*x509.Certificate, *ecdsa.PrivateKey, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC)
	template := &x509.Certificate{SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: "synthetic " + big.NewInt(serial).String()},
		NotBefore: at.Add(-time.Hour), NotAfter: at.AddDate(0, 6, 0), KeyUsage: x509.KeyUsageDigitalSignature, BasicConstraintsValid: true}
	edit(template)
	if parent == nil {
		parent, parentKey = template, key
	}
	der, err := x509.CreateCertificate(rand.Reader, template, parent, &key.PublicKey, parentKey)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return parsed, key, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func authority(c *x509.Certificate) { c.IsCA, c.KeyUsage = true, x509.KeyUsageCertSign }

func usage(uses ...x509.ExtKeyUsage) func(*x509.Certificate) {
	return func(c *x509.Certificate) { c.ExtKeyUsage = uses }
}

func verifyCertificates(roots *x509.CertPool, revocation RevocationSource, certs ...[]byte) Result {
	return Verify(Input{Doc: []byte(declarationText), Declaration: declarationText, ExpectedDigest: digestOf(declarationText),
		CertPEMs: certs, Roots: roots, At: time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC), Revocation: revocation})
}

// A person signs with a certificate for signing in or for messages, or with one
// that has no limited purpose. The certificate of a server or a program is not
// the signature of a person.
func TestOnlyACertificateOfAPersonSigns(t *testing.T) {
	root, rootKey, _ := certificate(t, 1, nil, nil, authority)
	roots := x509.NewCertPool()
	roots.AddCert(root)
	for name, check := range map[string]struct {
		uses []x509.ExtKeyUsage
		want Outcome
	}{
		"no limited purpose": {nil, OutcomeValid},
		"sign-in":            {[]x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}, OutcomeValid},
		"messages":           {[]x509.ExtKeyUsage{x509.ExtKeyUsageEmailProtection}, OutcomeValid},
		"server":             {[]x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, OutcomeInvalid},
		"program":            {[]x509.ExtKeyUsage{x509.ExtKeyUsageCodeSigning}, OutcomeInvalid},
		"time stamp":         {[]x509.ExtKeyUsage{x509.ExtKeyUsageTimeStamping}, OutcomeInvalid},
	} {
		_, _, leaf := certificate(t, 2, root, rootKey, usage(check.uses...))
		if got := verifyCertificates(roots, knownGood{}, leaf); got.Outcome != check.want {
			t.Errorf("%s: %+v, want %s", name, got, check.want)
		}
	}
}

func TestEveryIssuingCertificateIsCheckedForRevocation(t *testing.T) {
	root, rootKey, _ := certificate(t, 1, nil, nil, authority)
	issuer, issuerKey, issuerPEM := certificate(t, 2, root, rootKey, authority)
	_, _, leaf := certificate(t, 3, issuer, issuerKey, usage(x509.ExtKeyUsageEmailProtection))
	roots := x509.NewCertPool()
	roots.AddCert(root)
	for name, check := range map[string]struct {
		known serials
		want  Outcome
	}{
		"all good":       {serials{"2": false, "3": false}, OutcomeValid},
		"issuer revoked": {serials{"2": true, "3": false}, OutcomeInvalid},
		"issuer unknown": {serials{"3": false}, OutcomeIndeterminate},
		"signer revoked": {serials{"2": false, "3": true}, OutcomeInvalid},
		"signer unknown": {serials{"2": false}, OutcomeIndeterminate},
		// What is known to be revoked decides, whatever else is unknown.
		"signer revoked, issuer unknown": {serials{"3": true}, OutcomeInvalid},
	} {
		if got := verifyCertificates(roots, check.known, leaf, issuerPEM); got.Outcome != check.want {
			t.Errorf("%s: %+v, want %s", name, got, check.want)
		}
	}
}
