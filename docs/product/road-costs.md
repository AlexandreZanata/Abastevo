# Road costs: tolls, trips, freight and vehicle running costs

Road costs answer one question: how much does this trip cost, and why. They
join facts that already have an owner (ANTT, OpenStreetMap, Inmetro,
ANEEL, ANP, INMET) with the fuel prices Abastevo already serves. Every value
carries its source and date. A value that nobody published is shown as
missing, never estimated in silence.

The data is prepared offline by the Rust tool in `tools/station-prep`
(`extract_road_network`, `prepare_road_costs`), reviewed as a versioned snapshot in `backend/internal/modules/roadcost/snapshot/` and
served by the API. Sources and rights are in the
[source register](../architecture/sources/road-costs.md).

## B-BR-ROAD-01 Toll catalog

- One toll is one place where a charge happens: a plaza or a free-flow gantry.
  Booths and gantries of the same operator less than 400 m apart are one toll:
  a plaza that became free flow keeps both on the map and charges once. It is
  shown as free flow, because the person may have to pay later. Booths up to
  2.5 km apart with the same plaza number in the ANTT list are one toll too.
- An ANTT plaza and a mapped booth of the same operator are the same toll up to
  2.5 km apart, up to 8 km when they have the same name, or up to 15 km when
  they also have the same road. A booth within
  300 m of an ANTT plaza takes the operator that ANTT lists there.
- A booth beside the main road with another price, on another road of the map,
  is a toll of its own (a ramp).
- A toll keeps every charging point with its position and the travel bearing
  in which it charges. A charge that exists in one direction only is never
  added to the other direction.
- Positions come from OpenStreetMap when a mapped booth exists, otherwise from
  ANTT. An ANTT position more than 1.5 km from the concession's own road, with
  no booth of the same operator within 2.5 km, is dropped, not moved.
- Tolls marked inactive or carrying an inactivation date are excluded, and so
  are ferries, town entry fees, points outside Brazil and booths with neither
  operator nor price (private gates).
- A list without a single usable toll is a failure of the source. The apps
  refuse it and keep the last good list, or the one shipped with them; the list
  of operators is renewed all the same.

## B-BR-ROAD-02 Toll price and its status

Prices are integer centavos for three bases: `car` (two axles, single wheel),
`moto` and `axle` (commercial vehicle, per axle). Precedence:

1. The regulator's current table (`ANTT`), when the plaza is identified in
   it. Status `OFFICIAL`. `ARTESP` is reserved: no current table exists yet.
2. The OpenStreetMap value, when the same value exists in the current table of
   that concession. Status `OFFICIAL`, source `OSM`.
3. The OpenStreetMap value checked in the last 12 months. Status `COMMUNITY`.
4. An older or undated OpenStreetMap value. Status `UNCONFIRMED`; the screen
   says "não confirmado".
5. No value. Status `UNKNOWN`; the toll is listed and the total says how many
   tolls have no price. It is never counted as zero.

A plaza that the table lists without a car price is `UNKNOWN`: the map value is
never used there, because the table says that this price does not exist.

A price in the table has one or two decimals, after a comma or a point: `11,40`
and `11.40` are the same. A dot separates thousands only beside a comma. A price
without a certain meaning, such as `1.140` or `1140`, or above R$ 200 holds the
preparation, and the snapshot in use stays. The same happens when the new list of
tolls is empty or has over a fifth fewer than the stored one.

Weekend prices, when published, are kept apart and apply on Saturday and
Sunday. Tolls charged by distance travelled (`by_distance`) are listed with a
notice and never added to the total.

## B-BR-ROAD-03 Tolls on a route

- A toll is on the route when the route passes within 60 m of one of its
  points and the route's bearing there is within 60 degrees of the point's
  bearing. A point without bearing matches both directions.
- Points of the same toll less than 3 km apart along the route are one pass:
  one direction can have its own booths.
- A route between two cities takes the free lanes where lanes charged by
  distance run beside them (Dutra between São Paulo and Guarulhos). A route
  drawn by the person's own map keeps the lanes it uses.
- Each toll counts once per pass. A round trip is two routes: the return is
  matched against the reversed bearings, so one-way charges are not doubled.
- The API reuses search memory only within each calculation slot. Separate
  public and commercial slots share the immutable graph and completed routes.
  A previous search cannot change a later route, including failed searches,
  reverse directions or a change in toll preference.
- The app matches on the device. The route and the position never leave it.

## B-BR-ROAD-04 Vehicle classes for tolls

| Class | Charge |
| --- | --- |
| `MOTORCYCLE` | `moto` |
| `CAR` | `car` |
| `CAR_TRAILER_3_AXLES` | `car` x 1.5 |
| `CAR_TRAILER_4_AXLES` | `car` x 2 |
| `COMMERCIAL_n` (n = 2..9 axles, truck or bus with double wheels) | `axle` x n |

Halves are rounded up to the centavo. A missing base price makes that toll
unknown for the class.

## B-BR-ROAD-05 Trip cost

Total = energy + tolls + costs the person typed (parking, food, lodging,
other). Energy uses the vehicle's consumption (typed, or the Inmetro value of
the chosen model), split between city and highway, and the price the person
sees and can change. A margin for load, air conditioning and traffic is an
explicit percentage chosen by the person, zero by default; the app does not
invent a correction. The result shows cost per kilometre, per person, refuel
stops for the tank, and the share of each part.

The route card on the map shows the energy when it knows the car's consumption
and the ANP price of the person's city. The consumption the person measured
wins. Otherwise it uses the car's registered value: city up to 30 km of route,
highway beyond, and says which one. When only one of them is known, it answers
for both. The calculator starts from the same car, with both values.

## B-BR-ROAD-06 Freight floor (piso mínimo)

- Coefficients are the ones of Annex II of ANTT Resolution 5.867/2020 in force
  (act and date shown). Floor = distance x CCD + CC.
- Table A: whole combination or single truck. B: tractor unit only. C and D:
  the same two cases for high-performance operations.
- An axle count without a column uses the next lower column, or the next
  higher when there is none (art. 5, paragraph 5).
- The mandatory empty return, when it applies, is 92% of CCD x return distance
  (art. 5, paragraph 6). In a city-to-city estimate use the reverse route with
  the same toll preference. For a single typed distance use that distance for
  each direction. The outbound displacement and loading charge stay unchanged.
  See the [ANTT guidance on empty returns](https://www.gov.br/antt/pt-br/assuntos/cargas/ciot-para-todos-1/perguntas-frequentes/perguntas-frequentes-ciot/).
- Tolls are always added on top (art. 3, paragraph 3) and shown apart. Profit,
  taxes and administration are not part of the floor and the screen says so.
- The diesel cost is information about the trip, never added to the floor.
- The result is an estimate for negotiation, not a legal opinion.

## B-BR-ROAD-07 Consumption and ethanol parity

- The Inmetro table gives km/l for ethanol and gasoline, city and highway. The
  person picks the exact version; similar versions are never guessed.
- With both values known, ethanol pays off when `ethanol price / gasoline
  price` is below `ethanol km/l / gasoline km/l` of that car. Without them the
  70% reference stays, labelled as a general reference.

- For a mixed trip, use distance shares. Given U urban kilometres out of
  100, litres per fuel are U / city km/l + (100 − U) / highway km/l.
  Multiply by the corresponding price per litre. Use unrounded values for
  parity and costs. A difference strictly below 0.5 percentage points
  between the price ratio and parity remains a tie.

**BUC-ROAD-07 Compare a flex car on a mixed trip.** Start with editable
prices, optionally from the station link in B-BR-SEO-12. Pick a version,
choose city and highway, then adjust the urban share. Show both simulated
costs per 100 km and their absolute difference. Round only for display.
On small screens repeat the current verdict next to the distance control.
For a conclusive verdict, flag a fragile cost advantage if changing ethanol
km/l alone by 1% against that advantage would reverse the cost ordering.
This is an illustrative sensitivity check, never a measured error bound.
Changing a consumption manually detaches the car. Clearing the car removes
its consumption values. The free calculator keeps the trip, prices and
vehicle in the browser. It needs no account, route lookup or forecast.

## B-BR-ROAD-08 Free flow and roadside help

- A route with a gantry warns that there is no booth, that payment without a
  tag is due within 30 days, and links only to the official channel.
- Each operator shows its own emergency number. Roadside bases come from ANTT.
- No payment happens in Abastevo and no plate is collected.

## B-BR-ROAD-09 Weather alerts

INMET alerts are shown for the municipality the person already chose. The app
reads them for that municipality code, creates the notice on the device and
follows the notification rules in [notifications](notifications.md). Text,
severity and validity are INMET's, with its name.

A closed alert is normal and is dropped. An alert that no longer follows the
known profile is left out and counted; when more alerts are unreadable than
readable, the whole answer is refused and the last good one stays for up to
three hours. Keys that the profile does not know are ignored. The API writes
`road-costs.weather-source` to its log when this starts, and once an hour while
it lasts.

## B-BR-ROAD-10 Home charging reference

Cost per kWh = (TUSD + TE + flag surcharge) of the distributor the person
picks, before taxes. The screen says "referência sem impostos; confira sua
conta" and lets the person type the value on the bill, which wins.

From the fifth day of a month on, the flag of an earlier month is late. The
value stays, and the apps say that the flag is of a past month and that the one
of this month may change the price.

## B-BR-ROAD-11 Motor oil quality

Results of ANP's lubricant monitoring (PML), by brand and year, with the
number of samples next to every rate. Fewer than five samples show counts
only. It informs maintenance; it never ranks brands.

## B-BR-ROAD-12 What is free and what is paid

- Free: toll list, map layer, total on a route, free-flow notice, help
  numbers, consumption lookup, own-car parity, weather alerts, the site's
  calculators and pages, and the open data files.
- Premium: the trip calculator that joins every factor and keeps the plan.
- Commercial API: managed queries ([decision 030](../decisions/030-abastevo-commercial-api.md)).
  A catalog query costs 1 call; a trip or freight calculation costs 5
  ([decision 031](../decisions/031-road-cost-data-and-calculation-pricing.md)).

## Data contract

All payloads are UTF-8 JSON. Money is integer centavos unless the name says
otherwise. Dates are `YYYY-MM-DD`. `null` means not published.

`GET /v1/road-costs/tolls`

```json
{"format": "abastevo.road-tolls-v1", "generated_on": "2026-12-21",
 "license": "ODbL-1.0", "attribution": "...",
 "tolls": [{"id": "osm-1797706004", "name": "São Miguel do Iguaçu",
   "kind": "PLAZA", "operator": "EPR Iguaçu", "operator_id": "epr-iguacu",
   "road": "BR-277", "uf": "PR", "municipality": "São Miguel do Iguaçu",
   "lat": -25.42703, "lon": -54.36410,
   "points": [[-25.42690, -54.36420, 59], [-25.42716, -54.36400, 239]],
   "car": 1840, "moto": 0, "axle": 1840,
   "car_weekend": null, "moto_weekend": null, "axle_weekend": null,
   "price_source": "ANTT", "price_date": "2026-11-08",
   "price_status": "OFFICIAL", "by_distance": false}]}
```

`kind` is `PLAZA` or `FREE_FLOW`. `price_source` is `ANTT`, `ARTESP`, `OSM` or
`null`. A point is `[lat, lon, bearing or null]`.

`GET /v1/road-costs/operators`

```json
{"format": "abastevo.road-operators-v1", "generated_on": "2026-12-21",
 "operators": [{"id": "epr-iguacu", "name": "EPR Iguaçu",
   "roads": ["BR-277"], "ufs": ["PR"], "phone": "0800 277 0163",
   "whatsapp": null, "site": "https://…", "free_flow": true,
   "payment_url": "https://…", "source_url": "https://…",
   "checked_on": "2026-11-09"}],
 "bases": [{"operator_id": "epr-iguacu", "operator": "EPR Iguaçu",
   "road": "BR-277", "uf": "PR", "km": "704.9", "lat": -25.4, "lon": -54.3}],
 "emergency": [{"name": "Polícia Rodoviária Federal", "number": "191"}],
 "free_flow_due_days": 30}
```

`GET /v1/road-costs/vehicles`: `{"format": "abastevo.fuel-economy-v1",
"edition": "2026", "source_url", "vehicles": [{"id", "category", "brand",
"model", "version", "engine", "transmission", "propulsion": "COMBUSTION" |
"HYBRID" | "PLUGIN_HYBRID" | "ELECTRIC", "fuel": "FLEX" | "GASOLINE" |
"ETHANOL" | "DIESEL" | "ELECTRIC", "ethanol_city", "ethanol_highway",
"gasoline_city", "gasoline_highway", "mj_km", "range_km"}]}`. Consumption is in
tenths of km/l (diesel models use the `gasoline_*` fields, as in the source
table); `mj_km` is hundredths of MJ/km.

`GET /v1/road-costs/energy`: `{"format": "abastevo.home-energy-v1", "flag":
{"name", "month", "surcharge_e4"}, "distributors": [{"id", "name", "cnpj",
"kwh_e4", "valid_from", "valid_to", "act"}]}`. `_e4` is ten-thousandths of a
real per kWh; `act` is `null` when ANEEL leaves it empty.

`GET /v1/road-costs/motor-oils`: `{"format": "abastevo.motor-oils-v1",
"years": [{"year", "samples", "nonconforming"}], "brands": [{"brand",
"holder", "samples", "nonconforming", "last_year"}], "recent_nonconforming":
[{"brand", "holder", "grade", "level", "batch", "bulletin", "year",
"summary"}]}`.

`GET /v1/road-costs/freight-floor`: `{"format": "abastevo.freight-floor-v1",
"act", "effective_from", "diesel_reference_milli", "source_url", "tables":
[{"code": "A", "combination": true, "high_performance": false, "rows":
[{"cargo": "GENERAL", "axles": {"5": {"ccd_e4": 68284, "cc": 65756}}}]}]}`.

`GET /v1/road-costs/cities`: `{"cities": [["4106902", "Curitiba", "PR"]]}`,
only municipalities with a road connection in the graph.

`GET /v1/road-costs/trip?from=4106902&to=3550308&avoid_tolls=false`

```json
{"from": {"ibge": "4106902", "name": "Curitiba", "uf": "PR"},
 "to": {"ibge": "3550308", "name": "São Paulo", "uf": "SP"},
 "distance_m": 408000, "duration_s": 17000, "roads": ["BR-116"],
 "ufs": ["PR", "SP"], "tolls": [], "totals": {"car": 0, "moto": 0,
 "axle": 0, "priced": 0, "unknown": 0, "unknown_moto": 0, "unknown_axle": 0,
 "unconfirmed": 0, "by_distance": 0},
 "generated_on": "2026-12-21", "attribution": "..."}
```

`priced`, `unknown` and `unconfirmed` count tolls for a car; `unknown_moto` and
`unknown_axle` count what the other two sums leave out. `tolls` items have the
catalog fields without `points`. `404
road-costs.no-route` when no road connects the two municipalities and `404
road-costs.unknown-municipality` when one of them has no road in the graph.

`GET /v1/road-costs/freight` takes `from`, `to` and `avoid_tolls`, or
`distance_km` and an optional `toll` in centavos; plus `axles` (2..9), `cargo`, `combination` (default true), `high_performance`,
`empty_return`, `diesel_price_milli`, `diesel_km_l_tenths`:

```json
{"act": "Portaria SUROC 22/2026", "effective_from": "2026-09-30",
 "table": "A", "cargo": "GENERAL", "axles": 5, "axles_used": 5,
 "distance_m": 408000, "displacement": 278599, "loading": 65756,
 "empty_return": 0, "floor": 344355, "toll": 0, "toll_unknown": 0,
 "toll_return": null, "toll_return_unknown": null, "total": 344355,
 "diesel": null, "trip": null, "attribution": "..."}
```

`toll_return` is the toll of the empty return: information, not in the total,
because the act does not say who pays it.
`toll_return_unknown` counts the tolls it leaves out. With both diesel parameters,
`diesel` is `{"liters_milli", "cost", "price_milli", "km_l_tenths"}`. `trip` is
the trip object above, or `null` for a typed distance.

`cargo`: `SOLID_BULK`, `LIQUID_BULK`, `REFRIGERATED`, `CONTAINER`, `GENERAL`,
`NEO_BULK`, `DANGEROUS_SOLID_BULK`, `DANGEROUS_LIQUID_BULK`,
`DANGEROUS_REFRIGERATED`, `DANGEROUS_CONTAINER`, `DANGEROUS_GENERAL`,
`PRESSURIZED_BULK`.

`GET /v1/road-costs/weather-alerts?municipality=4106902`: `{"source":
"INMET", "fetched_at", "stale": false, "alerts": [{"id", "event",
"severity": "POTENTIAL_DANGER" | "DANGER" | "GREAT_DANGER", "starts_at",
"ends_at", "risks": [], "instructions": [], "source_url"}]}`.

`GET /v1/road-costs/road-graph`: the derived graph as an open file (ODbL 1.0);
its layout is in the [source register](../architecture/sources/road-costs.md).

Every catalog response has an `ETag` and `Cache-Control: public,
max-age=3600`. Errors use the canonical envelope
with `road-costs.invalid-parameter` (400, also for an unknown parameter),
`road-costs.busy` (503) and `road-costs.weather-unavailable` (503).
`ANPFUEL_ROAD_COSTS_ENABLED=false` removes every route above.
