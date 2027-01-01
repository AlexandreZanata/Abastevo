# The next months and the change of year

What can happen between October 2026 and the first editions of 2027, how the
current importer answers, how to reproduce it offline and which evidence would
justify accepting the new edition. The auditor informs that decision. It
cannot promote data or change the schedule.

Commands run from `tools/market-audit`, with `reader` and `work` as in the
[README](README.md#commands). `one NAME` runs one case of the matrix. It exits 1
for a known defect.

```sh
one() { python3 audit.py matrix --reader "$reader" --output "$work/reports/$1" --case "$1"; }
```

## Before every new edition

1. Keep the serving edition and its cache. They are the only proof of what a
   past month said.
2. Prepare the candidate as documented. Do not reuse the cache of the serving
   edition as the only copy.
3. Run `verify --deep` on the candidate. Accept exit 0, or the verdict `review`
   after each item has a written explanation. The verdict `incomplete` is never
   enough. It means that evidence is missing.
4. Run `compare` with the serving edition as `--before`. Expect twelve common
   months with equal files. Each revision needs the old and the new digest.
5. Run `replay --runs 2` with the reader that will be released.

## The catalogs do not agree

| Situation | Current answer | Reproduction |
|---|---|---|
| Senatran lists a month that RENAVAM does not have, or the reverse | refused, `different-months` | `one catalog-plated-ahead`, `one catalog-renavam-ahead` |
| The newest month has only some of its files | refused, `missing-link` | `one month-partly-published` |
| A past month left the catalog | refused, `missing-link` | `one past-month-unlisted` |
| The catalogs go back | refused, `regression` | `one month-going-back` |
| No new month for three months | refused, `stale` | `one catalog-old` |
| A catalog entry without an address | refused, `contract-changed` | `one malformed-listing-traceback` |

Evidence to accept: both catalogs name the same closed month, each file has an
official address with that month in its name, and `verify` passes. Waiting is
the right answer to a partial publication. Never pair the plated fleet of one
month with the RENAVAM file of another.

## A file is replaced under the same address

The updater keeps both contents by digest, records the new one and marks the
source as changed. `one same-address-new-bytes` shows it. Then compare:

```sh
python3 -m unittest discover -s tests -k test_a_past_month_revised_in_place
python3 audit.py compare --before "$work/previous" --after "$work/candidate" \
  --sources "$work/cache" --output "$work/reports/compare"
```

| Result | Meaning | Evidence to accept |
|---|---|---|
| `hash-only` | Other bytes, same counts. A label written in another way gives this result too, beside `spelling-only` | The two digests and the `compare` report. |
| `spelling-only` | An official label, or the published name, changed and the code did not | The IBGE code and equal counts in the other months. |
| `count-revision` | Another count for the same month | Both files kept, `verify` passes on the later edition, and a note about the revision for whoever reads the variation. |
| `coverage-lost`, `month-lost` | A place or month disappeared | None. Ask the publisher or wait. |

A server can also answer `not modified` for a file that it replaced
(`one replacement-hidden`). Only a request without the validator finds it
(`one replacement-refreshed`), so repeat the preparation with `--refresh` before
a release.

## The layout breaks

The reader refuses an unknown header, title, delimiter, encoding, member or
count. The complete list is `matrix --group fleet --group renavam`. A new
layout needs a small synthetic case here first, with the decision written
before the change in the reader.

| Situation | Current answer | Reproduction |
|---|---|---|
| A grand total without a label ends the fuel table. Official, August 2026 | accepted when it is the sum of the rows above | `one control-grand-total` |
| The last row of the fuel table has only another number, or rows follow it | refused, `mismatch`, `invalid_schema` | `one control-grand-total-wrong`, `one control-grand-total-inside` |
| Title with two months, or of a partial table | refused, `unexpected_title` | `one title-two-periods`, `one title-other-scope` |
| No percentage table | accepted, the audit stays incomplete | `one percentages-absent` |
| HTML with status 200 | stored, then refused by the reader | `one html-with-status-200`, `one archive-html` |
| The connection closes in the middle of a file | asked for again. `unreachable` after three attempts | `one short-body-without-retry`, `one length-differs` |

Evidence to accept a new layout: the official file and its digest, a synthetic
case that fails before the change and passes after it, the same output digests
for the editions already prepared, and `verify` on the new one.

## A month is missing

| Situation | Current answer | Reproduction |
|---|---|---|
| A past month has no files | the scheduled path refuses, the reader leaves it empty | `one past-month-unlisted`, `one month-missing` |
| Only one of the two files | refused | `one month-half-missing` |
| A municipality left both files of the month before, or of one year before | refused, `missing_place` | `one coverage-previous-month`, `one coverage-year-ago` |
| A municipality left both files of another month | accepted, the month stays empty. `verify` asks for a review | `one coverage-other-month` |
| Every count of a month repeats an earlier month of the window | refused, `repeated_month` | `one month-repeated`, `one month-repeated-past`, `one month-repeated-older` |
| A municipality with more than ten vehicles has only zeros in one month | refused, `sudden_zero` | `one place-becomes-zero` |
| A municipality with ten vehicles or fewer has only zeros in one month | accepted. `verify` asks for a review | `one place-very-small-becomes-zero` |
| RENAVAM repeats the files of the month before | accepted | `python3 -m unittest discover -s tests -k test_the_renavam_files_of_the_earlier_month_under_a_new_name` |

Evidence to accept an edition with a gap: the publisher says that the month does
not exist, the month stays empty and no variation uses it. A variation over two
sets of municipalities is never acceptable, even with a note.

## A municipal code changes

The IBGE table of the repository is the list of valid places. A municipality
outside it is refused (`one place-unknown`), and `compare` names each code that
was added or removed.

```sh
python3 -m unittest discover -s tests -k test_a_municipal_code_replaced_by_another
```

Evidence to accept: the IBGE publication with the new code and its date, the same
code in both Senatran files, a decision about the past months, and the UF total
unchanged by the substitution. A new municipality starts without a past. Its
first months must be empty, not zero, and the older municipality keeps its own
history. The table has no creation dates, so the reader refuses the edition with
`missing_place` while the month before, or the same month one year before, does
not have the new municipality. Counts are never moved by similarity of names.

## The change of year

| Situation | Current answer | Reproduction |
|---|---|---|
| January 2027 edition, with months of two calendar years | accepted | `one new-year` |
| January is the only month on the 2027 page | accepted | `one year-page-first-month` |
| December is complete and the 2027 page does not exist | accepted | `one year-page-absent` |
| December is complete and the 2027 page exists without a month | accepted. A page with files and no known month is refused, `contract-changed` | `one year-page-empty` |
| The tab or the address keeps the year before | tab ignored, address to review | `one tab-other-month`, `one new-year-old-address` |

The annual base of January 2027 is January 2026. No type changes its definition
inside that window. An annual comparison by type whose base is July 2025 or
earlier crosses the official reclassification of August 2025 and needs a note.
This affects the editions up to July 2026 only. The reclassification also moved
counts inside municipalities. In Guarujá, `Caminhão` went from 2,303 to 1,598 and
`Caminhão-trator` from 1,892 to 2,627, and both kept the new level. `verify`
reports such a place as `types-exchanged`.

## The two national bases drift apart

From July to September 2026 the vehicles that RENAVAM assigns to a municipality
and the plated fleet differed by 33 to 191 in the whole country. In October they
differ by 162,371. The plated fleet grew by 489,149 and the assigned vehicles by
326,700, while the RENAVAM total, with the rows that have no municipality, fell
by 4,857. Read by manufacture year, the original rows show two separate changes:

| Movement of the RENAVAM file | Jul to Aug | Aug to Sep | Sep to Oct |
|---|---|---|---|
| Vehicles made in 2026 | +499,489 | +491,413 | +321,906 |
| Vehicles without a place | +29,389 | +7,256 | −331,557 |
| Belo Horizonte, made in 2026 | +57,331 | +51,087 | +10,640 |

About 170,000 new vehicles are fewer than the usual pace, close to the distance
between the bases, and Belo Horizonte alone has some 40,000 of them. Apart from
that, 331,595 vehicles without a place and without a year left the file. An
extraction made before the end of the month would explain the first change. This
is a hypothesis. The files are coherent with their own controls, so nothing here
is a proven error.

```sh
python3 -m unittest discover -s tests -k test_two_bases_that_stop_agreeing
```

Evidence to accept: a statement from the publisher about the extraction date of
the RENAVAM file, or a later file of the same month, or the November edition
returning to the earlier distance. Until then a text must not present a change of
a model or brand between September and October 2026 as movement of the fleet.
