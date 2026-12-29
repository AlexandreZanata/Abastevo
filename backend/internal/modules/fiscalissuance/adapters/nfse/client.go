// Package nfse talks only to Sefin Nacional's restricted environment.
// The caller owns durable identity reservation, authority checks and recovery.
package nfse

import (
	"bytes"
	"context"
	"crypto"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"reflect"
	"time"
)

const restrictedURL = "https://sefin.producaorestrita.nfse.gov.br/API/SefinNacional"

var (
	ErrInvalid   = errors.New("nfse: local validation failed")
	ErrUncertain = errors.New("nfse: reconcile before further action")
	ErrRejected  = errors.New("nfse: restricted submission rejected")
	ErrNotFound  = errors.New("nfse: lookup not found")
)

// Validator is bound to one establishment, mandate, operation and environment.
// Verify official XSD, signature references, signer identity, trust, revocation,
// key digit and business rules. Implementations must be safe for concurrent use.
type Validator interface {
	ValidateDPS(context.Context, []byte) error
	ValidateNFSe(context.Context, []byte) error
}

// Result contains private restricted-environment evidence. Never log the fields.
type Result struct {
	DPSID       string    `json:"-"`
	AccessKey   string    `json:"-"`
	XML         []byte    `json:"-"`
	ProcessedAt time.Time `json:"-"`
	AlertCodes  []string  `json:"-"`
}

func (Result) String() string     { return "[private restricted NFS-e]" }
func (r Result) GoString() string { return r.String() }

// Rejection exposes allowlisted codes and time for the private audit trail.
// Human-readable authority messages can contain private taxpayer data.
type Rejection struct {
	Codes       []string
	ProcessedAt time.Time
}

func (*Rejection) Error() string { return ErrRejected.Error() }
func (*Rejection) Unwrap() error { return ErrRejected }

// Client is scoped to one credential. Do not pool it across organizations.
type Client struct {
	http      *http.Client
	validator Validator
	leaf      *x509.Certificate
}

// NewRestricted accepts an already authorized mTLS credential. It performs
// local consistency checks. The credential owner must check ICP-Brasil trust,
// revocation, delegation and permitted use before constructing the client.
func NewRestricted(cert tls.Certificate, validator Validator) (*Client, error) {
	signer, ok := cert.PrivateKey.(crypto.Signer)
	if !ok || missing(signer) || len(cert.Certificate) == 0 || missing(validator) {
		return nil, ErrInvalid
	}
	chain := make([][]byte, len(cert.Certificate))
	for i, b := range cert.Certificate {
		chain[i] = bytes.Clone(b)
	}
	cert.Certificate = chain
	leaf, err := x509.ParseCertificate(chain[0])
	if err != nil || leaf.Version != 3 || leaf.IsCA || leaf.KeyUsage&x509.KeyUsageDigitalSignature == 0 || !current(leaf) {
		return nil, ErrInvalid
	}
	allowed := false
	for _, usage := range leaf.ExtKeyUsage {
		if usage == x509.ExtKeyUsageClientAuth {
			allowed = true
		}
	}
	pub, err := x509.MarshalPKIXPublicKey(signer.Public())
	if !allowed || err != nil || !bytes.Equal(pub, leaf.RawSubjectPublicKeyInfo) {
		return nil, ErrInvalid
	}
	cert.Leaf = leaf
	tr := &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}},
		TLSHandshakeTimeout: 8 * time.Second, ResponseHeaderTimeout: 20 * time.Second,
		MaxResponseHeaderBytes: 32 << 10, MaxConnsPerHost: 4, MaxIdleConnsPerHost: 2,
		IdleConnTimeout: 30 * time.Second, DisableCompression: true,
	}
	return &Client{http: &http.Client{
		Transport: tr, Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, validator: validator, leaf: leaf}, nil
}

// A typed nil inside an interface would otherwise pass a nil check and
// panic at the first certificate or trust operation.
func missing(value any) bool {
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Invalid:
		return true
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan:
		return v.IsNil()
	default:
		return false
	}
}

func current(leaf *x509.Certificate) bool {
	now := time.Now()
	return leaf != nil && !now.Before(leaf.NotBefore) && now.Before(leaf.NotAfter)
}

// Close drains idle connections. Discard the client on rotation or revocation.
func (c *Client) Close() { c.http.CloseIdleConnections() }

// Submit makes one POST. A negative or missing reply never triggers a retry.
func (c *Client) Submit(ctx context.Context, signedDPS []byte) (Result, error) {
	return c.submit(ctx, signedDPS, nil)
}

func (c *Client) submit(ctx context.Context, signedDPS []byte, seen *header) (Result, error) {
	if len(signedDPS) > maxXML {
		return Result{}, ErrInvalid
	}
	signedDPS = bytes.Clone(signedDPS)
	dps, err := c.prepare(ctx, signedDPS)
	if err != nil {
		return Result{}, err
	}
	body, err := encodeDPS(signedDPS)
	if err != nil {
		return Result{}, ErrInvalid
	}
	r, err := c.exchange(ctx, "/nfse", body, dps.id, seen)
	if err != nil {
		return Result{}, err
	}
	return c.verify(ctx, r, dps)
}

// Reconcile resolves the original identity with GETs only. A 404 does not
// establish that the operation can safely be resubmitted.
func (c *Client) Reconcile(ctx context.Context, signedDPS []byte) (Result, error) {
	return c.reconcile(ctx, signedDPS, nil)
}

func (c *Client) reconcile(ctx context.Context, signedDPS []byte, seen *header) (Result, error) {
	dps, err := c.prepare(ctx, signedDPS)
	if err != nil {
		return Result{}, err
	}
	r, err := c.exchange(ctx, "/dps/"+dps.id[3:], nil, dps.id, seen)
	if err != nil {
		return Result{}, err
	}
	if r.XML != "" {
		return Result{}, ErrUncertain
	}
	return c.lookup(ctx, r.Key, dps, seen)
}

// Lookup is limited to an authorized access key in the caller's private scope.
func (c *Client) Lookup(ctx context.Context, key string) (Result, error) {
	if !keyPattern.MatchString(key) {
		return Result{}, ErrInvalid
	}
	return c.lookup(ctx, key, declaration{}, nil)
}

func (c *Client) lookup(ctx context.Context, key string, dps declaration, seen *header) (Result, error) {
	r, err := c.exchange(ctx, "/nfse/"+key, nil, "", seen)
	if err != nil {
		return Result{}, err
	}
	if r.Key != key {
		return Result{}, ErrUncertain
	}
	return c.verify(ctx, r, dps)
}

func (c *Client) prepare(ctx context.Context, raw []byte) (declaration, error) {
	dps, ok := inspect(raw, "")
	if !ok || !current(c.leaf) || c.validator.ValidateDPS(ctx, bytes.Clone(raw)) != nil {
		return declaration{}, ErrInvalid
	}
	return dps, nil
}

func (c *Client) verify(ctx context.Context, r reply, want declaration) (Result, error) {
	raw, ok := decodeNFSe(r.XML)
	if !ok {
		return Result{}, ErrUncertain
	}
	actual, ok := inspect(raw, r.Key)
	if !ok || want.id != "" && actual != want || r.ID != "" && r.ID != actual.id || c.validator.ValidateNFSe(ctx, bytes.Clone(raw)) != nil {
		return Result{}, ErrUncertain
	}
	result := Result{DPSID: actual.id, AccessKey: r.Key, XML: raw, ProcessedAt: r.Processed}
	for _, alert := range r.Alerts {
		if !alertCode.MatchString(alert.Code) {
			return Result{}, ErrUncertain
		}
		result.AlertCodes = append(result.AlertCodes, alert.Code)
	}
	return result, nil
}
