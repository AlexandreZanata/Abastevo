# ANP source drift

ANP publishes the weekly fuel price survey (LPC) on gov.br and has moved and
renamed it without notice. On 2026-12-05 the survey briefly moved from
`.../precos-e-defesa-da-concorrencia/precos/` to `.../arquivos-precos/` with
no redirect, after the file names had changed from ISO dates
(`revendas_lpc_2026-10-04_2026-10-10.xlsx`) to underscore dates
(`revendas_lpc_2026_10_11-2026_10_17.xlsx`); by 2026-12-07 ANP moved the
survey back to `.../precos/` and `.../arquivos-precos/` began answering 404.
Whenever the root drifts without a contract update, the apps can no longer list
weeks, and the worker's discovery job stops finding new weeks. A new file name
alone stops only the older apps: the worker and the apps of this repository
follow the links of the page ([rules](../backend/anp-ingestion.md#weekly-survey-finding-the-week)).

## What guards it

| Layer | Where | Signal |
|-------|-------|--------|
| Shared contract | [`contracts/testdata/anp-source/source-v1.json`](../../contracts/testdata/anp-source/source-v1.json) | One place for host, root, listing URL, files base, retired roots and observed file names. |
| App contract tests | `data/.../AnpSourceContractTest.kt`, `iosApp/.../AnpSurveyListingTests.swift` | The addresses and file names compiled into each app must match the contract. |
| Worker contract test | `backend/.../official/adapters/jobs/source_contract_test.go` | `source.ANP*`, the allowlist and the discovery file names must match. |
| Daily canary | [`.github/workflows/anp-source-canary.yml`](../../.github/workflows/anp-source-canary.yml), `scripts/anp-source-canary.py` | Opens (or updates) one `ANP source drift` issue and closes it when the source matches again. |
| Worker drift error | `anp-discovery` (`ErrSourceDrift`) | The job fails with a [code](#codes), retries and goes dead, which raises `jobs_dead`; the scheduled evaluator pushes it to the operator ([monitoring](monitoring.md)). |
| App resilience | `ResolveDeviceLocationUseCase` | Picking a city when no week is imported returns `SelectionRejected` and opens the manual picker; it never crashes. |

The canary checks the following:

- the listing answers 200;
- every survey link sits under `files_base`;
- the newest week ended at most 11 days ago, the limit of the worker too;
- the newest week has the `dd/mm/yyyy a dd/mm/yyyy` header the app groups by;
- the newest week has a summary workbook (the app reads it; the worker
  imports station workbooks only);
- the worker finds the newest station file: linked under its week header, or
  under one of the two names that it tries without the page;
- the newest station file itself answers.

Fetches retry transient failures (network errors, timeouts, HTTP
408/429/5xx) before giving up. If ANP is still unreachable, the canary
exits `3` and the workflow fails without opening, commenting or closing
the drift issue: an unreachable runner proves nothing about the source.
A definitive HTTP answer (e.g. 404) is still drift (exit `1`).

## Codes

`last_error` of a dead `anp-discovery` job has one part per problem: the week,
the code, a sentence and the address or dates. The published prices stay as
they are in every case, and the weeks without a problem were queued.

| Code | Meaning | What to do |
|------|---------|------------|
| `unknown-address` | ANP links or redirects the file to an address outside the contract. Nothing was asked there. | Check in a browser that the address is ANP's, then follow [When it fires](#when-it-fires). |
| `unreadable-format` | The link is not an XLSX workbook. | Look for the XLSX of the week on the page. The other forms need a release. |
| `no-week-links` | The page answered without the files of any week, as a maintenance page does. The usual names were tried. | Open the page. If it is right in a browser, its layout changed and `source.Weeks` needs a release. |
| `source-gone` | The page cannot be read and the week, more than 3 days over, is under none of the usual names. | Open the page; if it moved, follow [When it fires](#when-it-fires). |
| `survey-late` | The newest week ended more than 11 days ago. | Look for a notice of ANP. The last week stays with its dates. |
| `period-changed` | The header of the week is not Sunday to Saturday, and no file has the dates of the week in its name. | If it is a typing error, [queue the file](#queue-one-file). If ANP changed the period, it needs a release. |
| `two-station-files` | Different files under one week. The last `-N` correction of a dated name is taken alone; any other pair waits. | Open both and [queue the right one](#queue-one-file); it is followed from then on. |
| `listed-not-imported` | The file of the week was read before, and the week has no prices. | Compare the dates in the file with the week. If they are of another week, wait for ANP to correct the link, or [queue the right file](#queue-one-file). If they match, an earlier release held it without telling: the run below has the reason. |
| `file-missing` | The page links a file that answers 404, more than 3 days after the week. | Wait for ANP, or look for the file in the other year folder. |

An `anp-import` job that ends dead with one of these codes held the sheet of a
week ([rules](../backend/anp-ingestion.md#weekly-survey-reading-the-file)).
Discovery queues the same content at most three times, and once more after a
release that adds a name to the contract or changes the reader, so a held file of
the last five weeks enters then without a command. For an older week,
[queue the file](#queue-one-file).

| Code | Meaning | What to do |
|------|---------|------------|
| `unreadable-format` | The file is not an XLSX workbook, or it is damaged. The format is named. | Look for the XLSX on the page. Other formats need a release. |
| `missing-column` | A needed column is under no known name. The header found is shown. | If ANP renamed the column, add the new name to [`layout-survey-v1.json`](../../contracts/testdata/anp-source/layout-survey-v1.json) and release. |
| `ambiguous-column` | Two columns carry a name of the same needed column. | Open the file. If one of them has another meaning, correct the contract and release. |
| `sheets-differ` | Two station sheets with different columns. | Open the file; ANP usually corrects it. |
| `summary-instead-of-stations` | The link of the station file gives the weekly summary. | Wait for ANP, or [queue the right file](#queue-one-file). |
| `other-week` | The file is of another week. The title is shown. | Wait for ANP, or [queue the right file](#queue-one-file). |
| `title-other-week`, `period-changed` | The rows are of the week, and the title says other days. | Compare the title with the dates of the rows. |
| `date-order` | The dates fit the week only with the month before the day. | Wait for ANP. Reading such dates needs a release. |
| `ambiguous-product` | Over 1% of the rows name a fuel without its kind, such as `OLEO DIESEL`. | Look for a notice of ANP about the names. |
| `unit-mismatch` | Over 1% of the prices are not in the unit of the fuel. | A new unit needs a release; the price cannot be converted without knowing what it means. |
| `price-range` | Over 1% of the prices are impossible for the fuel, as when they come in cents. | Open the file. If prices really passed the range of [`vocabulary-v1.json`](../../contracts/testdata/anp-source/vocabulary-v1.json), change it and release. |
| `empty` | No row of the file could be used. | Open the file: another sheet, another week or another layout. |
| `quarantine-share` | Over 1% of the rows could not be used. The most frequent reason is shown. | Read `error_summary` of the run below: the reasons are counted there. |
| `row-drop` | Over 20% fewer rows than the published sheet. | Compare the file with the week before. ANP usually corrects a file that is cut. |
| `product-gone` | A fuel disappeared or lost over 60% of its rows, or over 90% when it is as small as natural gas. | Look for a notice of ANP. A changed name shows up as unknown labels in `error_summary`. |
| `price-jump` | A fuel moved over 25% in the same stations. The change is shown. | Compare it with the news. A tax or price decision explains all brands at once; a wrong file usually moves every fuel. |
| `states-missing`, `cities-drop` | States with over 1% of the prices, or over 30% of the cities, of the older week are not in the file. | Open the end of the file. ANP usually corrects a file that is cut. |
| `cities-unknown` | Over 2% of the rows name a city that the IBGE table does not have. | See whether ANP changed the way it writes the names, or two columns changed places. |

`official.new-product` in the worker log is not a hold: the week was published
with every known fuel, and the run keeps the label in `error_summary`. Showing
the new fuel needs a release. `official.less-coverage` names a small state without
prices, or a small fuel with few of them, in a week that was published: ANP does
that in some ordinary weeks, and nothing has to be done.

```sql
SELECT r.survey_start, r.status, run.source_url, run.row_counts, run.error_summary -> 'findings' AS findings,
       run.error_summary -> 'reasons' AS row_reasons
FROM official_import_runs AS run JOIN official_revisions AS r ON r.import_run_id = run.id
WHERE run.status = 'failed' ORDER BY run.finished_at DESC LIMIT 5;
```

A file that ANP corrects enters with the next daily run. Do not edit the tables.
Acknowledge the dead job once the cause is known.

`official.listing-unreadable` in the worker log says that a run went without the
page. It is not a problem while the week is found.

`official.known-second-address` says that the page is gone and the run read the
one below `second_root` of the contract. The server and the newest apps go
on alone, but the [older ones](#what-the-installed-apps-do) find no new week:
follow [When it fires](#when-it-fires) at once.

### Fuel quality, fines and enforcement

These jobs end dead in the same way ([rules](../backend/anp-ingestion.md#fuel-quality-archives)).
The published data stays in every case, and nobody can accept a refusal by hand:
it waits for a corrected file or a release. A release that learned the form reads
the refused file once more by itself, when discovery comes to it again: the next day
for the workbook, and after the other files of the page for the archives and the fines.

| Job | `last_error` | What to do |
|-----|--------------|------------|
| `quality-discovery` | `archive not read:` and the name of the ZIP | Download the archive and open it. A damaged one waits for ANP; a file of data with another name inside needs a release. The other archives go on. |
| `quality-import` | `empty`, or a file that was not prepared | Open the CSV of the month: its header, then its rows. |
| `quality-sanctions-discovery` | `unknown-address` and the links | Open the link. A new name or format of the fines needs a release; the known files go on. |
| `quality-sanctions-import` | `empty` | The file has only its header, or only people. Wait for ANP. |
| `quality-sanctions-import` | `native preparation unavailable` | Compare the title and the columns with the file of the year before. Another form needs a release. |
| `quality-enforcement-import` | `native preparation unavailable` | Open the workbook: no rows, a known column that is renamed, missing or repeated, or a second table in another sheet. A new form needs a release. |
| `quality-enforcement-import` | `row-drop` and both counts | Compare the end of the file with the published edition. Wait for ANP to correct a file that is cut. |

### Accept a held week

`ops sources` shows [how every source is](source-health.md) and then the held weeks of
the last twelve, with every reason, what was measured and the command to accept each
one. It only reads, so it also works on the second server. Read the file and the news
first, then run the shown command on the main server with your own words in `--text`:

```sh
ops sources
ops sources accept --source anp-survey --checksum sha256:<64 digits> \
  --reasons price-jump --text "the fuel tax changed on 1 January" --operator <id>
```

Only the owner and an admin decide this
([access](operator-access.md)). The command refuses other bytes, other reasons and
the reasons that can never be accepted; those wait for a corrected file or a
release. It queues the import, which downloads the file again: when ANP changed it
in the meantime, the new content is reviewed from the start. Then:

- `ops sources` no longer lists the week, and the later weeks that were held
  against an older one are read again by themselves;
- if it still says `waits for the import`, look at the `anp-import` job, or at the
  `anp-history-import` one for a week of the price history, which waits while the
  daily backup runs. Running the same command again changes no record and queues a
  job that ended dead again, up to three times.

Accept only after a rollout has ended. The worker of the release before this command
does not know acceptances and answers the job with the old refusal; then run the
same command again.

An acceptance cannot be withdrawn. If it was wrong, the published week stays until
ANP corrects the file; tell the maintainer.

### Check the limits

Before a release that adds or changes a limit, two checks have to come back clean.
Both only read.

1. The stored weeks. [`anp-survey-calibration.sql`](../../infra/db/anp-survey-calibration.sql)
   judges every published week against the one before it. It needs no new code, so
   run it before the release, on the second server if it answers
   (`NS`, `DBPOD`, `OWNER_USER` and `DB_NAME` as in [monitoring](monitoring.md)):

   ```sh
   kubectl -n "$NS" exec -i "$DBPOD" -- env \
     PGOPTIONS='-c default_transaction_read_only=on -c statement_timeout=300000' \
     psql -X -U "$OWNER_USER" -d "$DB_NAME" -v ON_ERROR_STOP=1 \
     < infra/db/anp-survey-calibration.sql
   ```

   `would_be_held` must be empty for every ordinary week. If it is not, change the
   limit in `domain/review.go` and in the file, never the week. 104 weeks of 21
   thousand prices took 26 seconds and 0.4 GB of temporary files on a busy
   computer.
2. The names. The database does not keep the files, so download the newest station
   workbooks from the page with a browser and read them as the import does. This
   opens no database and no address, and shows no row:

   ```sh
   (cd backend && go run ./cmd/ops sources check ~/Downloads/revendas_lpc_*.xlsx)
   ```

   Every file must have "nothing against it". A `missing-column`, a new fuel or
   many rows set aside in an ordinary file means that a table of the
   [contract](../architecture/data-sources.md#shared-names) lacks a name.

### Queue one file

After a look at the file, queue it for its week. The address must be inside
`files_base`; the import refuses the rows of other days, and a content that the
review already refused stays refused until it is [accepted](#accept-a-held-week).

```sql
INSERT INTO job_queue (id, kind, payload, dedupe_key, max_attempts)
VALUES (gen_random_uuid(), 'anp-import',
        '{"version":1,"source_url":"<address>","etag":"","survey_start":"<Sunday>","survey_end":"<Saturday>"}',
        'anp-import-by-hand:' || now()::text, 3);
```

## What the installed apps do

The apps read both workbooks from ANP, with the address and the layout compiled
in, so only a new version changes a line of this table. "Android now" is the code
of this repository, and "Android before" is every version from 3.1.52 to 3.1.104.
Android 3.1.49 to 3.1.51 read only the second root, so they find no new week while
ANP uses the first. The iPhone app is not on the App Store yet. Prices that come
from the server, such as the ranking and the price radar, follow the server column.

| ANP changes | Server | Android now | Android before | iPhone |
|-------------|--------|-------------|----------------|--------|
| Address of the page | Uses the second root; another one is held | Uses the second root; another one: no new week | No new week | Uses the second root; another one: no new week |
| Name of a file under its week | Follows the link | Follows the link when its text or name says which file it is | Needs a name with `revendas` or `resumo` and the dates, or the usual link text | Follows the link when its text or name says which file it is |
| Only one of the two files is there | Needs only the station file | Shows what the file has, and says what is missing | The week does not appear | Shows what the file has, and says what is missing |
| Order of the columns, or a column in the middle | Same prices | Same prices | Reads by position: may show a wrong number | Same prices |
| A needed column with another name, or twice | Held | Refused | Reads by position: may show a wrong number | Refused |
| Header on another row | Same prices | Same prices | Lower: refuses the station file. Higher: loses rows | Same prices |
| A new fuel, or another spelling | Leaves a new fuel out and tells it; known spellings enter | Leaves a new fuel out, without a message; known spellings enter | Refuses the whole week | Leaves a new fuel out, without a message; known spellings enter |
| Another unit | Held | Refused | Shows the number as it is | Refused |
| File of another week | Held | Refused | Summary: stored under its own week. Stations: stored under the week asked for | Refused |
| Prices in cents | Held | Refused | Shown | Refused |
| Averages under the name of the minimum | Does not read the averages of the file | Refused | Shown | Refused |
| A file that is cut | Held | Shows the rows that came | Shows the rows that came | Shows the rows that came |
| A corrected file of a week | Replaces the prices | Keeps the first file | Keeps the first file | Keeps the first file |

In every refused case the last imported week stays on the phone with its dates.
When the server published the refused week, the home screen of the apps of this
repository also shows the averages that the server works out for it
(B-BR-APP-SURVEY-07).
When the server holds a week and the apps show it, tell people with a post or a
release; nothing can be sent to the installed versions.

## When it fires

1. Reproduce: `python3 scripts/anp-source-canary.py` prints each finding.
   Open the listing in a browser and find the new location or name.
2. Update the contract first:
   - set the new `price_root`, `listing_url` and `files_base`;
   - move a dead root to `retired_roots`;
   - add each new observed name to `file_names`, with `backend_predicts`
     saying whether the worker must find it.
3. Make every consumer green again:
   - `./gradlew :data:testDebugUnitTest --tests '*AnpSourceContractTest' --tests '*AnpPriceTableUrlParserTest'`
   - `(cd backend && go test -count=1 ./internal/modules/official/...)`
   - `python3 scripts/tests/test-anp-source-canary.py`

   The `iOS` workflow runs `AnpSurveyListingTests`. Change `AnpEndpoints` and
   `AnpPriceTableUrlParser` of Android, `AnpEndpoints` and `AnpPriceTableUrl` of
   the iPhone app, `source.ANP*` or `weekFileNames` until they pass. Also fix the
   public links (strings `anp_official_url`, docs, landing guides) with a
   repository-wide search for the old root.
4. Ship one PR. The deploy agent rolls out the worker. Installed apps keep the
   compiled endpoints, so publish a Play release too.
5. Catch up on missed weeks. The next daily run (00:00 UTC) looks for every
   week of the last five that is not published. To run it at once, and to look
   for corrections of all five:

   ```sql
   INSERT INTO job_queue (id, kind, payload, dedupe_key)
   VALUES (gen_random_uuid(), 'anp-discovery', '{"weeks":5}', 'anp-discovery-sweep:' || now()::date);
   ```

   Then confirm the new `official_revisions` rows are `published`. Replay
   the dead `anp-discovery` jobs only if their week is still missing;
   otherwise acknowledge them so `jobs_dead` goes quiet
   ([dead-job review](monitoring.md#dead-job-review)).
