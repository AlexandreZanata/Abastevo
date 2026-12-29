# Everyday Fiscal corrections

This page owns the rules for changing a mistake after other records already
depend on it. The [ledger](ledger.md) owns the calculation of ordinary postings,
[cash](cash.md) owns payments and [schedules](schedules.md) owns due dates.
Every rule keeps the original row. The journal is append-only: a correction is
always one more row, with its own operation, actor and period check. None of
these commands moves money or changes a document already sent to a tax authority.

## Purchases

**B-BR-FIS-130 / BUC-FIS-130 — Compensating purchase correction.** `REVERSAL`
undoes a purchase only while nothing else moved the item. After a sale or any
other movement, record a `CORRECTION` instead. It names the purchase and carries
two signed differences, one of quantity and one of value, and the stock revision
the operator reviewed. Send both, with zero for the one that does not change.
Refuse both at zero. The corrected purchase must keep a positive quantity and a
positive value, or have zero in both, which means it never happened. A purchase
at zero accepts no further correction.

With the purchase going from quantity `q0` and value `v0` to `q1` and `v1`, and
the item going from `Q` to `Q' = Q + q1 - q0`:

- Refuse `Q' < 0`. Units that already left cannot be uncounted.
- Assume that up to `q` units of the pool come from the purchase. The share still
  held is `round_half_up(v × min(Q, q) / q)`, or zero without units.
- Stock changes by the share after the correction less the share before. It never
  makes the stock value negative, and an item left at zero keeps no value.
- The rest of the value difference belongs to units that already left. Post it as
  a signed adjustment, separate from cost of goods sold and expenses. Never rewrite
  the cost of an old sale.

The value difference always equals the stock change less the adjustment. Example:
100 units bought for 10,000 centavos should cost 1,000. After selling 40 units,
stock falls by 5,400 and the adjustment adds 3,600 to the result.

A purchase accepts several corrections, each against its latest state. The latest
one can be reversed while its closing balance is still the current balance. The
purchase itself can be reversed only when no correction remains active. Two people
correcting the same revision produce one row and one conflict.

**B-BR-FIS-131 / BUC-FIS-131 — Adjusted payable.** The face of the payable stays
the original value. The amount due becomes the corrected value, or zero for a
purchase that never happened. Payments already recorded stay as they are. When
they exceed the amount due the account is `OVERPAID`, the difference is money to
receive back, and only then a `REFUND` is accepted. A higher amount reopens a
settled account. Each correction and each reversal of one adds one to the account
revision. A payment plan holds only while its total equals the amount due. An
older plan stops applying, the balance appears without a due date, and a new plan
must add up to the amount due.

## Draft model

**B-BR-FIS-133 / BUC-FIS-133 — Replace a draft.** A merchandise sale prepared
with the wrong model takes a new draft that names the current one in
`replaces_id` and asks for the other model, 55 or 65. A service has a single
model, so it has nothing to replace. The old draft stays in the journal and
leaves the open list, the monthly count, the product view and the preview. Each
sale has exactly one current draft. Refuse a draft that is not current, the same
model, and a returned or reversed sale.

Once a numbered job uses the draft, its model is fixed, whatever the state of the
job. The job audits the draft as its target, and the reservation and the
replacement hold the same organization lock. Any such event blocks the change.

## Item unit

**B-BR-FIS-135 / BUC-FIS-135 — Change the unit of an item.** An item keeps one
unit while anything recorded in it still counts. Accept another unit in a new
purchase or count only when the balance is zero in quantity and value and every
earlier movement of the item has its own `REVERSAL`. A sale, a return, a use or a
count that was not reversed keeps the unit for good, even with nothing in stock.
The usual path is to reverse the purchase typed in the wrong unit and record it
again. Nothing is converted.

The stock card keeps the undone movements. Its `unit` is the unit at the reviewed
revision, and a movement in an earlier unit carries its own `unit`. The unit can
only differ between two movements when the newer one is an original movement that
starts from zero.

## Bank transactions

**B-BR-FIS-137 / BUC-FIS-137 — Use a reference again.** A `SETTLE` or `REFUND`
holds its bank reference while it is active. After a `REVERSE` the reference is
free, so a payment recorded on the wrong account can be recorded on the right
one. The reversed payment, its earlier match and their digest stay in the
journal. An old match never moves to the new payment.

**B-BR-FIS-138 / BUC-FIS-138 — Divide one transaction.** One bank transaction can
pay several accounts. Record one event per account with the same reference and the
same optional `transaction_centavos`, the full amount in the statement. Without
the field the payment is the whole transaction, as before. Active parts of one
reference must agree on total, method and direction. Their sum never exceeds the
total. A reversal frees exactly its part. The same account can hold more than one
part. The remaining amount of a transaction is not income, an expense or a debt.

Every use takes the next number of its reference and stores the running sum. The
organization lock decides the order, and the unique number and the bound on the
stored sum refuse a writer that skipped it.

**B-BR-FIS-139 / BUC-FIS-139 — Check a divided transaction.** The statement has a
single line for all parts. A `MATCH` of one part therefore takes the total of the
transaction as its evidence, and still changes only that part. The reviewed
[statement batch](cash.md#reviewed-statement-batches) proposes one account per
line, so it returns `UNRESOLVED` for a divided transaction. Check each part in its
own account.

## Checks

```sh
(cd backend && go test ./internal/modules/fiscalissuance/domain/... ./internal/modules/fiscalissuance/application ./internal/modules/fiscalissuance/adapters/http)
(cd backend && go test -race -tags=integration -run '^TestFiscal(PurchaseCorrection|CorrectedPurchase|DraftReplacement|UnitChange|ReferenceAfterReversal|DividedTransaction)' ./internal/modules/organization/adapters)
(cd backend && go test -race -tags=integration -run '^TestFiscalEverydayUpgrade' ./internal/platform/migrate)
(cd business-web && npm run build && EMP_EXPORT_BROWSER=0 python3 -B tests/fiscal_correction.py --chrome)
```
