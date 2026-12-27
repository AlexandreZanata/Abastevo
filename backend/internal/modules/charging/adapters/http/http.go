package http

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/charging/adapters/read"
	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/charging/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/go-chi/chi/v5"
)

// Handler serves bounded public charging/reference reads. Disabled by
// configuration (404 without touching storage); cursors and ETags bind
// full filters and batch; no ingestion, provider fan-out or private
// fields occur here.
type Handler struct {
	Read         read.Reader
	Secrets      []byte
	Now          func() time.Time
	Enabled      func() bool
	PilotEnabled bool
}

// RegisterRoutes mounts the charging read surface without disturbing
// fuel, ANP or Directory routes.
func (h Handler) RegisterRoutes(r chi.Router) {
	r.Get("/v1/charging/places", h.places)
	r.Get("/v1/charging/places/{id}", h.placeOne)
	r.Get("/v1/charging/coverage", h.coverage)
	r.Get("/v1/charging/catalog/{revision}/offer/{file}", h.catalogOffer)
}

func (h Handler) disabled(w http.ResponseWriter, r *http.Request) bool {
	if h.Enabled != nil && !h.Enabled() {
		httpapi.WriteError(w, r, http.StatusNotFound, "charging.disabled", "charging reads disabled", nil)
		return true
	}
	return false
}

// Both list and coverage queries select exactly one admitted source. Reject
// ambiguous selectors before reading a batch or looking up its counts.
func (h Handler) acceptsProfile(profile string) bool {
	return profile == "ocm-br-20261021-v1" || profile == "pbe-2026-pdf-v1" ||
		profile == domain.NationalCatalogProfile || h.PilotEnabled && read.IsStagingPilotProfile(profile)
}

func (h Handler) places(w http.ResponseWriter, r *http.Request) {
	if h.disabled(w, r) {
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		httpapi.WriteError(w, r, http.StatusBadRequest, "charging.bad-filter", "invalid query", nil)
		return
	}
	for key, values := range q {
		if len(values) != 1 {
			httpapi.WriteError(w, r, http.StatusBadRequest, "charging.bad-filter", "repeated query parameter", nil)
			return
		}
		switch key {
		case "profile", "revision", "limit", "cursor":
		default:
			httpapi.WriteError(w, r, http.StatusBadRequest, "charging.bad-filter", "unsupported query parameter", nil)
			return
		}
	}
	profile := q.Get("profile")
	if !h.acceptsProfile(profile) {
		httpapi.WriteError(w, r, http.StatusBadRequest, "charging.bad-filter", "unknown profile",
			[]httpapi.Detail{{Field: "profile", Code: "vocabulary"}})
		return
	}
	limit, err := httpapi.ParseLimit(q.Get("limit"))
	if err != nil {
		httpapi.WriteError(w, r, http.StatusBadRequest, "charging.bad-limit", "limit must be 1..100",
			[]httpapi.Detail{{Field: "limit", Code: "range"}})
		return
	}
	revision := q.Get("revision")
	fh := httpapi.FilterHash("charging-places", profile, revision, strconv.Itoa(limit))
	lastKey, err := httpapi.ParseCursor(h.Secrets, q.Get("cursor"), fh, h.now())
	if err != nil {
		httpapi.WriteError(w, r, http.StatusBadRequest, "charging.bad-cursor", "cursor invalid, expired or changed",
			[]httpapi.Detail{{Field: "cursor", Code: "invalid"}})
		return
	}
	rows, next, err := h.Read.Places(r.Context(), profile, revision, lastKey, limit)
	if errors.Is(err, read.ErrNationalCursorStale) {
		httpapi.WriteError(w, r, http.StatusBadRequest, "charging.bad-cursor", "catalog generation changed", nil)
		return
	}
	if err != nil {
		sourceDown(w, r)
		return
	}
	wire := make([]map[string]any, 0, len(rows))
	for _, place := range rows {
		facts := placeFacts(place)
		if profile == domain.NationalCatalogProfile {
			facts["groups"] = connectionGroupFacts(place.Groups)
		}
		wire = append(wire, facts)
	}
	var nextCursor *string
	if next != "" {
		sealed := httpapi.Seal(h.Secrets, fh, next, h.now())
		nextCursor = &sealed
	}
	body, _ := json.Marshal(map[string]any{"items": wire, "next_cursor": nextCursor, "generated_at": generatedAt(h.now())})
	httpapi.WriteJSONWithETag(w, r, http.StatusOK, "public, max-age=60", body,
		httpapi.ETag(mustMarshal(map[string]any{"items": wire, "next_cursor": next})))
}

func (h Handler) placeOne(w http.ResponseWriter, r *http.Request) {
	if h.disabled(w, r) {
		return
	}
	id := chi.URLParam(r, "id")
	place, err := h.Read.PlaceDetail(r.Context(), id)
	if errors.Is(err, read.ErrNationalPlaceNotFound) || (err == nil && read.IsStagingPilotProfile(place.Profile) && !h.PilotEnabled) {
		httpapi.WriteError(w, r, http.StatusNotFound, "charging.not-found", "charging place is not in the active catalog", nil)
		return
	}
	if err != nil {
		sourceDown(w, r)
		return
	}
	groups := connectionGroupFacts(place.Groups)
	facts := placeFacts(place)
	facts["groups"] = groups
	facts["generated_at"] = generatedAt(h.now())
	body, _ := json.Marshal(facts)
	httpapi.WriteJSONWithETag(w, r, http.StatusOK, "public, max-age=60", body, placeDetailETag(place, groups))
}

func connectionGroupFacts(groups []read.ConnectionGroup) []map[string]any {
	wire := make([]map[string]any, 0, len(groups))
	for _, group := range groups {
		item := map[string]any{"id": group.ID, "entity_key": group.EntityKey, "external_id": group.ExternalID,
			"connector_code": group.ConnectorCode, "raw_connector_code": group.RawConnectorCode, "current": group.Current}
		if group.PowerW != nil {
			item["power_w"] = *group.PowerW
		}
		if group.ReportedQuantity != nil {
			item["reported_quantity"] = *group.ReportedQuantity
		}
		if group.SourceKey != nil {
			item["source_key"] = *group.SourceKey
		}
		wire = append(wire, item)
	}
	return wire
}

func placeFacts(place read.Place) map[string]any {
	facts := map[string]any{
		"id": place.ID, "entity_key": place.EntityKey, "external_id": place.ExternalID,
		"name": place.Name, "country": place.Country, "latitude": place.Latitude, "longitude": place.Longitude,
		"public_access": place.PublicAccess, "reported_points": place.ReportedPoints,
	}
	if len(place.Sources) != 0 {
		facts["sources"] = place.Sources
	}
	if place.Confidence != "" {
		facts["confidence"], facts["uf"] = place.Confidence, place.UF
		if place.Operator != "" {
			facts["operator"] = place.Operator
		}
		if place.Address != (read.PlaceAddress{}) {
			facts["address"] = place.Address
		}
		if place.AccessClass != "" {
			facts["access_class"] = place.AccessClass
		}
		if place.LinkedStationID != nil {
			facts["linked_station_id"] = *place.LinkedStationID
		}
	}
	return facts
}

func placeDetailETag(place read.Place, groups []map[string]any) string {
	if place.Confidence != "" {
		facts := placeFacts(place)
		facts["groups"] = groups
		return httpapi.ETag(mustMarshal(facts))
	}
	facts := map[string]any{"id": place.ID, "groups": groups}
	if len(place.Sources) != 0 {
		facts["sources"] = place.Sources
	}
	return httpapi.ETag(mustMarshal(facts))
}

func (h Handler) coverage(w http.ResponseWriter, r *http.Request) {
	if h.disabled(w, r) {
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	profile := q.Get("profile")
	if err != nil || len(q) != 1 || len(q["profile"]) != 1 || profile == "" {
		httpapi.WriteError(w, r, http.StatusBadRequest, "charging.bad-filter", "profile required",
			[]httpapi.Detail{{Field: "profile", Code: "required"}})
		return
	}
	if !h.acceptsProfile(profile) {
		httpapi.WriteError(w, r, http.StatusBadRequest, "charging.bad-filter", "unknown profile", nil)
		return
	}
	batchID, err := h.Read.LatestBatch(r.Context(), profile)
	if err != nil {
		sourceDown(w, r)
		return
	}
	coverage, err := h.Read.Coverage(r.Context(), batchID)
	if err != nil {
		sourceDown(w, r)
		return
	}
	facts := map[string]any{
		"profile": coverage.Profile, "source_revision": coverage.SourceRevision,
		"places": coverage.Places, "groups": coverage.Groups, "vehicles": coverage.Vehicles,
	}
	if coverage.Profile == domain.NationalCatalogProfile {
		base := "/v1/charging/catalog/" + coverage.SourceRevision + "/offer/"
		facts["offer"] = map[string]string{"notice": base + offerNoticeFile, "data": base + offerDataFile}
	}
	tag := httpapi.ETag(mustMarshal(facts))
	if coverage.Profile != domain.NationalCatalogProfile {
		tag = httpapi.ETag(mustMarshal(map[string]any{"coverage": coverage}))
	}
	facts["generated_at"] = generatedAt(h.now())
	body, _ := json.Marshal(facts)
	httpapi.WriteJSONWithETag(w, r, http.StatusOK, "public, max-age=60", body,
		tag)
}

func (h Handler) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

func generatedAt(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func sourceDown(w http.ResponseWriter, r *http.Request) {
	httpapi.WriteError(w, r, http.StatusServiceUnavailable, "charging.unavailable", "charging source unavailable", nil)
}

func mustMarshal(value any) []byte {
	raw, _ := json.Marshal(value)
	return raw
}
