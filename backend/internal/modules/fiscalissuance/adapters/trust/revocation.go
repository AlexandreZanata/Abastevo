package trust

import (
	"context"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"slices"
	"time"
)

// Status is a revocation answer. The zero value is unknown and refuses.
type Status uint8

const (
	Unknown Status = iota
	Good
	Revoked
)

// Revocation answers for one certificate and its verified issuer.
type Revocation interface {
	Status(ctx context.Context, cert, issuer *x509.Certificate, now time.Time) Status
}

// Lists answers from complete CRLs that the operator already obtained.
type Lists struct {
	private
	lists  []*x509.RevocationList
	maxAge time.Duration
}

const maxList = 16 << 20

// NewLists parses DER lists. maxAge bounds an authority's own nextUpdate.
func NewLists(maxAge time.Duration, der ...[]byte) (*Lists, error) {
	if maxAge <= 0 || len(der) == 0 {
		return nil, ErrClosed
	}
	l := &Lists{maxAge: maxAge}
	for _, raw := range der {
		if len(raw) > maxList {
			return nil, ErrRefused
		}
		list, err := x509.ParseRevocationList(raw)
		if err != nil {
			return nil, ErrRefused
		}
		l.lists = append(l.lists, list)
	}
	return l, nil
}

// Status is Revoked when any authentic complete list names the certificate,
// even a stale one. Good needs a fresh authentic list that omits it.
func (l *Lists) Status(_ context.Context, cert, issuer *x509.Certificate, now time.Time) Status {
	if l == nil || cert == nil || issuer == nil {
		return Unknown
	}
	status := Unknown
	for _, list := range l.lists {
		if !slices.Equal(list.RawIssuer, issuer.RawSubject) || !complete(list) || list.CheckSignatureFrom(issuer) != nil {
			continue
		}
		for _, entry := range list.RevokedCertificateEntries {
			if entry.SerialNumber != nil && entry.SerialNumber.Cmp(cert.SerialNumber) == 0 {
				return Revoked
			}
		}
		if !list.ThisUpdate.After(now) && now.Before(list.NextUpdate) && now.Sub(list.ThisUpdate) <= l.maxAge {
			status = Good
		}
	}
	return status
}

var (
	deltaIndicator    = asn1.ObjectIdentifier{2, 5, 29, 27}
	distributionScope = asn1.ObjectIdentifier{2, 5, 29, 28}
)

// complete ignores delta, partitioned and indirect lists. Their silence
// about a serial number proves nothing.
func complete(list *x509.RevocationList) bool {
	partial := func(e pkix.Extension) bool {
		return e.Critical || e.Id.Equal(deltaIndicator) || e.Id.Equal(distributionScope)
	}
	return !slices.ContainsFunc(list.Extensions, partial) &&
		!slices.ContainsFunc(list.RevokedCertificateEntries, func(e x509.RevocationListEntry) bool {
			return slices.ContainsFunc(e.Extensions, func(x pkix.Extension) bool { return x.Critical })
		})
}
