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
	"github.com/jackc/pgx/v5/pgxpool"
)

const adminOrigin = "https://admin.example.invalid"

// adminPanel drives the admin routes with the production login.
type adminPanel struct {
	t      *testing.T
	pool   *pgxpool.Pool
	admin  *adminapp.Service
	router chi.Router
	owner  adminapp.LoginResult
	now    time.Time
}

func newAdminPanel(t *testing.T) *adminPanel {
	t.Helper()
	pool, now := freshDB(t), time.Now().UTC().Truncate(time.Microsecond)
	newUUID := func() (string, error) { return newID(t), nil }
	key := "abv_admin_" + base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	hash, store := admindomain.HashKey(key), adminadapters.NewStore(pool)
	admin := &adminhttp.Handler{Origin: adminOrigin, ClientIP: func(*http.Request) (string, error) { return "198.51.100.12", nil },
		Service: &adminapp.Service{Store: store, Team: store, NewID: newUUID, Keys: []admindomain.ConfiguredKey{{Hash: hash, Fingerprint: admindomain.Fingerprint(hash)}}}}
	p := &adminPanel{t: t, pool: pool, admin: admin.Service, router: chi.NewRouter(), now: now}
	p.owner = p.login(key)
	p.router.Group(func(g chi.Router) {
		g.Use(admin.AdminMiddleware()...)
		AdminHandler{Admin: admin, Service: &application.Service{
			Store: adapters.NewStore(pool), GitHub: stubGitHubStats{err: errors.New("down")}, Grants: entadapters.NewStore(pool), Runner: store,
			Repo: "owner/repo", Clock: func() time.Time { return now }, NewID: newUUID,
		}}.RegisterRoutes(g)
	})
	return p
}

func (p *adminPanel) login(key string) adminapp.LoginResult {
	p.t.Helper()
	login, err := p.admin.Login(p.t.Context(), key, strings.Repeat("a", 64), "req")
	if err != nil {
		p.t.Fatal(err)
	}
	return login
}

// employee is a person with this permission and, unless empty, this app account.
func (p *adminPanel) employee(name, account string, permission admindomain.Permission) adminapp.LoginResult {
	p.t.Helper()
	ctx := p.t.Context()
	session, err := p.admin.Authenticate(ctx, p.owner.Token)
	if err != nil {
		p.t.Fatal(err)
	}
	command := func() adminapp.Mutation {
		return adminapp.Mutation{SessionID: session.ID, Need: admindomain.OwnerOnly, Action: "admin.team.synthetic", TargetType: "synthetic", Reason: "synthetic reason",
			Key: newID(p.t), RequestHash: strings.Repeat("b", 64), RequestID: "req", ClientIPHash: strings.Repeat("a", 64), Now: p.now}
	}
	if _, err := p.admin.SaveRole(ctx, command(), adminapp.RoleInput{Name: name, Permissions: []string{string(permission)}}); err != nil {
		p.t.Fatal(err)
	}
	var role string
	if err := p.pool.QueryRow(ctx, "SELECT id::text FROM backoffice_roles WHERE name=$1", name).Scan(&role); err != nil {
		p.t.Fatal(err)
	}
	invited, err := p.admin.InviteMember(ctx, command(), adminapp.MemberInput{Name: name, AccountID: account, RoleIDs: []string{role}})
	if err != nil {
		p.t.Fatal(err)
	}
	accepted, err := p.admin.AcceptInvite(ctx, invited.Invitation, strings.Repeat("a", 64), "req")
	if err != nil {
		p.t.Fatal(err)
	}
	return p.login(accepted.Key)
}

func (p *adminPanel) post(who adminapp.LoginResult, path, command, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(p.t.Context(), http.MethodPost, "/v1/admin/"+path, strings.NewReader(body))
	req.Header.Set("Origin", adminOrigin)
	req.Header.Set("X-Admin-CSRF", who.CSRFToken)
	req.Header.Set("Idempotency-Key", command)
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "__Host-abv_admin", Value: who.Token})
	w := httptest.NewRecorder()
	p.router.ServeHTTP(w, req)
	return w
}

// claim opens a claim of this account, or of a new one.
func (p *adminPanel) claim(account, github string) (owner, id string) {
	p.t.Helper()
	id = newID(p.t)
	if account == "" {
		account = newID(p.t)
		if _, err := p.pool.Exec(p.t.Context(), "INSERT INTO accounts(id,alias,status) VALUES($1,$2,'active')", account, "synthetic-"+account); err != nil {
			p.t.Fatal(err)
		}
	}
	if _, err := p.pool.Exec(p.t.Context(), `INSERT INTO contributor_claims(id,account_id,operation_id,github_login,code,state,proof_status,gist_id,created_at,expires_at)
		VALUES($1,$2,$3,$4,'abastevo-contributor-ABCDEFGHIJKLMNOP','PENDING','UNVERIFIED','a1',$5,$6)`, id, account, newID(p.t), github, p.now.Add(-time.Minute), p.now.Add(time.Hour)); err != nil {
		p.t.Fatal(err)
	}
	return account, id
}

// TestAdminDecisions_CTB05_CTB12_AnswerAsDocumented: the decisions of the panel
// answer the views of the contract, also when a stored answer is repeated. The
// stored answer keeps its form, so the release before this one reads it too.
func TestAdminDecisions_CTB05_CTB12_AnswerAsDocumented(t *testing.T) {
	p, ctx := newAdminPanel(t), context.Background()
	_, file, _, _ := runtime.Caller(0)
	contract, err := openapi3.NewLoader().LoadFromFile(filepath.Join(filepath.Dir(file), "../../../../../../contracts/openapi/v1.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	approvedAccount, approved := p.claim("", "octocat")
	rejectedAccount, rejected := p.claim("", "hubot")
	profile := seedPublic(t, p.pool, "Ana", "PUBLIC", true, true, nil, p.now.Add(-time.Hour), "")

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
			w := p.post(p.owner, tc.path, command, tc.body)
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
	if err := p.pool.QueryRow(ctx, "SELECT response_body FROM admin_idempotency WHERE action='contributor.claim.reject'").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	var kept domain.Claim
	if err := json.Unmarshal(stored, &kept); err != nil || kept.ID != rejected || kept.State != domain.ClaimRejected {
		t.Fatalf("stored answer %s: %v", stored, err)
	}
}

// Nobody decides for the app account linked to them. The claim, the grants, the
// link, the profile and the audit stay as they were.
func TestAdminDecisions_CTB15_NotForTheOwnAccount(t *testing.T) {
	p := newAdminPanel(t)
	account := seedPublic(t, p.pool, "Ana", "PUBLIC", true, false, nil, p.now.Add(-time.Hour), "")
	_, claim := p.claim(account, "octocat")
	if _, err := p.pool.Exec(t.Context(), "UPDATE entitlement_grants SET state='REVOKED',revoked_at=now(),revoke_reason='synthetic revoke' WHERE account_id=$1", account); err != nil {
		t.Fatal(err)
	}
	facts := func() (got string) {
		t.Helper()
		if err := p.pool.QueryRow(t.Context(), `SELECT concat_ws(' ',(SELECT state FROM contributor_claims WHERE id=$2),
			(SELECT count(*) FROM entitlement_grants WHERE account_id=$1 AND state='ACTIVE'),(SELECT count(*) FROM contributor_github_links WHERE account_id=$1),
			(SELECT hidden_by_admin FROM contributor_profiles WHERE account_id=$1),(SELECT count(*) FROM admin_audit_events WHERE action NOT LIKE 'admin.%'),
			(SELECT count(*) FROM admin_idempotency WHERE action LIKE 'contributor.%'))`, account, claim).Scan(&got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	self := p.employee("Própria", account, admindomain.ContributorsManage)
	colleague := p.employee("Colega", "", admindomain.ContributorsManage)
	const reason, override = `{"reason":"synthetic decision reason"}`, `{"reason":"synthetic decision reason","override":true}`
	hide, unhide := "contributor-profiles/"+account+"/hide", "contributor-profiles/"+account+"/unhide"
	refused := func(path, body string) {
		t.Helper()
		before := facts()
		if w := p.post(self, path, newID(t), body); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"contributor.forbidden"`) {
			t.Errorf("%s of the own account: %d %s", path, w.Code, w.Body)
		}
		if after := facts(); after != before {
			t.Errorf("%s of the own account changed %q to %q", path, before, after)
		}
	}
	done := func(who adminapp.LoginResult, path, body string, want int) {
		t.Helper()
		if w := p.post(who, path, newID(t), body); w.Code != want {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	if got := facts(); got != "PENDING 0 0 f 0 0" {
		t.Fatalf("before: %q", got)
	}
	refused("contributor-claims/"+claim+"/approve", override)
	refused("contributor-claims/"+claim+"/reject", reason)
	refused("accounts/"+account+"/github-link", `{"login":"octocat","reason":"synthetic decision reason","override":true}`)
	refused(hide, reason)
	done(colleague, hide, reason, http.StatusOK)
	refused(unhide, reason)
	done(p.owner, unhide, reason, http.StatusOK)
	done(colleague, "contributor-claims/"+claim+"/approve", override, http.StatusOK)
	// A closed claim is not described to its own account either.
	refused("contributor-claims/"+claim+"/reject", reason)

	// The permission still works for everybody else.
	other, second := p.claim("", "hubot")
	done(self, "contributor-claims/"+second+"/reject", reason, http.StatusOK)
	done(self, "accounts/"+other+"/github-link", `{"login":"hubot","reason":"synthetic decision reason","override":true}`, http.StatusCreated)
	_, third := p.claim(other, "hubot-two")
	done(p.owner, "contributor-claims/"+third+"/reject", reason, http.StatusOK)
}
