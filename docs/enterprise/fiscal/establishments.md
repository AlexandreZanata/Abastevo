# Establishments in the Fiscal ledger

One company can work in more than one place. Stock, cost and tax documents belong
to one establishment, never to the company as a whole. This page owns the rules
that keep establishments apart. The [ledger](ledger.md) owns the calculation of a
posting, [cash](cash.md) owns payments, [corrections](corrections.md) owns undoing.

## What an establishment is here

Use the declared establishments of the company, table `org_establishments`. That
record already is the legal place: it has a full CNPJ, a parent company with the
same root, an identifier that never changes and no reuse after removal. The
[number series of both rehearsal journals](nfe-recovery.md) already point to it.

An operating unit (`org_units`) is not an establishment. Several units can share
one CNPJ and a unit can be linked to another one later. That would move history.
The unit has one use here: roles are already given per unit, and a unit names its
establishment. The [rules](#rules) B-BR-FIS-207 for a member and B-BR-FIS-208 for a
signed client say who reaches which establishment.

## Rules

**B-BR-FIS-200 / BUC-FIS-200 — One establishment per posting.** Every ledger
posting has exactly one establishment. Payments, payment plans and drafts have
none of their own: they take it from the posting they name, so the two can never
disagree. A posting never changes establishment.

**B-BR-FIS-201 / BUC-FIS-201 — Default establishment.** Postings recorded before a
company had this choice belong to its default establishment. The database keeps
them under the fixed key `00000000-0000-0000-0000-000000000000`, and one
append-only row per company says which declared establishment that key means.

- With one declared establishment, the first new posting writes that row.
- With several and no such row, a person with the finance role for the whole
  company chooses it once. Until then refuse every command that must know the
  establishment with `ESTABLISHMENT_DEFAULT_REQUIRED`. The system never guesses.
- The choice cannot be changed. Move stock with a transfer.
- Without a declared establishment, all postings stay under the key.

**B-BR-FIS-202 / BUC-FIS-202 — Omitted establishment.** A client or panel that
does not send `establishment_id` works as before while the company has one
establishment or none. With two or more, refuse with `ESTABLISHMENT_REQUIRED`.
Count every declared establishment and every withdrawn one that has postings or is
the default. A command that names an earlier record takes the establishment of that
record, so it still works without the field. If it sends the field, both must agree.

**B-BR-FIS-203 / BUC-FIS-203 — Separate balances.** Stock is one pool per company,
establishment and SKU, with its own quantity, average cost and revision. The
opening cash, opening stock, counts, receivables, payables, cash and drafts are
separate too. A sale in one establishment never uses stock of another. An item has
the same unit in the whole company. Product declarations stay per company. A bank
reference also stays unique per company, because one account can serve them all.

**B-BR-FIS-204 / BUC-FIS-204 — Company total.** The monthly report, accounts, cash
movements and the due-date agenda also accept `ALL`. It adds every establishment
and equals the sum of the separate reads. The statement comparison accepts it too,
because one bank account can serve them all. `ALL` needs the role for the whole
company. The cash balance of `ALL` lists each establishment that has an opening and
adds only those. No other read and no write accepts `ALL`.

**B-BR-FIS-205 / BUC-FIS-205 — Transfer.** A transfer moves a quantity of one item
between two establishments of the same legal entity, in one transaction. The
origin gives up `round_half_up(value × quantity / stock)`, or everything when it is
emptied. The destination receives exactly the same quantity and centavos. Revenue,
cost of goods sold, expenses, adjustments and cash do not change in either place or
in the company. Refuse a quantity above the origin's stock, the same establishment
twice, another legal entity, a different unit in the destination, or a result above
the ledger limits. The caller sends the revision of the origin that it reviewed.
Refuse with `TOO_EARLY` a day before the latest active count or opening of the item in
either place, because that count [already holds the move](corrections.md#day-of-the-fact).
The database checks at commit that both sides exist and add up to zero, and that
every stock posting continues the last one of its own pool.

A transfer between different legal entities is a supply, not a move, so it is
refused. A transfer here is a management record and issues nothing. Which tax
document must go with the goods is **UNCONFIRMED**. No official source was opened
for it, and the accountant decides.

**B-BR-FIS-206 / BUC-FIS-206 — Undo a transfer.** A `REVERSAL` that names either
side undoes both, at the original value. It is refused with `STOCK_CHANGED` once
either pool has a later active movement of the item, even when later movements
restore the same quantity and cost. A count that found no difference still
counts as a movement. A reversal and the movement it undoes no longer count.
Record a new transfer back instead of undoing one with later movements.
Neither side can be reversed alone.

**B-BR-FIS-207 / BUC-FIS-207 — Scope of a member.** A role for the whole company
reaches every establishment. An own OWNER-given finance or administrator role for an
operating unit reaches only the establishment that the active unit names. Reads,
postings, payments, plans and drafts of another establishment answer `NOT_FOUND`,
the same as a record that does not exist. A transfer needs both sides. A delegated
unit role, or a unit without establishment, opens nothing. The default
establishment, product declarations, statement checks for the whole company, the
[code search](code-tables.md), [party registry](parties.md), journal status,
[archive](archive.md), [accountant figures and files](accountant.md), signed
clients and the subscription still require company-wide rights. Preparing a
draft requires both the ledger and preparation permissions at the selling
establishment. It confers no right to approve, issue or export a document.

Recovering a receipt requires current access to every establishment of the
original entries. This includes both sides of a transfer or its reversal and
every line of a statement batch. The additional rights for preparing a draft
and opening or reversing cash still apply. An exact retry checks these rights
against the stored entries, even after a unit changes establishment. A later
correction or period close does not prevent authorized receipt recovery.

**B-BR-FIS-208 / BUC-FIS-208 — Scope of a signed client.** A grant can list up to
20 establishments. It reaches those only. A grant without a list reaches only the
default establishment, including every grant made before this rule, so a new branch
never widens an old key. The key follows the default: if the company chooses it
only after the grant, the key reaches the chosen one and no other. With two or more establishments the owner must send the
list. A signed client never reads `ALL`. The state of an operation in another
establishment answers `USED_ELSEWHERE`. The same answer covers a transfer
or its reversal unless the grant reaches both establishments. Cash openings
and their reversals are panel-only operations and always answer
`USED_ELSEWHERE` to a signed client ([B-BR-FIS-193](clients.md#confirm-an-operation)).

**B-BR-FIS-209 / BUC-FIS-209 — Documents and withdrawn establishments.** A draft
preview and the [55](nfe-recovery.md), [65](nfce-journal.md) and
[DPS](dps-recovery.md) journals accept only the establishment that made the sale. The
[event journal](event-journal.md) acts on a stored invoice and so on its
establishment. The previews and the journals need the role for the whole company, and
the reports of the journals cover it. An establishment whose declaration was withdrawn
keeps its history and stays readable. It accepts payments, corrections, returns,
counts, withdrawals and transfers out. It refuses purchases, sales, services,
expenses, openings and transfers in with `ESTABLISHMENT_CLOSED`.

## Requests

`establishments/read` takes `{}` and returns the establishments the member can use,
whether requests must name one (`required`), whether the default is still missing
(`default_required`) and whether the member may read the company total (`company`).
It shows a name and the last six characters of the CNPJ, never the whole number.
`establishments/default` takes `{schema_version,operation_id,establishment_id}`.
Both are company routes. Signed clients have neither.

| Field | Requests |
|---|---|
| `establishment_id`, one establishment | `overview/read`, `stock/read`, `stock/history`, `entries/post` |
| `establishment_id`, one establishment or `ALL` | `report/read`, `cash/read`, `cash/movements`, `cash/agenda`, `cash/compare` |
| `destination_id` | `entries/post` with kind `TRANSFER` |
| `establishment_ids` | `clients/grant` |

A cursor works only with the establishment it was opened for. Every other request
names an earlier record, so it has no such field. An entry with `transfer_id` is one
side of a transfer or of its reversal. The other side carries the same identifier.
The [contract](../../../contracts/openapi/v1.yaml) owns the exact fields.

## Panel

The [company panel](panel.md) sends no establishment until the server asks for one,
so a company with a single place keeps its earlier requests and sees nothing new.
After `ESTABLISHMENT_REQUIRED` it reads the list, opens the default establishment and
shows a selector. Every record, read and question then names the selected place. The
choice stays in memory only. Two roots can share both the trade name and the last
six characters of the CNPJ. In that case each choice starts with the last eight
characters of its establishment ID, or its full ID if those endings coincide.
The company cash balance lists each establishment once even when names coincide.

A person who may read the company total also chooses whether the monthly report and
the cash show one establishment or the sum. The sum never registers an opening cash.
Without a default, the panel shows only the one-time choice. The transfer form appears
while another active establishment of the same legal entity can receive stock.

The panel section opens only for a role on the whole company. A member with a role for
one unit has the server rules above, but no screen yet.

## Checks

```sh
(cd backend && go test ./internal/modules/fiscalissuance/domain/site ./internal/modules/fiscalissuance/domain/ledger ./internal/modules/fiscalissuance/application ./internal/modules/fiscalissuance/adapters/http)
(cd backend && go test -race -tags=integration -run '^TestFiscal(DefaultEstablishment|SeparateEstablishments|TransferBetweenEstablishments|Establishment)' ./internal/modules/organization/adapters)
(cd backend && go test -race -tags=integration -run '^TestFiscalEstablishmentUpgrade' ./internal/platform/migrate)
(cd business-web && node --test tests/fiscalsites.test.mjs && npm run build && EMP_EXPORT_BROWSER=0 python3 -B tests/fiscal_sites.py --chrome)
```
