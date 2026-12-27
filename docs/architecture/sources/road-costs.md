# Road-cost sources

Register of the sources behind [road costs](../../product/road-costs.md). The
rights position is the owner's in
[decision 031](../../decisions/031-road-cost-data-and-calculation-pricing.md).

| Data | Publisher and page | Licence or basis | Used for |
| --- | --- | --- | --- |
| Toll plazas and operator buildings | [ANTT open data](https://dados.antt.gov.br/) | CC BY | Plaza identity, roadside bases |
| Federal toll tariffs | [ANTT concession pages](https://www.gov.br/antt/pt-br/assuntos/rodovias/concessionarias/lista-de-concessoes) | Published facts, attribution | Official prices |
| Minimum freight floor | [ANTT legislation](https://anttlegis.antt.gov.br/) | Official act | Freight tables |
| Roads, toll points, prices not in a table | [OpenStreetMap](https://www.openstreetmap.org/copyright), Geofabrik extract | ODbL 1.0, share-alike | Graph, positions, `OSM` prices |
| Free-flow operators, official payment channels, help and emergency numbers | Sem Parar open data, [free flow](https://github.com/Sem-Parar/SEM-PARAR-FREE-FLOW) and [roadside help](https://github.com/Sem-Parar/SEM-PARAR-GUINCHO) | CC BY 4.0 | Payment link, help numbers |
| Fuel economy | [Inmetro PBE Veicular](https://www.gov.br/inmetro/pt-br/assuntos/regulamentacao/avaliacao-da-conformidade/programa-brasileiro-de-etiquetagem/tabelas-de-eficiencia-energetica/veiculos-automotivos-pbe-veicular) | Published facts, attribution | Consumption |
| Energy tariffs and flags | [ANEEL open data](https://dadosabertos.aneel.gov.br/) | ODbL 1.0, attribution | Home charging |
| Lubricant monitoring | [ANP open data](https://www.gov.br/anp/pt-br/centrais-de-conteudo/dados-abertos/o-programa-de-monitoramento-dos-lubrificantes-pml) | Open data, attribution | Motor oil |
| Weather alerts | [INMET Alert-AS](https://alertas2.inmet.gov.br/) | Public service, attribution | Alerts, read live |
| Municipality names and limits | [IBGE](https://servicodados.ibge.gov.br/api/docs/) | Public data, attribution | Seats and places |

`ARTESP` is a reserved price source. Its only machine-readable table is older
than the tariffs in force, so São Paulo state tolls use the OpenStreetMap value
and its status until a current table exists.

Values left out: concessions that ended, plazas marked inactive, positions far
from the concession's road, and OpenStreetMap tolls whose every charge is zero.

## Preparation

1. `python3 -I tools/station-prep/scripts/road_cost_sources.py NEW_RAW_DIR`
   fetches every address of the reviewed table `road_cost_sources.json` and
   checks its host, size and format. Copy `road_cost_run.json` to
   `NEW_RAW_DIR/run.json` and review it: act in force, dates, map edition and
   digest. `src/road/operators.json` joins the operator names of all sources
   and is reviewed by hand.
2. `extract_road_network BRAZIL.osm.pbf NEW_NETWORK_FILE` reads the extract and
   keeps roads, municipality seats and toll points.
3. `prepare_road_costs RAW_DIR NETWORK_FILE STORED_SNAPSHOT_DIR NEW_OUTPUT_DIR THREADS`
   joins everything, refuses inconsistent tables, and writes the catalogs, the
   graph and `manifest.json` with the digest of every input and output.
   `STORED_SNAPSHOT_DIR` is `backend/internal/modules/roadcost/snapshot`: an
   empty toll list, or one that lost more than a fifth of the stored tolls, is
   refused.
4. Compare the printed counts and reference distances with the last edition,
   copy the directory to `backend/internal/modules/roadcost/snapshot/`, copy
   `tolls`, `operators` and `vehicles` as compact JSON to
   `data/src/main/assets/road-costs/*.seed` and run the module tests. The
   `.seed` extension keeps them compressed in the APK.

The server refuses to start when a file does not match the manifest.

## Road graph file (`abrg1`)

The graph keeps only the roads used by the fastest route between two
municipality seats, with and without toll avoidance. It is a derived database
of OpenStreetMap, © OpenStreetMap contributors, ODbL 1.0.

The file is the text `abrg1` and a line feed, then unsigned LEB128 numbers:

1. Three string tables: states, roads, toll ids. Each is a count, then length
   and UTF-8 bytes of every string.
2. Cities: count, then IBGE code, name, state index, vertex and metres from
   the seat to the road.
3. Vertices: count, then for each vertex its number of edges. Each edge is the
   target (zigzag difference from the vertex), metres, tenths of a second, road
   index, state index (255 is unknown), toll count and toll indexes.

## B-BR-ROAD-10 / BUC-ROAD-10 — Announced electricity flag

[ANEEL announced January 2027](https://www.gov.br/aneel/pt-br/assuntos/noticias/2026/ano-novo-comeca-com-bandeira-tarifaria-verde-em-janeiro)
on 23 December. Green continues at zero surcharge. The announcement changes
the flag month only. It does not renew a distributor tariff or any other
catalog. Keep the December edition until midnight in Brasília on 1 January.
The API selects the reviewed flag for each request, and the daily check of the
sources counts the announced month as loaded. Rebuild the static pages
after the boundary. Cached copies may still show the previous dated flag.

For an early announcement, put just the next monthly flag in
`energy-next.json`, add its byte count and SHA-256 to the snapshot manifest
and review the source here. When refreshing the ANEEL tables, include the
current flag in `energy.json` and retire the announcement and its manifest
entry together. Never infer a new flag from the absence of a publication.

## B-BR-ROAD-13 / BUC-ROAD-13 — Edition review

A daily check compares published federal toll dates and prices, the freight
act and its coefficients, and the ANEEL flag month and surcharge with the
reviewed snapshot. Compare the publisher's freight index as well as the
pinned act. A new reference needs an operator to confirm the text and dates.
A missing table, unexpected redirect, failed request or unrecognized page is
unavailable. It cannot announce a new edition. Reuse at most one request per
source address per Brasília day, including failures and concurrent runs.

Prepare changes in a new local directory. Reuse the full snapshot parsers,
retain pending flag announcements, record a diff and refuse any loss of more
than one fifth of the existing toll IDs or federal tariffs. Publication always
requires human review and a separate pull request.

### Daily check and local staging

Build the existing preparer once, then run the check from the repository root.
Use a single persistent cache and the same operator account for both commands.

```sh
cargo build --locked --release --manifest-path tools/station-prep/Cargo.toml --bin prepare_road_costs
python3 -I tools/station-prep/scripts/road_cost_refresh.py NEW_CHECK_DIR
python3 -I tools/station-prep/scripts/road_cost_refresh.py NEW_REVIEW_DIR --stage REVIEWED_RAW_DIR NETWORK_FILE
```

The check runs on demand. It does not install a scheduled job or enable a
server feature. The full acquisition command and the check share
`$XDG_CACHE_HOME/abastevo/road-costs` (default `~/.cache/abastevo/road-costs`)
for the watched addresses. Keep today's reservations even after a failure.
Older days may be archived after review. Redirects require an address review.
There is one serial request per concession URL and each other watched URL.

Read `report.json`. A valid unchanged source has status `same`. Status
`new` asks for review. It covers a later federal tariff page or missing
published price, a different ANTT plaza file, a changed tariff input without
a mapped plaza, a newer SUROC reference on the ANTT freight policy page, a
changed act table or a new flag. The policy page must identify a dated
SUROC act. If its layout changes or it no longer names the act, review
the page manually. The tool reports `unavailable` and blocks staging.
The check exits 2 for unavailable inputs and 1 for a failed run. There is
no inference from the age of a table. Inspect the separate results even
when another source is unavailable.

For a new freight reference, verify the act, publication and effective dates
with ANTT and update the reviewed act URL in `road_cost_sources.json` and
the corresponding facts in `road_cost_run.json` before staging. The tool
does not follow links supplied by a page or guess an effective date.
Use the previously reviewed raw bundle, including the extracted PBEV text,
and the corresponding local road network. Verify the network's origin
against the reviewed OSM digest before use. Staging verifies the reused
raw files against the manifest, fetches B1 distributor data and rebuilds
the catalogs and graph. Check `edition.diff`, `route-checks.json`, the
source dates and digest changes. Only `candidate/` has passed the checks.
An `unverified/` directory after an error must never be published. Confirm
that the existing and next energy flags are still correct and follow the
preparation steps above, including tests and mobile seeds. Keep the live
snapshot unchanged until approval.
