package http

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters/auth"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/profile"
	"github.com/go-chi/chi/v5"
)

// rotationProbe knows the challenges and counts the rotations it receives.
type rotationProbe struct {
	noRegistrar
	challenges map[string]domain.Challenge
	rotations  int
}

func (p *rotationProbe) Challenge(_ context.Context, id, _ string) (domain.Challenge, error) {
	return p.challenges[id], nil
}

func (p *rotationProbe) Rotate(context.Context, domain.RotationRequest) (domain.Rotation, error) {
	p.rotations++
	return domain.Rotation{}, nil
}

// Both proofs of a rotation cover the content type, so the request carries one
// value, like every other signed request with a body.
func TestRotationTakesOneContentType(t *testing.T) {
	// The base point of P-256 is a valid public key.
	newKey := jwk{Kty: "EC", Crv: "P-256", X: "axfR8uEsQkf4vOblY6RA8ncDfYEt6zOg9KE5RdiYwpY", Y: "T-NC4v4af5uO5-tKfA-eFivOM1drMV7Oy7ZAaDe_UfU"}
	newFp, err := profile.Thumbprint(newKey.X, newKey.Y)
	if err != nil {
		t.Fatal(err)
	}
	oldFp := "fp:" + strings.Repeat("a", 64)
	probe := &rotationProbe{challenges: map[string]domain.Challenge{
		"old": {ID: "old", Nonce: "old.nonce", Fingerprint: oldFp},
		"new": {ID: "new", Nonce: "new.nonce", Fingerprint: newFp},
	}}
	router := chi.NewRouter()
	Handler{
		Registrar: probe, Authority: "test.invalid", QuotaSecret: []byte(strings.Repeat("a", 32)),
		CheckQuota: func(context.Context, string, string) (time.Duration, error) { return 0, nil },
	}.RegisterRoutes(router)

	const path = "/v1/contributors/me/keys/rotate"
	intent, err := json.Marshal(rotationIntent{NewJWK: newKey, OldChallengeID: "old", NewChallengeID: "new"})
	if err != nil {
		t.Fatal(err)
	}
	created := time.Now().Unix()
	lines := func(fingerprint, nonce string) []string {
		signed := httptest.NewRequest("POST", path, nil)
		signed.Header.Set("Content-Type", "application/json")
		return auth.BaseLines(signed, "test.invalid", strconv.FormatInt(created, 10), strconv.FormatInt(created+120, 10), fingerprint, nonce, intent, true)
	}
	body, err := json.Marshal(rotation{
		Old:    rotationProof{ChallengeID: "old", Lines: lines(oldFp, "old.nonce"), Signature: "signature"},
		NewJWK: newKey,
		New:    rotationProof{ChallengeID: "new", Lines: lines(newFp, "new.nonce"), Signature: "signature"},
	})
	if err != nil {
		t.Fatal(err)
	}
	send := func(contentTypes ...string) int {
		req := httptest.NewRequest("POST", path, strings.NewReader(string(body)))
		req.Header["Content-Type"] = contentTypes
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec.Code
	}
	if code := send("application/json", "text/plain"); code != 401 || probe.rotations != 0 {
		t.Errorf("two content types: status %d, %d rotations; want a refused proof", code, probe.rotations)
	}
	if code := send("application/json"); code != 200 || probe.rotations != 1 {
		t.Errorf("one content type: status %d, %d rotations; want the rotation", code, probe.rotations)
	}
}
