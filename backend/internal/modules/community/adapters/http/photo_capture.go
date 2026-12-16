package http

import (
	"encoding/json"
	"github.com/jackc/pgx/v5/pgtype"
	"net/http"
	"strings"

	application "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

func (h Handler) photoCapture(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	if h.PhotoCapture == nil {
		httpapi.WriteError(w, r, 503, "community.capture-unavailable", "photo capture unavailable", nil)
		return
	}
	raw, err := httpapi.ReadBody(r, 16<<10)
	var in struct {
		ClientCaptureID    string          `json:"client_capture_id"`
		StationID          string          `json:"station_id"`
		Location           *locationDTO    `json:"location"`
		DevelopmentPreview bool            `json:"development_preview"`
		SystemCamera       json.RawMessage `json:"system_camera"`
	}
	if err == nil {
		err = httpapi.DecodeJSON(raw, &in)
	}
	// Only a JSON boolean opts in. Explicit null and string forms are invalid.
	systemCamera := string(in.SystemCamera) == "true"
	invalidCamera := !systemCamera && len(in.SystemCamera) != 0 && string(in.SystemCamera) != "false"
	var stationUUID pgtype.UUID
	stationErr := stationUUID.Scan(in.StationID)
	if err != nil || invalidCamera || stationErr != nil || !stationUUID.Valid || len(in.StationID) != 36 || (in.DevelopmentPreview && (in.Location != nil || systemCamera)) || strings.TrimSpace(in.StationID) == "" {
		httpapi.WriteError(w, r, 400, "community.capture-invalid", "invalid photo capture request", nil)
		return
	}
	var loc *application.LocationEvidence
	if in.Location != nil {
		loc, err = parseLocationEvidence(in.Location)
	}
	if err != nil {
		httpapi.WriteError(w, r, 400, "community.capture-invalid", "invalid photo capture request", nil)
		return
	}
	result, _, err := h.PhotoCapture(r.Context(), caller, strings.TrimSpace(r.Header.Get("Idempotency-Key")),
		application.PhotoCaptureIntent{ClientCaptureID: in.ClientCaptureID, StationID: in.StationID, Location: loc, DevelopmentPreview: in.DevelopmentPreview, SystemCamera: systemCamera}, raw)
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	body, _ := json.Marshal(result)
	httpapi.WriteJSON(w, r, http.StatusCreated, "no-store", body)
}
