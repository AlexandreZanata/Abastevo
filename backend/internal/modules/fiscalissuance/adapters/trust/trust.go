// Package trust verifies signed fiscal documents and signs approved ones for
// an operator process (B-BR-FIS-170 to 174). It has no default anchor, reads
// no system store and performs no network I/O. The serving binary must not
// import it.
package trust

import (
	"bytes"
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"reflect"
	"slices"
	"time"
)

var (
	// ErrClosed means that no trust was configured.
	ErrClosed = errors.New("fiscal trust: closed")
	// ErrRefused never says which private check failed.
	ErrRefused = errors.New("fiscal trust: refused")
)

const maxLeaf = 16 << 10

type private struct{}

func (private) String() string               { return "[private fiscal trust]" }
func (p private) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, p.String()) }
func (p private) LogValue() slog.Value       { return slog.StringValue(p.String()) }
func (private) MarshalJSON() ([]byte, error) { return []byte(`"[private fiscal trust]"`), nil }

// Config carries only operator-provided trust. Intermediates are candidates
// for the path and never become anchors.
type Config struct {
	private
	Anchors, Intermediates []*x509.Certificate
	Revocation             Revocation
	Clock                  func() time.Time
}

// Verifier is safe for concurrent use. Its zero value is closed.
type Verifier struct {
	private
	roots, middle *x509.CertPool
	revocation    Revocation
	clock         func() time.Time
}

// New refuses a configuration without anchors, revocation or clock.
func New(c Config) (*Verifier, error) {
	if len(c.Anchors) == 0 || c.Clock == nil || !present(c.Revocation) {
		return nil, ErrClosed
	}
	v := &Verifier{roots: x509.NewCertPool(), middle: x509.NewCertPool(), revocation: c.Revocation, clock: c.Clock}
	for i, group := range [][]*x509.Certificate{c.Anchors, c.Intermediates} {
		for _, ca := range group {
			if ca == nil || !ca.BasicConstraintsValid || !ca.IsCA || ca.KeyUsage&x509.KeyUsageCertSign == 0 {
				return nil, ErrClosed
			}
			[]*x509.CertPool{v.roots, v.middle}[i].AddCert(ca)
		}
	}
	return v, nil
}

func present(v any) bool {
	r := reflect.ValueOf(v)
	switch r.Kind() {
	case reflect.Invalid:
		return false
	case reflect.Pointer, reflect.Map, reflect.Func, reflect.Slice, reflect.Chan:
		return !r.IsNil()
	}
	return true
}

func (v *Verifier) open(ctx context.Context) error {
	if v == nil || v.roots == nil || v.clock == nil || !present(v.revocation) {
		return ErrClosed
	}
	if !present(ctx) || ctx.Err() != nil {
		return ErrRefused
	}
	return nil
}

// certificate requires a direct, current and unrevoked company credential.
// The document instant is part of every validity check. A certificate that
// expired later is refused, because no trusted timestamp exists here.
func (v *Verifier) certificate(ctx context.Context, der []byte, issuer string, at time.Time) (*rsa.PublicKey, error) {
	if err := v.open(ctx); err != nil {
		return nil, err
	}
	now := v.clock()
	if len(der) == 0 || len(der) > maxLeaf || at.IsZero() || now.IsZero() || at.After(now) {
		return nil, ErrRefused
	}
	leaf, err := x509.ParseCertificate(der)
	const usage = x509.KeyUsageDigitalSignature | x509.KeyUsageContentCommitment
	if err != nil || leaf.Version != 3 || leaf.IsCA || leaf.KeyUsage&usage != usage || leaf.KeyUsage&x509.KeyUsageCertSign != 0 || !companyLeaf(leaf, issuer) {
		return nil, ErrRefused
	}
	key, ok := leaf.PublicKey.(*rsa.PublicKey)
	if !ok || key.E != 65537 || key.N.BitLen() < 2048 || key.N.BitLen() > 4096 {
		return nil, ErrRefused
	}
	// Extended usage is not decided here. Verify still refuses an unknown
	// critical extension, a weak signature and a broken constraint.
	chains, err := leaf.Verify(x509.VerifyOptions{Roots: v.roots, Intermediates: v.middle, CurrentTime: now, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}})
	if err != nil {
		return nil, ErrRefused
	}
	for _, chain := range chains {
		if v.good(ctx, chain, at, now) {
			return key, nil
		}
	}
	return nil, ErrRefused
}

func (v *Verifier) good(ctx context.Context, chain []*x509.Certificate, at, now time.Time) bool {
	for i, c := range chain {
		if at.Before(c.NotBefore) || at.After(c.NotAfter) {
			return false
		}
		if i+1 < len(chain) && v.revocation.Status(ctx, c, chain[i+1], now) != Good {
			return false
		}
	}
	return len(chain) > 1 && ctx.Err() == nil
}

var (
	subjectAltName = asn1.ObjectIdentifier{2, 5, 29, 17}
	companyOID     = asn1.ObjectIdentifier{2, 16, 76, 1, 3, 3}
)

// otherName keeps the explicit [0] wrapper, because encoding/asn1 does not
// apply an explicit tag to a RawValue.
type otherName struct {
	ID      asn1.ObjectIdentifier
	Wrapped asn1.RawValue
}

// companyLeaf requires exactly one ICP-Brasil company identifier
// (DOC-ICP-04, otherName 2.16.76.1.3.3) equal to the authenticated issuer.
func companyLeaf(leaf *x509.Certificate, issuer string) bool {
	i := slices.IndexFunc(leaf.Extensions, func(e pkix.Extension) bool { return e.Id.Equal(subjectAltName) })
	if i < 0 || len(issuer) != 14 {
		return false
	}
	var names []asn1.RawValue
	if rest, err := asn1.Unmarshal(leaf.Extensions[i].Value, &names); err != nil || len(rest) != 0 {
		return false
	}
	found := 0
	for _, n := range names {
		if n.Class != asn1.ClassContextSpecific || n.Tag != 0 {
			continue
		}
		var name otherName
		if rest, err := asn1.UnmarshalWithParams(n.FullBytes, &name, "tag:0"); err != nil || len(rest) != 0 {
			return false
		}
		if !name.ID.Equal(companyOID) {
			continue
		}
		var value asn1.RawValue
		if w := name.Wrapped; w.Class != asn1.ClassContextSpecific || w.Tag != 0 || !w.IsCompound {
			return false
		} else if rest, err := asn1.Unmarshal(w.Bytes, &value); err != nil || len(rest) != 0 {
			return false
		}
		if value.Class != asn1.ClassUniversal || value.IsCompound || value.Tag != asn1.TagOctetString && value.Tag != asn1.TagPrintableString ||
			!bytes.Equal(value.Bytes, []byte(issuer)) {
			return false
		}
		found++
	}
	return found == 1
}

func fingerprint(b []byte) [32]byte { return sha256.Sum256(b) }
