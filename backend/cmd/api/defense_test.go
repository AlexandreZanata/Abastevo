package main

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	defensehttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/adapters/http"
)

// defenseWatched names every anonymous GET that the defence never slows down,
// with the reason (B-BR-DEF-05, -06).
var defenseWatched = map[string]string{
	"/v1/forum/posts/{post_id}/stream":  "one long answer, own limits",
	"/v1/helpdesk/content/{file_id}":    "signed address",
	"/v1/contributors/me/observations":  "signed owner read",
	"/v1/observations/{observation_id}": "signed owner read",
	"/v1/privacy/training-consent":      "signed owner read",
	"/v1/uploads/{upload_id}":           "signed owner read",
}

// defensePosts names every public POST that is not a signed change.
var defensePosts = map[string]defensehttp.Kind{
	"/v1/reports/verify":                  defensehttp.Record,
	"/v1/usage/web":                       defensehttp.Watched,
	"/v1/identity/challenges":             defensehttp.Watched,
	"/v1/accounts/sessions/refresh":       defensehttp.Watched,
	"/v1/accounts/keys/login":             defensehttp.Proof,
	"/v1/accounts/recovery":               defensehttp.Proof,
	"/v1/accounts/providers/login":        defensehttp.Proof,
	"/v1/accounts/email/consume":          defensehttp.Proof,
	"/v1/accounts/email/codes":            defensehttp.Code,
	"/v1/accounts/keys/signup":            defensehttp.CodeSignUp,
	"/v1/accounts/keys":                   defensehttp.SignUp,
	"/v1/contributors":                    defensehttp.SignUp,
	"/v1/helpdesk/web-sessions":           defensehttp.Proof,
	"/v1/org-access/session/login":        defensehttp.Proof,
	"/v1/org-access/invitations/preview":  defensehttp.Proof,
	"/v1/org-access/invitations/accept":   defensehttp.Proof,
	"/v1/org-access/invitations/decline":  defensehttp.Proof,
	"/v1/premium/provider-notifications":  defensehttp.Webhook,
	"/v1/premium/app-store-notifications": defensehttp.Webhook,
	"/v1/payments/stripe/webhook":         defensehttp.Webhook,
	"/v1/payments/asaas/webhook":          defensehttp.Webhook,
	"/v1/market/pro/webhook":              defensehttp.Webhook,
	"/v1/pauta/webhook":                   defensehttp.Webhook,
	"/v1/revendas/webhook":                defensehttp.Webhook,
	"/v1/fiscal/webhook":                  defensehttp.Webhook,
}

func TestDefenseKnowsEveryRoute(t *testing.T) {
	parameter := regexp.MustCompile(`\{[^}]+\}`)
	seen := map[string]bool{}
	for _, route := range productionRoutes(t) {
		method, pattern := route[0], route[1]
		seen[pattern] = true
		kind := defenseKind(method, parameter.ReplaceAllString(pattern, "c0000000-0000-4000-8000-000000000001"))
		private := strings.HasPrefix(pattern, "/v1/orgs/") || strings.HasPrefix(pattern, "/v1/org-access/") || strings.HasPrefix(pattern, "/v1/admin/") || strings.HasPrefix(pattern, "/v1/data/") ||
			strings.HasPrefix(pattern, "/v1/developer/") || strings.HasPrefix(pattern, "/v1/fiscal/organizations/") || !strings.HasPrefix(pattern, "/v1/")
		want := defensehttp.Write
		switch {
		case strings.HasPrefix(pattern, "/health/") || method == http.MethodOptions:
			want = defensehttp.Ignored
		case pattern == "/v1/premium/ad-rewards/verify":
			want = defensehttp.Webhook
		case method == http.MethodPost && defensePosts[pattern] != defensehttp.Ignored:
			want = defensePosts[pattern]
		case private || method == http.MethodGet && defenseWatched[pattern] != "":
			want = defensehttp.Watched
		case method == http.MethodGet:
			if kind == defensehttp.Record && strings.Contains(pattern, "{") {
				continue
			}
			want = defensehttp.Read
		}
		if kind != want {
			t.Errorf("%s %s has kind %d, want %d", method, pattern, kind, want)
		}
	}
	for _, list := range []map[string]defensehttp.Kind{defensePosts, defenseRoutes} {
		for path := range list {
			if !seen[path] && !strings.HasPrefix(path, "/v1/admin/") {
				t.Errorf("%s is not a route", path)
			}
		}
	}
	for path := range defenseWatched {
		if !seen[path] {
			t.Errorf("%s is not a route", path)
		}
	}
	for path, want := range map[string]defensehttp.Kind{"/v1/stations/x": defensehttp.Record, "/v1/stations/x/prices": defensehttp.Record, "/v1/stations/nearby": defensehttp.Read,
		"/v1/charging/places/x": defensehttp.Record, "/v1/community/drivers/x": defensehttp.Record, "/v1/community/drivers/ranking": defensehttp.Read, "/v1/%73tations/x": defensehttp.Read} {
		if got := defenseKind(http.MethodGet, path); got != want {
			t.Errorf("%s has kind %d, want %d", path, got, want)
		}
	}
	if defenseKind(http.MethodPost, "/v1/admin/session") != defensehttp.Entry || defenseKind(http.MethodGet, "/v1/admin/session") != defensehttp.Watched {
		t.Error("the entry of the backoffice is not known")
	}
}
