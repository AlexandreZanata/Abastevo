package http

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/adapters"
	roadhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/adapters/http"
	roadcost "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/application"
	roads "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/go-chi/chi/v5"
)

// Attribution lines of the road-cost datasets. OpenStreetMap facts stay
// identified and open (ODbL); see decision 031.
const (
	economyAttribution = "Fonte: Inmetro, PBE Veicular"
	energyAttribution  = "Fonte: ANEEL"
	floorAttribution   = "Fonte: ANTT"
)

var (
	statePattern = regexp.MustCompile(`^[A-Z]{2}$`)
	roadPattern  = regexp.MustCompile(`^[A-Z]{2,4}-[0-9]{3,4}$`)
	slugPattern  = regexp.MustCompile(`^[a-z0-9-]{1,80}$`)
)

// roadSource announces the source and refuses when the datasets are off.
func (h DataHandler) roadSource(w http.ResponseWriter, r *http.Request, attribution string) bool {
	if h.Roads == nil {
		httpapi.WriteError(w, r, http.StatusServiceUnavailable, "api.unavailable", "road costs unavailable", nil)
		return false
	}
	w.Header().Set("Abastevo-Source-Attribution", asciiHeader(attribution))
	return true
}

// asciiHeader keeps a header value inside visible ASCII.
func asciiHeader(value string) string {
	return strings.NewReplacer("© ", "", "ô", "o", "ã", "a", "é", "e", "í", "i", "á", "a", "ç", "c").Replace(value)
}

// page reads limit and cursor bound to the other filters.
func (h DataHandler) roadPage(name string, q url.Values, filters ...string) (int, string, string, error) {
	limit, err := httpapi.ParseLimit(q.Get("limit"))
	if err != nil {
		return 0, "", "", adapters.ErrBadInput
	}
	filter := httpapi.FilterHash(append([]string{name, h.Roads.GeneratedOn(), strconv.Itoa(limit)}, filters...)...)
	after, err := httpapi.ParseCursor(h.CursorSecret, q.Get("cursor"), filter, h.now())
	if err != nil {
		return 0, "", "", adapters.ErrBadInput
	}
	return limit, after, filter, nil
}

func (h DataHandler) roadList(items []json.RawMessage, next, filter, attribution string) map[string]any {
	cursor := ""
	if next != "" {
		cursor = httpapi.Seal(h.CursorSecret, filter, next, h.now())
	}
	return map[string]any{
		"items": items, "next_cursor": cursor, "attribution": attribution,
		"dataset_date": h.Roads.GeneratedOn(), "generated_at": h.now().Format(time.RFC3339),
	}
}

func (h DataHandler) listTolls(w http.ResponseWriter, r *http.Request, _ adapters.AuthEntry) (int, bool) {
	if !h.roadSource(w, r, roadcost.Attribution) {
		return http.StatusServiceUnavailable, false
	}
	values := r.URL.Query()
	q := roadhttp.NewQuery(values, "state", "road", "operator_id", "kind", "limit", "cursor")
	filter := roadcost.TollFilter{UF: q.Text("state"), Road: q.Text("road"), OperatorID: q.Text("operator_id"), Kind: q.Text("kind")}
	valid := (filter.UF == "" || statePattern.MatchString(filter.UF)) && (filter.Road == "" || roadPattern.MatchString(filter.Road)) &&
		(filter.OperatorID == "" || slugPattern.MatchString(filter.OperatorID)) &&
		(filter.Kind == "" || filter.Kind == "PLAZA" || filter.Kind == "FREE_FLOW")
	limit, after, hash, err := h.roadPage("tolls", values, filter.UF, filter.Road, filter.OperatorID, filter.Kind)
	if q.Failed() || !valid || err != nil {
		return writeDataErr(w, r, adapters.ErrBadInput), false
	}
	return h.writeCached(w, r, "", func() (any, error) {
		items, next := h.Roads.TollPage(filter, after, limit)
		return h.roadList(items, next, hash, roadcost.Attribution), nil
	})
}

func (h DataHandler) tollByID(w http.ResponseWriter, r *http.Request, _ adapters.AuthEntry) (int, bool) {
	if !h.roadSource(w, r, roadcost.Attribution) {
		return http.StatusServiceUnavailable, false
	}
	id := chi.URLParam(r, "toll_id")
	if !slugPattern.MatchString(id) {
		return writeDataErr(w, r, adapters.ErrBadInput), false
	}
	return h.writeCached(w, r, "", func() (any, error) {
		toll, ok := h.Roads.TollRecord(id)
		if !ok {
			return nil, adapters.ErrNotFound
		}
		return map[string]any{"toll": toll, "attribution": roadcost.Attribution, "dataset_date": h.Roads.GeneratedOn()}, nil
	})
}

func (h DataHandler) vehicleConsumption(w http.ResponseWriter, r *http.Request, _ adapters.AuthEntry) (int, bool) {
	if !h.roadSource(w, r, economyAttribution) {
		return http.StatusServiceUnavailable, false
	}
	values := r.URL.Query()
	q := roadhttp.NewQuery(values, "brand", "model", "q", "limit", "cursor")
	filter := roadcost.VehicleFilter{Brand: q.Text("brand"), Model: q.Text("model"), Text: q.Text("q")}
	valid := len(filter.Brand) <= 100 && len(filter.Model) <= 100 && len(filter.Text) <= 100
	limit, after, hash, err := h.roadPage("vehicles", values, filter.Brand, filter.Model, filter.Text)
	if q.Failed() || !valid || err != nil {
		return writeDataErr(w, r, adapters.ErrBadInput), false
	}
	return h.writeCached(w, r, "", func() (any, error) {
		items, next := h.Roads.VehiclePage(filter, after, limit)
		return h.roadList(items, next, hash, economyAttribution), nil
	})
}

func (h DataHandler) energyTariffs(w http.ResponseWriter, r *http.Request, _ adapters.AuthEntry) (int, bool) {
	return h.roadDocument(w, r, roadcost.CatalogEnergy, energyAttribution)
}

func (h DataHandler) freightFloor(w http.ResponseWriter, r *http.Request, _ adapters.AuthEntry) (int, bool) {
	return h.roadDocument(w, r, roadcost.CatalogFreightFloor, floorAttribution)
}

func (h DataHandler) roadDocument(w http.ResponseWriter, r *http.Request, name, attribution string) (int, bool) {
	if !h.roadSource(w, r, attribution) {
		return http.StatusServiceUnavailable, false
	}
	if roadhttp.NewQuery(r.URL.Query()).Failed() {
		return writeDataErr(w, r, adapters.ErrBadInput), false
	}
	return h.writeCached(w, r, "", func() (any, error) {
		document, ok := h.Roads.Document(name)
		if !ok {
			return nil, adapters.ErrNotFound
		}
		return json.RawMessage(document.Body), nil
	})
}

func (h DataHandler) tripCost(w http.ResponseWriter, r *http.Request, _ adapters.AuthEntry) (int, bool) {
	if !h.roadSource(w, r, roadcost.Attribution) {
		return http.StatusServiceUnavailable, false
	}
	q := roadhttp.NewQuery(r.URL.Query(), "from", "to", "avoid_tolls", "round_trip", "weekend", "vehicle", "km_l_tenths", "price_milli")
	vehicle, ok := roads.ParseVehicleClass(q.Text("vehicle"))
	question := roadcost.TripCostQuestion{
		From: q.Municipality("from"), To: q.Municipality("to"), Vehicle: vehicle,
		AvoidTolls: q.Flag("avoid_tolls", false), RoundTrip: q.Flag("round_trip", false), Weekend: q.Flag("weekend", false),
		KmLTenths: q.Number("km_l_tenths", 0, 1, 1_000), PriceMilli: q.Number("price_milli", 0, 1, 100_000),
	}
	if q.Failed() || !ok {
		return writeDataErr(w, r, adapters.ErrBadInput), false
	}
	return h.writeCached(w, r, "", func() (any, error) {
		answer, err := h.Roads.TripCost(r.Context(), question)
		if err != nil {
			return nil, roadErr(err)
		}
		return tripCostBody(question, answer, h.Roads.GeneratedOn()), nil
	})
}

func tripCostBody(question roadcost.TripCostQuestion, answer roadcost.TripCostAnswer, date string) map[string]any {
	body := map[string]any{
		"vehicle": question.Vehicle.String(), "round_trip": question.RoundTrip, "weekend": question.Weekend,
		"distance_m": answer.DistanceMeters, "total": answer.Total, "energy": nil, "return_trip": nil,
		"toll": map[string]any{
			"amount": answer.Tolls.Amount, "priced": answer.Tolls.Priced, "unknown": answer.Tolls.Unknown,
			"unconfirmed": answer.Tolls.Unconfirmed, "by_distance": answer.Tolls.ByDistance,
		},
		"trip": roadhttp.TripBody(answer.Out, date), "attribution": roadcost.Attribution, "dataset_date": date,
	}
	if answer.Energy != nil {
		body["energy"] = map[string]any{
			"volume_milli": answer.Energy.VolumeMilli, "cost": answer.Energy.Cost,
			"km_l_tenths": question.KmLTenths, "price_milli": question.PriceMilli,
		}
	}
	if answer.Back != nil {
		body["return_trip"] = roadhttp.TripBody(*answer.Back, date)
	}
	return body
}

func (h DataHandler) freightQuote(w http.ResponseWriter, r *http.Request, _ adapters.AuthEntry) (int, bool) {
	if !h.roadSource(w, r, roadcost.Attribution) {
		return http.StatusServiceUnavailable, false
	}
	question, refused := roadhttp.ParseFreight(r.URL.Query())
	if refused != "" {
		return writeDataErr(w, r, adapters.ErrBadInput), false
	}
	return h.writeCached(w, r, "", func() (any, error) {
		answer, err := h.Roads.Freight(r.Context(), question)
		if err != nil {
			return nil, roadErr(err)
		}
		return roadhttp.FreightBody(h.Roads.Floor(), question, answer, h.Roads.GeneratedOn()), nil
	})
}

// roadErr maps route errors; a full queue is an outage of ours (503) and
// costs nothing.
func roadErr(err error) error {
	switch {
	case errors.Is(err, roadcost.ErrInvalid):
		return adapters.ErrBadInput
	case errors.Is(err, roadcost.ErrUnknownMunicipality), errors.Is(err, roadcost.ErrNoRoute):
		return adapters.ErrNotFound
	}
	return err
}
