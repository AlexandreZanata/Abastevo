# National ANP and monthly OpenCNPJ refresh

This is an offline source pipeline. No OpenCNPJ HTTP service is installed and
no website search API is introduced. The static portal consumes immutable
export files; its state/city filters run against release-addressed JSON.
The Android API and static generator share the canonical station identity.

Configure `ANPFUEL_ENTERPRISE_PORTAL_SEARCH_JS` (operator render key
`PORTAL_SEARCH_JS`) to the signed landing release's stable `portal-search.js`
filesystem input through its `current` pointer. Verify its bytes match that
release's `assets/search.HASH.js` before changing the config. The generator
copies those bytes into an immutable fingerprinted browser asset. No manual
hash replacement is needed on later signed landing deployments.

## Sources and ownership

ANP's complete authorized-reseller CSV is checked daily at 03:17 America/Cuiaba.
IBGE supplies municipality aliases; when its list is short, strange or away, the
one of the last good edition is used. The monthly RFB/OpenCNPJ source is checked
daily at 01:17 with a two-minute jitter, allowing the previous verified month
to remain available while a new complete month is built. The user explicitly
selected a VPS-local monthly snapshot. This schedule checks availability;
it does not imply that RFB publishes a new edition every day.

The source updater has no DB credentials. A UID-1000 private source directory
contains `owner.txt`, `.opencnpj.lock`, `work/`, `snapshots/`, `current`,
`previous` and the aggregate `source-state.json`. Only an empty root can be
initialized automatically. Never point it at a shared OpenCNPJ installation.
The mutable CLI build workspace is separate from published hash-named files:
a same-month upstream correction cannot overwrite the current snapshot inode.

`station-sync --rfb-update` invokes a pinned OpenCNPJ CLI with source ZIP
verification, two download workers, bounded retries and one workspace edition.
It independently verifies a changed snapshot against its source ZIPs, hashes
and copies it to an immutable file, then atomically changes `current`.
It then downloads the bounded current ANP CNPJ set and prepares its minimized
name projection under `name-cache/`, inside the same source oneshot budget.
A snapshot-build failure leaves the prior pointer intact. A later name-build
failure marks the oneshot failed; daily jobs refuse an unprepared snapshot
and retain the previous DB publication until the next successful retry.
Source update takes an exclusive nonblocking lock; ANP name preparation takes
a shared lock. Overlap fails safely and retries at the next scheduled run.

OpenCNPJ is an explicitly requested reference dependency, MIT OR Apache-2.0;
use its MIT option and ship its MIT notice with the binary. It is not a new
Go/Rust package dependency or resident service. Record the upstream source
revision, CLI version, binary SHA-256 and snapshot SHA-256 in the private
installation receipt. Source URLs and hashes belong in provenance; do not
copy company records, partners, contact details or credentials into Git/logs.

## Daily admission and publication

The current ANP CNPJ set is exported from the local snapshot in exact full
establishment-CNPJ batches. Leading zeros and branches remain distinct.
Only CNPJ, trade name, active flag and observation date enter the versioned
name input; partner/contact fields are discarded in memory. A deterministic
cache is bound to both complete source hashes. On a new ANP edition, verified
rows from the identical RFB snapshot are reused by full CNPJ; only uncovered
identities are queried. Output stays globally sorted and byte-identical
regardless of projection coverage. The daily worker reads the monthly source
projection through its read-only mount and refuses an uncached full-edition
build when no matching projection exists. A new RFB hash requires the monthly
oneshot to prepare names first; old-month names cannot stand in for it, except
when the new month lost more than 20% of the trade names: then the names of the
last good edition stay, and `rfb-names` is held with `names-emptied`.
Both cache roots are locked during reads/writes, hashes/counts and minimized
fields are checked, and conflicting projections fail closed. Pending jobs reuse
their frozen bytes, including the edition comparison report, after a crash.

The national CSV must be nonempty, bounded and structurally complete, in a form
that `contracts/testdata/anp-source/layout-registry-v1.json` knows. A drop greater
than the existing documented 20% source threshold, a change of the name, address,
city or brand of more than 20% of the stations, or a column that lost all its
values holds the edition. Rust
owns check-digit/city/address/name-policy admission. Lines set aside and repeated
lines may be at most 1% of the file; the manifest's
accepted/duplicate/quarantine accounting must cover its input before any DB
load. Invalid or interrupted editions never advance last success.

`edition-report.json` records only row counts and source hashes: additions,
changed rows, unchanged rows and identities absent from the previous edition.
An absence is not an official closure. Canonical station IDs, coordinates,
prices, historical assertions and accepted community corrections survive.
Operation status changes only through existing official evidence/correction
ports; operators review the missing count rather than bulk-delete stations.
A completed manifest-bound replay verifies all immutable streams, stored counts
and membership counts under the existing transaction fence, then resumes
publication without repeating per-row staging. Unbound legacy or incomplete
inputs still receive full admission. Tampering or missing membership refuses
recovery rather than claiming completion.
The owned loader publishes and verifies idempotently; unrelated curated facts
are not overwritten. A city corrected by hand stays and is counted in
`kept_cities`; more than 1% of the stations hold the edition with
`city-conflicts`. To accept the city of ANP instead, write it in the station by
hand and let the next run publish the rest of its facts. A name-only metadata change invalidates the enterprise
export fingerprint and therefore regenerates the static portal.

## Installation and resources

Install tested immutable tools (`station-sync`, `station-load`,
`prepare_registry`, `opencnpj`, license notice and checksums) under
`/opt/abastevo-temp/registry-sync/releases/REVISION`. Never replace a running
release directory. Render `__REVISION__` in the service with that exact tested
revision and verify the unit before enabling the timer. No release replaces
these tools: `station-load` writes the station tables with the SQL it was built
with, so a release that changes how stations are published needs a new revision
folder in the CronJob and in the service, on both servers.

The programs of one folder belong together, and the folder and the database image
may be of different releases. Without the table `source_reports` only the last word
of the refresh is lost, and an older panel shows the code of a reason it does not
know. Keep the folder before the new one: to return, point the CronJob and the
service to it. The state and the database stay as they are. A folder from before
`kept_cities` stops again at a city corrected by hand, ignores the `refused-`
folders, and cannot compare with a last good edition of another form or with
repeated lines; the published data stays meanwhile.

### Change the folder

A preparer from before 2026-12-22 puts the hash of the names file in the checksum
of each station. That file changes whenever any station enters or leaves the list,
so each daily run stores about 48 MB of rows that say the same and writes about
31,700 stations that did not change. The present one counts only what the row says
about the station.

1. Build the four programs from the commit that serves, with its tests passed, and
   put them with the license notice and `SHA256SUMS` in a new folder on both servers:

   ```sh
   CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C backend build -trimpath -ldflags='-s -w' -o "$OUT/" ./cmd/station-sync ./cmd/station-load
   cargo +1.99.0 build --locked --release --manifest-path tools/station-prep/Cargo.toml --bin prepare_registry
   ```

   `opencnpj` is the file of the present folder; its version did not change.
2. On both servers, outside 03:17 to 03:40 America/Cuiaba (07:17 to 07:40 UTC) and
   with no `registry-sync` Job running. The CronJob of the follower stays suspended:

   ```sh
   NS=abastevo-temp BASE=/opt/abastevo-temp/registry-sync/releases REV=<commit>
   (cd "$BASE/$REV" && sha256sum -c SHA256SUMS) && chown -R root:root "$BASE/$REV" && chmod -R a+rX,go-w "$BASE/$REV"
   kubectl -n "$NS" get cronjob abastevo-registry-sync -o json \
     | jq -r '.spec.jobTemplate.spec.template.spec.volumes[] | select(.name == "tools").hostPath.path'   # keep it: the way back
   kubectl -n "$NS" patch cronjob abastevo-registry-sync -p \
     '{"spec":{"jobTemplate":{"spec":{"template":{"spec":{"volumes":[{"name":"tools","hostPath":{"path":"'"$BASE/$REV"'","type":"Directory"}}]}}}}}}'
   sed -i "s#/registry-sync/releases/[^/]*/#/registry-sync/releases/$REV/#g" /etc/systemd/system/abastevo-rfb-refresh.service
   systemd-analyze verify /etc/systemd/system/abastevo-rfb-refresh.service && systemctl daemon-reload
   ```

- **Risk.** Low. The first run after the change stores one last set of all named
  rows, and so does each new month of the RFB source, which changes the date of the
  observation. A run that fails publishes nothing and the last edition stays.
- **Check.** The next two daily runs end `Complete`. The second one, without a new
  RFB month between them, stored few rows instead of some 31,700. An assertion
  names the run that stored it first (`accepted` in the run counts the whole batch):

  ```sql
  SELECT r.started_at, count(a.id) AS new_rows FROM registry_source_runs AS r
  LEFT JOIN registry_assertions AS a ON a.run_id = r.id
  WHERE r.source = 'station-prep' AND r.started_at > now() - interval '4 days'
  GROUP BY r.id ORDER BY r.started_at DESC;
  ```
- **Way back.** The same patch and the same `sed` with the folder kept in step 2.
  The programs of 2026-12-25 pass their tests on the schema with the checks of
  000542 and 000573.

The host needs a
UID/GID 1000 account (`abastevo-sync`, no login shell, no home): systemd
resolves `User=1000` through the account database, and without the account the
oneshot fails with status 217/USER before it starts. Provision a mode-700
`/opt/abastevo-temp/opencnpj` owned by UID/GID 1000. An initial verified snapshot
may be bootstrapped there with the same independent copy/hash/source receipt
rules; an incomplete upload must not create `current`. A first minimized
projection may be initialized from a fully verified offline export with the
identical source hashes, descriptor, counts and cache ownership. Initialize
both the daily and monthly cache roots, including their `.lock` files. This
bootstrap does not replace the ongoing monthly preparation step.

The real full-national offline export peaked at 316 MiB RSS before container
overhead. Daily registry limits are therefore 512 MiB and 500m CPU, retaining
the existing 18-minute process/20-minute Job deadline and namespace quota.
Do not retain the older 256 MiB limit for the full snapshot adapter.

Set operator-only `REGISTRY_RFB_SOURCE_PATH` to that source root, then render
and server-dry-run the staging manifests. The registry CronJob mounts `/rfb`
read-only and its own state read-write. Missing render configuration refuses
publication. The systemd updater is a short-lived host process because the
existing namespace's total memory quota is 8 GiB; this does not expand it.

OpenCNPJ's repository reports 5.95 GB peak RSS and 18.3 GB temporary disk for
the balanced profile. The updater is limited to one CPU, 7 GiB RAM, no swap,
64 tasks, 65,536 open files, 110 minutes plus stop grace, and a 64 GiB private
tree budget. With the default 1,024 open files the CLI waits forever without an
error, so a run that uses no CPU for minutes points to this limit. It
checks the existing shared-host reserve every five seconds: at least 3/8 of
the host's RAM available, 50 GiB free disk, load below 0.65 times CPU count and
healthy staging HTTPS probes. RAM and disk stop the run at once. Load and the
HTTPS probe stop it when no check succeeds for two minutes, because a deployment
restarts the API for some 20 seconds and load1 has short peaks. Guard failures
cancel only this process and its children. A guard refusal is a failed refresh, not a reason to relax host limits.

The RAM reserve scales with the host: 12 GiB on the 32 GB host it was sized
for, about 5.9 GiB on the current 4 vCPU / 16 GB VPS. The 7 GiB cap keeps the
reserve even when the updater reaches it (about 1.7 GiB baseline use + 7 GiB
leaves about 6.9 GiB available). When a monthly refresh fails, the daily job
keeps using the last verified snapshot.

The host's root ext4 is mounted without the online `discard` option; the
weekly `fstrim.timer` trims free space instead. Online discard looped on this
virtual disk (kernel 6.12): it kept the disk about 94% busy and the I/O
pressure near 50%, so every daily run stopped at the load guard.

Keep the current and immediately previous immutable source, one CLI workspace
snapshot and the current month's raw ZIP directory. Independent published
copies retain rollback; duplicated older build inputs are retired to reserve
room for the next national build within the 64 GiB source budget.
Only owned hash-named snapshots and old raw directories with the exact official
source manifest can be pruned. Canonical DB history is never retention data.
Minimized caches retain two validated source pairs; frozen daily editions
retain their own inputs independently. Unknown neighboring paths survive.

## Monitoring, recovery and evidence

The [host check](../agent/README.md#host-check) pushes `registry_sync_stale`
when the CronJob has no success for 30 hours, `units_failed` when
`abastevo-rfb-refresh.service` fails, `sync_user_missing` without UID 1000 and
`root_discard` / `io_pressure` for the disk condition below.

The unit may use 7 GB of a shared host. `OOMScoreAdjust=1000` makes the kernel
end this batch, which the next run repeats, before PostgreSQL.

The guards' load1 also counts tasks waiting on the disk. When a run stops at
"host load1 exceeds", read `/proc/pressure/io` and the `wa` column of
`vmstat` before blaming CPU use.

Inspect `systemctl status abastevo-rfb-refresh.timer` and the oneshot result;
`journalctl -u abastevo-rfb-refresh.service` exposes aggregate stage/count
receipts only. `source-state.json` records the last successful check, monthly
competence, content hash and whether it changed. The registry CronJob/job
status and its `state.json` expose last check, last success, pending edition
and source/name/report/manifest hashes. Review stale checks, failed jobs,
quarantine and missing counts; a running timer is not freshness evidence.
A successful snapshot receipt alone does not certify name readiness: the
oneshot must also finish its projection and emit `rfb_refresh_complete`.
Public exports expose their actual generated edition/time separately. Existing
enterprise export reconciliation runs every six hours and portal refresh every
fifteen minutes; name-only corrections invalidate the export fingerprint.

A failed download/build/verification keeps the previous published source.
Retry the same bounded updater after resolving source or host availability;
never point `current` at `work/`. For a verified source rollback, stop the
oneshot, acquire the exclusive source lock, verify `previous` and its sidecar,
and atomically exchange the published pointers. Retain a private incident
receipt; the next ANP run creates a new hash-bound publication.

`ops sources` and the page of the data sources in the administration panel show the
last word of the refresh: published, or held with its reason.
`station-load --record-verdict` writes it. After a return to a folder that does not
write it, delete the rows, or the sources turn late after two days:
`DELETE FROM source_reports WHERE source IN ('anp-registry', 'ibge-cities', 'rfb-names');`

A DB load interruption resumes the frozen pending edition; do not edit its
files, CNPJ rows, name descriptor or report. An edition that is held gives way
by itself: the newest one stays in `refused-REASON-HASH` in the state directory,
and the next run takes the file that ANP publishes then. Look into that folder
before anything else; `edition-report.json` and the preparation report have the
counts. Do not weaken tests/thresholds to force a green
job. When the new content is right and the limits hold it every day, correct
the source/policy defect in a tested release. Without one, archive the
private state under the worker lock before an explicitly reviewed new attempt:
an edition without a last good one is not compared.

Before first live publication verify the deployed backend SHA/schema and a
private backup. Use a bounded, uniquely named guarded Job. Compare station
identity/coordinates/history and prices before/after; verify trade/legal names
through the API, static files and actual Android app. Confirm source timer,
CronJob arguments/mounts, immutable release paths and last-success receipts.
Templates and local tests alone are not runtime activation or certification.
