package googleauth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func keyJSON(t *testing.T, key *rsa.PrivateKey, project string) []byte {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]string{
		"type": "service_account", "project_id": project,
		"client_email":   "push@synthetic-project.iam.gserviceaccount.com",
		"private_key_id": "synthetic-key-id", "token_uri": "https://attacker.invalid/token",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
	})
	return raw
}

func TestAccessTokenAsksForTheGivenScopeAtThePinnedAudience(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_ = r.ParseForm()
		parts := strings.Split(r.PostForm.Get("assertion"), ".")
		if len(parts) != 3 {
			t.Fatalf("assertion = %q", r.PostForm.Get("assertion"))
		}
		raw, _ := base64.RawURLEncoding.DecodeString(parts[1])
		var claims map[string]any
		_ = json.Unmarshal(raw, &claims)
		if claims["scope"] != "https://www.googleapis.com/auth/firebase.messaging" || claims["aud"] != TokenURI {
			t.Errorf("claims = %v", claims)
		}
		_, _ = w.Write([]byte(`{"access_token":"synthetic-token","token_type":"Bearer","expires_in":3600}`))
	}))
	defer server.Close()
	account, err := New(keyJSON(t, key, "abastevo-push"), "https://www.googleapis.com/auth/firebase.messaging", server.Client(), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if account.ProjectID() != "abastevo-push" {
		t.Errorf("project = %q", account.ProjectID())
	}
	account.TokenURI = server.URL
	for i := 0; i < 2; i++ {
		if token, err := account.AccessToken(context.Background()); err != nil || token != "synthetic-token" {
			t.Fatalf("token = %q, %v", token, err)
		}
	}
	if calls != 1 {
		t.Errorf("token endpoint calls = %d, want 1 (cached)", calls)
	}
}

func TestNewRefusesUnusableKeysAndScopes(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	small, _ := rsa.GenerateKey(rand.Reader, 1024)
	for name, c := range map[string]struct {
		raw   []byte
		scope string
	}{
		"no scope":        {keyJSON(t, key, "abastevo-push"), ""},
		"bad project":     {keyJSON(t, key, "Bad Project!"), "s"},
		"short key":       {keyJSON(t, small, "abastevo-push"), "s"},
		"user credential": {[]byte(`{"type":"authorized_user"}`), "s"},
		"not json":        {[]byte(`nope`), "s"},
	} {
		if _, err := New(c.raw, c.scope, nil, time.Second); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if account, err := New(keyJSON(t, key, ""), "s", nil, time.Second); err != nil || account.ProjectID() != "" {
		t.Errorf("a key without project_id must still load: %v", err)
	}
}

func TestAccessTokenRefusesRedirectsAndBadReplies(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	for _, handler := range []http.HandlerFunc{
		func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://attacker.invalid/"+url.PathEscape("token"), http.StatusFound)
		},
		func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"access_token":"has space","token_type":"Bearer","expires_in":3600}`))
		},
		func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"access_token":"ok","token_type":"Bearer","expires_in":60}`))
		},
	} {
		server := httptest.NewServer(handler)
		account, _ := New(keyJSON(t, key, "abastevo-push"), "s", server.Client(), time.Second)
		account.TokenURI = server.URL
		if _, err := account.AccessToken(context.Background()); !errors.Is(err, ErrUnavailable) {
			t.Errorf("err = %v", err)
		}
		server.Close()
	}
}

// tokenServer is the token endpoint without a network.
type tokenServer func(*http.Request) (*http.Response, error)

func (s tokenServer) RoundTrip(r *http.Request) (*http.Response, error) { return s(r) }

func testAccount(t *testing.T, server tokenServer) *ServiceAccount {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	account, err := New(keyJSON(t, key, "abastevo-push"), "s", &http.Client{Transport: server}, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return account
}

// While Google hangs, a caller whose request ended does not stay in line.
func TestAccessTokenCallerWhoLeftDoesNotWait(t *testing.T) {
	asked, release := make(chan struct{}), make(chan struct{})
	ask := sync.OnceFunc(func() { close(asked) })
	account := testAccount(t, func(*http.Request) (*http.Response, error) {
		ask()
		<-release
		return nil, errors.New("connection reset")
	})
	first := make(chan error, 1)
	go func() { _, err := account.AccessToken(context.Background()); first <- err }()
	<-asked
	gone, leave := context.WithCancel(context.Background())
	leave()
	second := make(chan error, 1)
	go func() { _, err := account.AccessToken(gone); second <- err }()
	select {
	case err := <-second:
		if !errors.Is(err, ErrUnavailable) {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Error("a cancelled caller waits for the request of another one")
	}
	close(release)
	if err := <-first; !errors.Is(err, ErrUnavailable) {
		t.Error(err)
	}
}

// A failed exchange is not repeated for ten seconds, and a token in its last
// minute still serves meanwhile. A token past its life never does.
func TestAccessTokenRemembersAFailureAndUsesATokenUntilItEnds(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	calls, status := 0, http.StatusOK
	account := testAccount(t, func(*http.Request) (*http.Response, error) {
		calls++
		body := `{"access_token":"synthetic-token","token_type":"Bearer","expires_in":3600}`
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	account.Now = func() time.Time { return now }
	expect := func(when string, want error, requests int) {
		t.Helper()
		if token, err := account.AccessToken(context.Background()); !errors.Is(err, want) || (err == nil) != (token != "") || calls != requests {
			t.Errorf("%s: %q, %v after %d requests, want %v after %d", when, token, err, calls, want, requests)
		}
	}
	expect("first", nil, 1)
	status = http.StatusServiceUnavailable
	now = now.Add(time.Hour - 30*time.Second)
	expect("last minute, Google down", nil, 2)
	expect("remembered failure", nil, 2)
	now = now.Add(30 * time.Second)
	expect("ended", ErrUnavailable, 3)
	expect("remembered failure without a token", ErrUnavailable, 3)
	status = http.StatusOK
	now = now.Add(10 * time.Second)
	expect("back", nil, 4)
}
