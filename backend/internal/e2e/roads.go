package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/mapdata"
)

// PublishMap publishes a map with one pin: station 1 and its current price.
func (o Operator) PublishMap(ctx context.Context) error {
	seen := time.Now().UTC().Truncate(time.Second).Format(time.RFC3339)
	assertions, err := json.Marshal(Body{"format": "abastevo.map-assertions-v1", "version": 1, "generation": "overlay-e2e", "assertions": []any{Body{
		"id": "e0000000-0000-4000-8000-000000000001", "source": "ANP", "kind": "FUEL_STATION", "name": "Posto Ensaio 1",
		"identities": Body{"station_uuid": stationOne, "cnpj": "11222333000181", "place_id": nil, "equipment_id": nil, "connector_id": nil, "osm_type": nil, "osm_id": nil},
		"location":   Body{"latitude_deg": "-15.6000", "longitude_deg": "-56.1000", "quality": "reviewed", "display_point": "station", "entrance_latitude_deg": nil, "entrance_longitude_deg": nil},
		"services":   []string{"FUEL"},
		"prices": []any{Body{"source": "ANP", "station_uuid": stationOne, "product": "GASOLINE_REGULAR", "unit": "L", "amount_milli_brl": 5790,
			"observed_at": daysAgo(11), "period_start": daysAgo(15), "period_end": daysAgo(9)}},
		"charging": nil, "clocks": Body{"observed_at": seen, "published_at": seen, "fetched_at": seen},
		"rights":       Body{"source": "ANP", "license": "ADMITTED", "attribution": "ANP", "source_sha256": digest([]byte("e2e"))},
		"capabilities": Body{"price_known": true, "pin_eligible": true, "entrance_known": false, "live_status": false},
	}}})
	if err != nil {
		return err
	}
	envelope := Body{"format": "abastevo.map-prepared-v1", "version": 1, "product_class": "PUBLIC_OVERLAY", "visibility": "PUBLIC",
		"profile_id": "map-overlay-e2e-v1", "profile_sha256": digest([]byte("profile")), "rights_sha256": digest([]byte("rights")), "source_revision": "overlay-e2e",
		"inputs":    []any{Body{"file": "poi-assertions-v1.json", "bytes": len(assertions), "sha256": digest(assertions), "roots": 1}},
		"artifacts": Body{"assertions": Body{"bytes": len(assertions), "records": 1, "sha256": digest(assertions)}},
		"counts":    Body{"input": 1, "accepted": 1, "duplicates": 0, "quarantined": 0}}
	raw, err := json.Marshal(envelope)
	if err != nil {
		return err
	}
	if raw, err = json.Marshal(envelope.With(Body{"content_sha256": digest(raw)})); err != nil {
		return err
	}
	_, err = mapdata.NewStore(o.Pool).Publish(ctx, raw, assertions)
	return err
}

// roadsAndMap is a visitor without an account: the pin on the map, the tolls
// of a trip and the floor of a freight on the same road.
func roadsAndMap(t T, target *Target) {
	c := NewClient(t, target)
	const box = "/v1/map/assertions?min_lat=-16&min_lon=-57&max_lat=-15&max_lon=-55&source="
	c.Get(box+"ANP").Want(http.StatusOK).Is("generation", nil, "items", []any{})
	if err := target.Operator.PublishMap(t.Context()); err != nil {
		t.Fatalf("publish the map: %v", err)
	}
	pin := c.Get(box+"ANP").Want(http.StatusOK).Is("items.0.station_uuid", stationOne, "items.0.coordinates.latitude_deg", "-15.6000000", "items.0.prices.0.amount_milli_brl", 5790, "items.0.prices.0.period_end", daysAgo(9))
	if pin.Size("items") != 1 {
		t.Errorf("one station, %d pins", pin.Size("items"))
	}
	// Prices of one source never show under the other one.
	c.Get(box+"COMMUNITY").Want(http.StatusOK).Is("items", []any{})
	c.Get("/v1/map/assertions?min_lat=-23&min_lon=-47&max_lat=-22&max_lon=-46&source=ANP").Want(http.StatusOK).Is("items", []any{})
	c.Get("/v1/map/assertions?min_lat=-30&min_lon=-60&max_lat=0&max_lon=-40&source=ANP").Want(http.StatusBadRequest).Is("error.code", "map.bbox-too-large")

	const road = "from=" + cityCuiaba + "&to=5107925"
	trip := c.Get("/v1/road-costs/trip?"+road).Want(http.StatusOK).Is("from.name", "Cuiabá", "to.name", "Sorriso", "totals.unknown", 0)
	var cars, axles int64
	for i := range trip.Size("tolls") {
		at := fmt.Sprintf("tolls.%d.", i)
		cars += trip.Number(at + "car")
		axles += trip.Number(at + "axle")
	}
	if trip.Size("tolls") == 0 || cars == 0 {
		t.Errorf("a trip on BR-163 without a toll: %.600s", trip.Raw)
	}
	trip.Is("totals.car", cars, "totals.axle", axles)

	freight := c.Get("/v1/road-costs/freight?"+road+"&axles=6&cargo=SOLID_BULK").Want(http.StatusOK).Is("distance_m", trip.Number("distance_m"), "trip.totals.axle", trip.Number("totals.axle"), "toll", 6*trip.Number("totals.axle"))
	freight.Is("floor", freight.Number("displacement")+freight.Number("loading"), "total", freight.Number("floor")+freight.Number("toll"))
	back := c.Get("/v1/road-costs/freight?" + road + "&axles=6&cargo=SOLID_BULK&empty_return=true").Want(http.StatusOK)
	if back.Number("floor") != freight.Number("floor")+back.Number("empty_return") || back.Number("empty_return") <= 0 {
		t.Errorf("the empty return adds %d to a floor of %d, got %d", back.Number("empty_return"), freight.Number("floor"), back.Number("floor"))
	}

	catalog := c.Get("/v1/road-costs/tolls").Want(http.StatusOK)
	again := c.Request(http.MethodGet, "/v1/road-costs/tolls", nil)
	again.Header.Set("If-None-Match", catalog.Header.Get("ETag"))
	c.Send(again).Want(http.StatusNotModified)
	c.Get("/v1/road-costs/trip?from="+cityCuiaba+"&to=9999999").Refused(http.StatusNotFound, "road-costs.unknown-municipality")
	c.Get("/v1/road-costs/trip?"+road+"&speed=200").Refused(http.StatusBadRequest, "road-costs.invalid-parameter")
}
