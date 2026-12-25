package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	accountdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	identityadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters"
	identityauth "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters/auth"
	identitydomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/domain"
	subscriptiondomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// A phone reads a 401 as "the server does not know my key", registers the key
// again and sends its write once more. A database that does not answer says
// nothing about the key, so the whole production router answers 503 then.
func TestSignedRequestsSurviveADatabaseOutage(t *testing.T) {
	for key, value := range map[string]string{"ANPFUEL_ENV": "development", "ANPFUEL_DATABASE_URL": "postgres://synthetic@127.0.0.1:1/synthetic?sslmode=disable", "ANPFUEL_CANONICAL_HOST": "api.example.invalid", "ANPFUEL_ENTERPRISE_ENABLED": "false", "ANPFUEL_FORUM_ENABLED": "false", "ANPFUEL_MAIL_MODE": "off", "ANPFUEL_METRICS_ADDR": "", "ANPFUEL_MAP_DIST_DIR": "", "ANPFUEL_MAP_DIST_PUBLIC_KEYS": "", "ANPFUEL_ADMIN_KEY_SHA256": "", "ANPFUEL_ADMIN_KEY_SHA256_NEXT": "", "ANPFUEL_R2_ENDPOINT": "", "ANPFUEL_R2_BUCKET": "", "ANPFUEL_R2_ACCESS_KEY_ID": "", "ANPFUEL_R2_SECRET_ACCESS_KEY": ""} {
		t.Setenv(key, value)
	}
	stopped := errors.New("synthetic outage checkpoint")
	err := runWithRouterCheck(func(router chi.Router) error {
		for _, call := range []struct{ method, path, code string }{
			{http.MethodPost, "/v1/uploads", "evidence.unavailable"},
			{http.MethodPost, "/v1/observations", "community.unavailable"},
			{http.MethodGet, "/v1/contributors/me/observations", "community.unavailable"},
			{http.MethodGet, "/v1/privacy/training-consent", "privacy.unavailable"},
		} {
			signed := httptest.NewRequest(call.method, call.path, strings.NewReader("{}"))
			for name, value := range map[string]string{
				"Signature": "c2ln", "Signature-Created": "1", "Signature-Expires": "2",
				"Signature-Keyid": "fp:" + strings.Repeat("a", 64), "Signature-Nonce": "id.nonce",
			} {
				signed.Header.Set(name, value)
			}
			answer := httptest.NewRecorder()
			router.ServeHTTP(answer, signed)
			if answer.Code != http.StatusServiceUnavailable || answer.Header().Get("Retry-After") == "" || !strings.Contains(answer.Body.String(), `"`+call.code+`"`) {
				t.Errorf("%s %s with the database down: %d %q %s", call.method, call.path, answer.Code, answer.Header().Get("Retry-After"), answer.Body.String())
			}

			unsigned := httptest.NewRecorder()
			router.ServeHTTP(unsigned, httptest.NewRequest(call.method, call.path, strings.NewReader("{}")))
			if unsigned.Code != http.StatusUnauthorized || !strings.Contains(unsigned.Body.String(), "auth-required") {
				t.Errorf("%s %s without a proof: %d %s", call.method, call.path, unsigned.Code, unsigned.Body.String())
			}
		}
		return stopped
	})
	if !errors.Is(err, stopped) {
		t.Fatal(err)
	}
}

func TestOnlyAJudgedProofRefusesTheCaller(t *testing.T) {
	outage := errors.New("synthetic outage")
	for _, refusal := range []error{identityauth.ErrAuthMissing, identityauth.ErrAuthMalformed, identityauth.ErrAuthDenied, identityauth.ErrAuthReplayed, identityauth.ErrAuthExpired, identitydomain.ErrContributorErased} {
		err := fmt.Errorf("%w: detail", refusal)
		if got := proofError(err); errors.Is(got, httpapi.ErrProofUnchecked) || !errors.Is(got, refusal) {
			t.Errorf("%v became %v", refusal, got)
		}
		if got := signedOwnerError(err); !errors.Is(got, subscriptiondomain.ErrUnauthorized) {
			t.Errorf("%v became %v for a signed account route", refusal, got)
		}
	}
	if got := proofError(outage); !errors.Is(got, httpapi.ErrProofUnchecked) || !errors.Is(got, outage) {
		t.Errorf("an outage became %v", got)
	}
	if got := signedOwnerError(outage); !errors.Is(got, subscriptiondomain.ErrUnavailable) {
		t.Errorf("an outage became %v for a signed account route", got)
	}
	if got := deviceKeyError(fmt.Errorf("%w: %w", identityadapters.ErrKeySourceUnavailable, outage)); !errors.Is(got, accountdomain.ErrKeyUnavailable) {
		t.Errorf("a failed key lookup became %v", got)
	}
	if got := deviceKeyError(pgx.ErrNoRows); errors.Is(got, accountdomain.ErrKeyUnavailable) {
		t.Errorf("an unknown key became %v", got)
	}
}
