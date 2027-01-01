package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	adminapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// settingsRow is the one row of defense_settings, behind the queries that the
// store sends. The real table is in store_integration_test.go.
type settingsRow struct {
	pgx.Tx
	mode     string
	ai       bool
	revision int64
}

type scanned func(into ...any) error

func (s scanned) Scan(into ...any) error { return s(into...) }

func (s *settingsRow) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	return scanned(func(into ...any) error {
		switch {
		case strings.Contains(sql, "FOR UPDATE"):
			*into[0].(*string), *into[1].(*bool), *into[2].(*int64) = s.mode, s.ai, s.revision
		case strings.Contains(sql, "SET mode = $1") && args[1] == s.revision:
			s.mode, s.revision = args[0].(string), s.revision+1
			*into[0].(*int64) = s.revision
		default:
			return pgx.ErrNoRows
		}
		return nil
	})
}

func (s *settingsRow) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if !strings.Contains(sql, "SET ai = $1") {
		return pgconn.CommandTag{}, errors.New("synthetic: unexpected statement")
	}
	s.ai = args[0].(bool)
	return pgconn.CommandTag{}, nil
}

// ownerStore opens the owner's session and runs a mutation on the row.
type ownerStore struct {
	adminapp.Store
	row     *settingsRow
	judged  *judged
	session adminapp.Session
	audited []adminapp.AuditEvent
}

func (o *ownerStore) Authenticate(context.Context, string, time.Time) (adminapp.Session, error) {
	return o.session, nil
}

func (o *ownerStore) Mutate(ctx context.Context, _ adminapp.Mutation,
	run func(context.Context, pgx.Tx) (adminapp.MutationResult, []adminapp.AuditEvent, error),
) (adminapp.MutationResult, error) {
	if o.judged != nil {
		return o.judged.Mutate(ctx, run)
	}
	result, events, err := run(ctx, o.row)
	o.audited = append(o.audited, events...)
	return result, err
}

const ownerOrigin, ownerCSRF, ownerSalt = "https://admin.example.org", "synthetic-csrf", "synthetic-salt"

// order sends one order of the owner through the real middleware and routes.
func order(t *testing.T, store *ownerStore, admin Admin, path string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	store.session = adminapp.Session{
		ID: "session", KeyFingerprint: "synthetic",
		CSRFSalt: ownerSalt, CSRFHash: admindomain.SaltedHash(ownerSalt, ownerCSRF),
	}
	admin.Admin = &adminhttp.Handler{
		Service:  &adminapp.Service{Store: store, Keys: []admindomain.ConfiguredKey{{Fingerprint: "synthetic"}}},
		Origin:   ownerOrigin,
		ClientIP: func(*http.Request) (string, error) { return "198.51.100.10", nil },
	}
	router := chi.NewRouter()
	router.Group(func(r chi.Router) {
		r.Use(admin.Admin.AdminMiddleware()...)
		admin.RegisterRoutes(r)
	})
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(raw)))
	for header, value := range map[string]string{
		"Content-Type": "application/json", "Origin": ownerOrigin, "X-Admin-CSRF": ownerCSRF,
		"Idempotency-Key": "11111111-1111-4111-8111-111111111111",
	} {
		request.Header.Set(header, value)
	}
	request.AddCookie(&http.Cookie{Name: "__Host-abv_admin", Value: strings.Repeat("A", 43)})
	answer := httptest.NewRecorder()
	router.ServeHTTP(answer, request)
	return answer
}

// B-BR-BO-83, 84 and 89: contracts/lean/Abastevo/Rules/BackofficeDefense.lean.
func TestLeanBackofficeDefenceOrder(t *testing.T) {
	type in struct {
		Ceiling, Mode  string
		Ready, AI      bool
		Revision, Seen int64
		AskedMode      *string `json:"asked_mode"`
		AskedAI        *bool   `json:"asked_ai"`
	}
	type out struct {
		Status   int
		Mode     string
		AI       bool
		Revision int64
	}
	leancontract.Replay(t, "backoffice/defence-order", func(c in) out {
		ceiling, known := domain.ParseMode(c.Ceiling)
		if !known {
			t.Fatalf("unknown ceiling %q", c.Ceiling)
		}
		store := &ownerStore{row: &settingsRow{mode: c.Mode, ai: c.AI, revision: c.Revision}}
		body := map[string]any{"revision": c.Seen, "reason": "synthetic order"}
		if c.AskedMode != nil {
			body["mode"] = *c.AskedMode
		}
		if c.AskedAI != nil {
			body["ai"] = *c.AskedAI
		}
		admin := Admin{Store: adapters.Store{}, Ceiling: ceiling, Ready: c.Ready}
		answer := order(t, store, admin, "/v1/admin/defense/settings", body)
		// B-BR-BO-89: an order that changed something is audited with its reason, and no other is.
		done := answer.Code == http.StatusOK
		if done != (len(store.audited) == 1) || (done && store.audited[0].Reason != "synthetic order") {
			t.Errorf("%+v: status %d with audit %+v", c, answer.Code, store.audited)
		}
		return out{answer.Code, store.row.mode, store.row.ai, store.row.revision}
	})
}

// judged is an incident row behind the queries of a verdict.
type judged struct {
	pgx.Tx
	wrote []string
}

func (j *judged) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	return scanned(func(...any) error {
		if !strings.HasPrefix(statement(sql), "SELECT") {
			j.wrote = append(j.wrote, statement(sql))
		}
		return nil
	})
}

func (j *judged) Exec(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
	j.wrote = append(j.wrote, statement(sql))
	return pgconn.CommandTag{}, nil
}

func (j *judged) Mutate(ctx context.Context,
	run func(context.Context, pgx.Tx) (adminapp.MutationResult, []adminapp.AuditEvent, error),
) (adminapp.MutationResult, error) {
	result, _, err := run(ctx, j)
	return result, err
}

// statement is the SQL without the line that names the query.
func statement(sql string) string {
	_, rest, _ := strings.Cut(sql, "\n")
	return strings.Join(strings.Fields(rest), " ")
}

// B-BR-BO-88: a verdict measures the defence. It is the only thing written, so
// it ends no measure and orders none.
func TestLeanBackofficeVerdictChangesNoMeasure(t *testing.T) {
	const path = "/v1/admin/defense/incidents/11111111-1111-4111-8111-111111111112/verdict"
	for verdict, want := range map[string]int{"real": 200, "false_alarm": 200, "maybe": 400, "": 400} {
		incident := &judged{}
		answer := order(t, &ownerStore{judged: incident}, Admin{Store: adapters.Store{}}, path,
			map[string]any{"verdict": verdict, "reason": "synthetic verdict"})
		if answer.Code != want {
			t.Fatalf("%q answers %d: %s", verdict, answer.Code, answer.Body)
		}
		wrote, verdictOnly := strings.Join(incident.wrote, "; "), "UPDATE defense_incidents SET verdict = $1 WHERE id = $2"
		if (want == 200) != (wrote == verdictOnly) || (want != 200 && wrote != "") {
			t.Errorf("%q wrote %q", verdict, wrote)
		}
	}
}
