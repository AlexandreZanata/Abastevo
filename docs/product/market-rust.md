# Abastevo Mercado • offline preparation in Rust

**B-BR-MKT-INGEST.** An identified month may enter review only with official,
hash-checked municipal and state tables reconciled down to each type, a
complete current RENAVAM archive and a separate matching fuel control.
Plated totals and RENAVAM rankings keep independent denominators. Include
the same month's distribution a year earlier only when that observation
exists. Missing months remain gaps.

**BUC-MKT-INGEST.** The updater supplies a local versioned manifest and
an empty candidate directory. The offline binary verifies the inputs,
parses the source rows, resolves exact IBGE mappings, reconciles the
aggregates and writes the two candidate files. A rejected input must not
replace a reviewed edition or expose source row contents in diagnostics.
The release builder retains all independent quality and promotion gates.

## Running and reviewing

Run from the repository root. Use a fresh private output directory for each
attempt. [The updater](market-health.md) supplies the manifest, checks both
official listings and selects the calendar. It can run offline from its
verified cache.

The [primary VPS package](../../infra/market/README.md) installs the native
host binary. The worker image has a separate, explicit list of musl
executables. Its Rust build context omits Mercado's reference tables.
Build Mercado from a full checkout so both paths in `include_str!` resolve.
The scheduled source canary and the Rust checks use such a checkout.

```sh
cargo +1.99.0 build --locked --release \
  --manifest-path tools/station-prep/Cargo.toml --bin prepare_market
/usr/bin/time -v tools/station-prep/target/release/prepare_market \
  --inputs "$MANIFEST" --output "$CANDIDATE"
RUSTUP_TOOLCHAIN=1.99.0 make check-rust
```

`--inputs` is a version 1 JSON object capped at 256 KiB. It contains
`month` in YYYY-MM format, `months` listing 13 consecutive months ending
there and a `sources` array. Each source has `kind`, `month`, absolute
`path`, `url`, lowercase `sha256`, optional `obtainedAt` and an `id`
except for the independent fuel control. The scheduled profile requires
26 paired city/state XLSX files, one current models ZIP and one current
models-control XLSX. For offline reconstruction, absent historical pairs
leave null observations. A partial pair or missing current source fails.

The files under `--output` are private intermediates. The binary creates
`fleet.json` and `models.json` exclusively after validation. A process
failure can leave an incomplete private directory. Discard it and repeat
in a new directory. The local coordinator alone may hand a successful
pair to the release builder. Never use either file as a serving manifest.
The command has no network, database, API or deployment side effects.

Exit status 1 carries a single JSON diagnostic on stderr. Inspect `kind`
and `month` for the affected source, or `inputs` with an empty month for
manifest/output problems. Error codes distinguish invalid_input,
invalid_digest, invalid_archive, invalid_schema, invalid_location,
invalid_count, duplicate, mismatch, missing_place, unexpected_title,
repeated_month, sudden_zero, output_exists and io.
The [incident table](market-health.md#format-changes-and-recovery) says what
each one means. The diagnostic does not contain the failing row, a local
filename or a URL.

## Limits and changes in source format

- The XLSX reader caps packed data at 4 MiB, expanded data at 16 MiB,
  members at 128 and columns at Z. Exactly one worksheet is accepted.
  Resolve shared strings and numeric cells in column order. Compare the
  whole title of each fleet table, including the state table's abbreviated
  month. A tab name can be stale. Use named columns
  and accept the known repeated municipal header. Ignore the percentage
  table after its explicit marker. Check every municipal and UF
  distribution, the municipal control total and the national row. Preserve
  the reviewed São Paulo residual in SP and BR, outside city rankings.
  Emit `annualTypes` only for a matching place observed 12 months earlier.
- The models reader accepts one dated ordinary DEFLATE TXT member, with
  an optional data descriptor. It checks the central and local records,
  header flags, lengths, compressed bytes consumed, expansion bound
  (200× or 2 GiB, whichever is lower) and CRC-32. The ZIP itself is
  capped at 256 MiB. Unsupported profiles such as encrypted, multi-disk
  and ZIP64 containers require review. The reader seeks on the cached
  file and never extracts it to a filesystem path.
- The table must be UTF-8 with optional BOM, one record per physical line,
  at most 1,024 bytes including its terminator. A complete header may
  reorder columns or use semicolon, comma, pipe or tab. Escaped quotes
  are decoded. Require a valid manufacturing year or an explicit source
  residual and a nonnegative integer quantity with optional zero decimal
  places. Reject overlapping municipality groups and duplicate raw
  description/year pairs. Cap each group at 500,000 rows and the label
  dictionary at 100,000 entries. The source archive remains the audit
  trail for raw labels.
- The fuel file controls the RENAVAM total for each city and each
  unassigned geography independently. A duplicate fuel dimension or
  difference fails validation. One last row with only a count is the
  [grand total](market-models.md#october-2026--two-official-universes) and
  must equal the rows above it. No fuel category is inferred for any
  combined description. Compare the separate totals to the plated fleet
  and retain the count of differing areas in the metadata.

Keep the [reviewed name and type tables](../../tools/market-prep/reference.json)
and repository IBGE file in the build context. They are compiled into the
binary and shared with the reference Python readers. Changes to spellings
or rules require rebuilding and rerunning the full canary. Run the Rust
checks explicitly for an IBGE-only change, since the quick Rust selection
matches `tools/`. The updater compares upstream source identities when
reusing an edition. After a reader or reference-table change, run it with
`--force` to reprocess even when the raw file hashes are unchanged. A changed
layout must first be reproduced on an isolated cache, covered by a
failure test and reconciled against the independent control before a
reader change is accepted. See [fleet methodology](market-import.md)
and [rankings](market-models.md).

## Dependency and memory review

This binary shares the existing station-prep CLI toolchain, bounded XML
reader, ZIP checks for workbooks, CSV reader, hashing and serialization.
The XLSX cell-order/type check is opt-in. Other readers keep their existing
behavior. For RENAVAM, `flate2` 1.1.10 and `crc32fast` 1.5.3 were already
locked transitively. Direct use keeps the 137 MB compressed archive out
of the heap. Both packages offer MIT or Apache-2.0 licensing. No dependency
version changed. The reader independently limits input, expansion and row
length. CRC checks transport consistency, and SHA-256 binds the cache
object to the manifest. The acquisition layer remains responsible for the
trusted origin and source license.

`unicode-normalization` 0.1.26 converts descriptions to NFC, as the Python
reference does with its standard library. Rust's standard library has no
normalization, and a local table would miss letters without notice. It brings
`tinyvec` 1.13.3. The first is MIT or Apache-2.0, with its character tables
under Unicode-3.0. The second is Zlib, MIT or Apache-2.0. Both are pure Rust
without input, output or build scripts. They see one description at a time,
once for each distinct spelling, inside the row limit above.

One process reads workbooks sequentially, keeps the 13 totals and only
the two required type distributions per place. RENAVAM tracks years for
one municipality at a time. Descriptions use compact identifiers in
municipal and state counters. All descriptions contribute to their UF
and national totals before partial sorting for the top ten. The fuel
check runs after the description dictionary is released.

## Local replay evidence · 2026-12-30

The October 2026 edition used 28 original objects, including every monthly
pair from October 2025 onward. The 13 city sheets had 72,436 detail rows
in total. The UF sheets had 364. The current rankings used 22,908,700
aggregate rows and the control used 59,808 rows. The verified totals were
133,826,988 plated vehicles, 133,664,617 assigned model records and
2,755,382 model records without a geographic assignment.

The Rust output matched all 5,599 locations in both reference JSON files,
including counts, coverage, rankings, history and metadata, excluding
optional retrieval timestamps absent from the replay manifest. All 117,579
new year-ago type counts matched an independent reading of the October
2025 pair by the Python reader. Running with only the current pair kept
the rankings byte-identical, left earlier totals null and omitted
`annualTypes`.

The same 28 input hashes produced byte-identical files before and after
switching to dense counters and sorting packed description/year keys.
The following SHA-256 values are for the replay manifest without retrieval
timestamps. A different acquisition time in a local receipt can change
these intermediate files.

| File | SHA-256 |
| --- | --- |
| fleet.json | `62c2d73a955dbcc042ba993a7371a211416290b6928480f1c5e8e20d6e513da5` |
| models.json | `98058c1d6edac07d7f2ec4118a3ba8d36b0638917124aa484a438b78793ebf7c` |

The optimized release binary used 19.62 seconds of user CPU and 0.45
seconds of system CPU, measured by GNU time on a shared x86-64 Linux host.
Elapsed time was 46.79 seconds with 45,620 KiB peak RSS. The first Rust
implementation used 35.86 CPU seconds and 43,808 KiB peak RSS. These
are individual local observations under varying contention. They cover
hashing, parsing, reconciliation and writing the private intermediates.
Downloads, edition assembly, publication and actual VPS capacity require
separate measurement.
