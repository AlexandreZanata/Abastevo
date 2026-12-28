// Package adapters exposes the isolated chat plane. No general API router
// or credential forwarding lives on the OAuth origin.
package adapters

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/chat/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/chat/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

type Accounts interface {
	Login(context.Context, string) (app.Proof, error)
	Live(context.Context, app.Proof) bool
	Logout(context.Context, app.Proof) error
}

type Config struct {
	Origin   string
	Clients  []domain.Client
	Digests  []domain.ClientDigest
	Portal   fs.FS
	Accounts Accounts
	Price    func(context.Context, domain.Query) (domain.Quote, error)
	Audit    *slog.Logger
	Ready    func(context.Context) error
}

type server struct {
	Config
	registry         domain.Registry
	listed           []domain.Client
	ledger           *app.Service
	probe            sync.Mutex
	mu               sync.Mutex
	challenges       map[string]challenge
	window           time.Time
	requests, logins int
	slots            chan struct{}
}

func New(c Config) http.Handler {
	registry, valid := domain.NewRegistry(c.Origin, c.Clients, c.Digests)
	if !valid || c.Accounts == nil || c.Price == nil || c.Audit == nil || c.Portal == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) })
	}
	c.Digests = nil
	return &server{Config: c, registry: registry, listed: domain.ListedClients(c.Clients), ledger: app.New(time.Now, c.Accounts.Live), challenges: map[string]challenge{}, slots: make(chan struct{}, 8)}
}

func write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type object = map[string]any

func single(r *http.Request, k string) string {
	if len(r.Header.Values(k)) != 1 {
		return ""
	}
	return r.Header.Get(k)
}
func body(r *http.Request, media string) ([]byte, error) {
	typ, _, err := mime.ParseMediaType(single(r, "Content-Type"))
	if err != nil || typ != media {
		return nil, domain.ErrInvalid
	}
	return httpapi.ReadBody(r, 16<<10)
}
func (s *server) admit(login bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Since(s.window) >= time.Minute {
		s.window = time.Now()
		s.requests = 0
		s.logins = 0
	}
	if login {
		s.logins++
		return s.logins <= 20
	}
	s.requests++
	return s.requests <= 600
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", "default-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'; object-src 'none'")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	path := r.URL.Path
	if "https://"+r.Host != s.Origin || r.URL.RawPath != "" || r.URL.ForceQuery || path != "/authorize" && r.URL.RawQuery != "" {
		w.WriteHeader(400)
		return
	}
	if len(r.Header.Values("Origin")) != 0 && single(r, "Origin") != s.Origin {
		w.WriteHeader(403)
		return
	}
	if r.Method == "GET" {
		switch path {
		case "/readyz":
			if s.Ready == nil || !s.probe.TryLock() {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			defer s.probe.Unlock()
			ctx, cancel := context.WithTimeout(r.Context(), time.Second)
			defer cancel()
			if err := s.Ready(ctx); err != nil {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		case "/.well-known/oauth-protected-resource/mcp", "/.well-known/oauth-protected-resource":
			write(w, 200, object{"resource": s.Origin + "/mcp", "authorization_servers": []string{s.Origin}, "scopes_supported": []string{domain.Read, domain.Prepare}, "bearer_methods_supported": []string{"header"}})
			return
		case "/.well-known/oauth-authorization-server":
			methods := s.registry.Methods()
			write(w, 200, object{"issuer": s.Origin, "authorization_endpoint": s.Origin + "/authorize", "token_endpoint": s.Origin + "/token", "revocation_endpoint": s.Origin + "/revoke", "authorization_response_iss_parameter_supported": true, "response_types_supported": []string{"code"}, "grant_types_supported": []string{"authorization_code"}, "code_challenge_methods_supported": []string{"S256"}, "token_endpoint_auth_methods_supported": methods, "revocation_endpoint_auth_methods_supported": methods, "scopes_supported": []string{domain.Read, domain.Prepare}})
			return
		case "/authorize":
			if _, err := domain.ParseRequest(r.URL.RawQuery, s.Clients, s.Origin+"/mcp"); err != nil {
				w.WriteHeader(400)
				return
			}
			fallthrough
		case "/", "/conectar/":
			http.ServeFileFS(w, r, s.Portal, "index.html")
			return
		default:
			if strings.HasPrefix(path, "/assets/") && !strings.ContainsAny(strings.TrimPrefix(path, "/assets/"), "/\\") && fs.ValidPath(path[1:]) {
				http.ServeFileFS(w, r, s.Portal, path[1:])
				return
			}
		}
	}
	if r.Method != "POST" {
		h.Set("Allow", "POST")
		w.WriteHeader(405)
		return
	}
	if !s.admit(false) {
		h.Set("Retry-After", "60")
		w.WriteHeader(429)
		return
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		w.WriteHeader(503)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	switch path {
	case "/challenge", "/manage":
		if single(r, "Origin") != s.Origin || len(r.Header.Values("Authorization")) > 0 {
			w.WriteHeader(403)
			return
		}
		s.manage(w, r)
	case "/token", "/revoke":
		s.token(w, r)
	case "/mcp":
		s.mcp(w, r)
	default:
		w.WriteHeader(404)
	}
}

func (s *server) token(w http.ResponseWriter, r *http.Request) {
	raw, err := body(r, "application/x-www-form-urlencoded")
	form, parseErr := url.ParseQuery(string(raw))
	good := err == nil && parseErr == nil
	for _, vs := range form {
		good = good && len(vs) == 1 && vs[0] != ""
	}
	if !good {
		write(w, 400, object{"error": "invalid_request"})
		return
	}
	clientID, ok := s.authenticateClient(r, form)
	if !ok {
		status := http.StatusBadRequest
		if len(r.Header.Values("Authorization")) > 0 {
			status = http.StatusUnauthorized
			w.Header().Set("WWW-Authenticate", `Basic realm="chat"`)
		}
		write(w, status, object{"error": "invalid_client"})
		return
	}
	if r.URL.Path == "/revoke" && form.Has("token") && (len(form) == 1 || len(form) == 2 && form.Get("token_type_hint") == "access_token") {
		s.ledger.RevokeToken(clientID, form.Get("token"))
		s.Audit.Info("chat", "event", "revoke_requested")
		w.WriteHeader(200)
		return
	}
	if r.URL.Path != "/token" || len(form) != 5 || !form.Has("code") || !form.Has("redirect_uri") || !form.Has("code_verifier") || form.Get("grant_type") != "authorization_code" || form.Get("resource") != s.Origin+"/mcp" {
		write(w, 400, object{"error": "invalid_request"})
		return
	}
	reply, ok := s.ledger.Exchange(r.Context(), form.Get("code"), clientID, form.Get("redirect_uri"), form.Get("code_verifier"))
	s.Audit.Info("chat", "event", "exchange", "allowed", ok)
	if !ok {
		write(w, 400, object{"error": "invalid_grant"})
		return
	}
	write(w, 200, reply)
}

type challenge struct {
	fingerprint string
	until       time.Time
}

func (s *server) issue(fp string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for id, c := range s.challenges {
		if !now.Before(c.until) {
			delete(s.challenges, id)
		}
	}
	if len(s.challenges) >= 512 {
		return ""
	}
	id := rand.Text()
	s.challenges[id] = challenge{fp, now.Add(time.Minute)}
	return id
}
func (s *server) spend(fp, id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.challenges[id]
	delete(s.challenges, id)
	return ok && c.fingerprint == fp && time.Now().Before(c.until)
}
