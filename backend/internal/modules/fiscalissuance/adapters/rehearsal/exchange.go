package rehearsal

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfse"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
)

// ErrRefused never says which private check failed.
var ErrRefused = errors.New("fiscal rehearsal: refused")

const (
	nfeSubmit = "/nfe/submit"
	nfeLookup = "/nfe/lookup"
	dpsSubmit = "/dps/submit"
	dpsLookup = "/dps/lookup"
)

// peer is the fixed transport pin of a synthetic lookup.
var peer = sha256.Sum256([]byte(Marker))

// Exchange speaks only to a literal loopback address. It has no proxy, no
// redirect and no name lookup, so no setting can lead it to an authority.
type Exchange struct {
	base string
	http *http.Client
}

func NewExchange(address string) (*Exchange, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return nil, ErrRefused
	}
	target, err := netip.ParseAddrPort(u.Host)
	if err != nil || !target.Addr().IsLoopback() || target.Port() == 0 || address != "http://"+target.String() {
		return nil, ErrRefused
	}
	dialer := net.Dialer{Timeout: 2 * time.Second}
	return &Exchange{base: address, http: &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			Proxy: nil, DisableCompression: true, MaxIdleConns: 2, IdleConnTimeout: 30 * time.Second,
			// The dialer ignores the requested address on purpose.
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return dialer.DialContext(ctx, "tcp", target.String())
			},
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return ErrRefused },
	}}, nil
}

func (e *Exchange) Close() { e.http.CloseIdleConnections() }

func (e *Exchange) post(ctx context.Context, path string, body []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.base+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, ErrRefused
	}
	res, err := e.http.Do(req)
	if err != nil {
		return 0, nil, ErrRefused
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil || len(raw) > maxBody {
		return 0, nil, ErrRefused
	}
	return res.StatusCode, raw, nil
}

func (e *Exchange) SubmitNFe(ctx context.Context, batch []byte) ([]byte, error) {
	status, raw, err := e.post(ctx, nfeSubmit, batch)
	if err != nil || status != http.StatusOK {
		return nil, ErrRefused
	}
	return raw, nil
}

func (e *Exchange) LookupNFe(ctx context.Context, key, _ string) ([]byte, [32]byte, error) {
	status, raw, err := e.post(ctx, nfeLookup, []byte(key))
	if err != nil || status != http.StatusOK {
		return nil, [32]byte{}, ErrRefused
	}
	return raw, peer, nil
}

// ExchangeDPS sends only the identity on a lookup, never the document.
func (e *Exchange) ExchangeDPS(ctx context.Context, signed []byte, lookup bool) (dispatch.State, []byte) {
	path, body := dpsSubmit, signed
	if lookup {
		path, body = dpsLookup, []byte(one(dpsID, string(signed)))
	}
	status, raw, err := e.post(ctx, path, body)
	switch {
	case err != nil:
	case status == http.StatusOK && bytes.Count(raw, []byte("<verAplic>"+Marker+"</verAplic>")) == 1 && nfse.ValidEvidence(signed, dispatch.Matched, raw):
		return dispatch.Matched, raw
	case status == http.StatusUnprocessableEntity && !lookup && nfse.ValidEvidence(signed, dispatch.Rejected, raw):
		return dispatch.Rejected, raw
	}
	return dispatch.Uncertain, nil
}
