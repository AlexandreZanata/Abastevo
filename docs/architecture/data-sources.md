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
only the station file, under its current or earlier shape; it never fetches the
summary (municipal aggregates, no station rows). There is no fixed permanent
URL: the listing page is the index.

## Discovery strategy (for SyncJob)

B-BR-ANP-DATE-01. Read the date range as displayed within a single week
heading. Adjacent inline formatting may split a day into individual digits.
Preserve block boundaries, both file roles and the seven-day limit.
BUC-ANP-DATE-01. When the first and second digits of a day appear in separate
bold spans, include the week once, with the correct start date. Dropping a
link or separating the fragments into different paragraphs must not create
a complete week. Do not join fragments in a hidden container or a link.
When a workbook filename identifies a valid survey week, it must match
the heading even if a later heading has unrecognized markup. Retain
the existing link-text fallback for irregular historical filenames within
the same section. A date range split by a link still ends the preceding
section even when the new heading cannot be joined.

B-BR-ANP-REDISCOVERY-01 / BUC-ANP-REDISCOVERY-01. After a driver selects
an older week, refreshing it or downloading station detail later must still
find both workbooks. If the names contain no usable dates, use only a
complete catalog section with approved URLs and distinct roles. Keep the
same URL-based discovery ID across requests. Do not assign a shared URL
to different weeks or roles, combine separate sections or replace a dated
workbook. A recognized but invalid date range must not become an
undated link through its label. Preserve dated links outside the visible catalog. Reuse the
listing response and keep the import checks on the requested period.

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

Rows 0–5 are metadata. **Row 6** (0-indexed) is the column header. Data starts at row 7.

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

Rows 0–6 are metadata. **Row 7** is the column header. Data starts at row 8.

### Columns

| Column | Type | Example |
|--------|------|---------|
| CNPJ | string (13 digits, leading zeros lost in Excel) | `61602199002409` |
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

**B-BR-ANP-LOCAL-01.** Parse each workbook before starting its write
transaction. Only a nonempty summary with a single survey period can
publish its week. A nonempty station file needs an existing week. Commit
the batches, the week or station availability marker, any municipality
alias changes and the successful audit event together. Preserve the first
price for every existing business key under [ADR-002](../decisions/002-price-import-immutability.md).
The independent IBGE catalog seed commits its index in the same transaction
as the catalog. A failed attempt may leave discovery, download and failure
events. It must never record success or mask a write error if the audit
itself runs out of space.

**BUC-ANP-LOCAL-01.** A phone runs out of storage during the second batch.
After reopening, readers still see the previous complete import. Retrying
after freeing space adds the missing prices once. A concurrent retry cannot
overwrite a previously imported row or expose a partial week.

## Alternative: CSV historical series

For full historical backfill, ANP also publishes CSV at:
https://www.gov.br/anp/pt-br/centrais-de-conteudo/dados-abertos/serie-historica-de-precos-de-combustiveis

Better for bulk import (streaming), but different schema — evaluate separately.
