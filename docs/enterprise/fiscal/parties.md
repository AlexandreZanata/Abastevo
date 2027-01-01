# Customers and suppliers

The registry of the people and companies on the other side of a Fiscal
document. It is private to the company, belongs to the beta and issues nothing.
A name, a CPF or an address here is personal data under the
[LGPD](../../security/security-privacy.md). Use fictitious records while the
beta is closed to real issuance.

## Rules

- **B-BR-FIS-230 / BUC-FIS-230 — Content.** A party has a role (`CUSTOMER`,
  `SUPPLIER` or `BOTH`) and a name. Everything else is optional, so that a
  company records no more than a document needs. The server checks the shape
  below and never claims that a person, a registration or an address exists.
- **B-BR-FIS-231 / BUC-FIS-231 — Revisions.** Every change appends a revision
  under the organization lock and names the revision it was made from. A stale
  revision conflicts. Two active parties of one company cannot share a CPF or
  CNPJ (`PARTY_DOCUMENT_TAKEN`). One party holds both roles instead.
- **B-BR-FIS-232 / BUC-FIS-232 — Access.** Company session with whole-company
  `fiscal.ledger.manage`; fresh authentication for each write. No signed client
  has a scope for it, so an integration key never reads or changes a party. In a
  company pilot the document, the state registration and the street address are
  refused. The name, role, indicator and city stay open under the terms that
  already forbid real personal data there.
- **B-BR-FIS-233 / BUC-FIS-233 — Freeze.** An open draft accepts one party
  revision. The choice is an appended row with the exact revision, so a later
  change of the registry never changes the document. Until a numbered attempt
  uses the draft, a new choice, or none, can replace it and the earlier rows
  stay. Afterwards it is refused with `DRAFT_RESERVED`. The party must hold the
  customer role. A replaced draft keeps its own choice; the new draft starts
  without one.
- **B-BR-FIS-234 / BUC-FIS-234 — Agreement.** When a draft has a choice, the
  XML previews compare the typed buyer with the frozen revision in the same
  transaction and refuse a difference (`buyer`, `DIFFERS_FROM_PARTY`). They
  never fill in or correct it silently.
- **B-BR-FIS-235 / BUC-FIS-235 — Personal data.** The list shows only the last
  two digits of a CPF and no address or state registration. The complete record
  is read one at a time. No party value goes to a log, an error, an audit
  target, a URL, a cursor, browser storage or the title of a printed page. The
  command carries a random `privacy_nonce` that is not stored, so the digest
  kept in the audit cannot confirm a guessed CPF.
- **B-BR-FIS-236 / BUC-FIS-236 — Erasure.** Erasing a party appends an `ERASED`
  revision and deletes the personal values of all its revisions in the same
  transaction. It is permanent. The company can erase without an active
  subscription, after its company plan ended and while it is suspended, because
  the person who asks does not depend on any of them. What stays is listed
  under [erasure](#erasure).
- **B-BR-FIS-239 / BUC-FIS-239 — Panel.** The section **Clientes e
  fornecedores** reads nothing until the member searches or opens a draft.
  Closing it, leaving the Fiscal screen, changing company or losing access
  drops the list, the open record and the typed values. A command without an
  answer is the one exception: it stays until its own retry ends or the company
  changes. A company pilot does not see the fields that the server refuses. The
  section shows the frozen revision of a draft, never the current one, and a
  preview form copies it only when the member asks. A refused buyer keeps the
  typed form.

## Fields

| Field | Rule |
| --- | --- |
| `role` | `CUSTOMER`, `SUPPLIER` or `BOTH` |
| `name` | 2 to 160 printable Latin-1 characters, no outer spaces. The goods layout takes 60; a longer name needs a decision before issuance. |
| `document` | Empty, a CPF of 11 digits, or a CNPJ of 14 characters, numeric or alphanumeric. Unformatted, upper case, valid check digits. |
| `ie_indicator` | `1` contributor, `2` exempt from registration, `9` not a contributor |
| `state_registration` | 2 to 14 digits. Required with `1`, forbidden with `2`, optional with `9`. The check digit of each state is not verified. |
| `street`, `street_number`, `district`, `postal_code` | All or none. 2 to 60, 1 to 60 and 2 to 60 printable Latin-1 characters; eight digits other than all zeros. |
| `complement` | Optional, 1 to 60 characters, only with a street |
| `municipality_code` | Seven IBGE digits that start with the code of a state. Required with a street. The code is not looked up in the IBGE table. |
| `supplier_id` | Optional [supplier of the company](../modules/fleet.md), active, only for a role that supplies. If both have a document, they must match. |

The indicator values and the 2 to 14 digits come from the structure package
`PL_010i_v1.02`, `leiauteNFe_v4.00.xsd` (`indIEDest`) and
`tiposBasico_v4.00.xsd` (`TIeDestNaoIsento`), read on 2026-12-29
([origin](nfe-validation.md#official-snapshot)). When each indicator applies is
a question for the accountant and is not decided here.

## Private contract

POST under `/v1/orgs/{org_id}/fiscal/`, JSON of at most 8192 bytes, every listed
key present, no nulls, no others. Empty strings stand for a value not given.

| Operation | Request | Answer |
| --- | --- | --- |
| `parties/list` | Optional `role`, `search`, `cursor` | Up to 50 active parties by name: `party_id`, `revision`, `role`, `name`, `document_kind`, `document_masked`, `municipality_code`. `search` is 2 to 60 characters of the name, or a complete CPF or CNPJ. |
| `parties/read` | `party_id` | The current revision, complete, or its erased state |
| `parties/save` | `schema_version`, `operation_id`, `privacy_nonce`, `party_id`, `expected_revision` (0 creates), `party` | Receipt |
| `parties/erase` | `schema_version`, `operation_id`, `party_id`, `expected_revision` | Receipt |
| `parties/draft` | `draft_id` | The choice of an open draft: `choice` (0 without one), `reserved`, and the frozen party |
| `parties/choose` | `schema_version`, `operation_id`, `draft_id`, `expected_choice`, and both `party_id` and `party_revision` or neither | Receipt. Neither removes the choice. |

`party_id` is a UUID that the caller creates for a new party. `privacy_nonce` is
a random UUID, new for each command and repeated only with the same command. A
repeated command recovers its receipt, also after an erasure, and writes nothing
again. A cursor names a party and a revision, never a name; if that party was
erased between two pages, the list answers `409` and starts again.

Only the current revision of an active party can be chosen. A foreign, unknown
or erased party answers like a missing one.

## What a preview compares

| Draft | Compared with the frozen revision |
| --- | --- |
| Model 55 | CNPJ, postal code, street, number, district, city of Sorriso, indicator `9` and no complement, which is what this rehearsal writes |
| Model 65 | The optional consumer document, both empty or both equal |
| NFS-e | CPF for a person or CNPJ for a company, name, city, postal code, street, number, district and no complement |

A draft without a choice keeps the behaviour it had before. The comparison
covers these panel previews. The private numbering journals of the
[goods](nfe-recovery.md) and [service](nfse-signing.md) rehearsals do not read
the choice yet; see [what remains](#what-remains).

## Erasure

`parties/erase` serves a request of the person, or data that the company no
longer needs. It removes role, name, document, indicator, state registration,
address and supplier link from every revision. A party with an erased state
cannot be read, chosen, changed or restored.

What stays, on purpose:

- the random identifier, the revision numbers, their times and the member who
  wrote them, and the choices of drafts, without any value of the person;
- the audit digests, which the nonce makes useless for confirming a guess;
- a linked record in the company [suppliers](../modules/fleet.md), which is
  another register and is only archived;
- a sealed copy inside a private numbering journal, if an operator rehearsed
  that draft;
- backups, until they expire. A restored copy holds the person again and has no
  record of the erasure, so [the steps after a restore](operations.md#after-a-restore)
  ask each company to repeat it.

An issued document has a legal retention that would forbid part of this. None
can exist in the beta, so nothing here is held back. **Before issuance opens**,
the owner, an accountant and the privacy reviewer must decide which frozen
revisions are kept, for how long and under which basis, and the erasure must
then refuse or separate them. Before real data, two more things are missing: a
ledger of erasures kept outside the database, which
[BR-PRIV-011](../privacy-security.md) requires so that a restore does not depend
on the memory of a company, and a rule for a closed company. Closure does not
erase the registry, and afterwards nobody can open the panel to do it. That
period is the same open decision as the other
[Fiscal records](operations.md#append-only-history).

The database enforces it. `org_fiscal_parties` and `org_fiscal_draft_parties`
only accept reading and appending. `org_fiscal_party_details` holds the values,
accepts no change, and allows a deletion only for a party that already has its
`ERASED` revision. [Migration 670](../../../backend/db/migrations/000670_fiscal_parties.sql)
places each rule in the row policies.

Reading a complete record is not written to the audit.

## What remains

- **Receivables by party.** An entry of the ledger does not name its party, and
  this change does not touch the ledger or cash SQL. The missing link is a
  nullable `(party_id, party_revision)` on `org_fiscal_entries` for `SALE`,
  `SERVICE`, `PURCHASE`, `EXPENSE`, `OPENING_RECEIVABLE` and `OPENING_PAYABLE`,
  with the foreign key to `org_fiscal_parties(org_id,party_id,revision)`,
  written by `entries/post`, copied by returns and reversals, and a filter in
  `cash/read` and `cash/agenda`. The choice of a draft can suggest the party of
  its sale; it must not become the link by itself, because a sale may have no
  draft. Filter by `party_id` and not by revision.
- **Numbering journals.** They receive the buyer as reviewed input. The reserve
  step must compare it with the choice, which needs read access to the three
  tables for the restricted operator.
- **Other cities.** Model 55 accepts a buyer in Sorriso only. The [service variants](nfse-preview.md) also accept a buyer in a different supported municipality.
- A longer list of addresses, contacts, payment terms and import are out of
  scope.
