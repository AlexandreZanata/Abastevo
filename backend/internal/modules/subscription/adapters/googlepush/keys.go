package googlepush

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"sync"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
)

// GoogleCertsURL publishes the RSA keys that sign Google-issued OIDC tokens,
// including Pub/Sub push tokens.
const GoogleCertsURL = "https://www.googleapis.com/oauth2/v3/certs"

const (
	// unknownKeyRefresh bounds the requests that forged key IDs can cause.
	unknownKeyRefresh = time.Minute
	// failedFetchRetry stays short: a paying user may be waiting.
	failedFetchRetry = 10 * time.Second
	// keysGrace keeps known keys in use past their TTL while Google does not
	// answer. Google signs with a key for days, so an hour of outage must not
	// refuse every callback, and a withdrawn key still ends.
	keysGrace = 6 * time.Hour
)

// HTTPKeys resolves a key ID from the pinned Google JWKS with a bounded
// cache. An unknown key ID refreshes the set at most once per minute. One
// caller fetches; the others wait only while their own request lasts.
type HTTPKeys struct {
	URL    string
	Client *http.Client
	TTL    time.Duration
	Now    func() time.Time

	mu      sync.Mutex
	keys    map[string]*rsa.PublicKey
	fetched time.Time
	retry   time.Time     // No request before this, after a failed one.
	loading chan struct{} // Closed when the request in flight ends.
}

func (k *HTTPKeys) now() time.Time {
	if k.Now != nil {
		return k.Now()
	}
	return time.Now()
}

// Key returns the RSA public key for kid.
func (k *HTTPKeys) Key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	ttl := k.TTL
	if ttl <= 0 {
		ttl = time.Hour
	}
	for {
		k.mu.Lock()
		now := k.now()
		key, known := k.keys[kid]
		age := now.Sub(k.fetched)
		failed, loading := now.Before(k.retry), k.loading
		switch {
		case known && (age < ttl || age < ttl+keysGrace && (failed || loading != nil)):
			k.mu.Unlock()
			return key, nil
		case !known && !k.fetched.IsZero() && age < unknownKeyRefresh:
			k.mu.Unlock()
			return nil, domain.ErrUnauthorized
		case failed, ctx.Err() != nil: // Last, so a caller whose own refresh timed out can use a known key.
			k.mu.Unlock()
			return nil, domain.ErrUnavailable
		case loading == nil:
			k.loading = make(chan struct{})
			k.mu.Unlock()
			k.refresh(ctx)
		default:
			k.mu.Unlock()
			select {
			case <-loading:
			case <-ctx.Done():
			}
		}
	}
}

func (k *HTTPKeys) refresh(ctx context.Context) {
	var keys map[string]*rsa.PublicKey
	err := domain.ErrUnavailable // What a panic in the fetch leaves behind.
	defer func() {
		k.mu.Lock()
		defer k.mu.Unlock()
		close(k.loading)
		k.loading = nil
		switch {
		case err == nil:
			k.keys, k.fetched = keys, k.now()
		case !errors.Is(ctx.Err(), context.Canceled): // A caller who left is no failure.
			k.retry = k.now().Add(failedFetchRetry)
		}
	}()
	keys, err = k.fetch(ctx)
}

func (k *HTTPKeys) fetch(ctx context.Context) (map[string]*rsa.PublicKey, error) {
	url := k.URL
	if url == "" {
		url = GoogleCertsURL
	}
	client := k.Client
	if client == nil {
		client = &http.Client{Timeout: domain.ProviderTimeout}
	}
	local := *client
	local.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return errors.New("googlepush: redirects refused") }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, domain.ErrUnavailable
	}
	res, err := local.Do(req)
	if err != nil {
		return nil, domain.ErrUnavailable
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if err != nil || res.StatusCode != http.StatusOK {
		return nil, domain.ErrUnavailable
	}
	var set struct {
		Keys []struct {
			Kty string `json:"kty"`
			Alg string `json:"alg"`
			Use string `json:"use"`
			Kid string `json:"kid"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if json.Unmarshal(raw, &set) != nil {
		return nil, domain.ErrUnavailable
	}
	keys := map[string]*rsa.PublicKey{}
	for _, jwk := range set.Keys {
		if jwk.Kty != "RSA" || jwk.Kid == "" || (jwk.Alg != "" && jwk.Alg != "RS256") || (jwk.Use != "" && jwk.Use != "sig") {
			continue
		}
		n, errN := base64.RawURLEncoding.DecodeString(jwk.N)
		e, errE := base64.RawURLEncoding.DecodeString(jwk.E)
		if errN != nil || errE != nil || len(e) == 0 || len(e) > 4 {
			continue
		}
		exponent := 0
		for _, b := range e {
			exponent = exponent<<8 | int(b)
		}
		key := &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: exponent}
		if key.N.BitLen() < 2048 || exponent < 3 {
			continue
		}
		keys[jwk.Kid] = key
	}
	if len(keys) == 0 {
		return nil, domain.ErrUnavailable
	}
	return keys, nil
}
