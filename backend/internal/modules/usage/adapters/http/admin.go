// Package http serves the usage funnel report inside the admin session
// (B-BR-USAGE-04). The caller mounts it behind the admin middleware.
package http

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/go-chi/chi/v5"
)

// AdminHandler serves GET /v1/admin/usage.
type AdminHandler struct {
	Service *application.Service
}

func (h AdminHandler) RegisterRoutes(r chi.Router) {
	r.Get("/v1/admin/usage", h.report)
}

type dayDTO struct {
	Day                   string `json:"day"`
	PriceReads            int64  `json:"price_reads"`
	PremiumStatusChecks   int64  `json:"premium_status_checks"`
	PremiumCatalogReads   int64  `json:"premium_catalog_reads"`
	PurchaseVerifications int64  `json:"purchase_verifications"`
	AccountsCreated       int64  `json:"accounts_created"`
}

type reportDTO struct {
	TimeZone           string   `json:"time_zone"`
	ActivePaidAccounts int64    `json:"active_paid_accounts"`
	Days               []dayDTO `json:"days"`
}

func (h AdminHandler) report(w http.ResponseWriter, r *http.Request) {
	days := domain.DefaultReportDays
	if values, ok := r.URL.Query()["days"]; ok {
		parsed, err := strconv.Atoi(values[0])
		if len(values) != 1 || err != nil {
			writeError(w, r, http.StatusBadRequest, "usage.invalid")
			return
		}
		days = parsed
	}
	report, err := h.Service.Report(r.Context(), days)
	switch {
	case errors.Is(err, application.ErrInvalidWindow):
		writeError(w, r, http.StatusBadRequest, "usage.invalid")
		return
	case err != nil:
		unavailable(w, r, err)
		return
	}
	body := reportDTO{TimeZone: "America/Sao_Paulo", ActivePaidAccounts: report.ActivePaidAccounts, Days: make([]dayDTO, 0, len(report.Days))}
	for _, row := range report.Days {
		body.Days = append(body.Days, dayDTO{
			Day: row.Day, AccountsCreated: row.AccountsCreated,
			PriceReads:            row.Steps[domain.PriceReads],
			PremiumStatusChecks:   row.Steps[domain.PremiumStatusChecks],
			PremiumCatalogReads:   row.Steps[domain.PremiumCatalogReads],
			PurchaseVerifications: row.Steps[domain.PurchaseVerifications],
		})
	}
	raw, err := json.Marshal(body)
	if err != nil {
		unavailable(w, r, err)
		return
	}
	httpapi.WriteJSON(w, r, http.StatusOK, "no-store", raw)
}

// unavailable leaves the cause for the log record of the request; the answer
// never says it.
func unavailable(w http.ResponseWriter, r *http.Request, err error) {
	httpapi.NoteFailure(r.Context(), err)
	writeError(w, r, http.StatusServiceUnavailable, "usage.unavailable")
}

func writeError(w http.ResponseWriter, r *http.Request, status int, code string) {
	w.Header().Set("Cache-Control", "no-store")
	httpapi.WriteError(w, r, status, code, "usage request refused", nil)
}
