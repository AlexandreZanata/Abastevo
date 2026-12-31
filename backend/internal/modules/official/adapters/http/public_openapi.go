package http

import (
	_ "embed"
	"net/http"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

// publicOpenAPI is the contract of the simple answer alone (B-BR-AGENT-02). Its
// operation and schemas are copied from contracts/openapi/v1.yaml by
// TestPublicOpenAPIIsACopyOfTheContract.
//
//go:embed public_openapi.json
var publicOpenAPI []byte

// contract describes the answer to the tools that import such a file.
func (h FuelAnswerHandler) contract(w http.ResponseWriter, r *http.Request) {
	if !h.Ranking.Enabled {
		httpapi.WriteError(w, r, http.StatusNotFound, "prices.ranking-disabled", "ranking unavailable", nil)
		return
	}
	httpapi.WriteJSON(w, r, http.StatusOK, "public, max-age=3600", publicOpenAPI)
}
