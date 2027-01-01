# Mercado historical audit

An offline checker for prepared Senatran editions. It rereads the official
controls that the importer does not use, compares two editions over their
common months and replays the Rust reader. It never downloads, promotes,
schedules or edits anything. The importer is described in
[market-rust.md](../../docs/product/market-rust.md) and
[market-health.md](../../docs/product/market-health.md).

## Acceptance rules

* **B-BR-MARKET-AUDIT-01, read only.** Editions, source files and
  geography are opened for reading. An output folder may not contain, or be
  inside, any input. The command has no online mode. A missing source stays
  missing and is reported as unverified.
* **B-BR-MARKET-AUDIT-02, identity before content.** An edition counts only
  when the archive matches the manifest digest, the embedded metadata equals
  the manifest, the calendar has 13 consecutive months and every source has
  one official address, one period and one digest.
* **B-BR-MARKET-AUDIT-03, second path.** Totals are confirmed from official
  figures that the reader ignores or does not publish: the municipal TOTAL
  column, the national cell above the municipal header, the five regional
  subtotals, the national row and shares of the percentage table, and the
  RENAVAM fuel table. The importer's parsing code is not called or copied.
  Its 34 reviewed spellings are not read either. A municipal label that is
  not an exact IBGE name must be the only possible match for its counts.
* **B-BR-MARKET-AUDIT-04, places and types.** Reconcile Brazil, 27 UFs and
  every municipality or equivalent by IBGE code, each of the 21 types and
  the 13 monthly totals. A registration without a municipality stays in its
  UF and in Brazil and is shown as a residual.
* **B-BR-MARKET-AUDIT-05, two denominators.** The plated fleet and RENAVAM
  are never added, substituted or used to correct each other. In each place
  the listed descriptions, the others and the unknown ones add up to the
  RENAVAM total, and that total equals the fuel table. The unknown part of a UF
  is the sum of its municipalities, and no name counts more in the municipalities
  than in their UF, or in the UFs than in Brazil.
* **B-BR-MARKET-AUDIT-06, absence is not zero.** A month without an
  observation is null in the edition and has no variation. A zero needs an
  official zero. A smaller fleet alone is not an error.
* **B-BR-MARKET-AUDIT-07, revision is not movement.** The key is month, IBGE
  code and type. The same month with another count is a revision. Another
  month is a change in stock. The month that leaves the moving window is not
  a loss. No statement about sales, new registrations or revenue follows
  from a change in stock.
* **B-BR-MARKET-AUDIT-08, zero base.** A relative difference divides by the
  older count. When the older count is zero it is undefined, is never shown
  as infinite or 100% and is listed apart, by absolute size.
* **B-BR-MARKET-AUDIT-09, stable evidence.** The same inputs give the same
  report bytes. Times, host and measurements go to a separate file.
* **B-BR-MARKET-AUDIT-10, the last good report survives.** A report becomes
  visible only when complete. An interruption, a full disk, a second writer
  or a failed input leaves the previous one intact.
* **B-BR-MARKET-AUDIT-11, short diagnostics.** Messages carry a class, a
  period and a stage. They never carry source rows, private paths, response
  bodies or credentials.
* **B-BR-MARKET-AUDIT-12, a review item is a question.** Limits on how fast a
  count can move, and comparisons between months, only point at a place to
  look. They never turn into a divergence and never correct a number.

## Use cases

* **BUC-MARKET-AUDIT-VERIFY.** Before an edition is reviewed, the operator
  checks it against the official files kept by the updater and receives a
  verdict with every divergence by month, code and type.
* **BUC-MARKET-AUDIT-COMPARE.** With the serving edition and a candidate, the
  operator sees which past months were corrected, which codes or spellings
  changed, which coverage was lost and what is only the passage of time.
* **BUC-MARKET-AUDIT-REPLAY.** After a change in the reader, the toolchain or
  the host, the operator repeats the offline preparation and learns whether
  the output is still the same, whether it still explains the edition and
  what it cost.
* **BUC-MARKET-AUDIT-MATRIX.** Before a new layout is accepted, the operator
  sees which variations the reader supports, which it must refuse and which
  need a person.

## Requirements

* Python 3.11 or newer on Linux. Only the standard library is used.
* The released reader for `replay` and `matrix`. Build it with the locked
  dependencies and a private target folder, from the root of the repository.
* `unshare` with user namespaces, so that the reader runs without a network.
  Without it, `replay` and `matrix` stop unless `--no-isolation` is given, and
  the report then says so. `matrix` also uses `prlimit`, `mount` and `setpriv`,
  which ends a reader together with the audit that started it. The four are
  programs of util-linux (GPL-2.0-or-later). They are called, not linked or
  distributed.
* `ruff` (MIT) only to develop the tool.

```sh
export CARGO_TARGET_DIR="$work/target"
cargo build --release --locked --offline \
  --manifest-path tools/station-prep/Cargo.toml --bin prepare_market
```

## Commands

Run them from `tools/market-audit`. `$work` is a private folder outside the
repository. `$work/cache` is the `--cache` folder of `market-prep/update.py`
or any folder whose files are named by their SHA-256.

```sh
serving=../../backend/internal/modules/market/snapshot/data
reader="$work/target/release/prepare_market"

# One edition against its original files, then also against every RENAVAM row.
python3 audit.py verify --edition "$serving" --sources "$work/cache" \
  --output "$work/reports/verify"
python3 audit.py verify --edition "$serving" --sources "$work/cache" --deep \
  --expect areas=5599 --expect total=133826988 --output "$work/reports/deep"

# Two editions, oldest first. --sources can be repeated.
python3 audit.py compare --before "$work/previous" --after "$work/candidate" \
  --sources "$work/cache" --output "$work/reports/compare"

# One warm-up and three measured runs of the reader on one processor.
python3 audit.py replay --reader "$reader" --edition "$serving" \
  --sources "$work/cache" --warmup 1 --runs 3 --cpu 2 \
  --output "$work/reports/replay"

# Changes of format that must keep their behaviour, then the known defects.
python3 audit.py matrix --reader "$reader" --output "$work/reports/matrix"
python3 audit.py matrix --reader "$reader" --group defects \
  --output "$work/reports/defects"
```

`verify --edition-only` checks the arithmetic of an edition without its
sources. `replay --inputs FILE` takes a JSON file with `month` and `sources`,
for a month that has no edition yet, such as the `inputs.json` of the updater.
`replay --expect-output YYYY-MM/fleet.json=SHA256` compares the reader with a
recorded digest. `matrix --case NAME` runs one case of any group. `--work` moves
the temporary files of `replay` and `matrix`, which otherwise follow `TMPDIR`.
Every command has `--help`.

| Exit | Verdict | Meaning |
|---|---|---|
| 0 | `pass` | Everything that was asked was read and agrees. |
| 1 | `divergence` | At least one difference is proven. |
| 2 | none | The command could not run. The last good report is intact. |
| 3 | `review` or `incomplete` | Nothing is proven wrong, but a person must look, or evidence is missing. |
| 130 | none | Stopped by SIGINT, SIGTERM or SIGHUP. The reader is stopped too and the temporary files are removed. |

A script must never read exit 3 as success. No exit authorizes a publication.
A disk error of the reader is exit 2, because it says nothing about an edition.
After SIGKILL the reader also stops, and its private temporary folder stays.
Every verdict prints one JSON line on standard output. An interruption while
Python itself is starting has no such line and can end with exit 1, so a script
must read the line and not only the exit. After that line a signal changes
nothing: the report is already complete.

## Reports

`--output` belongs to this tool and may not touch any input. Each result is
kept under `runs/<digest>`, and `latest` points to the newest one.

* `report.json` has the verdict, every check with the number of items
  examined, the figures and the tables. `divergences.csv` has every row.
  `report.md` has the checks, the tables and the first 20 rows, the worst status
  first. The three are identical for identical inputs.
* `movement.csv`, from `compare`, separates `revision` and `movement` for each
  place and type.
* `run.json` has what changes between runs: times and host, and for `replay` the
  load and the measurements.
  `measurements.md`, from `replay`, shows the last ones and names the start time
  of its `run.json`.

Reports carry official place names and counts. They carry no RENAVAM row,
path, response body or credential.

## What each command proves

**`verify`** reads the workbooks with its own parser and confirms the fleet
counts and the RENAVAM totals against figures that the importer ignores. A
divergence is arithmetic, or an identity that must hold: two official or
published values that should be equal are not. `--deep` also counts the listed
descriptions again in the original rows. Brand groups depend on the reviewed
table of the importer: `verify` checks only their sums, and `replay` compares
them with the reader. These rules only ask for a review:

| Class | Condition |
|---|---|
| `missing-month` | A past month has no files. |
| `place-without-observation`, `variation-with-another-coverage` | A municipality has no count in a month, or the month used by a variation has fewer municipalities. |
| `sudden-zero` | A count above zero becomes zero in the next month. |
| `total-break` | A municipality moves by more than one fifth and by 100 vehicles in one month, or a UF or Brazil by more than one twentieth. |
| `type-break` | A national type moves by more than one fifth and by 100 vehicles in one month. |
| `types-exchanged` | Two types of one place move that much and fit each other's last count much better. |
| `looks-like-another-place` | The counts by type of a municipality moved by 100 vehicles and are less than half as far from the last counts of another one in its UF. |
| `repeated-month` | Every municipal total known in both months is equal. |
| `residual-changed` | The count without a municipality changes. |
| `bases-far-apart` | The two denominators differ by 100 vehicles and by more than one hundredth of the plated fleet in a UF or Brazil, or one twentieth in a municipality. |
| `title-changed`, `note-changed`, `no-period` | The words of a title or below the tables are not those of the other months. |
| `labels-crossed` | Two spellings that are not IBGE names would fit better the other way round. |
| `unusual-character` | A listed description has an invisible or non-Latin character. |
| `address-names-no-period` | The file name of an address does not have its month and year together. |
| `name-style` | A published municipality is not written with one capital for each word. Roman numbers and small words are only a note. |
| `rules-not-known` | The edition names rules that this tool was not compared with. |

The base of every limit is the older count, or the plated fleet when two
denominators are compared. A label that two places of equal counts could have
stays `unverified`, unless its types or another month tell them apart.

**`compare`** reads both months from the later edition, so a correction can
never look like growth. A past month whose files kept their digest needs no
second reading, except the month of the earlier edition, whose published types
are compared with the official file. With other bytes, both files are read when
they are available, and the types stay `unverified` when they are not. The
report orders movements and revisions by absolute size, by percentage and,
apart, from a base of zero.

An edition has one RENAVAM month. Between two months its difference is movement
and revision together, and the report leaves the revision empty. Two editions of
the same month show it alone.

It also asks for a review when the two national denominators move in opposite
directions, when their distance changes by more than one thousandth of the
fleet, when RENAVAM repeats the earlier month and when a national brand, model
or unknown part moves by more than one fifth and by 100 vehicles. A UF or Brazil
has no movement when one of its municipalities has no count in the earlier month.

| Class of `compare` | Meaning |
|---|---|
| `bases-in-opposite-directions`, `bases-relation-changed` | One denominator grows while the other falls, or the distance between them changes. |
| `national-break` | A national brand, model or unknown part moves by more than one fifth. |
| `code-added` | A municipality that the earlier edition does not have. The note names a removed code with the same history. |
| `silent-replacement`, `republished` | Other bytes for a past month, under the same address or under a new one. |
| `address-moved` | The same bytes under a new address. Only a note. |
| `spelling-only` | Another spelling of the same place, in the edition or in its official file. Only a note. |
| `rules-changed`, `denominator-changed` | The rules of the edition, or of its RENAVAM source, are not the same. |
| `not-comparable`, `types-not-comparable` | The two editions share no month, or the original files needed for the types are missing. Always `unverified`. |

**`replay`** runs the unchanged reader in an empty network namespace with a
minimal environment, compares the bytes of equal runs, confirms that no input
changed and compares the result with the edition: totals, history, types,
residual, names, RENAVAM totals, lists and source records. Percentages and
variations belong to `verify`. Only a documented refusal of the reader is a
divergence. Another failure proves nothing and stays `unverified`. Measurements
come from a small helper process, so the memory of the auditor is not counted,
and only complete runs enter the median. If Linux hides the exited reader's
I/O counters, the helper measures the counters transferred at `wait4` and
subtracts the length of its own sample. Missing counters stay unknown.

**`matrix`** builds small synthetic files, with digests computed again when the
target failure comes after the integrity check. Synthetic cases show how the
reader behaves. They are never evidence about an official edition. The process
tests arm a parent death signal and check the parent again before starting the
reader, including inside the small temporary filesystem.

## Missing evidence

These classes are `unverified` and lead to exit 3. They never count as a pass.

| Class | What is missing |
|---|---|
| `no-percentage-table`, `no-regional-subtotals`, `region-missing` | An official figure that the check needs is not in the workbook. |
| `ambiguous-label` | A label that several places could have. |
| `source-missing`, `source-digest` | No given folder has the file, or its bytes are not those of the edition. |
| `source-changed` | A source file changed between its integrity check and its reading. |
| `unreadable-layout` | This tool cannot read a file that the edition lists. |
| `reader-not-run`, `reader-failed`, `case-not-run` | The reader did not start, or ended without a documented reason. |
| `reader-timeout`, `reader-killed` | The reader was stopped at its limit of time, or by the system. |
| `one-run`, `not-compared` | Only one run, or a run without an edition to compare. |

## Limits

* The limits above were chosen from the editions of July to October 2026. In
  those months no municipality with 100 vehicles of difference moved by a fifth,
  and no UF by one hundredth. They are not statistics.
* A place name that is not an exact IBGE name is matched by its counts. The
  match proves that the name can only belong to that place given these counts,
  not that the counts are right. The table of unusual labels and
  `figures.spellings` in `report.json` list each one.
* Two places or types exchanged in every official file, from the first month,
  cannot be noticed. The same is true for two places whose counts by type differ
  by fewer than 100 vehicles, and for an exchange inside RENAVAM of two
  municipalities whose totals differ by less than one twentieth.
* A wrong brand name used in every place is not noticed by `verify`.
* `replay` does not stop the reader from writing to its inputs. It compares them
  before and after, and any change is a divergence.
* A reader stopped by a signal can leave partial files, as market-rust.md says.
  Only its exit status proves a result.
* The descriptions of RENAVAM have no second official source. `--deep` reads the
  same rows by another path.
* A past edition rebuilt today uses the files published today. Equal files do
  not prove that nothing was corrected before the first copy was kept.

## Tests

```sh
MARKET_READER="$reader" python3 -m unittest discover -s tests
ruff check . && ruff format --check .
```

Without `MARKET_READER` the tests that start the real reader are skipped. The
`rust` part of `make quick-verify` builds the reader and runs all of them when
this folder, the importer, the reader or the IBGE table changes.
On the GitHub-hosted Rust job, a network and mount namespace probe runs as
the test user. When Ubuntu restricts user namespaces, the job loads a local
AppArmor profile for `/usr/bin/unshare` on the disposable runner. It checks
that the network namespace actually changes before running the suite. The
runner never uses `--no-isolation` to run the audit.
`tests/test_matrix.py` keeps the required behaviour apart from `KnownDefects`,
which fails when a defect is fixed, so that its case moves to the required
group. [COMPATIBILITY.md](COMPATIBILITY.md) says what to do with the next
months.
