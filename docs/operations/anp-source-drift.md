# ANP source drift

ANP publishes the weekly fuel price survey (LPC) on gov.br and has moved and
renamed it without notice. On 2026-12-05 the survey briefly moved from
`.../precos-e-defesa-da-concorrencia/precos/` to `.../arquivos-precos/` with
no redirect, after the file names had changed from ISO dates
(`revendas_lpc_2026-10-04_2026-10-10.xlsx`) to underscore dates
(`revendas_lpc_2026_10_11-2026_10_17.xlsx`); by 2026-12-07 ANP moved the
survey back to `.../precos/` and `.../arquivos-precos/` began answering 404.
Whenever the root or file names drift without a contract update, the Android
app can no longer list weeks, and the worker's discovery job stops finding
new weeks.

## What guards it

| Layer | Where | Signal |
|-------|-------|--------|
| Shared contract | [`contracts/testdata/anp-source/source-v1.json`](../../contracts/testdata/anp-source/source-v1.json) | One place for host, root, listing URL, files base, retired roots and observed file names. |
| App contract test | `data/.../AnpSourceContractTest.kt` | `AnpEndpoints` and `AnpPriceTableUrlParser` must match the contract. |
| Worker contract test | `backend/.../official/adapters/jobs/source_contract_test.go` | `source.ANP*`, the allowlist and the discovery file names must match. |
| Daily canary | [`.github/workflows/anp-source-canary.yml`](../../.github/workflows/anp-source-canary.yml), `scripts/anp-source-canary.py` | Opens (or updates) one `ANP source drift` issue and closes it when the source matches again. |
| Worker drift error | `jobs.Discovery.MissingWeekGrace` (3 days) | The newest week ended more than 3 days ago is missing under every admitted station file name, in the folder of the year of its first and of its last day: `anp-discovery` fails with `ErrSourceDrift`, retries and goes dead, which raises `jobs_dead`; the scheduled evaluator pushes it to the operator ([monitoring](monitoring.md)). |
| App resilience | `ResolveDeviceLocationUseCase` | Picking a city when no week is imported returns `SelectionRejected` and opens the manual picker; it never crashes. |

The canary checks the following:

- the listing answers 200;
- every survey link sits under `files_base`;
- the newest week is at most 14 days old;
- the newest week has the `dd/mm/yyyy a dd/mm/yyyy` header the app groups by;
- the newest week has a summary workbook (the app reads it; the worker
  imports station workbooks only);
- the worker probes the newest station file name;
- the newest station file itself answers.

Fetches retry transient failures (network errors, timeouts, HTTP
408/429/5xx) before giving up. If ANP is still unreachable, the canary
exits `3` and the workflow fails without opening, commenting or closing
the drift issue: an unreachable runner proves nothing about the source.
A definitive HTTP answer (e.g. 404) is still drift (exit `1`).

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

   Change `AnpEndpoints`, `AnpPriceTableUrlParser`, `source.ANP*` or
   `weekFileNames` until they pass. Also fix the public links (strings
   `anp_official_url`, docs, landing guides) with a repository-wide search for
   the old root.
4. Ship one PR. The deploy agent rolls out the worker. Installed apps keep the
   compiled endpoints, so publish a Play release too.
5. Catch up on missed weeks. The next daily run (00:00 UTC) probes the
   current and the previous week. For an older week, enqueue a bounded
   correction sweep of up to five weeks on the staging database:

   ```sql
   INSERT INTO job_queue (id, kind, payload, dedupe_key)
   VALUES (gen_random_uuid(), 'anp-discovery', '{"weeks":5}', 'anp-discovery-sweep:' || now()::date);
   ```

   Then confirm the new `official_revisions` rows are `published`. Replay
   the dead `anp-discovery` jobs only if their week is still missing;
   otherwise acknowledge them so `jobs_dead` goes quiet
   ([dead-job review](monitoring.md#dead-job-review)).
