package rehearsal

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/trust"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
)

// Organization must be the only organization in the subject of the anchor.
// The process refuses any other anchor, so a real company certificate cannot
// be used, even by mistake.
const Organization = "ABASTEVO SINTETICO SEM VALOR FISCAL"

// Credential signs synthetic documents for one issuer.
type Credential struct {
	verifier *trust.Verifier
	key      crypto.Signer
	leaf     []byte
	issuer   string
}

func (Credential) String() string { return "[private synthetic credential]" }

// Material is what the operator generated for one rehearsal.
type Material struct {
	Issuer            string
	Anchor, Leaf, Key []byte // DER; the key is PKCS #8.
	Revocation        []byte // One complete DER list of the anchor.
}

func NewCredential(ctx context.Context, m Material, clock func() time.Time) (*Credential, error) {
	anchor, err := x509.ParseCertificate(m.Anchor)
	if err != nil || !slices.Equal(anchor.Subject.Organization, []string{Organization}) || !bytes.Equal(anchor.RawIssuer, anchor.RawSubject) {
		return nil, ErrRefused
	}
	parsed, err := x509.ParsePKCS8PrivateKey(m.Key)
	key, ok := parsed.(*rsa.PrivateKey)
	if err != nil || !ok {
		return nil, ErrRefused
	}
	lists, err := trust.NewLists(30*24*time.Hour, m.Revocation)
	if err != nil {
		return nil, ErrRefused
	}
	verifier, err := trust.New(trust.Config{Anchors: []*x509.Certificate{anchor}, Revocation: lists, Clock: clock})
	if err != nil {
		return nil, ErrRefused
	}
	c := &Credential{verifier: verifier, key: key, leaf: bytes.Clone(m.Leaf), issuer: m.Issuer}
	if _, err := c.signer(ctx, nil); err != nil {
		return nil, ErrRefused
	}
	return c, nil
}

// signer checks chain, validity and revocation again on every call.
func (c *Credential) signer(ctx context.Context, want []byte) (*trust.Signer, error) {
	return trust.NewSigner(ctx, c.verifier, c.key, c.leaf, c.issuer, func(_ context.Context, unsigned []byte, leaf [32]byte) error {
		if want == nil || !bytes.Equal(unsigned, want) || leaf != sha256.Sum256(c.leaf) {
			return ErrRefused
		}
		return nil
	})
}

func (c *Credential) Leaf() []byte       { return bytes.Clone(c.leaf) }
func (c *Credential) Key() crypto.Signer { return c.key }

// SignNFe signs exactly the document that the journal froze.
func (c *Credential) SignNFe(ctx context.Context, sale goods.Snapshot, unsigned []byte) ([]byte, error) {
	if sale.IssuerCNPJ != c.issuer || len(unsigned) == 0 {
		return nil, ErrRefused
	}
	s, err := c.signer(ctx, unsigned)
	if err != nil {
		return nil, ErrRefused
	}
	return s.Sign(ctx, unsigned)
}

// ApproveDPS checks the credential again. The DPS signer itself rebuilds the
// document from the frozen source and compares the issuer.
func (c *Credential) ApproveDPS(ctx context.Context, _, leaf []byte) error {
	if !bytes.Equal(leaf, c.leaf) {
		return ErrRefused
	}
	_, err := c.signer(ctx, nil)
	return err
}

// VerifyOriginal recomputes the signed digest with the own leaf. A document
// signed with an earlier synthetic credential is refused.
func (c *Credential) VerifyOriginal(ctx context.Context, sale goods.Snapshot, lot uint64, signed []byte) (string, error) {
	if ctx.Err() != nil || lot == 0 || sale.IssuerCNPJ != c.issuer {
		return "", ErrRefused
	}
	return nfe.VerifyCompact55(sale, signed, c.leaf)
}

// synthetic requires the marker at both levels of a reply.
func synthetic(soap []byte) bool {
	return bytes.Count(soap, []byte("<verAplic>")) == 2 && bytes.Count(soap, []byte("<verAplic>"+Marker+"</verAplic>")) == 2
}

func (c *Credential) VerifyEvidence(ctx context.Context, s nfe.Scope, lot uint64, lookup bool, soap, _ []byte) error {
	var pin [32]byte
	if lookup {
		pin = peer
	}
	if ctx.Err() != nil || lot == 0 || s.Issuer != c.issuer || s.CertificateDigest != pin || !synthetic(soap) {
		return ErrRefused
	}
	return nil
}

func (c *Credential) VerifyRefusal(ctx context.Context, s nfe.Scope, lot uint64, _ string, soap []byte) error {
	return c.VerifyEvidence(ctx, s, lot, false, soap, nil)
}

// ReadPrivate reads one small file that only its owner can read. It opens the
// file once, so the checked file and the read file are the same.
func ReadPrivate(dir, name string, limit int64) ([]byte, error) {
	f, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		return nil, ErrRefused
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() == 0 || info.Size() > limit {
		return nil, ErrRefused
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return nil, ErrRefused
	}
	return raw, nil
}
