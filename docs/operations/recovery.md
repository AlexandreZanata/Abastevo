# Recovery runbook: restore with deletion replay

Restore procedure for the backend database with privacy guarantees
(BUC-007/BUC-008, B-BR-016, ADR-008). Traffic stays closed until the
deletion ledger replays: no restored erased data is served before
replay.

With [two servers](two-servers.md#the-primary-died) and one of them alive, use
its live copy instead: it lacks moments, a backup lacks up to a day.

**Suspend private fiscal workers on both sides.** Before opening operator
access, verify the [issuance restore fence](../enterprise/fiscal/restore-fence.md).
Never transfer authority to reserve, sign or send to a restored database.
An earlier backup can lack the final submission of a document.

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
2. For a new empty helpdesk store, first follow the
   [sectioned restore](#empty-helpdesk-storage) below instead of a single
   `pg_restore`. Otherwise restore the snapshot as usual. In either case verify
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
   Start the worker before the API and confirm the retention passes,
   including expired licence data. On a logical restore, verify the
   [tracking retention gate](#tracking-retention-after-a-logical-restore)
   before opening company traffic. Keep the edge closed for every other
   recovery step, even when this gate reports ready.
   With an external storage in use, also remove the
   [files that the restored database does not know](backup.md#photos-in-an-external-storage).
6. Rebuild projections that depend on unlinked rows (community
   consensus jobs drain through the worker; verify current-price
   reads before opening traffic).
7. With the backoffice second factor on, reset the people whose enrolment
   changed since the backup
   ([a restored backup](backoffice-second-factor.md#right-codes-are-refused)):
   their present codes are refused.
8. Keep Fiscal closed on the restored side: `ANPFUEL_FISCAL_ENABLED=false`.
   The copy brings back integration grants that a company revoked after the
   backup, and lacks later writes, payments and refunds. Reopen it only after
   [Fiscal after a restore](../enterprise/fiscal/operations.md#after-a-restore).
9. Smoke the release endpoints, then reopen traffic. Fiscal stays out of this
   step until its own list is done.

## Tracking retention after a logical restore

Migration `000790` records a generation in a one-row materialized view and
its matching receipt in a table. A full `pg_dump` copies the receipt.
`pg_restore` refreshes the view during post-data, producing a new generation.
An ordinary restart checks these two rows once. A process with company
routes keeps its readiness check and application traffic closed on a
mismatch. Liveness remains available. The first replica to lock the receipt
runs tracking retention under the normal per-company scopes, including
legal holds. It acknowledges only after all companies succeed. A failed
pass leaves the old receipt intact and retries. Another replica waits for
the same receipt. A read-only server needs its primary to complete this step.

Finish all three restore sections before launching the API. On the isolated
target, the database owner can inspect the gate without reading any location.

```sql
SELECT r.generation = g.generation AS retention_confirmed
FROM public.tracking_restore_receipt r
CROSS JOIN public.tracking_restore_generation g
WHERE r.singleton;
```

For a full logical backup taken at schema `000790` or later expect exactly
one false value before startup and one true value after successful retention.
If the view is unpopulated, complete the failed post-data stage first.
For a backup taken **before** `000790`, migrate the isolated target through
the current schema first. Installing the migration creates a matching pair,
so it cannot detect that older restore. In this case, or when recovering a
previously unpopulated view, run the following once as the restore owner
before starting the API and verify a false value above.

```sql
REFRESH MATERIALIZED VIEW public.tracking_restore_generation;
```

The serving role cannot refresh the view. If the receipt is missing,
restore the missing table data from the same backup. Never stamp the
receipt manually. If an expired, unheld session is missing its summary,
complete its tracking processing while traffic stays isolated. The gate
will retry retention and preserve the summary. Keep all manual deletion
ledger, object storage and fiscal safeguards in force. This generation
check covers a full logical restore into a fresh database. Physical
restores and data-only loads do not refresh a materialized view. Run
the same owner refresh on an isolated writable target in those cases.

## Empty helpdesk storage

Use this procedure only for a verified daily copy that excludes both
`helpdesk/` and `helpdesk-q/`, with a fresh isolated database and private
storage. Verify the archive list and the destination. Both prefixes must be
empty and dedicated to this recovery. The script cannot inspect object
storage. Never run it for a role switch, a shared or external bucket, an
in-place repair, or an archive with surviving attachments. Keep the original
backup intact. Without proof of these conditions stop and reconcile the
objects with the owner first.

Use the release checkout, the already verified and opened dump, a compatible
PostgreSQL client and the isolated recovery cluster with the original roles
provisioned. Set the connection outside the command line. The example uses
the restore owner and starts from a new database on that cluster. Keep the
API and worker disconnected throughout. Preserve the access grants in the
dump. Discarding the ACLs can restore default public function privileges.

```bash
set -euo pipefail
target="anpfuel_drill_$(date -u +%Y%m%dT%H%M%SZ)"
createdb --template=template0 "$target"
restore_section() {
    pg_restore --no-owner --exit-on-error --section="$1" --dbname="$target" db.dump
}
restore_section pre-data
restore_section data
psql -X -v ON_ERROR_STOP=1 -v empty_private_helpdesk=confirmed \
    --dbname="$target" -f infra/db/restore-helpdesk.sql
restore_section post-data
```

The [offline step](../../infra/db/restore-helpdesk.sql) locks the file table
before the purge trigger and indexes exist. It marks missing ready objects
removed, clears part receipts and expires pending reservations. It preserves
messages, declaration totals, original timestamps and existing purge jobs.
It never disables triggers or adds storage deletions. A retry of an interrupted
upload must reserve again and send all parts. A missing ready file needs a new
upload. The usual hourly, daily and per-report limits still apply.

On any error keep traffic closed. Check the failure before starting over in
another fresh database. After post-data verify the purge trigger is enabled,
the original purge count and message history are intact, no files are ready
or uploaded, no parts are marked received and no reservations are held.
Verify runtime privileges before opening a connection from the application.
Resume at step 2 above, including ledger checks and erasure replay. Run
`bash scripts/tests/test-restore-helpdesk.sh` for a disposable regression test
with synthetic data.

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

## Owner-held recovery copy

Keep an independent, encrypted copy of the application Secrets outside both
servers. A database dump alone cannot reconstruct these values. Only the
owner keeps the decryption key. Use the already required GnuPG executable and
a dedicated, verified recipient fingerprint. The examples below are manual,
outside CI. Never put a key, its clear text, or the encrypted copy in Git.

1. On a trusted machine with encrypted storage, import the public key. Compare
   its full fingerprint over a separate channel. In a protected directory
   prepare a file named `expected`. On each line list the Secret name, a
   space and all its required data key names separated by spaces. List each
   Secret once. Include at least one required key and never include values.
   For example, a synthetic entry is `example-db username password`.
   Both sealing and verification require every named key to have a nonempty
   decoded value. Other fields of the listed Secrets are preserved.
   Check all deployed manifests including optional services, storage, mail,
   billing and monitoring. Compare this inventory separately for both hosts.
   Include only restorable application Secrets, never service-account tokens.
2. Run from the release checkout after setting the owner's fingerprint
   `RECIPIENT` and an unused off-host path `COPY`. Use a read-only context.
   The input and output paths below are outside the checkout. Disable shell
   tracing and core dumps. Do not use a terminal recorder.

   ```sh
   set -euo pipefail
   umask 077
   ulimit -c 0
   mapfile -t names < <(awk 'NF > 1 {print $1}' "$HOME/private/expected")
   (( ${#names[@]} > 0 )) || exit 1
   kubectl -n abastevo-temp get secret "${names[@]}" -o json |
     python3 infra/scripts/recovery-secrets.py seal "$HOME/private/expected" "$RECIPIENT" "$COPY"
   ```

3. Transfer the ciphertext and the independently reviewed inventory to the
   owner's offline computer. Verify that the private key opens the copy,
   and compare the input inventory with the required keys and values during
   an isolated restore. Verification never applies a manifest.

   ```sh
   python3 infra/scripts/recovery-secrets.py verify "$HOME/private/expected" "$COPY"
   ```

   To restore, decrypt only into the isolated recovery environment. Review
   namespace, credentials, endpoints, service isolation and all key names
   before creating anything. Never apply a recovered List to a live cluster.
   Include non-Kubernetes material (host TLS, DNS, signing and deployment keys)
   in a separate owner-held inventory. Repeat on rotation, before retiring a
   server and after changing storage. Verify a new copy before retiring an old one.
   A working copy of the public key on a server is insufficient.

Run `bash scripts/tests/test-recovery-secrets.sh` locally with GnuPG and
Python 3. The synthetic rehearsal covers missing entries, missing or empty
fields, a corrupted ciphertext, a mismatched inventory and refusal to
overwrite a known copy.
