//go:build integration

package backoffice

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgconn"

	adminpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters"
	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	adminapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

const panelOrigin = "https://admin.example.invalid"

// panel drives the real routes with the database login of production.
type panel struct {
	// key repeats one Idempotency-Key when set.
	key    string
	t      *testing.T
	f      *orgtest.Fixture
	router chi.Router
	suite  Suite
	owner  person
}

type person struct {
	id, cookie, csrf string
}

func newPanel(t *testing.T, configure func(*Suite)) *panel {
	t.Helper()
	f := orgtest.New(t)
	role, secret := f.ProvisionScriptRole(t)
	pool := f.ScriptRuntimePool(t, role, secret, 8)
	key := admindomain.KeyPrefix + base64.RawURLEncoding.EncodeToString([]byte("synthetic-owner-key-synthetic-00"))
	hash := admindomain.HashKey(key)
	store := adminpg.NewStore(pool)
	handler := &adminhttp.Handler{
		Service: &adminapp.Service{Store: store, Team: store, NewID: jobs.NewUUIDv4,
			Keys: []admindomain.ConfiguredKey{{Hash: hash, Fingerprint: admindomain.Fingerprint(hash)}}},
		Origin: panelOrigin, ClientIP: func(*http.Request) (string, error) { return "198.51.100.20", nil },
		CursorSecret: bytes.Repeat([]byte("c"), 32),
	}
	p := &panel{t: t, f: f, router: chi.NewRouter(), suite: Suite{Pool: pool, Admin: handler, CursorSecret: handler.CursorSecret}}
	if configure != nil {
		configure(&p.suite)
	}
	handler.Pending = p.suite.Pending()
	handler.RegisterRoutes(p.router)
	p.suite.RegisterRoutes(p.router)
	p.owner = p.login(key)
	return p
}

func (p *panel) send(who person, method, path string, body any) *httptest.ResponseRecorder {
	p.t.Helper()
	raw := []byte(nil)
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	key, err := jobs.NewUUIDv4()
	if err != nil {
		p.t.Fatal(err)
	}
	if p.key != "" {
		key = p.key
	}
	r := httptest.NewRequestWithContext(p.t.Context(), method, path, bytes.NewReader(raw))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", panelOrigin)
	r.Header.Set("Idempotency-Key", key)
	if who.cookie != "" {
		r.AddCookie(&http.Cookie{Name: "__Host-abv_admin", Value: who.cookie})
		r.Header.Set("X-Admin-CSRF", who.csrf)
	}
	w := httptest.NewRecorder()
	p.router.ServeHTTP(w, r)
	return w
}

// call checks the status and gives the decoded answer.
func (p *panel) call(who person, method, path string, body any, want int) map[string]any {
	p.t.Helper()
	w := p.send(who, method, path, body)
	if w.Code != want {
		p.t.Fatalf("%s %s = %d, want %d: %s", method, path, w.Code, want, w.Body)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		p.t.Fatalf("%s %s may be cached", method, path)
	}
	var out map[string]any
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			p.t.Fatal(err)
		}
	}
	return out
}

// refused checks the status and the stable code.
func (p *panel) refused(who person, method, path string, body any, want int, code string) {
	p.t.Helper()
	out := p.call(who, method, path, body, want)
	if got, _ := out["error"].(map[string]any); got["code"] != code {
		p.t.Fatalf("%s %s refused with %v, want %s", method, path, out, code)
	}
}

func (p *panel) login(key string) person {
	p.t.Helper()
	w := p.send(person{}, http.MethodPost, "/v1/admin/session", map[string]any{"key": key})
	if w.Code != http.StatusOK {
		p.t.Fatalf("login %d: %s", w.Code, w.Body)
	}
	var out struct {
		CSRF string `json:"csrf_token"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		p.t.Fatal(err)
	}
	return person{cookie: w.Result().Cookies()[0].Value, csrf: out.CSRF}
}

// employee creates a role with these permissions and a person who holds it.
func (p *panel) employee(name string, account string, permissions ...string) person {
	p.t.Helper()
	const reason = "synthetic reason"
	role := p.call(p.owner, "POST", "/v1/admin/team/roles", map[string]any{"name": name, "permissions": permissions, "reason": reason}, 201)
	body := map[string]any{"name": name, "role_ids": []any{role["id"]}, "reason": reason}
	if account != "" {
		body["account_id"] = account
	}
	invited := p.call(p.owner, "POST", "/v1/admin/team/members", body, 201)
	accepted := p.call(person{}, "POST", "/v1/admin/team/accept", map[string]any{"invitation": invited["invitation"]}, 201)
	who := p.login(accepted["key"].(string))
	who.id = invited["member_id"].(string)
	return who
}

func (p *panel) exec(sql string, args ...any) {
	p.t.Helper()
	if _, err := p.f.Admin.Exec(p.t.Context(), sql, args...); err != nil {
		p.t.Fatal(err)
	}
}

func (p *panel) scan(sql string, args ...any) (out string) {
	p.t.Helper()
	if err := p.f.Admin.QueryRow(p.t.Context(), sql, args...).Scan(&out); err != nil {
		p.t.Fatal(err)
	}
	return out
}

// causes collects what the routes leave for the log.
type causes struct {
	t    *testing.T
	kept []error
}

func (p *panel) causes() *causes {
	p.t.Helper()
	real, c := noteFailure, &causes{t: p.t}
	noteFailure = func(_ context.Context, err error) { c.kept = append(c.kept, err) }
	p.t.Cleanup(func() { noteFailure = real })
	return c
}

// only checks the fixed causes left since the last check. Their text is all
// that the log gets, so it is compared whole.
func (c *causes) only(want ...string) {
	c.t.Helper()
	var got []string
	for _, err := range c.kept {
		if _, fixed := err.(httpapi.FailureClass); !fixed {
			c.t.Fatalf("not a fixed cause: %v", err)
		}
		got = append(got, err.Error())
	}
	if !slices.Equal(got, want) {
		c.t.Fatalf("causes %v, want %v", got, want)
	}
	c.kept = nil
}

func (c *causes) database(code string) {
	c.t.Helper()
	var refused *pgconn.PgError
	if len(c.kept) != 1 || !errors.As(c.kept[0], &refused) || refused.Code != code {
		c.t.Fatalf("causes %v, want one %s of the database", c.kept, code)
	}
	c.kept = nil
}

func query(path string, pairs ...string) string {
	values := url.Values{}
	for i := 0; i+1 < len(pairs); i += 2 {
		values.Set(pairs[i], pairs[i+1])
	}
	return path + "?" + values.Encode()
}
