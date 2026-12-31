// Package http exposes only public geographic aggregates of the reviewed edition.
package http

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

// Register reads one immutable document. The lookup never receives a query or headers.
func Register(r chi.Router, lookup func(string) []byte) {
	r.Get("/v1/market/fleet/{area}", func(w http.ResponseWriter, r *http.Request) {
		body := lookup(chi.URLParam(r, "area"))
		if body == nil {
			httpapi.WriteError(w, r, http.StatusNotFound, "market.not-found", "fleet area not found", nil)
			return
		}
		httpapi.WriteJSON(w, r, http.StatusOK, "public, max-age=3600", body)
	})
}
