package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	adminapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/domain"
)

// Audit actions of the area Defesa (B-BR-BO-80). Every route is only for the
// owner (B-BR-DEF-17).
const (
	actionSettings  = "admin.defense.settings"
	actionApprove   = "admin.defense.approve"
	actionRelease   = "admin.defense.release"
	actionEverybody = "admin.defense.release-all"
	actionDiagnose  = "admin.defense.diagnose"
	actionVerdict   = "admin.defense.verdict"
	actionTest      = "admin.defense.test"
)

const incidentPage = 20

// Store is what the area needs of the database.
type Store interface {
	Overview(ctx context.Context) (adapters.Overview, error)
	Incidents(ctx context.Context, before *adapters.Before, limit int) ([]adapters.Incident, error)
	Incident(ctx context.Context, id string) (adapters.Incident, error)
	Choose(ctx context.Context, tx pgx.Tx, mode domain.Mode, seen int64) (before, after adapters.Chosen, err error)
	SwitchAI(ctx context.Context, tx pgx.Tx, on bool) (before, after adapters.Chosen, err error)
	Approve(ctx context.Context, tx pgx.Tx, incident string, refs []string) (int64, error)
	Release(ctx context.Context, tx pgx.Tx, instance, ref string) (int64, error)
	Ask(ctx context.Context, tx pgx.Tx, kind string) (int64, error)
	Diagnose(ctx context.Context, tx pgx.Tx, incident string) error
	Judge(ctx context.Context, tx pgx.Tx, incident, verdict string) (before string, err error)
}

// Admin serves the area Defesa. Register it behind the middleware of the
// administration.
type Admin struct {
	Admin *adminhttp.Handler
	Store Store
	// Ceiling is the highest mode that this server allows, and Ready says that
	// the policy of this server is valid.
	Ceiling domain.Mode
	Ready   bool
}

// RegisterRoutes mounts the routes on r.
func (a Admin) RegisterRoutes(r chi.Router) {
	r.Get("/v1/admin/defense", a.overview)
	r.Get("/v1/admin/defense/incidents", a.incidents)
	r.Get("/v1/admin/defense/incidents/{id}", a.incident)
	r.Post("/v1/admin/defense/settings", a.settings)
	r.Post("/v1/admin/defense/incidents/{id}/approve", a.approve)
	r.Post("/v1/admin/defense/incidents/{id}/diagnose", a.diagnose)
	r.Post("/v1/admin/defense/incidents/{id}/verdict", a.verdict)
	r.Post("/v1/admin/defense/clients/{id}/release", a.release)
	r.Post("/v1/admin/defense/release-all", a.releaseAll)
	r.Post("/v1/admin/defense/tests", a.test)
}

func refuse(w http.ResponseWriter, r *http.Request, err error) {
	status, code := http.StatusServiceUnavailable, "admin.unavailable"
	switch {
	case errors.Is(err, admindomain.ErrInvalid):
		status, code = http.StatusBadRequest, "admin.invalid"
	case errors.Is(err, adapters.ErrNotFound):
		status, code = http.StatusNotFound, "admin.not-found"
	case errors.Is(err, adapters.ErrStale):
		status, code = http.StatusConflict, "defense.stale"
	case errors.Is(err, adapters.ErrState):
		status, code = http.StatusConflict, "defense.state"
	}
	adminhttp.WriteError(w, r, status, code)
}

func (a Admin) overview(w http.ResponseWriter, r *http.Request) {
	got, err := a.Store.Overview(r.Context())
	if err != nil {
		refuse(w, r, err)
		return
	}
	adminhttp.WriteJSON(w, http.StatusOK, struct {
		Ceiling string `json:"ceiling"`
		Ready   bool   `json:"ready"`
		adapters.Overview
	}{a.Ceiling.String(), a.Ready, got})
}

func (a Admin) incidents(w http.ResponseWriter, r *http.Request) {
	var before *adapters.Before
	if cursor := r.URL.Query().Get("cursor"); cursor != "" {
		at, id, _ := strings.Cut(cursor, "_")
		moment, err := time.Parse(time.RFC3339Nano, at)
		if err != nil || !admindomain.ValidUUID(id) {
			refuse(w, r, admindomain.ErrInvalid)
			return
		}
		before = &adapters.Before{At: moment, ID: id}
	}
	list, err := a.Store.Incidents(r.Context(), before, incidentPage+1)
	if err != nil {
		refuse(w, r, err)
		return
	}
	next := ""
	if len(list) > incidentPage {
		list = list[:incidentPage]
		last := list[incidentPage-1]
		next = last.OpenedAt.UTC().Format(time.RFC3339Nano) + "_" + last.ID
	}
	adminhttp.WriteJSON(w, http.StatusOK, map[string]any{"items": list, "next_cursor": next})
}

func (a Admin) incident(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !admindomain.ValidUUID(id) {
		refuse(w, r, admindomain.ErrInvalid)
		return
	}
	got, err := a.Store.Incident(r.Context(), id)
	if err != nil {
		refuse(w, r, err)
		return
	}
	adminhttp.WriteJSON(w, http.StatusOK, got)
}

// change runs one audited change. The answer and the audit record are the
// same: identifiers, modes and names of closed lists.
func (a Admin) change(w http.ResponseWriter, r *http.Request, m adminapp.Mutation, do func(ctx context.Context, tx pgx.Tx) (before, after any, err error)) {
	result, err := a.Admin.Service.Store.Mutate(r.Context(), m, func(ctx context.Context, tx pgx.Tx) (adminapp.MutationResult, []adminapp.AuditEvent, error) {
		before, after, err := do(ctx, tx)
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		body, err := json.Marshal(after)
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		event := adminapp.AuditEvent{Action: m.Action, TargetType: m.TargetType, TargetID: m.TargetID, Reason: m.Reason, After: body}
		if before != nil {
			if event.Before, err = json.Marshal(before); err != nil {
				return adminapp.MutationResult{}, nil, err
			}
		}
		return adminapp.MutationResult{Status: http.StatusOK, Body: body}, []adminapp.AuditEvent{event}, nil
	})
	if errors.Is(err, adapters.ErrNotFound) || errors.Is(err, adapters.ErrStale) || errors.Is(err, adapters.ErrState) {
		refuse(w, r, err)
		return
	}
	a.Admin.FinishMutation(w, r, result, err, false)
}

type chosen struct {
	Mode     string `json:"mode"`
	AI       bool   `json:"ai"`
	Revision int64  `json:"revision"`
}

func (a Admin) settings(w http.ResponseWriter, r *http.Request) {
	// One choice for each request: a switch of the AI that carried the mode of
	// an old screen could turn the defence off or start it again.
	var dto struct {
		Mode     *string `json:"mode"`
		AI       *bool   `json:"ai"`
		Revision int64   `json:"revision"`
		Reason   string  `json:"reason"`
	}
	m, ok := a.Admin.Command(w, r, actionSettings, "defense", &dto, func() string { return dto.Reason })
	if !ok {
		return
	}
	if (dto.Mode == nil) == (dto.AI == nil) {
		refuse(w, r, admindomain.ErrInvalid)
		return
	}
	choose := func(ctx context.Context, tx pgx.Tx) (before, after adapters.Chosen, err error) {
		return a.Store.SwitchAI(ctx, tx, *dto.AI)
	}
	if dto.Mode != nil {
		mode, known := domain.ParseMode(*dto.Mode)
		// A mode above the ceiling would look chosen and never be in force.
		if !known || mode > a.Ceiling || mode != domain.Off && !a.Ready {
			refuse(w, r, admindomain.ErrInvalid)
			return
		}
		choose = func(ctx context.Context, tx pgx.Tx) (before, after adapters.Chosen, err error) {
			return a.Store.Choose(ctx, tx, mode, dto.Revision)
		}
	}
	a.change(w, r, m, func(ctx context.Context, tx pgx.Tx) (any, any, error) {
		before, after, err := choose(ctx, tx)
		return chosen{before.Mode, before.AI, before.Revision}, chosen{after.Mode, after.AI, after.Revision}, err
	})
}

type ordered struct {
	OrderID    int64    `json:"order_id"`
	InstanceID string   `json:"instance_id,omitempty"`
	Clients    []string `json:"clients,omitempty"`
}

var validRef = regexp.MustCompile(`^[0-9a-f]{8}$`)

func (a Admin) approve(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		Clients []string `json:"clients"`
		Reason  string   `json:"reason"`
	}
	m, ok := a.Admin.Command(w, r, actionApprove, "defense_incident", &dto, func() string { return dto.Reason })
	if !ok {
		return
	}
	valid := admindomain.ValidUUID(m.TargetID) && len(dto.Clients) > 0 && len(dto.Clients) <= 50
	for _, ref := range dto.Clients {
		valid = valid && validRef.MatchString(ref)
	}
	if !valid {
		refuse(w, r, admindomain.ErrInvalid)
		return
	}
	a.change(w, r, m, func(ctx context.Context, tx pgx.Tx) (any, any, error) {
		order, err := a.Store.Approve(ctx, tx, m.TargetID, dto.Clients)
		return nil, ordered{OrderID: order, Clients: dto.Clients}, err
	})
}

func (a Admin) release(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		InstanceID string `json:"instance_id"`
		Reason     string `json:"reason"`
	}
	m, ok := a.Admin.Command(w, r, actionRelease, "defense_client", &dto, func() string { return dto.Reason })
	if !ok {
		return
	}
	if !validRef.MatchString(m.TargetID) || !admindomain.ValidUUID(dto.InstanceID) {
		refuse(w, r, admindomain.ErrInvalid)
		return
	}
	a.change(w, r, m, func(ctx context.Context, tx pgx.Tx) (any, any, error) {
		order, err := a.Store.Release(ctx, tx, dto.InstanceID, m.TargetID)
		return nil, ordered{OrderID: order, InstanceID: dto.InstanceID}, err
	})
}

func (a Admin) releaseAll(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		Reason string `json:"reason"`
	}
	m, ok := a.Admin.Command(w, r, actionEverybody, "defense", &dto, func() string { return dto.Reason })
	if !ok {
		return
	}
	a.change(w, r, m, func(ctx context.Context, tx pgx.Tx) (any, any, error) {
		order, err := a.Store.Ask(ctx, tx, application.OrderReleaseAll)
		return nil, ordered{OrderID: order}, err
	})
}

func (a Admin) test(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		Kind   string `json:"kind"`
		Reason string `json:"reason"`
	}
	m, ok := a.Admin.Command(w, r, actionTest, "defense", &dto, func() string { return dto.Reason })
	if !ok {
		return
	}
	kind, known := map[string]string{"notice": application.TestNotice, "ai": application.TestAI}[dto.Kind]
	if !known {
		refuse(w, r, admindomain.ErrInvalid)
		return
	}
	a.change(w, r, m, func(ctx context.Context, tx pgx.Tx) (any, any, error) {
		order, err := a.Store.Ask(ctx, tx, kind)
		return nil, ordered{OrderID: order}, err
	})
}

func (a Admin) diagnose(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		Reason string `json:"reason"`
	}
	m, ok := a.Admin.Command(w, r, actionDiagnose, "defense_incident", &dto, func() string { return dto.Reason })
	if !ok {
		return
	}
	a.change(w, r, m, func(ctx context.Context, tx pgx.Tx) (any, any, error) {
		return nil, map[string]string{"ai_state": "wanted"}, a.Store.Diagnose(ctx, tx, m.TargetID)
	})
}

func (a Admin) verdict(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		Verdict string `json:"verdict"`
		Reason  string `json:"reason"`
	}
	m, ok := a.Admin.Command(w, r, actionVerdict, "defense_incident", &dto, func() string { return dto.Reason })
	if !ok {
		return
	}
	if dto.Verdict != "real" && dto.Verdict != "false_alarm" {
		refuse(w, r, admindomain.ErrInvalid)
		return
	}
	a.change(w, r, m, func(ctx context.Context, tx pgx.Tx) (any, any, error) {
		before, err := a.Store.Judge(ctx, tx, m.TargetID, dto.Verdict)
		return map[string]string{"verdict": before}, map[string]string{"verdict": dto.Verdict}, err
	})
}
