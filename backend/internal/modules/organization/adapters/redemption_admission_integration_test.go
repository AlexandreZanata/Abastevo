//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	account "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	accountd "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	cap "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// BR-IDN-011: a wrong secret and an unknown locator spend the same hourly
// allowance and are answered alike before and after it ends. The fifth wrong
// secret still closes the invitation, and the right code never needs the
// allowance.
func TestWrongInvitationSecretSharesTheUnknownLocatorAllowance(t *testing.T) {
	fx := invitationFixture(t)
	if _, e := fx.f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT,UPDATE ON identity_rate_windows TO "+pgx.Identifier{fx.f.RuntimeRole}.Sanitize()); e != nil {
		t.Fatal(e)
	}
	accounts := &account.Service{Clock: onboardingClock{time.Now().UTC().Truncate(time.Second)}, Store: accountpg.NewPGStore(fx.f.Admin), Hasher: accountd.SHA256Hasher{}, IDGen: jobs.NewUUIDv4, TokenGen: accountd.GenerateToken, KeyGen: accountd.GenerateAccountKey}
	const origin = "https://company.example.invalid"
	router := chi.NewRouter()
	if e := enterprisesuite.Register(router, enterprisesuite.Options{Enabled: true, Origin: origin, CursorSecret: bytes.Repeat([]byte{47}, 32), Pool: fx.f.Runtime, Accounts: accounts, TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.42.0.0/16")}}); e != nil {
		t.Fatal(e)
	}
	var cookie *http.Cookie
	csrf := ""
	post := func(path string, body any) (*httptest.ResponseRecorder, map[string]any) {
		t.Helper()
		raw, e := json.Marshal(body)
		if e != nil {
			t.Fatal(e)
		}
		request := httptest.NewRequest(http.MethodPost, origin+path, bytes.NewReader(raw))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Origin", origin)
		request.Header.Set("X-Forwarded-For", "198.51.100.7")
		request.RemoteAddr = "10.42.0.1:443"
		if cookie != nil {
			request.AddCookie(cookie)
			request.Header.Set("X-CSRF", csrf)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		var result map[string]any
		if json.Unmarshal(response.Body.Bytes(), &result) != nil {
			t.Fatal("response JSON", response.Code)
		}
		return response, result
	}
	key, e := accounts.CreateKeyAccount(t.Context(), "syn"+onboardingID(t)[:8])
	if e != nil {
		t.Fatal(e)
	}
	auth, e := accounts.LoginWithKey(t.Context(), key.Key)
	if e != nil {
		t.Fatal(e)
	}
	response, session := post("/v1/org-access/session/login", map[string]any{"family_id": auth.Session.FamilyID, "access_token": auth.Session.AccessToken})
	if response.Code != 200 || len(response.Result().Cookies()) != 1 {
		t.Fatal("company session login", response.Code)
	}
	cookie, csrf = response.Result().Cookies()[0], session["csrf_token"].(string)
	preview := func(code string, status int, want string) {
		t.Helper()
		response, body := post("/v1/org-access/invitations/preview", map[string]any{"code": code})
		got := ""
		if failure, ok := body["error"].(map[string]any); ok {
			got, _ = failure["code"].(string)
		}
		if response.Code != status || got != want || (response.Header().Get("Retry-After") != "") != (status == 429) {
			t.Fatalf("preview: got %d %q, want %d %q", response.Code, got, status, want)
		}
	}
	spent := func(want int) {
		t.Helper()
		invitationCount(t, fx, `SELECT COALESCE(max(count),0)::int FROM identity_rate_windows WHERE subject_digest LIKE 'invitation:unknown:v1:%'`, want)
	}
	access := func(enabled bool) {
		t.Helper()
		var revision int64
		if e := fx.f.Admin.QueryRow(t.Context(), `SELECT revision FROM org_capabilities WHERE org_id=$1 AND capability='organizations'`, fx.scope.OrgID().String()).Scan(&revision); e != nil {
			t.Fatal(e)
		}
		if _, e := fx.flags.Set(t.Context(), fx.scope, cap.Actor{AccountID: fx.actor.AccountID}, cap.Change{OperationID: onboardingID(t), Capability: "organizations", ExpectedRevision: revision, Enabled: enabled}); e != nil {
			t.Fatal(e)
		}
	}
	const otherSecret = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	unknown := func() string { return "AIN1." + onboardingID(t) + "." + otherSecret }
	wrong := func(code string) string { return strings.Join(append(strings.Split(code, ".")[:2], otherSecret), ".") }

	closed, closedCode := redeemCode(t, fx, "DRIVER")
	open, openCode := redeemCode(t, fx, "DRIVER")
	for range 11 {
		preview(openCode, 200, "")
	}
	spent(0)
	for n := 1; n <= 5; n++ {
		preview(wrong(closedCode), 404, "TOKEN_INVALID")
		spent(n)
	}
	invitationCount(t, fx, `SELECT count(*) FROM org_invitations WHERE id=$1 AND state='REVOKED' AND cause='TOO_MANY_ATTEMPTS'`, 1, closed.ID)
	// A closed invitation answers its own code like any other and bills nobody.
	preview(closedCode, 404, "TOKEN_INVALID")
	spent(5)
	// A company that is not accepting members refuses before it looks at the
	// secret, and a wrong one is still a failed attempt of the caller.
	access(false)
	preview(openCode, 404, "TOKEN_INVALID")
	spent(5)
	preview(wrong(openCode), 404, "TOKEN_INVALID")
	spent(6)
	access(true)
	for range 4 {
		preview(unknown(), 404, "TOKEN_INVALID")
	}
	spent(10)
	preview(unknown(), 429, "RATE_LIMITED")
	preview(wrong(closedCode), 429, "RATE_LIMITED")
	preview(wrong(openCode), 429, "RATE_LIMITED")
	// The attempt itself still counts towards the lock of the invitation.
	invitationCount(t, fx, `SELECT count(*) FROM org_invitations WHERE id=$1 AND state='PENDING' AND failed_attempts=1`, 1, open.ID)
	preview(openCode, 200, "")
	spent(10)
}
