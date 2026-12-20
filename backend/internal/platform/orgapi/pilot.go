package orgapi

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

type pilotKey struct{}

func InPilot(ctx context.Context) bool { return ctx.Value(pilotKey{}) == true }

// PilotBodyOK supplements DTO validation on both the web and signed batch
// paths. Empty optional fields and disabled switches carry no private data.
func PilotBodyOK(raw []byte) bool {
	var v any
	return json.Unmarshal(raw, &v) == nil && allowedPilotValue(v)
}
func allowedPilotValue(value any) bool {
	switch obj := value.(type) {
	case map[string]any:
		for name, item := range obj {
			switch strings.ToLower(name) {
			case "work_phone", "work_email", "plate", "serial_number", "invoice_document_id", "document_id", "photo_on_not_ok", "latitude", "longitude", "lat", "lng", "lon", "latitude_e7", "longitude_e7", "lat_e7", "lng_e7", "lon_e7":
				if item != nil && item != "" && item != false {
					return false
				}
			}
			if !allowedPilotValue(item) {
				return false
			}
		}
	case []any:
		for _, item := range obj {
			if !allowedPilotValue(item) {
				return false
			}
		}
	}
	return true
}

func (gateway Gateway) IsPilot(ctx context.Context, scope kernel.OrgScope) (bool, error) {
	if gateway.Pilot == nil {
		return false, nil
	}
	return gateway.Pilot(ctx, scope)
}
func excludedFromPilot(permission, path string) bool {
	return strings.HasPrefix(permission, "gps.") || strings.Contains(path, "/tracking/") || strings.Contains(path, "/documents/") || strings.Contains(path, "/attachments/") || strings.Contains(path, "/track/") || strings.Contains(path, "/location/")
}

// ProjectPilot labels existing response metadata, including paginated views.
// Never rewrite arbitrary strings, identifiers, stored data or numeric amounts.
func ProjectPilot(view any) {
	switch v := view.(type) {
	case map[string]any:
		for key, value := range v {
			if key == "data_mode" && value == "SYNTHETIC" {
				v[key] = "PILOT"
				continue
			}
			ProjectPilot(value)
		}
	case []map[string]any:
		for _, item := range v {
			ProjectPilot(item)
		}
	case []any:
		for _, item := range v {
			ProjectPilot(item)
		}
	}
}
