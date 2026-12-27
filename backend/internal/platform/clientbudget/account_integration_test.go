//go:build integration

package clientbudget

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	accountadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	accounthttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	identitydomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// Real-PostGIS availability fixes: per-client allowances spend the identity
// rate windows before the national account and mail budgets, under the
// production runtime grants in script mode.

type wallClock struct{}

func (wallClock) NowUnix() int64 { return time.Now().Unix() }

type countingMail struct{ sent atomic.Int32 }

func (m *countingMail) SendCode(context.Context, string, string) error {
	m.sent.Add(1)
	return nil
}

type accountRig struct {
	pool   *pgxpool.Pool
	router chi.Router
	mail   *countingMail
}

// The account and rate-window privileges the production runtime script
// grants for these routes; script mode replaces them with the script role.
var accountRuntimeGrants = []string{
	"GRANT SELECT, INSERT, DELETE ON TABLE account_addresses TO %s",
	"GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE account_email_codes TO %s",
	"GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE account_key_admission_events TO %s",
	"GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE account_key_credentials TO %s",
	"GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE account_session_families TO %s",
	"GRANT SELECT, INSERT, UPDATE ON TABLE accounts TO %s",
	"GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE identity_rate_windows TO %s",
}

func newAccountRig(t *testing.T, trusted []netip.Prefix) *accountRig {
	t.Helper()
	awayFromWindowEdge(t)
	f := orgtest.New(t)
	for _, grant := range accountRuntimeGrants {
		if _, err := f.Admin.Exec(t.Context(), fmt.Sprintf(grant, pgx.Identifier{f.RuntimeRole}.Sanitize())); err != nil {
			t.Fatal(err)
		}
	}
	pool := f.RuntimePool(t, 16)
	if os.Getenv("ANPFUEL_TEST_RUNTIME_GRANTS") == "script" {
		var user string
		if err := pool.QueryRow(t.Context(), "SELECT current_user").Scan(&user); err != nil || user == f.RuntimeRole {
			t.Fatalf("script mode must use the script-provisioned role, got %q (%v)", user, err)
		}
	}
	var ids atomic.Int64
	mail := &countingMail{}
	svc := &application.Service{
		Clock: wallClock{}, Hasher: domain.SHA256Hasher{}, Mail: mail, MailEnabled: true,
		Store:   accountadapters.NewPGStore(pool),
		CodeGen: domain.GenerateCode, TokenGen: domain.GenerateToken, AliasGen: domain.GenerateAlias,
		KeyGen: domain.GenerateAccountKey,
		IDGen: func() (string, error) {
			return fmt.Sprintf("bbbbbbbb-2222-4222-8222-%012d", ids.Add(1)), nil
		},
	}
	creation, codes, err := Account(pool, []byte(strings.Repeat("k", 32)), trusted)
	if err != nil {
		t.Fatal(err)
	}
	recovery, err := Recovery(pool, []byte(strings.Repeat("k", 32)), trusted)
	if err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	accounthttp.Handler{Service: svc, CreationBudget: creation.Spend, CodeBudget: codes.Spend, RecoveryBudget: recovery.Spend}.RegisterRoutes(router)
	return &accountRig{pool: pool, router: router, mail: mail}
}

// awayFromWindowEdge keeps a test inside one clock-hour quota window.
func awayFromWindowEdge(t *testing.T) {
	t.Helper()
	if left := time.Until(time.Now().Truncate(time.Hour).Add(time.Hour)); left < time.Minute {
		t.Logf("waiting %v for the next quota window", left)
		time.Sleep(left + time.Second)
	}
}

func (r *accountRig) post(t *testing.T, peer, forwarded, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = peer
	if forwarded != "" {
		req.Header.Set("X-Forwarded-For", forwarded)
	}
	rec := httptest.NewRecorder()
	r.router.ServeHTTP(rec, req)
	return rec
}

func (r *accountRig) create(t *testing.T, peer, forwarded, username string) *httptest.ResponseRecorder {
	t.Helper()
	return r.post(t, peer, forwarded, "/v1/accounts/keys", `{"username":"`+username+`"}`)
}

func (r *accountRig) count(t *testing.T, query string) int {
	t.Helper()
	var n int
	if err := r.pool.QueryRow(t.Context(), query).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func requireRefusal(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), `"account.client-rate-limited"`) {
		t.Fatalf("want 429 account.client-rate-limited, got %d %s", rec.Code, rec.Body.String())
	}
	seconds, err := strconv.Atoi(rec.Header().Get("Retry-After"))
	if err != nil || seconds < 1 || seconds > 3600 {
		t.Fatalf("Retry-After = %q, want the remaining window in seconds", rec.Header().Get("Retry-After"))
	}
}

func TestCreationClientCapLeavesOtherClientsAndGlobalBudgetOnSQL(t *testing.T) {
	rig := newAccountRig(t, nil)
	const attacker, neighbour = "198.51.100.7:40000", "203.0.113.9:40000"
	for i := 0; i < domain.MaxKeyAccountsPerClientPerHour; i++ {
		if rec := rig.create(t, attacker, "", fmt.Sprintf("flood%d", i)); rec.Code != http.StatusCreated {
			t.Fatalf("creation %d = %d %s", i, rec.Code, rec.Body.String())
		}
	}
	// The sixth and every later request from the same client is refused
	// before any account work, including the email sign-up path.
	for i := 0; i < 40; i++ {
		requireRefusal(t, rig.create(t, attacker, "", fmt.Sprintf("refused%d", i)))
	}
	requireRefusal(t, rig.post(t, attacker, "", "/v1/accounts/keys/signup",
		`{"name":"Ana Silva","email":"ana@example.invalid","code":"123456"}`))
	if rec := rig.create(t, neighbour, "", "neighbour"); rec.Code != http.StatusCreated {
		t.Fatalf("another client was blocked: %d %s", rec.Code, rec.Body.String())
	}
	// Refused requests consumed nothing from the national budget.
	if got := rig.count(t, "SELECT count(*) FROM account_key_admission_events"); got != domain.MaxKeyAccountsPerClientPerHour+1 {
		t.Fatalf("global admissions = %d, want %d", got, domain.MaxKeyAccountsPerClientPerHour+1)
	}
	if got := rig.count(t, "SELECT count(*) FROM accounts"); got != domain.MaxKeyAccountsPerClientPerHour+1 {
		t.Fatalf("accounts = %d, want %d", got, domain.MaxKeyAccountsPerClientPerHour+1)
	}
	// Only keyed digests reach storage, never the client address.
	if got := rig.count(t, "SELECT count(*) FROM identity_rate_windows WHERE subject_digest LIKE '%198.51.100%' OR subject_digest LIKE '%203.0.113%'"); got != 0 {
		t.Fatalf("%d rate windows store a raw client address", got)
	}
}

// An IPv6 line has 2^64 addresses in its /64 and often a whole /48. Neither
// buys more account creations; another customer's network is not affected.
func TestIPv6NetworkSharesOneCreationAllowanceOnSQL(t *testing.T) {
	rig := newAccountRig(t, nil)
	n := 0
	create := func(address string) *httptest.ResponseRecorder {
		n++
		return rig.create(t, "["+address+"]:40000", "", fmt.Sprintf("line%d", n))
	}
	for i := range domain.MaxKeyAccountsPerClientPerHour {
		if rec := create(fmt.Sprintf("2001:db8:1:1::%x", i+1)); rec.Code != http.StatusCreated {
			t.Fatalf("creation %d = %d %s", i, rec.Code, rec.Body.String())
		}
	}
	requireRefusal(t, create("2001:db8:1:1:ffff::1"))
	// Other /64 networks of the same /48 share a second, larger allowance.
	created := domain.MaxKeyAccountsPerClientPerHour
	for network := 2; network < 12; network++ {
		for i := range domain.MaxKeyAccountsPerClientPerHour {
			if rec := create(fmt.Sprintf("2001:db8:1:%x::%x", network, i+1)); rec.Code == http.StatusCreated {
				created++
			} else {
				requireRefusal(t, rec)
			}
		}
	}
	if want := identitydomain.WideClientFactor * domain.MaxKeyAccountsPerClientPerHour; created != want {
		t.Fatalf("one /48 created %d accounts, want %d", created, want)
	}
	if rec := create("2001:db8:2:1::1"); rec.Code != http.StatusCreated {
		t.Fatalf("another /48 was blocked: %d %s", rec.Code, rec.Body.String())
	}
	// The refusals reached neither the national budget nor storage.
	if got := rig.count(t, "SELECT count(*) FROM account_key_admission_events"); got != created+1 {
		t.Fatalf("national admissions = %d, want %d", got, created+1)
	}
	if got := rig.count(t, "SELECT count(*) FROM identity_rate_windows WHERE subject_digest LIKE '%2001:db8%'"); got != 0 {
		t.Fatalf("%d rate windows store a client network", got)
	}
}

// Twenty wrong recoveries end one client's hour, whichever addresses it
// tries. The owner recovers from another network with the same code.
func TestRecoveryClientCapOnSQL(t *testing.T) {
	rig := newAccountRig(t, nil)
	const attacker = "198.51.100.60:43000"
	recover := func(peer, email, code string) *httptest.ResponseRecorder {
		return rig.post(t, peer, "", "/v1/accounts/recovery", `{"email":"`+email+`","code":"`+code+`"}`)
	}
	for i := range domain.MaxRecoveriesPerClientPerHour {
		if rec := recover(attacker, fmt.Sprintf("target%d@example.invalid", i), "000000"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("recovery %d = %d %s", i, rec.Code, rec.Body.String())
		}
	}
	for i := range 10 {
		requireRefusal(t, recover(attacker, fmt.Sprintf("more%d@example.invalid", i), "000000"))
	}
	if rec := recover("203.0.113.60:43000", "owner@example.invalid", "000000"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("another client was blocked: %d %s", rec.Code, rec.Body.String())
	}
}

func TestForwardedClientIsBilledOnlyBehindTrustedProxyOnSQL(t *testing.T) {
	proxy := netip.MustParsePrefix("10.42.0.1/32")
	rig := newAccountRig(t, []netip.Prefix{proxy})
	const edge = "10.42.0.1:51000"
	// Behind the trusted proxy each forwarded client has its own allowance.
	for i := 0; i < domain.MaxKeyAccountsPerClientPerHour; i++ {
		if rec := rig.create(t, edge, "198.51.100.20", fmt.Sprintf("viaedge%d", i)); rec.Code != http.StatusCreated {
			t.Fatalf("forwarded creation %d = %d", i, rec.Code)
		}
	}
	requireRefusal(t, rig.create(t, edge, "198.51.100.20", "viaedgeover"))
	// A client-asserted earlier hop cannot pick another subject: only the
	// address the trusted proxy appended is billed.
	requireRefusal(t, rig.create(t, edge, "192.0.2.99, 198.51.100.20", "viaedgespoof"))
	if rec := rig.create(t, edge, "198.51.100.21", "viaedgeother"); rec.Code != http.StatusCreated {
		t.Fatalf("second forwarded client blocked: %d", rec.Code)
	}
	// An untrusted peer bills itself whatever it forwards.
	const direct = "192.0.2.50:52000"
	for i := 0; i < domain.MaxKeyAccountsPerClientPerHour; i++ {
		if rec := rig.create(t, direct, fmt.Sprintf("198.51.100.%d", 100+i), fmt.Sprintf("direct%d", i)); rec.Code != http.StatusCreated {
			t.Fatalf("direct creation %d = %d", i, rec.Code)
		}
	}
	requireRefusal(t, rig.create(t, direct, "198.51.100.200", "directover"))
	requireRefusal(t, rig.create(t, direct, "", "directbare"))
	if got := rig.count(t, "SELECT count(*) FROM accounts"); got != 2*domain.MaxKeyAccountsPerClientPerHour+1 {
		t.Fatalf("accounts = %d", got)
	}
}

func TestConcurrentCreationsFromOneClientNeverExceedCapOnSQL(t *testing.T) {
	rig := newAccountRig(t, nil)
	const racers = 40
	var created, refused atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			rec := rig.create(t, "198.51.100.30:41000", "", fmt.Sprintf("racer%d", i))
			switch rec.Code {
			case http.StatusCreated:
				created.Add(1)
			case http.StatusTooManyRequests:
				refused.Add(1)
			default:
				t.Errorf("racer %d = %d %s", i, rec.Code, rec.Body.String())
			}
		}(i)
	}
	close(start)
	wg.Wait()
	if created.Load() != domain.MaxKeyAccountsPerClientPerHour || refused.Load() != racers-domain.MaxKeyAccountsPerClientPerHour {
		t.Fatalf("created %d refused %d, want %d and %d", created.Load(), refused.Load(),
			domain.MaxKeyAccountsPerClientPerHour, racers-domain.MaxKeyAccountsPerClientPerHour)
	}
	if got := rig.count(t, "SELECT count(*) FROM account_key_admission_events"); got != domain.MaxKeyAccountsPerClientPerHour {
		t.Fatalf("global admissions = %d", got)
	}
}

func TestCodeClientCapProtectsMailBudgetOnSQL(t *testing.T) {
	rig := newAccountRig(t, nil)
	const attacker, member = "198.51.100.40:42000", "203.0.113.40:42000"
	for i := 0; i < domain.MaxCodesPerClientPerHour; i++ {
		rec := rig.post(t, attacker, "", "/v1/accounts/email/codes", fmt.Sprintf(`{"email":"victim%d@example.invalid"}`, i))
		if rec.Code != http.StatusAccepted {
			t.Fatalf("code %d = %d", i, rec.Code)
		}
	}
	for i := 0; i < 30; i++ {
		requireRefusal(t, rig.post(t, attacker, "", "/v1/accounts/email/codes", fmt.Sprintf(`{"email":"more%d@example.invalid"}`, i)))
	}
	if got := rig.mail.sent.Load(); got != domain.MaxCodesPerClientPerHour {
		t.Fatalf("mail sent = %d, want %d", got, domain.MaxCodesPerClientPerHour)
	}
	// Another client still gets its code; the address dimension keeps the
	// identical 202 even when its own per-address limits absorb a request.
	for i := 0; i < domain.MaxCodesPerAddressPerHour+1; i++ {
		if rec := rig.post(t, member, "", "/v1/accounts/email/codes", `{"email":"member@example.invalid"}`); rec.Code != http.StatusAccepted {
			t.Fatalf("member request %d = %d", i, rec.Code)
		}
	}
	if got := rig.count(t, "SELECT count(*) FROM account_email_codes"); got != domain.MaxCodesPerClientPerHour+1 {
		t.Fatalf("issued codes = %d, want %d (cooldown holds the member's resends)", got, domain.MaxCodesPerClientPerHour+1)
	}
	// Concurrent requests from a fresh client never exceed its allowance.
	var accepted atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 3*domain.MaxCodesPerClientPerHour; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			rec := rig.post(t, "198.51.100.41:42000", "", "/v1/accounts/email/codes", fmt.Sprintf(`{"email":"race%d@example.invalid"}`, i))
			if rec.Code == http.StatusAccepted {
				accepted.Add(1)
			} else if rec.Code != http.StatusTooManyRequests {
				t.Errorf("racing code request = %d", rec.Code)
			}
		}(i)
	}
	wg.Wait()
	if accepted.Load() != domain.MaxCodesPerClientPerHour {
		t.Fatalf("concurrent accepted = %d, want %d", accepted.Load(), domain.MaxCodesPerClientPerHour)
	}
}

// The digest of a client lasts one UTC day. Within a day it is one subject, so
// the allowance holds; the next day nothing links the new digest to the old.
func TestClientDigestLastsOneDayOnSQL(t *testing.T) {
	rig := newAccountRig(t, nil)
	creation, _, err := Account(rig.pool, []byte(strings.Repeat("k", 32)), nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 25, 22, 0, 0, 0, time.UTC)
	creation.now = func() time.Time { return now }
	spend := func() time.Duration {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/v1/accounts/keys", nil)
		req.RemoteAddr = "198.51.100.80:40000"
		retry, err := creation.Spend(req)
		if err != nil {
			t.Fatal(err)
		}
		return retry
	}
	for i := range domain.MaxKeyAccountsPerClientPerHour {
		if retry := spend(); retry != 0 {
			t.Fatalf("request %d refused for %v", i, retry)
		}
	}
	// The same moment in another time zone is the same day.
	now = now.Add(time.Hour).In(time.FixedZone("ahead", 5*60*60))
	if spend() == 0 {
		t.Fatal("the allowance grew within a day")
	}
	now = now.Add(time.Hour)
	if retry := spend(); retry != 0 {
		t.Fatalf("first request of the next day refused for %v", retry)
	}
	if got := rig.count(t, "SELECT count(*) FROM identity_rate_windows"); got != 2 {
		t.Fatalf("subjects = %d, want one for each day", got)
	}
	if got := rig.count(t, "SELECT count(DISTINCT right(subject_digest, 64)) FROM identity_rate_windows"); got != 2 {
		t.Fatalf("distinct digests = %d, want one for each day", got)
	}
}
