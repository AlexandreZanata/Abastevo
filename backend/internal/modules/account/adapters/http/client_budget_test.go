package http

import (
	"encoding/json"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
)

// fakeBudget records spends and answers with a scripted verdict.
type fakeBudget struct {
	spent atomic.Int32
	retry time.Duration
	err   error
}

func (b *fakeBudget) spend(*http.Request) (time.Duration, error) {
	b.spent.Add(1)
	return b.retry, b.err
}

func TestKeyCreationClientRefusalCreatesNothing(t *testing.T) {
	h := testKeyHandler()
	budget := &fakeBudget{retry: 89*time.Second + 500*time.Millisecond}
	h.CreationBudget = budget.spend
	rec := call(t, h, "POST", "/v1/accounts/keys", `{"username":"Ana123"}`)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429 (%s)", rec.Code, rec.Body.String())
	}
	if got := errorCode(t, rec.Body.Bytes()); got != "account.client-rate-limited" {
		t.Fatalf("code = %q", got)
	}
	if got := rec.Header().Get("Retry-After"); got != "90" {
		t.Fatalf("Retry-After = %q, want the window remainder rounded up", got)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("refusal must be no-store")
	}
	// The refused request reserved nothing: the same username is still free.
	budget.retry = 0
	if rec := call(t, h, "POST", "/v1/accounts/keys", `{"username":"Ana123"}`); rec.Code != http.StatusCreated {
		t.Fatalf("admitted creation = %d (%s)", rec.Code, rec.Body.String())
	}
	if got := budget.spent.Load(); got != 2 {
		t.Fatalf("budget spent %d times, want 2", got)
	}
}

func TestClientBudgetFailureIsUnavailable(t *testing.T) {
	h := testKeyHandler()
	h.CreationBudget = (&fakeBudget{err: errors.New("dial tcp: database down")}).spend
	rec := call(t, h, "POST", "/v1/accounts/keys", `{"username":"Ana123"}`)
	if rec.Code != http.StatusServiceUnavailable || errorCode(t, rec.Body.Bytes()) != "account.unavailable" {
		t.Fatalf("budget failure = %d %s, want 503 account.unavailable", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Retry-After") != "" {
		t.Fatal("an unavailable budget must not promise a retry time")
	}
	h.CreationBudget = nil
	if rec := call(t, h, "POST", "/v1/accounts/keys", `{"username":"Ana123"}`); rec.Code != http.StatusCreated {
		t.Fatalf("failed budget created the account: second creation = %d", rec.Code)
	}
}

func TestMalformedRequestsSpendNoClientBudget(t *testing.T) {
	h, _ := testHandler()
	creation, codes := &fakeBudget{}, &fakeBudget{}
	h.CreationBudget, h.CodeBudget = creation.spend, codes.spend
	for _, tc := range []struct{ path, body string }{
		{"/v1/accounts/keys", `{"username":""}`},
		{"/v1/accounts/keys/signup", `{"name":"Ana Silva","email":"a@example.invalid","code":"12"}`},
		{"/v1/accounts/email/codes", `{"email":"not-an-address"}`},
	} {
		if rec := call(t, h, "POST", tc.path, tc.body); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s malformed = %d", tc.path, rec.Code)
		}
	}
	if creation.spent.Load() != 0 || codes.spent.Load() != 0 {
		t.Fatalf("malformed requests spent budgets: creation %d codes %d", creation.spent.Load(), codes.spent.Load())
	}
}

func TestCodeClientRefusalSendsNoMailAndLeaksNothing(t *testing.T) {
	h, mail := testHandler()
	codes, creation := &fakeBudget{retry: 30 * time.Minute}, &fakeBudget{}
	h.CodeBudget, h.CreationBudget = codes.spend, creation.spend
	var bodies []string
	for _, address := range []string{"case-01@example.invalid", "nobody@example.invalid"} {
		rec := call(t, h, "POST", "/v1/accounts/email/codes", `{"email":"`+address+`"}`)
		if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "1800" {
			t.Fatalf("refused code request = %d Retry-After %q", rec.Code, rec.Header().Get("Retry-After"))
		}
		if errorCode(t, rec.Body.Bytes()) != "account.client-rate-limited" {
			t.Fatalf("refusal code = %s", rec.Body.String())
		}
		bodies = append(bodies, rec.Body.String())
	}
	// The refusal depends on the client only, never on the address.
	if bodies[0] != bodies[1] {
		t.Fatal("per-client refusal differs between addresses")
	}
	if len(mail.sent) != 0 {
		t.Fatalf("refused requests sent %d messages", len(mail.sent))
	}
	codes.retry = 0
	if rec := call(t, h, "POST", "/v1/accounts/email/codes", `{"email":"case-01@example.invalid"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("admitted code request = %d", rec.Code)
	}
	if len(mail.sent) != 1 {
		t.Fatalf("admitted request sent %d messages, want 1", len(mail.sent))
	}
	if creation.spent.Load() != 0 {
		t.Fatal("code requests spent the creation budget")
	}
}

func TestSignUpClientRefusalKeepsTheCode(t *testing.T) {
	h, _ := testHandler()
	creation, codes := &fakeBudget{retry: time.Minute}, &fakeBudget{}
	h.CreationBudget, h.CodeBudget = creation.spend, codes.spend
	if rec := call(t, h, "POST", "/v1/accounts/email/codes", `{"email":"case-02@example.invalid"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("code request = %d", rec.Code)
	}
	body := `{"name":"Ana Silva","email":"case-02@example.invalid","code":"482916"}`
	rec := call(t, h, "POST", "/v1/accounts/keys/signup", body)
	if rec.Code != http.StatusTooManyRequests || errorCode(t, rec.Body.Bytes()) != "account.client-rate-limited" {
		t.Fatalf("refused sign-up = %d %s", rec.Code, rec.Body.String())
	}
	// The refusal ran before the code was consumed or an attempt counted.
	creation.retry = 0
	if rec := call(t, h, "POST", "/v1/accounts/keys/signup", body); rec.Code != http.StatusCreated {
		t.Fatalf("sign-up after the window = %d (%s)", rec.Code, rec.Body.String())
	}
	if codes.spent.Load() != 1 || creation.spent.Load() != 2 {
		t.Fatalf("budgets spent: codes %d creation %d", codes.spent.Load(), creation.spent.Load())
	}
}

// Recovery accepts a six-digit code, so one client may try only so often. The
// refusal comes before the code check: it costs the owner neither the code
// nor one of its attempts, and it never depends on the address.
func TestRecoveryClientRefusalKeepsTheCode(t *testing.T) {
	h, _ := testHandler()
	const address = "case-03@example.invalid"
	if rec := call(t, h, "POST", "/v1/accounts/email/codes", `{"email":"`+address+`"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("code request = %d", rec.Code)
	}
	recovery, creation := &fakeBudget{retry: time.Minute}, &fakeBudget{}
	h.RecoveryBudget, h.CreationBudget = recovery.spend, creation.spend
	if rec := call(t, h, "POST", "/v1/accounts/recovery", `{"email":"`+address+`","code":"12"}`); rec.Code != http.StatusBadRequest || recovery.spent.Load() != 0 {
		t.Fatalf("malformed recovery = %d, spent %d", rec.Code, recovery.spent.Load())
	}
	for _, email := range []string{address, "nobody@example.invalid"} {
		for range 2 * domain.CodeMaxAttempts {
			rec := call(t, h, "POST", "/v1/accounts/recovery", `{"email":"`+email+`","code":"000000"}`)
			if rec.Code != http.StatusTooManyRequests || errorCode(t, rec.Body.Bytes()) != "account.client-rate-limited" || rec.Header().Get("Retry-After") != "60" {
				t.Fatalf("refused recovery = %d %s", rec.Code, rec.Body.String())
			}
		}
	}
	recovery.retry = 0
	rec := call(t, h, "POST", "/v1/accounts/recovery", `{"email":"`+address+`","code":"482916"}`)
	if errorCode(t, rec.Body.Bytes()) != "account.recovery-no-account" {
		t.Fatalf("right code after the refusals = %d %s", rec.Code, rec.Body.String())
	}
	if creation.spent.Load() != 0 {
		t.Fatal("recovery spent the creation budget")
	}
}

func TestKeyLoginSpendsNoCreationBudget(t *testing.T) {
	h := testKeyHandler()
	rec := call(t, h, "POST", "/v1/accounts/keys", `{"username":"Ana123"}`)
	var created struct {
		AccountKey string `json:"account_key"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.AccountKey == "" {
		t.Fatalf("creation: %d %v", rec.Code, err)
	}
	h.CreationBudget = (&fakeBudget{retry: time.Hour}).spend
	if rec := call(t, h, "POST", "/v1/accounts/keys/login", `{"account_key":"`+created.AccountKey+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("login with a spent creation budget = %d", rec.Code)
	}
}
