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

// pilotPrivate are the inputs the pilot declaration excludes: contact data,
// public identifiers of people and vehicles, personal or insurance documents,
// photos and location (B-BR-EMP-51). The route gate classifies every accepted
// write field, so a new one is a decision and never a silent opening.
var pilotPrivate = map[string]bool{
	// A complete object may disclose an installation, order, service quote,
	// driver qualification or delivery even when its component keys are
	// also used by unrelated, non-identifying workflows.
	"alert_id": true, "binding_token": true, "truck": true, "restriction": true, "delivery": true,
	"tyre": true, "component_event": true, "insurance_claim": true, "claim_number": true, "opened_on": true, "settled_on": true, "comparison": true, "qualification": true, "courses": true,
	"work_phone": true, "work_email": true, "contact": true, "document": true, "plate": true, "serial_number": true, "device_code": true,
	"invoice_document_id": true, "document_id": true, "photo_on_not_ok": true, "is_cover_photo": true,
	"licence_category": true, "licence_categories": true, "licence_expiry_day": true, "licence_enabled": true, "policy_number": true, "insurer_name": true,
	// The registration and the address of a Fiscal party (B-BR-FIS-232).
	"state_registration": true, "street": true, "street_number": true, "complement": true, "district": true, "postal_code": true,
	"latitude": true, "longitude": true, "lat": true, "lng": true, "lon": true,
	"latitude_e7": true, "longitude_e7": true, "lat_e7": true, "lng_e7": true, "lon_e7": true,
}

// PilotPrivate reports whether a pilot may never fill the field.
func PilotPrivate(field string) bool { return pilotPrivate[strings.ToLower(field)] }

func allowedPilotValue(value any) bool {
	switch obj := value.(type) {
	case map[string]any:
		for name, item := range obj {
			if PilotPrivate(name) && item != nil && item != "" && item != false {
				return false
			}
			// A natural person registers with a CPF, a personal document.
			if item == "NATURAL_PERSON" && strings.EqualFold(name, "kind") {
				return false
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
	// Driver requests, advance decisions and bookings are reserved for
	// authorized operational workspaces. Preserve the existing list routes.
	if strings.Contains(path, "/reservations/mine/") || strings.Contains(path, "/maintenance/requests/mine/") ||
		strings.Contains(path, "/advances/") && (strings.HasSuffix(path, "/mine/read") ||
			strings.HasSuffix(path, "/mine/propose") || strings.HasSuffix(path, "/decline")) {
		return true
	}
	return strings.HasPrefix(permission, "gps.") || strings.Contains(path, "/tracking/") ||
		strings.Contains(path, "/integrations/trackers/") || strings.Contains(path, "/documents/") || strings.Contains(path, "/attachments/") || strings.Contains(path, "/track/") || strings.Contains(path, "/location/")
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
