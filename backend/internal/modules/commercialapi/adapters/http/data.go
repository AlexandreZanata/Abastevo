// Package http exposes the customer-facing /v1/data/* commercial API and the
// /v1/developer/* self-service console endpoints (ADR-030).
package http

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/domain"
	roadcost "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/readlimit"
	"github.com/go-chi/chi/v5"
)

// DataHandler serves every endpoint defined in contracts/openapi/commercial-v1.yaml.
type DataHandler struct {
	Store   *adapters.Store
	Reader  *adapters.DataReader
	Limiter *adapters.TokenBucket
	// SandboxLimiter is separate so anonymous addresses never take the slots
	// of paying keys.
	SandboxLimiter *adapters.TokenBucket
	CursorSecret   []byte
	SandboxPerMin  int
	// Roads serves the road-cost datasets; nil answers 503.
	Roads    *roadcost.Service
	ClientIP func(*http.Request) netip.Addr
	Now      func() time.Time
}

func (h DataHandler) now() time.Time {
	if h.Now != nil {
		return h.Now().UTC()
	}
	return time.Now().UTC()
}

func (h DataHandler) resolveIP(r *http.Request) netip.Addr {
	if h.ClientIP != nil {
		return h.ClientIP(r)
	}
	host := r.RemoteAddr
	if ap, err := netip.ParseAddrPort(host); err == nil {
		return ap.Addr().Unmap()
	}
	if a, err := netip.ParseAddr(host); err == nil {
		return a.Unmap()
	}
	return netip.Addr{}
}

func (h DataHandler) RegisterRoutes(r chi.Router) {
	// Metadata
	r.Get("/v1/data/datasets", h.authed("datasets", []string{domain.ScopeStations, domain.ScopePrices, domain.ScopeHistory, domain.ScopeRegional}, domain.CostQuery, h.datasets))
	r.Get("/v1/data/revisions", h.authed("revisions", []string{domain.ScopePrices, domain.ScopeHistory, domain.ScopeRegional}, domain.CostQuery, h.revisions))

	// Stations
	r.Get("/v1/data/stations", h.authed("stations", []string{domain.ScopeStations}, domain.CostQuery, h.searchStations))
	r.Get("/v1/data/stations/nearby", h.authed("nearby", []string{domain.ScopeStations}, domain.CostQuery, h.nearbyStations))
	r.Get("/v1/data/stations/changes", h.authed("changes", []string{domain.ScopeStations}, domain.CostQuery, h.stationChanges))
	r.Get("/v1/data/stations/by-cnpj/{cnpj}", h.authed("stations", []string{domain.ScopeStations}, domain.CostQuery, h.stationByCNPJ))
	r.Get("/v1/data/stations/{station_id}", h.authed("stations", []string{domain.ScopeStations}, domain.CostQuery, h.stationByID))

	// Prices & history
	r.Get("/v1/data/stations/{station_id}/prices", h.authed("prices", []string{domain.ScopePrices}, domain.CostQuery, h.stationPrices))
	r.Get("/v1/data/stations/{station_id}/prices/history", h.authed("history", []string{domain.ScopeHistory}, domain.CostQuery, h.stationHistory))

	// Benchmarks
	r.Get("/v1/data/benchmarks/states/{uf}", h.authed("benchmarks", []string{domain.ScopePrices, domain.ScopeRegional}, domain.CostQuery, h.stateBenchmark))
	r.Get("/v1/data/benchmarks/municipalities/{ibge_code}", h.authed("benchmarks", []string{domain.ScopePrices, domain.ScopeRegional}, domain.CostQuery, h.municipalityBenchmark))
	r.Get("/v1/data/benchmarks/ranking", h.authed("ranking", []string{domain.ScopePrices, domain.ScopeRegional}, domain.CostQuery, h.ranking))

	// Road costs: tolls, trips, freight and vehicle facts
	roads := []string{domain.ScopeRoads}
	r.Get("/v1/data/tolls", h.authed("roads", roads, domain.CostQuery, h.listTolls))
	r.Get("/v1/data/tolls/{toll_id}", h.authed("roads", roads, domain.CostQuery, h.tollByID))
	r.Get("/v1/data/trips/cost", h.authed("trips", roads, domain.CostCalculation, h.tripCost))
	r.Get("/v1/data/freight/quote", h.authed("freight", roads, domain.CostCalculation, h.freightQuote))
	r.Get("/v1/data/freight/floor", h.authed("roads", roads, domain.CostQuery, h.freightFloor))
	r.Get("/v1/data/vehicles/consumption", h.authed("roads", roads, domain.CostQuery, h.vehicleConsumption))
	r.Get("/v1/data/energy/tariffs", h.authed("roads", roads, domain.CostQuery, h.energyTariffs))

	// Account usage (never consumes monthly quota)
	r.Get("/v1/data/usage", h.authed("usage", []string{domain.ScopeUsage}, domain.CostFree, h.usage))

	// Public synthetic sandbox (no API key required, strict IP rate limit)
	r.Get("/v1/data/sandbox/stations", h.sandbox(h.sandboxStations))
	r.Get("/v1/data/sandbox/stations/{station_id}/prices", h.sandbox(h.sandboxPrices))
	r.Get("/v1/data/sandbox/benchmarks/states/{uf}", h.sandbox(h.sandboxBenchmark))
}

func setRateHeaders(w http.ResponseWriter, d adapters.RateDecision) {
	w.Header().Set("RateLimit-Limit", strconv.Itoa(d.Limit))
	w.Header().Set("RateLimit-Remaining", strconv.Itoa(d.Remaining))
	w.Header().Set("RateLimit-Reset", strconv.Itoa(d.ResetSec))
}

func (h DataHandler) sandbox(next http.HandlerFunc) http.HandlerFunc {
	limit := h.SandboxPerMin
	if limit <= 0 {
		limit = 30
	}
	return func(w http.ResponseWriter, r *http.Request) {
		ip := h.resolveIP(r)
		key := "sandbox:unknown"
		if ip.IsValid() {
			key = "sandbox:" + ip.String()
			if subject, ok := readlimit.Subject(ip.String()); ok {
				key = "sandbox:" + subject.String()
			}
		}
		if h.SandboxLimiter != nil {
			dec := h.SandboxLimiter.Allow(key, limit, max(5, limit/3))
			setRateHeaders(w, dec)
			if !dec.Allowed {
				w.Header().Set("Retry-After", strconv.Itoa(dec.RetrySec))
				httpapi.WriteError(w, r, http.StatusTooManyRequests, "api.rate_limited", "sandbox rate limit exceeded", nil)
				return
			}
		}
		w.Header().Set("Abastevo-Source-Attribution", "Fonte: ANP (sandbox)")
		next(w, r)
	}
}

type authedFn func(w http.ResponseWriter, r *http.Request, entry adapters.AuthEntry) (status int, cached bool)

func (h DataHandler) authed(group string, requiredScopes []string, cost int64, fn authedFn) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authz := r.Header.Values("Authorization")
		if len(authz) != 1 {
			httpapi.WriteError(w, r, http.StatusUnauthorized, "api.unauthorized", "missing bearer API key", nil)
			return
		}
		raw, ok := strings.CutPrefix(authz[0], "Bearer ")
		if !ok {
			httpapi.WriteError(w, r, http.StatusUnauthorized, "api.unauthorized", "invalid authorization scheme", nil)
			return
		}
		bearer, err := domain.ParseBearer(strings.TrimSpace(raw))
		if err != nil {
			httpapi.WriteError(w, r, http.StatusUnauthorized, "api.unauthorized", "invalid API key", nil)
			return
		}
		entry, err := h.Store.AuthenticateKey(r.Context(), bearer, h.resolveIP(r), requiredScopes...)
		if err != nil {
			switch {
			case errors.Is(err, domain.ErrScopeDenied):
				httpapi.WriteError(w, r, http.StatusForbidden, "api.scope_denied", "API key lacks required scope", nil)
			case errors.Is(err, domain.ErrIPDenied):
				httpapi.WriteError(w, r, http.StatusForbidden, "api.ip_not_allowed", "source IP outside key allowlist", nil)
			case errors.Is(err, domain.ErrKeyDenied):
				httpapi.WriteError(w, r, http.StatusUnauthorized, "api.unauthorized", "invalid, expired or revoked API key", nil)
			default:
				httpapi.WriteError(w, r, http.StatusServiceUnavailable, "api.unavailable", "authentication unavailable", nil)
			}
			return
		}
		if h.Limiter != nil {
			dec := h.Limiter.Allow("fam:"+entry.Key.FamilyID, entry.Plan.RateLimitPerMin, entry.Plan.Burst)
			setRateHeaders(w, dec)
			if !dec.Allowed {
				w.Header().Set("Retry-After", strconv.Itoa(dec.RetrySec))
				h.Store.RecordCall(r.Context(), entry, group, "429", 0)
				httpapi.WriteError(w, r, http.StatusTooManyRequests, "api.rate_limited", "rate limit exceeded", nil)
				return
			}
		}
		if cost > 0 && entry.CallsUsed+cost > entry.Plan.MonthlyCalls {
			retrySec := int(time.Until(entry.TermEnd).Seconds())
			if retrySec < 60 {
				retrySec = 60
			}
			w.Header().Set("Retry-After", strconv.Itoa(retrySec))
			h.Store.RecordCall(r.Context(), entry, group, "429", 0)
			httpapi.WriteError(w, r, http.StatusTooManyRequests, "api.quota_exceeded", "monthly API quota exhausted", nil)
			return
		}
		w.Header().Set("Abastevo-Source-Attribution", domain.ANPAttribution)
		w.Header().Set("Abastevo-Call-Cost", strconv.FormatInt(cost, 10))
		status, _ := fn(w, r, entry)
		switch {
		case status == http.StatusNotModified:
			h.Store.RecordCall(r.Context(), entry, group, "304", 0)
		case status == http.StatusOK:
			h.Store.RecordCall(r.Context(), entry, group, "2xx", cost)
		case status == http.StatusTooManyRequests:
			h.Store.RecordCall(r.Context(), entry, group, "429", 0)
		case status >= 500:
			h.Store.RecordCall(r.Context(), entry, group, "5xx", 0)
		default:
			h.Store.RecordCall(r.Context(), entry, group, "4xx", 0)
		}
	}
}

func (h DataHandler) writeCached(w http.ResponseWriter, r *http.Request, cacheKey string, build func() (any, error)) (int, bool) {
	if h.Reader.Cache != nil && cacheKey != "" {
		if body, etag, ok := h.Reader.Cache.Open(cacheKey); ok {
			w.Header().Set("ETag", etag)
			w.Header().Set("Cache-Control", "private, max-age=60")
			w.Header().Set("Content-Type", "application/json")
			if httpapi.IfNoneMatch(r, etag) {
				w.WriteHeader(http.StatusNotModified)
				return http.StatusNotModified, true
			}
			w.WriteHeader(http.StatusOK)
			_, _ = body.WriteTo(w)
			return http.StatusOK, true
		}
	}
	payload, err := build()
	if err != nil {
		return writeDataErr(w, r, err), false
	}
	body, err := json.Marshal(payload)
	if err != nil {
		httpapi.WriteError(w, r, http.StatusServiceUnavailable, "api.unavailable", "encoding failed", nil)
		return http.StatusServiceUnavailable, false
	}
	var etag string
	if h.Reader.Cache != nil && cacheKey != "" {
		etag = h.Reader.Cache.Put(cacheKey, body)
	} else {
		etag = httpapi.ETag(body)
	}
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, max-age=60")
	w.Header().Set("Content-Type", "application/json")
	if httpapi.IfNoneMatch(r, etag) {
		w.WriteHeader(http.StatusNotModified)
		return http.StatusNotModified, false
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
	return http.StatusOK, false
}

func writeDataErr(w http.ResponseWriter, r *http.Request, err error) int {
	switch {
	case errors.Is(err, adapters.ErrBadInput):
		httpapi.WriteError(w, r, http.StatusBadRequest, "api.invalid_parameter", "invalid request parameter", nil)
		return http.StatusBadRequest
	case errors.Is(err, adapters.ErrNotFound):
		httpapi.WriteError(w, r, http.StatusNotFound, "api.not_found", "resource not found", nil)
		return http.StatusNotFound
	case errors.Is(err, adapters.ErrRightsWithdrawn):
		httpapi.WriteError(w, r, http.StatusServiceUnavailable, "api.source_withdrawn", "source temporarily unavailable", nil)
		return http.StatusServiceUnavailable
	default:
		httpapi.WriteError(w, r, http.StatusServiceUnavailable, "api.unavailable", "service temporarily unavailable", nil)
		return http.StatusServiceUnavailable
	}
}

func cacheHash(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return fmt.Sprintf("%x", sum[:16])
}

func (h DataHandler) datasets(w http.ResponseWriter, r *http.Request, _ adapters.AuthEntry) (int, bool) {
	items, err := h.Reader.Datasets(r.Context())
	if err != nil {
		return writeDataErr(w, r, err), false
	}
	return h.writeCached(w, r, "", func() (any, error) {
		return map[string]any{
			"items":        items,
			"attribution":  domain.ANPAttribution,
			"generated_at": h.now().Format(time.RFC3339),
		}, nil
	})
}

func (h DataHandler) revisions(w http.ResponseWriter, r *http.Request, _ adapters.AuthEntry) (int, bool) {
	limit, err := httpapi.ParseLimit(r.URL.Query().Get("limit"))
	if err != nil {
		return writeDataErr(w, r, adapters.ErrBadInput), false
	}
	filter := httpapi.FilterHash(fmt.Sprintf("revisions-by-week:%d", limit))
	after, err := httpapi.ParseCursor(h.CursorSecret, r.URL.Query().Get("cursor"), filter, h.now())
	if err != nil {
		return writeDataErr(w, r, adapters.ErrBadInput), false
	}
	version, _ := h.Reader.CacheVersion(r.Context())
	ck := cacheHash("rev", version, strconv.Itoa(limit), after)
	return h.writeCached(w, r, ck, func() (any, error) {
		items, nextRaw, err := h.Reader.Revisions(r.Context(), limit, after)
		if err != nil {
			return nil, err
		}
		next := ""
		if nextRaw != "" {
			next = httpapi.Seal(h.CursorSecret, filter, nextRaw, h.now())
		}
		return map[string]any{"items": items, "next_cursor": next, "attribution": domain.ANPAttribution, "generated_at": h.now().Format(time.RFC3339)}, nil
	})
}

func (h DataHandler) searchStations(w http.ResponseWriter, r *http.Request, _ adapters.AuthEntry) (int, bool) {
	q := r.URL.Query()
	state := strings.ToUpper(strings.TrimSpace(q.Get("state")))
	muni := strings.TrimSpace(q.Get("municipality_code"))
	term := strings.TrimSpace(q.Get("q"))
	if len([]rune(term)) == 1 || len([]rune(term)) > 100 || (muni != "" && len(muni) != 7) {
		return writeDataErr(w, r, adapters.ErrBadInput), false
	}
	limit, err := httpapi.ParseLimit(q.Get("limit"))
	if err != nil {
		return writeDataErr(w, r, adapters.ErrBadInput), false
	}
	filter := httpapi.FilterHash(fmt.Sprintf("stations:%s:%s:%s:%d", state, muni, term, limit))
	after, err := httpapi.ParseCursor(h.CursorSecret, q.Get("cursor"), filter, h.now())
	if err != nil {
		return writeDataErr(w, r, adapters.ErrBadInput), false
	}
	version, _ := h.Reader.CacheVersion(r.Context())
	ck := cacheHash("st", version, state, muni, term, strconv.Itoa(limit), after)
	return h.writeCached(w, r, ck, func() (any, error) {
		items, nextRaw, err := h.Reader.SearchStations(r.Context(), state, muni, term, limit, after)
		if err != nil {
			return nil, err
		}
		next := ""
		if nextRaw != "" {
			next = httpapi.Seal(h.CursorSecret, filter, nextRaw, h.now())
		}
		return map[string]any{"items": items, "next_cursor": next, "attribution": domain.ANPAttribution, "generated_at": h.now().Format(time.RFC3339)}, nil
	})
}

func (h DataHandler) nearbyStations(w http.ResponseWriter, r *http.Request, _ adapters.AuthEntry) (int, bool) {
	q := r.URL.Query()
	lat, latErr := strconv.ParseFloat(q.Get("lat"), 64)
	lon, lonErr := strconv.ParseFloat(q.Get("lon"), 64)
	radiusM := 3000
	if raw := strings.TrimSpace(q.Get("radius_m")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil {
			return writeDataErr(w, r, adapters.ErrBadInput), false
		}
		radiusM = v
	}
	if latErr != nil || lonErr != nil || !(lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180) || radiusM < 100 || radiusM > 15000 {
		return writeDataErr(w, r, adapters.ErrBadInput), false
	}
	limit, err := httpapi.ParseLimit(q.Get("limit"))
	if err != nil {
		return writeDataErr(w, r, adapters.ErrBadInput), false
	}
	// Never cache or echo request coordinates (BR-API-010). The cursor holds
	// their digest: its distance means nothing from another centre.
	filter := httpapi.FilterHash("nearby-exact", strconv.FormatFloat(lat, 'g', -1, 64), strconv.FormatFloat(lon, 'g', -1, 64),
		strconv.Itoa(radiusM), strconv.Itoa(limit))
	cursorVal, err := httpapi.ParseCursor(h.CursorSecret, q.Get("cursor"), filter, h.now())
	if err != nil {
		return writeDataErr(w, r, adapters.ErrBadInput), false
	}
	hasCursor := false
	var afterDist float64
	var afterID string
	if cursorVal != "" {
		dRaw, idRaw, ok := strings.Cut(cursorVal, ":")
		d, err := strconv.ParseFloat(dRaw, 64)
		if !ok || err != nil || d < 0 || idRaw == "" {
			return writeDataErr(w, r, adapters.ErrBadInput), false
		}
		hasCursor, afterDist, afterID = true, d, idRaw
	}
	items, nextRaw, err := h.Reader.NearbyStations(r.Context(), lat, lon, radiusM, limit, hasCursor, afterDist, afterID)
	if err != nil {
		return writeDataErr(w, r, err), false
	}
	next := ""
	if nextRaw != "" {
		next = httpapi.Seal(h.CursorSecret, filter, nextRaw, h.now())
	}
	body, _ := json.Marshal(map[string]any{"items": items, "next_cursor": next, "attribution": domain.ANPAttribution, "generated_at": h.now().Format(time.RFC3339)})
	httpapi.WriteJSON(w, r, http.StatusOK, "no-store", body)
	return http.StatusOK, false
}

func (h DataHandler) stationChanges(w http.ResponseWriter, r *http.Request, _ adapters.AuthEntry) (int, bool) {
	q := r.URL.Query()
	// Whole seconds, so the bound is exactly the since that the answer states.
	since := h.now().AddDate(0, 0, -30).Truncate(time.Second)
	asked := strings.TrimSpace(q.Get("since"))
	if asked != "" {
		t, err := time.Parse(time.RFC3339, asked)
		if err != nil {
			return writeDataErr(w, r, adapters.ErrBadInput), false
		}
		since = t.UTC()
	}
	state := strings.ToUpper(strings.TrimSpace(q.Get("state")))
	limit, err := httpapi.ParseLimit(q.Get("limit"))
	if err != nil {
		return writeDataErr(w, r, adapters.ErrBadInput), false
	}
	// The cursor carries since instead of being bound to it: the default moves
	// with the clock, so the next request could never repeat it.
	filter := httpapi.FilterHash(fmt.Sprintf("changes-since:%s:%d", state, limit))
	cursorVal, err := httpapi.ParseCursor(h.CursorSecret, q.Get("cursor"), filter, h.now())
	if err != nil {
		return writeDataErr(w, r, adapters.ErrBadInput), false
	}
	hasCursor := false
	var afterAt time.Time
	var afterID string
	if cursorVal != "" {
		position := strings.Split(cursorVal, "|")
		if len(position) != 3 || position[2] == "" {
			return writeDataErr(w, r, adapters.ErrBadInput), false
		}
		from, fromErr := time.Parse(time.RFC3339, position[0])
		at, atErr := time.Parse(time.RFC3339, position[1])
		if fromErr != nil || atErr != nil || (asked != "" && from.Unix() != since.Unix()) {
			return writeDataErr(w, r, adapters.ErrBadInput), false
		}
		since, hasCursor, afterAt, afterID = from.UTC(), true, at.UTC(), position[2]
	}
	version, _ := h.Reader.CacheVersion(r.Context())
	ck := cacheHash("chg", version, since.Format(time.RFC3339Nano), state, strconv.Itoa(limit), cursorVal)
	return h.writeCached(w, r, ck, func() (any, error) {
		items, nextRaw, err := h.Reader.StationChanges(r.Context(), since, state, limit, hasCursor, afterAt, afterID)
		if err != nil {
			return nil, err
		}
		next := ""
		if nextRaw != "" {
			next = httpapi.Seal(h.CursorSecret, filter, since.Format(time.RFC3339Nano)+"|"+nextRaw, h.now())
		}
		return map[string]any{"items": items, "next_cursor": next, "since": since.Format(time.RFC3339), "attribution": domain.ANPAttribution, "generated_at": h.now().Format(time.RFC3339)}, nil
	})
}

func (h DataHandler) stationByCNPJ(w http.ResponseWriter, r *http.Request, _ adapters.AuthEntry) (int, bool) {
	cnpj := strings.TrimSpace(chi.URLParam(r, "cnpj"))
	version, _ := h.Reader.CacheVersion(r.Context())
	ck := cacheHash("cnpj", version, cnpj)
	return h.writeCached(w, r, ck, func() (any, error) {
		st, err := h.Reader.StationByCNPJ(r.Context(), cnpj)
		if err != nil {
			return nil, err
		}
		return map[string]any{"station": st, "attribution": domain.ANPAttribution, "generated_at": h.now().Format(time.RFC3339)}, nil
	})
}

func (h DataHandler) stationByID(w http.ResponseWriter, r *http.Request, _ adapters.AuthEntry) (int, bool) {
	id := strings.TrimSpace(chi.URLParam(r, "station_id"))
	version, _ := h.Reader.CacheVersion(r.Context())
	ck := cacheHash("sid", version, id)
	return h.writeCached(w, r, ck, func() (any, error) {
		st, err := h.Reader.StationByID(r.Context(), id)
		if err != nil {
			return nil, err
		}
		return map[string]any{"station": st, "attribution": domain.ANPAttribution, "generated_at": h.now().Format(time.RFC3339)}, nil
	})
}

func (h DataHandler) stationPrices(w http.ResponseWriter, r *http.Request, _ adapters.AuthEntry) (int, bool) {
	id := strings.TrimSpace(chi.URLParam(r, "station_id"))
	fuel := strings.TrimSpace(r.URL.Query().Get("fuel_product"))
	version, _ := h.Reader.CacheVersion(r.Context())
	ck := cacheHash("pr", version, id, fuel)
	return h.writeCached(w, r, ck, func() (any, error) {
		items, err := h.Reader.StationPrices(r.Context(), id, fuel)
		if err != nil {
			return nil, err
		}
		return map[string]any{"station_id": id, "items": items, "attribution": domain.ANPAttribution, "generated_at": h.now().Format(time.RFC3339)}, nil
	})
}

func (h DataHandler) stationHistory(w http.ResponseWriter, r *http.Request, entry adapters.AuthEntry) (int, bool) {
	id := strings.TrimSpace(chi.URLParam(r, "station_id"))
	q := r.URL.Query()
	fuel := strings.TrimSpace(q.Get("fuel_product"))
	fromDate := strings.TrimSpace(q.Get("from"))
	toDate := strings.TrimSpace(q.Get("to"))
	if fromDate != "" {
		if _, err := time.Parse("2006-01-02", fromDate); err != nil {
			return writeDataErr(w, r, adapters.ErrBadInput), false
		}
	}
	if toDate != "" {
		if _, err := time.Parse("2006-01-02", toDate); err != nil {
			return writeDataErr(w, r, adapters.ErrBadInput), false
		}
	}
	limit, err := httpapi.ParseLimit(q.Get("limit"))
	if err != nil {
		return writeDataErr(w, r, adapters.ErrBadInput), false
	}
	planFloor := entry.Plan.HistoryFloor(h.now())
	// The plan, not its floor: the floor moves at midnight between two pages.
	filter := httpapi.FilterHash(fmt.Sprintf("hist:%s:%s:%s:%s:%s:%d", id, fuel, fromDate, toDate, entry.Plan.Code, limit))
	cursorVal, err := httpapi.ParseCursor(h.CursorSecret, q.Get("cursor"), filter, h.now())
	if err != nil {
		return writeDataErr(w, r, adapters.ErrBadInput), false
	}
	hasCursor := false
	var afterDate, afterID string
	if cursorVal != "" {
		d, pid, ok := strings.Cut(cursorVal, ":")
		if !ok || d == "" || pid == "" {
			return writeDataErr(w, r, adapters.ErrBadInput), false
		}
		hasCursor, afterDate, afterID = true, d, pid
	}
	version, _ := h.Reader.CacheVersion(r.Context())
	ck := cacheHash("hist", version, id, fuel, fromDate, toDate, planFloor, strconv.Itoa(limit), cursorVal)
	return h.writeCached(w, r, ck, func() (any, error) {
		items, nextRaw, floorOut, err := h.Reader.StationHistory(r.Context(), id, fuel, fromDate, toDate, planFloor, limit, hasCursor, afterDate, afterID)
		if err != nil {
			return nil, err
		}
		next := ""
		if nextRaw != "" {
			next = httpapi.Seal(h.CursorSecret, filter, nextRaw, h.now())
		}
		return map[string]any{"station_id": id, "history_floor_date": floorOut, "items": items, "next_cursor": next, "attribution": domain.ANPAttribution, "generated_at": h.now().Format(time.RFC3339)}, nil
	})
}

func (h DataHandler) stateBenchmark(w http.ResponseWriter, r *http.Request, _ adapters.AuthEntry) (int, bool) {
	uf := strings.ToUpper(strings.TrimSpace(chi.URLParam(r, "uf")))
	fuel := strings.TrimSpace(r.URL.Query().Get("fuel_product"))
	rev := strings.TrimSpace(r.URL.Query().Get("revision_id"))
	version, _ := h.Reader.CacheVersion(r.Context())
	ck := cacheHash("bm-uf", version, uf, fuel, rev)
	return h.writeCached(w, r, ck, func() (any, error) {
		return h.Reader.Benchmark(r.Context(), "state", uf, fuel, rev)
	})
}

func (h DataHandler) municipalityBenchmark(w http.ResponseWriter, r *http.Request, _ adapters.AuthEntry) (int, bool) {
	code := strings.TrimSpace(chi.URLParam(r, "ibge_code"))
	fuel := strings.TrimSpace(r.URL.Query().Get("fuel_product"))
	rev := strings.TrimSpace(r.URL.Query().Get("revision_id"))
	version, _ := h.Reader.CacheVersion(r.Context())
	ck := cacheHash("bm-muni", version, code, fuel, rev)
	return h.writeCached(w, r, ck, func() (any, error) {
		return h.Reader.Benchmark(r.Context(), "municipality", code, fuel, rev)
	})
}

func (h DataHandler) ranking(w http.ResponseWriter, r *http.Request, _ adapters.AuthEntry) (int, bool) {
	q := r.URL.Query()
	fuel := strings.TrimSpace(q.Get("fuel_product"))
	state := strings.ToUpper(strings.TrimSpace(q.Get("state")))
	muni := strings.TrimSpace(q.Get("municipality_code"))
	limit, err := httpapi.ParseLimit(q.Get("limit"))
	if err != nil {
		return writeDataErr(w, r, adapters.ErrBadInput), false
	}
	version, _ := h.Reader.CacheVersion(r.Context())
	ck := cacheHash("rank", version, fuel, state, muni, strconv.Itoa(limit))
	return h.writeCached(w, r, ck, func() (any, error) {
		return h.Reader.Ranking(r.Context(), fuel, state, muni, limit)
	})
}

func (h DataHandler) usage(w http.ResponseWriter, r *http.Request, entry adapters.AuthEntry) (int, bool) {
	u, err := h.Store.Usage(r.Context(), entry.Key.WorkspaceID)
	if err != nil {
		return writeDataErr(w, r, err), false
	}
	body, _ := json.Marshal(u)
	httpapi.WriteJSON(w, r, http.StatusOK, "no-store", body)
	return http.StatusOK, false
}

func (h DataHandler) sandboxStations(w http.ResponseWriter, r *http.Request) {
	body, _ := json.Marshal(map[string]any{
		"sandbox":      true,
		"items":        domain.SandboxStations(),
		"next_cursor":  "",
		"attribution":  "Fonte: ANP (dados sintéticos de sandbox)",
		"generated_at": h.now().Format(time.RFC3339),
	})
	httpapi.WriteJSON(w, r, http.StatusOK, "public, max-age=300", body)
}

func (h DataHandler) sandboxPrices(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "station_id")
	items, ok := domain.SandboxPrices(id)
	if !ok {
		httpapi.WriteError(w, r, http.StatusNotFound, "api.not_found", "sandbox station not found", nil)
		return
	}
	body, _ := json.Marshal(map[string]any{
		"sandbox":      true,
		"station_id":   id,
		"items":        items,
		"attribution":  "Fonte: ANP (dados sintéticos de sandbox)",
		"generated_at": h.now().Format(time.RFC3339),
	})
	httpapi.WriteJSON(w, r, http.StatusOK, "public, max-age=300", body)
}

func (h DataHandler) sandboxBenchmark(w http.ResponseWriter, r *http.Request) {
	uf := strings.ToUpper(strings.TrimSpace(chi.URLParam(r, "uf")))
	if len(uf) != 2 {
		httpapi.WriteError(w, r, http.StatusBadRequest, "api.invalid_parameter", "invalid uf", nil)
		return
	}
	body, _ := json.Marshal(domain.SandboxBenchmark(uf, h.now()))
	httpapi.WriteJSON(w, r, http.StatusOK, "public, max-age=300", body)
}
