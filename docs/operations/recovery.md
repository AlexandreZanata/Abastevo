# Recovery runbook: restore with deletion replay

Restore procedure for the backend database with privacy guarantees
(BUC-007/BUC-008, B-BR-016, ADR-008). Traffic stays closed until the
deletion ledger replays: no restored erased data is served before
replay.

With [two servers](two-servers.md#the-primary-died) and one of them alive, use
its live copy instead: it lacks moments, a backup lacks up to a day.

**Call the owner first.** The copies are encrypted, and only the owner has the
private half of the key and its password. [Restore a copy](backup.md#restore-a-copy)
has the commands, from choosing the copy to the two open files, `db.dump` and
`media.tar`; this page goes on from there.

## Preconditions

- A copy with matching checksums, opened by the owner.
- Snapshot timestamp of the backup (when the snapshot started).
- Operator identity (`--operator` or `ANPFUEL_OPERATOR_ID`) and the
  access model from [access.md](operator-access.md).
- A fresh isolated database (never restore over live production).

## Procedure

1. Stop API/worker traffic (disable writes at the edge; keep the
   database reachable for the operator only).
2. Restore the snapshot into the isolated database and verify
   row counts plus the migration ledger (`migrate` reports current;
   checksum mismatch fails the drill).
3. Replay every deletion ledger row present in the restored snapshot:

   ```sh
   go run ./cmd/ops privacy replay --contributor <id> --operator op-7
   ```

   Repeat for each contributor with ledger rows (list pending rows
   with `SELECT contributor_id FROM privacy_deletion_ledger
   WHERE replayed_at IS NULL`). Scopes with no matching rows report
   zero and still stamp: replays converge.
4. Cross-check deletion receipts newer than the snapshot: any erasure
   completed after the snapshot started is absent from a stale
   backup. Re-run it explicitly:

   ```sh
   go run ./cmd/ops privacy erase --contributor <id> --reason "post-restore re-issue (backup <timestamp>)" --operator op-7
   ```

   A documented deletion request for backed-up persistent data may
   take until backup expiry to age out of immutable backups; notices
   must explain this accurately (SECURITY_PRIVACY).
5. Run retention expiry (P07-T05 sweeper) so transient rows older than
   their caps do not survive through the backup.
   With an external storage in use, also remove the
   [files that the restored database does not know](backup.md#photos-in-an-external-storage).
6. Rebuild projections that depend on unlinked rows (community
   consensus jobs drain through the worker; verify current-price
   reads before opening traffic).
7. With the backoffice second factor on, reset the people whose enrolment
   changed since the backup
   ([a restored backup](backoffice-second-factor.md#right-codes-are-refused)):
   their present codes are refused.
8. Smoke the release endpoints, then reopen traffic.

## Sources for a new host

| Part | Source |
|---|---|
| Public edge | [`infra/caddy/host`](edge-cache.md#host-edge); certificates and other sites are not in Git |
| Namespace objects | [`infra/k8s/staging`](../../infra/k8s/staging/README.md), rendered with the release manifest as `STAGING_RELEASE_STATE`; Secrets and the ConfigMaps `abastevo-regions` and `abastevo-backup-key` ([key](backup.md#install-the-key)) are not in Git |
| Agent, host check and timers | [`infra/deploy/agent`](../../infra/deploy/agent/README.md#install-and-rbac) and [`infra/deploy/registry`](../../infra/deploy/registry/README.md) |
| Database and private media | [backup.md](backup.md#restore-a-copy), opened by the owner. With an [external storage](photo-storage.md) in use, the media are there and the new host needs only the Secret `abastevo-object-storage` |

## Guarantees and limits

- Ledger rows carry identifiers plus scope only: enough to find
  reappeared rows, never payload. The ledger itself ages out with the
  backup horizon under retention (35 days max: 7 daily + 4 weekly). Only the
  newest dump of before a release can be older
  ([retention](backup.md#staging-host-k3s)): for one, step 4 covers every
  receipt since its date.
- Price facts stay for history with anonymized references (ADR-008);
  private payload, links, keys, sessions, objects, trust views and
  export bytes go. A block stays under the anonymized reference, so the
  prices of a blocked contributor never weigh again.
- Which account used an erased identity goes 35 days after the erasure, when
  no backup taken before it is left
  ([retention](../security/retention.md#history-of-erased-identities)). A
  restored backup brings the history back for the erasures it still knows; the
  daily job removes it again.
- A failed replay blocks traffic: fix the scope error, re-run
  `privacy replay` (convergent), and only then proceed. Never bypass
  with manual SQL edits.
- `make test-restore` runs the backup jobs with a throwaway key, restores what
  they wrote and replays the ledger. A drill with a real copy needs the owner.
