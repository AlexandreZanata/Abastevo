package admob

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"
)

// DefaultKeysURL is Google's AdMob SSV key server.
const DefaultKeysURL = "https://www.gstatic.com/admob/reward/verifier-keys.json"

const (
	// keysTTL stays under Google's 24-hour limit for cached keys.
	keysTTL = 12 * time.Hour
	// unknownKeyRefresh bounds refetches caused by an unknown key ID, so a
	// stream of forged IDs cannot make the API hammer the key server.
	unknownKeyRefresh = time.Minute
	failedFetchRetry  = 10 * time.Second
	maxKeysBody       = 64 << 10
)

// HTTPKeys fetches and caches the verifier keys.
type HTTPKeys struct {
	URL    string
	Client *http.Client
	Clock  func() time.Time

	mu        sync.Mutex
	keys      map[int64]*ecdsa.PublicKey
	fetchedAt time.Time
	triedAt   time.Time
}

var _ KeySource = (*HTTPKeys)(nil)

func (h *HTTPKeys) now() time.Time {
	if h.Clock != nil {
		return h.Clock()
	}
	return time.Now()
}

// Key returns the key of id from the cache. A cache older than its TTL is
// refetched; an unknown ID refetches at most once a minute, and a failed
// fetch is not retried for ten seconds, so forged callbacks cannot make the
// API hammer the key server.
func (h *HTTPKeys) Key(ctx context.Context, id int64) (*ecdsa.PublicKey, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.now()
	stale := h.keys == nil || now.Sub(h.fetchedAt) >= keysTTL
	if key, known := h.keys[id]; known && !stale {
		return key, nil
	}
	gap := unknownKeyRefresh
	if stale {
		gap = failedFetchRetry
	}
	if h.triedAt.IsZero() || now.Sub(h.triedAt) >= gap {
		h.triedAt = now
		keys, err := h.fetch(ctx)
		if err == nil {
			h.keys, h.fetchedAt, stale = keys, now, false
		} else if stale {
			h.keys = nil
		}
	}
	if stale {
		return nil, errors.New("admob: verifier keys unavailable")
	}
	key, known := h.keys[id]
	if !known {
		return nil, ErrUnknownKey
	}
	return key, nil
}

type keyList struct {
	Keys []struct {
		KeyID  json.Number `json:"keyId"`
		Base64 string      `json:"base64"`
	} `json:"keys"`
}

func (h *HTTPKeys) fetch(ctx context.Context) (map[int64]*ecdsa.PublicKey, error) {
	if h.URL == "" || h.Client == nil {
		return nil, errors.New("admob: key server not configured")
	}
	// Every callback uses the keys, so a caller who leaves does not end this.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	res, err := h.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New("admob: key server status " + res.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxKeysBody+1))
	if err != nil || len(raw) > maxKeysBody {
		return nil, errors.New("admob: key list unreadable")
	}
	var list keyList
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, errors.New("admob: key list invalid")
	}
	keys := make(map[int64]*ecdsa.PublicKey, len(list.Keys))
	for _, entry := range list.Keys {
		id, err := entry.KeyID.Int64()
		if err != nil {
			return nil, errors.New("admob: key id invalid")
		}
		der, err := base64.StdEncoding.DecodeString(entry.Base64)
		if err != nil {
			return nil, errors.New("admob: key encoding invalid")
		}
		parsed, err := x509.ParsePKIXPublicKey(der)
		if err != nil {
			return nil, errors.New("admob: key invalid")
		}
		key, ok := parsed.(*ecdsa.PublicKey)
		if !ok || key.Curve != elliptic.P256() {
			return nil, errors.New("admob: key is not ECDSA P-256")
		}
		keys[id] = key
	}
	if len(keys) == 0 {
		return nil, errors.New("admob: key list empty")
	}
	return keys, nil
}
