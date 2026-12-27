//go:build integration

package http

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	adminadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters"
	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	adminapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/contributor/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/contributor/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/contributor/domain"
	entadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/entitlement/adapters"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"
)

// TestAdminDecisions_CTB05_CTB12_AnswerAsDocumented: the decisions of the panel
// answer the views of the contract, also when a stored answer is repeated. The
// stored answer keeps its form, so the release before this one reads it too.
func TestAdminDecisions_CTB05_CTB12_AnswerAsDocumented(t *testing.T) {
	pool, ctx := freshDB(t), context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)
	_, file, _, _ := runtime.Caller(0)
	contract, err := openapi3.NewLoader().LoadFromFile(filepath.Join(filepath.Dir(file), "../../../../../../contracts/openapi/v1.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	const origin = "https://admin.example.invalid"
	key := "abv_admin_" + base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	hash, store := admindomain.HashKey(key), adminadapters.NewStore(pool)
	admin := &adminhttp.Handler{Origin: origin, ClientIP: func(*http.Request) (string, error) { return "198.51.100.12", nil },
		Service: &adminapp.Service{Store: store, Keys: []admindomain.ConfiguredKey{{Hash: hash, Fingerprint: admindomain.Fingerprint(hash)}}}}
	login, err := admin.Service.Login(ctx, key, strings.Repeat("a", 64), "req")
	if err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	router.Group(func(g chi.Router) {
		g.Use(admin.AdminMiddleware()...)
		AdminHandler{Admin: admin, Service: &application.Service{
			Store: adapters.NewStore(pool), GitHub: stubGitHubStats{err: errors.New("down")}, Grants: entadapters.NewStore(pool), Runner: store,
			Repo: "owner/repo", Clock: func() time.Time { return now }, NewID: func() (string, error) { return newID(t), nil },
		}}.RegisterRoutes(g)
	})
	claim := func(github string) (account, id string) {
		account, id = newID(t), newID(t)
		if _, err := pool.Exec(ctx, "INSERT INTO accounts(id,alias,status) VALUES($1,$2,'active')", account, "synthetic-"+account); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO contributor_claims(id,account_id,operation_id,github_login,code,state,proof_status,gist_id,created_at,expires_at)
			VALUES($1,$2,$3,$4,'abastevo-contributor-ABCDEFGHIJKLMNOP','PENDING','UNVERIFIED','a1',$5,$6)`, id, account, newID(t), github, now.Add(-time.Minute), now.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		return account, id
	}
	approvedAccount, approved := claim("octocat")
	rejectedAccount, rejected := claim("hubot")
	profile := seedPublic(t, pool, "Ana", "PUBLIC", true, true, nil, now.Add(-time.Hour), "")

	for _, tc := range []struct {
		path, body, schema string
		want               map[string]any
	}{
		{"contributor-claims/" + approved + "/approve", `{"reason":"synthetic approval reason","override":true}`, "AdminContributorApproval",
			map[string]any{"claim_id": approved, "account_id": approvedAccount, "state": "APPROVED", "override": true, "gist_id": "a1", "decision_reason": "synthetic approval reason"}},
		{"contributor-claims/" + rejected + "/reject", `{"reason":"synthetic rejection reason"}`, "ContributorClaim",
			map[string]any{"claim_id": rejected, "account_id": rejectedAccount, "state": "REJECTED", "github_login": "hubot"}},
		{"contributor-profiles/" + profile + "/hide", `{"reason":"synthetic hide reason"}`, "ContributorProfile",
			map[string]any{"account_id": profile, "display_name": "Ana", "hidden_by_admin": true, "public_consent": true, "show_roles_publicly": true}},
		{"contributor-profiles/" + profile + "/unhide", `{"reason":"synthetic unhide reason"}`, "ContributorProfile",
			map[string]any{"account_id": profile, "hidden_by_admin": false}},
	} {
		command, first := newID(t), ""
		for _, attempt := range []string{"first answer", "stored answer"} {
			req := httptest.NewRequest(http.MethodPost, "/v1/admin/"+tc.path, strings.NewReader(tc.body))
			req.Header.Set("Origin", origin)
			req.Header.Set("X-Admin-CSRF", login.CSRFToken)
			req.Header.Set("Idempotency-Key", command)
			req.Header.Set("Content-Type", "application/json")
			req.AddCookie(&http.Cookie{Name: "__Host-abv_admin", Value: login.Token})
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			var got map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
				t.Fatalf("%s, %s: %d %s", tc.path, attempt, w.Code, w.Body)
			}
			if err := contract.Components.Schemas[tc.schema].Value.VisitJSON(got); err != nil {
				t.Errorf("%s, %s: not the documented view: %v", tc.path, attempt, err)
			}
			view := got
			if nested, ok := got["claim"].(map[string]any); ok {
				view = nested
			}
			for name, want := range tc.want {
				if view[name] != want {
					t.Errorf("%s, %s: %s = %v, want %v", tc.path, attempt, name, view[name], want)
				}
			}
			if first == "" {
				first = w.Body.String()
			} else if w.Body.String() != first {
				t.Errorf("%s: the stored answer differs: %s, first %s", tc.path, w.Body, first)
			}
		}
	}
	var stored []byte
	if err := pool.QueryRow(ctx, "SELECT response_body FROM admin_idempotency WHERE action='contributor.claim.reject'").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	var kept domain.Claim
	if err := json.Unmarshal(stored, &kept); err != nil || kept.ID != rejected || kept.State != domain.ClaimRejected {
		t.Fatalf("stored answer %s: %v", stored, err)
	}
}
