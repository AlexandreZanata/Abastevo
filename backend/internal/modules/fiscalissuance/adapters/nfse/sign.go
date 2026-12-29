package nfse

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dps"
)

// DPSApproval authorizes one exact unsigned DPS and public DER leaf.
// The caller must independently enforce trust, revocation, signing policy,
// mandate, reservation and applicable tax rules. No default approval.
type DPSApproval func(ctx context.Context, unsigned, leafDER []byte) error

// SignedDPS is a private local artifact with no authority status.
type SignedDPS struct{ raw []byte }

func (d SignedDPS) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }
func (d SignedDPS) Bytes() []byte                { return bytes.Clone(d.raw) }
func (SignedDPS) String() string                 { return "[private signed DPS]" }
func (d SignedDPS) Format(f fmt.State, _ rune)   { _, _ = io.WriteString(f, d.String()) }
func (d SignedDPS) LogValue() slog.Value         { return slog.StringValue(d.String()) }

// SignDPS allows one attempt and checks the proof independently of the signer.
// Never expose a signer or its approval function to an HTTP caller.
func SignDPS(ctx context.Context, s dps.Snapshot, key crypto.Signer, leafDER []byte, clock func() time.Time, approve DPSApproval) (SignedDPS, error) {
	if missing(ctx) || ctx.Err() != nil || missing(key) || clock == nil || approve == nil || len(leafDER) > 16<<10 {
		return SignedDPS{}, ErrInvalid
	}
	// Freeze referenced inputs before invoking any callback.
	if s.SimplesBasisPoints != nil {
		s.SimplesBasisPoints = new(*s.SimplesBasisPoints)
	}
	if s.RTC != nil {
		s.RTC = new(*s.RTC)
	}
	der := bytes.Clone(leafDER)
	unsigned, err := PrepareDPS(s)
	if err != nil {
		return SignedDPS{}, ErrInvalid
	}
	pub, err := signingLeaf(der, s.ProviderCNPJ, s.IssuedAt, clock())
	if err != nil {
		return SignedDPS{}, ErrInvalid
	}
	actual, ok := key.Public().(*rsa.PublicKey)
	if !ok || actual == nil || actual.N == nil || !pub.Equal(actual) || ctx.Err() != nil || approve(ctx, bytes.Clone(unsigned), bytes.Clone(der)) != nil {
		return SignedDPS{}, ErrInvalid
	}
	proof := proofFor(unsigned, s.ID(), der)
	if _, err := signingLeaf(der, s.ProviderCNPJ, s.IssuedAt, clock()); err != nil || ctx.Err() != nil {
		return SignedDPS{}, ErrInvalid
	}
	sig, err := key.Sign(rand.Reader, bytes.Clone(proof.digest[:]), crypto.SHA256)
	if err != nil || len(sig) != pub.Size() || ctx.Err() != nil {
		return SignedDPS{}, ErrInvalid
	}
	raw := []byte(proof.prefix + base64.StdEncoding.EncodeToString(sig) + proof.suffix)
	if VerifyDPS(raw, s, der, clock()) != nil || ctx.Err() != nil {
		return SignedDPS{}, ErrInvalid
	}
	return SignedDPS{raw: raw}, nil
}

// VerifyDPS accepts only this producer's exact bytes and an independent pin.
// Never resolve IDs, certificates, algorithms or URLs from untrusted XML.
func VerifyDPS(raw []byte, s dps.Snapshot, leafDER []byte, now time.Time) error {
	if len(raw) == 0 || len(raw) > maxXML {
		return ErrInvalid
	}
	unsigned, err := PrepareDPS(s)
	if err != nil {
		return ErrInvalid
	}
	pub, err := signingLeaf(leafDER, s.ProviderCNPJ, s.IssuedAt, now)
	if err != nil {
		return ErrInvalid
	}
	p := proofFor(unsigned, s.ID(), leafDER)
	if len(raw) != len(p.prefix)+base64.StdEncoding.EncodedLen(pub.Size())+len(p.suffix) ||
		!bytes.HasPrefix(raw, []byte(p.prefix)) || !bytes.HasSuffix(raw, []byte(p.suffix)) {
		return ErrInvalid
	}
	encoded := string(raw[len(p.prefix) : len(raw)-len(p.suffix)])
	sig, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(sig) != pub.Size() || rsa.VerifyPKCS1v15(pub, crypto.SHA256, p.digest[:], sig) != nil {
		return ErrInvalid
	}
	if d, ok := inspect(raw, ""); !ok || d.id != s.ID() {
		return ErrInvalid
	}
	return nil
}

type dpsProof struct {
	prefix, suffix string
	digest         [sha256.Size]byte
}

const c14n = "http://www.w3.org/TR/2001/REC-xml-c14n-20010315"

// proofFor receives only PrepareDPS output. Both fixed subtrees are already
// serialized canonically except for the inherited namespace at their apex.
// Signature is a sibling of infDPS, outside the referenced node set.
func proofFor(unsigned []byte, id string, der []byte) dpsProof {
	body := strings.TrimSuffix(string(unsigned), "</DPS>")
	ref := `<infDPS xmlns="` + namespace + `"` + strings.TrimPrefix(body, dpsStart+"<infDPS")
	sum := sha256.Sum256([]byte(ref))
	info := `<CanonicalizationMethod Algorithm="` + c14n + `"></CanonicalizationMethod>` +
		`<SignatureMethod Algorithm="http://www.w3.org/2001/04/xmldsig-more#rsa-sha256"></SignatureMethod>` +
		`<Reference URI="#` + id + `"><Transforms><Transform Algorithm="` + signatureNS + `enveloped-signature"></Transform>` +
		`<Transform Algorithm="` + c14n + `"></Transform></Transforms>` +
		`<DigestMethod Algorithm="http://www.w3.org/2001/04/xmlenc#sha256"></DigestMethod>` +
		"<DigestValue>" + base64.StdEncoding.EncodeToString(sum[:]) + "</DigestValue></Reference></SignedInfo>"
	return dpsProof{
		prefix: body + `<Signature xmlns="` + signatureNS + `"><SignedInfo>` + info + "<SignatureValue>",
		suffix: "</SignatureValue><KeyInfo><X509Data><X509Certificate>" + base64.StdEncoding.EncodeToString(der) +
			"</X509Certificate></X509Data></KeyInfo></Signature></DPS>",
		digest: sha256.Sum256([]byte(`<SignedInfo xmlns="` + signatureNS + `">` + info)),
	}
}
