//go:build integration

package http

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	evidencehttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/http"
	evidenceapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/application"
	identityauth "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters/auth"
	legal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/legalterms"
)

func bindEvaluationAccount(t *testing.T, pool *pgxpool.Pool, owner *signedCaller) {
	t.Helper()
	const accountID = "00000000-0000-4000-8000-000000000109"
	if _, err := pool.Exec(t.Context(), `INSERT INTO accounts(id, alias, status)
		VALUES ($1, 'synthetic-ocr-authorization', 'active')`, accountID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO account_contributor_bindings(account_id, contributor_id, key_fingerprint)
		VALUES ($1, $2, $3)`, accountID, owner.id, owner.fp); err != nil {
		t.Fatal(err)
	}
}

func TestOCREvaluationGrantRequiresBoundSignedOwnerAndExactCurrentTerms(t *testing.T) {
	const grant = "/v1/privacy/training-consent/grant"
	router, pool := signedConsentFixtureFor(t, "api.example.invalid", publishedConsentTerms{})
	owner := enrollSignedCaller(t, pool)
	payload := fmt.Sprintf(`{"terms_version":%q,"terms_digest":%q,"revision":1}`, legal.Version, legal.Digest)
	if w := doSigned(t, router, httptest.NewRequest(http.MethodPost, grant, strings.NewReader(payload))); w.Code != http.StatusUnauthorized {
		t.Fatalf("unsigned grant: %d", w.Code)
	}
	send := func(body string, expected int) {
		t.Helper()
		w := doSigned(t, router, signedConsentRequest(t, pool, owner, http.MethodPost, grant, body))
		if w.Code != expected {
			t.Fatalf("grant: %d, want %d", w.Code, expected)
		}
		if expected == http.StatusOK {
			var receipt struct {
				Purpose   string `json:"purpose"`
				DecidedAt string `json:"decided_at"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &receipt); err != nil || receipt.Purpose != "OCR_EVALUATION" {
				t.Fatalf("evaluation receipt purpose = %q, err = %v", receipt.Purpose, err)
			}
			if at, err := time.Parse(time.RFC3339Nano, receipt.DecidedAt); err != nil || at.IsZero() {
				t.Fatalf("evaluation receipt time = %q, err = %v", receipt.DecidedAt, err)
			}
		}
	}
	send(payload, http.StatusUnauthorized)
	bindEvaluationAccount(t, pool, owner)
	send(grantBody(1), http.StatusBadRequest)
	send(payload, http.StatusOK)
	send(payload, http.StatusOK)
	const revoke = "/v1/privacy/training-consent/revoke"
	decision := doSigned(t, router, signedConsentRequest(t, pool, owner, http.MethodPost, revoke, `{"revision":2}`))
	if decision.Code != http.StatusOK {
		t.Fatalf("withdrawal: %d", decision.Code)
	}
	send(payload, http.StatusConflict)
}

func TestOCREvaluationSelectionIsCoveredByTheUploadProof(t *testing.T) {
	const path = "/v1/uploads"
	router, pool := signedConsentFixture(t)
	owner := enrollSignedCaller(t, pool)
	verifier := identityauth.Verifier{Pool: pool, Authority: "api.example.invalid"}
	calls := 0
	evidencehttp.Handler{
		Authenticate: func(r *http.Request) (evidenceapp.Caller, error) {
			id, err := verifier.Verify(r.Context(), r)
			if err != nil {
				return evidenceapp.Caller{}, err
			}
			return evidenceapp.Caller{ContributorID: id.ContributorID}, nil
		},
		Reserve: func(_ context.Context, who evidenceapp.Caller, in evidenceapp.Intent, _ []byte) (evidenceapp.Result, error) {
			calls++
			if who.ContributorID != owner.id || in.OCREvaluationConsentRevision != 3 {
				t.Fatalf("unexpected caller or revision: %d", in.OCREvaluationConsentRevision)
			}
			return evidenceapp.Result{}, nil
		},
	}.RegisterRoutes(router)
	body := `{"client_submission_id":"one-photo","content_type":"image/jpeg","size_bytes":10,"sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","photo_capture_id":"00000000-0000-4000-8000-000000000101","station_id":"00000000-0000-4000-8000-000000000102","captured_at":"2026-12-28T17:45:00Z","ocr_evaluation_consent_revision":3}`
	tampered := signedConsentRequest(t, pool, owner, http.MethodPost, path, body)
	tampered.Body = io.NopCloser(strings.NewReader(strings.Replace(body, `revision":3`, `revision":4`, 1)))
	if w := doSigned(t, router, tampered); w.Code != http.StatusUnauthorized || calls != 0 {
		t.Fatalf("tampered upload: %d, calls %d", w.Code, calls)
	}
	signed := signedConsentRequest(t, pool, owner, http.MethodPost, path, body)
	if w := doSigned(t, router, signed); w.Code != http.StatusCreated || calls != 1 {
		t.Fatalf("signed upload: %d, calls %d", w.Code, calls)
	}
}
