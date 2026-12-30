# Restricted model 55 reservation and recovery

**B-BR-FIS-039 / BUC-FIS-MT-03.** For the [Sorriso goods
rehearsal](goods-preview.md), reserve one synthetic NF-e 55 number and
one synchronous lot together with the audited source, operator, independent
review and a first durable work item. Restrict to normal issuance,
environment 2, UF 51, synthetic organizations and a private operator
connection. No public command, credential import, automatic dispatch,
real transmission, release, legal effect or second posting of the sale.

1. Require current authority under the organization root lock. Match the
   approved unsigned digest and freeze the exact input, establishment,
   product, NCM reference and sale revisions. Recheck the open source for
   signing and submission. Replays require the original command and actor.
2. The issuer namespace covers environment, UF, full establishment CNPJ
   and model. Claim it for one organization and establishment. Sequence
   the lot there and the invoice number within that issuer and series.
   Exclude cNF, issue month, draft and organization from the natural key.
   Pin the independently approved initial numbers and consume only each
   next number. Stop at the limit without wrapping or recycling. Refuse
   a second reservation for any operation, number or lot. A draft gets a
   second one only as the [linked successor](journal-outcomes.md) of a
   proven rejection.
3. Keep immutable encrypted source, signed bytes and matched evidence in
   separate authenticated contexts isolated from DPS. Persist each intent
   before external I/O. A stale signing lease can be replaced, but at most
   one sending intent may ever exist. An interrupted or inconclusive attempt
   permits only bounded queries against the original key and digest. Apply
   [the protocol decision](nfe-integration.md#protocol-decision) to every
   match. Persist the exact SOAP and nfeProc together and revalidate both
   on recovery. A lookup needs its own current grant after the sale closes.
4. Use append-only, organization-scoped records and a separate worker role.
   Never give serving connections access to these tables. Fence stale
   results by revision. Terminal progress discloses only stage, revision
   and query count. Test independent workers, collisions, interruption,
   recovery and denial with disposable PostgreSQL/PostGIS and synthetic
   evidence. No real issuer is admitted.

## Numbering and authority

Check the MOC [natural key, section 2.2.7](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/VisaoGeral.html),
[batch field AP03](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/NFeAutorizacao.html)
and [duplicate outcomes 204 and 539](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/RegrasDeValida%C3%A7%C3%A3o.html)
alongside the [MT service directory](sorriso-mt.md). Recheck effective
technical notes and local rules before changing the scope. Neither a new
access key nor a duplicate response proves that a fresh sale or send is
permitted. The following limits are local rehearsal decisions.

- Use one normal, synchronous 4.00 NF-e per lot, Sorriso 5107925, model 55.
  The [two counters](../../../backend/internal/modules/fiscalissuance/domain/goods/numbering.go)
  admit series 1–889, numbers 1–999999999 and lots 1–999999999999999.
  The initial pair is explicit. Reuse the starting pins across the life of
  the sequence. The next lot spans all of this issuer's series. A series
  can start independently. Refuse changed pins, skipped values, exhaustion,
  a second company claiming that CNPJ or a new CNPJ on the same establishment.
  The issuer fingerprint is sensitive. It cannot prevent another system
  from consuming the same sequence. Reconcile prior allocations separately.
- Construct [NFeWorker](../../../backend/internal/modules/fiscalissuance/adapters/nfe_journal.go)
  privately with an independent pool and `NFeDefinitions` in its audit
  catalog. Require transaction-local `Authorize` checks against an
  independent mandate, reviewed range, credential, effective tax treatment,
  operation, original facts, operator and reviewer. Deny unknown actions.
  Supply the original `GoodsPreviewInput` and `NFeApproval`, with a stable
  operation UUID, different reviewer, lowercase SHA-256 hashes of the
  preview and signing leaf DER, and an expiry in Unix seconds.
  Require [BatchPolicy](nfe-integration.md#private-adapter-and-release-boundary)
  for the original and the evidence. These ports are trusted dependencies.
  Only synthetic implementations are exercised. Keep policy checks local,
  bounded and free of network calls during transactions.
- `Reserve` atomically records `fiscal.nfe.reserved`, the claims, protected
  input and first step. Use the original principal and operation to retry a
  lost commit response. Require an unchanged source and current permissions.
  A conflict calls for investigation. Never issue a new operation to work
  around an ambiguous result.

## Restart procedure

Invoke [Advance](../../../backend/internal/modules/fiscalissuance/adapters/nfe_dispatch.go)
once with the principal and original operation. Read the database clock and
latest revision under the organization lock. Stop on clock regression or
integrity failure. The [state machine](../../../backend/internal/modules/fiscalissuance/domain/dispatch/dispatch.go)
decides each next action. The service commits intents before releasing
the lock for signing or transport. A later transaction rereads the attempt
and fences stale completions. No ledger or stock correction runs here.

| Last durable stage | Authorized action |
|---|---|
| `RESERVED` | Recheck the original operator, open sale and mandate. Commit `SIGNING` before signing. |
| `SIGNING` | A result must match the current revision, leaf and original, within one minute and before expiry. After the lease, only a newly authorized signing attempt can replace it. |
| `SIGNED` | Recheck authority and the frozen original. Commit the sole `SENDING` before invoking the synthetic submitter. Even a crash before the first byte consumes this intent. |
| `SENDING`, `UNCERTAIN`, `CHECKING` | Permit at most three lookups with minimum waits of one, two and four minutes from the last step. Append `CHECKING` first. Use only the original access key and digest. An interrupted check consumes its slot. |
| Three checks without a match | Wait at least eight more minutes, then record `REVIEW`. Quarantine for authorized reconciliation. Never release the number, retry the batch or infer rejection. |
| `RESERVED`, `SIGNING`, `SIGNED` with an operator command | Record `ABANDONED` under [B-BR-FIS-120](journal-outcomes.md#rules). |
| `REVIEW` with an operator command | Up to three more audited lookups under [B-BR-FIS-122](journal-outcomes.md#rules). Never a submission. |
| `MATCHED`, `REJECTED`, `ABANDONED`, `REVIEW` | Stop. Revalidate the sealed receipt or refusal before returning progress. No legal or accounting status follows from a simulation. |

Authorize `WAIT`, `STOP`, `ESCALATE`, `LOOKUP` and `OBSERVE` independently,
including when the sale has since closed. Company access is still required.
If observation is denied or an update fails after I/O, resume at the last
committed stage. A missing credential, expired approval before send, time
drift or unsupported authority outcome requires operator review. A suspended
company can only finish a lookup, by [`Recover`](operations.md#operator-process).
No other automated recovery override is installed.

## Storage and restore drill

[Migration 612](../../../backend/db/migrations/000612_fiscal_nfe_recovery.sql)
adds four forced-RLS relations for issuers, series, jobs and steps. It
revokes direct default grants on those four new tables before commit.
Apply [migration 613 and the local permit rules](restore-fence.md)
before starting any private worker. Apply the [runtime role script](../../../infra/db/runtime-role.sql) and
verify effective table, inherited and column privileges independently,
including on the three older [DPS tables](dps-recovery.md). Migration 612
does not repair previous defaults on existing tables;
[migration 640](operations.md#append-only-history) does it for both journals.
The serving role must have no access to either journal. Use a separate non-owner operator
without RLS bypass. On the four new relations a primary operator needs
scoped SELECT and INSERT only. A recovery operator can append only the
approved step columns and receives no numbering or job writes. Deny UPDATE, DELETE and TRUNCATE. Keep database owners and
backup administrators outside the serving process.

[GoodsVault](../../../backend/internal/modules/fiscalissuance/adapters/dpsvault/goods.go)
uses versioned AES-256-GCM with random nonces and authenticates the format,
key version, NF-e environment, organization, operation and artifact kind.
Keep independent keys outside database backups. Count all seals per key
across processes and rotate before 2^32. Retain previous versions through
the recovery window. Each plaintext is limited to 1 MiB plus 33 bytes of
envelope overhead in storage.

| Kind | Authenticated content |
|---|---|
| `UNSIGNED` | Exact private v1 JSON projection of the approval, input, product, issuer and XML. Rebuild the preview, check the audit hash and every binding on read. Preserve the original serializer for queued work. |
| `SIGNED` | Exact signed document, up to 16 KiB. Require the approved signing leaf and independent verification of the signature, trust and dated layout. |
| `MATCHED` | Version byte 1, 32-byte transport certificate digest for a lookup (zeros for synchronous capture), four-byte big-endian SOAP length, original SOAP and exact `nfeProc`. Rebuild and compare the complete receipt on read. |
| `REJECTED`, `OBSERVED` | The [version 2 reply](journal-outcomes.md#storage) without an `nfeProc`. |

Run from `backend` with disposable local PostGIS databases only. Configure
`ANPFUEL_TEST_DATABASE_URL` for the source fixture. For the second command
use two different local Docker clusters with distinct system identifiers,
`postgres` logins and distinct ports bound to `127.0.0.1`. Supply the full
container IDs as `NFE_SOURCE_CONTAINER` and `NFE_RESTORE_CONTAINER`.
Set `NFE_RESTORE_DATABASE_URL` to an empty `nfj_restored` database on the
second cluster with no fallback host. Use `sslmode=disable` only for this
isolated loopback lab. Never print these URLs. Use a fresh target per run.
For the restore drill, set `NFE_XSD_ZIP` to the reviewed [010i v1.02
archive](nfe-validation.md) and install Java 21 and xmllint at
`/usr/bin/java` and `/usr/bin/xmllint`. Both controls are mandatory.

```sh
go test -race -count=1 -tags=integration -run '^TestFiscalNFe' ./internal/modules/organization/adapters
NFE_JAVA_VERIFY=1 go test -race -v -count=1 -tags=integration,fiscalrestore -run '^TestFiscal(NFeJournalRestore|DPSRecoveryAdmission)$' ./internal/modules/organization/adapters
```

The [restore test](../../../backend/internal/modules/organization/adapters/fiscal_nfe_restore_integration_test.go)
uses a synthetic lost reply, a custom-format dump with the transient-data
exclusions in [backup.sh](../../../infra/scripts/backup.sh), a single
transaction restore without owners or ACLs, and new grants. Require the
source to stay in `SENDING` and the destination to reach `MATCHED` with
identical sealed source and signature, one inquiry and zero resubmissions.
Three sales, three reservations and their existing postings remain intact.
The second signed lot is consumed by a synthetic receiver on the source
only after the copy. Its restored SIGNED state cannot cause a second
submission. A third RESERVED operation cannot reach the signer. Revoke
primary authority on the source before admitting a single lookup in the
target. See the [recovery procedure](restore-fence.md#recovery-admission). The destination worker lacks signing and sending functions.
Both clusters share a host. The synthetic vault key stays in memory and
the restored worker has a fresh connection pool. The test process still
holds the ephemeral signing key. This cannot establish independent key
recovery. The [transport](../../../backend/internal/modules/organization/adapters/fiscal_nfe_transport_integration_test.go)
is an isolated simulation of SOAP over mutual TLS 1.3. It closes the
socket after comparing the whole lot, before returning any bytes. Only
one original-key lookup may follow. Replaying the terminal observation
must cause no traffic.

Before any hosted use, demonstrate off-host restoration and key custody,
clock discipline, mandate revocation, reconciliation of reservations
after a stale backup, suspension handling and protected retention of
ambiguous evidence. An older snapshot can omit a committed send. Keep
**all signing and submission disabled on a restore** until independently
reconciled. Verify effective WSDLs, issuer accreditation, tax profile and
authority behavior in the authorized environment. NFC-e and DPS follow
separate profiles.

## End-to-end verification of the stored original

**B-BR-FIS-041 / BUC-FIS-MT-04.** Use an ephemeral signing key only in
tests. For every model 55 journal signature, before storage and on every
read, independently verify the tightly constrained compact signature on
the exact approved preview. Pin the approved public leaf and match the
digest returned by the independent policy. A permissive policy alone
must never admit an invalid signature. Preserve the separate policy
requirement for provenance, trust, revocation, law and authorization.
Do not accept an arbitrary XML input, a caller-selected algorithm, any
external reference or an alternative transformation.

Exercise one synthetic sale through the company API, the private operator,
the encrypted journal, a lost reply on mutually authenticated loopback,
transactional restoration to a second cluster, one authenticated lookup
and recovery of the exact original and processed bytes. Require separate
offline XSD and Java controls over those same bytes. Altering a signed
value, a protocol, the pin or a signature must fail the appropriate check.
No submitted taxpayer data, network access to MT, legal status, deployed
signer or credential import is permitted by this exercise.

### Compact verification boundary

The [private verifier](../../../backend/internal/modules/fiscalissuance/adapters/nfe/compact.go)
restricts the [MOC profile](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/VisaoGeral.html)
to the exact output of `PrepareGoods` and the unprefixed, expanded XMLDSig
fixture. The following additional limits are engineering choices for the
synthetic cohort. They do not define legal eligibility.

- Before consuming numbers, require a matching SHA-256 of a DER X.509 v3
  end-entity certificate up to 4 KiB, valid at the stated issue instant,
  with digital signature usage, no unhandled critical extensions and a
  2048-bit RSA key with exponent 65537. Screen the same profile again
  before signing and submission. A matching hash alone is insufficient.
- Rebuild the one infNFe target from the frozen sale. For inclusive C14N
  inherit the default namespace, place Id before versao and restore literal
  text quotes. This works solely for the fixed elements, attributes and
  printable fields of this serializer. Review any serializer change with
  the independent verifier. Rebuild SignedInfo with the one local reference,
  enveloped-signature and C14N 1.0 transforms. Require exact bytes including
  the canonical base64 values. No input-directed algorithms or dereferencing.
- Restrict SHA-1 to the legacy XML digest and RSA signature verification.
  Retain separate SHA-256 fingerprints for the artifact and approved leaf.
  Require the separate policy even on replay. The verifier cannot establish
  ICP-Brasil trust, ownership of the establishment, non-revocation or consent.
- After decryption on the target, compare the complete receipt framing,
  peer fingerprint, SOAP capture and processed document. Outside database
  transactions, run the [independent checks](nfe-validation.md) on the
  restored original, the exact transmitted batch and the restored nfeProc.
  The XSD tests use the pinned 010i v1.02 package with local root declarations
  for the batch and processed document. Java checks the original and the
  processed document against the separately retained public leaf. The
  protocol is outside the signed infNFe. The Java protocol check compares
  the expected synthetic fields and cannot authenticate an authority.

| Change after recovery | Expected schema result | Expected independent Java result |
| --- | --- | --- |
| Original and processed bytes unchanged | Accept | Accept |
| Change the signed total by one cent | Accept | Reject |
| Change status 100 to 204 | Accept | Reject |
| Shorten the protocol number to one digit | Reject | Reject |
| Change one base64 character in the signature | Accept | Reject |
| Change only the independently retained leaf | XML unchanged | Reject |

Run the separate adapter and journal checks. A skipped WSDL test leaves the
respective MT contract unverified. Keep the sandbox and government release
decisions separate.

For BUC-FIS-MT-04 also verify the signed subtree in the actual captured
SOAP request. Use default namespaces for the synthetic SOAP 1.2 envelope
and the service wrapper. With inclusive canonicalization a new inherited
prefix can change the signed node set even if the standalone invoice bytes
are identical. Require a negative control with a prefixed envelope and a
separate lot mismatch control. The envelope and lot are outside infNFe.
The test compares the expected synthetic route and lot independently.
