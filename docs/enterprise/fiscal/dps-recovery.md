# Restricted DPS reservation and dispatch recovery

**B-BR-FIS-035 / BUC-FIS-DPS-RECOVER.** Apply [BR-FIS-005 through
008](../modules/fiscal-issuance.md) to one approved Sorriso service DPS.
The private operator workflow is separate from [preview](nfse-preview.md).
There is no HTTP or signed API operation, installed signing credential,
scheduled worker, production environment or default mandate. No authority
call is permitted in the synthetic exercise. Payment grants no authority.

1. Obtain the original reviewed preview, exact digest, operator, draft,
   operation and time-bounded independent approval. Check the current
   company and legal profile under the organization root lock. Confirm a
   single exclusive environment-2 numbering range for the whole issuer
   and series, including external systems. A duplicate organization
   cannot claim the same space. Start at the independently admitted
   number and require exactly the next number thereafter. Do not apply
   this policy to an authority-assigned invoice number.
2. Commit the audit, immutable protected source, draft uniqueness and
   first work item together. A retry needs the same actor and unchanged
   command under fresh authorization. Never recycle numbers on error.
   Preserve a closed or corrected source and refuse new signing or
   submission against it. Recovery of an already sent declaration needs
   its own policy decision, independent of open sales.
3. Persist a signing intent, perform signing outside the transaction,
   then recheck the source, authority, pinned credential and lease before
   appending the exact verified signed bytes. A one-minute signing lease
   fences stale results by revision. No job may send unsigned input.
4. Commit SENDING before the only POST. A failure at this point can
   mean that no request reached Sefin. Never infer this from a timeout.
   Recover only by looking up the original signed declaration. Record
   CHECKING before each lookup. A missing, malformed or ambiguous result
   remains unresolved. Permit at most three lookups, after local minimum
   delays of one, two and four minutes. Wait another eight minutes before
   manual review. These are synthetic operating bounds. Use independently
   approved Sefin limits before any hosted integration.
5. Only a correlated submission rejection can end as REJECTED. Only exact
   matching verified NFS-e bytes can reach MATCHED. Archive the encrypted
   evidence atomically with the terminal transition. Neither outcome in
   a rehearsal establishes legal status. Forward no authority free text.
   Never post a second sale, grant delivery, release a number or change
   stock, period balances or billing in this workflow.

## Operator contract

Use the [restricted national layouts](https://www.gov.br/nfse/pt-br/biblioteca/documentacao-tecnica/producao-restrita)
and [official API directory](https://www.gov.br/nfse/pt-br/biblioteca/documentacao-tecnica/apis-prod-restrita-e-producao)
with the version checks in [national integration](nfse-integration.md).
Only the Sorriso-MT test profile, environment 2 and DPS 1.02 are in scope.
Do not infer municipal adoption, current tax treatment or credential
acceptance from a schema match.

- Bind [DPSWorker](../../../backend/internal/modules/fiscalissuance/adapters/dps_journal.go)
  to an isolated operator pool, organization authority, audit catalog
  including `DPSDefinitions`, vault and a transaction-local
  `DPSAuthorization` implementation. Reject unknown actions and missing
  independent authority. Check the granting authority, reviewer, actor,
  establishment, authorized range, exact command, rules for the service
  date, credential, retention and time window against trusted records.
  No remote calls inside authorization. No such hosted policy is installed.
- Supply the reviewed `DPSPreviewInput` and `DPSApproval` to `Reserve`.
  Pin the exact preview and leaf DER by lowercase SHA-256. Use distinct
  reviewer and operator IDs, a stable operation UUID, an expiry in Unix
  seconds and an approved starting number. Series are 1–49999 and
  declaration numbers 1–999999999999999. The issuer-wide space hashes
  environment, municipality, CNPJ and series. This is sensitive pseudonymous
  data. Database uniqueness cannot fence another issuer system.
- Store the exact protected input, original service facts, approval and
  unsigned bytes together. The private encoder deliberately enumerates
  fields hidden by the public JSON redactor. Rebuild the preview and
  check the audit binding on every read. Preserve serialization and
  layout compatibility when upgrading queued work.
- Invoke `Advance` once per step with the principal and original operation
  ID in the original organization. Only stage, revision and lookup count
  are returned. Use [the transition rules](../../../backend/internal/modules/fiscalissuance/domain/dispatch/dispatch.go)
  and database clock. Do not spin when the step is waiting. RESERVE, SIGN
  and SUBMIT require current write eligibility. The original operator must
  sign and submit. Authorize LOOKUP and OBSERVE separately even after
  normal commercial writes close. WAIT, STOP and ESCALATE also require a
  policy decision. All paths still require the company access policy.
  A suspended company finishes the lookup of a declaration already sent by
  [the lookup-only path](operations.md#operator-process), `Recover`, and
  nothing else. Statutory recovery in production still needs its own review.
- Require an approved signer and independent signature verifier. Use
  [the restricted exchange](../../../backend/internal/modules/fiscalissuance/adapters/nfse/dispatch.go)
  only with a reviewed mTLS client and authority validator. One lookup
  action may involve resolving the key and retrieving the invoice.
  [Evidence binding](../../../backend/internal/modules/fiscalissuance/adapters/nfse/evidence_binding.go)
  checks the link to the exact declaration. Signature, chain, schema and
  authority validation remain the exchange's responsibility. Preserve only
  verified invoice bytes, codes in the official shape and processing time.
  Quarantine REVIEW for authorized investigation. Never issue a second
  operation to work around a lost reply. [Journal outcomes](journal-outcomes.md)
  has the only ways out: abandon an unsent attempt, look up a reviewed one
  again, or correct a proven rejection with one linked successor.

## Storage and recovery

Apply [migration 610](../../../backend/db/migrations/000610_fiscal_dps_recovery.sql)
[the local permit migration](restore-fence.md) and
[migration 625](journal-outcomes.md#storage) before regenerating
runtime grants. Keep the web role outside all three
`org_fiscal_dps_` relations. In the lab a dedicated primary login has the baseline
grants plus SELECT and INSERT on series, jobs and steps. Use forced RLS,
organization scope, read committed isolation and the company lock with
[the reviewed queries](../../../backend/db/queries/fiscal/dps.sql).
Do not grant ownership, bypass, update, delete or truncate. A deployment
still needs separate operator provisioning and least-privilege review.

[The vault](../../../backend/internal/modules/fiscalissuance/adapters/dpsvault/vault.go)
authenticates the format, key version, environment scope, organization,
operation and artifact kind. AES-256-GCM uses a random nonce, up to 1 MiB
of plaintext per artifact and 33 bytes of overhead. Count encryptions
across all workers and rotate **before** the
[Go per-key limit](https://pkg.go.dev/crypto/cipher#NewGCMWithRandomNonce).
Retain prior keys in an independent managed store throughout the required
recovery period. Fail closed if a version is missing. Never log inputs,
identifiers, XML, keys, raw errors or authority text. On rollback stop the
worker and roll back the application only. Preserve migrations 610 and 613, grant
exclusions, audit records, ciphertext and keys.

Run the [PostGIS exercises](../../../backend/internal/modules/organization/adapters/fiscal_dps_integration_test.go)
with the repository's disposable integration database configured.

```sh
cd backend
go test -race -tags=integration -count=1 -run '^TestFiscalDPSJournal|^TestFiscalUpgradeRecoveryAndRuntimeIsolation$|^TestRuntimeScriptMatchesHead$' \
  ./internal/modules/organization/adapters ./internal/platform/migrate ./internal/platform/runtimegrants
```

For the separate restore drill use two disposable clusters and synthetic
keys. Stop at committed SENDING after a simulated lost reply. Revoke and verify all primary permits on the source. Keep the source idle.
Stream a custom dump with `--no-owner --no-acl` and all [transient data
exclusions](../../operations/backup.md), including
`--exclude-table-data=public.fiscal_journal_permits`, into an empty
database via `pg_restore --single-transaction --exit-on-error --no-owner --no-acl`.
Check distinct cluster identities, forced RLS and the restored grant
exclusions before creating the isolated operator. Use [single-operation
admission](restore-fence.md#recovery-admission). Reopen with the same
key versions. Compare ciphertext and signed bytes, deny a different
organization, advance once after the delay and replay. Expect one lookup,
zero new submissions, one sale and one reservation receipt. Confirm the
source remains SENDING. Use only synthetic clock aging in the lab.

The integration fixture simulates the authority response. Separate
`make test-fiscal` checks exercise local mTLS, signatures and pinned
official files when configured. A same-host restore with in-memory keys
does not prove independent key recovery, off-host disaster recovery,
production capacity, recovery objectives, legal archival or homologation.

### Independent controls for the recovered declaration

In the same-host exercise, feed a copy of the recovered bytes directly to
`xmllint --nonet --nocatalogs --noout --schema DPS_v1.02.xsd -` using
[the pinned dependency set](../../../backend/internal/modules/fiscalissuance/adapters/nfse/official_test.go).
In a separate process use the [Java verifier](../../../scripts/fiscal_schemas/VerifyDPS.java)
with the independently retained synthetic public leaf and the same bytes
on stdin, as in [the verifier test](../../../backend/internal/modules/fiscalissuance/adapters/nfse/java_test.go).
Do not extract the trust pin from the recovered document. Leave the archive
intact and change only the service value in memory for each negative test.

| Synthetic vServ | Restricted XSD exit | XMLDSig exit | Meaning |
| --- | ---: | ---: | --- |
| 123.45 | 0 | 0 | Original recovered declaration |
| 123.46 | 0 | 3 | Structurally valid but signed value changed |
| 123.456 | 3 | 3 | Invalid precision and changed signature input |

These results came from a separate local test overlay. The repository
integration command exercises the journal itself. The synthetic response
does not certify a government signature. Before distributed use, monitor
clock skew between workers and PostgreSQL, enforce a bounded operation
budget and prove recovery under clock drift and inter-host failures.
