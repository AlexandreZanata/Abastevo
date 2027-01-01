# Daily Mercado candidate on the primary VPS

## B-BR-MARKET-SCHEDULE

Only the primary host schedules the check. The service can read a copy of
the serving edition and the package binaries, download public files and write
a private cache, candidate and redacted status. It has no role in deployment.
A failed download, damaged package or contested lock must leave the serving
edition intact. Reinstalling the same package preserves the cache and all
review evidence.

## BUC-MARKET-SCHEDULE

Package an explicit set of files from a tested revision together with the
locked Rust executable and the serving edition. Verify the package on the
target host before atomically switching the tools directory. Keep the
previous release. Enable the timer only on the primary, with one bounded,
unprivileged process per check. For a new candidate the operator reviews
the hash and the two source controls, stages the verified edition separately
and follows the normal signed release process.

## Build and transfer

Run on Linux from the checkout root. Use the same target architecture
and compatible libc as the VPS. Build the reader with the repository's
locked toolchain. Do not compile on the shared server. The runtime requires
systemd, Bash, Python 3.11 or newer, CA certificates, GNU core utilities,
util-linux, tar, gzip and a local filesystem supporting `flock` and
atomic rename. Python uses the standard library only.

```sh
cargo build --manifest-path tools/station-prep/Cargo.toml --locked --release --bin prepare_market
binary=tools/station-prep/target/release/prepare_market
infra/market/test.sh "$binary"
out=$(mktemp -d)
infra/market/package.sh --binary "$binary" --output "$out/market.tar.gz"
tar -tzf "$out/market.tar.gz"
```

The tar contains only the reader, the six runtime Python modules,
shared reference tables, the reviewed edition pair, notices, units,
this guide, installer and checksums. The package script reads the serving
edition from `backend/internal/modules/market/snapshot/data` by default.
Pass `--current /path/to/reviewed/data` if the serving edition differs.
Check the exact deployed SHA before packaging. Preserve the printed
SHA-256 of the **tar** and the tested revision in the operator record.
The installer verifies internal checksums against accidental damage. It
cannot prove who built the bundle. Transfer it through an already trusted
SSH channel and check the outer hash before extracting or running it.

## Primary host installation

On the primary only, use a new private temporary directory for **each**
transfer. Supply `bundle` and `expected_sha256` from the trusted release.

```sh
umask 077
stage=$(mktemp -d)
printf '%s  %s\n' "$expected_sha256" "$bundle" | sha256sum --check --strict -
tar -xzf "$bundle" -C "$stage" --no-same-owner
sudo "$stage/install.sh" --primary --enable
sudo systemctl start abastevo-market-refresh.service
sudo systemctl list-timers abastevo-market-refresh.timer
sudo systemctl show abastevo-market-refresh.service -p Result -p ExecMainStatus -p MemoryPeak
sudo cat /var/lib/abastevo-market/health.md
```

The installer requires the explicit primary role. It acquires an install
lock, validates the executable, compressed data, imports and units, copies
a root-owned release to `/opt/abastevo-market/releases/<digest>`, verifies
the copy and atomically switches the relative `current` symlink. The
digest names the packaged checksum list. A running process keeps its
working directory. Existing releases and `/var/lib/abastevo-market` remain
intact. Omit `--enable` to install without enabling a new timer. Previously
enabled timers stay enabled. The test-only `--root ABSOLUTE_TEST_PREFIX`
installs under an existing non-root prefix without changing systemd state.
It cannot be used together with `--enable`.

The timer checks daily at 04:43 America/Cuiaba with up to three minutes
of jitter and catches up after downtime. It runs after the regular RFB
and ANP refresh windows. The service uses systemd's temporary identity
and private persistent state, an immutable code directory, one CPU,
768 MiB memory pressure threshold, 1 GiB hard limit, no swap, 32 tasks,
idle I/O and a 40-minute deadline. It has no deployment account, key,
database credentials, local container socket or Kubernetes configuration.
No state directory needs provisioning by hand. An interrupted check can
leave temporary objects in the cache. Monitor free space, keep both the
last accepted input objects and any pending review, and retire older
private files under the cache lock only. The first October 2026 download
was about 141 MiB. An unchanged edition uses conditional requests after
digest verification.

## Review and release handoff

Read [source health and recovery](../../docs/product/market-health.md)
in the matching checkout for meanings of per-file status, failed checks
and manual replay. A successful timer alone does not prove freshness.
Compare `checkedAt`, `current`, `month`, `changed`, `status` and `sha256` in
`/var/lib/abastevo-market/health.json` with the service result. Use only
a successful `prepared` result. A previous candidate may still exist
after later failures or an `unchanged` result. Never publish such a file. A
receipt that says `running` while the service is not active is from a check
that was killed. `interrupted` is the deadline of the service.

For a reviewed candidate, copy only the exact manifest and content-addressed
archive into a fresh private directory. Run the following as an authorized
operator with read access to the private state. This exports an isolated
copy for further review. It does not activate it.

```sh
set -eu
state=/var/lib/abastevo-market
review=$(mktemp -d)
sha=$(python3 -I -c '
import json, re, sys
status = json.load(open(sys.argv[1]))
if status["status"] != "prepared" or not re.fullmatch("[0-9a-f]{64}", status["sha256"]):
    raise SystemExit("no prepared edition")
print(status["sha256"])' "$state/health.json")
install -m600 "$state/candidate/manifest.json" "$state/candidate/$sha.json.gz" "$review/"
python3 -I -c 'import json,sys; sys.exit(json.load(open(sys.argv[1]))["sha256"] != sys.argv[2])' "$review/manifest.json" "$sha"
python3 -EsB /opt/abastevo-market/current/tools/market-prep/release.py --dest "$review" verify
printf 'review=%s sha256=%s\n' "$review" "$sha"
```

Transfer the reviewed pair to the controlled build environment. Reverify
the pair, review the change against the last published controls, stage
both files in the market snapshot data directory and rebuild the API and
site together. Follow the repository's normal review, source admission
and signed release checks. Once that edition actually serves, repackage
with the new `--current` and reinstall on the primary to advance the
baseline. Never mount the writable candidate directly into a public
process. If an updater release needs rollback, disable the timer, wait
for an ongoing run to finish and reinstall the previous verified package
with the actual serving baseline. A tool rollback does not roll back
the application.
