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
http_refused_total{cause,kind}
public_cache_reads_total{outcome}
db_up db_pool_acquired db_pool_idle db_pool_max
db_pool_waits_total db_pool_wait_seconds_total db_pool_canceled_waits_total
jobs_queued jobs_dead jobs_oldest_queued_seconds
metrics_dropped_total
```

- Label policy: methods from a fixed verb set (`OTHER` folds the
  rest), classes `2xx/4xx/5xx/other`, routes from registered
  templates plus `unmatched`. Contributor, station and observation
  IDs cannot become label values (pinned by unit test); per-metric
  series cap 512 drops runaways loudly via `metrics_dropped_total`.
- `http_refused_total` counts answers given before any work: `cause="busy"` is
  a full [room](edge-cache.md#rooms-for-anonymous-reads) (`503`) and
  `cause="client"` an address without allowance (`429`). `outcome` of a
  cacheable read is `hit`, `joined` (waited for a running read) or `miss`.
- `db_pool_waits_total` also counts a request that opened a new connection
  itself, so a few after a quiet time are normal; a growing
  `db_pool_wait_seconds_total` means that requests queue for the database.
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
| `http.slow` | warning | `method route status duration_ms` | A request took longer than 1 s. Live streams and requests that carry a file are left out |
| `http.panic` | error | `method route cause frames` | A handler crashed: the Go type of the cause and the first functions of this repository, with file and line. The value is never logged |

A crash after the first byte of the answer cuts the connection, so half an
answer never looks complete. An aborted copy from the storage is a cut
connection, not a crash.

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
| `jobs_stuck` | warning | oldest queued older than 5 min | Check worker liveness and slow handlers; lease expiry reclaims crashed work; scale or tune before queue delay exceeds 30 s |
| `pilots_waiting` | warning | companies that asked for the pilot in the last 14 days and are not approved (`waiting=N`) | Open "Empresas" in the administration panel, confirm the company and approve it; `ops enterprise pending` prints the same list. Reminds once a day |
| `backup_stale` | critical | newest manifest older than 26 h | Repair the backup pipeline and key custody before accepting production writes; repeat the restore drill |
| `eval_failed` | critical | a check could not run (`code=check_failed rule=<name>`) | Read the evaluator log for the raw error (grants, schema, connectivity); the named rule and the rules after it are unknown, never green |

A check error stops the evaluation at that rule and raises `eval_failed`;
when `db_down` fires, the database rules after it are skipped without
`eval_failed`. A one-shot run with `--state` keeps a ledger file, so
scheduled runs notify a rule when it starts firing, when the `jobs_dead`
or `pilots_waiting` count changes, again every `--repeat` (default 4 h) while it keeps firing,
and once with a resolved notice when it stops. Without `--state`, a
15-minute cooldown lives in the process only.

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
  relays such as ntfy display. A non-2xx answer fails the run; the notice
  is not recorded in the ledger, so the next run sends it again.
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
| Read-only login `abastevo_monitoring` | [`infra/db/monitoring-role.sql`](../../infra/db/monitoring-role.sql): `SELECT` on `job_queue (id, status, lease_token, created_at)` and `job_dead_acknowledgements (job_id, lease_token)` and `org_platform_index (state, pilot, approved, requested_at)` only, `default_transaction_read_only` |
| Secret `abastevo-monitoring` | `ANPFUEL_DATABASE_URL` (that login), `ANPFUEL_MONITORING_WEBHOOK` (the topic URL); nothing else, never in Git |
| Ledger | host directory `/var/lib/abastevo-monitoring` (owner 65532, mode 700), mounted at `/state` |
| Image | `MONITORING_IMAGE`: the API image digest live when provisioned; the deploy agent does not patch it |

Provisioning, once, as root on the host after the release with migration
000332 is deployed (`NS=abastevo-temp`, `DBPOD` the database pod, owner user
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
  package or the `job_queue` queries:
  `kubectl -n abastevo-temp set image cronjob/abastevo-monitoring monitoring=<api image digest>`,
  then run it once by hand.
- Rotate the topic: rebuild the Secret the same way with `kubectl replace -f -`
  (not `apply`, which would copy the data into an annotation) and give the
  owner the new topic.
- After a schema change to `job_queue`, `job_dead_acknowledgements` or
  `org_platform_index`, re-apply the role script before re-pinning the image;
  `eval_failed` names a missing grant.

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
- Always acknowledge a dead `moderation-applied` job. The kind has no handler
  and is no longer enqueued; the decision it names is already complete in
  `moderation_actions`.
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
(`api_errors`), the host's Caddy (`edge_down`) and the public site through DNS
and Cloudflare (`public_site_down`). It pushes to the same ntfy topic, so it also
notices when this evaluator stops (`monitoring_stale`).

`api_errors` counts a 503 that the API answers to protect itself as an error.
Refusals with 429 fall into the class `4xx` together with ordinary client
mistakes, so the check cannot tell them apart.

## Outside check

[`uptime.yml`](../../.github/workflows/uptime.yml) asks the public site and
`/health/ready` every 15 minutes from a GitHub runner, with an address that no
cache can answer, and fails after three bad attempts. It is the only check that
notices a dead VPS, network, DNS record or certificate. It uses no secret and
has no rights in the repository. GitHub sends the failure by e-mail or app to
the person who last changed the schedule, by that person's notification
settings ("Actions", failed workflows). Run it by hand from the Actions page.

Its limits:

- GitHub starts scheduled runs late or drops some, so an outage may take from
  one minute to about an hour to show, and a short one stays unseen.
- One notice per failed run, no "resolved" notice, and not in the ntfy topic.
- GitHub switches the schedule off after 60 days without a commit.

A dedicated uptime service (an owner account) would ask every minute from
several countries, tell the end of an outage and post to the ntfy topic. Give it
`https://abastevo.com.br/health/ready` and the text `"status":"ready"`.

## Known gaps
- `enterprise-portal-refresh` jobs that lose the refresh lock
  (`ErrRefreshBusy`) still end dead; each pages. Acknowledge one after the
  next scheduled refresh succeeded.
- The evaluator and the host check watch each other only on the same host:
  if the whole VPS is down, only the [outside check](#outside-check) tells it.

## Label leak response

If a personal label is ever observed in exposition: disable the
offending collector (empty `ANPFUEL_METRICS_ADDR` stops everything),
purge the collector series, fix the label source with a regression
test, and adjust alerts to code-based signals without hiding the
underlying failure. Roll back the insecure deployment first if the
leak reached shared storage.
