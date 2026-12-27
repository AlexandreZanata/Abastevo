//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	account "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	accountd "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// BR-IDN-011: unknown invitation locators are limited to ten per hour per
// client network address (besides account and browser session). Behind the
// edge proxy that address is the one forwarded by a trusted peer; a header
// from any other peer is ignored, and the proxy socket never becomes one
// bucket shared by every user (production 2026-11-28: after ten wrong codes
// from one user, another user, account, session and IP got 429).
func TestUnknownInvitationLimitBillsTheClientBehindTrustedProxies(t *testing.T) {
	fx, _ := employeeFixture(t)
	if _, e := fx.f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT,UPDATE ON identity_rate_windows TO "+pgx.Identifier{fx.f.RuntimeRole}.Sanitize()); e != nil {
		t.Fatal(e)
	}
	accounts := &account.Service{Clock: onboardingClock{time.Now().UTC().Truncate(time.Second)}, Store: accountpg.NewPGStore(fx.f.Admin), Hasher: accountd.SHA256Hasher{}, IDGen: jobs.NewUUIDv4, TokenGen: accountd.GenerateToken, KeyGen: accountd.GenerateAccountKey}
	const origin = "https://company.example.invalid"
	router := chi.NewRouter()
	if e := enterprisesuite.Register(router, enterprisesuite.Options{Enabled: true, Origin: origin, CursorSecret: bytes.Repeat([]byte{55}, 32), Pool: fx.f.Runtime, Accounts: accounts, TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.42.0.0/16")}}); e != nil {
		t.Fatal(e)
	}
	type session struct {
		cookie *http.Cookie
		csrf   string
	}
	post := func(s *session, path string, body any, peer, forwarded string) *httptest.ResponseRecorder {
		t.Helper()
		raw, e := json.Marshal(body)
		if e != nil {
			t.Fatal(e)
		}
		request := httptest.NewRequest(http.MethodPost, origin+path, bytes.NewReader(raw))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Origin", origin)
		request.RemoteAddr = peer
		if forwarded != "" {
			request.Header.Set("X-Forwarded-For", forwarded)
		}
		if s != nil {
			request.AddCookie(s.cookie)
			request.Header.Set("X-CSRF", s.csrf)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		return response
	}
	login := func() *session {
		t.Helper()
		key, e := accounts.CreateKeyAccount(t.Context(), "syn"+onboardingID(t)[:8])
		if e != nil {
			t.Fatal(e)
		}
		auth, e := accounts.LoginWithKey(t.Context(), key.Key)
		if e != nil {
			t.Fatal(e)
		}
		response := post(nil, "/v1/org-access/session/login", map[string]any{"family_id": auth.Session.FamilyID, "access_token": auth.Session.AccessToken}, "192.0.2.1:1234", "")
		var result map[string]any
		if response.Code != 200 || len(response.Result().Cookies()) != 1 || json.Unmarshal(response.Body.Bytes(), &result) != nil {
			t.Fatal("company session login", response.Code)
		}
		return &session{response.Result().Cookies()[0], result["csrf_token"].(string)}
	}
	unknown := func(s *session, peer, forwarded string, want int) {
		t.Helper()
		response := post(s, "/v1/org-access/invitations/preview", map[string]any{"code": "AIN1." + onboardingID(t) + ".AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}, peer, forwarded)
		if response.Code != want {
			t.Fatalf("unknown locator from %s for %s: got %d want %d", peer, forwarded, response.Code, want)
		}
		if want == 429 && response.Header().Get("Retry-After") == "" {
			t.Fatal("quota omitted retry delay")
		}
	}
	const proxy = "10.42.0.1:443"
	// One client spends its ten unknown attempts behind the trusted proxy.
	first := login()
	for i := 0; i < 10; i++ {
		unknown(first, proxy, "198.51.100.1", 404)
	}
	unknown(first, proxy, "198.51.100.1", 429)
	// Another client behind the same proxy keeps its own allowance.
	unknown(login(), proxy, "198.51.100.2", 404)
	// The client address itself is billed: a fresh account from it is refused.
	unknown(login(), proxy, "198.51.100.1", 429)
	// An untrusted peer bills its own socket address: its forwarding header
	// neither spreads its attempts over invented clients nor spends another's.
	direct := login()
	for i := 0; i < 10; i++ {
		unknown(direct, "192.0.2.50:1234", fmt.Sprintf("198.51.100.%d", 10+i), 404)
	}
	unknown(login(), "192.0.2.50:1234", "198.51.100.99", 429)
	unknown(login(), "192.0.2.51:1234", "198.51.100.1", 404)
	var dump string
	if e := fx.f.Admin.QueryRow(t.Context(), `SELECT COALESCE(jsonb_agg(to_jsonb(x))::text,'') FROM identity_rate_windows x`).Scan(&dump); e != nil {
		t.Fatal(e)
	}
	for _, raw := range []string{"198.51.100.", "10.42.0.1", "192.0.2."} {
		if strings.Contains(dump, raw) {
			t.Fatal("raw network address persisted")
		}
	}
	// The digest of an address belongs to one UTC day.
	var dated, addresses int
	if e := fx.f.Admin.QueryRow(t.Context(), `SELECT count(*) FILTER (WHERE subject_digest ~ '^ip:invitation[.]v1[.][0-9]{4}-[0-9]{2}-[0-9]{2}:[0-9a-f]{64}$'), count(*)
		FROM identity_rate_windows WHERE subject_digest LIKE 'ip:%'`).Scan(&dated, &addresses); e != nil {
		t.Fatal(e)
	}
	if addresses == 0 || dated != addresses {
		t.Fatalf("%d of %d address digests belong to a day", dated, addresses)
	}
}
