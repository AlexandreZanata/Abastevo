// Package nfe implements restricted MT status, protocol inquiries and
// offline model 55 evidence checks. It exposes no authorization submission.
package nfe

import (
	"bytes"
	"context"
	"crypto"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"time"
)

const (
	origin   = "https://homologacao.sefaz.mt.gov.br"
	nfeNS    = "http://www.portalfiscal.inf.br/nfe"
	soapNS   = "http://www.w3.org/2003/05/soap-envelope"
	maxReply = 1 << 20
)

var (
	ErrInvalid     = errors.New("nfe: local admission failed")
	ErrUncertain   = errors.New("nfe: unresolved restricted response")
	ErrUnavailable = errors.New("nfe: service unavailable")
	ErrNotFound    = errors.New("nfe: original authorization not found")
	companyPattern = regexp.MustCompile(`^[0-9A-Z]{12}[0-9]{2}$`)
	keyPattern     = regexp.MustCompile(`^51[0-9]{2}(0[1-9]|1[0-2])[0-9A-Z]{12}[0-9]{2}(55|65)[0-9]{12}1[0-9]{9}$`)
)

// Scope identifies the exact inquiry. The key and digest are empty on status.
type Scope struct {
	Issuer, Municipality, Model string   `json:"-"`
	AccessKey, Digest           string   `json:"-"`
	CertificateDigest           [32]byte `json:"-"`
}

func (Scope) String() string               { return "[private MT inquiry]" }
func (s Scope) GoString() string           { return s.String() }
func (v Scope) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, v.String()) }

// Policy is a mandatory independently provisioned trust boundary. Approve
// verifies the caller, credential, current mandate, original signed digest
// and exact approved WSDL hash for this URL. Validate checks the official
// response schema, applicable signatures, trust and domain rules.
type Policy interface {
	Approve(context.Context, Scope, string, [32]byte) error
	Validate(context.Context, Scope, []byte) error
}

type Config struct {
	Scope                 Scope
	Certificate           tls.Certificate `json:"-"`
	Roots                 *x509.CertPool  `json:"-"`
	Policy                Policy          `json:"-"`
	StatusWSDL, QueryWSDL []byte          `json:"-"`
}

func (Config) String() string               { return "[private MT configuration]" }
func (c Config) GoString() string           { return c.String() }
func (v Config) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, v.String()) }

type Client struct {
	scope         Scope
	policy        Policy
	status, query binding
	leaf          *x509.Certificate
	http          *http.Client
}

func (Client) String() string               { return "[private MT client]" }
func (c Client) GoString() string           { return c.String() }
func (v Client) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, v.String()) }

// Protocol is private restricted evidence. XML preserves the original SOAP response.
type Protocol struct {
	Number     string    `json:"-"`
	ReceivedAt time.Time `json:"-"`
	Status     string    `json:"-"` // Exact authorized cStat: 100, 120 or 150.
	Messages   []Message `json:"-"`
	XML        []byte    `json:"-"`
}

// Message is one authority alert (cMsg and xMsg). Free text can carry
// taxpayer data, so diagnostics never show it.
type Message struct {
	Code string `json:"-"`
	Text string `json:"-"`
}

func (Message) String() string               { return "[private MT alert]" }
func (m Message) GoString() string           { return m.String() }
func (v Message) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, v.String()) }

func (Protocol) String() string               { return "[private MT protocol]" }
func (p Protocol) GoString() string           { return p.String() }
func (v Protocol) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, v.String()) }

func present(v any) bool {
	x := reflect.ValueOf(v)
	switch x.Kind() {
	case reflect.Invalid:
		return false
	case reflect.Pointer, reflect.Map, reflect.Func, reflect.Slice, reflect.Chan:
		return !x.IsNil()
	default:
		return true
	}
}

func current(leaf *x509.Certificate) bool {
	now := time.Now()
	return leaf != nil && !now.Before(leaf.NotBefore) && now.Before(leaf.NotAfter)
}

// NewRestricted requires independently provisioned roots and reviewed local
// WSDL bytes. No WSDL import, URL from data or redirect is ever fetched.
func NewRestricted(cfg Config) (*Client, error) {
	s := cfg.Scope
	if !present(cfg.Policy) || cfg.Roots == nil || s.Municipality != "5107925" || !companyPattern.MatchString(s.Issuer) ||
		s.AccessKey != "" || s.Digest != "" || (s.Model != "55" && s.Model != "65") {
		return nil, ErrInvalid
	}
	status, ok := contract(s.Model, false, cfg.StatusWSDL)
	if !ok {
		return nil, ErrInvalid
	}
	query, ok := contract(s.Model, true, cfg.QueryWSDL)
	if !ok {
		return nil, ErrInvalid
	}
	cert := cfg.Certificate
	signer, ok := cert.PrivateKey.(crypto.Signer)
	if !ok || !present(signer) || len(cert.Certificate) == 0 {
		return nil, ErrInvalid
	}
	chain := make([][]byte, len(cert.Certificate))
	for i, b := range cert.Certificate {
		chain[i] = bytes.Clone(b)
	}
	cert.Certificate = chain
	leaf, err := x509.ParseCertificate(chain[0])
	if err != nil || leaf.IsCA || leaf.Version != 3 || !current(leaf) || leaf.KeyUsage&x509.KeyUsageDigitalSignature == 0 {
		return nil, ErrInvalid
	}
	approved := false
	for _, usage := range leaf.ExtKeyUsage {
		if usage == x509.ExtKeyUsageClientAuth {
			approved = true
		}
	}
	pub, err := x509.MarshalPKIXPublicKey(signer.Public())
	if !approved || err != nil || !bytes.Equal(leaf.RawSubjectPublicKeyInfo, pub) {
		return nil, ErrInvalid
	}
	cert.Leaf = leaf
	s.CertificateDigest = sha256.Sum256(leaf.Raw)
	tr := &http.Transport{
		TLSClientConfig:     &tls.Config{RootCAs: cfg.Roots.Clone(), Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12},
		DialContext:         (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		TLSHandshakeTimeout: 6 * time.Second, ResponseHeaderTimeout: 15 * time.Second, IdleConnTimeout: 30 * time.Second,
		MaxConnsPerHost: 2, MaxIdleConnsPerHost: 2, MaxResponseHeaderBytes: 32 << 10, DisableCompression: true,
	}
	return &Client{scope: s, policy: cfg.Policy, status: status, query: query, leaf: leaf, http: &http.Client{
		Transport: tr, Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func (c *Client) Close() { c.http.CloseIdleConnections() }

// Status reports only service availability. It grants no authority to issue.
func (c *Client) Status(ctx context.Context) error {
	_, err := c.read(ctx, c.status, c.scope, `<consStatServ xmlns="`+nfeNS+`" versao="4.00"><tpAmb>2</tpAmb><cUF>51</cUF><xServ>STATUS</xServ></consStatServ>`)
	return err
}

// Reconcile checks the key against the authorized establishment and the
// base64 DigestValue of the exact original XMLDSig reference.
func (c *Client) Reconcile(ctx context.Context, key, digest string) (Protocol, error) {
	s, request, err := c.inquiry(key, digest)
	if err != nil {
		return Protocol{}, err
	}
	return c.read(ctx, c.query, s, request)
}

func (c *Client) inquiry(key, digest string) (Scope, string, error) {
	s := c.scope
	if !keyPattern.MatchString(key) || key[6:20] != s.Issuer || key[20:22] != s.Model || !digitMatches(key) || len(digest) != 28 {
		return Scope{}, "", ErrInvalid
	}
	d, err := base64.StdEncoding.Strict().DecodeString(digest)
	if err != nil || len(d) != 20 {
		return Scope{}, "", ErrInvalid
	}
	s.AccessKey, s.Digest = key, digest
	return s, `<consSitNFe xmlns="` + nfeNS + `" versao="4.00"><tpAmb>2</tpAmb><xServ>CONSULTAR</xServ><chNFe>` + key + `</chNFe></consSitNFe>`, nil
}

func digitMatches(key string) bool {
	// NT 2025.001, ASCII minus 48, weights 2..9 from the right.
	sum := 0
	for i := 42; i >= 0; i-- {
		sum += int(key[i]-'0') * (2 + (42-i)%8)
	}
	dv := 11 - sum%11
	if dv >= 10 {
		dv = 0
	}
	return key[43] == '0'+byte(dv)
}

func (c *Client) read(ctx context.Context, b binding, s Scope, request string) (Protocol, error) {
	raw, err := c.exchange(ctx, b, s, request)
	if err != nil {
		return Protocol{}, err
	}
	return c.judge(ctx, b, s, raw)
}

func (c *Client) judge(ctx context.Context, b binding, s Scope, raw []byte) (Protocol, error) {
	result, err := parse(raw, s, b.namespace)
	if err == ErrUncertain || c.policy.Validate(ctx, s, bytes.Clone(raw)) != nil || ctx.Err() != nil {
		return Protocol{}, ErrUncertain
	}
	return result, err
}

// Only the two approved read operations call this from deployable code.
// The private loopback exercise also checks the submission framing.
func (c *Client) exchange(ctx context.Context, b binding, s Scope, request string) ([]byte, error) {
	if !current(c.leaf) || s.CertificateDigest != c.scope.CertificateDigest || s.Issuer != c.scope.Issuer ||
		s.Municipality != c.scope.Municipality || s.Model != c.scope.Model || c.policy.Approve(ctx, s, b.endpoint, b.hash) != nil {
		return nil, ErrInvalid
	}
	msg := `<s:Envelope xmlns:s="` + soapNS + `"><s:Body><nfeDadosMsg xmlns="` + b.namespace + `">` + request + `</nfeDadosMsg></s:Body></s:Envelope>`
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.endpoint, strings.NewReader(msg))
	if err != nil {
		return nil, ErrInvalid
	}
	req.GetBody = nil
	req.Header.Set("Content-Type", `application/soap+xml; charset=utf-8; action="`+b.action+`"`)
	req.Header.Set("Accept", "application/soap+xml")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, ErrUncertain
	}
	defer resp.Body.Close()
	media, params, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || resp.StatusCode != http.StatusOK || media != "application/soap+xml" || resp.ContentLength > maxReply ||
		len(resp.Header.Values("Content-Type")) != 1 || resp.Header.Get("Content-Encoding") != "" ||
		params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8") {
		return nil, ErrUncertain
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
	if err != nil || len(raw) > maxReply {
		return nil, ErrUncertain
	}
	return raw, nil
}
