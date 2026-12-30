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
	if s.Model != "55" {
		return "", ErrInvalid
	}
	return verifyCompact(s, signed, leafDER)
}

// VerifyCompact65 applies the same profile to the online NFC-e rehearsal
// (B-BR-FIS-212). The signature covers infNFe alone. The supplement is
// compared byte for byte with the one rebuilt from the sale, so a changed QR
// text or address is refused although the signature is still valid.
func VerifyCompact65(s goods.Snapshot, signed, leafDER []byte) (string, error) {
	if s.Model != "65" {
		return "", ErrInvalid
	}
	return verifyCompact(s, signed, leafDER)
}

func verifyCompact(s goods.Snapshot, signed, leafDER []byte) (string, error) {
	body, target, err := compactTarget(s)
	if err != nil {
		return "", ErrInvalid
	}
	return verifyEnveloped(body, "</NFe>", "NFe"+s.AccessKey(), target, signed, leafDER, s.IssuedAt)
}

// verifyEnveloped requires the exact document: body, one signature over the
// canonical target and the closing tag. Nothing is read from the input except
// the signature value.
func verifyEnveloped(body, closing, id, target string, signed, leafDER []byte, at time.Time) (string, error) {
	pub := compactKey55(leafDER, at)
	if pub == nil || len(signed) == 0 || len(signed) > maxSigned55 {
		return "", ErrInvalid
	}
	info, ref := compactInfo(id, target)
	prefix := body + `<Signature xmlns="` + signatureNS55 + `"><SignedInfo>` + info + "<SignatureValue>"
	suffix := "</SignatureValue><KeyInfo><X509Data><X509Certificate>" + base64.StdEncoding.EncodeToString(leafDER) + "</X509Certificate></X509Data></KeyInfo></Signature>" + closing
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

// Reconstruct from the reviewed sale alone. The serializer fixes every
// element and attribute and restricts user data to printable text nodes.
// Inclusive C14N inherits the default namespace, sorts Id before versao,
// and leaves quotes in text literal. Never normalize the supplied XML.
func compactTarget(s goods.Snapshot) (body, target string, err error) {
	prepare := PrepareGoods
	if s.Model == "65" {
		prepare = PrepareGoodsWithQR
	}
	unsigned, e := prepare(s)
	if e != nil {
		return "", "", ErrInvalid
	}
	id := "NFe" + s.AccessKey()
	body, ok := strings.CutSuffix(string(unsigned), "</NFe>")
	rest, match := strings.CutPrefix(body, `<NFe xmlns="`+nfeNS+`"><infNFe versao="4.00" Id="`+id+`">`)
	content, _, closed := strings.Cut(rest, "</infNFe>") // The rest is the unsigned supplement of 65.
	if !ok || !match || !closed {
		return "", "", ErrInvalid
	}
	return body, `<infNFe xmlns="` + nfeNS + `" Id="` + id + `" versao="4.00">` + canonicalQuotes(content) + "</infNFe>", nil
}

func canonicalQuotes(text string) string {
	return strings.NewReplacer("&#34;", "\"", "&#39;", "'").Replace(text)
}

// compactInfo returns the only accepted SignedInfo content over one target.
func compactInfo(id, target string) (info, ref string) {
	const canon = "http://www.w3.org/TR/2001/REC-xml-c14n-20010315"
	digest := sha1.Sum([]byte(target))
	ref = base64.StdEncoding.EncodeToString(digest[:])
	info = `<CanonicalizationMethod Algorithm="` + canon + `"></CanonicalizationMethod><SignatureMethod Algorithm="` + signatureNS55 + `rsa-sha1"></SignatureMethod>` +
		`<Reference URI="#` + id + `"><Transforms><Transform Algorithm="` + signatureNS55 + `enveloped-signature"></Transform><Transform Algorithm="` + canon + `"></Transform></Transforms>` +
		`<DigestMethod Algorithm="` + signatureNS55 + `sha1"></DigestMethod><DigestValue>` + ref + "</DigestValue></Reference></SignedInfo>"
	return info, ref
}
