# Server-side ANP ingestion and shared contracts

Source of official observations: ANP. Source of canonical platform station IDs: Directory. Source of published server official revisions: Official. Android's cached ANP data remains authoritative for its existing offline screens until an explicitly tested migration; do not merge the stores silently.

## Import stages

1. Discover allowlisted HTTPS ANP listing links and survey dates; conditional fetch with ETag/Last-Modified where supported. Scheduled daily discovery with a single active import lock, plus restricted manual command. Retry with bounded backoff; no scraping in public handlers.
2. Validate every redirect host/path, reject private/reserved network targets and enforce time/size limits. Initial limits: 30 MiB compressed file, 250 MiB total uncompressed content, 100 worksheets, 500k rows; adjust only with a measured ANP sample. Guard ZIP/XML bombs, external entities, traversal and workbook formula evaluation.
3. Download to bounded temporary storage, hash bytes and record source/version. Same dataset checksum/parser version is idempotent. Retain URL, checksum, discovery time and parser version.
4. Detect sheet/header layout by validated names/signatures, not only fixed row offsets. Parse streaming; normalize known labels/units/dates using fixtures. Store raw decimal text; price values up to three decimal places convert exactly to milli-BRL; greater nonzero precision quarantines the row, except workbook cells that are exact IEEE-754 noise of a ≤3-decimal value (B-BR-002a: admitted with the raw text kept and a `float-noise` admission count in the run evidence; parser `anp-v2`). Never silently round.
5. Resolve CNPJ (numeric or alphanumeric with correct check digits) to stable station ID. Preserve source address components and leading zeroes. Unknown fuel/CNPJ/invalid required fields enter typed quarantine; do not coerce them. Recognized old numeric XLSX values may be padded only under a documented source rule and valid checksum. After the publication the sheet gives name and city to the sellers that no other source describes ([B-BR-STATION-SURVEY-01 to 06](../product/stations/identity-and-ev-catalog.md#2-business-rules-write-first-as-b-br-entries)).
6. Validate source row counts/duplicates, survey boundaries and previous-run deltas. Unknown headers or missing essential columns fail the import. Initial publication review threshold: >1% quarantined rows or >20% unexplained row-count drop compared with comparable dataset requires operator review; thresholds versioned. Every skipped row counts and produces a reason, so parser breakage cannot silently publish an empty week.
7. Publish complete validated revision and directory updates through owned interfaces/short transactions. Large imports stage rows in batches, then atomically switch publication pointer. Partial batches are never visible as the current official revision.
8. Changed source bytes create a new revision with supersedes reference, keeping previous prices. Reprocess errors safely; no truncating current tables. Cleanup staging/temp data separately.

## Weekly survey: finding the week

The [ANP page](../architecture/data-sources.md) says where the file of each week is. Discovery (`anp-discovery`, daily at 00:00 UTC) reads it once per run, up to 4 MiB, and queues one `anp-import` per week and content.

- **B-BR-SOURCE-01.** The week that crosses the year may be in the folder of either year: ANP used the new one in 2024/2025 and 2025/2026, and the old one in 2023/2024. Without a link on the page, discovery looks in the folder of the last day first, then in the one of the first day, and queues the week once.
- **B-BR-SOURCE-02.** The station file of a week is the XLSX that the page links under the header of that week, whatever its name, inside the survey folder of the [contract](../../contracts/testdata/anp-source/source-v1.json). The weekly summary is never taken for it. Nothing outside that folder is asked for. The import still checks the columns and the date of each row, so a wrong link publishes nothing.
- **B-BR-SOURCE-03.** When the page cannot be read, or links no usable file for a week, the two usual names are tried and nothing else. A week that is already published is then followed only at its own address: under a usual name may stand the first file, which ANP corrected under another one.
- **B-BR-SOURCE-04.** Each run looks at the current and the previous week, for corrections, and at every other of the last five weeks that is not published yet. The same bytes under another address are not a correction.
- **B-BR-SOURCE-05.** What is not certain is held: the last good week stays, and the job fails with one fixed code and one sentence per problem ([what to do](../operations/anp-source-drift.md#codes)). A published week waits for nothing: when the page links a second, different file for it, the published one stays and the log says so (`official.second-station-file`), while the last `-N` correction of a dated name enters. The survey is late when its newest week ended more than 11 days ago. A file whose import already ended without prices for the week, as when ANP copies the block of a week and forgets to change the link, is `listed-not-imported`: the usual names are tried, and the week is told until it has prices. A week that ANP skipped is one line in the log (`official.survey-gap`), not a failure.
- **B-BR-SOURCE-06.** A sheet that the review holds publishes nothing, and its `anp-import` job ends dead with the same reason at every attempt: `empty`, `quarantine-share` (over 1% of the rows cannot be used) or `row-drop` (over 20% fewer rows than the published sheet it is compared with: the same week, or else the one before). The refusal belongs to the content. A content that was already refused is not downloaded again, and a corrected file enters by itself. A sheet that arrives after a newer one of its week ends without an error.

## Enforcement workbook

The enforcement edition is one cumulative workbook, so each version replaces the whole published one.

- **B-BR-ENF-01.** A workbook without rows, or whose columns are not the known ones, is refused. The preparer writes nothing, a manifest with zero rows is not accepted, and the published edition stays. The job fails with `native preparation unavailable`, which does not say which of the two it was: open the workbook and compare its first row.
- **B-BR-ENF-02.** A workbook with over a fifth fewer rows than the published edition is held with `row-drop` and both counts, because a cumulative file only grows. A real fall of that size waits for a release: nobody can accept it by hand.

## Geolocation plan

ANP sample station files do not contain station coordinates. Keep missing positions explicit. Use a provider/dataset that permits the required geocoding volume and attribution, with global quota, cache, timeout and retry. The public [Nominatim policy](https://operations.osmfoundation.org/policies/nominatim/) imposes shared-service limits and restricts systematic queries; it is not assumed suitable for national background geocoding.

Initial backend coverage may target one pilot municipality. Geocoded results record provider/time/quality/address match; ambiguous/city-centroid results cannot establish precise proximity. Manual reviewed location revisions are audited. Failed geocoding does not block textual station lookup or official prices. No geocoding request on every nearby read or observation. Provider selection is D05 before P02-T07; the rest of backend development can use deterministic fixtures.

## Shared fixture format and rollout

`contracts/testdata/anp/` will contain a manifest with format_version, provenance, source hash, expected normalization and `compatibility` classification. Each case has an ID, input, expected backend output and expected legacy-Android output where they intentionally differ. No production user data.

Required cases: all seven fuel products; legacy PREMIUM/aditivada mapping; unknown/accent/space labels; units L/M3/KG_13; 5.999 precision; empty/negative/zero prices; Excel numeric dates and leap/day-boundary cases; survey-week range; numeric CNPJ/leading zeros/new alphanumeric/checksum invalid; structured address components; header shifts; duplicate rows; same file retry; corrected source revision; malformed ZIP/XML; missing sheet; national versus state/municipal summaries.

P02 adds fixtures and Go consumers, records expected Android divergences using the imported tests/source, but changes no Android production or test source before G09. P10 adds the Kotlin fixture harness and resolves intentional incompatibilities one at a time. Full Android↔Go contract certification is therefore a P10 integration gate, not falsely claimed at G09. G09 requires frozen fixtures, Go verification and documented compatibility deltas.

Parser/library selection is D06: compare bounded streaming implementation with a maintained Go XLSX library on representative input, memory, security and licensing. Go standard ZIP/XML APIs may suffice, but do not casually build a complete spreadsheet engine. Select/pin the minimum necessary dependency before P02-T04.

## Weekly price history

`ops prices history --weeks <1..120>` queues one plan. The plan reads the ANP listing and queues one import for each past week that the listing names, oldest first, one minute apart and outside 06:15 to 08:15 UTC, when the backup and the registry sync run. They have their own place in the worker, so a slow answer of ANP keeps no other job waiting. The weekly import goes on as before. `ops prices compare` queues only the comparison.

- **B-BR-HIST-01.** The survey week comes from the title of the sheet (`PERÍODO: ... A ...`), Sunday to Saturday and already over. File names of older weeks are not a source of dates. ANP published a municipal summary under the file name of 2025-06-29 to 2025-07-05: that week stays a gap.
- **B-BR-HIST-02.** A week that is already published keeps its prices. The import only adds the city averages when they are missing, and only from the sheet that is current. The present and the previous week belong to the weekly import, which also creates their new stations; the history leaves them alone until they are published.
- **B-BR-HIST-03.** A past sheet creates no station. Rows of sellers that are not in the directory count as `unlisted`, stay in the city averages and never count as quarantined. The averages of such a week in rankings and benchmarks are those of the whole sheet; a list of stations has only stations of the directory. The country total of sellers includes those whose city is not known; how many of them sell one fuel is not stored, so `unlocated_observations` is zero in such a week.
- **B-BR-HIST-04.** A city average counts each seller of the sheet once: its newest collection, then the first row. The city is the one written in the sheet, by its IBGE code. Averages belong to one revision and never change. A station that moved is compared in each week with the city of that week, and its trend is of the newest city. The city of a station is read from the current sheet of each week, so a corrected sheet corrects it too.
- **B-BR-HIST-05.** A week counts for a station only when its city had at least five sellers with that fuel. The periods are 4, 12 and 52 weeks and need 2, 6 and 13 observed weeks. Below that the answer is `INSUFFICIENT_SAMPLE` and no figure. The number of sellers in the city is always told.
- **B-BR-HIST-06.** The deviation is the mean of the weekly differences between the station and its city. Below half a percent of the price it is `EQUAL`; the same limit makes a city trend `STEADY`.
- **B-BR-HIST-07.** Every publication builds the comparison again from the stored weeks, in one transaction. The past weeks that end within one hour share the refresh of the next full hour. A retry asks for it again. A week that ANP did not publish stays a gap; ages count calendar weeks.
- **B-BR-HIST-08.** The prices and their history stay public and free. The comparison is Premium: `POST /v1/prices/comparison` needs a live session, the signature of the body and the `professional.report` capability, checked on the server.
- **B-BR-HIST-09.** No import stores a row collected on a day outside its week (`outside-window`). The newest row of a station therefore names its newest week, and a read of the current price visits no other week.
- **B-BR-HIST-10.** The current official prices of a station are those of the newest survey week whose current sheet has it, among the last 12. A replaced sheet counts for nothing. An older one is history: the station answers without a current price, and the row stays in its history.
- **B-BR-HIST-11.** The rows of a past week are compared only with the week right before it. Without that week there is nothing to compare: in the summer of 2025 the sheets lost a fifth of their rows within a month. A past week that is refused, or that was refused before, ends as a dead job that names the reason, which the import run keeps too. The file of 2025-06-29 always does.

A past week starts no notice, bulletin or export. The station tables read the last 12 weeks at most and the [price history series](../enterprise/portal-routes.md#price-history-series) reads 104; the periodic check of the export builds it again when one of those weeks appears or is replaced.

To name the sellers stored as `Posto <CNPJ>` before 2026-12-24, run `ops prices history --weeks 16` once after the release: only the weekly import creates sellers, and the first one in production was the survey of 2026-10-18. It changes no price. Before it, install `station-load` and `station-sync` of that release for the [daily registry sync](../../infra/deploy/registry/README.md#installation-and-resources): the older ones do not know a name or city that came from the survey, and one seller whose survey city differs from the registry stops their whole publication. Count what is left with:

```sql
SELECT count(*) FILTER (WHERE s.display_name = 'Posto ' || i.normalized_value) AS without_name,
       count(*) FILTER (WHERE s.municipality_code IS NULL) AS without_city
FROM directory_stations s
JOIN directory_identifiers i ON i.station_id = s.id AND i.kind = 'CNPJ' AND i.valid_to IS NULL
WHERE EXISTS (SELECT 1 FROM official_station_prices p WHERE p.station_id = s.id AND p.fuel_product = 'LPG_P13');
```

Before a large run: verify the backup, look at the free disk and memory, and watch the queue (`anp-history-import`). To stop, set the waiting jobs of that kind to run later or stop the worker; a week that was interrupted continues from its stored rows. A week is tried eight times in about seven hours. Run the plan again to queue the weeks that ended dead, up to three times on the same day; a plan of another day visits every week, and a finished one writes only the names and cities of sellers that still lack them or that an older survey described. While a plan waits its turn, the `jobs_stuck` warning is expected ([monitoring](../operations/monitoring.md)). Measured cost: [capacity](../operations/capacity.md#price-history).
