# Mercado source health and scheduled preparation

## B-BR-MARKET-HEALTH — daily source checks

The newest closed month in the Senatran listing and RENAVAM inventory must
agree. Require the monthly municipality and UF workbooks for 13 consecutive
months and the matching combined description archive and independent total
control for the last month. Reject a missing file, changed identity or layout
outside the supported formats, failed count check, loss of geography or
rollback in month. Never substitute a previous month for missing evidence.
A decrease in the number of vehicles alone is legitimate.

Distinguish confirmed drift from an unavailable upstream and a local fault.
Describe each listing and file in a private health receipt without exposing
source rows, credentials, local paths or arbitrary server responses.

- **B-BR-MARKET-HEALTH-01 — Every run leaves its own receipt.** A run that
  holds the cache lock writes `running` before it reads anything, and its result
  at the end. An error that nobody foresaw is a result too. The receipt of an
  earlier run never stays as the answer of a later one.
- **B-BR-MARKET-HEALTH-02 — A cut connection is a transport failure.** A body
  shorter than its announced length is asked for again, up to three attempts,
  for a listing as for a file. After the third the result is `unreachable` with
  exit 3. It is never reported as a change of the source. The size in the RENAVAM
  catalog counts only when the answer does not say where its body ends. A
  complete body of another size is a change, `invalid-length`.
- **B-BR-MARKET-HEALTH-03 — A new year page without a file is not published.**
  The page of a year after the newest RENAVAM month counts as absent while it
  does not exist or has no workbook link. December then needs only the older
  page. A page with workbook links and no month that the reader knows is a new
  layout and stops the check, and so does an empty page of a year in the window.
- **B-BR-MARKET-HEALTH-04 — One coverage for every path.** An edition has every
  municipality of the repository's IBGE table, the 27 UFs and Brazil, and
  nothing else. `release.py` holds the rule for the scheduled check and for the
  edition that a person prepares. A new municipality enters with its IBGE code
  in that table first. From then on a month whose files do not have it yet is
  refused as `incomplete-output`, the serving month in a forced check too.
- **B-BR-MARKET-HEALTH-05 — The same sources give the same edition.** A forced
  run over the serving month and sources must produce the content that is being
  served, byte by byte before compression. Another content means that the reader,
  its tables and the service disagree. The check fails with `different-edition`
  and leaves the serving edition and the candidate as they were.

## BUC-MARKET-HEALTH — refresh and recover

A scheduled run acquires official inputs under one cache lock. Recheck the
contents of a cached response before trusting a validator. A correction to
a published month replaces its counts, never adding the two revisions. If
all source hashes match the serving edition, keep the review date, HTML
timestamps and edition bytes. A full canary checks the native reader even
on identical input. Validate all inputs and the native output before
switching the candidate manifest. A failure must leave the current edition
and preceding candidate intact. The preparer can never deploy a candidate.

## Running the update

Use Python 3.11 or newer and the [locked Rust reader](market-rust.md).
Run from the checkout root on Linux. All paths below are private. The CLI
writes no API files and never calls a deployment service.

```sh
cargo build --release --locked --manifest-path tools/station-prep/Cargo.toml --bin prepare_market
work=$(mktemp -d)
update_market() {
  python3 tools/market-prep/update.py \
    --binary tools/station-prep/target/release/prepare_market \
    --current backend/internal/modules/market/snapshot/data \
    --cache "$work/cache" --candidate "$work/candidate" \
    --health "$work/health.json" --report "$work/health.md" "$@"
}
update_market
cat "$work/health.md"
```

* `--cache` holds the private raw objects, listing snapshots and last
  successful `inputs.json`. The nonblocking directory lock covers acquisition,
  preparation and writing status. Supply a dedicated directory on a local
  filesystem. Leave the serving directory, candidate, cache, health file and
  report outside one another.
* `--current` points to the serving manifest and its content-addressed
  `.json.gz` file. Omit it only before the first edition. The updater checks
  the archive digest and embedded metadata before the network step. The
  source identities include kind, period, URL, ID and SHA-256. A new URL or
  correction triggers another review, even within an existing month.
* `--candidate` holds the last prepared archive and manifest. A repeat can
  reuse an already verified candidate while review is pending. A changed
  input passes through `--binary` in a fresh workspace. The release builder
  checks all 5,571 IBGE codes, 27 UFs and Brazil, reopens the compressed
  archive and only then switches the manifest atomically. An older file in
  this directory alone says nothing about the latest attempt.
* `--health` writes a small JSON status plus a list of per-source outcomes,
  periods, methods, byte counts, revisions and digests. Optional `--report`
  renders operator-facing Markdown. Standard output carries just the summary.
  Both files say `running` from the start of a run. A receipt that still says so
  after the process ended is from a run that was killed. A file that cannot be
  written, as on a full disk, is removed and the other one says `local-error`.
  So does a cache that cannot be opened. A lock conflict or invalid destination
  leaves them as they were. Compare
  `checkedAt`, the process exit and the candidate digest before review.
* `--force` runs the native reader even on matched inputs and retains the
  matching edition's review date. Use it after any reader, reference table or
  release schema change. With the sources of the serving edition it ends as
  `different-edition` when the change alters what is published. When that is
  intended, prepare the new edition without `--current` in an empty candidate
  folder, compare it with the serving one and review it as a new edition. `--refresh` ignores all HTTP validators. It cannot
  be combined with `--offline`. Use both `--force --refresh` for a complete
  online investigation.
* `--offline` replays the last accepted inventory by digest, even if a failed
  online run has already seen a newer listing. It can bootstrap from the
  older [fleet](market-import.md) and [model](market-models.md) cache as
  well. For a deliberately historical rehearsal use an independent cache
  with `--month YYYY-MM`. Pinning the period skips automatic cross-listing
  freshness checks. It never permits a future month or a rollback from
  `--current`. Never pin a month in a scheduled job.

For a private offline repeat after a successful check run the following.

```sh
update_market --offline --force
python3 tools/market-prep/release.py --dest "$work/candidate" verify
```

## Daily checks and incident handling

The [scheduled workflow](../../.github/workflows/market-source-canary.yml)
runs at 10:43 UTC and supports manual dispatch. Each clean runner builds
the locked reader, reads both official catalogs, downloads all 28 files
and forces native aggregation. The summary shows each source without raw
records or server messages. It has read access to the checkout and write
access to issues. No deploy credentials, raw archive uploads or branch
writes are needed. The separate [primary VPS timer](../../infra/market/README.md)
uses persistent inputs and a read-only copy of the serving edition.

| Exit | Meaning | Next step |
| --- | --- | --- |
| 0 | `unchanged` matches the serving inputs, or `prepared` identifies the candidate SHA. `reused` means a pending edition already matches. | The canary closes its own open drift issue on recovery. Review a changed candidate separately. |
| 1 | `drift` signals a broken listing, missing period, unexpected file or failed reconciliation. | The canary opens or updates one bot-owned **Mercado source drift** issue. Compare the failing resource and period with the last accepted receipt. |
| 2 | `failed` signals a local setup, storage, lock, executable or cache problem. `interrupted` is SIGINT or SIGTERM, such as the time limit of the service. `internal-error` is an error that the program did not foresee. `different-edition` is a reader that no longer gives the serving edition from its own sources. | Check the host and last job result. Preserve the active issue and previous accepted edition. For `different-edition` look at the last changes of the reader, `reference.json` and the IBGE table, and at how the serving edition was prepared, not at the source. For `internal-error` the journal has the kind of error and the line of code, without its text. |
| 3 | `transient` indicates transport failure, timeout, a connection cut in the middle of a body, HTTP 408, 429 or 5xx after retries. | Retry the job after service recovery. A failed network check neither opens nor closes a drift issue. |

Admission takes the newest already closed month. A disagreement between the
[annual pages](market-import.md#source-profile-fleet-v1) and the
[RENAVAM inventory](market-models.md) blocks automatic selection. Check
the latest listed month on both sites, then all 13 municipal/state pairs,
then the month-specific ZIP and control. During a year boundary the next-year
page is `pending` while the newest RENAVAM month is December, with `http-404`
when it does not exist and `no-months` when it has no file yet. The updater
first asks for that page in February, when January is the last closed month.
The alert threshold is three or more calendar months behind the check month.
This is an operational choice based on observed lag. The 2026 inventory
included August and September additions on October 9 and October on
November 23. The publisher provides no guaranteed date in this workflow.
Inspect a delayed edition before adjusting the threshold.

Three acquisition workers stream bounded objects into temporary files
and store them under their SHA-256. Only verified local bytes with a
matching URL and unchanged upstream modification metadata are eligible
for conditional requests. A missing validator triggers a complete transfer.
An invalid local digest also forces a new download. Admission caps each
listing and XLSX at 4 MiB and the model archive at 256 MiB. A server which
reuses an ETag after modifying its data may fool a conditional request.
The independent daily cold run always obtains the full files.

## Format changes and recovery

| Symptom | Observed variation or risk | Check before changing the reader |
| --- | --- | --- |
| `contract-changed`, `missing-link`, `different-months` | Annual heading or link text changed, a month is partially published, CKAN labels are truncated, or a resource moved. | Check the official host, year and month, exact link identity, package ID and license against the [source register](../architecture/sources/register.md). The HTML inventory is a fallback for transport errors only. A rejected CKAN contract needs review. |
| `invalid-length`, `invalid_archive`, `invalid_digest` | An error page can arrive as HTTP 200. Some legacy CKAN RAR links are described as ZIP. A replacement can keep its URL. | Recheck Content-Length, published size, digest, member count, expanded size, file signature and CRC. Keep suspicious bytes private. Fetch again with `--refresh` and compare. |
| `invalid_schema`, `invalid_input` | The March 2026 city tab says March 2025. August added spaces in the UF title. There are repeated municipal headers, subtotal and percentage tables, and different type abbreviations. | Check the workbook title and catalog, the single worksheet, all 21 vehicle types and the secondary percentage table boundary. In RENAVAM verify the ZIP member, UTF-8, delimiter, five header names, integer quantity and manufacture-year meaning. A new layout requires a fixture and an explicitly tested parser change. |
| `invalid_location`, `duplicate` | Renamed or truncated municipalities, a new IBGE code or changed residual labels can collapse keys. | Compare UF and city against official geography. Review explicit mappings in `reference.json`. Never use fuzzy matching or discard a row. |
| `invalid_count`, `mismatch`, `incomplete-output`, `invalid-edition` | A partial or duplicated file may have valid syntax. The plated and RENAVAM universes also differ legitimately. | Reconcile each plated type through UF and Brazil, and every assigned city and unassigned RENAVAM bucket against item 03. Preserve the two denominators independently. |
| `missing_place` | A municipality has no row in both workbooks of the month in the receipt, and it has one in the other month of a variation. | Compare the municipalities of that month with the current ones. Ask the publisher or wait for a corrected file. A municipality that IBGE created in between needs its date in the repository first ([B-BR-MARKET-INGEST-01](market-import.md#b-br-market-ingest--monthly-stock)). |
| `unexpected_title` | The title has the right subject and month and other words too: a second month, “parcial” or a new name of the table. | Read the title and the notes below the table. Compare the totals with the month before. Accept new words only in the reader, with a fixture, after the publisher's meaning is clear. |
| `repeated_month` | In the month of the receipt every municipality has the total of an earlier month. An old file was published with a new title. | Compare the digests and the totals with each earlier month. Wait for the right file. |
| `sudden_zero` | A municipality with more than ten vehicles has 21 zeros in the month in the receipt. | Find the row with a zero TOTAL in that workbook and read the month before and after it. Ask the publisher or wait for a corrected file. A real case needs a reviewed change of [B-BR-MARKET-INGEST-04](market-import.md#b-br-market-ingest--monthly-stock). |
| `invalid-receipt`, `invalid-current`, `invalid-candidate` | A file that an earlier run or a person left here is damaged. | Nothing is wrong upstream. Quarantine the named folder and repeat the check. |
| `stale`, `future-month`, `regression` | Publishing delay, rollback, host clock error or wrong labels. | Compare UTC date and all catalog headings with the serving month. Never schedule the last known month as a workaround. |

Preserve the failing digest and previous receipt. Reproduce with a minimal
synthetic fixture and a private copy of the failed bytes. Run the Rust
reader tests and `python3 -m unittest discover -s tools/market-prep` before
a full fresh check. Compare resulting controls with the
[original figures](market-models.md#october-2026--two-official-universes)
when replaying October 2026. If a candidate or cache receipt is damaged,
quarantine that directory and retry into a fresh one. For an invalid
serving copy, restore the reviewed package first. Neither a failed run
nor the GitHub issue is an authorization to publish.

## Local validation on 2026-12-30

The two listed years and RENAVAM agreed on October 2026. A cold online
check retrieved 148,622,533 bytes in 28 inputs. The immediate second
check reused 27 verified responses with HTTP 304, including the 137,319,030
byte model archive. One 737,405-byte workbook was transferred again with
the same digest. The latest check returned `unchanged`.

The full offline native run followed by packaging and verification
produced 5,599 places and 133,826,988 registered vehicles. Its archive
SHA-256 was `17671a709bbdb2dabf862a1e0340a252c3f19bd68f491b19c3fb6ccde218ec51`,
matching the reviewed snapshot. The full updater peaked at 240,636 KiB
on the development host. An offline repeat against that new baseline
created no candidate. The measurements describe this corpus and host,
without promising a production runtime.
