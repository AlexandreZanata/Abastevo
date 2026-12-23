package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"

	"github.com/go-chi/chi/v5"

	application "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

var (
	ErrComparisonAuth   = errors.New("official: authentication required")
	ErrComparisonDenied = errors.New("official: capability required")
)

var stationID = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

// ComparisonHandler serves the Premium comparison (B-BR-HIST-08). The prices
// and the history that it is made of stay public and free.
type ComparisonHandler struct {
	Read application.ComparisonReader
	// Owner proves the live session and the signature of the exact body.
	Owner func(r *http.Request, familyID, accessToken string) (string, error)
	// Allowed answers ErrComparisonDenied without the capability.
	Allowed func(ctx context.Context, owner string) error
}

// RegisterRoutes mounts the comparison.
func (h ComparisonHandler) RegisterRoutes(r chi.Router) {
	r.Post("/v1/prices/comparison", h.compare)
}

func (h ComparisonHandler) compare(w http.ResponseWriter, r *http.Request) {
	var ask struct {
		FamilyID    string   `json:"family_id"`
		AccessToken string   `json:"access_token"`
		StationIDs  []string `json:"station_ids"`
	}
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "application/json" {
		refuseComparison(w, r, application.ErrInvalidFilter)
		return
	}
	raw, err := httpapi.ReadBody(r, 16<<10)
	if err != nil || httpapi.DecodeJSON(raw, &ask) != nil || !validStations(ask.StationIDs) || !stationID.MatchString(ask.FamilyID) || ask.AccessToken == "" {
		refuseComparison(w, r, application.ErrInvalidFilter)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(raw)) // The signature covers these bytes.
	owner, err := h.Owner(r, ask.FamilyID, ask.AccessToken)
	if err == nil {
		err = h.Allowed(r.Context(), owner)
	}
	if err != nil {
		refuseComparison(w, r, err)
		return
	}
	stations, err := application.CompareStations(r.Context(), h.Read, ask.StationIDs)
	if err != nil {
		refuseComparison(w, r, err)
		return
	}
	body, err := json.Marshal(struct {
		Source   string                          `json:"source"`
		Currency string                          `json:"currency"`
		Stations []application.StationComparison `json:"stations"`
	}{"ANP", "BRL", stations})
	if err != nil {
		refuseComparison(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func validStations(ids []string) bool {
	if len(ids) == 0 || len(ids) > application.MaxComparedStations {
		return false
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if !stationID.MatchString(id) || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

func refuseComparison(w http.ResponseWriter, r *http.Request, err error) {
	status, code := http.StatusServiceUnavailable, "official.unavailable"
	switch {
	case errors.Is(err, application.ErrInvalidFilter), errors.Is(err, application.ErrBadUUID):
		status, code = http.StatusBadRequest, "official.invalid"
	case errors.Is(err, ErrComparisonAuth):
		status, code = http.StatusUnauthorized, "official.auth-required"
	case errors.Is(err, ErrComparisonDenied):
		status, code = http.StatusForbidden, "official.capability-required"
	}
	httpapi.WriteError(w, r, status, code, "comparison unavailable or refused", nil)
}
