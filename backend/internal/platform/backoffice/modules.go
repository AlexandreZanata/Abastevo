package backoffice

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/modulehealth"
)

func (s Suite) registerModules(r chi.Router) {
	r.Get("/v1/admin/module-health", s.moduleHealth)
}

// moduleHealth shows which modules keep their contract (B-BR-MODULE-01 to 08).
func (s Suite) moduleHealth(w http.ResponseWriter, r *http.Request) {
	view, err := modulehealth.ReadOverview(r.Context(), s.Pool, modulehealth.Contracts(), time.Now())
	if err != nil {
		unavailable(w, r)
		return
	}
	adminhttp.WriteJSON(w, http.StatusOK, view)
}
