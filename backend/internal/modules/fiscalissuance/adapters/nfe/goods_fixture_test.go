package nfe

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/base64"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
)

// Never use this legacy MOC compatibility profile for application trust.
// Only the two hardcoded examples are signed. There is no key or XML input.
const sampleName = "Abastevo Fiscal synthetic goods"

func sampleSAN() pkix.Extension {
	// GeneralNames: otherName 2.16.76.1.3.3 with a synthetic OCTET STRING.
	return pkix.Extension{Id: asn1.ObjectIdentifier{2, 5, 29, 17},
		Value: append([]byte{0x30, 27, 0xa0, 25, 6, 5, 0x60, 0x4c, 1, 3, 3, 0xa0, 16, 4, 14}, []byte("ZZTEST00000101")...)}
}

func signedSample(t *testing.T, model string) ([]byte, []byte) {
	t.Helper()
	s := syntheticGoods(model)
	return signSynthetic(t, s, func(der []byte) (string, string, string, [sha1.Size]byte, error) { return sampleParts(s, der) })
}

func signSynthetic(t *testing.T, s goods.Snapshot, parts func([]byte) (string, string, string, [sha1.Size]byte, error)) ([]byte, []byte) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal("synthetic key unavailable")
	}
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: sampleName},
		NotBefore: s.IssuedAt.Add(-time.Hour), NotAfter: s.IssuedAt.Add(time.Hour),
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageContentCommitment,
		ExtraExtensions: []pkix.Extension{sampleSAN()},
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal("synthetic leaf unavailable")
	}
	before, after, _, sum, err := parts(der)
	if err != nil {
		t.Fatal("unexpected goods shape")
	}
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA1, sum[:])
	if err != nil {
		t.Fatal("test signature unavailable")
	}
	return der, []byte(before + base64.StdEncoding.EncodeToString(sig) + after)
}

// For this closed serializer the only attribute order change is Id before
// versao. Inherit the default namespace on each apex. Text is printable
// Latin-1. C14N unescapes both kinds of quotes in text, preserving &amp;,
// &lt; and &gt;. Never apply these substitutions to arbitrary XML.
func sampleParts(s goods.Snapshot, der []byte) (string, string, string, [sha1.Size]byte, error) {
	prepare := PrepareGoods
	if s.Model == "65" {
		prepare = PrepareGoodsWithQR
	}
	unsigned, err := prepare(s)
	if err != nil {
		return "", "", "", [sha1.Size]byte{}, err
	}
	return unsignedParts(s, s.AccessKey(), unsigned, der)
}

func unsignedParts(s goods.Snapshot, key string, unsigned, der []byte) (string, string, string, [sha1.Size]byte, error) {
	const ds = "http://www.w3.org/2000/09/xmldsig#"
	const canon = "http://www.w3.org/TR/2001/REC-xml-c14n-20010315"
	id := "NFe" + key
	supplement := ""
	if s.Model == "65" {
		// Reconstruct the unsigned sibling independently of the serializer.
		// XMLDSig authenticates infNFe alone, never the QR or lookup URL.
		supplement = "<infNFeSupl><qrCode>https://example.invalid/qr?p=" + key +
			"|3|2</qrCode><urlChave>https://example.invalid/consulta</urlChave></infNFeSupl>"
	}
	header := `<NFe xmlns="` + nfeNS + `"><infNFe versao="4.00" Id="` + id + `">`
	body, ok := strings.CutSuffix(string(unsigned), "</NFe>")
	rest, match := strings.CutPrefix(body, header)
	content, sibling, closed := strings.Cut(rest, "</infNFe>")
	if !ok || !match || !closed || sibling != supplement || s.IssuerCNPJ != "ZZTEST00000101" {
		return "", "", "", [sha1.Size]byte{}, ErrInvalid
	}
	target := `<infNFe xmlns="` + nfeNS + `" Id="` + id + `" versao="4.00">` +
		strings.NewReplacer("&#34;", "\"", "&#39;", "'").Replace(content) + "</infNFe>"
	digest := sha1.Sum([]byte(target))
	ref := base64.StdEncoding.EncodeToString(digest[:])
	info := `<CanonicalizationMethod Algorithm="` + canon + `"></CanonicalizationMethod><SignatureMethod Algorithm="` + ds + `rsa-sha1"></SignatureMethod>` +
		`<Reference URI="#` + id + `"><Transforms><Transform Algorithm="` + ds + `enveloped-signature"></Transform><Transform Algorithm="` + canon + `"></Transform></Transforms>` +
		`<DigestMethod Algorithm="` + ds + `sha1"></DigestMethod><DigestValue>` + ref + "</DigestValue></Reference></SignedInfo>"
	before := body + `<Signature xmlns="` + ds + `"><SignedInfo>` + info + "<SignatureValue>"
	after := "</SignatureValue><KeyInfo><X509Data><X509Certificate>" + base64.StdEncoding.EncodeToString(der) + "</X509Certificate></X509Data></KeyInfo></Signature></NFe>"
	return before, after, ref, sha1.Sum([]byte(`<SignedInfo xmlns="` + ds + `">` + info)), nil
}

// Require the exact synthetic issuing profile and the separately pinned
// public leaf, never an identity, algorithm or trust root from KeyInfo.
func checkSample(s goods.Snapshot, der, doc []byte, at time.Time) (string, error) {
	if len(der) == 0 || len(der) > 4096 || len(doc) > 16384 || at.Before(s.IssuedAt) {
		return "", ErrInvalid
	}
	c, err := x509.ParseCertificate(der)
	if err != nil || c.Version != 3 || c.Subject.CommonName != sampleName || !c.BasicConstraintsValid || c.IsCA ||
		c.KeyUsage != x509.KeyUsageDigitalSignature|x509.KeyUsageContentCommitment ||
		c.NotBefore.After(s.IssuedAt) || at.After(c.NotAfter) || len(c.UnhandledCriticalExtensions) > 0 ||
		c.CheckSignature(x509.SHA256WithRSA, c.RawTBSCertificate, c.Signature) != nil {
		return "", ErrInvalid
	}
	pub, ok := c.PublicKey.(*rsa.PublicKey)
	if !ok || pub.E != 65537 || pub.N.BitLen() != 2048 {
		return "", ErrInvalid
	}
	found := false
	san := sampleSAN()
	for _, ext := range c.Extensions {
		if ext.Id.Equal(san.Id) {
			found = !ext.Critical && bytes.Equal(ext.Value, san.Value)
		}
	}
	before, after, digest, sum, err := sampleParts(s, der)
	if !found || err != nil || len(doc) != len(before)+base64.StdEncoding.EncodedLen(pub.Size())+len(after) ||
		!bytes.HasPrefix(doc, []byte(before)) || !bytes.HasSuffix(doc, []byte(after)) {
		return "", ErrInvalid
	}
	sig, err := base64.StdEncoding.Strict().DecodeString(string(doc[len(before) : len(doc)-len(after)]))
	if err != nil || len(sig) != pub.Size() || rsa.VerifyPKCS1v15(pub, crypto.SHA1, sum[:], sig) != nil {
		return "", ErrInvalid
	}
	return digest, nil
}
