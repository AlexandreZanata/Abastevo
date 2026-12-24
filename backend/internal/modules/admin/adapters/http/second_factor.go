package http

import (
	"encoding/json"
	"net/http"
	"strings"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/go-chi/chi/v5"
)

// The second factor of the person of the session (B-BR-BO-40..48). The routes
// exist only while the server has its sealing key.
const (
	secondFactorTarget = "backoffice_second_factor"
	maxCodeBytes       = 64
	maxKeyBytes        = 256
)

func (h Handler) registerSecondFactor(r chi.Router) {
	r.Get("/v1/admin/second-factor", h.secondFactorStatus)
	r.Post("/v1/admin/second-factor", h.beginSecondFactor)
	r.Post("/v1/admin/second-factor/confirm", h.confirmSecondFactor)
	r.Post("/v1/admin/second-factor/disable", h.disableSecondFactor)
}

// readLogin accepts a code only while the feature exists, so that without it
// the body is judged as before (B-BR-BO-40).
func (h Handler) readLogin(r *http.Request) (key, code string, err error) {
	if h.Service.Factors == nil {
		var dto struct {
			Key string `json:"key"`
		}
		err = readAdminJSON(r, &dto)
		return dto.Key, "", err
	}
	var dto struct {
		Key  string `json:"key"`
		Code string `json:"code"`
	}
	if err := readAdminJSON(r, &dto); err != nil {
		return "", "", err
	}
	if len(dto.Code) > maxCodeBytes {
		return "", "", domain.ErrInvalid
	}
	return dto.Key, strings.TrimSpace(dto.Code), nil
}

func (h Handler) secondFactorStatus(w http.ResponseWriter, r *http.Request) {
	session, ok := SessionFromContext(r.Context())
	if !ok {
		writeAdminError(w, r, http.StatusUnauthorized, "admin.denied")
		return
	}
	state, err := h.Service.Factors.SecondFactorStatus(r.Context(), session.MemberID)
	if err != nil {
		writeAdminServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (h Handler) beginSecondFactor(w http.ResponseWriter, r *http.Request) {
	session, ok := SessionFromContext(r.Context())
	if !ok {
		writeAdminError(w, r, http.StatusUnauthorized, "admin.denied")
		return
	}
	var dto struct {
		Key string `json:"key"`
	}
	m, ok := h.PrepareMutation(w, r, session, "admin.second_factor.begin", secondFactorTarget, "", &dto)
	if !ok {
		return
	}
	if dto.Key == "" || len(dto.Key) > maxKeyBytes {
		writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
		return
	}
	account := session.MemberName
	if session.Owner() {
		account = "owner"
	}
	enrolment, err := h.Service.BeginSecondFactor(r.Context(), m, dto.Key, account)
	h.finishSecondFactor(w, r, http.StatusCreated, enrolment, err)
}

func (h Handler) confirmSecondFactor(w http.ResponseWriter, r *http.Request) {
	m, code, ok := h.codeCommand(w, r, "admin.second_factor.confirm")
	if !ok {
		return
	}
	codes, err := h.Service.ConfirmSecondFactor(r.Context(), m, code)
	h.finishSecondFactor(w, r, http.StatusOK, map[string][]string{"recovery_codes": codes}, err)
}

func (h Handler) disableSecondFactor(w http.ResponseWriter, r *http.Request) {
	m, code, ok := h.codeCommand(w, r, "admin.second_factor.disable")
	if !ok {
		return
	}
	err := h.Service.DisableSecondFactor(r.Context(), m, code)
	h.FinishMutation(w, r, app.MutationResult{Status: http.StatusNoContent}, err, false)
}

func (h Handler) codeCommand(w http.ResponseWriter, r *http.Request, action string) (app.Mutation, string, bool) {
	session, ok := SessionFromContext(r.Context())
	if !ok {
		writeAdminError(w, r, http.StatusUnauthorized, "admin.denied")
		return app.Mutation{}, "", false
	}
	var dto struct {
		Code string `json:"code"`
	}
	m, ok := h.PrepareMutation(w, r, session, action, secondFactorTarget, "", &dto)
	if !ok {
		return app.Mutation{}, "", false
	}
	code := strings.TrimSpace(dto.Code)
	if code == "" || len(dto.Code) > maxCodeBytes {
		writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
		return app.Mutation{}, "", false
	}
	return m, code, true
}

// finishSecondFactor writes an answer that may carry a secret once. It is
// never stored (B-BR-BO-42 and 44).
func (h Handler) finishSecondFactor(w http.ResponseWriter, r *http.Request, status int, value any, err error) {
	if err != nil {
		writeAdminServiceError(w, r, err)
		return
	}
	body, err := json.Marshal(value)
	h.FinishMutation(w, r, app.MutationResult{Status: status, Body: body}, err, false)
}
