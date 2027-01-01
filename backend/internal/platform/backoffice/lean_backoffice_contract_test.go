package backoffice

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	adminapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	moderationdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/domain"
	stationdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The models are in contracts/lean/Abastevo/Rules/BackofficeReview.lean.

func employee(held ...admindomain.Permission) adminapp.Session {
	return adminapp.Session{ID: "session", MemberID: "member", Permissions: held}
}

// B-BR-BO-21 and 23.
func TestLeanBackofficeCaseActions(t *testing.T) {
	type in struct {
		Decides, Blocks bool
		Status, Target  string
	}
	leancontract.Replay(t, "backoffice/case-actions", func(c in) []string {
		// Reading the queue is what brings the person here, and it decides nothing.
		held := []admindomain.Permission{admindomain.ModerationRead}
		if c.Decides {
			held = append(held, admindomain.ModerationDecide)
		}
		if c.Blocks {
			held = append(held, admindomain.ModerationBlock)
		}
		return allowedActions(employee(held...), moderationdomain.Case{Status: c.Status, TargetType: c.Target})
	})
}

// B-BR-BO-35.
func TestLeanBackofficeClaimButtons(t *testing.T) {
	type in struct {
		Decides, Own, Active         bool
		State, Requested, Registered string
		Documents                    int
	}
	leancontract.Replay(t, "backoffice/claim-buttons", func(c in) []string {
		held := []admindomain.Permission{admindomain.ClaimsRead, admindomain.ClaimsDocuments}
		if c.Decides {
			held = append(held, admindomain.ClaimsDecide)
		}
		return Suite{}.allowedDecisions(employee(held...), stationdomain.ReviewFacts{
			State: c.State, UsableDocuments: c.Documents, AccountActive: c.Active, OwnRequest: c.Own,
			RequestedCNPJ: c.Requested, RegisteredCNPJ: c.Registered,
		})
	})
}

// resetStore opens the owner's session and lets the reset run on the statements
// that it sends. The real tables are in names_integration_test.go.
type resetStore struct {
	adminapp.Store
	tx     *resetTx
	result adminapp.MutationResult
	events []adminapp.AuditEvent
}

func (s *resetStore) Authenticate(context.Context, string, time.Time) (adminapp.Session, error) {
	return adminapp.Session{
		ID: "session", KeyFingerprint: "synthetic",
		CSRFSalt: "salt", CSRFHash: admindomain.SaltedHash("salt", "synthetic-csrf"),
	}, nil
}

func (s *resetStore) Mutate(ctx context.Context, _ adminapp.Mutation,
	run func(context.Context, pgx.Tx) (adminapp.MutationResult, []adminapp.AuditEvent, error),
) (adminapp.MutationResult, error) {
	var err error
	s.result, s.events, err = run(ctx, s.tx)
	return s.result, err
}

type resetTx struct {
	pgx.Tx
	alias, status, name string
	wrote               []string
	values              [][]any
}

func (r *resetTx) QueryRow(context.Context, string, ...any) pgx.Row { return r }

func (r *resetTx) Scan(into ...any) error {
	*into[1].(*string), *into[2].(*string) = r.alias, r.status
	*into[4].(*pgtype.Text) = pgtype.Text{String: r.name, Valid: r.name != ""}
	return nil
}

func (r *resetTx) Exec(_ context.Context, sql string, values ...any) (pgconn.CommandTag, error) {
	_, statement, _ := strings.Cut(sql, "\n") // the first line is the name of the query
	r.wrote, r.values = append(r.wrote, strings.Join(strings.Fields(statement), " ")), append(r.values, values)
	return pgconn.CommandTag{}, nil
}

// ownerPosts sends one change of the owner through the real door and handler.
func ownerPosts(store adminapp.Store, path, body string) *httptest.ResponseRecorder {
	suite := Suite{Admin: &adminhttp.Handler{
		Service:  &adminapp.Service{Store: store, Keys: []admindomain.ConfiguredKey{{Fingerprint: "synthetic"}}},
		Origin:   "https://admin.example.org",
		ClientIP: func(*http.Request) (string, error) { return "198.51.100.10", nil },
	}}
	router := chi.NewRouter()
	router.Group(func(r chi.Router) {
		r.Use(suite.Admin.AdminMiddleware()...)
		suite.registerNames(r)
		suite.registerModeration(r)
	})
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	for header, value := range map[string]string{
		"Content-Type": "application/json", "Origin": "https://admin.example.org", "X-Admin-CSRF": "synthetic-csrf",
		"Idempotency-Key": "11111111-1111-4111-8111-111111111111",
	} {
		request.Header.Set(header, value)
	}
	request.AddCookie(&http.Cookie{Name: "__Host-abv_admin", Value: strings.Repeat("A", 43)})
	answer := httptest.NewRecorder()
	router.ServeHTTP(answer, request)
	return answer
}

// chosenStore keeps the change that a handler accepted and runs nothing.
type chosenStore struct {
	resetStore
	asked []string
}

func (s *chosenStore) Mutate(_ context.Context, m adminapp.Mutation,
	_ func(context.Context, pgx.Tx) (adminapp.MutationResult, []adminapp.AuditEvent, error),
) (adminapp.MutationResult, error) {
	s.asked = append(s.asked, m.Action)
	return adminapp.MutationResult{Status: http.StatusOK, Body: []byte("{}")}, nil
}

// B-BR-BO-21: who may only decide cannot block. The route of the decisions
// refuses BLOCK, and the block has its own route with its own permission.
func TestDecideRouteNeverBlocks(t *testing.T) {
	const one = "/v1/admin/moderation/cases/5a000000-0000-4000-8000-000000000001"
	store := &chosenStore{}
	for _, action := range []string{"REVIEW", "INVALIDATE", "RESOLVE", "DISMISS"} {
		if w := ownerPosts(store, one+"/decide", `{"reason":"synthetic reason","action":"`+action+`"}`); w.Code != 200 {
			t.Errorf("%s answers %d: %s", action, w.Code, w.Body)
		}
	}
	for _, action := range []string{"BLOCK", "block", ""} {
		if w := ownerPosts(store, one+"/decide", `{"reason":"synthetic reason","action":"`+action+`"}`); w.Code != 400 {
			t.Errorf("%q answers %d: %s", action, w.Code, w.Body)
		}
	}
	if w := ownerPosts(store, one+"/block", `{"reason":"synthetic reason"}`); w.Code != 200 {
		t.Errorf("the block answers %d: %s", w.Code, w.Body)
	}
	want := append(slices.Repeat([]string{"admin.moderation.decide"}, 4), "admin.moderation.block")
	if !slices.Equal(store.asked, want) {
		t.Errorf("the changes were %q", store.asked)
	}
}

// B-BR-BO-46, 47 and 48: a reset takes the name off the account and off its
// topics and writes nothing else, so it tells nobody, blocks nothing and ends no
// session. The answer, the stored result and the audit never repeat the name.
func TestLeanBackofficeNameResetTouchesOnlyTheName(t *testing.T) {
	const removed, account = "Synthetic Rude Name", "5a000000-0000-4000-8000-000000000001"
	for _, tc := range []struct {
		status, name string
		want         int
	}{{"active", removed, 200}, {"suspended", removed, 200}, {"deleted", removed, 409}, {"active", "", 409}} {
		store := &resetStore{tx: &resetTx{alias: "aaaa-1111-aaaa", status: tc.status, name: tc.name}}
		answer := ownerPosts(store, "/v1/admin/accounts/"+account+"/public-name/reset",
			`{"reason":"synthetic offensive name"}`)
		if answer.Code != tc.want {
			t.Fatalf("%s %q answers %d: %s", tc.status, tc.name, answer.Code, answer.Body)
		}
		if tc.want != 200 {
			if len(store.tx.wrote)+len(store.events) != 0 {
				t.Errorf("a refusal wrote %q and audited %v", store.tx.wrote, store.events)
			}
			continue
		}
		if len(store.tx.wrote) != 2 || store.tx.wrote[0] != "UPDATE accounts SET display_name = $1 WHERE id = $2" ||
			!strings.HasPrefix(store.tx.wrote[1], "UPDATE forum_posts SET public_alias = ") {
			t.Errorf("the reset wrote %q", store.tx.wrote)
		} else if !strings.Contains(fmt.Sprint(store.tx.values[1]...), removed) {
			// B-BR-BO-49: only the topics that carry the removed name are signed again.
			t.Errorf("the topics are chosen by %v", store.tx.values[1])
		}
		event := store.events[0]
		said := slices.Concat(answer.Body.Bytes(), store.result.Body, []byte(event.Reason), event.Before, event.After)
		if len(store.events) != 1 || strings.Contains(strings.ToLower(string(said)), "rude") ||
			!strings.Contains(string(event.Before), "had_public_name") {
			t.Errorf("the records say %s", said)
		}
	}
}
