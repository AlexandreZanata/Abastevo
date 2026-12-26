# Enterprise portal releases

The worker's `enterprise-portal-refresh` job builds the static portal and
promotes it into the portal root with `portalgen.Promote`. Code:
[`release.go`](../../backend/internal/modules/enterpriseexport/portalgen/release.go),
[`release_prune.go`](../../backend/internal/modules/enterpriseexport/portalgen/release_prune.go),
CLI [`cmd/portalrelease`](../../backend/cmd/portalrelease/).

## Layout

```text
<portal-root>/                       staging host: /opt/abastevo-temp/enterprise/portal
  current -> releases/<hash>         atomic symlink; the edge serves only this
  releases/<hash>/                   one complete release (~180k files nationally)
  retained -> retained-generations/gen-…   asset store, rotated on its own
  retained-generations/gen-…/
  state.json                         enterprise-portal-release-v1, mode 0600
  .promote.lock                      flock shared by promote, rollback, withdraw, retain, prune
  candidates/                        builds of the refresh job, not served
  portal-refresh-state.json          receipt of the last refresh run
  refresh-requested                  operator request, removed by the run that honours it
  map/                               owned by the map tools
```

## A refresh run

- Only one refresh runs at a time (`.portal-refresh.lock`). A second one waits
  up to 90 seconds, which covers the drain of an old worker, and then goes back
  to the queue. The wait uses up no attempt.
- That lock and every directory above are files of one server, so only one
  server may run a worker with the export and the portal on. A worker with these
  switches off leaves their jobs in the queue for the worker that has them.
- The 15-minute schedule adds no job while one is queued or running. The
  refresh that follows an export build is always queued.
- A run that would change only the design of the pages (new templates, styles or
  generator, same export and same official pin) waits for the quiet hours,
  02:00-05:00 UTC, and writes `last_outcome: deferred` until then. Never
  delayed: a new export, a correction, a withdrawal, a changed site option, and
  a build that uses other hashed landing files (`serving_key` in `state.json`),
  because a new landing no longer has the files that the live pages load.
- To publish a new design at once, leave a request. The next run, at most 15
  minutes later, honours it and removes it when it succeeds. "One-off cleanup"
  below says how to read `ROOT`:

  ```sh
  kubectl -n abastevo-temp exec deploy/abastevo-temp-api -c worker -- /portalrelease refresh --root "$ROOT"
  ```

- A shutdown ends a run between two files. The live release and the refresh
  receipt stay as they were, the job returns to the queue with its attempt, and
  partial folders stay on disk for the next run.
- `state.json` stores the inputs of each release: `generation_key`,
  `export_content_sha256` and the official pin. A run whose inputs equal those
  of the live release only writes its receipt (`last_outcome: noop`), whatever
  an earlier receipt says.
- A finished candidate has a record beside it, `candidates/<name>.json`. A run
  that finds a record with its own inputs skips the generation and promotes
  that candidate. The promotion verifies every file as usual; a damaged
  candidate is deleted and built again in the same run.
- The promotion reads each candidate file once and checks its hash, privacy
  rules, links and size budgets on those same bytes. The release is then placed
  by hard links, so the second check only compares the inode, size and
  modification time of every file, and the hash of the manifest. If any file
  had to be copied, everything is read again.
- A run deletes every other folder that the generator left in `candidates/`
  after it wrote its receipt, so do not keep anything there under a `portal-`
  name.
- The export has its own `state.json`, whose `schema_version` changes with the
  way the figures are computed. After such a release, or a return to the one
  before it, the next reconcile (every six hours) builds a new export. Until
  then a run records `awaiting-export` and the live release stays.
- Each export build first cleans `candidates/` of the export root. It keeps the
  export that `state.json` names, the newest three, and everything younger than
  a day.
- Once `current` has moved, a run always writes `state.json` before it stops.
- A process killed between those two steps leaves them apart. The next run
  repairs that before anything else (`portalgen.Recover`): it rebuilds the
  entry of the live release from its manifest, or finishes the withdrawal. It
  refuses a release that is withdrawn, whose official identity is revoked, or
  whose manifest does not match its hash.
- A withdrawal writes its marks to `state.json` before the pointer moves, so a
  kill never loses a revocation. A later pause does not soften one.

## B-BR-ESP-REL-01 — Release retention

- A folder under `releases/` stays only while it can still be served:
  - the **current** release;
  - the **previous** release, which is the rollback target;
  - the **withdrawal fallback**: the newest release that is not withdrawn and
    has no official pin, other than current. A source withdrawal switches to
    it (`portalgen.WithdrawalFallback`). An official-only pipeline never uses
    it, but it is kept anyway.
- After every successful promotion, everything else the release tool created
  under `releases/` is removed:
  - superseded releases;
  - the folders of withdrawn releases;
  - release folders that `state.json` does not list;
  - `.tmp-` and `.prune-` leftovers from interrupted runs.
- Other entries under `releases/` are listed as `untouched` and left alone.
- In `state.json`, the entries of removed releases are dropped. Two things
  always stay:
  - Withdrawn entries, and entries that carry a revoked official identity,
    stay as tombstones. A revoked or legacy withdrawal can never be promoted
    or rolled back to again by hash. A paused release can still be promoted
    again: its folder is rebuilt from the candidate.
  - `revoked_official` is never changed.
- Never touched: `current`, `retained`, `retained-generations/`,
  `candidates/`, `map/`, the refresh receipt, the export root, and anything
  outside the portal root.
- Rollback reaches only the previous release. Older content is rebuilt from
  the export by the next refresh.
- A failed cleanup never undoes the promotion. The refresh receipt keeps
  `last_outcome: released` and records the error in `last_error`. The next
  promotion, or `portalrelease prune`, finishes the cleanup.

## One-off cleanup

The tool is `portalrelease prune`.

- **Without `--apply` it is a dry run.** It reads only: it takes no lock and
  changes nothing.
- **With `--apply` it removes folders.** It takes the release lock and returns
  `ErrReleaseBusy` while a promotion runs. It runs only as the owner of the
  root (the worker's uid, 65532), because a `state.json` rewritten by root
  would lock the worker out.
- **It is idempotent.** Interrupting it is safe; rerun it to finish.
- **`--measure=false` skips counting files and bytes.** Counting stats every
  file (~180k per national release); on the shared host that is hours of
  reading for the full backlog. The plan, which keep and remove lines it
  prints, needs no file reads and stays exact. On that host:
  - list with `--measure=false`;
  - estimate one folder with `--max-releases 1`, which counts only that
    folder;
  - apply with `--measure=false`;
  - compare `df -i /` before and after.
- **`--max-releases N` removes at most N folders per run, oldest first.**
  Use it on a shared host so that a large backlog is deleted in batches at
  idle priority. Entries of deferred folders stay in `state.json` until
  their batch runs. Repeat until the report no longer prints a `deferred:`
  line.

How the root is reached depends on whether the new worker image is deployed.

- **After the deploy**, the worker image ships `/portalrelease`. Inside the
  container the root is under `/var/lib/abastevo-enterprise`. Read the exact
  value first:

  ```sh
  kubectl -n abastevo-temp get deploy abastevo-temp-api -o \
    jsonpath='{.spec.template.spec.containers[?(@.name=="worker")].env[?(@.name=="ANPFUEL_ENTERPRISE_PORTAL_ROOT")].value}'; echo
  ROOT=<that value>
  kubectl -n abastevo-temp exec deploy/abastevo-temp-api -c worker -- /portalrelease prune --root "$ROOT"
  kubectl -n abastevo-temp exec deploy/abastevo-temp-api -c worker -- /portalrelease prune --root "$ROOT" --apply --max-releases 5
  ```

- **Before the deploy**, build the tool from the branch and run it on the
  host:

  ```sh
  cd backend && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o /tmp/portalrelease ./cmd/portalrelease
  # copy it to the host, then:
  ROOT=/opt/abastevo-temp/enterprise/portal
  ./portalrelease prune --root "$ROOT" --measure=false     # full plan, seconds
  nice -n 19 ionice -c 3 ./portalrelease prune --root "$ROOT" --max-releases 1   # size of one folder
  df -i /; df -h /
  # batches of 5 at idle CPU/IO priority, pausing between them
  while nice -n 19 ionice -c 3 setpriv --reuid=65532 --regid=65532 --clear-groups \
      ./portalrelease prune --root "$ROOT" --apply --max-releases 5 --measure=false \
      | tee -a prune.log | grep '^deferred:' >/dev/null; do
    uptime; df -i /; sleep 60
  done
  tail -n 3 prune.log
  ```

  The loop stops after the batch that leaves no `deferred:` line, or after
  an error (shown at the end of `prune.log`). Stop it with Ctrl-C at any
  time. Rerunning the loop later continues from where it stopped.

Check the dry run before applying:

- The `keep` lines show the `current` and `previous` hashes from
  `state.json`, plus the withdrawal fallback when it is a different release.
- Every `would-remove` line is a release hash or a `.tmp-` / `.prune-`
  leftover.
- `total` counts:
  - `files` and `bytes`: regular files and their apparent size.
  - `freed_inodes` and `freed_bytes`: directories plus files with no other
    hard link. This is a lower bound of what returns to the disk, because
    assets still linked from `retained-generations/` stay on disk.

After `--apply`, run these checks:

- `portalrelease verify --root "$ROOT" --site-url <portal origin>` passes.
- `df -i /` shows the freed inodes.
- The portal still answers through the edge.

The command refuses when:

- there is no current release (after a withdrawal without fallback);
- `current` and `state.json` disagree.

The next refresh repairs the second case; `portalrelease verify` shows when it
is done. Never edit `state.json` by hand.
