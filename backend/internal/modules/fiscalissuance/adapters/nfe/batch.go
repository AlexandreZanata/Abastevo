package nfe

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
)

const authorizationNS = nfeNS + "/wsdl/NFeAutorizacao4"

// clockTolerance is the figure of MOC rule B09-10 (rejection 703): an issue
// time up to five minutes after the reception is still accepted there. Rules
// P13-10 and 2P13-14 give events and number disposal the same tolerance.
const clockTolerance = 5 * time.Minute

// BatchPolicy is the independent trust boundary for B-BR-FIS-038.
// VerifyOriginal must check the grant, lot reservation, source revision,
// frozen bytes, signature, signing certificate and effective schema. Return
// the digest of the signed infNFe reference from the verified original.
// VerifyEvidence must authenticate the exact response for this attempt,
// check the operation (lookup or authorization), WSDL, effective schemas,
// chronology, signatures and final document. A local shape check cannot
// establish provenance. Neither policy is provisioned in the application.
type BatchPolicy interface {
	VerifyOriginal(ctx context.Context, sale goods.Snapshot, lot uint64, signed []byte) (string, error)
	VerifyEvidence(ctx context.Context, scope Scope, lot uint64, lookup bool, soap, processed []byte) error
}

// SupplementPolicy is the part of BatchPolicy that model 65 also requires
// (B-BR-FIS-212). infNFeSupl is outside the signature, so an independent
// check must approve its QR text and address. A policy without this method
// admits no model 65 document.
type SupplementPolicy interface {
	VerifySupplement(ctx context.Context, sale goods.Snapshot, signed []byte) error
}

// BatchPolicyPresent rejects a nil interface and an interface holding a
// nil implementation before a durable number is consumed.
func BatchPolicyPresent(p BatchPolicy) bool { return present(p) }

// Batch55 is immutable after admission. It has no submission method. It also
// carries a model 65 document admitted by NewBatch65 with the same protocol.
type Batch55 struct {
	sale     goods.Snapshot
	lot      uint64
	original []byte
	frozen   [32]byte
	leafPin  [32]byte
	policy   BatchPolicy
}

func (Batch55) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, "[private MT batch]") }

// Archive55 holds the original SOAP result separately from nfeProc.
// A match in a rehearsal grants no fiscal or accounting status.
type Archive55 struct {
	Protocol  Protocol `json:"-"`
	Processed []byte   `json:"-"`
}

func (Archive55) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, "[private MT archive]") }

// NewBatch55 admits one frozen 4.00 document, without allocating a number.
// leafPin is the SHA-256 of the DER leaf from the independent approval.
func NewBatch55(ctx context.Context, sale goods.Snapshot, lot uint64, signed []byte, frozen, leafPin [32]byte, policy BatchPolicy) (*Batch55, error) {
	if sale.Model != "55" {
		return nil, ErrInvalid
	}
	return newBatch(ctx, sale, lot, signed, frozen, leafPin, policy)
}

// NewBatch65 admits one frozen NFC-e with its supplement (B-BR-FIS-212).
func NewBatch65(ctx context.Context, sale goods.Snapshot, lot uint64, signed []byte, frozen, leafPin [32]byte, policy BatchPolicy) (*Batch55, error) {
	if sale.Model != "65" {
		return nil, ErrInvalid
	}
	return newBatch(ctx, sale, lot, signed, frozen, leafPin, policy)
}

func newBatch(ctx context.Context, sale goods.Snapshot, lot uint64, signed []byte, frozen, leafPin [32]byte, policy BatchPolicy) (*Batch55, error) {
	if lot == 0 || lot > 999_999_999_999_999 || len(signed) == 0 || len(signed) > maxSigned55 || !BatchPolicyPresent(policy) {
		return nil, ErrInvalid
	}
	b := &Batch55{sale: sale, lot: lot, original: bytes.Clone(signed), frozen: frozen, leafPin: leafPin, policy: policy}
	if _, err := b.approved(ctx); err != nil {
		return nil, ErrInvalid
	}
	return b, nil
}

func (b *Batch55) approved(ctx context.Context) (Scope, error) {
	if b == nil || !BatchPolicyPresent(b.policy) || !present(ctx) || ctx.Err() != nil || sha256.Sum256(b.original) != b.frozen {
		return Scope{}, ErrInvalid
	}
	leaf, err := pinnedLeaf55(b.original, b.leafPin)
	if err != nil {
		return Scope{}, ErrInvalid
	}
	ref, err := verifyCompact(b.sale, b.original, leaf)
	if err != nil {
		return Scope{}, ErrInvalid
	}
	if b.sale.Model == "65" {
		extra, ok := b.policy.(SupplementPolicy)
		if !ok || extra.VerifySupplement(ctx, b.sale, bytes.Clone(b.original)) != nil {
			return Scope{}, ErrInvalid
		}
	}
	d, err := b.policy.VerifyOriginal(ctx, b.sale, b.lot, bytes.Clone(b.original))
	if err != nil || ctx.Err() != nil || d != ref {
		return Scope{}, ErrInvalid
	}
	key := b.sale.AccessKey()
	return Scope{Issuer: b.sale.IssuerCNPJ, Municipality: "5107925", Model: b.sale.Model, AccessKey: key, Digest: d}, nil
}

// Prepare returns private enviNFe bytes, never an instruction to send.
func (b *Batch55) Prepare(ctx context.Context) ([]byte, error) {
	if _, err := b.approved(ctx); err != nil {
		return nil, err
	}
	var m bytes.Buffer
	m.WriteString(`<enviNFe xmlns="` + nfeNS + `" versao="4.00"><idLote>` + strconv.FormatUint(b.lot, 10) + "</idLote><indSinc>1</indSinc>")
	m.Write(b.original)
	m.WriteString("</enviNFe>")
	return m.Bytes(), nil
}

// Match checks one authenticated synchronous SOAP result offline. A receipt,
// denial, duplicate or unknown outcome never proves that a retry is safe.
func (b *Batch55) Match(ctx context.Context, soap []byte) (Archive55, error) {
	return b.archive(ctx, soap, false, [32]byte{})
}

// Recover55 performs a single authorized inquiry using only the frozen
// identity. No authorization message can be sent through this method.
func (c *Client) Recover55(ctx context.Context, b *Batch55) (Archive55, error) {
	s, err := b.approved(ctx)
	if err != nil || c == nil || c.scope.Issuer != s.Issuer || c.scope.Model != s.Model || c.scope.Municipality != s.Municipality {
		return Archive55{}, ErrInvalid
	}
	soap, pin, err := c.Lookup55(ctx, s.AccessKey, s.Digest)
	if err != nil {
		return Archive55{}, err
	}
	return b.MatchLookup(ctx, soap, pin)
}

// LookupIdentity returns only the verified query scope, never the signed
// document. The operator must durably claim a lookup before I/O.
func (b *Batch55) LookupIdentity(ctx context.Context) (Scope, error) {
	return b.approved(ctx)
}

// Lookup55 adapts the restricted read client to the private journal.
// It never accepts a caller-selected URL or request body.
func (c *Client) Lookup55(ctx context.Context, key, digest string) ([]byte, [32]byte, error) {
	if c == nil || c.scope.Model != "55" || !present(ctx) || ctx.Err() != nil {
		return nil, [32]byte{}, ErrInvalid
	}
	p, err := c.Reconcile(ctx, key, digest)
	if err != nil {
		return nil, [32]byte{}, err
	}
	return p.XML, c.scope.CertificateDigest, nil
}

// MatchLookup also rechecks archived query evidence after a restart.
// VerifyEvidence must independently match the mTLS fingerprint and origin.
func (b *Batch55) MatchLookup(ctx context.Context, soap []byte, pin [32]byte) (Archive55, error) {
	if pin == [32]byte{} {
		return Archive55{}, ErrInvalid
	}
	return b.archive(ctx, soap, true, pin)
}

func (b *Batch55) archive(ctx context.Context, soap []byte, lookup bool, certificate [32]byte) (Archive55, error) {
	if len(soap) == 0 || len(soap) > maxReply {
		return Archive55{}, ErrUncertain
	}
	s, err := b.approved(ctx)
	if err != nil {
		return Archive55{}, err
	}
	s.CertificateDigest = certificate
	raw := bytes.Clone(soap)
	root, ns := "retEnviNFe", authorizationNS
	if lookup {
		root, ns = "retConsSitNFe", nfeNS+"/wsdl/NFeConsultaProtocolo4"
	}
	v, ok := decode(raw, ns, root)
	if !ok || !v.validHeader() || lookup && v.top["chNFe"] != s.AccessKey ||
		!portableProtocol(v.fragment) {
		return Archive55{}, ErrUncertain
	}
	p, err := v.match(raw, s)
	if err != nil || p.ReceivedAt.Before(b.sale.IssuedAt.Add(-clockTolerance)) {
		return Archive55{}, ErrUncertain
	}
	var out bytes.Buffer
	out.WriteString(`<nfeProc xmlns="` + nfeNS + `" versao="4.00">`)
	out.Write(b.original)
	out.Write(v.fragment)
	out.WriteString("</nfeProc>")
	if b.policy.VerifyEvidence(ctx, s, b.lot, lookup, bytes.Clone(raw), bytes.Clone(out.Bytes())) != nil || ctx.Err() != nil {
		return Archive55{}, ErrUncertain
	}
	return Archive55{Protocol: p, Processed: out.Bytes()}, nil
}

// decode checked expanded names in SOAP. Copy only unprefixed protocol
// elements that can move under the same default namespace without relying
// on any prefix declaration left behind in the SOAP envelope.
func portableProtocol(fragment []byte) bool {
	d := xml.NewDecoder(bytes.NewReader(fragment))
	for {
		tok, err := d.RawToken()
		if err == io.EOF {
			return len(fragment) > 0
		}
		if err != nil {
			return false
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Space != "" {
				return false
			}
			for _, a := range t.Attr {
				if a.Name.Space != "" || a.Name.Local == "xmlns" && a.Value != nfeNS {
					return false
				}
			}
		case xml.EndElement:
			if t.Name.Space != "" {
				return false
			}
		}
	}
}
