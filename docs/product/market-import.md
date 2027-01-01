# Mercado fleet ingestion

## B-BR-MARKET-INGEST — monthly stock

Use the Senatran municipal workbook's integer TOTAL for each municipality.
Check every vehicle type against the parallel state workbook and the Brazil
row for the same month. Never add national, regional, state or percentage
rows to detail rows. Preserve registrations with an officially unspecified
municipality in the state and country alone. Refuse an inconsistent sum,
changed schema, duplicate key, negative count, wrong reference month or
unresolved place before replacing the previous result.

Use the repository's seven-character IBGE code, matching only an unambiguous
state plus normalized name or an explicit versioned alias. Municipalities
without ANP observations stay eligible. Never estimate a missing month.

* **B-BR-MARKET-INGEST-01 · Comparable months.** The month before and the same
  month one year before must have a count for exactly the municipalities of
  the current month, or no files at all. Otherwise the UF and Brazil would
  show a movement that did not happen, so the edition is refused with
  `missing_place` and the month without the municipality. Only a municipality
  that IBGE created after the compared month could be an exception. The
  [IBGE table](../../backend/internal/platform/municipalities/ibge-municipalities.json)
  has no creation dates, so that edition is refused too. Accepting it needs
  the IBGE date in the table first, then a change of this rule.
* **B-BR-MARKET-INGEST-02 · The whole title.** The title of a workbook names
  the subject, the table and one month, and nothing more. Case, accents,
  spaces and dashes do not count. A wrong subject or last month is
  `invalid_schema`. Any other word between them, such as a second month or
  “parcial”, is `unexpected_title`, because the counts may be of another
  period or of a part of the country.
* **B-BR-MARKET-INGEST-03 · A month is not a copy.** When every municipality
  has the same total as in an earlier month of the window, the file is an old
  one with a new title. The edition is refused with `repeated_month`. Some
  equal totals are usual: 63 to 102 municipalities from each official month to
  the next, from July 2025 to October 2026.
* **B-BR-MARKET-INGEST-04 · A sudden zero.** A municipality with more than ten
  vehicles does not go to zero in one month. It is a failure of coverage until
  a person says otherwise, so the edition is refused with `sudden_zero`.
  Neither the reader nor the updater has a place to record such an answer: a
  real case needs a reviewed change of this rule. Two zeros are accepted: in a
  municipality that already had none, and after ten vehicles or fewer, where
  the next official zero can be real. The [auditor](../../tools/market-audit/README.md)
  still asks for a review of the second. In those 16 months no municipality
  had zero, and the smallest count was 6. A zero in the first month of the
  window has nothing before it, and only the auditor points at the growth that
  follows.

## BUC-MARKET-IMPORT — prepare a local review

Discover municipal and state workbooks in the annual catalog. Download only
missing inputs or explicitly refreshed editions. Keep dated raw receipts and
checksums out of the public site. A failed or concurrent preparation leaves
the previous successful result intact. Identical input produces identical
output including on a machine without network access.

## Source profile `fleet-v1`

The [Senatran index](https://www.gov.br/transportes/pt-br/assuntos/transito/conteudo-Senatran/estatisticas-frota-de-veiculos-senatran)
links annual catalogs. On 2026-12-30 [2025](https://www.gov.br/transportes/pt-br/assuntos/transito/conteudo-Senatran/frota-de-veiculos-2025)
listed January through December and [2026](https://www.gov.br/transportes/pt-br/assuntos/transito/conteudo-Senatran/frota-de-veiculos-2026)
listed January through October. The initial review covers the 13 monthly pairs
from October 2025 through October 2026. Check the
[source register](../architecture/sources/register.md#src-senatran) before distribution.

* **Frota por Município e Tipo**, item 02. One row per UF and municipality
  with a non-negative integer TOTAL and 21 counts of registered vehicles with
  plates. The worksheet includes a national sum before two identical column
  headers. Treat that sum as a control. Keep "Outros" as an official vehicle
  type. São Paulo's "MUNICIPIO NAO INFORMADO" represents four registrations
  in each inspected month. They belong to SP and Brazil, outside all city rows.
* **Frota por UF e Tipo de Veículo**, item 01. State names, a Brazil row and
  regional subtotals share the first table. Ignore regional totals and stop
  before the separate percentage table. Match the 21 types by header,
  allowing the municipal abbreviations CHASSI PLATAF and TRATOR ESTEI and
  differences in accents and hyphens. The municipal rows including the SP
  residual reproduce every UF and Brazil count in all 13 months.
* Both tables identify the scope and reference month in their title. The
  March 2026 municipal tab is named MARÇO_2025 despite the 2026 title,
  catalog and matched state totals. August 2026 uses spaces around the slash
  in the UF title. Use the titles, with a full month for municipalities and
  its first three letters for UFs. The reader accepts the observed
  single-worksheet XLSX layout, matches labels irrespective of column order,
  and reads only stored values. It rejects a new layout pending inspection.
* [RENAVAM rankings](market-models.md) use an independent aggregate and
  denominator. The municipal, UF and Brazil type sums must reconcile with
  one another. No vehicle-level inference or join is possible between the
  independently published distributions.

### Names and historical changes

Resolve within UF against
[`ibge-municipalities.json`](../../backend/internal/platform/municipalities/ibge-municipalities.json)
after folding case, accents, apostrophes, hyphens and spaces. The municipal
workbooks omit IBGE codes. The 34 explicit aliases in
[`fleet.py`](../../tools/market-prep/fleet.py) cover spelling variants,
truncations and historical names in this series. Examples include
`BARAO D0 MONTE ALTO` in MG (a zero in the original), `VILA BELA DA SANTISSIMA TRINDA`
in MT and two [IBGE name updates](https://agenciadenoticias.ibge.gov.br/agencia-noticias/2012-agencia-de-noticias/noticias/23718-ibge-atualiza-nomes-de-seis-municipios-em-bases-geografica-e-estatistica),
Parati → Paraty in RJ and Santarém → Joca Claudino in PB. Santarém in PA
keeps its own code. See also [Boa Saúde / Januário Cicco](https://www.ibge.gov.br/biblioteca/visualizacao/livros/liv13610.pdf#page=43)
in RN and [São Domingos de Pombal](https://www.ibge.gov.br/biblioteca/visualizacao/dtb/paraiba/saodomingosdepombal.pdf)
in PB. Review any new exception against the official geography before adding
an alias. Bump the profile when mappings or interpretation change so cached
history is recomputed. The IBGE file digest is part of the profile key.

## Local operation

Run from the repository root on Linux with Python 3.11+ (standard library).
Keep the work folder private, outside Git and outside the served site. For a
first load, inspect the available months in both catalogs and select the
latest common one.

```bash
work=/tmp/abastevo-mercado
python3 tools/market-prep/fleet.py discover --year 2026 --cache "$work/cache/fleet"
python3 tools/market-prep/models.py --discover --cache "$work/cache"
python3 tools/market-prep/fleet.py prepare --month 2026-10 --months 13 \
  --cache "$work/cache/fleet" --output "$work/fleet.json"
```

For local files, save the original annual HTML as `2025.html` and `2026.html`
and the linked XLSX bytes as `YYYY-MM-city.xlsx` and `YYYY-MM-state.xlsx`
for each requested period under `$work/sample`. Never open or resave them in
a spreadsheet editor. Validate the inputs and then check reproducibility
without any network access.

```bash
python3 tools/market-prep/fleet.py prepare --month 2026-10 --local "$work/sample" \
  --cache "$work/cache/fleet" --output "$work/fleet.json"
python3 tools/market-prep/fleet.py prepare --month 2026-10 --offline \
  --cache "$work/cache/fleet" --output "$work/fleet-replay.json"
cmp "$work/fleet.json" "$work/fleet-replay.json"
python3 -m unittest discover -s tools/market-prep -p test_fleet.py
```

For monthly updates rerun discovery, set `--month` to the newly verified
common edition and reuse the same cache. To check a same-URL correction,
explicitly fetch the potentially changed period. Example for the current
edition and its annual comparison base:

```bash
python3 tools/market-prep/fleet.py prepare --month 2026-10 --refresh 2025-10 2026-10 \
  --cache "$work/cache/fleet" --output "$work/fleet.json"
```

For an optional scheduled check, run the two discovery commands from a local
monthly scheduler with the reference year and a durable private cache. Save
standard output and errors for review. Do not schedule release preparation or
deployment. An unpublished current month, a missing member of a published
pair or removal of a previously verified month aborts preparation. A historical
month entirely absent from the catalog and previously unseen yields a gap.
A municipality first appearing during the series has nulls before its first
observation, and the edition waits while one of the compared months is among
them (B-BR-MARKET-INGEST-01). Preserve the last reviewed release on failure
and investigate the reported month, file or geography. Verify changed source
hashes before preparing [the local edition](market.md).

The cache holds content-addressed raw workbooks, validated monthly summaries
and `receipts.json` with source URLs, SHA-256, acquisition timestamps, parsing
profile and IBGE digest. An explicit refresh replaces the month's reference
after validation, leaving previous bytes intact. Network requests allow
three attempts with a 30-second socket timeout each. Workbook inputs are
limited to 4 MiB compressed, 16 MiB uncompressed and 128 members. Only
worksheet XML and shared strings are read in memory. No extraction, external
connections or workbook code execution occurs. A nonblocking file lock
covers a cache preparation. Always use one cache per output. Only the final
validated `fleet.json` is replaced atomically. No timestamp or absolute path
enters it.

## Checking a built site against the original files

After preparing the edition and building the landing, run this from the
repository root with the same cache. The audit rereads the TOTAL columns
from all digest-checked workbooks without using cached history or deriving
the fleet from type counts. It compares each published month, headline and
table of quantities (including the two rankings) with the pinned edition
and writes a local CSV comparing current official and HTML totals per route.
An incomplete index, mismatched quantity or missing source fails the audit.

```bash
python3 tools/market-prep/audit.py --cache "$work/cache/fleet" \
  --dist landing/dist --report "$work/audit.csv"
```
