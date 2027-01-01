package http

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/domain"
	"github.com/go-chi/chi/v5"
)

type timedRegistrar struct {
	noRegistrar
	challenge domain.Challenge
}

func (r timedRegistrar) IssueChallenge(context.Context, string, string) (domain.Challenge, error) {
	return r.challenge, nil
}

// BR-TIME-006: the challenge answer exposes the exact server instant that
// produced expires_at, so a skewed device can sign with the server clock.
func TestChallengeReturnsServerTime(t *testing.T) {
	fixed := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	fp := "fp:" + strings.Repeat("a", 64)
	ch := domain.Challenge{ID: "ch-1", Nonce: "ch-1.client-1", Fingerprint: fp, Purpose: "SIGN", ExpiresAt: fixed.Add(domain.ChallengeTTL)}
	router := chi.NewRouter()
	Handler{Registrar: timedRegistrar{challenge: ch}, Authority: "test.invalid", QuotaSecret: []byte(strings.Repeat("a", 32)),
		CheckQuota: func(context.Context, string, string) (time.Duration, error) { return 0, nil },
		Now:        func() time.Time { return fixed }}.RegisterRoutes(router)
	req := httptest.NewRequest(http.MethodPost, "/v1/identity/challenges", strings.NewReader(`{"fingerprint":"`+fp+`","purpose":"SIGN"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["server_time"] != fixed.Format(time.RFC3339) || body["expires_at"] != fixed.Add(domain.ChallengeTTL).Format(time.RFC3339) {
		t.Fatal("challenge times", body)
	}
}
