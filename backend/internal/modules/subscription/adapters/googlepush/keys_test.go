package googlepush

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
)

func TestHTTPKeysCachesAndBoundsRefetch(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{
			map[string]string{"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "k1",
				"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
				"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes())},
			map[string]string{"kty": "EC", "kid": "ec"},
		}})
	}))
	defer server.Close()
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	keys := &HTTPKeys{URL: server.URL, Client: server.Client(), Now: func() time.Time { return now }}
	got, err := keys.Key(context.Background(), "k1")
	if err != nil || got.N.Cmp(key.N) != 0 || got.E != key.E {
		t.Fatalf("key %v", err)
	}
	if _, err = keys.Key(context.Background(), "k1"); err != nil || calls != 1 {
		t.Fatalf("cache miss: %d %v", calls, err)
	}
	if _, err = keys.Key(context.Background(), "unknown"); !errors.Is(err, domain.ErrUnauthorized) || calls != 1 {
		t.Fatalf("unknown kid must not refetch within a minute: %d %v", calls, err)
	}
	now = now.Add(2 * time.Minute)
	if _, err = keys.Key(context.Background(), "ec"); !errors.Is(err, domain.ErrUnauthorized) || calls != 2 {
		t.Fatalf("non-RSA key accepted or not refreshed: %d %v", calls, err)
	}
	now = now.Add(2 * time.Hour)
	if _, err = keys.Key(context.Background(), "k1"); err != nil || calls != 3 {
		t.Fatalf("expired cache not refreshed: %d %v", calls, err)
	}
}

func TestHTTPKeysOutageIsUnavailable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) }))
	defer server.Close()
	keys := &HTTPKeys{URL: server.URL, Client: server.Client()}
	if _, err := keys.Key(context.Background(), "k1"); !errors.Is(err, domain.ErrUnavailable) {
		t.Fatalf("got %v", err)
	}
}

// google is the key server without a network.
type google func(*http.Request) (*http.Response, error)

func (g google) RoundTrip(r *http.Request) (*http.Response, error) { return g(r) }

func keySet(t *testing.T, kid string) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{"keys": []any{map[string]string{"kty": "RSA", "kid": kid,
		"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": "AQAB"}}})
	return string(raw)
}

func answer(status int, body string) (*http.Response, error) {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

// While Google hangs, a caller whose request ended does not stay in line.
func TestHTTPKeysCallerWhoLeftDoesNotWait(t *testing.T) {
	asked, release := make(chan struct{}), make(chan struct{})
	ask := sync.OnceFunc(func() { close(asked) })
	keys := &HTTPKeys{Client: &http.Client{Transport: google(func(*http.Request) (*http.Response, error) {
		ask()
		<-release
		return nil, errors.New("connection reset")
	})}}
	first := make(chan error, 1)
	go func() { _, err := keys.Key(context.Background(), "k1"); first <- err }()
	<-asked
	gone, leave := context.WithCancel(context.Background())
	leave()
	second := make(chan error, 1)
	go func() { _, err := keys.Key(gone, "k1"); second <- err }()
	select {
	case err := <-second:
		if !errors.Is(err, domain.ErrUnavailable) {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Error("a cancelled caller waits for the request of another one")
	}
	close(release)
	if err := <-first; !errors.Is(err, domain.ErrUnavailable) {
		t.Error(err)
	}
}

// A failure is remembered for ten seconds. Known keys stay in use for six
// hours past their life meanwhile, so an outage at Google does not refuse
// every callback; a key that Google withdrew stops with the next good answer.
func TestHTTPKeysOutageUsesKnownKeysForABoundedTime(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	calls, status, body := 0, http.StatusOK, keySet(t, "k1")
	keys := &HTTPKeys{Now: func() time.Time { return now }, Client: &http.Client{Transport: google(func(*http.Request) (*http.Response, error) {
		calls++
		return answer(status, body)
	})}}
	expect := func(when, kid string, want error, requests int) {
		t.Helper()
		if key, err := keys.Key(context.Background(), kid); !errors.Is(err, want) || (err == nil) != (key != nil) || calls != requests {
			t.Errorf("%s: %v after %d requests, want %v after %d", when, err, calls, want, requests)
		}
	}
	expect("first", "k1", nil, 1)
	status = http.StatusServiceUnavailable
	now = now.Add(time.Hour)
	expect("expired, Google down", "k1", nil, 2)
	expect("remembered failure", "k1", nil, 2)
	expect("unknown key", "k2", domain.ErrUnavailable, 2)
	now = now.Add(10 * time.Second)
	expect("asked again", "k2", domain.ErrUnavailable, 3)
	now = now.Add(6 * time.Hour)
	expect("too old", "k1", domain.ErrUnavailable, 4)

	status, body = http.StatusOK, keySet(t, "k3")
	now = now.Add(10 * time.Second)
	expect("withdrawn", "k1", domain.ErrUnauthorized, 5)
	expect("back", "k3", nil, 5)
}

// Google that hangs is no better than Google that refuses: the caller whose
// refresh timed out also goes on with the key it knows.
func TestHTTPKeysCallerThatRefreshedUsesTheKnownKeyWhenGoogleHangs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hang, body := false, keySet(t, "k1")
		keys := &HTTPKeys{Client: &http.Client{Transport: google(func(r *http.Request) (*http.Response, error) {
			if hang {
				<-r.Context().Done()
				return nil, r.Context().Err()
			}
			return answer(http.StatusOK, body)
		})}}
		// Verify gives each callback this long for the key.
		ask := func(kid string) error {
			ctx, cancel := context.WithTimeout(t.Context(), domain.ProviderTimeout)
			defer cancel()
			_, err := keys.Key(ctx, kid)
			return err
		}
		if err := ask("k1"); err != nil {
			t.Fatal(err)
		}
		hang = true
		time.Sleep(time.Hour)
		if err := ask("k1"); err != nil {
			t.Error("a known key was refused:", err)
		}
		if err := ask("k2"); !errors.Is(err, domain.ErrUnavailable) {
			t.Error("unknown key:", err)
		}
		time.Sleep(keysGrace)
		if err := ask("k1"); !errors.Is(err, domain.ErrUnavailable) {
			t.Error("a key past its grace:", err)
		}
	})
}
