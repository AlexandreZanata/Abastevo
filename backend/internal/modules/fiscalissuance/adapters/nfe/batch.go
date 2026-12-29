package nfe

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"io"
	"slices"
	"strconv"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
)

const authorizationNS = nfeNS + "/wsdl/NFeAutorizacao4"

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

// BatchPolicyPresent rejects a nil interface and an interface holding a
// nil implementation before a durable number is consumed.
func BatchPolicyPresent(p BatchPolicy) bool { return present(p) }

// Batch55 is immutable after admission. It has no submission method.
type Batch55 struct {
	sale     goods.Snapshot
	lot      uint64
	original []byte
	frozen   [32]byte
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
func NewBatch55(ctx context.Context, sale goods.Snapshot, lot uint64, signed []byte, frozen [32]byte, policy BatchPolicy) (*Batch55, error) {
	if sale.Model != "55" || lot == 0 || lot > 999_999_999_999_999 || len(signed) == 0 || len(signed) > 16<<10 || !BatchPolicyPresent(policy) {
		return nil, ErrInvalid
	}
	b := &Batch55{sale: sale, lot: lot, original: bytes.Clone(signed), frozen: frozen, policy: policy}
	if _, err := b.approved(ctx); err != nil {
		return nil, ErrInvalid
	}
	return b, nil
}

func (b *Batch55) approved(ctx context.Context) (Scope, error) {
	if b == nil || !BatchPolicyPresent(b.policy) || !present(ctx) || ctx.Err() != nil || sha256.Sum256(b.original) != b.frozen {
		return Scope{}, ErrInvalid
	}
	unsigned, err := PrepareGoods(b.sale)
	if err != nil {
		return Scope{}, ErrInvalid
	}
	prefix, ok := bytes.CutSuffix(unsigned, []byte("</NFe>"))
	proof, found := bytes.CutPrefix(b.original, prefix)
	if !ok || !found || !bytes.HasPrefix(proof, []byte(`<Signature xmlns="http://www.w3.org/2000/09/xmldsig#"><SignedInfo>`)) ||
		!bytes.HasSuffix(proof, []byte("</Signature></NFe>")) {
		return Scope{}, ErrInvalid
	}
	d, err := b.policy.VerifyOriginal(ctx, b.sale, b.lot, bytes.Clone(b.original))
	if err != nil || ctx.Err() != nil || len(d) != 28 {
		return Scope{}, ErrInvalid
	}
	digest, err := base64.StdEncoding.Strict().DecodeString(d)
	key := b.sale.AccessKey()
	if err != nil || len(digest) != 20 || bytes.Count(proof, []byte("<Reference ")) != 1 ||
		!bytes.Contains(proof, []byte(`<Reference URI="#NFe`+key+`">`)) || bytes.Count(proof, []byte("<DigestValue>")) != 1 ||
		!bytes.Contains(proof, []byte("<DigestValue>"+d+"</DigestValue>")) {
		return Scope{}, ErrInvalid
	}
	return Scope{Issuer: b.sale.IssuerCNPJ, Municipality: "5107925", Model: "55", AccessKey: key, Digest: d}, nil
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
	root, ns, status := "retEnviNFe", authorizationNS, "104"
	fields := []string{"tpAmb", "verAplic", "cStat", "xMotivo", "cUF", "dhRecbto"}
	if lookup {
		root, ns, status = "retConsSitNFe", nfeNS+"/wsdl/NFeConsultaProtocolo4", "100"
		fields = append(fields, "chNFe")
	}
	v, ok := decode(raw, ns, root)
	if !ok || !v.validHeader() || lookup && v.top["chNFe"] != s.AccessKey ||
		!slices.Equal(v.topOrder, append(fields, "protNFe")) ||
		!slices.Equal(v.protocolOrder, []string{"tpAmb", "verAplic", "chNFe", "dhRecbto", "nProt", "digVal", "cStat", "xMotivo"}) ||
		!portableProtocol(v.fragment) {
		return Archive55{}, ErrUncertain
	}
	p, err := v.match(raw, s, status)
	if err != nil || p.ReceivedAt.Before(b.sale.IssuedAt) {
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
