// Package googleauth mints Google OAuth access tokens from a service account
// JSON key with the JWT bearer grant (RFC 7523). Only the key's email, key
// ID, project ID and RSA private key are read; the token endpoint is pinned
// rather than taken from the file.
package googleauth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// TokenURI is Google's OAuth token endpoint.
const TokenURI = "https://oauth2.googleapis.com/token"

const (
	assertionTimeout = time.Hour
	maxTokenBytes    = 4096
	// failedExchangeRetry stays short: a paying user may be waiting.
	failedExchangeRetry = 10 * time.Second
)

var (
	// ErrInvalidKey reports a key file that is not a usable service account key.
	ErrInvalidKey = errors.New("googleauth: invalid service account key")
	// ErrUnavailable reports a failed or malformed token exchange.
	ErrUnavailable = errors.New("googleauth: access token unavailable")

	projectPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{4,28}[a-z0-9]$`)
)

// ServiceAccount caches one bearer token for one OAuth scope.
type ServiceAccount struct {
	email, keyID, projectID, scope string
	key                            *rsa.PrivateKey
	http                           *http.Client
	Now                            func() time.Time
	// TokenURI overrides the pinned endpoint in tests.
	TokenURI string

	mu      sync.Mutex
	token   string
	expires time.Time
	retry   time.Time     // No exchange before this, after a failed one.
	loading chan struct{} // Closed when the exchange in flight ends.
}

// New parses a service account JSON key for scope. A nil client gets a
// plain one; timeout caps every request and redirects are refused.
func New(keyJSON []byte, scope string, client *http.Client, timeout time.Duration) (*ServiceAccount, error) {
	var file struct {
		Type         string `json:"type"`
		ProjectID    string `json:"project_id"`
		ClientEmail  string `json:"client_email"`
		PrivateKeyID string `json:"private_key_id"`
		PrivateKey   string `json:"private_key"`
	}
	if scope == "" || json.Unmarshal(keyJSON, &file) != nil || file.Type != "service_account" || !strings.HasSuffix(file.ClientEmail, ".gserviceaccount.com") || len(file.PrivateKeyID) > 128 {
		return nil, ErrInvalidKey
	}
	if file.ProjectID != "" && !projectPattern.MatchString(file.ProjectID) {
		return nil, ErrInvalidKey
	}
	block, _ := pem.Decode([]byte(file.PrivateKey))
	if block == nil {
		return nil, ErrInvalidKey
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, ErrInvalidKey
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok || key.N.BitLen() < 2048 {
		return nil, ErrInvalidKey
	}
	local := http.Client{Timeout: timeout}
	if client != nil {
		local = *client
		if local.Timeout == 0 || local.Timeout > timeout {
			local.Timeout = timeout
		}
	}
	local.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return errors.New("googleauth: redirects refused") }
	return &ServiceAccount{
		email: file.ClientEmail, keyID: file.PrivateKeyID, projectID: file.ProjectID, scope: scope,
		key: key, http: &local, Now: time.Now, TokenURI: TokenURI,
	}, nil
}

// ProjectID is the key's Google Cloud project, empty when the file has none.
func (s *ServiceAccount) ProjectID() string { return s.projectID }

// HTTPClient is the bounded client the token exchange uses, for callers that
// talk to the API the token is for.
func (s *ServiceAccount) HTTPClient() *http.Client { return s.http }

func validToken(token string) bool {
	if token == "" || len(token) > maxTokenBytes {
		return false
	}
	for _, c := range token {
		if c <= 32 || c > 126 {
			return false
		}
	}
	return true
}

// AccessToken returns a cached bearer token, refreshing it a minute early.
// One caller exchanges; the others wait only while their own request lasts.
// In that last minute the old token serves whoever cannot get a new one.
func (s *ServiceAccount) AccessToken(ctx context.Context) (string, error) {
	for {
		s.mu.Lock()
		now, token := s.Now(), s.token
		failed, loading := now.Before(s.retry), s.loading
		switch {
		case now.Add(time.Minute).Before(s.expires), now.Before(s.expires) && (failed || loading != nil):
			s.mu.Unlock()
			return token, nil
		case failed:
			s.mu.Unlock()
			return "", ErrUnavailable
		case loading == nil:
			s.loading = make(chan struct{})
			s.mu.Unlock()
			s.refresh(ctx)
		default:
			s.mu.Unlock()
			select {
			case <-loading:
			case <-ctx.Done():
			}
		}
		if ctx.Err() != nil {
			return "", ErrUnavailable
		}
	}
}

func (s *ServiceAccount) refresh(ctx context.Context) {
	var token string
	var expires time.Time
	err := ErrUnavailable // What a panic in the exchange leaves behind.
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		close(s.loading)
		s.loading = nil
		switch {
		case err == nil:
			s.token, s.expires = token, expires
		case !errors.Is(ctx.Err(), context.Canceled): // A caller who left is no failure.
			s.retry = s.Now().Add(failedExchangeRetry)
		}
	}()
	token, expires, err = s.exchange(ctx)
}

func (s *ServiceAccount) exchange(ctx context.Context) (string, time.Time, error) {
	now := s.Now()
	header := map[string]string{"alg": "RS256", "typ": "JWT"}
	if s.keyID != "" {
		header["kid"] = s.keyID
	}
	rawHeader, _ := json.Marshal(header)
	rawClaims, _ := json.Marshal(map[string]any{
		"iss": s.email, "scope": s.scope, "aud": TokenURI,
		"iat": now.Unix(), "exp": now.Add(assertionTimeout).Unix(),
	})
	input := base64.RawURLEncoding.EncodeToString(rawHeader) + "." + base64.RawURLEncoding.EncodeToString(rawClaims)
	digest := sha256.Sum256([]byte(input))
	signature, err := rsa.SignPKCS1v15(rand.Reader, s.key, crypto.SHA256, digest[:])
	if err != nil {
		return "", time.Time{}, ErrUnavailable
	}
	form := url.Values{
		"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"},
		"assertion":  {input + "." + base64.RawURLEncoding.EncodeToString(signature)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.TokenURI, strings.NewReader(form.Encode()))
	if err != nil {
		return "", time.Time{}, ErrUnavailable
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := s.http.Do(req)
	if err != nil {
		return "", time.Time{}, ErrUnavailable
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 16<<10))
	if err != nil || res.StatusCode != http.StatusOK {
		return "", time.Time{}, ErrUnavailable
	}
	var body struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if json.Unmarshal(raw, &body) != nil || !validToken(body.AccessToken) || !strings.EqualFold(body.TokenType, "Bearer") || body.ExpiresIn < 120 || body.ExpiresIn > 7200 {
		return "", time.Time{}, ErrUnavailable
	}
	return body.AccessToken, now.Add(time.Duration(body.ExpiresIn) * time.Second), nil
}
