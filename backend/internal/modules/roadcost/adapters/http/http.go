// Package http serves the public road-cost reads of
// docs/product/road-costs.md.
package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/go-chi/chi/v5"
)

const (
	catalogCache = "public, max-age=3600"
	weatherCache = "public, max-age=300"
)

// Handler serves anonymous reads; it keeps no request data.
type Handler struct {
	Service *application.Service
	Weather *application.Weather
}

// RegisterRoutes mounts /v1/road-costs.
func (h Handler) RegisterRoutes(r chi.Router) {
	for _, name := range []string{
		application.CatalogTolls, application.CatalogOperators, application.CatalogVehicles, application.CatalogEnergy,
		application.CatalogMotorOils, application.CatalogFreightFloor, application.CatalogCities,
	} {
		r.Get("/v1/road-costs/"+name, h.catalog(name))
	}
	r.Get("/v1/road-costs/road-graph", h.graph)
	r.Get("/v1/road-costs/trip", h.trip)
	r.Get("/v1/road-costs/freight", h.freight)
	r.Get("/v1/road-costs/weather-alerts", h.weather)
}

func (h Handler) catalog(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		document, ok := h.Service.Document(name)
		if !ok {
			httpapi.WriteError(w, r, http.StatusNotFound, "road-costs.not-found", "catalog not found", nil)
			return
		}
		httpapi.WriteJSONWithETag(w, r, http.StatusOK, catalogCache, document.Body, document.ETag)
	}
}

// graph offers the derived OpenStreetMap database under its own licence.
func (h Handler) graph(w http.ResponseWriter, r *http.Request) {
	document := h.Service.GraphFile()
	w.Header().Set("ETag", document.ETag)
	w.Header().Set("Cache-Control", catalogCache)
	w.Header().Set("Link", `<https://opendatacommons.org/licenses/odbl/1-0/>; rel="license"`)
	if httpapi.IfNoneMatch(r, document.ETag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="abastevo-road-graph.bin"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(document.Body)
}

func (h Handler) trip(w http.ResponseWriter, r *http.Request) {
	q := NewQuery(r.URL.Query(), "from", "to", "avoid_tolls")
	from, to, avoid := q.Municipality("from"), q.Municipality("to"), q.Flag("avoid_tolls", false)
	if q.Failed() {
		invalid(w, r, q.Field())
		return
	}
	trip, err := h.Service.Trip(r.Context(), from, to, avoid)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	write(w, r, catalogCache, TripBody(trip, h.Service.GeneratedOn()))
}

func (h Handler) freight(w http.ResponseWriter, r *http.Request) {
	question, field := ParseFreight(r.URL.Query())
	if field != "" {
		invalid(w, r, field)
		return
	}
	answer, err := h.Service.Freight(r.Context(), question)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	write(w, r, catalogCache, FreightBody(h.Service.Floor(), question, answer, h.Service.GeneratedOn()))
}

func (h Handler) weather(w http.ResponseWriter, r *http.Request) {
	q := NewQuery(r.URL.Query(), "municipality")
	code := q.Municipality("municipality")
	if q.Failed() {
		invalid(w, r, q.Field())
		return
	}
	found, err := h.Weather.ForMunicipality(r.Context(), code)
	if err != nil {
		httpapi.WriteError(w, r, http.StatusServiceUnavailable, "road-costs.weather-unavailable", "weather alerts unavailable", nil)
		return
	}
	write(w, r, weatherCache, map[string]any{
		"source": "INMET", "fetched_at": found.FetchedAt.UTC().Format(time.RFC3339), "stale": found.Stale, "alerts": found.Alerts,
	})
}

func write(w http.ResponseWriter, r *http.Request, cache string, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		httpapi.WriteError(w, r, http.StatusInternalServerError, "road-costs.internal", "response not available", nil)
		return
	}
	httpapi.WriteJSON(w, r, http.StatusOK, cache, body)
}

func invalid(w http.ResponseWriter, r *http.Request, field string) {
	httpapi.WriteError(w, r, http.StatusBadRequest, "road-costs.invalid-parameter", "invalid request parameter",
		[]httpapi.Detail{{Field: field, Code: "invalid"}})
}

func writeErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, application.ErrUnknownMunicipality):
		httpapi.WriteError(w, r, http.StatusNotFound, "road-costs.unknown-municipality", "municipality not found in the road graph", nil)
	case errors.Is(err, application.ErrNoRoute):
		httpapi.WriteError(w, r, http.StatusNotFound, "road-costs.no-route", "no road connects the municipalities", nil)
	case errors.Is(err, application.ErrInvalid):
		httpapi.WriteError(w, r, http.StatusBadRequest, "road-costs.invalid-parameter", "invalid request parameter", nil)
	case errors.Is(err, application.ErrBusy), errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		w.Header().Set("Retry-After", "5")
		httpapi.WriteError(w, r, http.StatusServiceUnavailable, "road-costs.busy", "try again", nil)
	default:
		httpapi.WriteError(w, r, http.StatusInternalServerError, "road-costs.internal", "response not available", nil)
	}
}

// Query reads strict parameters: unknown, repeated or malformed ones fail.
type Query struct {
	values url.Values
	bad    string
}

// NewQuery refuses any parameter outside allowed.
func NewQuery(values url.Values, allowed ...string) *Query {
	q := &Query{values: values}
	known := map[string]bool{}
	for _, name := range allowed {
		known[name] = true
	}
	for name, list := range values {
		if !known[name] || len(list) != 1 {
			q.fail(name)
		}
	}
	return q
}

func (q *Query) fail(field string) {
	if q.bad == "" {
		q.bad = field
	}
}

// Failed reports whether any parameter was refused.
func (q *Query) Failed() bool { return q.bad != "" }

// Field is the first refused parameter.
func (q *Query) Field() string { return q.bad }

// Fail marks a parameter as refused by a rule outside the query itself.
func (q *Query) Fail(field string) { q.fail(field) }

// Text returns the raw value, empty when absent.
func (q *Query) Text(name string) string { return q.values.Get(name) }

// Municipality reads a required seven-digit IBGE code.
func (q *Query) Municipality(name string) string {
	code := q.values.Get(name)
	if number, err := strconv.ParseUint(code, 10, 32); err != nil || len(code) != 7 || number < 1_100_000 {
		q.fail(name)
	}
	return code
}

// Flag reads true or false.
func (q *Query) Flag(name string, missing bool) bool {
	switch q.values.Get(name) {
	case "":
		return missing
	case "true":
		return true
	case "false":
		return false
	}
	q.fail(name)
	return missing
}

// Number reads an integer inside [low, high]; absent gives missing.
func (q *Query) Number(name string, missing, low, high int64) int64 {
	raw := q.values.Get(name)
	if raw == "" {
		return missing
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value < low || value > high {
		q.fail(name)
		return missing
	}
	return value
}

// FreightParameters are the accepted names of a freight calculation.
var FreightParameters = []string{
	"from", "to", "avoid_tolls", "distance_km", "toll", "axles", "cargo", "combination", "high_performance",
	"empty_return", "diesel_price_milli", "diesel_km_l_tenths",
}

// ParseFreight reads a freight question; the second value names a refused
// parameter.
func ParseFreight(values url.Values) (application.FreightQuestion, string) {
	q := NewQuery(values, FreightParameters...)
	question := application.FreightQuestion{
		AvoidTolls:       q.Flag("avoid_tolls", false),
		DistanceMeters:   q.Number("distance_km", 0, 1, domain.MaxDistanceMeters/1_000) * 1_000,
		TypedToll:        q.Number("toll", 0, 0, 10_000_000),
		Axles:            int(q.Number("axles", 0, domain.MinAxles, domain.MaxAxles)),
		Cargo:            q.Text("cargo"),
		Combination:      q.Flag("combination", true),
		HighPerformance:  q.Flag("high_performance", false),
		EmptyReturn:      q.Flag("empty_return", false),
		DieselPriceMilli: q.Number("diesel_price_milli", 0, 1, 100_000),
		DieselKmLTenths:  q.Number("diesel_km_l_tenths", 0, 1, 1_000),
	}
	routed := q.Text("from") != "" || q.Text("to") != ""
	if routed {
		question.From, question.To = q.Municipality("from"), q.Municipality("to")
	}
	switch {
	case question.Axles == 0:
		q.Fail("axles")
	case question.Cargo == "":
		q.Fail("cargo")
	case routed == (question.DistanceMeters != 0):
		q.Fail("distance_km")
	case (question.DieselPriceMilli > 0) != (question.DieselKmLTenths > 0):
		q.Fail("diesel_km_l_tenths")
	}
	return question, q.Field()
}

func seat(city domain.City) map[string]any {
	return map[string]any{"ibge": city.IBGE, "name": city.Name, "uf": city.UF}
}

// TripBody is the wire form of a route.
func TripBody(trip application.Trip, generatedOn string) map[string]any {
	total := func(name string) domain.TollTotals {
		class, _ := domain.ParseVehicleClass(name)
		return domain.SumTolls(trip.Tolls, class, false)
	}
	car, moto := total("CAR"), total("MOTORCYCLE")
	// One axle: half of the two-axle commercial class.
	axle := total("COMMERCIAL_2")
	return map[string]any{
		"from": seat(trip.Path.From), "to": seat(trip.Path.To),
		"distance_m": trip.Path.DistanceMeters, "duration_s": trip.Path.DurationSeconds,
		"roads": trip.Path.Roads, "ufs": trip.Path.UFs, "tolls": trip.Tolls,
		"totals": map[string]any{
			"car": car.Amount, "moto": moto.Amount, "axle": axle.Amount / 2,
			"priced": car.Priced, "unknown": car.Unknown, "unknown_moto": moto.Unknown, "unknown_axle": axle.Unknown,
			"unconfirmed": car.Unconfirmed, "by_distance": car.ByDistance,
		},
		"generated_on": generatedOn, "attribution": application.Attribution,
	}
}

// FreightBody is the wire form of a floor calculation.
func FreightBody(floor domain.FreightFloor, question application.FreightQuestion, answer application.FreightAnswer, generatedOn string) map[string]any {
	body := map[string]any{
		"act": floor.Act, "effective_from": floor.EffectiveFrom, "source_url": floor.SourceURL,
		"table": answer.Quote.Table, "cargo": question.Cargo, "axles": question.Axles, "axles_used": answer.Quote.AxlesUsed,
		"distance_m": answer.DistanceMeters, "displacement": answer.Quote.Displacement, "loading": answer.Quote.Loading,
		"empty_return": answer.Quote.EmptyReturn, "floor": answer.Quote.Floor,
		"toll": answer.Toll, "toll_unknown": answer.Totals.Unknown + answer.Totals.ByDistance,
		"toll_return": nil, "toll_return_unknown": nil,
		"total": answer.Quote.Floor + answer.Toll, "diesel": nil, "trip": nil,
		"generated_on": generatedOn, "attribution": application.Attribution,
	}
	if back := answer.Return; back != nil {
		body["toll_return"], body["toll_return_unknown"] = back.Amount, back.Unknown+back.ByDistance
	}
	if answer.Diesel != nil {
		body["diesel"] = map[string]any{
			"liters_milli": answer.Diesel.VolumeMilli, "cost": answer.Diesel.Cost,
			"price_milli": question.DieselPriceMilli, "km_l_tenths": question.DieselKmLTenths,
		}
	}
	if answer.Trip != nil {
		body["trip"] = TripBody(*answer.Trip, generatedOn)
	}
	return body
}
