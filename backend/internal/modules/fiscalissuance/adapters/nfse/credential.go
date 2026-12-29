package nfse

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/asn1"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

// signingLeaf checks only the local direct-provider signing profile. The
// approval port must independently verify trust, chain, revocation and mandate.
func signingLeaf(der []byte, issuer string, issuedAt, now time.Time) (*rsa.PublicKey, error) {
	if len(der) == 0 || len(der) > 16<<10 || len(issuer) != 14 || issuer == "00000000000000" ||
		issuedAt.IsZero() || now.IsZero() || issuedAt.After(now) {
		return nil, ErrInvalid
	}
	if id, err := kernel.ParseCNPJ(issuer); err != nil || id.Normalized() != issuer {
		return nil, ErrInvalid
	}
	const required = x509.KeyUsageDigitalSignature | x509.KeyUsageContentCommitment
	leaf, err := x509.ParseCertificate(der)
	if err != nil || leaf.Version != 3 || leaf.IsCA || len(leaf.UnhandledCriticalExtensions) != 0 ||
		leaf.KeyUsage&required != required || leaf.KeyUsage&x509.KeyUsageCertSign != 0 ||
		issuedAt.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
		return nil, ErrInvalid
	}
	key, ok := leaf.PublicKey.(*rsa.PublicKey)
	if !ok || key.E != 65537 || key.N.BitLen() < 2048 || key.N.BitLen() > 4096 || key.N.Bit(0) == 0 {
		return nil, ErrInvalid
	}
	// ParseCertificate rejects duplicate extensions, but does not expose otherName.
	for _, ext := range leaf.Extensions {
		if ext.Id.Equal(asn1.ObjectIdentifier{2, 5, 29, 17}) && !ext.Critical && signingCNPJ(ext.Value, issuer) {
			return key, nil
		}
	}
	return nil, ErrInvalid
}

// RFC 5280 section 4.2.1.6 defines otherName as an implicit [0] containing
// an OID and one explicit [0] value. Consume the whole DER at each level.
func signingCNPJ(san []byte, issuer string) bool {
	var names []asn1.RawValue
	if rest, err := asn1.Unmarshal(san, &names); err != nil || len(rest) != 0 {
		return false
	}
	found := false
	for _, name := range names {
		if name.Class != asn1.ClassContextSpecific || name.Tag > 8 {
			return false
		}
		if name.Tag != 0 {
			continue
		}
		var oid asn1.ObjectIdentifier
		raw, err := asn1.Unmarshal(name.Bytes, &oid)
		if err != nil || !name.IsCompound {
			return false
		}
		var explicit, value asn1.RawValue
		if rest, err := asn1.Unmarshal(raw, &explicit); err != nil || len(rest) != 0 ||
			explicit.Class != asn1.ClassContextSpecific || explicit.Tag != 0 || !explicit.IsCompound {
			return false
		}
		if rest, err := asn1.Unmarshal(explicit.Bytes, &value); err != nil || len(rest) != 0 {
			return false
		}
		if !oid.Equal(asn1.ObjectIdentifier{2, 16, 76, 1, 3, 3}) {
			continue
		}
		// DOC-ICP-04 v8.4 section 7.1.2.2(a) permits either string tag.
		if found || value.Class != asn1.ClassUniversal || value.IsCompound ||
			(value.Tag != asn1.TagOctetString && value.Tag != asn1.TagPrintableString) ||
			string(value.Bytes) != issuer {
			return false
		}
		found = true
	}
	return found
}
