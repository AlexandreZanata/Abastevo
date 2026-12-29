package nfe

import (
	"bytes"
	"crypto"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
)

const (
	maxSigned55 = 16 << 10
	maxLeaf55   = 4096
)

func pinnedLeaf55(signed []byte, pin [32]byte) ([]byte, error) {
	const start = "<X509Certificate>"
	if len(signed) > maxSigned55 || bytes.Count(signed, []byte(start)) != 1 {
		return nil, ErrInvalid
	}
	_, tail, _ := bytes.Cut(signed, []byte(start))
	encoded, _, ok := bytes.Cut(tail, []byte("</X509Certificate>"))
	if !ok || len(encoded) == 0 || len(encoded) > base64.StdEncoding.EncodedLen(maxLeaf55) {
		return nil, ErrInvalid
	}
	leaf, err := base64.StdEncoding.Strict().DecodeString(string(encoded))
	if err != nil || sha256.Sum256(leaf) != pin {
		return nil, ErrInvalid
	}
	return leaf, nil
}

// CompatibleLeaf55 screens the public credential before numbering.
// It establishes only compatibility with the bounded test profile.
func CompatibleLeaf55(leafDER []byte, issuedAt time.Time) bool {
	return compactKey55(leafDER, issuedAt) != nil
}

func compactKey55(leafDER []byte, issuedAt time.Time) *rsa.PublicKey {
	if len(leafDER) == 0 || len(leafDER) > maxLeaf55 || issuedAt.IsZero() {
		return nil
	}
	cert, err := x509.ParseCertificate(leafDER)
	if err != nil || cert.Version != 3 || cert.IsCA || len(cert.UnhandledCriticalExtensions) != 0 ||
		cert.KeyUsage&x509.KeyUsageDigitalSignature == 0 || issuedAt.Before(cert.NotBefore) || issuedAt.After(cert.NotAfter) {
		return nil
	}
	pub, ok := cert.PublicKey.(*rsa.PublicKey)
	if !ok || pub.E != 65537 || pub.N.BitLen() != 2048 {
		return nil
	}
	return pub
}

// VerifyCompact55 checks only the pinned compact model 55 serializer
// (B-BR-FIS-041). SHA-1 is restricted to this legacy MOC XMLDSig profile.
// The caller must establish the pin independently. Certificate trust,
// revocation, issuer mandate, current rules and schema remain policy checks.
func VerifyCompact55(s goods.Snapshot, signed, leafDER []byte) (string, error) {
	if s.Model != "55" || len(signed) == 0 || len(signed) > maxSigned55 {
		return "", ErrInvalid
	}
	pub := compactKey55(leafDER, s.IssuedAt)
	if pub == nil {
		return "", ErrInvalid
	}
	body, info, ref, err := compactInfo55(s)
	if err != nil {
		return "", ErrInvalid
	}
	prefix := body + `<Signature xmlns="` + signatureNS55 + `"><SignedInfo>` + info + "<SignatureValue>"
	suffix := "</SignatureValue><KeyInfo><X509Data><X509Certificate>" + base64.StdEncoding.EncodeToString(leafDER) + "</X509Certificate></X509Data></KeyInfo></Signature></NFe>"
	raw, first := bytes.CutPrefix(signed, []byte(prefix))
	raw, last := bytes.CutSuffix(raw, []byte(suffix))
	if !first || !last || len(raw) != base64.StdEncoding.EncodedLen(pub.Size()) {
		return "", ErrInvalid
	}
	sig, err := base64.StdEncoding.Strict().DecodeString(string(raw))
	if err != nil || len(sig) != pub.Size() || base64.StdEncoding.EncodeToString(sig) != string(raw) {
		return "", ErrInvalid
	}
	hash := sha1.Sum([]byte(`<SignedInfo xmlns="` + signatureNS55 + `">` + info))
	if rsa.VerifyPKCS1v15(pub, crypto.SHA1, hash[:], sig) != nil {
		return "", ErrInvalid
	}
	return ref, nil
}

const signatureNS55 = "http://www.w3.org/2000/09/xmldsig#"

// Reconstruct from the reviewed sale alone. PrepareGoods fixes every
// element and attribute and restricts user data to printable text nodes.
// Inclusive C14N inherits the default namespace, sorts Id before versao,
// and leaves quotes in text literal. Never normalize the supplied XML.
func compactInfo55(s goods.Snapshot) (body, info, ref string, err error) {
	const canon = "http://www.w3.org/TR/2001/REC-xml-c14n-20010315"
	unsigned, e := PrepareGoods(s)
	if e != nil {
		return "", "", "", ErrInvalid
	}
	id := "NFe" + s.AccessKey()
	header := `<NFe xmlns="` + nfeNS + `"><infNFe versao="4.00" Id="` + id + `">`
	body, ok := strings.CutSuffix(string(unsigned), "</NFe>")
	rest, match := strings.CutPrefix(body, header)
	if !ok || !match {
		return "", "", "", ErrInvalid
	}
	target := `<infNFe xmlns="` + nfeNS + `" Id="` + id + `" versao="4.00">` + strings.NewReplacer("&#34;", "\"", "&#39;", "'").Replace(rest)
	digest := sha1.Sum([]byte(target))
	ref = base64.StdEncoding.EncodeToString(digest[:])
	info = `<CanonicalizationMethod Algorithm="` + canon + `"></CanonicalizationMethod><SignatureMethod Algorithm="` + signatureNS55 + `rsa-sha1"></SignatureMethod>` +
		`<Reference URI="#` + id + `"><Transforms><Transform Algorithm="` + signatureNS55 + `enveloped-signature"></Transform><Transform Algorithm="` + canon + `"></Transform></Transforms>` +
		`<DigestMethod Algorithm="` + signatureNS55 + `sha1"></DigestMethod><DigestValue>` + ref + "</DigestValue></Reference></SignedInfo>"
	return body, info, ref, nil
}
