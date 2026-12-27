package admob

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/application"
)

type staticKeys map[int64]*ecdsa.PublicKey

func (s staticKeys) Key(_ context.Context, id int64) (*ecdsa.PublicKey, error) {
	if key, ok := s[id]; ok {
		return key, nil
	}
	return nil, ErrUnknownKey
}

type failingKeys struct{}

func (failingKeys) Key(context.Context, int64) (*ecdsa.PublicKey, error) {
	return nil, errors.New("down")
}

func newKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// sign builds a callback the way AdMob sends it: parameters in alphabetical
// order, then signature and key_id last.
func sign(t *testing.T, key *ecdsa.PrivateKey, keyID int64, content string) string {
	t.Helper()
	digest := sha256.Sum256([]byte(content))
	sig, err := ecdsa.SignASN1(rand.Reader, key, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return content + "&signature=" + base64.RawURLEncoding.EncodeToString(sig) + fmt.Sprintf("&key_id=%d", keyID)
}

const callbackContent = "ad_network=5450213213286189855&ad_unit=1234567890&custom_data=66666666-6666-4666-8666-666666666666" +
	"&reward_amount=1&reward_item=Premium&timestamp=1766156400000&transaction_id=123456789abcdef"

func TestVerifyAcceptsGoogleSignedCallbacks(t *testing.T) {
	key := newKey(t)
	v := Verifier{Keys: staticKeys{3335741209: &key.PublicKey}}
	got, err := v.Verify(context.Background(), sign(t, key, 3335741209, callbackContent))
	if err != nil {
		t.Fatal(err)
	}
	if got.AdUnit != "1234567890" || got.CustomData != "66666666-6666-4666-8666-666666666666" || got.TransactionID != "123456789abcdef" {
		t.Fatalf("fields: %+v", got)
	}
	// Custom data arrives percent-escaped and is decoded only after the check.
	escaped := strings.Replace(callbackContent, "custom_data=66666666-6666-4666-8666-666666666666", "custom_data=a%2Fb%20c", 1)
	got, err = v.Verify(context.Background(), sign(t, key, 3335741209, escaped))
	if err != nil || got.CustomData != "a/b c" {
		t.Fatalf("escaped custom data: %+v %v", got, err)
	}
	// Padded base64 is accepted too.
	digest := sha256.Sum256([]byte(callbackContent))
	sig, _ := ecdsa.SignASN1(rand.Reader, key, digest[:])
	padded := callbackContent + "&signature=" + base64.URLEncoding.EncodeToString(sig) + "&key_id=3335741209"
	if _, err := v.Verify(context.Background(), padded); err != nil {
		t.Fatalf("padded signature: %v", err)
	}
}

func TestVerifyRefusesTamperingAndMalformedCallbacks(t *testing.T) {
	key, other := newKey(t), newKey(t)
	v := Verifier{Keys: staticKeys{1: &key.PublicKey, 2: &other.PublicKey}}
	good := sign(t, key, 1, callbackContent)
	cases := map[string]struct {
		query string
		want  error
	}{
		"changed transaction": {strings.Replace(good, "transaction_id=123456789abcdef", "transaction_id=123456789abcdee", 1), app.ErrAdSignature},
		"changed ticket":      {strings.Replace(good, "custom_data=6666", "custom_data=7666", 1), app.ErrAdSignature},
		"reordered":           {strings.Replace(good, "ad_network=5450213213286189855&ad_unit=1234567890", "ad_unit=1234567890&ad_network=5450213213286189855", 1), app.ErrAdSignature},
		"other key id":        {strings.Replace(good, "&key_id=1", "&key_id=2", 1), app.ErrAdSignature},
		"unknown key id":      {strings.Replace(good, "&key_id=1", "&key_id=9", 1), app.ErrAdSignature},
		"no signature":        {callbackContent + "&key_id=1", app.ErrAdMalformed},
		"key id not last":     {good + "&extra=1", app.ErrAdMalformed},
		"key id not numeric":  {strings.Replace(good, "&key_id=1", "&key_id=1a", 1), app.ErrAdMalformed},
		"two signatures":      {strings.Replace(good, "&key_id=1", "&signature=AAAA&key_id=1", 1), app.ErrAdMalformed},
		"signature first":     {"signature=AAAA&key_id=1", app.ErrAdMalformed},
		"empty":               {"", app.ErrAdMalformed},
		"oversized":           {sign(t, key, 1, callbackContent+"&custom_data2="+strings.Repeat("a", MaxQueryBytes)), app.ErrAdMalformed},
		"bad base64":          {callbackContent + "&signature=!!!!!!!!!!&key_id=1", app.ErrAdMalformed},
	}
	for name, c := range cases {
		if _, err := v.Verify(context.Background(), c.query); !errors.Is(err, c.want) {
			t.Fatalf("%s: got %v want %v", name, err, c.want)
		}
	}
	// A signed callback with a repeated parameter or no ad unit is malformed.
	for name, content := range map[string]string{
		"repeated":   callbackContent + "&transaction_id=other",
		"no ad unit": strings.Replace(callbackContent, "ad_unit=1234567890&", "", 1),
	} {
		if _, err := v.Verify(context.Background(), sign(t, key, 1, content)); !errors.Is(err, app.ErrAdMalformed) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := (Verifier{Keys: failingKeys{}}).Verify(context.Background(), good); !errors.Is(err, app.ErrAdKeys) {
		t.Fatalf("key server down must be unavailable, not a bad signature: %v", err)
	}
	if _, err := (Verifier{}).Verify(context.Background(), good); !errors.Is(err, app.ErrAdKeys) {
		t.Fatalf("no key source: %v", err)
	}
}

func keyJSON(t *testing.T, entries map[int64]any) []byte {
	t.Helper()
	type entry struct {
		KeyID  int64  `json:"keyId"`
		PEM    string `json:"pem"`
		Base64 string `json:"base64"`
	}
	list := struct {
		Keys []entry `json:"keys"`
	}{}
	for id, pub := range entries {
		der, err := x509.MarshalPKIXPublicKey(pub)
		if err != nil {
			t.Fatal(err)
		}
		list.Keys = append(list.Keys, entry{KeyID: id, PEM: "-----BEGIN PUBLIC KEY-----", Base64: base64.StdEncoding.EncodeToString(der)})
	}
	raw, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestHTTPKeysCachesAndBoundsRefetches(t *testing.T) {
	key := newKey(t)
	var body atomic.Value
	body.Store(keyJSON(t, map[int64]any{3335741209: &key.PublicKey}))
	var fetches, status atomic.Int32
	status.Store(http.StatusOK)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fetches.Add(1)
		w.WriteHeader(int(status.Load()))
		_, _ = w.Write(body.Load().([]byte))
	}))
	defer server.Close()
	now := time.Date(2026, 12, 19, 15, 0, 0, 0, time.UTC)
	keys := &HTTPKeys{URL: server.URL, Client: server.Client(), Clock: func() time.Time { return now }}
	ctx := context.Background()

	if got, err := keys.Key(ctx, 3335741209); err != nil || !got.Equal(&key.PublicKey) || fetches.Load() != 1 {
		t.Fatalf("first fetch: %v %d", err, fetches.Load())
	}
	if _, err := keys.Key(ctx, 3335741209); err != nil || fetches.Load() != 1 {
		t.Fatal("a fresh cache must not refetch")
	}
	// An unknown ID refetches at most once a minute.
	for range 5 {
		if _, err := keys.Key(ctx, 42); !errors.Is(err, ErrUnknownKey) {
			t.Fatalf("unknown key: %v", err)
		}
	}
	if fetches.Load() != 1 {
		t.Fatalf("unknown IDs refetched within a minute: %d", fetches.Load())
	}
	rotated := newKey(t)
	body.Store(keyJSON(t, map[int64]any{3335741209: &key.PublicKey, 42: &rotated.PublicKey}))
	now = now.Add(time.Minute)
	if got, err := keys.Key(ctx, 42); err != nil || !got.Equal(&rotated.PublicKey) || fetches.Load() != 2 {
		t.Fatalf("rotated key: %v %d", err, fetches.Load())
	}
	// The cache never outlives Google's 24-hour limit; a failing refetch of a
	// stale cache drops it and is retried only after ten seconds.
	now = now.Add(keysTTL)
	status.Store(http.StatusServiceUnavailable)
	if _, err := keys.Key(ctx, 3335741209); err == nil || errors.Is(err, ErrUnknownKey) {
		t.Fatalf("stale cache must fail as unavailable: %v", err)
	}
	if _, err := keys.Key(ctx, 3335741209); err == nil || fetches.Load() != 3 {
		t.Fatalf("failed fetch retried at once: %d", fetches.Load())
	}
	status.Store(http.StatusOK)
	now = now.Add(failedFetchRetry)
	if _, err := keys.Key(ctx, 3335741209); err != nil || fetches.Load() != 4 {
		t.Fatalf("recovery: %v %d", err, fetches.Load())
	}
}

// The cached keys serve every callback, so a caller who left does not fail the
// fetch for the next one.
func TestHTTPKeysServeTheNextCallerAfterOneLeft(t *testing.T) {
	key := newKey(t)
	body := keyJSON(t, map[int64]any{7: &key.PublicKey})
	var fetches atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fetches.Add(1)
		_, _ = w.Write(body)
	}))
	defer server.Close()
	keys := &HTTPKeys{URL: server.URL, Client: server.Client()}
	gone, leave := context.WithCancel(t.Context())
	leave()
	_, _ = keys.Key(gone, 7)
	if got, err := keys.Key(t.Context(), 7); err != nil || !got.Equal(&key.PublicKey) || fetches.Load() != 1 {
		t.Fatalf("next caller: %v, fetches = %d", err, fetches.Load())
	}
}

func TestHTTPKeysRefusesKeysThatAreNotP256(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	p384, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string][]byte{
		"rsa":       keyJSON(t, map[int64]any{1: &rsaKey.PublicKey}),
		"p384":      keyJSON(t, map[int64]any{1: &p384.PublicKey}),
		"empty":     []byte(`{"keys":[]}`),
		"not json":  []byte(`keys`),
		"oversized": []byte(`{"keys":[],"pad":"` + strings.Repeat("a", maxKeysBody) + `"}`),
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
		keys := &HTTPKeys{URL: server.URL, Client: server.Client()}
		if _, err := keys.Key(context.Background(), 1); err == nil {
			t.Fatalf("%s: accepted", name)
		}
		server.Close()
	}
}

func TestVerifierWithFetchedKeysEndToEnd(t *testing.T) {
	key := newKey(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(keyJSON(t, map[int64]any{7: &key.PublicKey}))
	}))
	defer server.Close()
	v := Verifier{Keys: &HTTPKeys{URL: server.URL, Client: server.Client()}}
	if _, err := v.Verify(context.Background(), sign(t, key, 7, callbackContent)); err != nil {
		t.Fatal(err)
	}
}
