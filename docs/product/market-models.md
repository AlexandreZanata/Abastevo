# Abastevo Mercado · RENAVAM brand and model rankings

## B-BR-MARKET-MODELS · source, counts and coverage

Use only the Ministry of Transport's [RENAVAM aggregate dataset](https://dados.transportes.gov.br/dataset/registro-nacional-de-veiculos-automotores-renavam)
linked by [Senatran](https://www.gov.br/transportes/pt-br/assuntos/transito/conteudo-Senatran/frota-de-veiculos-2026)
under item 07, **Quantidade de Veículos por UF Município Marca e Modelo**. The
[CKAN response](https://dados.transportes.gov.br/api/3/action/package_show?id=registro-nacional-de-veiculos-automotores-renavam)
inspected on 2026-12-30 (SHA-256
`ac94c65e1dcc192b1a6f73eb489a55567df200d39265e489aefae714facdb04c`)
labels the package `other-pd`, “Outra (Domínio Público)”. Preserve attribution to
Senatran / Ministério dos Transportes and the exact month, distinguish
Abastevo's calculations and use only derived aggregates in local review.
The [source register](../architecture/sources/register.md) governs publication.

The catalog's resource label is truncated and its description mentions vehicle
type. Neither defines the schema. Check the resource URL, package, item ID,
month, ZIP member and columns together. The October 2026 archive
`453f37c0-f01a-4193-b7ac-7b0c38901be7` (137,319,030 bytes, SHA-256
`07ff65465feac1925e41a478d29b5e54644095ab0fc2949152d86a6dc4563f82`)
contains a single 1,222,845,354-byte UTF-8 text file delimited by semicolons.
Its columns are UF (full name), Município, Marca Modelo (one combined label),
Ano Fabricação Veículo CRV (manufacture year) and Qtd. Veículos (integer vehicle
count written as a decimal). The year is neither the observation month nor
a model name. Sum quantities across distinct years within the same place and
description. Reject duplicate keys, non-integers, incomplete archives and
unexpected geographic differences. Never join these rows to fuel or type rows.

Keep the full combined description for each model including version and
import prefixes. Make no vehicle-family assumptions. Group only explicitly
reviewed brand spellings. An unrecognized brand can have an identified
combined description. Report unknown counts separately for each distribution.
Sum all local labels at the UF and country levels **before** ranking. Rank by
count descending, then by normalized name. Each share uses the complete
RENAVAM total assigned to that geography that month. Unidentified descriptions
remain in that denominator. Reconcile to an independent RENAVAM distribution.

## October 2026 · two official universes

The vehicle-type workbook explicitly measures the fleet **with plates**.
The RENAVAM aggregate describes an inventory by UF, city, brand/model and
manufacture year. It does not specify the plate filter. Do not assume that
the two inventories cover exactly the same vehicles or infer the cause of
individual differences. Keep both denominators visible and track their
difference. The type workbook supplies the page's headline and history only.

In October the model file contains 22,908,700 rows summing to 136,419,999.
Three paired UF/city labels have no place: `Sem Informação` (2,755,380),
`Não Identificado` (1) and `Não se Aplica` (1). Keep all three in the source
receipt. The assigned geography total is 133,664,617, compared with 133,826,988
in the type workbook. For Sorriso the corresponding counts are 113,387 and
113,481. Neither series fills gaps in the other. Totals differ from the
plated fleet in 4,314 cities and all 27 UFs.

Check every geographic key against an independently aggregated count from
[Senatran item 03, UF Município e Combustível](https://www.gov.br/transportes/pt-br/assuntos/transito/conteudo-Senatran/frota-de-veiculos-2026-2/d_frota_por_uf_municipio_combustivel_outubro_2026.xlsx/@@download/file)
(SHA-256 `5ffce17454ad2f18cc7056cb61e1dbab3020c2f32b2565af5eccd3af2cfa49d1`).
Its 59,808 rows produce the very same 5,571 municipal totals and three
residuals. A difference on even one key blocks preparation. Discard the fuel
dimension after checking it for duplicates. The tool never estimates a
model's fuel or a fuel's model mix.

* **B-BR-MARKET-MODELS-01 · Grand total of the fuel table.** The last row may
  carry only a count, without UF, municipality or fuel, when that count is
  the sum of every row above it. It is checked and never added. Any other
  value, a row after it or a label in it refuses the file. The official
  August 2026 table ends this way.

## Rules version `renavam-brands-v1`

The code table lives in [models.py](../../tools/market-prep/models.py). Read
an exact code before `/` (including `HARLEY DAVIDSON/`) or following a
recognized import marker (`I/TOYOTA PRIUS 1.8`, `IMP/VW GOLF GL`). Require
a listed code. A bare complete brand label such as `HONDA` has no model.
No prefix match on an arbitrary first word. Preserve every combined label
after Unicode NFC, uppercasing and trimming outer whitespace. The raw ZIP,
retained by its digest, is the audit copy for spellings.

| Evidence from the October release | Decision |
| --- | --- |
| `VW/GOL 1.0`, `VW/GOL 1.0 GIV`, `IMP/VW GOLF GL`, `VOLKSWAGEN` | One Volkswagen brand. Keep distinct model versions. |
| `CHEV/SPIN 18L AT PREMIER`, `CHEVROLET/ONIX 1.0MT LT` | Count both codes as Chevrolet. Keep GM separate because `I/GM CADILLAC 6217 SEDAN` also exists. |
| `M.BENZ/ATRON 1719 K`, `MBENZ/OH1421 NEOBUS MEGA`, `MERCEDES BENZ` | Mercedes-Benz, preserving model details when present. |
| `JTA/SUZUKI EN125 YES`, `JTA-SUZUKI/BLVM1800R BZS` | Suzuki for these reviewed prefixes only. |
| `SR/RANDON SR CA`, `REB/ARTESANAL` | Retain the full official description. Neither SR nor REB is a brand. |

* **B-BR-MARKET-MODELS-02 · A missing description.** Convert each description
  to NFC before comparing and adding, so two spellings that differ only in
  that form are one description. `Sem Informação`, `Não Identificado` and
  `Não se Aplica` mark a missing description in any case, with or without
  accents. Its vehicles are unknown and never enter a list. The manufacture
  year and the geographic residuals keep their exact official spelling, and
  another one refuses the file.

The exact brand codes deliberately cover only reviewed spellings. All
unrecognized codes stay in the unknown count.
The review month has 6,570,856 unassigned brands and 104,076 unassigned
descriptions among records with known geography. A direct check in Sorriso
sums 35,463 Honda units across the recognized codes. The exact label
`HONDA/BIZ 110I` accounts for 3,291 units across manufacture years.

## BUC-MARKET-MODELS · operator commands

Run from the repository root with Python 3.11 or newer after
[preparing the fleet](market-import.md). This is a local preparation step.

```sh
root=/tmp/abastevo-mercado
python3 tools/market-prep/models.py --cache "$root/cache" --discover
python3 tools/market-prep/models.py --cache "$root/cache" \
  --fleet "$root/fleet.json" --output "$root/models.json"
python3 -m unittest discover -s tools/market-prep -p test_models.py
```

The tool selects the fleet month. Missing model data leaves the last edition
intact. The CKAN package API is primary. If unavailable, the official HTML
catalog supplies its links and license. Older RAR files labeled ZIP by CKAN
are excluded. A change to the item ID, size or modification date triggers a
new download. Use `--refresh` to recheck the same archive and control for
silent upstream corrections. Repeat with `--offline` to use cached inputs.

For an air-gapped first import, put the unmodified CKAN JSON response (or
the official dataset HTML) in `$root/cache/models/catalog`, keep the annual
HTML from the fleet import in `$root/cache/fleet/2026.html`, then supply
the two matching official downloads explicitly.

```sh
python3 tools/market-prep/models.py --cache "$root/cache" --offline \
  --fleet "$root/fleet.json" --output "$root/models.json" \
  --file "$root/i_frota_por_uf_municipio_marca_e_modelo_ano_outubro_2026.zip" \
  --control "$root/d_frota_por_uf_municipio_combustivel_outubro_2026.xlsx"
```

The ZIP stays compressed on disk. Its text is read once in municipal blocks.
One block holds duplicate detection keys. State and national counters hold
complete model distributions, not per-year rows. The machine keeps acquisition
times in local receipts, outside the stable edition. Review all divergences
before public distribution and retain the previous manifest for rollback.
## B-BR-MARKET-08 · public vehicle profiles

A national profile identifies one exact RENAVAM description, including the
import prefix, punctuation and variant. Recompute rank over all identified
descriptions from the verified source of the same edition. Use only assigned
geographies and the model denominator. Reconcile states, municipalities,
years and published local counts. Keep unknown years separate. Display the
leading municipalities and all recorded state counts. Never estimate fleet
size by adding local top tens.

BUC-MARKET-08. From a local ranking, a reader can follow an illustrated
version to its national counts, inspect the illustration, select a state,
read the annual table and find other versions. National navigation keeps
the history, price links and all states available without JavaScript. A
missing illustration never suppresses counts. Never publish review files or
borrow art from another version. Only an exact approved key and its three
verified transparent sizes may add an illustration. The 21 decorative vehicle type icons are
mapped by category in every geography, independent of the row order.
Keep the original values and the full table when JavaScript is disabled.

### B-BR-MARKET-09 · municipal fleet explorer

Rank municipalities by registered fleet within one UF and edition, giving
equal counts equal rank. Show Brasília as the only location of the Federal
District. The locator pin represents an interior point of the municipality,
not a street address. Regenerate shared locator layers with
`python3 tools/market-prep/locators.py` when changing the IBGE meshes.

BUC-MARKET-09. From a municipality or state, find a city by name, select
its IBGE shape or use the paged list. Keep every municipal link on the
state page without scripting and preserve a return link on city pages.
