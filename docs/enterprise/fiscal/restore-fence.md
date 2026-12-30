# Issuance after a logical restore

**B-BR-FIS-042 / BUC-FIS-RECOVERY-01.** A backup can predate a committed
send. Never infer permission to issue, sign, allocate or send from the
absence of that event on the restored database. Keep the source and the
destination fenced from external issuance throughout reconciliation.
This applies to the private [NF-e](nfe-recovery.md), [DPS](dps-recovery.md) and
[event](event-journal.md) journals. Keep beta traffic and signed commercial API traffic outside both.

- Default to closed on upgrade and on restore. Establish operator permissions
  separately on the database and omit them from every logical backup.
  The administrator controls grants and permit rows. Operators cannot edit
  either. Bind to the direct login, database and journal, with a finite
  expiry verified against the database clock. Deny role switching and
  mismatched database or login identities. Existing tenant, actor, source,
  mandate, credential, lease and evidence checks remain mandatory.
- A primary permit is required before reserving, signing or sending, even
  if a backup contains an approved, unexpired and correctly signed document.
  Recheck at the durable intent. Never deploy or activate this permission
  automatically. Absence of a permit also prevents retrieval of protected
  evidence through the operator login.
- Allow an administrator to admit a recovery login for one independently
  reconciled organization, operation, reviewer membership and journal.
  Restrict it to the corresponding history and lookup path. Require an
  existing send intent, valid prior stage and remaining lookup budget.
  Permit no signing, submission, direct acceptance from SENDING, rejection,
  fresh number or timestamp override. Any newly appended observation must
  follow a lookup. Old RESERVED, SIGNING and SIGNED snapshots require
  quarantine, even if a later send is known to have occurred elsewhere.
- Test every journal against real PostgreSQL with PostGIS. Exercise direct
  SQL, wrong credentials or scope, expired permission, missing permission,
  primary contention, a stale pre-send copy, a positive post-send inquiry
  and verified replay. Prove that restored grants alone cannot issue.
  Never exercise a live issuer, customer document or governmental service.

## Recovery admission

**BUC-FIS-RECOVERY-02.** A trusted administrator may open one observation
window after independently reconciling the current source with the copy.
Compare the exact family, database, login, organization, operation, assigned
member, audit request hash, SHA-256 of the original sealed SIGNED evidence,
latest stage, revision and consumed lookup count. A signed document with
no recorded send on the destination cannot be admitted. Refuse a stale or
terminal operation, an expired window, broad journal writes, a login with
role memberships, a missing or incorrectly targeted restrictive policy,
an existing permit for that login or any still-active
primary in the family. The administrative command may create one RECOVERY
permit only. It must never grant primary authority, change a job or send
network traffic to an issuer.

### How the database closes issuance

[Migration 613](../../../backend/db/migrations/000613_fiscal_journal_permits.sql)
installs an empty `fiscal_journal_permits` relation. Its owner administers
it. Only the direct login can read its own live permit, with matching role
name, role OID, database name and database OID. A primary can work across
approved organizations within one journal under the existing organization
and application controls. A recovery permit narrows visibility to one job,
its history and the referenced numbering rows. The actor membership also
has to match when appending a recovery step.

| Latest state | Permitted operation under recovery |
| --- | --- |
| RESERVED, SIGNING or SIGNED | No outgoing work. The admission script refuses a pre-send checkpoint. |
| SENDING | Only CHECKING after the established delay. Never accept a direct response in this mode. |
| CHECKING | Record MATCHED or UNCERTAIN from the approved inquiry, or follow the stale claim rules. |
| UNCERTAIN | Reuse the original identity and remaining lookup budget. |
| CHECKING or UNCERTAIN with three checks consumed | The current operator may only escalate the expired work to REVIEW or finish a live observation. No new admission from an exhausted checkpoint. |
| CHECKING or UNCERTAIN after a reopened review | Finish a live observation only. Escalate with a primary permit. |
| MATCHED, REJECTED, ABANDONED or REVIEW | No sending or automatic restart. A retained permit can see its existing terminal result. It cannot use a [journal command](journal-outcomes.md), because the restored copy may lack a later step. |

The [restrictive INSERT and SELECT policies](https://www.postgresql.org/docs/18/sql-createpolicy.html)
intersect the existing forced organization policies on all ten journal
relations. [The explicit preflight](../../../backend/db/queries/fiscal/permits.sql)
also checks for primary authority before a reservation replay, signing or
submission. A compromised database administrator, a live process holding
a prior committed intent, or an independent issuer is outside this fence.

The permit table is [unlogged](https://www.postgresql.org/docs/18/sql-createtable.html).
After an unclean shutdown assume all grants of this kind are lost.
A clean restart can retain rows. Do not assume that unlogged means absent
from a dump. All three [backup paths](../../operations/backup.md) explicitly
use the [pg_dump exclusion](https://www.postgresql.org/docs/18/app-pgdump.html)
`--exclude-table-data=public.fiscal_journal_permits`. Database names and
OIDs can coincide on another server. For any other backup source, a
physical copy, failover or an older dump, isolate the target, apply the
reviewed migration set and verify the permit table is empty before opening
any operator connection. Stop if evidence is missing. A stale backup alone
cannot establish that no send took place.

### Private administrator procedure

1. Quiesce both sides, take the old issuer offline, revoke primary access
   and resolve in-flight leases. Independently reconcile the source job,
   its authority exchanges and every later lookup. Preserve immutable
   evidence. Require a trusted current checkpoint outside the restored
   copy. If the source is unavailable, do not reconstruct it from the
   target. Keep all ambiguous operations quarantined.
2. On the isolated destination check the migration inventory, server
   identity, empty local permit table and effective ACLs, including PUBLIC,
   inherited and column privileges. Use a fresh direct non-owner login
   with no memberships, no schema creation, privileged attributes or
   other journal access. Grant SELECT on the permit table and the intended
   journal only. Grant INSERT solely on the step columns `org_id`,
   `operation_id`, `revision`, `actor_membership_id`, `stage`, `checks`,
   `prior_revision`, `prior_stage`, `prior_checks`, `evidence_box`.
   Never grant the timestamp column. Revalidate the account, membership,
   entitlement, mandate and company locks through the independent
   application authority. The NF-e test includes synthetic baseline
   application grants for these checks. Review a minimum production
   authority profile separately. The DPS script test uses a journal-only
   observer without baseline application grants. An event observer reads the event
   jobs and steps only. The script refuses one that can read the return links or
   the invoice journal.
3. As the permit table owner in a private, non-interactive psql session,
   use [the admission script](../../../infra/db/fiscal-recovery.sql).
   Disable startup files, tracing, command history and echo. Supply
   validated psql variables on protected standard input, never as
   command-line values. Use a reviewed connection profile. Never paste
   untrusted psql directives or use a taxpayer document as input.
   The script authenticates no external party. The reviewer must verify
   the checkpoint source, the login and intended assignment independently.

| Input | Required source |
| --- | --- |
| `operator_login`, `target_database`, `family` | Authorized local login, independently verified destination and NFE, DPS or EVENT |
| `org_id`, `operation_id`, `member_id` | Approved company, original operation and active recovery member |
| `request_hash` | The original reservation audit hash |
| `signed_sha256` | Lowercase hexadecimal SHA-256 of the exact sealed SIGNED evidence box in the independent checkpoint |
| `last_stage`, `last_revision`, `lookup_count` | Latest reconciled source row, including consumed attempts |
| `expires_epoch` | Independently approved end of the recovery window in Unix seconds |

4. Check the exit status and actual permit row. The transaction serializes
   admissions and checks the frozen journal. A failed or repeated request
   cannot renew, replace or elevate a permit. Run the approved observation
   through a separate process with no signing or sending capabilities.
   The database restricts work in addition to the operator configuration.
   Keep a record of the approval, evidence and outcome outside the local
   permit table. Do not record document contents or credentials in logs.
5. Stop the observer, wait for pending work to settle, remove its permit
   and grants, and confirm loss of visibility. Removing a permit cannot
   recall an external request already in flight. Keep the source fenced.
   Neither a completed lookup nor a restored database permits resumption
   of numbering. Require separate operator and fiscal approval before any
   future activation. There is no primary activation script for a restored
   copy. The [synthetic one](operations.md#activation) refuses it while a
   recovery permit exists, and is for a disposable database only.

### Reproduce with disposable data

Use the [two-cluster setup](nfe-recovery.md#storage-and-restore-drill).
The explicit restore tag runs the real psql script only against verified
loopback Docker containers. Start with an empty destination for each run.
From `backend/` run the normal integration tests first.

```sh
go test -race -count=1 -tags=integration -run '^TestFiscalNFe|^TestFiscalDPSJournal' ./internal/modules/organization/adapters
go test -race -count=1 -tags=integration -run '^TestFiscal|^TestRuntimeScript|^TestMigrationJobAddsRuntimeGrants' ./internal/platform/migrate ./internal/platform/runtimegrants
NFE_JAVA_VERIFY=1 go test -race -count=1 -v -tags=integration,fiscalrestore -run '^TestFiscal(NFeJournalRestore|DPSRecoveryAdmission)$' ./internal/modules/organization/adapters
```

The [NFC-e](nfce-journal.md) and [event](event-journal.md#checks) drills use the same
two containers. Run each one alone, with an empty destination.

The DPS script test uses an isolated source fixture. The other drills copy
between clusters. All run locally, with synthetic keys in one test
process. No independent key recovery, off-host continuity, real provider
authorization, legal review or hosted operation follows from these checks.
The [synthetic restore drill](operations.md#restore-drill) covers the encrypted
copy, a separate key file and a destroyed source, still on one computer.
