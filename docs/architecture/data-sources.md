# Data Sources — ANP Fuel Price Survey

## Official page

https://www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/levantamento-de-precos-de-combustiveis-ultimas-semanas-pesquisadas

Updated weekly. Each week publishes **two** XLSX files.

The location and the observed file names are pinned in the shared contract
[`contracts/testdata/anp-source/source-v1.json`](../../contracts/testdata/anp-source/source-v1.json):
the Android data tests, the backend worker tests and the daily
[ANP source canary](../operations/anp-source-drift.md) all read it. ANP briefly
moved the survey from `.../precos-e-defesa-da-concorrencia/precos/` to
`.../arquivos-precos/` on 2026-12-05..06 without a redirect, then reverted it
back to `.../precos/` by 2026-12-07 (`.../arquivos-precos/` now answers 404).

Every data source of the project, with its address and the greatest age of its data,
is in [`sources-v1.json`](../../contracts/testdata/anp-source/sources-v1.json), which
the [daily check](../operations/source-health.md) reads.

## Download URL pattern

Base path: `https://www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/arquivos-lpc/{YEAR}/`

| PriceTableType | Current file name (since 2026-10-11) | Earlier shape |
|----------------|--------------------------------------|---------------|
| `WEEKLY_SUMMARY` | `resumo_semanal_lpc_2026_11_29-2026_12_05.xlsx` | `resumo_semanal_lpc_2026-06-07_2026-06-13.xlsx` |
| `STATION_DETAIL` | `revendas_lpc_2026_11_29-2026_12_05.xlsx` | `revendas_lpc_2026-06-07_2026-06-13.xlsx` |

ANP is not consistent: some weeks mix separators
(`resumo_semanal_lpc_2026_11_15_2026-11-21.xlsx`), drop a zero
(`2026-08-30-2026-09-5`) or add a `-1` duplicate suffix. The app parser accepts
any `-`, `_` or `.` separator and unpadded days. The backend worker imports
only the station file that the listing page links under each week, whatever its
name, and tries the two shapes above when the page does not help
([rules](../backend/anp-ingestion.md#weekly-survey-finding-the-week)); it never
queues a summary as a station file. The [national retail display](../backend/anp-ingestion.md#weekly-national-retail-display)
reads a separate Brazil table from the same listing. There is no fixed
permanent URL: the listing page is the index.

## Discovery strategy (for SyncJob)

B-BR-ANP-DATE-01. Read the date range as displayed within a single week
heading. Adjacent inline formatting may split a day into individual digits.
Preserve block boundaries, the role of each file and the seven-day limit.
BUC-ANP-DATE-01. When the first and second digits of a day appear in separate
bold spans, include the week once, with the correct start date. Dropping a
link or separating the fragments into different paragraphs must not create
a complete week. Do not join fragments in a hidden container or a link.
The heading says the week of a file, whatever the name of the file
([B-BR-APP-SURVEY-06](../product/official-prices.md#reading-the-files-of-anp)).
A section may carry a link whose name says other dates. It fills a file that
the section does not link otherwise, and only when the two weeks share a day,
because some sections of the official page also link files of past weeks.
ANP surveys from Sunday to Saturday. Seven days that start on another weekday
are a typing mistake, in a heading or in the name of a file: they mean the week
of their middle day, the same rule as on the server. In November 2025 ANP typed
17/11/2025 a 23/11/2025 and 24/11/2025 a 30/11/2025 above the files of the
weeks that started on 16 and 23 November. The rows of the workbook still decide
whether the file is of that week. A shorter period stays as it is.
Retain the link-text fallback for irregular historical filenames within the
same section. A date range split by a link still ends the preceding section
even when the new heading cannot be joined.

B-BR-ANP-REDISCOVERY-01 / BUC-ANP-REDISCOVERY-01. After a driver selects
an older week, refreshing it or downloading station detail later must still
find its files. The search for the files reads the same sections as the week
list, so a name without usable dates changes nothing: the heading says the
week, the link says which file it is, and the rows of the workbook decide
whether it is of that week. A heading that appears more than once is one week,
as on the server: its files are the first ones linked for each type. A dated
file that has no heading above it keeps the week of its name. Reuse the
listing response for both requests.

1. Fetch the ANP listing page HTML.
2. Extract all `href` links matching `arquivos-lpc/{year}/(resumo_semanal|revendas)_lpc_*.xlsx`
   and group them under the `dd/mm/yyyy a dd/mm/yyyy` week headers.
3. Compare with locally stored `SurveyWeek` records.
4. Download only missing or updated files.
5. Parse and import in background (WorkManager, unmetered + charging optional).

### Catalog verification

B-BR-ANP-EVIDENCE-01. A saved listing can establish the visible and
discoverable week counts. It cannot establish a live HTTP status, a request
header or the time the listing was fetched. Record the network result
separately and match the exact input bytes before comparing those results.

BUC-ANP-EVIDENCE-01. Run the catalog test with a saved HTML file. Its
Markdown report must identify the local input, show all three count checks
and leave the HTTP result unmeasured even when every count passes. Preserve
the existing discovery thresholds and keep the live device probes separate.

## File 1: Weekly Summary (`resumo_semanal_lpc`)

**Size:** ~250–350 KB per week  
**Sheets:** `BRASIL`, `REGIOES`, `ESTADOS`, `MUNICIPIOS`, `CAPITAIS`

### Header rows

Titles come first and the header follows, in row 10 of the files seen so far. Readers find it by the
[names of its columns](#shared-names), never by its row. `CAPITAIS` has the same names as `MUNICIPIOS`, so the
app finds the sheet by its name too.

### MUNICIPIOS sheet columns

| Column | Type | Example |
|--------|------|---------|
| DATA INICIAL | Excel serial date | `46180` → 2026-06-07 |
| DATA FINAL | Excel serial date | `46186` → 2026-06-13 |
| ESTADO | string (uppercase, no accents) | `SAO PAULO` |
| MUNICÍPIO | string (uppercase) | `ADAMANTINA` |
| PRODUTO | string (Portuguese) | `ETANOL HIDRATADO` |
| NÚMERO DE POSTOS PESQUISADOS | int | `8` |
| UNIDADE DE MEDIDA | string | `R$/l` |
| PREÇO MÉDIO REVENDA | decimal | `3.42` |
| DESVIO PADRÃO REVENDA | decimal | `0.19` |
| PREÇO MÍNIMO REVENDA | decimal | `3.28` |
| PREÇO MÁXIMO REVENDA | decimal | `3.80` |
| COEF DE VARIAÇÃO REVENDA | decimal | `0.056` |

### Sample stats (week 2026-06-07 → 2026-06-13)

- ~2,344 municipality rows
- ~380 unique municipalities
- 27 states
- 7 fuel products

## File 2: Station Detail (`revendas_lpc`)

**Size:** ~1.5–2.5 MB per week  
**Sheet:** `POSTOS REVENDEDORES`

### Header rows

The same as in the summary. Every sheet with the header of the station file is read, whatever its name.

### Columns

| Column | Type | Example |
|--------|------|---------|
| CNPJ | 14 digits or letters, the last two digits; Excel loses the zeros at the start | `61602199002409` |
| RAZÃO | string | `COMPANHIA ULTRAGAZ S A` |
| FANTASIA | string | `ULTRAGAZ` |
| ENDEREÇO | string | `RUA AMARO CASTRO LIMA` |
| NÚMERO | string | `1852` |
| COMPLEMENTO | string | |
| BAIRRO | string | `VILA NOVA CAMPO GRANDE` |
| CEP | string | `79106361` |
| MUNICÍPIO | string | `CAMPO GRANDE` |
| ESTADO | string (full name) | `MATO GROSSO DO SUL` |
| BANDEIRA | string (brand) | `ULTRAGAZ` |
| PRODUTO | string | `GLP` |
| UNIDADE DE MEDIDA | string | `R$ / 13 kg` |
| PREÇO DE REVENDA | decimal | `125.00` |
| DATA DA COLETA | Excel serial date | `46181` |

### Sample stats (same week)

- ~19,676 price rows
- ~7,386 unique stations (CNPJ)
- 7 product labels (slightly different naming vs summary file)

### Android storage acceptance

- Rule: a file-backed Room import of the full weekly summary and station samples must remain below 15 MiB after checkpoint and close. Existing imported rows must survive upgrades.
- Use case: open a schema 37 database on the upgraded app, preserve its survey and price rows, and query stations by survey, state, municipality, and product with price ordering. The discovery index covers this lookup and its location prefix. It also supports cleanup by survey.

## Shared names

The exact names of the columns, fuels and units of both survey files, the plausible
prices, the reasons that hold a file and the form of the station registry are tables
that every reader can use,
beside the address in `contracts/testdata/anp-source/`:

| File | Holds |
|------|-------|
| [`layout-survey-v1.json`](../../contracts/testdata/anp-source/layout-survey-v1.json) | Known names of each column, per file kind, and which ones are needed |
| [`vocabulary-v1.json`](../../contracts/testdata/anp-source/vocabulary-v1.json) | Spellings of the fuels and units, per file kind, and the range of a possible price |
| [`reasons-v1.json`](../../contracts/testdata/anp-source/reasons-v1.json) | Codes and sentences of the reasons that hold a file |
| [`layout-registry-v1.json`](../../contracts/testdata/anp-source/layout-registry-v1.json) | The station registry: known names of its columns, separators and encodings |
| [`city-names-v1.json`](../../contracts/testdata/anp-source/city-names-v1.json) | Old names and second spellings of cities, each with its IBGE code |
| [`cases/`](../../contracts/testdata/anp-source/cases/cases-v1.json) | Synthetic files of one week, each in another form, with the expected rows or reason. [`app-cases-v1.json`](../../contracts/testdata/anp-source/cases/app-cases-v1.json) adds the summary and the limits of the apps. The [`registry-` files](../../contracts/testdata/anp-source/cases/registry-cases-v1.json) are the same for the station registry |

A program that carries a copy compares it byte by byte in a test
(`backend/internal/platform/anpsource`, `data/src/main/resources/anp-source`
and `iosApp/Sources/AnpFuelCore/Resources` do). The files in `cases/` come from
`scripts/make-anp-source-cases.py`; change the script, never a file.

## Product name mapping

Summary and station files use different labels. Normalize at import:

| FuelProduct | Summary label | Station label |
|-------------|---------------|---------------|
| `ETHANOL` | ETANOL HIDRATADO | ETANOL |
| `GASOLINE_REGULAR` | GASOLINA COMUM | GASOLINA COMUM |
| `GASOLINE_PREMIUM` | GASOLINA ADITIVADA | GASOLINA ADITIVADA |
| `DIESEL_S500` | OLEO DIESEL | DIESEL S500 |
| `DIESEL_S10` | OLEO DIESEL S10 | DIESEL S10 |
| `CNG` | GNV | GNV |
| `LPG_P13` | GLP | GLP |

## Historical data scale

| Scope | Per week | 1 year (~52 weeks) | 5 years |
|-------|----------|---------------------|---------|
| Summary (municipal) | ~2.3K rows | ~120K rows | ~600K rows |
| Station detail | ~20K rows | ~1M rows | ~5M rows |

For millions of rows on-device:
- Store summary data by default (lightweight, covers city search).
- Make station detail opt-in or rolling window (e.g. last 12 weeks).
- Use Room with proper indexes: `(survey_week_id, state, municipality, fuel_product)`.
- Room FTS4 with the external municipality catalog for autocomplete.
- Insert at most 1,000 rows per DAO call inside one transaction per workbook.
- Keep write-ahead logging enabled so readers can continue to see committed prices.

## Android import recovery

**B-BR-ANP-LOCAL-01.** Read and judge each workbook before starting its
write transaction. Only a file that passes the
[rules of its rows](../product/official-prices.md#reading-the-files-of-anp)
can publish its week, and either of the two files may be the first one of the
week. Stop at the next row or batch when the import is cancelled. Commit the
week, the batches, the summary or station availability marker, any municipality
alias changes and the successful audit event together. A corrected file of the
week updates the prices that exist and adds the ones that are missing, under
[ADR-040](../decisions/040-corrected-price-file-replaces-the-week.md).
The independent IBGE catalog seed commits its index in the same transaction
as the catalog. A failed attempt may leave discovery, download and failure
events. It must never record success or mask a write error if the audit
itself runs out of space.

**BUC-ANP-LOCAL-01.** A phone runs out of storage during the second batch.
After reopening, readers still see the previous complete import. Retrying
after freeing space adds the missing prices once. A concurrent retry cannot
repeat a row or expose a partial week.

## Alternative: CSV historical series

For full historical backfill, ANP also publishes CSV at:
https://www.gov.br/anp/pt-br/centrais-de-conteudo/dados-abertos/serie-historica-de-precos-de-combustiveis

Better for bulk import (streaming), but different schema — evaluate separately.
