# Exits, evidence and number report of the private journals

Applies to the sealed [DPS](dps-recovery.md) and [NF-e 55](nfe-recovery.md)
journals. Same boundary: private operator worker, environment 2, synthetic
companies, no HTTP operation, no installed credential and no real
transmission. The serving role has no access. These rules add the ways out
of a stuck attempt. They never add a second submission.

## Rules

- **B-BR-FIS-120 — Abandon.** An attempt can end as `ABANDONED` only from
  `RESERVED`, `SIGNING` or `SIGNED`. The history is linear and append-only,
  so such an attempt has no `SENDING` step and nothing left the host. Require
  a primary permit, a reason from the closed list, the revision the operator
  saw and one audited command. The command never needs a current approval, an
  open sale or the original operator, because it creates no document. The
  number stays consumed. A recovery permit can never abandon: a restored copy
  may lack a send that did happen.
- **B-BR-FIS-121 — NF-e rejection.** `REJECTED` needs the reply to the one
  submission, a batch status 104, a protocol for the same access key without
  a protocol number, a matching digest when present and a status in the
  [closed list](#closed-nf-e-list). The independent policy must also accept
  that reply. Seal the original SOAP. Lookups, batch-level refusals,
  duplicates, denials, voided numbers and unknown codes never reject.
- **B-BR-FIS-122 — Reopen a review.** An operator may take an attempt from
  `REVIEW` to `CHECKING` for one more lookup, at most three times in the life
  of the attempt. Each one is an audited command with a reason. The lookup
  uses the original identity and consumes its slot even after a crash. No path
  leads from `REVIEW` to signing or submission. Requires a primary permit.
- **B-BR-FIS-123 — One successor.** After a proven rejection a draft may
  receive one linked successor, with a new operation, review, number and, for
  the NF-e, lot. The approval names the rejected operation. The database links
  the exact `REJECTED` step and refuses any other predecessor stage. A draft
  has at most two attempts. Never reuse the number of the first one. An
  abandoned or uncertain attempt has no successor.
- **B-BR-FIS-124 — DPS evidence.** New DPS evidence uses envelope version 2
  with the exact NFS-e, processing time, alert codes and refusal codes.
  Version 1, the bare NFS-e or the two-field refusal, stays readable without
  rewriting. If metadata would push a valid NFS-e over the size limit, keep
  the document alone in version 1.
- **B-BR-FIS-125 — Replies that decide nothing.** Seal each correlated reply
  that proves neither outcome together with its `UNCERTAIN` step. It never
  changes the next action. A reply for another identity, environment or
  operation, a malformed reply and a transport failure leave no evidence. A
  batch-level NF-e refusal carries no key: keep it as the answer to that one
  submission, never as a rejection. A DPS lookup answered with HTTP 404 keeps
  only the status.
- **B-BR-FIS-126 — Open attempts and gaps.** A primary operator can list the
  attempts of the selected company without a terminal stage, oldest first,
  and for each series the reserved, used, open and unused numbers with the first
  500 unused ones by name. Used means
  `MATCHED`. The gap is reserved minus used. Refuse the report under a recovery
  permit, which sees a single job, and on a sequence with missing rows. List
  at most 100 attempts and say when there are more.
- **B-BR-FIS-127 — Read the reasons.** An authorized operator can read the
  codes and authority time of each sealed reply of one attempt. Never return
  authority free text, XML, identifiers or keys.

## Use cases

| Use case | Steps and result |
| --- | --- |
| **BUC-FIS-120 — Give up an unsent attempt** | Read the open list, submit a [JournalCommand](../../../backend/internal/modules/fiscalissuance/adapters/journal_command.go) to `Abandon`. A concurrent `Advance` and `Abandon` compete for one revision and exactly one wins. If the send won, the command conflicts and leaves no audit event. |
| **BUC-FIS-121 — Correct a rejected document** | Read the reasons, correct the declarations, obtain a new independent review that names the rejected operation in `Supersedes`, then `Reserve` the next number. |
| **BUC-FIS-122 — Investigate a review** | Read the reasons. After the authority recovers, submit a command to `Reopen`. The result is `MATCHED` or `UNCERTAIN`. An uncertain result returns to `REVIEW` after the usual eight minutes. |
| **BUC-FIS-126 — Account for the numbers** | Read `Numbers`. Handle each unused number with the accountant. This system does not send a voiding request. |

An abandoned attempt has no successor, and its draft can no longer be
[replaced](corrections.md#draft-model). The same holds when an approval expires before
the attempt is sent. To obtain a document, return or reverse the sale and
record it again. A successor after an abandonment would be a separate product decision.

A repeated command with the same identifier returns the current progress and
does no work. The same identifier with other content is refused.

## Authorization hook

The worker's `Authorize` port receives these additional actions. Existing
implementations that deny unknown actions stay closed.

| Action | Before |
| --- | --- |
| `ABANDON` | The terminal step of B-BR-FIS-120 |
| `REOPEN` | Each additional lookup of B-BR-FIS-122 |
| `INSPECT` | Reading the codes of B-BR-FIS-127 |

The list and the number report cover several attempts, so they use the company
access policy and the primary permit only.

Reasons are `source_changed`, `approval_expired` or `operator_request` for
abandoning, and `authority_recovered` or `evidence_reviewed` for reopening.

## Wiring

- Implement `RefusalPolicy` in [refusal.go](../../../backend/internal/modules/fiscalissuance/adapters/nfe/refusal.go)
  next to the batch policy. Without it every NF-e refusal stays `UNCERTAIN`.
- Use `Client.Inquire55` as the worker's `Lookup`. It returns a correlated
  reply together with its error. `Lookup55` keeps discarding that reply.
- Give the audit catalog the definitions from `DPSDefinitions` and
  `NFeDefinitions`. They now include the two commands.

## Closed NF-e list

Read on **2026-12-29** in the online MOC. Its [authorization
service](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/NFeAutorizacao.html)
page, section 6, says that a rejected NF-e is discarded and not stored, and
that a denied one is stored. The [validation
rules](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/RegrasDeValida%C3%A7%C3%A3o.html)
mark each code below as mandatory for model 55 and judge only the submitted
document. MT may have its own notes: **UNCONFIRMED** for Mato Grosso.
A tax reviewer must approve this list before any real use.

| Code | MOC rule | Finding |
| --- | --- | --- |
| 207 | C02-10 | Invalid issuer CNPJ |
| 209 | C17-20 | Invalid issuer state registration |
| 213 | F03 | Issuer CNPJ differs from the certificate |
| 228 | B09-20 | Issue date too old |
| 297 | F02 | Signature differs from the calculated value |
| 298 | F01 | Signature outside the standard |
| 502 | A03-10 | Id differs from the key fields |
| 503 | C02-30 | Series outside the CNPJ range |
| 564 | W07-10 | Product total differs from the items |
| 703 | B09-10 | Issued after the receipt time |
| 778 | I05-20 | Unknown NCM |

Kept out on purpose: 204, 205, 206, 218 and 539 show that the number already
has a history; 215 and 225 usually answer for the whole batch without a key;
108, 109, 656 and 999 describe the service. The DPS list in
[wire.go](../../../backend/internal/modules/fiscalissuance/adapters/nfse/wire.go)
is unchanged. Extend either list one reviewed code at a time.

## Storage

[Migration 625](../../../backend/db/migrations/000625_fiscal_journal_outcomes.sql)
extends the two step tables and the two job tables. Existing rows are not
rewritten.

- Steps accept `ABANDONED`, the NF-e `REJECTED`, `REVIEW` to `CHECKING` for
  checks 4 to 6 and an optional sealed reply on `UNCERTAIN`. `command_id`
  links the audit event and is mandatory exactly for the two commands.
- Jobs gain `attempt` and the reference to the predecessor's `REJECTED` step.
  Uniqueness moves from the draft to draft and attempt.
- The restrictive permit policies of [migration 613](restore-fence.md) are
  unchanged. They already refuse the new edges to a recovery login. Do not
  grant it `command_id`. The admission script refuses a login that has it.
- New vault kinds are `OBSERVED` in both scopes and `REJECTED` in the NF-e
  scope. An older release cannot read them. Before rolling back the
  application, stop the workers and keep the database.

| Kind | Content |
| --- | --- |
| DPS `NFSE`, `REJECTION`, version 2 | Byte 2, big-endian header length, canonical JSON header with route, HTTP status, codes, alert codes and processing time, then the exact NFS-e if any |
| DPS `OBSERVED` | Same envelope without a document. Codes outside the official shape are only counted |
| NF-e `REJECTED`, `OBSERVED` | Byte 2, 32-byte transport certificate digest for a lookup (zeros for the submission), then the original SOAP |

## Checks

From `backend` with a disposable PostGIS database:

```sh
go test -race -count=1 ./internal/modules/fiscalissuance/...
go test -race -count=1 -tags=integration -run '^TestFiscalJournal' ./internal/modules/organization/adapters
go test -race -count=1 -tags=integration -run '^TestFiscalJournalOutcomesUpgrade$' ./internal/platform/migrate
```

They cover abandon against send, two concurrent successors, two concurrent
reopenings, a crash after the reopened intent, direct SQL, recovery permits
and old evidence. No authority was called.
