# Backup operations

Encrypted off-host backup pipeline: daily logical dumps with roles
and extensions manifest, SHA-256 verification, 7 daily + 4 weekly
copies, and a stale-age alarm. Objectives (INFRASTRUCTURE_PLAN):
RPO ≤24 h, RTO ≤4 h; pilot acceptance required.

## Commands

```sh
# Create (writes outbox/anpfuel-<ts>.dump.enc + .sha256.json, prunes old copies)
ANPFUEL_BACKUP_COMPOSE_FILE=infra/compose.staging.yml \
ANPFUEL_BACKUP_DB_USER=... ANPFUEL_BACKUP_DB_NAME=... ANPFUEL_BACKUP_DB_PASSWORD=... \
ANPFUEL_BACKUP_OUTBOX=/srv/anpfuel/backups \
ANPFUEL_BACKUP_PASSPHRASE="$(cat /srv/anpfuel/backup.passphrase)" \
  bash infra/scripts/backup.sh run

# Verify (decrypt + checksums + archive catalog list)
ANPFUEL_BACKUP_PASSPHRASE="$(cat /srv/anpfuel/backup.passphrase)" \
  bash infra/scripts/backup.sh verify /srv/anpfuel/backups/anpfuel-<ts>.dump.enc

# Stale alarm for monitoring (fails past ANPFUEL_BACKUP_MAX_AGE_HOURS, default 26)
ANPFUEL_BACKUP_OUTBOX=/srv/anpfuel/backups bash infra/scripts/backup.sh check-age

# Test the whole pipeline (disposable dev database, nothing provisioned)
make test-backup
```

## Schedule and transport

- Cron daily on the backup host (example `0 3 * * *` invoking `run`
  with the environment above); the stale alarm wires into the
  operator monitoring from P08-T05 (backup age >26 h).
- The outbox syncs off-host via operator transport (rsync/rclone/S3
  with credentials separate from the database): the pipeline writes
  self-contained artifacts, transport only moves bytes.
- Retention pruning runs inside every `run`: newest 7 daily copies
  plus newest 4 Sunday copies survive; anything older than 35 days
  drops regardless (backup horizon).

## Staging host (k3s)

The staging VPS does not run `backup.sh`. Two pipelines keep copies on the
host's own disk:

- **Daily:** CronJob [`abastevo-daily-backup`](../../infra/k8s/staging/daily-backup-cronjob.yaml)
  runs at 02:37 America/Cuiaba, before the registry sync. It writes
  `pg_dump -Fc` of the database (owner DSN) and a tar of the private media
  hostPath, both without [short-lived data](#short-lived-data) and
  [help report attachments](#help-report-attachments) once the live CronJob is
  [up to date](#update-the-live-backup-files), into `/opt/abastevo-temp/backups/daily/.partial-<ts>`, checks the
  dump with `pg_restore --list` and the tar with `tar -t`, writes and verifies
  `SHA256SUMS`, and only then renames it to `daily-<ts>`. Retention runs only
  after a verified copy: newest 7 daily, then 4 Sunday copies, nothing past
  35 days; unknown names survive. A failed run deletes nothing.
- **Before each release:** the deploy agent's verified `pre-<sha>-<ts>.dump`
  in `/opt/abastevo-temp/backups/deploy-agent` (newest 20, 4 GB: a day and a
  half at the busiest release rate so far; `ABASTEVO_BACKUP_KEEP`).

The [host check](../../infra/deploy/agent/README.md#host-check) pages
`backup_stale` when no verified `daily-*` copy is younger than 26 hours,
`backup_job_stale` when the CronJob stops succeeding and `offsite_stale` when
the off-host pull below stops.

Provisioning, once, as root on the host: `install -d -m 0700
/opt/abastevo-temp/backups/daily`, put `BACKUP_DAILY_PATH` and
`PRIVATE_MEDIA_PATH` in a render file outside Git (mode 600), then render and
apply only this manifest ([render](../../infra/k8s/staging/README.md#render-and-compare)) and
run it once with `kubectl -n abastevo-temp create job --from=cronjob/abastevo-daily-backup <name>`.

### Short-lived data

What the service deletes within hours or one day is not kept for 35 days
([privacy plan](../security/security-privacy.md),
[media policy](../security/media-location-policy.md)). No copy has:

- **Files:** every prefix that `storage-configmap.yaml` expires after one day
  (`q/`, `f/`, `org/`, `claims/`, `training/`, `helpdesk-q/`), and
  `.minio.sys/tmp`, where the storage parks a deleted object until it purges it.
  A new prefix with an expiry needs its `--exclude` in the daily tar;
  `test-manifests.py` fails without it. `driver-photos/` never expires and stays.
- **Rows:** the data of `account_export_chunks`, `identity_challenges`,
  `identity_rate_windows`, `account_email_codes` and `helpdesk_web_codes`, in
  the daily dump, the dump before a release and `backup.sh`. The empty tables are
  in the dump and no foreign key points to them. `admin_sessions` stays, because
  the audit names it.

After a restore, the price photos and station request documents of the last day
are gone, and the expiry of [recovery.md](recovery.md) closes their rows. A code
or a challenge must be asked for again and the hourly limits start at zero. A
storage started from the tar creates `.minio.sys/tmp` again.

### Update the live backup files

A release changes images, not manifests or scripts, so a change of these files
reaches a server only by hand. As root, from a checkout of the released commit,
on **both** servers:

1. Install the agent's adapter, under its lock:
   `flock /var/lib/abastevo-deploy/agent.lock install -m 0644 infra/deploy/agent/runtime/k8s.sh /usr/local/lib/abastevo-deploy-agent/runtime/k8s.sh`
2. Render `daily-backup-cronjob.yaml` alone
   ([render](../../infra/k8s/staging/README.md#render-and-compare)) into
   `daily-backup.yaml` and apply it. The manifest says `"suspend": false`, but
   the CronJobs of a [follower](two-servers.md) stay suspended, so on the
   follower change the rendered file first, then apply and check:

   ```sh
   sed -i 's/"suspend": false/"suspend": true/' daily-backup.yaml
   kubectl apply -f daily-backup.yaml
   kubectl -n abastevo-temp get cronjob abastevo-daily-backup -o jsonpath='{.spec.suspend}'  # true
   ```

3. Check both; each must print a number above zero:

   ```sh
   kubectl -n abastevo-temp get cronjob abastevo-daily-backup -o yaml | grep -c identity_challenges
   grep -c identity_challenges /usr/local/lib/abastevo-deploy-agent/runtime/k8s.sh
   ```

4. On the primary, make one copy now and look inside. The last command must
   print nothing:

   ```sh
   kubectl -n abastevo-temp create job --from=cronjob/abastevo-daily-backup backup-check
   kubectl -n abastevo-temp wait --for=condition=complete --timeout=1800s job/backup-check
   cd "$(ls -d /opt/abastevo-temp/backups/daily/daily-* | tail -n 1)"
   tar -tf media.tar | grep -E '^\./([^/]+/(q|f|org|claims|training|helpdesk|helpdesk-q)|\.minio\.sys/tmp)/'
   ```

   Then delete the job: `kubectl -n abastevo-temp delete job backup-check`.

Copies made before this change still hold what was in the storage on their day.
They leave within 35 days on both servers and on the operator machine. Do not
edit a `media.tar`: `SHA256SUMS` would no longer match.

### Help report attachments

Attachments of help reports leave after 30 days (B-BR-HELP-10), so no copy keeps
them: the daily tar and the [follower](two-servers.md) leave out the storage
prefixes `helpdesk/` and `helpdesk-q/`. After a restore or a change of the
primary, a report keeps its text and its attachments answer "not found".

### Before turning help reports on

A release changes images, not manifests or scripts. The help reports ship off:
until `ANPFUEL_HELPDESK_ENABLED=true`, every route answers 503 and nothing is
received. After the release and its migration, on both servers, do these in
order and set the switch last:

1. Bring the [live backup files](#update-the-live-backup-files) up to date,
   keeping the follower's CronJob suspended.
2. Render and apply `storage-configmap.yaml`, then restart
   `deploy/abastevo-temp-storage`: the start script installs the one-day expiry
   of `helpdesk-q/`.
3. Install the new `replica.sh` and `sync.sh` ([two servers](two-servers.md)).
   They leave the attachments behind, and remove those that an older script had
   copied to the follower.
4. Re-apply the [monitoring role](monitoring.md#scheduled-evaluator-staging) and
   pin the evaluator to the released image.
5. Holding the deploy agent's lock, as in
   [enterprise activation](enterprise-activation.md), give API and worker the
   storage's own address. The host edge takes 2 MB on the public storage path,
   so without it no recording over 2 MB can be stored:

   ```sh
   kubectl -n abastevo-temp set env deployment/abastevo-temp-api -c '*' \
     ANPFUEL_R2_INTERNAL_ENDPOINT=http://abastevo-temp-storage:9000
   ```

6. Turn the reports on, and record the switch in `api-deployment.yaml` and
   `test-manifests.py`. `replica.sh settings` compares it between the servers:

   ```sh
   kubectl -n abastevo-temp set env deployment/abastevo-temp-api -c api \
     ANPFUEL_HELPDESK_ENABLED=true
   ```

7. Smoke test from a phone, on the primary: report a problem with a picture and
   a screen recording **larger than 5 MB**; both must become ready. Open them in
   the app and on the computer page, answer from the panel, see the notice and
   close the report. If the recording is refused or stays in processing, set the
   switch back to `false` and read the worker's log.

Turning the switch off stops every route and keeps the reports; retention goes
on in the worker.

### Before turning the account export on

Before setting `ANPFUEL_ACCOUNT_EXPORT_ENABLED=true`, bring the
[live backup files](#update-the-live-backup-files) up to date on both servers,
so that no dump keeps `account_export_chunks`. The dump flag works on a database
without that table, so this can be done at any time.

Restore a daily copy: `sha256sum --check SHA256SUMS` in its directory, then
`pg_restore` `db.dump` into an isolated database first
([recovery.md](recovery.md)); untar `media.tar` into an empty private-media
directory while the storage pod is stopped (it is a single writer).

A copy taken before migration 000328 leaves `quality_sanction_events` empty:
two of its functions name another function without its schema, and `pg_restore`
runs with an empty `search_path`. Load that table afterwards with
`pg_restore --data-only --disable-triggers -t quality_sanction_events -f - db.dump`,
replacing `set_config('search_path', '', false)` with
`set_config('search_path', 'public', false)`, then add the foreign key that failed.

These copies share the VPS disk: they cover a bad migration, a deleted row
or a corrupted volume, not the loss of the VPS.

### Off-host copy

An operator machine with SSH access to the VPS pulls the newest verified
copy every morning with
[`pull-daily-backup.sh`](../../infra/deploy/offsite-backup/pull-daily-backup.sh)
(user systemd timer, 09:00 local time, catches up after the machine was off).
It streams `daily-<ts>` over SSH into a local `.partial-*` directory, checks
`SHA256SUMS` before the copy counts, then touches
`/opt/abastevo-temp/backups/daily/.offsite-pulled` on the VPS and prunes
local copies with the same 7 daily / 4 Sunday / 35-day policy. A failed pull
deletes nothing and leaves the marker alone. Once the marker exists, the host
check pages `offsite_stale` when no pull has succeeded for 72 hours.

Set up, once, as the operator on that machine:

```sh
install -D -m 755 infra/deploy/offsite-backup/pull-daily-backup.sh ~/.local/lib/abastevo/pull-daily-backup.sh
install -D -m 644 infra/deploy/offsite-backup/abastevo-pull-backup.service infra/deploy/offsite-backup/abastevo-pull-backup.timer -t ~/.config/systemd/user/
systemctl --user daemon-reload
systemctl --user start abastevo-pull-backup.service    # first pull, watch it succeed
systemctl --user enable --now abastevo-pull-backup.timer
```

Copies land in `~/.local/share/abastevo/vps-backups` (about 2.5 GB at full
retention). They hold personal data: the home directory must be on an
encrypted disk of a machine only the operator uses; to put them elsewhere,
set `ABASTEVO_BACKUP_LOCAL` in `~/.config/abastevo/pull-backup.env` (mode 600).
`ABASTEVO_BACKUP_HOST` defaults to the `tupibg-vps` SSH alias, which must
authenticate without an agent prompt (the timer runs unattended).

Restore from a pulled copy exactly as from the VPS: `sha256sum --check
SHA256SUMS` in its directory, then `pg_restore` into an isolated database.

## Credential scope

- Database backup credentials read the database only (dump role);
  they never leave the backup host and never enter Git.
- The encryption passphrase lives outside the VPS (recovery needs
  only the passphrase plus any PostgreSQL 18 + PostGIS host with the
  pinned images). Losing the passphrase loses the backups: no
  backdoor, by design.
- The manifest carries names and hashes only (verified secret-free
  by the harness); it may sit next to the artifact.
- Transport credentials are separate from database credentials, so a
  leaked transport key cannot read the database (and the bytes it
  fetches stay encrypted).

## Recovery linkage

- `ANPFUEL_BACKUP_MANIFEST` in `deploy.sh` points at the newest
  verified manifest: no release rolls out without a fresh backup.
- Restore drills rebuild into an isolated environment, verify
  schema/counts/hashes, sample read paths, rebuild projections,
  reconcile jobs and evidence references, replay the deletion ledger
  and apply retention before traffic (see [recovery.md](recovery.md)).
- [Short-lived data](#short-lived-data) is never in a copy: exact GPS and raw
  OCR have no table, and challenges, codes, IP windows and expiring files are
  left out by the backup itself. A restore must reject pending validation whose
  evidence is unavailable instead of fabricating it.
