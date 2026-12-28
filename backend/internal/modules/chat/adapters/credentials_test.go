package adapters

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/chat/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/chat/domain"
)

func TestConfidentialClientsRequireProofAtExchangeAndRevocation(t *testing.T) {
	for _, method := range []string{domain.SecretPost, domain.SecretBasic} {
		t.Run(method, func(t *testing.T) {
			const origin = "https://chat.invalid"
			const verifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
			client := domain.Client{ID: "synthetic", Name: "Synthetic", Redirect: "https://client.invalid/cb", Method: method}
			secret := rand.Text() + rand.Text()
			sum := sha256.Sum256([]byte(secret))
			d := domain.ClientDigest{ID: client.ID, SHA256: hex.EncodeToString(sum[:])}
			registry, ok := domain.NewRegistry(origin, []domain.Client{client}, []domain.ClientDigest{d})
			if !ok {
				t.Fatal("bad fixture")
			}
			s := &server{Config: Config{Origin: origin, Audit: slog.New(slog.NewTextHandler(io.Discard, nil))},
				slots: make(chan struct{}, 8), registry: registry,
				ledger: app.New(time.Now, func(context.Context, app.Proof) bool { return true })}
			p := app.Proof{Owner: "synthetic", Expires: time.Now().Add(time.Minute).Unix()}
			s.ledger.Open("test", p)
			id := s.ledger.Preview("test", p, domain.Request{Client: client, Scope: domain.Read, Challenge: "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"})
			_, code, ok := s.ledger.Decide("test", p, id, true, false)
			if !ok || code == "" {
				t.Fatal("no consent")
			}
			post := func(path, auth, credential string, params url.Values, expected int) string {
				t.Helper()
				if auth != domain.SecretBasic || credential == "mixed" {
					params.Set("client_id", client.ID)
				}
				if auth == domain.SecretPost || credential == "mixed" {
					params.Set("client_secret", credential)
				}
				r := httptest.NewRequest(http.MethodPost, origin+path, strings.NewReader(params.Encode()))
				r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				if auth == domain.SecretBasic {
					r.SetBasicAuth(client.ID, credential)
				}
				w := httptest.NewRecorder()
				s.ServeHTTP(w, r)
				if w.Code != expected || expected == 401 && !strings.HasPrefix(w.Header().Get("WWW-Authenticate"), "Basic ") ||
					strings.Contains(w.Body.String(), secret) || strings.Contains(w.Body.String(), d.SHA256) {
					t.Fatalf("%s via %s returned %d, want %d", path, auth, w.Code, expected)
				}
				var response app.Token
				if path == "/token" && expected == 200 {
					if json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Token == "" || response.Scope != domain.Read {
						t.Fatal("unexpected grant")
					}
				}
				return response.Token
			}
			exchange := func() url.Values {
				return url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {client.Redirect}, "resource": {origin + "/mcp"}, "code_verifier": {verifier}}
			}
			post("/token", domain.Public, "", exchange(), 400)
			post("/token", domain.SecretPost, secret+"x", exchange(), 400)
			post("/token", domain.SecretBasic, secret+"x", exchange(), 401)
			post("/token", domain.SecretBasic, "mixed", exchange(), 401)
			if method == domain.SecretPost {
				post("/token", domain.SecretBasic, secret, exchange(), 401)
			} else {
				post("/token", domain.SecretPost, secret, exchange(), 400)
			}
			for k, v := range map[string]string{"code_verifier": strings.Repeat("x", 64), "resource": origin, "redirect_uri": client.Redirect + "/", "grant_type": "refresh_token", "extra": "x"} {
				form := exchange()
				form.Set(k, v)
				post("/token", method, secret, form, 400)
			}
			form := exchange()
			form.Add("code", code)
			post("/token", method, secret, form, 400)
			token := post("/token", method, secret, exchange(), 200)
			post("/revoke", domain.Public, "", url.Values{"token": {token}}, 400)
			if _, ok := s.ledger.Access(t.Context(), token); !ok {
				t.Fatal("unauthenticated revocation succeeded")
			}
			post("/revoke", method, secret, url.Values{"token": {token}, "token_type_hint": {"access_token"}}, 200)
			if _, ok := s.ledger.Access(t.Context(), token); ok {
				t.Fatal("token still live")
			}
		})
	}
}
