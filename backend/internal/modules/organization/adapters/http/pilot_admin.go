package http

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	admin "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
	"github.com/go-chi/chi/v5"
)

const (
	WaitingPilotsPath = "/v1/admin/pilots"
	PilotApprovalPath = SuspensionAdminPrefix + "/approve"
)

// PilotAdmin serves the operator's queue of companies that asked for the
// pilot (B-BR-EMP-647..648). It uses the administrative session only.
type PilotAdmin struct {
	Service app.PilotApprovalService
	Admin   *adminhttp.Handler
}

type pilotApprovalRequest struct {
	privateRequest
	SchemaVersion int    `json:"schema_version"`
	Revision      int64  `json:"revision"`
	Reason        string `json:"reason"`
}

func (v *pilotApprovalRequest) UnmarshalJSON(raw []byte) error {
	type plain pilotApprovalRequest
	var input plain
	if err := decodeLegal(raw, &input); err != nil {
		return err
	}
	*v = pilotApprovalRequest(input)
	return nil
}

func (h PilotAdmin) RegisterRoutes(r chi.Router) {
	r.Get(WaitingPilotsPath, h.waiting)
	r.Method(http.MethodPost, PilotApprovalPath, suspensionAdminEndpoint{Handler: http.HandlerFunc(h.approve), action: app.ApprovePilotAction})
}

func (h PilotAdmin) waiting(w http.ResponseWriter, r *http.Request) {
	if _, ok := adminhttp.SessionFromContext(r.Context()); !ok {
		suspensionAdminError(w, r, admin.ErrUnauthorized)
		return
	}
	items, more, err := h.Service.Waiting(r.Context())
	if err != nil {
		suspensionAdminError(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		out = append(out, map[string]any{"organization_id": item.OrganizationID, "name": item.Name, "revision": item.Revision, "requested_at": item.RequestedAt.Format(time.RFC3339)})
	}
	body, err := json.Marshal(map[string]any{"items": out, "more": more})
	if err != nil {
		suspensionAdminError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}

func (h PilotAdmin) approve(w http.ResponseWriter, r *http.Request) {
	session, scope, ok := operatorCompany(w, r)
	if !ok {
		return
	}
	var input pilotApprovalRequest
	mutation, ok := h.Admin.PrepareMutation(w, r, session, app.ApprovePilotAction, "organization", scope.OrgID().String(), &input)
	if !ok {
		return
	}
	mutation.Reason = strings.TrimSpace(input.Reason)
	if input.SchemaVersion != 1 || !admin.ValidReason(mutation.Reason) {
		suspensionAdminError(w, r, d.ErrInvalid)
		return
	}
	result, err := h.Service.Approve(r.Context(), scope, mutation, input.Revision)
	if err != nil {
		suspensionAdminError(w, r, err)
		return
	}
	w.Header().Del("ETag")
	h.Admin.FinishMutation(w, r, result, nil, false)
}
