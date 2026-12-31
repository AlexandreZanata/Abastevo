# Staging deploy agent

Pull-based deployer for staging. A systemd timer on the staging host (VPS
72.60.147.2, k3s namespace `abastevo-temp`, https://abastevo.com.br) runs it
every four minutes; it is the only path by which a release reaches staging.
It deploys only what `release-staging` signed after every `main` workflow
passed. Production is out of scope.

## What a run does

Verification and plan (every mode):

1. Fetch the signed `abastevo-release:staging` OCI artifact (or `sha-<commit>`).
2. Verify the manifest digest and the Sigstore keyless signature against the
   exact `release-staging.yml@refs/heads/main` identity and GitHub OIDC issuer.
3. Validate the `abastevo-release-manifest-v1` schema; check through the
   anonymous GitHub compare API that the commit is reachable from `main` and
   descends from the deployed commit. Positive answers are remembered in
   `github-verified.json`, so a run for an already verified commit makes no
   GitHub request (see [GitHub API quota](#github-api-quota)).
4. Compare with `current.json` and write a mode-600 plan receipt
   (`abastevo-deploy-plan-v1`; `action` is `no-change` when nothing differs).
   Plan receipts leave after 14 days; deploy, failure and baseline receipts stay.

Apply (`ABASTEVO_APPLY=1`), in fixed order:

1. Schema floor gate: refuse without a baseline, when the running floor is
   above the database, or when the target `schema_min_supported` is above the
   current floor (a contract change is never automatic).
2. Verified backup Job (`pg_dump -Fc`, `pg_restore --list`, encrypted to the
   [public key](../../../docs/operations/backup.md#encryption) of the ConfigMap
   `abastevo-backup-key`, SHA-256 re-checked on the host). Without the key the
   release stops here.
3. Migration Job with the signed `migrate` image (`backoffLimit: 0`). The
   cluster ends every agent Job 15 s before `ABASTEVO_JOB_TIMEOUT`, so none goes
   on after its release was refused; a Job that fails is noticed at once.
4. One `kubectl set image` for the `api` and `worker` containers, then
   `rollout status`.
5. Smoke: `/health/ready`, `/`, `/consultar/`, one station read and the search
   index that the served `/consultar/` page names. Every address carries its own
   query, so an edge cache cannot answer for the release under test.
6. Extract the signed landing layer to `releases/<sha>`, copy the fingerprinted
   files of the old and new landing (CSS, JS, JSON, pictures, fonts) to
   `retained-assets/assets/`, and switch the relative `current` symlink
   atomically (last 5 releases kept); smoke again. Retained files leave
   `ABASTEVO_ASSET_KEEP_DAYS` (30) after the last release that used them.
7. Write `current.json` last, then a `abastevo-deploy-receipt-v1` receipt.

Any failure after the image update runs `rollout undo` and restores the
previous landing; earlier failures leave the cluster untouched. Failed applies
write a failure receipt, and `current.json` changes only on success.
Migrations are never rolled back; the additive window keeps the previous image
valid. Going back after an accepted release is done
[by hand, and only until a date](../../../docs/operations/rollback.md). A cluster call or Job that fails leaves its last three lines in the
journal, with credentials in addresses cut.

Every apply run, also one without a new release, first removes old dumps: the
last `ABASTEVO_BACKUP_KEEP` (20) stay and none past 35 days, except the newest
complete one ([retention](../../../docs/operations/backup.md#staging-host-k3s)).

## Two servers

`ABASTEVO_ROLE` is `primary` (the default: a server alone) or `follower`, the
server whose database is a standby of the other one.

- A follower installs the commit in `ABASTEVO_PRIMARY_STATE`, a copy of the
  `current.json` of the primary that its user can read, and never the moving
  tag. It verifies the signature and `main` itself, makes no backup and runs no
  migration; rollout, landing and rollback are the same. Its smoke leaves out
  the search page and index: only the primary holds generated pages.
- It starts only when its database received every migration of the release and
  its last transaction is under five minutes old. Until then, and while the
  database is away, it logs `waiting for the standby`, rejects nothing and
  tries again on the next run.
- The role must match the database: a primary on a standby and a follower on a
  primary both refuse without rejecting the release. A promotion changes this
  one line on each server; `ABASTEVO_BACKUP_DIR` is set on both for that day.
- A contract release needs its `baseline` on both servers. The IndexNow timer
  runs on the primary only.
- The public name can be answered by the other server, so each smoke asks its
  own: `ABASTEVO_SMOKE_BASE_URL=http://127.0.0.1:8081`, the local site of the
  host Caddy. No other setting of the agent names a public address of the site.

## Commands

```sh
abastevo-deploy-agent                          # plan (and apply when ABASTEVO_APPLY=1)
abastevo-deploy-agent plan --recheck <sha>     # retry a latched failed commit after fixing it
abastevo-deploy-agent baseline --sha <sha> [--floor <NNNNNN>]   # record existing state once
abastevo-deploy-agent release-hold             # clear an operator hold after restoring service
bash /usr/local/lib/abastevo-deploy-agent/status.sh   # read-only status
```

- `baseline` reads the database maximum, the running images, `/health/ready`
  and the landing digest, and writes `current.json` with `baseline: true`. The
  floor comes from the release manifest or `--floor`, never from the database.
- State files in `ABASTEVO_STATE_DIR`: `current.json`, `checked.json` (failed
  commits are latched and skipped), `operator-hold.json` (written after an
  incomplete rollback; all runs refuse until `release-hold`), `inflight.json`
  (an interrupted candidate is converged before newer releases),
  `github-verified.json` (the last 32 positive GitHub ancestry answers; delete
  it to force fresh checks).
- All commands share one non-blocking lock; a busy run prints `Deferred:` and
  exits 0.
- Pause and resume are explicit owner decisions:
  `systemctl disable --now abastevo-deploy-agent.timer` /
  `systemctl enable --now abastevo-deploy-agent.timer`. Disabling the timer does
  not cancel a running apply.

## GitHub API quota

The agent uses GitHub's anonymous REST API, whose limit (60 requests/hour) is
per IP address and shared with every other project on the host. Conditional
requests answered with `304` still count when anonymous. The staging host
splits the quota into 15 requests/hour per project, so the timer runs every
four minutes. Ancestry is immutable on the protected `main`, so only positive
answers are cached: a no-change or latched run spends nothing, and a new
release spends one or two requests once. Refusals and HTTP errors are never
cached. An exhausted quota shows as `GitHub reachability check failed with
HTTP 403` in the journal and clears at the hourly reset.

## Host configuration

Only `/etc/abastevo-deploy/agent.env` (root, mode 600, never committed) and the
kubeconfig it names. Keys:

- Required: `ABASTEVO_NAMESPACE`, `ABASTEVO_API_DEPLOYMENT`,
  `ABASTEVO_WORKER_DEPLOYMENT` (may equal the API deployment),
  `ABASTEVO_MIGRATE_JOB`, `ABASTEVO_LANDING_ROOT`, `ABASTEVO_BACKUP_DIR`,
  `ABASTEVO_RECEIPT_DIR`.
- Apply: `ABASTEVO_APPLY`, `ABASTEVO_SMOKE_BASE_URL`, `KUBECONFIG`.
- [Two servers](#two-servers): `ABASTEVO_ROLE`, `ABASTEVO_PRIMARY_STATE`.
- Optional: `ABASTEVO_STATE_DIR`, `ABASTEVO_GITHUB_REPOSITORY`,
  `ABASTEVO_GITHUB_API`, `ABASTEVO_WORKFLOW_PATH`,
  `ABASTEVO_MANIFEST_REPOSITORY`, `ABASTEVO_MANIFEST_TAG`,
  `ABASTEVO_API_CONTAINER`, `ABASTEVO_WORKER_CONTAINER`, `ABASTEVO_DB_SECRET`,
  `ABASTEVO_DB_IMAGE`, `ABASTEVO_ROLLOUT_TIMEOUT`, `ABASTEVO_JOB_TIMEOUT`,
  `ABASTEVO_SMOKE_TIMEOUT`, `ABASTEVO_BACKUP_KEEP`, `ABASTEVO_LANDING_KEEP`,
  `ABASTEVO_ASSET_KEEP_DAYS`,
  `ABASTEVO_ALLOW_SURGE`, `ABASTEVO_SURGE_RESOURCE_QUOTA`,
  `ABASTEVO_SURGE_CPU_MILLI`, `ABASTEVO_SURGE_WAIT`, `ABASTEVO_SURGE_INTERVAL`,
  `ABASTEVO_DRAIN_TIMEOUT`, `ABASTEVO_KUBECTL`, `ABASTEVO_LIBDIR`,
  `ABASTEVO_LOCK_FILE`, `ABASTEVO_FAILURE_HOOK`.

Defaults are at the top of `abastevo-deploy-agent`. Surge is off by default;
`ABASTEVO_ALLOW_SURGE=1` starts the new API pod before the old one stops, so a
release has no API gap. It needs independent photo storage and quota for one
extra pod, and refuses rather than falling back. Quota held by a cron job is
waited for (`ABASTEVO_SURGE_WAIT`, 240 s); a refusal rejects the release until
`plan --recheck <sha>`. The smoke check runs only after the replaced pod left
(`ABASTEVO_DRAIN_TIMEOUT`, 90 s), because a draining pod still answers and
would be tested in place of the new one. `ABASTEVO_FAILURE_HOOK`
names a root/service-owned executable that receives only result, SHA and stage
on stdin (10 s bound). No GHCR credential or GitHub token is used.

Host tools: `cosign` v3.1.x, `oras` v1.3.x, `curl`, `jq`, `flock`, `tar`,
`sha256sum`, Python 3, and `kubectl` for apply.

## Install and RBAC

Files: `abastevo-deploy-agent` → `/usr/local/bin/`; `apply.sh`, `baseline.sh`,
`safety.sh`, `status.sh`, `surge-capacity.py`, `indexnow.py`, `host-check.py` and
`runtime/k8s.sh` → `/usr/local/lib/abastevo-deploy-agent/`. Install the
`abastevo-deploy-agent`, `abastevo-indexnow` and `abastevo-host-check` services
and timers from `systemd/` into `/etc/systemd/system/`. Change a timer's
interval in its unit file: an empty `OnUnitActiveSec=` in a drop-in clears
`OnBootSec=` as well, and the timer never fires again after a reboot.
The service runs as the `abastevo-deploy` system user with
`ProtectSystem=strict`, `NoNewPrivileges=yes` and a 20-minute bound; a drop-in
adds `ReadWritePaths=` for the landing and backup roots. Upgrade an active host
by staging a complete versioned bundle and switching it under the service lock;
never install partial libraries while a run can source them.

The host check is also installed by hand: a merge does not change it. On each
server, as root, from a checkout of the released commit:

```sh
install -m 0755 infra/deploy/agent/host-check.py /usr/local/lib/abastevo-deploy-agent/host-check.py
systemctl start abastevo-host-check.service
journalctl -u abastevo-host-check.service -n 5
```

`infra/k8s/staging/rbac/deploy-agent-rbac.yaml` grants the agent's
ServiceAccount only: Deployments get/list/watch/patch, ReplicaSets read, Jobs
create/get/list/watch/delete, Pods and pod logs read, ResourceQuotas read. No
Secrets, ConfigMaps, Services, exec or cluster scope. Create the kubeconfig
without printing the token:

```sh
ABASTEVO_NAMESPACE=abastevo-temp ABASTEVO_SERVICE_ACCOUNT=abastevo-deploy-agent \
ABASTEVO_KUBECONFIG_OUT=/etc/abastevo-deploy/kubeconfig \
bash infra/deploy/agent/kubeconfig-from-serviceaccount.sh
```

The optional IndexNow timer submits changes from the public sitemaps every
30 minutes. It is off by default and runs independently of deploys. The owner
installs `indexnow.py` and both IndexNow units at the paths above, then sets
`ABASTEVO_INDEXNOW_KEY` and `ABASTEVO_INDEXNOW_ENABLED=1` in `agent.env` once the key
file is served. Reload systemd and enable the timer with
`systemctl enable --now abastevo-indexnow.timer`. Set `ABASTEVO_INDEXNOW_ENABLED=0`
to disable requests. The [IndexNow runbook](../../../docs/operations/deploy-agent.md#indexnow-submitter)
lists all environment variables and the timer commands.

## Host check

`abastevo-host-check.timer` runs `host-check.py` as root every 10 minutes
(read-only apart from its ledger in `/var/lib/abastevo-host-check`, which also
keeps the last API counters). It pushes
to the operator's ntfy topic (`/etc/abastevo-monitoring/ntfy-topic`, never in
Git) when a rule starts firing, when what fires changes (for example another
unit fails), every 4 hours while it keeps firing, and once when it resolves.

| Rule | Severity | Fires when |
|---|---|---|
| `root_discard` | critical | `/` is mounted, or listed in `/etc/fstab`, with online `discard` |
| `fstrim_off` | warning | `fstrim.timer` is not enabled and active |
| `timer_stalled` | critical | an enabled `abastevo-*.timer` is inactive or `elapsed` (will never fire again); `running` while its service runs is healthy |
| `units_failed` | critical | an `abastevo-*` or `k3s*` unit is failed |
| `sync_user_missing` | critical | `abastevo-rfb-refresh.service` is installed and UID 1000 is missing |
| `memory_low` | warning | available RAM below 15% |
| `io_pressure` | warning | `/proc/pressure/io` full avg300 above 10% |
| `disk_low` | warning | root has under 60 GiB free (the registry sync needs 50 GiB) |
| `registry_sync_stale` | warning | CronJob `abastevo-registry-sync` missing, suspended or no success for 30 h |
| `monitoring_stale` | critical | CronJob `abastevo-monitoring` missing, suspended or no completed evaluation for 20 min, or none of its notices could be delivered (age of its ledger: the evaluator exits 1 while an alert fires, so job success is no signal) |
| `backup_job_stale` | critical | CronJob `abastevo-daily-backup` missing, suspended or no success for 26 h; a missing [backup key](../../../docs/operations/backup.md#encryption) ends the job in error |
| `backup_stale` | critical | no verified `daily-*` copy younger than 26 h in `/opt/abastevo-temp/backups/daily` |
| `offsite_stale` | warning | `.offsite-pulled` in that directory exists and is older than 72 h (the [off-host pull](../../../docs/operations/backup.md#off-host-copy) stopped) |
| `release_rejected` | critical | the newest release was refused and the older one keeps running (`checked.json` against `current.json`); names the stage |
| `deploy_hold` | critical | an incomplete rollback holds every release |
| `pod_unhealthy` | critical | a service container ended in the last 12 min (a kill by the liveness probe ends with code 0), cannot start (`CrashLoopBackOff`, image or config errors), or its pod is not ready for 5 min; Job pods are left out |
| `api_errors` | warning, critical from 50% | at least 20 API answers and 5% of all since the last run are 5xx (health probes left out); names the worst route. Read from the pod's private metrics through a port-forward |
| `readers_refused` | warning | since the last run the API refused at least 20 requests of one kind because its room was full (503), or 500 because addresses passed their allowance (429); names each cause and kind. Same private metrics as `api_errors` |
| `edge_down` | critical | the host's `caddy.service` is not active |
| `cdn_ranges` | critical, warning for a range too many | `/etc/caddy/cloudflare-ranges.caddy` lacks a range of Cloudflare's published list, or trusts one that is not on it; also a warning when that list could not be read for three days. The list is read once a day. Change the file in the repository, install it on both servers and reload Caddy |
| `public_site_down` | critical | `https://abastevo.com.br/` or its `/health/ready` gives no 200 in three attempts 20 s apart, through DNS and Cloudflare |
| `peer_down` | critical on the follower, warning on the primary | the other server gives no 200 at `HOST_CHECK_PEER_URL` in three attempts |
| `replica_missing` | critical | primary: the follower stopped copying the database for 10 min, is that late, lost its slot, or this database is a standby |
| `standby_lag` | warning over 1 min, critical over 10 min | follower: age of the last transaction that its database applied; also critical when that database is not a standby |
| `sync_stale` | warning | follower: the last good run in `/var/lib/abastevo-sync/state.json` is older than 30 min, or there is none |
| `release_behind` | warning | follower: it does not run the release that the primary installed over 30 min ago |
| `check_failed` | critical | a check could not run (named in the notice); it is unknown, never green |

### With two servers

Both servers run the check and watch each other, because a server that died
tells nobody. The role is the `ABASTEVO_ROLE` line of the agent's `agent.env`,
so a promotion changes it once for both programs. A follower leaves out the
CronJob and backup rules: its schedules are suspended. Three settings, none of
them set on a server alone, go into a drop-in of the service and stay the same
when the roles change:

- `HOST_CHECK_SERVER`: short label in the title of every notice, never the host
  name or an address;
- `HOST_CHECK_PEER_URL`: `/health/ready` of the other server through the link;
- `HOST_CHECK_REPLICA_SLOT`: replication slot of the other server, used while
  this one is the primary.

Thresholds are `HOST_CHECK_*` variables in `host-check.py` (set them in a
service drop-in). The unit fails only when a notice could not be sent or the
ledger could not be written; findings themselves keep it green. Run it by
hand with `systemctl start abastevo-host-check.service` and read
`journalctl -u abastevo-host-check.service -n 5`.

## Tests

```sh
make test-deploy-agent      # agent, status, surge capacity, IndexNow, host check and rollout-probe harnesses
cd backend && go test -tags=integration -count=1 ./cmd/worker -run TestOverlappingWorkersDoNotDuplicateEffects
```

The IndexNow tests use a loopback HTTP server. The deploy harness stubs `oras`, `cosign`, `curl`, `kubectl`, `docker`, `helm` and
`systemctl`, makes no network request and writes only to a temporary
directory. The Go test (disposable PostGIS) proves two overlapping workers
never duplicate a job effect.

## Rules

- The agent changes only images, the landing release and its own state.
  Secrets, ConfigMaps, env and manifests are explicit operator changes
  ([k8s/staging](../../k8s/staging/README.md)).
- Never edit `current.json`, receipts or the journal by hand; never baseline or
  recheck over an unfinished `inflight.json`.
- Never put tokens, SSH keys or provider credentials in the host config.

See [operations runbooks](../../../docs/operations/) and
[recovery](../../../docs/operations/recovery.md).
