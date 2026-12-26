package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
)

type fakeFactors struct {
	err     error
	account string
	code    string
	proof   app.KeyProof
	need    domain.Permission
}

func (f *fakeFactors) SecondFactorStatus(context.Context, string) (app.SecondFactor, error) {
	return app.SecondFactor{State: app.SecondFactorActive, RecoveryLeft: 9}, f.err
}

func (f *fakeFactors) BeginSecondFactor(_ context.Context, m app.Mutation, proof app.KeyProof, account string) (app.Enrolment, error) {
	f.account, f.need, f.proof = account, m.Need, proof
	if m.Now.IsZero() {
		return app.Enrolment{}, domain.ErrInvalid
	}
	return app.Enrolment{Secret: "SYNTHETIC", URI: "otpauth://totp/synthetic", RecoveryCodes: []string{"aaaa-bbbb-cccc-dddd"}}, f.err
}

func (f *fakeFactors) ConfirmSecondFactor(_ context.Context, _ app.Mutation, code string) error {
	f.code = code
	return f.err
}

func (f *fakeFactors) DisableSecondFactor(_ context.Context, _ app.Mutation, code string) error {
	f.code = code
	return f.err
}

func withFactors(store *fakeStore, factors *fakeFactors) Handler {
	handler := testHandler(store, nil)
	handler.Service.Factors = factors
	return handler
}

const factorPath = "/v1/admin/second-factor"

// B-BR-BO-60: without the feature the routes do not exist.
func TestSecondFactorRoutesAbsentWhenOff(t *testing.T) {
	handler := testHandler(successStore(), nil)
	for _, req := range []*http.Request{
		sessionRequest(http.MethodGet, factorPath, ""),
		sessionRequest(http.MethodPost, factorPath, `{}`),
		sessionRequest(http.MethodPost, factorPath+"/confirm", `{"code":"123456"}`),
		sessionRequest(http.MethodPost, factorPath+"/disable", `{"code":"123456"}`),
	} {
		if w := serve(t, handler, req); w.Code != http.StatusNotFound {
			t.Errorf("%s %s: %d", req.Method, req.URL.Path, w.Code)
		}
	}
}

// B-BR-BO-62..66.
func TestSecondFactorRoutes(t *testing.T) {
	factors := &fakeFactors{}
	handler := withFactors(successStore(), factors)
	want := func(req *http.Request, status int, body string) {
		t.Helper()
		w := serve(t, handler, req)
		if w.Code != status || !strings.Contains(w.Body.String(), body) || w.Header().Get("Cache-Control") != "no-store" || len(w.Result().Cookies()) != 0 {
			t.Errorf("%s %s: %d %s", req.Method, req.URL.Path, w.Code, w.Body.String())
		}
	}
	want(sessionRequest(http.MethodGet, factorPath, ""), 200, `{"state":"ACTIVE","recovery_codes_left":9}`)
	start := `{"key":"` + testKey + `"}`
	want(sessionRequest(http.MethodPost, factorPath, start), 201, `{"secret":"SYNTHETIC","otpauth_uri":"otpauth://totp/synthetic","recovery_codes":["aaaa-bbbb-cccc-dddd"]}`)
	if factors.account != "owner" || factors.need != domain.OwnSession || factors.proof.PresentedHash != domain.HashKey(testKey) || !factors.proof.Verify() {
		t.Errorf("begin got %q %q", factors.account, factors.need)
	}
	for _, body := range []string{`{}`, `{"key":""}`, `{"key":"` + strings.Repeat("k", 257) + `"}`} {
		want(sessionRequest(http.MethodPost, factorPath, body), 400, "admin.invalid")
	}
	want(sessionRequest(http.MethodPost, factorPath+"/confirm", `{"code":" 123456 "}`), 204, "")
	if factors.code != "123456" {
		t.Errorf("code %q", factors.code)
	}
	want(sessionRequest(http.MethodPost, factorPath+"/disable", `{"code":"123456"}`), 204, "")
	for _, path := range []string{factorPath + "/confirm", factorPath + "/disable"} {
		for _, body := range []string{`{}`, `{"code":" "}`, `{"code":"` + strings.Repeat("1", 65) + `"}`, `{"code":"1","x":1}`} {
			want(sessionRequest(http.MethodPost, path, body), 400, "admin.invalid")
		}
		for _, header := range []string{"Origin", csrfHeader} {
			req := sessionRequest(http.MethodPost, path, `{"code":"123456"}`)
			req.Header.Del(header)
			want(req, 403, "admin.csrf")
		}
	}
	// A refused code must not read as a lost session, so it is never 401.
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{domain.ErrCodeRefused, 403, "admin.code-refused"},
		{domain.ErrCodeRequired, 403, "admin.code-required"},
		{domain.ErrKeyRefused, 403, "admin.key-refused"},
		{domain.ErrState, 409, "team.state"},
		{&domain.RateLimitedError{RetryAfter: time.Minute}, 429, "admin.rate-limited"},
	} {
		factors.err = tc.err
		want(sessionRequest(http.MethodPost, factorPath+"/disable", `{"code":"123456"}`), tc.status, tc.code)
	}
	anonymous := httptest.NewRequest(http.MethodGet, factorPath, nil)
	anonymous.RemoteAddr = "198.51.100.10:4321"
	want(anonymous, 401, "admin.denied")
}

// B-BR-BO-61 and 65: the login carries the code to the store.
func TestLoginCarriesTheCode(t *testing.T) {
	store := successStore()
	handler := withFactors(store, &fakeFactors{})
	if w := serve(t, handler, loginRequest(`{"key":"`+testKey+`","code":" 123456 "}`)); w.Code != 200 || store.loginCode != "123456" {
		t.Fatalf("%d %q", w.Code, store.loginCode)
	}
	if w := serve(t, handler, loginRequest(`{"key":"`+testKey+`","code":"`+strings.Repeat("1", 65)+`"}`)); w.Code != 400 {
		t.Fatalf("long code %d", w.Code)
	}
	asked := 0
	handler.CodeAsked = func(*http.Request) { asked++ }
	for err, code := range map[error]string{domain.ErrCodeRequired: "admin.code-required", domain.ErrCodeRefused: "admin.code-refused", domain.ErrDenied: "admin.denied"} {
		store.loginErr = err
		w := serve(t, handler, loginRequest(`{"key":"`+testKey+`"}`))
		if (w.Code == 403) != (err != domain.ErrDenied) || !strings.Contains(w.Body.String(), code) || len(w.Result().Cookies()) != 0 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	if asked != 1 {
		t.Fatalf("a code was asked for %d times", asked)
	}
}
