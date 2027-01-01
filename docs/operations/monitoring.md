# Monitoring operations

Metrics, alerts and the operator notification route for the service
and data-quality budgets in INFRASTRUCTURE_PLAN.
Alerts fire on codes and counts, never on identifiers.

## Metrics endpoint

- Private listener only: `ANPFUEL_METRICS_ADDR` (default
  `127.0.0.1:9090`, empty disables). Staging/production topologies
  publish no metrics port; scrape from the host or a private
  collector. Responses carry `Cache-Control: no-store`.
- Series (all bounded; route is the chi template, never the raw path):

```text
http_requests_total{method,route,class}
http_request_seconds_total{method,route,class}
http_stage_seconds_bucket{family,stage,le}
http_stage_seconds_count{family,stage} http_stage_seconds_sum{family,stage}
http_refused_total{cause,kind}
web_origin_refused_total{reason}
public_cache_reads_total{outcome}
db_up db_pool_acquired db_pool_idle db_pool_max
db_pool_waits_total db_pool_wait_seconds_total db_pool_canceled_waits_total
database_in_recovery replica_replay_age_seconds
jobs_queued jobs_dead jobs_oldest_queued_seconds
metrics_dropped_total
```

- Label policy: methods from a fixed verb set (`OTHER` folds the
  rest), classes `2xx/4xx/5xx/other`, routes from registered
  templates plus `unmatched`. Contributor, station and observation
  IDs cannot become label values (pinned by unit test); per-metric
  series cap 512 drops runaways loudly via `metrics_dropped_total`.
- `http_stage_seconds` observes request totals for each stage used.
  `acquire` covers pgxpool acquisition, `sql` covers pgx queries and batches
  through result consumption, `response` measures writes and flushes, and
  `total` measures wall time. A request with no SQL contributes no SQL sample.
  Concurrent SQL spans add, so stage values need not sum to elapsed time.
  The seven fixed route families are `tracking`, `sync` (including signed GPS
  operations), `reports`, `company`, `stations`, `community` and `other`.
  No request parameter, company identifier or SQL text is exposed.
  Use `histogram_quantile(0.95, sum by (family,stage,le)
  (rate(http_stage_seconds_bucket[5m])))` and repeat with `0.99`.
  Check sample counts and the infinite bucket before interpreting a percentile.
- `http_refused_total` counts answers given before any work: `cause="busy"` is
  a full [room](edge-cache.md#rooms-for-anonymous-reads) (`503`) and
  `cause="client"` an address without allowance (`429`). `outcome` of a
  cacheable read is `hit`, `joined` (waited for a running read) or `miss`.
- `web_origin_refused_total` counts only `403` responses from the origin
  check on `POST /v1/usage/web`. Each refusal has one reason as seen by the
  API. `missing` means no Origin header, `multiple` more than one value,
  `opaque` one literal `null`, and `other` any other rejected single value
  (including an empty or comma-joined value). Compare increases across
  API instances. These process counters record no supplied values, create
  no visit and cannot distinguish callers or explain why a header changed.
- `db_pool_waits_total` also counts a request that opened a new connection
  itself, so a few after a quiet time are normal; a growing
  `db_pool_wait_seconds_total` means that requests queue for the database.
- `database_in_recovery` is `1` when the database of this process is a standby
  and `0` when it is a primary. `replica_replay_age_seconds` is the age of the
  last transaction the standby applied, `0` on a primary. Past 600 seconds the
  process is [not ready](../backend/api.md) and logs `health.not_ready` with
  `check=replication`: the replication is broken, or the primary has been away
  that long.
- Gauges report `NaN` (unknown) when a scrape-time read fails, never
  a stale value.
- `jobs_dead` counts dead jobs whose current death has no operator
  acknowledgement (see [dead-job review](#dead-job-review)).

## Log records

One JSON line each, with the route template and never the URL, a query, an
identifier or a position:

| `code` | Level | Fields | Meaning |
|---|---|---|---|
| `http.request` | info | `method route status duration_ms` | Every request, also one whose connection was cut |
| `http.slow` | warning | `method route status duration_ms` | A request took longer than 1 s after it got its place in a room; the wait before is not counted. Live streams and requests that carry a file are left out |
| `http.panic` | error | `method route cause frames` | A handler crashed: the Go type of the cause and the first functions of this repository, with file and line. The value is never logged |
| `admin.failed` | warning | `method route cause` | The backoffice answered 5xx, or a success that left a part out. `cause` is the SQLSTATE of the database (`42501` is a missing grant, `53300` too many connections), `timeout`, `connection` or `unknown`. The text of the error is never logged. A person who closed the page writes nothing, nor does the help desk while it is off or all its download places are taken |

A crash after the first byte of the answer cuts the connection, so half an
answer never looks complete. An aborted copy from the storage is a cut
connection, not a crash.

Three causes of `admin.failed` have a fixed name instead, because the answer is
the same and what to do is not:

| `cause` | Meaning | What to do |
|---|---|---|
| `storage` | The private storage gave no station document or photo: it is down, refuses the login or has no such file | Look at the storage; nothing says that a file was changed |
| `mismatch` | The storage gave a document or photo whose SHA-256 is not the one recorded, or a document larger than any upload | The file was changed or damaged: decide nothing on it and look at who wrote to the storage |
| `company-index-mismatch` | The list of companies has a company that its own scope does not show | The index and the companies disagree: the list stays unavailable until that is repaired |

## PromQL starters

```promql
# 5xx spike (share of requests, 5m window)
sum(rate(http_requests_total{class="5xx"}[5m]))
  / sum(rate(http_requests_total[5m]))

# Admission latency (average seconds per class)
sum(rate(http_request_seconds_total[5m])) by (class)
  / sum(rate(http_requests_total[5m])) by (class)

# Pool saturation, and the average wait of a request that found it full
db_pool_acquired / db_pool_max
rate(db_pool_wait_seconds_total[5m]) / rate(db_pool_waits_total[5m])

# Refused readers and the share of cacheable reads that cost no query
sum(rate(http_refused_total[5m])) by (cause, kind)
sum(rate(public_cache_reads_total{outcome!="miss"}[5m]))
  / sum(rate(public_cache_reads_total[5m]))

# Queue backlog and dead letters
jobs_queued
jobs_oldest_queued_seconds
jobs_dead
```

## Alert catalog

| Rule | Severity | Signal | Response |
|---|---|---|---|
| `db_down` | critical | `db_up == 0` (pool ping fails) | Writes already 503 with readiness false; restore connectivity/disk per the failure-mode runbook; never pretend writes stored |
| `jobs_dead` | critical | unacknowledged dead jobs > 0 (`dead=N`) | [Dead-job review](#dead-job-review): fix the cause, replay only a job that can now succeed, otherwise acknowledge it; never delete |
| `jobs_stuck` | warning | oldest queued older than 5 min, counted from its creation | A job that waits for its next retry counts too, up to an hour for a photo and almost seven for an ANP week, and a price history plan queues its weeks one minute apart: look for `jobs.finished` with `retry` and for waiting `anp-history-import` jobs first. A `coins-visit` that keeps failing has its own rule, `coin_visits_waiting`. Otherwise check worker liveness and slow handlers; scale or tune before queue delay exceeds 30 s |
| `pilots_waiting` | warning | companies that asked for the pilot in the last 14 days and are not approved (`waiting=N`) | Open "Empresas" in the administration panel, confirm the company and approve it; `ops enterprise pending` prints the same list. Reminds once a day |
| `coin_reviews_due` | warning | photos of [coin visits](../product/community/coins.md) that nobody decided and that expire within six hours (`due=N`) | Open "Moedas" in the administration panel and compare the first photos. A flagged visit without a decision closes with zero coins (B-BR-COIN-11) |
| `coin_visits_waiting` | warning | queued `coins-visit` jobs with three or more failed attempts (`waiting=N`) | [Waiting coin visits](#waiting-coin-visits): repair the coins now, before the photos expire |
| `helpdesk_storage_high` | warning | attachments of [help reports](../product/helpdesk.md) hold 80% or more of their budget (`used_percent=N`) | Uploads are refused at 100%. Close reports that are done, so their files leave after 30 days, or raise `ANPFUEL_HELPDESK_STORAGE_BUDGET_BYTES` (default 5 GB) on the API and on the evaluator if the disk allows it |
| `sources_unhealthy` | warning | the [daily check](source-health.md) found sources that changed, are away, are late or hold a file (`name=STATE,…`) | `ops sources` says why, and [the table](source-health.md#look-at-it) what to do. Repeats only when the list changes, or after 30 days |
| `survey_held` | warning | an ANP week waits for a decision (first day and codes) | [Decide on the week](anp-source-drift.md#accept-a-held-week): its prices are not published meanwhile. Reminds once a day |
| `source_health_stale` | warning | no source was checked for 30 hours (`age_hours=N`, `code=never_checked`) | Look for the `source-health` job in the worker log and whether its schedule is on |
| `fiscal_attention` | warning | cases that wait for a person in the Fiscal journals or test billing (`nfe_review=N,…`) | [Look at each signal](../enterprise/fiscal/operations.md#health). Off until `ANPFUEL_FISCAL_ALERTS_ENABLED=true` in the CronJob. Reminds once a day |
| `forum_agenda_problems` | warning | scheduled forum posts that need a person (`problems=N`): refused, changed after the approval, or more than 5 minutes late. The same count as the start screen of the backoffice (B-BR-FOR-20) | [Posts of the agenda](#posts-of-the-agenda). Reminds once a day |
| `modules_broken` | critical | open *broken* incidents of the [modules](module-health.md) (`module/signal,…`) | [A module that is broken](#a-module-that-is-broken). Told at once when the list changes |
| `modules_degraded` | warning | the same for *degraded* ones | The same steps, within the day. Reminds once a day |
| `modules_unwatched` | warning | nobody looked at the modules for 20 minutes (`age_minutes=N`, `code=never_looked`) | The two rules above say nothing new until this ends. See that the worker runs, then look for `modules.watch-unavailable` in its log |
| `modules_blind` | warning | a check did not answer three times in a row (`module/signal,…`) | Nobody knows whether its rule holds (B-BR-MODULE-10). `ops modules check --module NAME` prints the code: `sql_42501` is a missing grant, `sql_42P01` or `sql_42703` a schema of another release, `sql_57014` or `timeout` a question that got too slow. It is asked again at its own interval, and at least once an hour. Reminds once a day |
| `backup_stale` | critical | newest manifest older than 26 h | Repair the backup pipeline and key custody before accepting production writes; repeat the restore drill |
| `eval_failed` | critical | a check could not run (`code=check_failed rule=<name>`) | Read the evaluator log for the raw error (grants, schema, connectivity); the named rule and the rules after it are unknown, never green |

A check error stops the evaluation at that rule and raises `eval_failed`;
when `db_down` fires, the database rules after it are skipped without
`eval_failed`. The three rules of the sources are off until
`ANPFUEL_SOURCE_ALERTS_ENABLED=true` in the CronJob
([steps](source-health.md#turn-it-on)); those of the modules are always on. A
one-shot run with `--state` keeps a ledger file, so scheduled runs notify a rule
when it starts firing, when the `jobs_dead`, `pilots_waiting` or
`forum_agenda_problems` count or the list of `sources_unhealthy`, `survey_held`,
`modules_broken`, `modules_degraded` or `modules_blind` changes, again every
`--repeat` (default 4 h, or the longer time in the table) while it keeps firing,
and once with a resolved notice when it stops. Without `--state`, a 15-minute
cooldown lives in the process only.

### Waiting coin visits

A price is validated even when its coin visit cannot be stored; a `coins-visit`
job then creates the visit later ([worker](../product/community/coins.md#worker)).
`coin_visits_waiting` fires when such a job failed three times, about six minutes
after its first try. It exists because the other two rules are too late or too
quiet: `jobs_dead` tells only after almost twenty hours, and `jobs_stuck` may
already fire for another job. The photo can be reviewed for 22 hours only, so
visits lose their review meanwhile, and a flagged one closes with zero coins
(B-BR-COIN-11).

1. Read why it fails. The text, up to 8 KiB, is in `job_queue.last_error`:

   ```sh
   kubectl -n abastevo-temp logs deploy/abastevo-temp-api -c worker --since=2h | grep '"coins-visit"'
   ```

2. Repair the cause, for example a missing grant on the coin tables or a fault
   of the last release. Turning the program off does not help: the waiting
   visits are still created.
3. Replay nothing. Each job tries again by itself within an hour, and the log
   `coins.visit-recorded` tells that it ended.
4. Then open "Moedas" in the administration panel: the visits arrive late, so
   their photos have little time left.

More waiting visits do not notify again before the next reminder. The resolved
notice means that no visit waits after three failures; when `jobs_dead` fires in
the same run, the visits died instead: follow the [dead-job review](#dead-job-review)
and replay them within 24 hours of the photo.

### Posts of the agenda

`forum_agenda_problems` says how many posts, never which ones
([B-BR-FOR-20](../product/forum/contract.md)). Dates live in
`forum_post_schedules` and not in `job_queue`, so no other rule sees them.

1. Open "Agenda" in the administration panel. It shows each post with its reason.
   When the panel answers `404`, your address is outside its
   [fence](../../infra/k8s/staging/README.md). The worker log names each refused
   post by reference and code, once, at its date:

   ```sh
   kubectl -n abastevo-temp logs deploy/abastevo-temp-api -c worker --since=24h | grep '"forum.schedule-'
   ```

2. A text that changed after its approval: read it and schedule it again. This
   also fires while the date is still ahead.
3. A refused post: solve the reason and schedule it again, or remove the date.
4. A late post: the worker tries again every minute, so look at the worker first
   (`forum.schedule-unavailable`). It goes out by itself once the cause is gone.

### A module that is broken

1. See what broke: *Saúde dos módulos* in the backoffice, or
   `ops modules check --module <module>` ([where](rollback.md#look-after-each-release)).
   The signal says where to go on:
   - `http`: the API answers `5xx` or slowly. Filter its log by the routes of the
     module: `http.request` with a `5xx`, `http.panic`, `http.slow`.
   - `jobs`: a kind of work gave up, keeps failing or waits. The detail names the
     kind; go on with the [dead-job review](#dead-job-review).
   - any other name is a check of the contract. The page shows its sentence and
     its rule, and `rows=N` how many times the rule is broken.
2. See the release that ran when the incident opened. If it opened with a release,
   [go back](rollback.md) when a fix cannot come soon.
3. Close nothing by hand: the incident ends after three clean looks, about fifteen
   minutes after the repair and up to half an hour for `http`, which counts the
   answers of the last fifteen minutes. The resolved notice follows.

The evaluator tells what these lines of the log say, so nobody has to follow them:

| `code` | Where | Meaning | What to do |
|---|---|---|---|
| `modules.incident` | worker, warning; info when it closes | An incident opened, got worse or closed (`event module signal level detail`) | The steps above. It gives the minute, also while the evaluator is away |
| `modules.watch-unavailable` | worker, warning | The looks cannot be read or kept, so no incident opens or closes. One line until it works again; each minute tries again | The database is away, or `error` names a table that the worker may not use: apply the runtime grants of the release. After 20 minutes `modules_unwatched` tells it |
| `modules.samples-unavailable` | API, warning | The answers by module cannot be stored. They wait ten minutes and are then lost; no visitor notices. One line until it works again | The same causes; a follower stores them in the primary, so also [the link](two-servers.md#the-link). No alert tells this: meanwhile `http` sees no answers and calls the module healthy |

## Notification route

```sh
# One-shot evaluation (exit 0 when nothing fires, exit 1 while anything fires)
ANPFUEL_DATABASE_URL=... ANPFUEL_BACKUP_MANIFEST=/srv/anpfuel/backups/latest.sha256.json \
  go run ./cmd/ops monitoring eval --state /var/lib/monitoring/alerts-ledger.json \
  --webhook https://ops-relay.example.invalid/alerts
```

- Inputs: `--webhook` or `ANPFUEL_MONITORING_WEBHOOK`, `--state` or
  `ANPFUEL_MONITORING_STATE`, `--backup-manifest` or
  `ANPFUEL_BACKUP_MANIFEST` (the `backup_stale` rule runs only with a
  manifest), `--repeat`. The database needs only `ANPFUEL_DATABASE_URL`.
- Without a webhook, notices go to the log only. With one, each notice
  is also POSTed as fixed-field JSON
  (`name/severity/state/detail/fired_at`, `state` is `firing` or
  `resolved`) with `X-Title` (`critical: jobs_dead`) and `X-Priority`
  (`high`, `default` for warnings, `low` for resolved) headers that push
  relays such as ntfy display. A send that fails or gets a non-2xx answer fails
  the run and names its rule and the cause, never the address; the other rules are
  still told. The notice is not recorded in the ledger, so the next run sends it
  again. All sends of a run share 80 seconds, so a route that never answers does
  not end the run early.
- **A broken route.** When notices failed and none was delivered, the ledger file
  stays as it was. Its age then raises `monitoring_stale` in the
  [host check](#host-check-staging) after 20 minutes. That push takes the same
  topic from the host, so it arrives when the fault is in the evaluator (its
  network, its Secret), not when the relay itself is away. A route that breaks
  while there is nothing to tell stays unnoticed until the next notice: test it
  after each change of the Secret.
- The ledger (mode 0600, atomic rename) holds rule names, severities,
  details and times only. A corrupt ledger fails the run instead of
  guessing.

## Scheduled evaluator (staging)

On the staging host (namespace `abastevo-temp`) the CronJob
[`abastevo-monitoring`](../../infra/k8s/staging/monitoring-cronjob.yaml)
runs `/ops monitoring eval --state /state/alerts-ledger.json` every
5 minutes from a pinned API image. Recipient: the owner's private ntfy
topic, pushed to the ntfy phone app; its URL exists only in the Secret.
`backup_stale` stays off in this evaluator: the pod cannot see the host's
daily copies, so the host check below watches them.

| Piece | Where |
|---|---|
| Read-only login `abastevo_monitoring` | [`infra/db/monitoring-role.sql`](../../infra/db/monitoring-role.sql): `SELECT` on `job_queue (id, kind, status, attempts, lease_token, created_at)` and `job_dead_acknowledgements (job_id, lease_token)` and `org_platform_index (state, pilot, approved, requested_at)` and `coin_visits (review_state, review_deadline)` and `helpdesk_files (state, kind, declared_bytes, final_bytes, thumbnail_bytes, held_until)` and `source_checks (source, checked_on, state, reason, detail, checked_at)` and `forum_post_schedules (post_id, state, approved_revision, publish_at)` and `forum_posts (id, revision)` and `module_incidents (id, module, signal, level, detail, revision, opened_at, closed_at)` and `module_signals (module, signal, blind, looked_at)`, and `EXECUTE` on `fiscal_health()`, only, `default_transaction_read_only` |
| Secret `abastevo-monitoring` | `ANPFUEL_DATABASE_URL` (that login), `ANPFUEL_MONITORING_WEBHOOK` (the topic URL); nothing else, never in Git |
| Ledger | host directory `/var/lib/abastevo-monitoring` (owner 65532, mode 700), mounted at `/state` |
| Image | `MONITORING_IMAGE`: the API image digest live when provisioned; the deploy agent does not patch it |

Provisioning, once, as root on the host after the release with migration
000642 is deployed (`NS=abastevo-temp`, `DBPOD` the database pod, owner user
and database from the owner DSN as in
[enterprise activation](enterprise-activation.md)):

```sh
ROLE=abastevo_monitoring
kubectl -n "$NS" exec -i "$DBPOD" -- psql -U "$OWNER_USER" -d "$DB_NAME" -v ON_ERROR_STOP=1 \
  -c "CREATE ROLE $ROLE LOGIN NOINHERIT"
kubectl -n "$NS" exec -i "$DBPOD" -- psql -U "$OWNER_USER" -d "$DB_NAME" -v ON_ERROR_STOP=1 \
  -v monitoring_role="$ROLE" -f - < infra/db/monitoring-role.sql
MON_PASSWORD="$(openssl rand -hex 32)"
printf "SET log_statement='none'; SET log_min_duration_statement=-1; SET log_min_error_statement=panic; ALTER ROLE %s PASSWORD '%s';\n" \
  "$ROLE" "$MON_PASSWORD" \
  | kubectl -n "$NS" exec -i "$DBPOD" -- psql -U "$OWNER_USER" -d "$DB_NAME" -v ON_ERROR_STOP=1 -q
TOPIC="abastevo-$(openssl rand -hex 16)"   # the owner subscribes to this topic in the ntfy app
# Build the Secret from the runtime DSN (same host, port, database, sslmode)
# on stdin only, so no secret reaches a process argument or Git.
kubectl -n "$NS" get secret abastevo-temp-secrets -o jsonpath='{.data.ANPFUEL_RUNTIME_DATABASE_URL}' | base64 -d \
  | ROLE="$ROLE" MON_PASSWORD="$MON_PASSWORD" TOPIC="$TOPIC" python3 -c '
import base64, json, os, sys, urllib.parse as u
d = u.urlsplit(sys.stdin.read().strip())
host = d.hostname + (":%d" % d.port if d.port else "")
dsn = u.urlunsplit(d._replace(netloc="%s:%s@%s" % (os.environ["ROLE"], os.environ["MON_PASSWORD"], host)))
enc = lambda v: base64.b64encode(v.encode()).decode()
print(json.dumps({"apiVersion": "v1", "kind": "Secret", "type": "Opaque",
  "metadata": {"name": "abastevo-monitoring", "namespace": "abastevo-temp"},
  "data": {"ANPFUEL_DATABASE_URL": enc(dsn), "ANPFUEL_MONITORING_WEBHOOK": enc("https://ntfy.sh/" + os.environ["TOPIC"])}}))' \
  | kubectl create -f -
unset MON_PASSWORD
install -d -o 65532 -g 65532 -m 700 /var/lib/abastevo-monitoring
# Test the route before any real notice; the owner confirms the push arrived.
curl -fsS -H 'X-Title: test: abastevo monitoring' -d '{"name":"route_test","state":"test"}' "https://ntfy.sh/$TOPIC"
# Render monitoring-cronjob.yaml with MONITORING_IMAGE (the live api container
# image) and MONITORING_STATE_PATH=/var/lib/abastevo-monitoring, then apply.
```

The hexadecimal password needs no URL escaping, and the server stores only
its SCRAM verifier. Keep `TOPIC` out of Git and shell history; on the host it
is kept in `/etc/abastevo-monitoring/ntfy-topic` (root, mode 600).

Operate:

- Logs: `kubectl -n abastevo-temp logs job/<newest abastevo-monitoring job>`;
  a run that exits 1 is a firing alert, not a broken job. Current state:
  `cat /var/lib/abastevo-monitoring/alerts-ledger.json`.
- Run now: `kubectl -n abastevo-temp create job --from=cronjob/abastevo-monitoring abastevo-monitoring-manual-$(date +%s)`.
- Pause and resume (owner decision):
  `kubectl -n abastevo-temp patch cronjob abastevo-monitoring -p '{"spec":{"suspend":true}}'`
  (`false` to resume).
- Re-pin after a release that changes `backend/cmd/ops`, the alerts
  package, the `job_queue` queries or `internal/platform/modulehealth`:
  `kubectl -n abastevo-temp set image cronjob/abastevo-monitoring monitoring=<api image digest>`,
  then run it once by hand.
- Rotate the topic: rebuild the Secret the same way with `kubectl replace -f -`
  (not `apply`, which would copy the data into an annotation) and give the
  owner the new topic.
- `coin_reviews_due` and `coin_visits_waiting` came after the first
  provisioning: before the coin program is turned on, re-apply the role script,
  which now also grants the two columns of `coin_visits` and the columns `kind`
  and `attempts` of `job_queue`, and then re-pin the image. In the other order
  the first of them without its grant raises `eval_failed`; they come after the
  older rules, so those keep working.
- `helpdesk_storage_high` came with migration 000450: after it, re-apply the
  role script, which now also grants six columns of `helpdesk_files`, and then
  re-pin the image. It comes after the rules above, so an older login loses only
  it and the ones that follow.
- `sources_unhealthy`, `survey_held` and `source_health_stale` came with migration
  000501. They stand after the rules above and read nothing while their switch is
  off, so re-pin the image at any time, but re-apply the role script before
  [turning them on](source-health.md#turn-it-on).
- `forum_agenda_problems` came without a migration and has no switch: after the
  release that brings it, re-apply the role script, which now also grants four
  columns of `forum_post_schedules` and two of `forum_posts`, and then re-pin the
  image. In the other order `eval_failed` names it, and only it and the rules of
  the modules are lost.
- `modules_broken`, `modules_degraded` and `modules_unwatched` came with
  migration 000540, and `modules_blind` with 000544. They are the last rules and
  have no switch. Keep this order: the migrations of the release, then the role
  script, which now also grants the incidents and the `module`, `signal`, `blind`
  and `looked_at` columns of `module_signals`, then the image. Before 000544 the
  script stops at the column `blind` and grants nothing. With the image before the
  script, `eval_failed` names `modules_broken` (or `modules_blind` for a login of
  000540), and only these rules are lost.
- `fiscal_attention` came with migration 000642 and stands right before
  `forum_agenda_problems`. It reads nothing while its switch is off: re-apply the
  role script, which now also grants `fiscal_health()`, before turning it on.
- After a schema change to `job_queue`, `job_dead_acknowledgements`,
  `org_platform_index`, `coin_visits`, `helpdesk_files`, `source_checks`,
  `forum_post_schedules`, `forum_posts`, `module_incidents` or `module_signals`,
  re-apply the role script before re-pinning the image; `eval_failed` names a missing grant.

## Worker process

The api and the worker are two containers of one pod with one replica, so a
worker that exits also takes the public API out of the Service. The worker
therefore exits only on a signal, on a configuration that cannot work, or when
the schema is not the one it was built for.

- **Job lanes.** Each lane runs one job at a time. Photo checks
  (`verify-evidence`) have their own lane, so a long import or cleanup in the
  general lane never delays a photo, and the general lane never takes a photo
  check. A worker that starts without the photo check handler refuses to start.
  Attachments of help reports (`helpdesk-process`) have a lane too, one file at a
  time, so a screen recording never delays a price photo. The
  [daily check of the sources](source-health.md) (`source-health`) has one because
  a source may answer slowly.
  Contributor erasure (`privacy-erasure`) and account reconciliation
  (`account-erasure-reconcile`) each have a serial lane. An erasure waiting
  on the deleting account cannot occupy the general lane and delay visits
  or rewards. Both use the same durable queue, leases and retry rules.
  Account reconciliation executes the contributor erasure inline. Its
  durable backup becomes eligible at the end of the repair budget so it
  cannot race the first attempt. A completed request replays as a no-op.
  Direct erasure requests and downstream price recomputations stay immediate.
- **Database away.** The start check, the claim, the outcome of a job and the
  schedules are retried after 1 s, doubling to 30 s. Log codes:
  `worker.database-unreachable`, `jobs.queue-unavailable`,
  `jobs.schedule-unavailable`. Work continues by itself when the database
  answers again.
- **One slow step holds nothing.** Each minute has a round: a maintenance step of
  45 seconds at most (the forum agenda and the bounded cleanups), then 30 seconds
  for each try to enqueue the schedules. `jobs.maintenance-slow` says that the
  first limit was reached: what was left waits for the next round. A line in each
  minute means that the cleanups at the end never run, so look for a blocked
  query. A try that ends at its limit is a `jobs.schedule-unavailable`.
- **Database is a standby.** A worker that starts beside a standby writes
  nothing. It logs `worker.database-standby` once, asks again every 10 seconds
  and starts to work after the promotion, without a restart. One whose primary
  turns into a standby while it runs retries as for a database that is away.
- **Schema too old or modified.** The worker refuses to start with
  `database schema is not compatible`. Run the migrations; do not restart it.
- **Leases.** A lease lasts 5 minutes and the running handler renews it every
  100 seconds, so an expired lease means a dead worker and the job is claimed
  again. A job whose worker died on its last attempt runs once more, so that
  its handler can settle what was left. If the worker dies again, the job parks
  as dead with `lease expired on the last attempt`: look for an out-of-memory
  kill or a crash of the worker container at that time.
- **Shutdown.** A rollout interrupts running handlers. The interrupted job goes
  back to the queue at once with its attempt given back; it is not a failure.
  A handler can also postpone its job in the same way while another process
  holds a resource it needs (`jobs.Postpone`).
- **Retries.** A failed job runs again after one minute, except:
  - a photo check (`verify-evidence`) and a help report attachment
    (`helpdesk-process`): 1, 4, 10 and 30 minutes, so a private storage outage of
    half an hour loses no file;
  - an ANP week (`anp-import`): eight attempts over almost seven hours. If they
    all fail, the next daily discovery of the same file queues it again, at
    most twice. Each of those can become a dead job of its own. A week that the
    review holds ends the same way, with [its code](anp-source-drift.md#codes),
    and downloads the file once;
  - a store acknowledgement (`subscription-acknowledge`): up to one hour;
  - a postponed coins visit (`coins-visit`): 1, 5, 15 and 30 minutes, then every
    hour, 24 attempts over almost twenty hours.
- **Lease superseded** (`jobs.lease-superseded`). Another worker claimed the
  job while this one still ran it, for example after a database outage longer
  than a lease. The handler is cancelled, its late outcome is dropped and the
  new owner decides.
- **Job results.** Every job end is one `jobs.finished` line: `job_type`,
  `job_id`, `attempt`, `max_attempts`, `duration_ms`, `result` and, if it
  failed, `error` and `retry_in`. Results: `done`, `retry`, `dead`,
  `postponed` (not a failure, the attempt was given back) and `unstored` (the
  database was away, so the effect may repeat). Scheduled jobs that succeed in
  less than 30 seconds are not logged.
- **Queue wake-ups.** One dedicated worker connection listens for committed
  work by hashed job kind. A signal is a hint. The database claim and lease
  still decide who may run a job. Each idle dispatcher polls after 1, 2, 4
  and then 8 seconds, including for scheduled work and lost notifications.
  Reconnection wakes all lanes once. A job held for memory returns to the
  queue after 15 seconds with its attempt restored. Check queue age, resident
  use, memory limit and restarts together if the same job keeps waiting.
- **Portal refresh.** `portal.refresh.started` names the cause (`export`,
  `official`, `serving`, `design` or `no-live-release`), and one
  `portal.refresh.phase` line gives the duration of each of `generate`,
  `verify`, `link`, `switch`, `prune` and `cleanup`. A run that has nothing to
  do, or waits for the quiet hours, writes nothing.
- Error texts in the log are one bounded line; links, addresses, identifiers
  and long numbers are replaced (`jobs.SafeError`). The text as it came, up to
  8 KiB, stays in `job_queue.last_error`.

## Dead-job review

A dead job parks after its attempts; it is never deleted or auto-replayed.
Review through the API container (runtime login, operator identity
required):

```sh
kubectl -n abastevo-temp exec deploy/abastevo-temp-api -c api -- /ops jobs dead
kubectl -n abastevo-temp exec deploy/abastevo-temp-api -c api -- \
  /ops jobs ack-dead --operator <id> --reason "<why it will not be replayed>" <job-uuid>...
```

- `jobs dead` lists unacknowledged dead jobs: id, kind, attempts, created
  time and the flattened, truncated last error. Payloads are not printed.
- Fix the cause first. Replay (`ReplayDead`, audited reason) only a job
  that can now succeed and whose effect is still wanted.
- Otherwise acknowledge it. An acknowledgement (`job_dead_acknowledgements`,
  append-only) records the job, its lease token, kind, reason, operator and
  time; the job row stays dead and replayable. The lease token pins one
  death: a replayed job that dies again counts and pages again.
- A dead company closure (`org.lifecycle.close`) or Data watch
  (`org_data_watch`) has its own checked replay
  ([B-BR-EMP-862..864](../enterprise/contract.md)). `jobs dead` prints the
  company ID of these two kinds in its last column:

  ```sh
  kubectl -n abastevo-temp exec deploy/abastevo-temp-api -c api -- \
    /ops jobs replay-dead --org <uuid> --operator <uuid> --reason cause_fixed <job-uuid>
  ```

  Reasons are `cause_fixed`, `database_fixed` and `config_fixed`. A refusal
  names what no longer holds and changes nothing. A cancelled closure or an
  ended watch is acknowledged instead.
- Always acknowledge a dead `moderation-applied` job. The kind has no handler
  and is no longer enqueued; the decision it names is already complete in
  `moderation_actions`.
- After a rollback, the older worker fails the kinds it does not know as
  `unknown kind`, so they can park as dead and page. Acknowledge
  `coins-sweep`, `account-erasure-survivors`, `alerts-evaluate`,
  `alerts-dispatch`, `org-finding-escalation`, `org-asset-tenure-end`, `org-report-schedule`,
  `org-maintenance-evaluation`,
  `source-health` and `account-export-build`: the scheduled kinds are queued again by the next
  release, and an export request left open reads as `FAILED` after one hour and
  no longer blocks a new one. Keep `coins-visit` and replay it once a worker
  that knows it is back, within 24 hours of the photo, before its receipt is
  deleted.
- Re-running `ack-dead` on an acknowledged death is a no-op (`already
  acknowledged`); a job that is not dead is reported and fails the command.

## Host check (staging)

The evaluator sees only the database. On the same host,
[`abastevo-host-check.timer`](../../infra/deploy/agent/README.md#host-check)
checks every 10 minutes what lives outside it: online `discard` on `/`,
`fstrim.timer`, enabled timers that will never fire again, failed `abastevo-*`/`k3s*`
units, UID 1000 for the monthly updater, available RAM, I/O pressure, free
disk, the freshness of the registry, monitoring and daily backup CronJobs,
the newest verified daily backup and the last off-host pull. It also watches what
users feel: a refused release (`release_rejected`), containers that die or cannot
serve (`pod_unhealthy`), the share of 5xx answers since the last run
(`api_errors`), the readers that the API turns away
(`readers_refused`), the host's Caddy (`edge_down`) and the public site through DNS
and Cloudflare (`public_site_down`). It pushes to the same ntfy topic, so it also
notices when this evaluator stops (`monitoring_stale`).

`api_errors` counts a 503 that the API answers to protect itself as an error.
Refusals with 429 fall into the class `4xx` together with ordinary client
mistakes, so `readers_refused` reads `http_refused_total` instead. It warns when,
since the last run, one cause and kind reached its minimum: 20 for `busy` (503,
the [room](edge-cache.md#rooms-for-anonymous-reads) of that kind is full) or 500
for `client` (429, an address over its allowance, which one address alone can
cause). Set `HOST_CHECK_MIN_BUSY_REFUSALS` or `HOST_CHECK_MIN_CLIENT_REFUSALS`
in a drop-in of the service to change them. A new pod or a restarted container
counts from zero, and the first run of a new installation only remembers.

- `busy`: look at `public_cache_reads_total`, `db_pool_wait_seconds_total` and
  `http.slow` before any room or pool is made larger.
- `client`: one reader, or many behind one carrier address. It needs no action
  while the site answers the others.
- `client/accounts` is the exception: it counts sign-in, recovery, session and
  e-mail code requests, not reading. Repeated attempts from one address can be
  an attack on accounts: look for the source and read the account logs.

A release does not install the host check. After a change to
`host-check.py`, [copy it to each server by hand](../../infra/deploy/agent/README.md#install-and-rbac).

## Outside check

[`uptime.yml`](../../.github/workflows/uptime.yml) asks the public site and
`/health/ready` every 15 minutes from a GitHub runner, with an address that no
cache can answer, and fails after three bad attempts. The two servers also watch
[each other and the public site](../../infra/deploy/agent/README.md#with-two-servers)
every ten minutes; this check is the only one left when both are away. It uses
no secret and has no rights in the repository. GitHub sends the failure by e-mail or app to
the person who last changed the schedule, by that person's notification
settings ("Actions", failed workflows). Run it by hand from the Actions page.

Its limits:

- GitHub drops most scheduled runs: 2 of about 44 ran in the first eleven hours.
  An outage may take hours to show here, so do not rely on it alone.
- One notice per failed run, no "resolved" notice, and not in the ntfy topic.
- GitHub switches the schedule off after 60 days without a commit.

A dedicated uptime service (an owner account) would ask every minute from
several countries, tell the end of an outage and post to the ntfy topic. Give it
`https://abastevo.com.br/health/ready` and the text `"status":"ready"`.

## Known gaps
- The evaluator and the host check of one server run on it. When that server is
  down, the host check of the other one tells it within about 15 minutes; a real
  outage has not proven this yet. When both are down, only the
  [outside check](#outside-check) is left.

## Label leak response

If a personal label is ever observed in exposition: disable the
offending collector (empty `ANPFUEL_METRICS_ADDR` stops everything),
purge the collector series, fix the label source with a regression
test, and adjust alerts to code-based signals without hiding the
underlying failure. Roll back the insecure deployment first if the
leak reached shared storage.
