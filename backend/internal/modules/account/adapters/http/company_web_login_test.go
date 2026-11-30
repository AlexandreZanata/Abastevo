package http

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
)

type keyLoginReply struct {
	Session struct {
		FamilyID     string `json:"family_id"`
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	} `json:"session"`
}

type errorReply struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func companyWebHandler(clock *testClock) Handler {
	var mu sync.Mutex
	n := 0
	return Handler{Service: &application.Service{
		Clock: clock, Hasher: domain.SHA256Hasher{}, Store: application.NewMemStore(),
		TokenGen: domain.GenerateToken, KeyGen: domain.GenerateAccountKey,
		IDGen: func() (string, error) {
			mu.Lock()
			defer mu.Unlock()
			n++
			return fmt.Sprintf("aaaaaaaa-2222-4222-8222-%012d", n), nil
		},
	}}
}

func createKey(t *testing.T, h Handler, username string) string {
	t.Helper()
	rec := call(t, h, "POST", "/v1/accounts/keys", `{"username":"`+username+`"}`)
	var created struct {
		AccountKey string `json:"account_key"`
	}
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &created) != nil {
		t.Fatalf("key signup status = %d", rec.Code)
	}
	return created.AccountKey
}

func keyLogin(t *testing.T, h Handler, body string) (int, keyLoginReply, errorReply) {
	t.Helper()
	rec := call(t, h, "POST", "/v1/accounts/keys/login", body)
	var ok keyLoginReply
	var refused errorReply
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &ok); err != nil {
			t.Fatal(err)
		}
	} else if err := json.Unmarshal(rec.Body.Bytes(), &refused); err != nil {
		t.Fatal(err)
	}
	return rec.Code, ok, refused
}

func refreshReply(t *testing.T, h Handler, family, token string) (int, errorReply) {
	t.Helper()
	rec := call(t, h, "POST", "/v1/accounts/sessions/refresh", `{"family_id":"`+family+`","refresh_token":"`+token+`"}`)
	var refused errorReply
	if rec.Code != http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &refused); err != nil {
			t.Fatal(err)
		}
	}
	return rec.Code, refused
}

func TestKeyLoginPurposeIsOptionalAndClosed(t *testing.T) {
	h := companyWebHandler(&testClock{now: 1_700_000_000})
	key := createKey(t, h, "purposeclosed")
	for _, body := range []string{
		`{"account_key":"` + key + `"}`,
		`{"account_key":"` + key + `","purpose":null}`,
		`{"account_key":"` + key + `","purpose":"standard"}`,
		`{"account_key":"` + key + `","purpose":"company_web"}`,
	} {
		if status, _, refused := keyLogin(t, h, body); status != http.StatusOK {
			t.Errorf("%s: status = %d (%s), want 200", body, status, refused.Error.Code)
		}
	}
	for _, body := range []string{
		`{"account_key":"` + key + `","purpose":""}`,
		`{"account_key":"` + key + `","purpose":"admin"}`,
		`{"account_key":"` + key + `","purpose":"Company_Web"}`,
		`{"account_key":"` + key + `","purpose":"company-web"}`,
		`{"account_key":"` + key + `","purpose":1}`,
		`{"account_key":"` + key + `","purpose":["company_web"]}`,
		`{"account_key":"` + key + `","purpose":"company_web","purpose":"standard"}`,
	} {
		if status, _, refused := keyLogin(t, h, body); status != http.StatusBadRequest || refused.Error.Code != "account.bad-body" {
			t.Errorf("%s: status = %d (%s), want 400 account.bad-body", body, status, refused.Error.Code)
		}
	}
}

func TestCompanyWebFamilyRefreshMatchesInvalidTokenRefusal(t *testing.T) {
	h := companyWebHandler(&testClock{now: 1_700_000_000})
	key := createKey(t, h, "companyrefresh")
	_, standard, _ := keyLogin(t, h, `{"account_key":"`+key+`"}`)
	invalidStatus, invalid := refreshReply(t, h, standard.Session.FamilyID, "tok-not-a-real-token")
	if invalidStatus != http.StatusUnauthorized || invalid.Error.Code == "" {
		t.Fatalf("invalid refresh status = %d (%s), want 401", invalidStatus, invalid.Error.Code)
	}
	status, company, refused := keyLogin(t, h, `{"account_key":"`+key+`","purpose":"company_web"}`)
	if status != http.StatusOK || company.Session.RefreshToken == "" {
		t.Fatalf("company web login status = %d (%s)", status, refused.Error.Code)
	}
	gotStatus, got := refreshReply(t, h, company.Session.FamilyID, company.Session.RefreshToken)
	if gotStatus != invalidStatus || got != invalid {
		t.Fatalf("company web refresh = %d %+v, want the invalid-token refusal %d %+v", gotStatus, got, invalidStatus, invalid)
	}
	// The refusal neither revokes nor rotates: the access token still
	// proves the account until it expires or is consumed.
	if rec := call(t, h, "POST", "/v1/accounts/profile", `{"family_id":"`+company.Session.FamilyID+`","access_token":"`+company.Session.AccessToken+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("refused refresh changed the company web family: %d", rec.Code)
	}
	if status, _ := refreshReply(t, h, standard.Session.FamilyID, standard.Session.RefreshToken); status != http.StatusOK {
		t.Fatalf("standard refresh status = %d, want 200", status)
	}
}

func TestCompanyWebFamiliesLeaveTheBudgetWhenAccessExpires(t *testing.T) {
	clock := &testClock{now: 1_700_000_000}
	h := companyWebHandler(clock)
	key := createKey(t, h, "companybudget")
	for i := range domain.MaxLiveSessionsPerAccount {
		if status, _, refused := keyLogin(t, h, `{"account_key":"`+key+`","purpose":"company_web"}`); status != http.StatusOK {
			t.Fatalf("company web login %d status = %d (%s)", i, status, refused.Error.Code)
		}
	}
	if status, _, refused := keyLogin(t, h, `{"account_key":"`+key+`"}`); status != http.StatusTooManyRequests || refused.Error.Code != "account.session-budget-exhausted" {
		t.Fatalf("unexpired company web families must count: status = %d (%s)", status, refused.Error.Code)
	}
	clock.mu.Lock()
	clock.now += domain.SessionAccessTTLSeconds
	clock.mu.Unlock()
	for i := range domain.MaxLiveSessionsPerAccount {
		if status, _, refused := keyLogin(t, h, `{"account_key":"`+key+`"}`); status != http.StatusOK {
			t.Fatalf("standard login %d after company web expiry status = %d (%s)", i, status, refused.Error.Code)
		}
	}
	if status, _, refused := keyLogin(t, h, `{"account_key":"`+key+`"}`); status != http.StatusTooManyRequests || refused.Error.Code != "account.session-budget-exhausted" {
		t.Fatalf("standard budget changed: status = %d (%s)", status, refused.Error.Code)
	}
}
