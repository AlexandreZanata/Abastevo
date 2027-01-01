# Backup operations

Encrypted daily copies with SHA-256 verification, 7 daily + 4 weekly, and a
stale-age alarm. Objectives (INFRASTRUCTURE_PLAN): RPO ≤24 h, RTO ≤4 h; pilot
acceptance required.

**You need data back now: [restore a copy](#restore-a-copy).** The servers use the
CronJob and the deploy agent of [staging host](#staging-host-k3s); `backup.sh`
below is the pipeline of the Compose topology.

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
  Only the user that runs `run` can read them (mode 600), so the transport
  and the stale alarm run as that user.
- Retention pruning runs inside every `run`: newest 7 daily copies
  plus newest 4 Sunday copies survive; anything older than 35 days
  drops regardless (backup horizon).

## Staging host (k3s)

The staging VPS does not run `backup.sh`. Two pipelines keep copies on the
host's own disk:

- **Daily:** CronJob [`abastevo-daily-backup`](../../infra/k8s/staging/daily-backup-cronjob.yaml)
  runs at 02:37 America/Cuiaba, before the registry sync. It writes
  `pg_dump -Fc` of the database (owner DSN) as `db.dump.gpg` and a tar of the
  private media hostPath as `media.tar.gpg` into
  `/opt/abastevo-temp/backups/daily/.partial-<ts>`, writes and verifies
  `SHA256SUMS`, and only then renames it to `daily-<ts>`. Neither has
  [short-lived data](#short-lived-data) or
  [help report attachments](#help-report-attachments). Retention runs only
  after a verified copy: newest 7 daily, then 4 Sunday copies, nothing past
  35 days; unknown names survive. A failed run deletes nothing.
- **Before each release:** the deploy agent's verified `pre-<sha>-<ts>.dump.gpg`
  in `/opt/abastevo-temp/backups/deploy-agent` (newest 20, 4 GB: a day and a
  half at the busiest release rate so far; `ABASTEVO_BACKUP_KEEP`), and nothing
  past 35 days. The agent applies both limits in every run, with or without a
  release. The newest complete one stays at any age, because after a quiet month
  it is the way back from the last release. The dump of an
  [activation](enterprise-activation.md) is beside them, does not count among the
  20 and leaves after 35 days too, but not before the next release while it is
  newer than every other dump. Unknown names survive.

A former primary makes no copies, so its last ones do not all leave by themselves.
The last step of a [planned change](two-servers.md#planned-change-of-the-primary)
deletes them.

Both work like this once the live files are [up to
date](#update-the-live-backup-files), and both [encrypt](#encryption).

The [host check](../../infra/deploy/agent/README.md#host-check) pages
`backup_stale` when no verified `daily-*` copy is younger than 26 hours,
`backup_job_stale` when the CronJob stops succeeding and `offsite_stale` when
the off-host pull below stops.

Provisioning, once, as root on the host: `install -d -m 0700
/opt/abastevo-temp/backups/daily`, put `BACKUP_DAILY_PATH` and
`PRIVATE_MEDIA_PATH` in a render file outside Git (mode 600), then render and
apply only this manifest ([render](../../infra/k8s/staging/README.md#render-and-compare)) and
run it once with `kubectl -n abastevo-temp create job --from=cronjob/abastevo-daily-backup <name>`.
Install the [key](#install-the-key) first.

### Encryption

Each copy is encrypted with gpg to a public key. The private half exists only with
the owner, protected by a password, so **nothing on a server or on the operator
machine can open a copy**, and the job cannot open what it wrote either.

- `pg_restore --list` and `tar -t` read the same stream that gpg encrypts. No
  readable copy is ever written to a disk, so a job that fails or is killed
  leaves none. A copy counts only when check and encryption both succeeded; the
  checksums are of the encrypted files.
- The public half is in the ConfigMap `abastevo-backup-key`, file
  `backup-public.asc`, installed by hand on both servers and not in Git.
- **Without a usable key no copy is made.** The daily job ends in error with
  `backup refused: ConfigMap abastevo-backup-key has no usable public key`, and
  the host check pages `backup_job_stale` and `backup_stale`. A release is refused
  at stage `backup`, before the migration, with the same line in the agent's
  journal: install the key, then `abastevo-deploy-agent plan --recheck <sha>`.
- **Losing the private half or its password loses the copies**, by design. The
  owner keeps the two in different places, outside the servers.

Copies of before the encryption (`db.dump`, `media.tar`, `pre-*.dump`) stay valid
and readable, and leave by the same retention.

### Install the key

The owner makes the pair once, on their own computer, with gpg 2.4 or newer and no
expiry date, writes the fingerprint down, and hands over the public half only. As
root, on **both** servers, with that file:

```sh
grep -c 'BEGIN PGP PUBLIC KEY BLOCK' backup-public.asc   # 1
grep -c 'PRIVATE KEY' backup-public.asc                  # 0: the private half never goes to a server
gpg --show-keys --with-fingerprint backup-public.asc     # the owner's fingerprint, one line with [E], no "expires"
kubectl -n abastevo-temp create configmap abastevo-backup-key --from-file=backup-public.asc
kubectl -n abastevo-temp get configmap abastevo-backup-key -o jsonpath='{.data.backup-public\.asc}' | gpg --show-keys --with-fingerprint
```

Compare the whole fingerprint of the last command with the owner's, on both servers.

To change the key, or after a loss, delete the ConfigMap and create it again with
the new public half on both servers on the same day, then make a daily copy. The
owner keeps the old private half until the last copy made for it is gone: after 35
days and a release with the new key. To see for which key a copy was made, compare
the `keyid` of `gpg --list-packets db.dump.gpg` with the `[E]` line of
`gpg --show-keys --keyid-format long backup-public.asc`.

### Short-lived data

Files and rows that live hours or one day are left out, so that a copy does not
keep them for 35 days ([privacy plan](../security/security-privacy.md),
[media policy](../security/media-location-policy.md)). No copy has:

- **Files:** every prefix that `storage-configmap.yaml` expires after one day
  (`q/`, `f/`, `org/`, `claims/`, `training/`, `helpdesk-q/`), and
  `.minio.sys/tmp`, where the storage parks a deleted object until it purges it.
  A new prefix with an expiry needs its `--exclude` in the daily tar;
  `test-manifests.py` fails without it. `driver-photos/` and `fiscal/`
  never expire and stay.
- **Rows:** the data of `account_export_chunks`, `identity_challenges`,
  `identity_rate_windows`, `account_email_codes`, `helpdesk_web_codes` and
  `fiscal_journal_permits`, in
  the daily dump, the dump before a release and `backup.sh`. The empty tables are
  in the dump and no foreign key points to them.

Keep both [fiscal journals](../enterprise/fiscal/restore-fence.md) and
their audit events in every backup. Never copy authority to send. Verify
the permit table is empty before allowing operator connections.

Some short-lived rows stay in the dumps. The sessions of the panel, of companies
and of help reports hold digests only, and an expired one opens nothing after a
restore; the audit names `admin_sessions`. The archive of a contributor export is
a column of `privacy_requests`, whose rows a restore needs: a dump made within its
24 hours keeps it, and the expiry of [recovery.md](recovery.md) removes it before
traffic returns.

After a restore, the price photos and station request documents of the last day
are gone, and the expiry of [recovery.md](recovery.md) closes their rows. A code
or a challenge must be asked for again and the hourly limits start at zero. A
storage started from the tar creates `.minio.sys/tmp` again.

### Update the live backup files

A release changes images, not manifests or scripts, so a change of these files
reaches a server only by hand. As root, from a checkout of the released commit,
on **both** servers, in this order:

1. [Install the key](#install-the-key). Without it the new files make no copy and
   refuse every release.
2. Install the three agent files together, under its lock. An old library beside a
   new one refuses the next release at stage `backup`. Check the effective
   `ABASTEVO_LOCK_FILE`, service executable and `ABASTEVO_LIBDIR` first. Where
   the unit uses a versioned `agent/current` link, stage a sibling copy of the
   active release with just these three files replaced. Switch the symlink
   atomically while holding that same lock and retain the old release for
   rollback. The following example assumes the unversioned installation:

   ```sh
   flock /var/lib/abastevo-deploy/apply.lock sh -ec '
     install -m 0644 infra/deploy/agent/apply.sh /usr/local/lib/abastevo-deploy-agent/apply.sh
     install -m 0644 infra/deploy/agent/runtime/k8s.sh /usr/local/lib/abastevo-deploy-agent/runtime/k8s.sh
     install -m 0755 infra/deploy/agent/abastevo-deploy-agent /usr/local/bin/abastevo-deploy-agent'
   ```

   The next run, at most four minutes later, removes the dumps that are over 35
   days old and names each one in the agent's journal.

3. Render `daily-backup-cronjob.yaml` alone
   ([render](../../infra/k8s/staging/README.md#render-and-compare)) into
   `daily-backup.yaml` and apply it. The manifest says `"suspend": false`, but
   the CronJobs of a [follower](two-servers.md) stay suspended, so on the
   follower change the rendered file first, then apply and check:

   ```sh
   sed -i 's/"suspend": false/"suspend": true/' daily-backup.yaml
   kubectl apply -f daily-backup.yaml
   kubectl -n abastevo-temp get cronjob abastevo-daily-backup -o jsonpath='{.spec.suspend}'  # true
   ```

4. Check; each must print a number above zero:

   ```sh
   kubectl -n abastevo-temp get cronjob abastevo-daily-backup -o yaml | grep -c abastevo-backup-key
   grep -c abastevo-backup-key /usr/local/lib/abastevo-deploy-agent/runtime/k8s.sh
   grep -c 'dump.gpg' /usr/local/lib/abastevo-deploy-agent/apply.sh
   grep -c apply_prune_backups /usr/local/bin/abastevo-deploy-agent
   ```

5. On the primary, make one copy now. The last command lists `db.dump.gpg`,
   `media.tar.gpg` and `SHA256SUMS`, nothing else:

   ```sh
   kubectl -n abastevo-temp create job --from=cronjob/abastevo-daily-backup backup-check
   kubectl -n abastevo-temp wait --for=condition=complete --timeout=1800s job/backup-check \
     && kubectl -n abastevo-temp delete job backup-check \
     && ls "$(ls -d /opt/abastevo-temp/backups/daily/daily-* | tail -n 1)"
   ```

   The wait does not notice a job that failed. When it takes more than a few
   minutes, `kubectl -n abastevo-temp logs job/backup-check` has the reason;
   delete the job before the next try.

6. **The owner opens that copy** ([steps 1 to 4](#restore-a-copy)). Until this
   worked once, nobody knows that the copies can be used. In the opened copy this
   must print nothing:

   ```sh
   tar -tf media.tar | grep -E '^\./([^/]+/(q|f|org|claims|training|helpdesk|helpdesk-q)|\.minio\.sys/tmp)/'
   ```

Copies made before a change still hold what was in the storage on their day.
They leave within 35 days on both servers and on the operator machine. Do not
edit the files of a copy: `SHA256SUMS` would no longer match.

### Help report attachments

Attachments of help reports leave after 30 days (B-BR-HELP-10), so no copy keeps
them: the daily tar and the [follower](two-servers.md) leave out the storage
prefixes `helpdesk/` and `helpdesk-q/`. After a restore or a change of the
primary, a report keeps its text and missing files cannot be downloaded.
When recovering into a **new empty attachment store**, follow the
[isolated restore steps](recovery.md#empty-helpdesk-storage). Restoring the
file rows unchanged can charge storage for missing objects, accept a missing
file in a new message and resume after parts that no longer exist. Never
apply that adjustment to a live replica, a shared store or surviving media.

### Photos in an external storage

The copies take the files from the disk of the primary. If the files are ever
[moved to an external service](photo-storage.md), no copy has the driver photos any
more: the service protects against a broken disk, not against a deletion by mistake
or a lost account. After a restore the photos are where they were, and one that was
deleted since the backup answers "unavailable" until the person sends another.

A photo or an attachment that arrived after the backup stays in the service without a
row in the restored database, so nothing deletes it: neither its person nor the end of
the account. No rule of the bucket erases it either. Before the traffic returns, list
`driver-photos/` and `helpdesk/` at the service, compare with the names that the
database knows, and remove the files that it does not have:

```sql
SELECT 'driver-photos/' || id || '.jpg' FROM community_driver_photos
UNION ALL SELECT final_key FROM helpdesk_files WHERE final_key IS NOT NULL
UNION ALL SELECT thumbnail_key FROM helpdesk_files WHERE thumbnail_key IS NOT NULL
UNION ALL SELECT object_key FROM helpdesk_purge
ORDER BY 1;
```

### Before turning help reports on

The binary defaults to off. The maintained manifest records the enabled
installation. For a **new** installation or a recovery, override
`ANPFUEL_HELPDESK_ENABLED=false` until the following steps have succeeded.
The routes respond with 503 while disabled. After the release and its migration,
on both servers, do these in order and set the switch last:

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

7. Wait for the rollout and for all old API pods to leave, as in
   `runtime_wait_drained` in the deploy agent. A kept proxy connection may
   still reach the previous process after rollout status reports success.
   On both edges an empty JSON object at `POST /v1/helpdesk/reports/list`
   must now give `400 helpdesk.invalid` rather than `503 helpdesk.unavailable`.
   This checks the gate without reading a report or proving a signed action.

8. Smoke test from a phone, on the primary: report a problem with a picture and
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

### Restore a copy

Only the owner can open a copy, on their own computer, with the file of the private
half and its password. Neither goes to a server, to a chat or to an e-mail.

1. **Choose the copy.** The newest `daily-<ts>` of the operator machine
   (`~/.local/share/abastevo/vps-backups`) or of either server
   (`/opt/abastevo-temp/backups/daily`). To undo the last release, the newest
   `pre-<sha>-<ts>.dump.gpg` with a `.sha256` beside it, in
   `/opt/abastevo-temp/backups/deploy-agent`.
2. **Bring it to the owner's computer**, disk encrypted and gpg 2.4 or newer, and
   check it. For a `pre-` file compare `sha256sum FILE` with its `.sha256`:

   ```sh
   cd daily-<ts> && sha256sum --check SHA256SUMS     # every line ends in OK
   ```

3. **Open it.** The owner has a small program with windows for this step. Plain gpg
   does the same; it asks for the password:

   ```sh
   umask 077
   export GNUPGHOME="$(mktemp -d)"                   # a keyring that leaves at the end
   gpg --import /path/of/the-private-half.asc        # "secret key imported"
   gpg --output db.dump --decrypt db.dump.gpg && echo opened
   gpg --output media.tar --decrypt media.tar.gpg && echo opened
   ```

   Go on only after `opened`. `Bad passphrase`: repeat the command. `No secret
   key`: the copy was made for [another key](#install-the-key). `Checksum error`,
   `invalid packet` or `message has been manipulated`: the file is damaged; throw
   the output away and take another copy.
4. **Check the content:** `pg_restore --list db.dump | head` and `tar -tf media.tar | head`.
5. **Restore.** Send the open files over SSH to the machine of the restore, into a
   directory of mode 700, and follow [recovery.md](recovery.md): `pg_restore`
   `db.dump` into an isolated database first; untar `media.tar` into an empty
   private-media directory while the storage pod is stopped (it is a single writer).
6. **Clean up**, also after a failure. On the owner's computer:

   ```sh
   gpgconf --kill all; rm -rf "$GNUPGHOME" db.dump media.tar; unset GNUPGHOME
   ```

   Delete the open files on the machine of the restore too, when the service runs.

A copy of before the encryption has `db.dump` and `media.tar`: skip step 3.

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
The files stay encrypted there. It streams `daily-<ts>` over SSH into a local `.partial-*` directory, checks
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
retention). They hold personal data, and those of before the encryption are
readable: the home directory must be on an encrypted disk of a machine only the
operator uses; to put them elsewhere,
set `ABASTEVO_BACKUP_LOCAL` in `~/.config/abastevo/pull-backup.env` (mode 600).
`ABASTEVO_BACKUP_HOST` defaults to the `tupibg-vps` SSH alias, which must
authenticate without an agent prompt (the timer runs unattended).

Restore from a pulled copy exactly as from the VPS: [restore a copy](#restore-a-copy).

## Credential scope

- Database backup credentials read the database only (dump role);
  they never leave the backup host and never enter Git.
- What opens a copy lives outside the VPS: the private half of the
  [key](#encryption) and its password for the copies of the servers, the
  passphrase for `backup.sh`. Recovery needs only that plus any
  PostgreSQL 18 + PostGIS host with the pinned images. Losing it loses the
  backups: no backdoor, by design.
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
