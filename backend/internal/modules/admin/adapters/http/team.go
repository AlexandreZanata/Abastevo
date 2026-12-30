package http

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/go-chi/chi/v5"
)

// PendingWork counts what waits for people who hold Need (BUC-BO-07).
type PendingWork struct {
	Area  string
	Need  domain.Permission
	Count func(context.Context) (int, error)
	// Due counts what soon can no longer be decided; nil without a time limit.
	Due func(context.Context) (int, error)
}

func (h Handler) registerTeam(r chi.Router) {
	r.Get("/v1/admin/team", h.team)
	r.Post("/v1/admin/team/roles", h.saveRole)
	r.Post("/v1/admin/team/roles/{id}/edit", h.saveRole)
	r.Post("/v1/admin/team/roles/{id}/archive", h.archiveRole)
	r.Post("/v1/admin/team/members", h.inviteMember)
	r.Post("/v1/admin/team/members/{id}/edit", h.editMember)
	r.Post("/v1/admin/team/members/{id}/invite", h.reinviteMember)
	r.Post("/v1/admin/team/members/{id}/suspend", h.memberState("admin.team.member-suspend", domain.MemberSuspended))
	r.Post("/v1/admin/team/members/{id}/reactivate", h.memberState("admin.team.member-reactivate", domain.MemberActive))
	r.Post("/v1/admin/team/members/{id}/remove", h.memberState("admin.team.member-remove", domain.MemberRemoved))
}

const (
	// countTimeout keeps one slow area from holding the first screen.
	// countsTimeout ends before the request does, so an answer still leaves.
	countTimeout  = time.Second
	countsTimeout = 8 * time.Second
)

// overview answers only the areas that the session may handle. An area that
// could not be counted is marked and does not hide the others (BUC-BO-07).
func (h Handler) overview(w http.ResponseWriter, r *http.Request) {
	session, ok := SessionFromContext(r.Context())
	if !ok {
		writeAdminError(w, r, http.StatusUnauthorized, "admin.denied")
		return
	}
	type item struct {
		Area        string `json:"area"`
		Count       int    `json:"count"`
		Due         *int   `json:"due,omitempty"`
		Unavailable bool   `json:"unavailable,omitempty"`
	}
	items, counted := make([]item, 0, len(h.Pending)), 0
	budget, cancel := context.WithTimeout(r.Context(), countsTimeout)
	defer cancel()
	count := func(query func(context.Context) (int, error)) (int, bool) {
		ctx, cancel := context.WithTimeout(budget, countTimeout)
		defer cancel()
		n, err := query(ctx)
		if err != nil {
			httpapi.NoteFailure(r.Context(), err)
			return 0, false
		}
		return n, true
	}
	for _, work := range h.Pending {
		if !session.Allows(work.Need) {
			continue
		}
		next := item{Area: work.Area}
		if n, ok := count(work.Count); ok {
			next.Count = n
			counted++
			if work.Due != nil {
				if due, ok := count(work.Due); ok {
					next.Due = &due
				}
			}
		} else {
			next.Unavailable = true
		}
		items = append(items, next)
	}
	if len(items) > 0 && counted == 0 {
		writeAdminError(w, r, http.StatusServiceUnavailable, "admin.unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h Handler) acceptInvite(w http.ResponseWriter, r *http.Request) {
	if !h.validOrigin(r) {
		writeAdminError(w, r, http.StatusForbidden, "admin.csrf")
		return
	}
	var dto struct {
		Invitation string `json:"invitation"`
	}
	if err := readAdminJSON(r, &dto); err != nil {
		writeBodyError(w, r, err)
		return
	}
	rawIP, err := h.clientIP(r)
	if err != nil {
		writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
		return
	}
	accepted, err := h.Service.AcceptInvite(r.Context(), dto.Invitation, hashIP(rawIP), r.Header.Get("X-Request-ID"))
	if err != nil {
		writeAdminServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, accepted)
}

func (h Handler) team(w http.ResponseWriter, r *http.Request) {
	team, err := h.Service.ListTeam(r.Context())
	if err != nil {
		writeAdminServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, team)
}

// Command decodes one body, checks the reason and gives the audited mutation
// of the route. The target is the {id} of the path.
func (h Handler) Command(w http.ResponseWriter, r *http.Request, action, target string, dst any, reason func() string) (app.Mutation, bool) {
	session, ok := SessionFromContext(r.Context())
	if !ok {
		writeAdminError(w, r, http.StatusUnauthorized, "admin.denied")
		return app.Mutation{}, false
	}
	m, ok := h.PrepareMutation(w, r, session, action, target, chi.URLParam(r, "id"), dst)
	if !ok {
		return app.Mutation{}, false
	}
	m.Reason = strings.TrimSpace(reason())
	if !domain.ValidReason(m.Reason) {
		writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
		return app.Mutation{}, false
	}
	return m, true
}

func (h Handler) saveRole(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		Name        string   `json:"name"`
		Permissions []string `json:"permissions"`
		Revision    int      `json:"revision"`
		Reason      string   `json:"reason"`
	}
	id := chi.URLParam(r, "id")
	action := "admin.team.role-create"
	if id != "" {
		action = "admin.team.role-edit"
	}
	m, ok := h.Command(w, r, action, "backoffice_role", &dto, func() string { return dto.Reason })
	if !ok {
		return
	}
	result, err := h.Service.SaveRole(r.Context(), m, app.RoleInput{ID: id, Revision: dto.Revision, Name: dto.Name, Permissions: dto.Permissions})
	h.FinishMutation(w, r, result, err, false)
}

func (h Handler) archiveRole(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		Reason string `json:"reason"`
	}
	m, ok := h.Command(w, r, "admin.team.role-archive", "backoffice_role", &dto, func() string { return dto.Reason })
	if !ok {
		return
	}
	result, err := h.Service.ArchiveRole(r.Context(), m, m.TargetID)
	h.FinishMutation(w, r, result, err, false)
}

type memberDTO struct {
	Name        string     `json:"name"`
	RoleIDs     []string   `json:"role_ids"`
	AccountID   string     `json:"account_id"`
	AccessUntil *time.Time `json:"access_until"`
	Revision    int        `json:"revision"`
	Reason      string     `json:"reason"`
}

func (d memberDTO) input(id string) app.MemberInput {
	return app.MemberInput{ID: id, Revision: d.Revision, Name: d.Name, RoleIDs: d.RoleIDs, AccountID: d.AccountID, AccessUntil: d.AccessUntil}
}

func (h Handler) inviteMember(w http.ResponseWriter, r *http.Request) {
	var dto memberDTO
	m, ok := h.Command(w, r, "admin.team.member-invite", "backoffice_member", &dto, func() string { return dto.Reason })
	if !ok {
		return
	}
	invited, err := h.Service.InviteMember(r.Context(), m, dto.input(""))
	h.finishInvite(w, r, invited, err)
}

func (h Handler) reinviteMember(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		Reason string `json:"reason"`
	}
	m, ok := h.Command(w, r, "admin.team.member-reinvite", "backoffice_member", &dto, func() string { return dto.Reason })
	if !ok {
		return
	}
	invited, err := h.Service.ReinviteMember(r.Context(), m, m.TargetID)
	h.finishInvite(w, r, invited, err)
}

func (h Handler) finishInvite(w http.ResponseWriter, r *http.Request, invited app.Invited, err error) {
	if err != nil {
		writeAdminServiceError(w, r, err)
		return
	}
	body, err := json.Marshal(invited)
	h.FinishMutation(w, r, app.MutationResult{Status: http.StatusCreated, Body: body}, err, false)
}

func (h Handler) editMember(w http.ResponseWriter, r *http.Request) {
	var dto memberDTO
	m, ok := h.Command(w, r, "admin.team.member-edit", "backoffice_member", &dto, func() string { return dto.Reason })
	if !ok {
		return
	}
	result, err := h.Service.EditMember(r.Context(), m, dto.input(m.TargetID))
	h.FinishMutation(w, r, result, err, false)
}

func (h Handler) memberState(action, state string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var dto struct {
			Reason string `json:"reason"`
		}
		m, ok := h.Command(w, r, action, "backoffice_member", &dto, func() string { return dto.Reason })
		if !ok {
			return
		}
		result, err := h.Service.SetMemberState(r.Context(), m, m.TargetID, state)
		h.FinishMutation(w, r, result, err, false)
	}
}
