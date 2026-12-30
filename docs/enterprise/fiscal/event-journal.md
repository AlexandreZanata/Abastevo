# Synthetic event journal: cancellation, letter and substitution

**B-BR-FIS-215 to 222.** A private, append-only journal for events 110111
(cancellation), 110110 (correction letter, 55) and 110112 (cancellation by
substitution, 65) of the documents in the [55](nfe-recovery.md) and
[65](nfce-journal.md) journal. The [event library](nfe-events.md) decides and
writes each document. This journal adds the history, the single submission and
the recovery of a lost reply.

**Closed in every released binary.** The official event schemas are absent, so
`EventProfile()` is `UNSUPPORTED` and the dispatcher refuses every call. Only a
loopback authority in the database tests can open it. There is no HTTP
operation, no serving grant, no credential and no real transmission. Nothing
here cancels, corrects or replaces an invoice, and nothing changes stock, cash
or revenue.

## Rules

- **B-BR-FIS-215 — One document, linear histories.** An event names one
  `MATCHED` step of the invoice journal. Cancellation and substitution share
  one history per document, because only one of them can end it. Each letter
  sequence is one more step of a second history. The database keeps one row per
  document, history, sequence and attempt, with a reference to the exact
  predecessor step.
- **B-BR-FIS-216 — Sealed decision.** The reservation seals the approval, the
  request, the reviewed rule, the facts, the database instant, the lot and the
  unsigned document. Every read decides again at that instant and requires the
  same bytes. The vault context is separate from both invoice contexts. The
  audit hash covers the approval and the request.
- **B-BR-FIS-217 — Current authority at each intent.** Before the signature and
  before the submission the worker reads the invoice, the other events, the
  reviewed rule and the facts again at the database clock. The result must be
  the approved document. An event past its reviewed term is never sent. The
  worker takes the protocol, the authorization time and the substance from the
  sealed invoice evidence, never from the caller. Circulation, receivable,
  blocking events and an unanswered original come from the `Facts` port. An
  unknown answer refuses.
- **B-BR-FIS-218 — Order.** A registered or unresolved cancellation or
  substitution refuses every other event of the document. An unresolved letter
  refuses only the next letter, because the term of a cancellation is short. A
  new letter needs the registered letter before it and repeats all its fields.
  Another attempt with the same sequence needs a predecessor that is `REJECTED`
  or `ABANDONED`, named in the approval. At most five attempts per sequence.
- **B-BR-FIS-219 — One submission, then lookups.** The stages and limits are
  those of the invoice journal, including [abandon and
  reopen](journal-outcomes.md#rules). The table below decides each reply. A
  lost reply leads only to a consultation of the document. It matches when the
  reply holds exactly our signed event with its own ordinary registration. An
  absent event, another event with the same key or any other status decides
  nothing. No path leads back to a submission.
- **B-BR-FIS-220 — Profile gate.** The dispatcher refuses while the profile is
  `UNSUPPORTED`. The synthetic gate exists only in files with a database test
  build tag. A configuration, a request or a stored row cannot open it.
- **B-BR-FIS-221 — Return by reference.** After a registered cancellation or
  substitution an operator may link the ledger return of the same sale, once,
  with one audited command. Only the reference is stored. A return stays in the
  [establishment](establishments.md) of its sale, so the link never joins two. The [ledger
  command](ledger.md) alone moves stock and money, before or after the event.
  A letter has no return.
- **B-BR-FIS-222 — Fence and health.** Permits have the family `EVENT`. The
  [restore fence](restore-fence.md) applies without change: a recovery login
  sees one event and can only look it up. The [health check](operations.md#health)
  counts `event_review` and `event_stuck`.

| Reply | Stage |
|---|---|
| Submission, 128 with 135, and the policy accepts the evidence | `MATCHED` |
| Submission, 128 with a [listed rejection](nfe-events.md#xml-and-replies) without a protocol, and the policy accepts it | `REJECTED` |
| Lookup with our exact event and its 135 | `MATCHED` |
| 155 late, 136 unlinked, 573 duplicate, lot-level status, unknown status, silence | `UNCERTAIN`, with the reply sealed when it answers this event |
| Three lookups without a match | `REVIEW` |

`UNCERTAIN` and `REVIEW` never permit a second submission. A person resolves a
late, unlinked or duplicate event outside this journal.

## Use cases

- **BUC-FIS-215 — Request an event.** `Preview` returns the only unsigned
  document that the current facts admit and records nothing. An independent
  reviewer approves its hash. `Reserve` stores the decision with the next event
  lot of the issuer. `Advance` signs and submits once.
- **BUC-FIS-216 — Recover a lost reply.** `Advance` consults the document up to
  three times and then stops in `REVIEW`. `Reopen` adds one audited lookup, at
  most three times. `Open` lists the unresolved events of the whole company and
  `Replies` shows the codes of every sealed reply.
- **BUC-FIS-217 — Link the return.** `LinkReturn` names a registered event and
  the ledger entry that returns the same sale.

The [worker](../../../backend/internal/modules/fiscalissuance/adapters/event_journal.go)
needs a private pool with `EventDefinitions` in its audit catalog, an `EVENT`
primary permit, and an `NFE` primary permit whose grants are only `SELECT` on
the four invoice tables. It never signs or numbers an invoice.

## Sources and local limits

Read on **2026-12-29** in the MOC. The [consultation
reply](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/NFeConsultaProtocolo.html)
repeats `procEventoNFe` zero or more times (field ER10) for cancellations,
letters and EPEC, for up to 180 days after issue. The [event
page](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/RecepcaoEventoGeral.html)
defines `procEventoNFe` as one `evento` and one `retEvento` (ZR01 to ZR05),
gives `idLote` to the author with no use by the authority, and defines 573 by
type, key and sequence. The package PL_010i v1.02 holds no schema for these
messages, so this layout is **UNCONFIRMED** against a schema.

These are local decisions. A fiscal reviewer or an official source can change
them.

| Decision | Reason |
|---|---|
| The sequence of a refused event is used again | The MOC says that a refused event is discarded, but does not state the reuse. **UNCONFIRMED.** |
| Five attempts per sequence | A bound against a loop. No source sets it. |
| Event lots start at 1 for each issuer | The authority does not use `idLote`. |
| 155 and 136 need a person | A late or unlinked registration needs a legal reading first. |
| The original must be in this journal | Substitution also needs a contingency document, which the journal cannot hold. It comes from the `Facts` port. |

## Storage

[Migration 661](../../../backend/db/migrations/000661_fiscal_event_journal.sql)
creates `org_fiscal_event_jobs`, `org_fiscal_event_steps` and
`org_fiscal_event_returns` with forced row security, append-only policies, the
permit pair of the fence and no grant.

| Kind | Content |
|---|---|
| `UNSIGNED` | The sealed decision of B-BR-FIS-216. |
| `SIGNED` | The exact signed `evento`. |
| `MATCHED`, `REJECTED`, `OBSERVED` | One original SOAP reply after the transport pin of a lookup, or zeros. |

No `procEventoNFe` file is built or delivered. The stored invoice stays
`MATCHED` after its cancellation, because the journal is append-only. Read its
events to know whether it is still in force.

## Checks

From `backend` with a disposable PostGIS database:

```sh
go test -race -count=1 -run Event ./internal/modules/fiscalissuance/...
go test -race -count=1 -tags=integration -run '^TestFiscalEvent' ./internal/modules/organization/adapters
go test -race -count=1 -tags=integration,fiscalrestore -run '^TestFiscalEventJournalRestore$' ./internal/modules/organization/adapters
```

The last command copies the journal to a second server between the submission
and its reply. It needs the two containers and the variables of the [NF-e
drill](nfe-recovery.md), an empty destination and no schema package.
