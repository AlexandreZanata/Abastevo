# 031 — Road-cost data, its rights and the price of a calculation

- **Status:** Accepted (owner decision, 2026-12-21)
- **Related:** [012](012-licensing-and-hosted-business.md), [030](030-abastevo-commercial-api.md), [road costs](../product/road-costs.md), [source register](../architecture/sources/road-costs.md)

## Context

Toll, freight, consumption and energy values exist in public sources, but in
separate places and formats. No public API answers "how much does this trip
cost". The federal regulator (ANTT) publishes plaza positions and tariff
tables; state regulators mostly publish PDF files. OpenStreetMap has the
positions of nearly every toll and many prices, under a share-alike database
licence (ODbL 1.0).

Decision 030 kept every OpenStreetMap-derived value out of the paid API until
its rights were reviewed.

## Decision

1. **Official first.** A price comes from the regulator's table when the plaza
   is identified in it. OpenStreetMap only fills what is missing, and every
   value says which source and status it has.
2. **OpenStreetMap data stays open.** The toll catalog and the road graph are
   derived databases under ODbL 1.0. Both are free to download at
   `/v1/road-costs/tolls` and `/v1/road-costs/road-graph`, without a key, in
   the same edition the paid API uses. Every answer that uses them carries the
   attribution. The payment is for the managed query, never for the data. The
   ANEEL tariffs have the same licence and the same treatment at
   `/v1/road-costs/energy`.
3. **Facts published by ANTT and Inmetro may be used**, in the paid API too:
   values, positions, numbers and names, with the source and date. Page text,
   images and layouts are not copied. The owner accepts this risk; this record
   is not a legal opinion.
4. **Same plans, weighted calls.** No new plan and no new Stripe product. A
   query costs 1 call; a trip or freight calculation costs 5. The
   `Abastevo-Call-Cost` header states it. The quota check refuses a
   calculation that would pass the limit.
5. **The freight calculator is public.** The site has the calculator for
   everyone and the developer portal has a panel with the same calculation.
6. **A separate scope.** `roads.read` protects the new endpoints. Existing keys
   do not gain it; a new key does.
7. **Own search capacity.** The paid API has route-search slots of its own, so
   anonymous questions on the site cannot make paid calculations wait.
8. **One switch.** `ANPFUEL_ROAD_COSTS_ENABLED=false` stops the public and the
   paid endpoints and the calls to INMET.

This changes point 3 of decision 030 for road-cost data only. Station
coordinates that come from OpenStreetMap stay out of the paid station
endpoints.

## Consequences

- The snapshot is a reviewed file in the repository, not a live feed. Tariffs
  change through the year, so each value shows its date and the snapshot must
  be prepared again when a table changes.
- State tolls depend on OpenStreetMap volunteers until a regulator publishes a
  current machine-readable table.
- Anyone may rebuild the toll catalog from the open file. The paid product is
  the calculation, the availability and the support.
