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
3. `prepare_road_costs RAW_DIR NETWORK_FILE NEW_OUTPUT_DIR THREADS` joins
   everything, refuses inconsistent tables, and writes the catalogs, the graph
   and `manifest.json` with the digest of every input and output.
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
The API selects the reviewed flag for each request. Rebuild the static pages
after the boundary. Cached copies may still show the previous dated flag.

For an early announcement, put just the next monthly flag in
`energy-next.json`, add its byte count and SHA-256 to the snapshot manifest
and review the source here. When refreshing the ANEEL tables, include the
current flag in `energy.json` and retire the announcement and its manifest
entry together. Never infer a new flag from the absence of a publication.
