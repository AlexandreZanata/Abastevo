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
  candidates/, portal-refresh-state.json, map/   owned by other tools
```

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

How the root is reached depends on whether the new worker image is deployed.

- **After the deploy**, the worker image ships `/portalrelease`. Inside the
  container the root is under `/var/lib/abastevo-enterprise`. Read the exact
  value first:

  ```sh
  kubectl -n abastevo-temp get deploy abastevo-temp-api -o \
    jsonpath='{.spec.template.spec.containers[?(@.name=="worker")].env[?(@.name=="ANPFUEL_ENTERPRISE_PORTAL_ROOT")].value}'; echo
  ROOT=<that value>
  kubectl -n abastevo-temp exec deploy/abastevo-temp-api -c worker -- /portalrelease prune --root "$ROOT"
  kubectl -n abastevo-temp exec deploy/abastevo-temp-api -c worker -- /portalrelease prune --root "$ROOT" --apply
  ```

- **Before the deploy**, build the tool from the branch and run it on the
  host:

  ```sh
  cd backend && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o /tmp/portalrelease ./cmd/portalrelease
  # copy it to the host, then:
  ./portalrelease prune --root /opt/abastevo-temp/enterprise/portal            # dry run
  setpriv --reuid=65532 --regid=65532 --clear-groups \
    ./portalrelease prune --root /opt/abastevo-temp/enterprise/portal --apply
  ```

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

Fix the pointer first; never edit `state.json` by hand.
