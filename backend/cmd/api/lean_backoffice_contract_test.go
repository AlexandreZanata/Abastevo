package main

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	adminapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
)

// ADM-11: no route of the app takes an admin session. The real router answers
// every route outside /v1/admin as if the admin cookie were not there. No
// database answers here, so a route that let the cookie in would say something
// else than its refusal, as the admin route at the end does.
func TestAdminSessionOpensNoRouteOfTheApp(t *testing.T) {
	setInventoryEnvironment(t)
	t.Setenv("ANPFUEL_ADMIN_KEY_SHA256", strings.Repeat("ab", 32))
	t.Setenv("ANPFUEL_ADMIN_ORIGIN", "https://admin.example.invalid")
	t.Setenv("ANPFUEL_FORUM_ENABLED", "true")
	parameter := regexp.MustCompile(`\{[^}]*\}|\*`)
	stopped := errors.New("checked")
	err := runWithRouterCheck(func(router chi.Router) error {
		answer := func(method, pattern string, admin bool) (int, string) {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			path := parameter.ReplaceAllString(pattern, "11111111-1111-4111-8111-111111111111")
			r := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader("{}"))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Origin", "https://admin.example.invalid")
			r.Header.Set("X-Request-ID", "synthetic")
			if admin {
				r.Header.Set("X-Admin-CSRF", "synthetic")
				r.AddCookie(&http.Cookie{Name: "__Host-abv_admin", Value: strings.Repeat("A", 43)})
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			return w.Code, w.Body.String()
		}
		seen := 0
		walk := chi.Walk(router, func(method, pattern string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
			if strings.HasPrefix(pattern, "/v1/admin") {
				return nil
			}
			seen++
			code, body := answer(method, pattern, false)
			if with, said := answer(method, pattern, true); with != code || said != body {
				t.Errorf("%s %s: %d %s, and with the admin cookie %d %s", method, pattern, code, body, with, said)
			}
			return nil
		})
		if seen < 400 {
			t.Errorf("only %d routes of the app were composed", seen)
		}
		without, _ := answer(http.MethodGet, "/v1/admin/session", false)
		with, _ := answer(http.MethodGet, "/v1/admin/session", true)
		if without != http.StatusUnauthorized || with == without {
			t.Errorf("the admin route answers %d without and %d with the cookie", without, with)
		}
		return errors.Join(stopped, walk)
	})
	if !errors.Is(err, stopped) {
		t.Fatal(err)
	}
}

const (
	anyID       = "11111111-1111-4111-8111-111111111111"
	panelOrigin = "https://admin.example.invalid"
	schema      = `"schema_version":1,"revision":1`
	support     = `"category":"FUEL_CARD_IMPORT","duration_minutes":120`
)

// changes has the smallest good body of every change of the panel, without its
// reason. A route that is not here fails the test, so a new one is looked at.
var changes = map[string]string{
	"DELETE /v1/admin/session":                       ``,
	"POST /v1/admin/sessions/revoke-all":             ``,
	"POST /v1/admin/team/roles":                      `"name":"Synthetic","permissions":["audit.read"]`,
	"POST /v1/admin/team/roles/{id}/edit":            `"name":"Synthetic","permissions":["audit.read"],"revision":1`,
	"POST /v1/admin/team/roles/{id}/archive":         ``,
	"POST /v1/admin/team/members":                    `"name":"Synthetic","role_ids":["` + anyID + `"]`,
	"POST /v1/admin/team/members/{id}/edit":          `"name":"Synthetic","role_ids":["` + anyID + `"],"revision":1`,
	"POST /v1/admin/team/members/{id}/invite":        ``,
	"POST /v1/admin/team/members/{id}/suspend":       ``,
	"POST /v1/admin/team/members/{id}/reactivate":    ``,
	"POST /v1/admin/team/members/{id}/remove":        ``,
	"POST /v1/admin/accounts/{id}/grants":            `"tier":"PRO","days":30`,
	"POST /v1/admin/grants/{id}/revoke":              ``,
	"POST /v1/admin/accounts/{id}/roles":             `"role":"community_moderator"`,
	"POST /v1/admin/role-assignments/{id}/revoke":    ``,
	"POST /v1/admin/accounts/{id}/public-name/reset": ``,
	"POST /v1/admin/pauta/affiliates": `"code":"SYNTHETIC","partner_id":"` + anyID +
		`","bps":750,"active":true,"revision":0`,
	"POST /v1/admin/contributor-claims/{id}/approve":          ``,
	"POST /v1/admin/contributor-claims/{id}/reject":           ``,
	"POST /v1/admin/accounts/{id}/github-link":                `"login":"synthetic"`,
	"POST /v1/admin/contributor-profiles/{account_id}/hide":   ``,
	"POST /v1/admin/contributor-profiles/{account_id}/unhide": ``,
	"POST /v1/admin/forum/posts": `"kind":"EDITORIAL","category":"FUELS","title":"Synthetic","source_id":"` +
		anyID + `","canonical_url":"https://abastevo.example.invalid/synthetic"`,
	"POST /v1/admin/forum/posts/{id}/edit":    `"title":"Synthetic","category":"FUELS","expected_revision":1`,
	"POST /v1/admin/forum/posts/{id}/publish": `"expected_revision":1`,
	"POST /v1/admin/forum/posts/{id}/reject":  `"expected_revision":1`,
	"POST /v1/admin/forum/posts/{id}/hide":    ``,
	"POST /v1/admin/forum/posts/{id}/unhide":  ``,
	"POST /v1/admin/forum/posts/{id}/schedule": `"expected_revision":1,"format":"NEWS","publish_at":"` +
		time.Now().Add(48*time.Hour).UTC().Format(time.RFC3339) + `"`,
	"POST /v1/admin/forum/posts/{id}/unschedule":              ``,
	"POST /v1/admin/forum/comments/{id}/publish":              `"expected_revision":1`,
	"POST /v1/admin/forum/comments/{id}/reject":               `"expected_revision":1`,
	"POST /v1/admin/moderation/cases/{id}/decide":             `"action":"RESOLVE"`,
	"POST /v1/admin/moderation/cases/{id}/block":              ``,
	"POST /v1/admin/station-claims/{id}/documents/{proof_id}": ``,
	"POST /v1/admin/station-claims/{id}/decide":               `"decision":"denied"`,
	"POST /v1/admin/station-representations/{id}/state":       `"action":"suspend"`,
	"POST /v1/admin/organizations/{org_id}/approve":           schema,
	"POST /v1/admin/organizations/{org_id}/suspend":           schema + `,"reason_category":"BILLING"`,
	"POST /v1/admin/organizations/{org_id}/reactivate":        schema + `,"reason_category":"BILLING"`,
	"POST /v1/admin/organizations/{org_id}/support/request":   schema + `,` + support,
	"POST /v1/admin/organizations/{org_id}/support/read": `"schema_version":1,"revision":2,"request_id":"` +
		anyID + `",` + support,
	"POST /v1/admin/coins/reviews/{id}/photo":        ``,
	"POST /v1/admin/coins/reviews/{id}/decide":       `"decision":"approve"`,
	"POST /v1/admin/coins/accounts/{id}/suspension":  `"action":"lift"`,
	"POST /v1/admin/helpdesk/reports/{id}/reply":     `"body":"Synthetic answer.","resolve":false`,
	"POST /v1/admin/helpdesk/reports/{id}/resolve":   ``,
	"POST /v1/admin/helpdesk/reports/{id}/close":     ``,
	"POST /v1/admin/helpdesk/files/{id}/open":        ``,
	"POST /v1/admin/defense/settings":                `"mode":"off","revision":1`,
	"POST /v1/admin/defense/incidents/{id}/approve":  `"clients":["0123abcd"]`,
	"POST /v1/admin/defense/incidents/{id}/diagnose": ``,
	"POST /v1/admin/defense/incidents/{id}/verdict":  `"verdict":"real"`,
	"POST /v1/admin/defense/clients/{id}/release":    `"instance_id":"` + anyID + `"`,
	"POST /v1/admin/defense/release-all":             ``,
	"POST /v1/admin/defense/tests":                   `"kind":"notice"`,
	"POST /v1/admin/second-factor":                   `"key":"synthetic"`,
	"POST /v1/admin/second-factor/confirm":           `"code":"000000"`,
	"POST /v1/admin/second-factor/disable":           `"code":"000000"`,
}

// ownerSession lets the owner in. The commands themselves run on the store of
// the API, whose database does not answer here.
type ownerSession struct{ adminapp.Store }

func (ownerSession) Authenticate(context.Context, string, time.Time) (adminapp.Session, error) {
	return adminapp.Session{ID: anyID, KeyFingerprint: "synthetic", CSRFSalt: "salt",
		CSRFHash: admindomain.SaltedHash("salt", "synthetic")}, nil
}

// ADM-06, 08, 09, 11 and 12: the Lean door has three commands, and each handler
// asks for the checks by itself. Here every route of the real router keeps
// them: closed outside the networks and to a session of the app, no change
// from another site, without the token or without a key, and none without a
// reason of 10 to 500 characters. A good change gets as far as the database.
func TestEveryAdminRouteKeepsTheDoor(t *testing.T) {
	setInventoryEnvironment(t)
	for name, value := range map[string]string{
		"ANPFUEL_ADMIN_KEY_SHA256": strings.Repeat("ab", 32), "ANPFUEL_ADMIN_ORIGIN": panelOrigin,
		"ANPFUEL_ADMIN_ALLOWED_CIDRS": "198.51.100.0/24", "ANPFUEL_FORUM_ENABLED": "true",
		"ANPFUEL_ADMIN_TOTP_KEY":   base64.StdEncoding.EncodeToString(make([]byte, 32)),
		"ANPFUEL_PAUTA_AFFILIATES": "true", "ANPFUEL_PAUTA_COOKIE_KEY": strings.Repeat("k", 32),
		"ANPFUEL_HELPDESK_ENABLED": "true", "ANPFUEL_R2_ENDPOINT": "https://storage.example.invalid",
		"ANPFUEL_R2_BUCKET":            "synthetic",
		"ANPFUEL_R2_ACCESS_KEY_ID":     "synthetic",
		"ANPFUEL_R2_SECRET_ACCESS_KEY": "synthetic-value-32-bytes-long-placeholder",
	} {
		t.Setenv(name, value)
	}
	parameter := regexp.MustCompile(`\{[^}]*\}`)
	guard := adminhttp.Handler{Service: &adminapp.Service{
		Store: ownerSession{}, Keys: []admindomain.ConfiguredKey{{Fingerprint: "synthetic"}},
	}}
	stopped := errors.New("checked")
	err := runWithRouterCheck(func(router chi.Router) error {
		// The same handlers behind a session that needs no database.
		inside, seen := chi.NewRouter(), map[string]bool{}
		walk := chi.Walk(router, func(method, pattern string, h http.Handler, _ ...func(http.Handler) http.Handler) error {
			if strings.HasPrefix(pattern, "/v1/admin") {
				seen[method+" "+pattern] = true
				inside.With(guard.RequireSession).Method(method, pattern, h)
			}
			return nil
		})
		send := func(to http.Handler, route, body string, change func(*http.Request)) *httptest.ResponseRecorder {
			method, path, _ := strings.Cut(route, " ")
			if strings.HasPrefix(path, "/v1/admin/defense/clients/") {
				path = strings.Replace(path, "{id}", "0123abcd", 1)
			}
			path = parameter.ReplaceAllString(path, anyID)
			r := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
			r.RemoteAddr = "[::ffff:198.51.100.10]:4321"
			for name, value := range map[string]string{"Content-Type": "application/json", "Origin": panelOrigin,
				"X-Admin-CSRF": "synthetic", "Idempotency-Key": anyID} {
				r.Header.Set(name, value)
			}
			change(r)
			w := httptest.NewRecorder()
			to.ServeHTTP(w, r)
			return w
		}
		refused := func(route, what string, w *httptest.ResponseRecorder, status int, code string) {
			t.Helper()
			if w.Code != status || !strings.Contains(w.Body.String(), `"`+code+`"`) {
				t.Errorf("%s %s: %d %s, want %d %s", route, what, w.Code, w.Body, status, code)
			}
		}
		cookie := func(r *http.Request) {
			r.AddCookie(&http.Cookie{Name: "__Host-abv_admin", Value: strings.Repeat("A", 43)})
		}
		with := func(changes ...func(*http.Request)) func(*http.Request) {
			return func(r *http.Request) {
				cookie(r)
				for _, change := range changes {
					change(r)
				}
			}
		}
		set := func(name, value string) func(*http.Request) {
			return func(r *http.Request) { r.Header.Set(name, value) }
		}
		for route := range seen {
			// This refusal writes no header by itself, so it shows those of the route.
			w := send(router, route, "{}", func(r *http.Request) { r.RemoteAddr = "198.51.101.10:4321" })
			if w.Code != 404 || strings.Contains(w.Body.String(), "admin") {
				t.Errorf("%s outside the networks: %d %s", route, w.Code, w.Body)
			}
			if h := w.Header(); h.Get("Cache-Control") != "no-store" || h.Get("X-Robots-Tag") != "noindex, nofollow" ||
				h.Get("Referrer-Policy") != "no-referrer" {
				t.Errorf("%s: the headers are %v", route, h)
			}
			if route == "POST /v1/admin/session" || route == "POST /v1/admin/team/accept" {
				continue // they open a session or a key and have none yet
			}
			app := send(router, route, "{}", set("Authorization", "Bearer synthetic-account-token"))
			refused(route, "with a token of the app", app, 401, "admin.denied")
			if strings.HasPrefix(route, "GET ") {
				continue
			}
			fields, listed := changes[route]
			if !listed {
				t.Errorf("%s has no body in this test", route)
				continue
			}
			body := func(reason string) string {
				return "{" + strings.TrimPrefix(fields+`,"reason":"`+reason+`"}`, ",")
			}
			good := body("CARD_IMPORT_EXCEPTIONS")
			if strings.Contains(route, "/second-factor") {
				good = "{" + fields + "}" // these three take no reason
			}
			for _, bad := range []struct {
				header, value string
				status        int
				code          string
			}{
				{"Origin", panelOrigin + ".example.net", 403, "admin.csrf"},
				{"X-Admin-CSRF", "syntheticx", 403, "admin.csrf"},
				{"Idempotency-Key", "1", 400, "admin.invalid"},
			} {
				w := send(inside, route, good, with(set(bad.header, bad.value)))
				refused(route, "with another "+bad.header, w, bad.status, bad.code)
			}
			unknown := strings.TrimSuffix(good, "}") + `,"synthetic":1}`
			refused(route, "with an unknown field", send(inside, route, unknown, with()), 400, "admin.invalid")
			long := send(inside, route, body(strings.Repeat("x", 16<<10)), with())
			refused(route, "with a long body", long, 413, "admin.too-large")
			if w := send(inside, route, good, with()); w.Code != 503 {
				t.Errorf("%s with everything: %d %s", route, w.Code, w.Body)
			}
			if strings.Contains(route, "/second-factor") {
				continue
			}
			for _, reason := range []string{"", strings.Repeat("ç", 9) + "  ", strings.Repeat("x", 501)} {
				if w := send(inside, route, body(reason), with()); w.Code != 400 && w.Code != 422 {
					t.Errorf("%s with a reason of %d bytes: %d %s", route, len(reason), w.Code, w.Body)
				}
			}
		}
		for route := range changes {
			if !seen[route] {
				t.Errorf("%s is not a route", route)
			}
		}
		return errors.Join(stopped, walk)
	})
	if !errors.Is(err, stopped) {
		t.Fatal(err)
	}
}
