package trust

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"encoding/base64"
	"strings"
	"time"
)

// Approval confirms one exact unsigned document and leaf for this operator
// action. It must check the mandate, the reservation and the current rules.
type Approval func(ctx context.Context, unsigned []byte, leaf [32]byte) error

// Signer binds one company credential to a verifier. The private key stays
// behind crypto.Signer, which may be a device.
type Signer struct {
	private
	verifier *Verifier
	key      crypto.Signer
	leaf     []byte
	issuer   string
	approve  Approval
}

// NewSigner admits a credential only when it is trusted now.
func NewSigner(ctx context.Context, v *Verifier, key crypto.Signer, leafDER []byte, issuer string, approve Approval) (*Signer, error) {
	if err := v.open(ctx); err != nil {
		return nil, err
	}
	if !present(key) || approve == nil {
		return nil, ErrRefused
	}
	s := &Signer{verifier: v, key: key, leaf: bytes.Clone(leafDER), issuer: issuer, approve: approve}
	if err := s.credential(ctx, v.clock()); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Signer) credential(ctx context.Context, at time.Time) error {
	trusted, err := s.verifier.certificate(ctx, s.leaf, s.issuer, at)
	if err != nil {
		return err
	}
	actual, ok := s.key.Public().(*rsa.PublicKey)
	if !ok || actual == nil || actual.N == nil || !trusted.Equal(actual) {
		return ErrRefused
	}
	return nil
}

// Sign makes one attempt on one approved document and verifies the result
// before returning it. It writes no log and hides every device message.
func (s *Signer) Sign(ctx context.Context, unsigned []byte) ([]byte, error) {
	if s == nil || s.verifier == nil {
		return nil, ErrClosed
	}
	if err := s.verifier.open(ctx); err != nil {
		return nil, err
	}
	body := bytes.Clone(unsigned) // A callback cannot change what is signed.
	doc, err := read(body)
	if err != nil || doc.signature != nil || doc.issuer != s.issuer {
		return nil, ErrRefused
	}
	at := doc.at
	if at.IsZero() {
		at = s.verifier.clock()
	}
	if err := s.credential(ctx, at); err != nil {
		return nil, err
	}
	_, info, err := doc.proof()
	if err != nil || s.approve(ctx, bytes.Clone(body), fingerprint(s.leaf)) != nil || ctx.Err() != nil {
		return nil, ErrRefused
	}
	sum := sha1.Sum([]byte(info))
	value, err := s.key.Sign(rand.Reader, sum[:], crypto.SHA1)
	if err != nil {
		return nil, ErrRefused
	}
	end := bytes.LastIndex(body, []byte("</"))
	var out bytes.Buffer
	out.Write(body[:end])
	out.WriteString(`<Signature xmlns="` + signatureNS + `"><SignedInfo>` + strings.TrimPrefix(info, infoOpen) +
		"<SignatureValue>" + base64.StdEncoding.EncodeToString(value) + "</SignatureValue><KeyInfo><X509Data><X509Certificate>" +
		base64.StdEncoding.EncodeToString(s.leaf) + "</X509Certificate></X509Data></KeyInfo></Signature>")
	out.Write(body[end:])
	if _, err := s.verifier.Verify(ctx, out.Bytes(), s.issuer); err != nil {
		return nil, ErrRefused
	}
	return out.Bytes(), nil
}
