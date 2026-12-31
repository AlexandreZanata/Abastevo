# Everyday Fiscal corrections

This page owns the rules for changing a mistake after other records already
depend on it. The [ledger](ledger.md) owns the calculation of ordinary postings,
[cash](cash.md) owns payments and [schedules](schedules.md) owns due dates.
Every rule keeps the original row. The journal is append-only: a correction is
always one more row, with its own operation, actor and period check. None of
these commands moves money or changes a document already sent to a tax authority.

## Purchases

**B-BR-FIS-130 / BUC-FIS-130 — Compensating purchase correction.** `REVERSAL`
undoes a purchase only while no later movement of the item remains active in
that establishment. A sale followed by a return still counts even if the stock
returns to the same quantity and value. A sale undone by a reversal does not.
After any active movement, record a `CORRECTION` instead. It names the purchase and carries
two signed differences, one of quantity and one of value, and the stock revision
the operator reviewed. Send both, with zero for the one that does not change.
Refuse both at zero. The corrected purchase must keep a positive quantity and a
positive value, or have zero in both, which means it never happened. A purchase
at zero accepts no further correction. After a later count, correct only the value
or [undo the count first](#day-of-the-fact).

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

A signed difference is only right for the purchase state it was computed from. Send that
state in `expected_acquired_quantity_milli` and `expected_acquired_value_centavos`: the
quantity and value in force that the operator reviewed. Both are positive, and one never
comes without the other. When either differs from the state in force, refuse with
`STOCK_CHANGED`, even if the stock revision is the latest one. The panel always sends
them. They stay optional for older clients, whose commands and receipts do not change.
Such a client must read the purchase and the item at the same moment.

**B-BR-FIS-131 / BUC-FIS-131 — Adjusted payable.** The face of the payable stays
the original value. The amount due becomes the corrected value, or zero for a
purchase that never happened. Payments already recorded stay as they are. When
they exceed the amount due the account is `OVERPAID`, the difference is money to
receive back, and only then a `REFUND` is accepted. A higher amount reopens a
settled account. Each correction and each reversal of one adds one to the account
revision. A payment plan holds only while its total equals the amount due. An
older plan stops applying, the balance appears without a due date, and a new plan
must add up to the amount due.

## Returns by quantity

**B-BR-FIS-275 / BUC-FIS-275 — Customer return.** For a merchandise sale,
post `CUSTOMER_RETURN` with `corrects_id` pointing to the original sale,
a positive `quantity_milli` and the reviewed stock `expected_revision`.
The server resolves the item, unit and establishment under the company lock.
Apply the same access, day, count, period and receipt checks as for an ordinary
return. Refuse a changed revision, an exhausted or reversed source, a different
place or more than the remaining quantity. A full `RETURN` still works on an
untouched sale or service. A service has no quantity.

Use cumulative round-half-up on each original total. For quantity Q, total V
and returned quantities A before and B after this operation, the share is
`round(V × B / Q) − round(V × A / Q)`. Calculate revenue and cost separately.
Restore units and original cost to stock, even when the current average differs.
Subtract the shares from revenue and cost of sales. Three equal returns of
a sale for 100 centavos costing 41 restore 33, 34, 33 of revenue and 14, 13,
14 of cost. A share can round to zero. The final one absorbs the residual.

**B-BR-FIS-276 / BUC-FIS-276 — Supplier return.** Use `SUPPLIER_RETURN`
with the same fields, naming a purchase. Freeze the latest corrected purchase
quantity and value at the first return. Reduce the payable by the share of that
value. Remove units at the pool's current moving average, refusing insufficient
stock. Report the credit less the removed carrying value as a separate signed
inventory adjustment. For a credit of 50 against 60 of stock this is −10.
Leave cost of sales and expenses unchanged.

**B-BR-FIS-277 / BUC-FIS-277 — Remaining obligation.** Each return is a
new immutable posting. Store the remaining quantity and face after it. The
overview marks the source with `returned: true` and gives the remaining
`acquired_quantity_milli` and `acquired_value_centavos` even at zero.
After a quantity return, accept further quantities only against the remainder.
Block a second full compensation, a change of basis by purchase correction
or undo, and preparation or use of a sale draft. Keep any earlier evidence.
Advance the original account revision once, preserving payments. An excess
becomes a refund in the opposite direction. Recheck plans, outstanding amounts
and closure against the reduced amount. Two commands reviewed at the same
revision can commit only once. An exact authorized retry recovers its receipt.
A failure leaves neither stock, audit nor account effects.
A quantity return has no undo, and the panel says so before the confirmation.

These are management calculations on synthetic records. Statutory handling
of returned goods remains UNCONFIRMED. No payment or tax event is sent.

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
starts from zero. In the panel, undone movements in an earlier unit never block a balance
lookup or a purchase correction.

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

## Openings

An opening records what the company already had before it started to use Fiscal.
It has no revenue, cost, expense or adjustment, so it never changes the result.
It counts as one entry of its month. Undo it with a `REVERSAL` and record it again.

**B-BR-FIS-141 / BUC-FIS-141 — Opening stock.** `OPENING` takes an item, a unit, a
positive quantity and a positive total value, and creates no payable. Accept it
only before the first movement of the item, or when every earlier movement was
reversed and the balance is zero. After any other movement use a `COUNT`, whose
difference is a result. The value starts the average cost of the item.

**B-BR-FIS-142 / BUC-FIS-142 — Opening accounts.** `OPENING_RECEIVABLE` is money that
a customer already owed and `OPENING_PAYABLE` a debt that already existed. Both take
only an amount. They behave as any other [account](cash.md): partial payments, due
dates, refunds after a reversal and the company closing check. They are not a sale,
so they accept no return and no tax document draft.

**B-BR-FIS-143 / BUC-FIS-143 — Opening cash.** `OPENING_CASH` is the money held when
it is recorded. Flows recorded before it are already inside the amount. A company
has at most one active opening cash. It is not a payment, so the inflow and outflow
of the month do not include it. `cash/read` returns `balance` from its month onward:
the opening amount plus every later flow up to the end of the month asked. This is
arithmetic over recorded payments, not a bank balance.

A flow is later when its day, and then its record instant, come after those of the opening.
A `REVERSE` moves no money. It says that a payment was a mistake, so it follows the payment
it undoes. Undoing a payment already inside the opening, or dated before it, does not
change the balance, whatever the day of the undo. Undoing a later payment takes its effect
out from the day of the undo. Record the replacement with the day the money really moved.
Without a day it counts as a flow of today.

Only direct finance authority (`fin.payment.record`) records, undoes or sees the
opening cash. The overview of the ledger never shows it. Signed API clients can record
the other three openings with `ledger.write`, but not this one.

**B-BR-FIS-144 / BUC-FIS-144 — Openings in the panel.** Offer the stock, receivable
and payable openings with the other operations, and the opening cash inside the cash
section. Say in each form that the result does not change. Import from a spreadsheet
is not available.

## Day of the fact

**B-BR-FIS-145 / BUC-FIS-145 — Declare when it happened.** Every posting and every
`SETTLE`, `REFUND` and `REVERSE` accepts an optional `occurred_on`, a calendar day of
the company. `recorded_at` stays the server instant of the record and never changes.
The day goes from 1 January 2000, or from the day of the record it depends on, to today
in the company. That record is the original of a return or reversal, the purchase of a
correction, the account of a payment, the payment of a cash reversal and, for a `COUNT`,
the latest movement of the item. A later day
returns `422` with `AFTER_TODAY`, an earlier one with `TOO_EARLY`. Without the field
the day is the local day of the record, as before. A `MATCH`, a draft and a payment
plan have no declared day.

A `COUNT` is compared with the current balance, so a day before another movement would
post that movement as a loss or a gain. The latest movement is the greatest day among the
records of the item, without the undone ones and their reversals. A count made at the end
of the month can be typed the next morning while nothing else moved. Otherwise count again
and record it with a day from the latest movement on.

A `COUNT` or an `OPENING` already contains every earlier fact of the item. Posted after it,
such a fact would move the same units and cost twice. Only active ones matter. An undone
count or opening contains nothing. Each [establishment](establishments.md) has its own
counts, so a count in one never holds a fact of another.

- A `PURCHASE`, `SALE`, `WITHDRAWAL` or return of any kind with a declared day before the latest day
  among those records returns `TOO_EARLY`. On that same day the order of the records
  decides: the new one happened after the count.
- A `CORRECTION` that changes the quantity of a purchase recorded before an active count
  returns `STOCK_CHANGED`. So does a `REVERSAL` that moves the units of a record made
  before one, even when the count found no difference. The declared day changes neither.
  A correction of the value alone is accepted.
- A `TRANSFER` takes units from one place and puts them in another, so both sides follow
  these rules. The later count of the two decides, for the transfer and for its undo.
- When a count and an earlier fact arrive together, the organization lock lets one in. The
  count that comes second has an outdated revision, and the fact that comes second is early.

To record a forgotten fact, undo the count, record the fact and count again. When a later
movement prevents the undo, record the fact with the day of the count or a later one and
count again: the second difference offsets the first. In the same case a purchase typed
with the wrong quantity takes a correction of its value, because the count already made the
quantity right. That does not serve a purchase that never happened, which needs zero in
both: undo the later movements and the count first, from the latest back.

Nothing comes before an `OPENING`. Undo it, record it again with the day and the balance
from before the fact, and then record the fact. A count in its place would post the goods
as a gain.

Without `occurred_on` a fact belongs to today, so it comes after every count. The server
cannot know that it is older.

**B-BR-FIS-146 / BUC-FIS-146 — Follow the day of the fact.** The reporting day is the
declared day. The [period gate](workspace.md) therefore checks that month, and a
closed month refuses a late record even when the current month is open. The monthly
report, the cash position, the movement feed and the opening balance use the same day.

Stock keeps the order of the records. A purchase recorded today with an earlier day does
not change the average cost of a sale already recorded, and the
[stock card](stock-card.md) shows both the order and the day. Record facts in order when
their cost matters, or correct the purchase.

**B-BR-FIS-147 / BUC-FIS-147 — The day in the panel.** Offer the optional day in the
posting form and in the payment form. Bound it by today in the time zone of the company,
not of the device. Show the declared day on the entry, the account and the payment. Undo
commands in the panel use today. Every read of a payment, including `cash/movements`,
returns `occurred_on` when the payment declared one. When a count or an opening refuses
the day, say that it already contains the fact and how to [record it](#day-of-the-fact).

## Named refusals

**B-BR-FIS-148 / BUC-FIS-148 — Name what refused the record.** The panel and the signed
API return the same code. A command refused with one of them records nothing.

| Code | Status | Reason |
|---|---|---|
| `STOCK_INSUFFICIENT` | 409 | The item has less than the command takes out |
| `STOCK_CHANGED` | 409 | The item has a movement later than the reviewed revision, or later than the record to undo, or a [count](#day-of-the-fact) later than the purchase to correct or the transfer to undo, or the purchase left the reviewed state |
| `STOCK_PRODUCT_MISMATCH` | 422 | The item is held in another [unit](#item-unit) |
| `OPENING_UNAVAILABLE` | 409 | The item, or the cash, of the establishment already has active records |
| `DRAFT_RESERVED` | 409 | A numbered job uses the draft |
| `BANK_REFERENCE_IN_USE` | 409 | The active uses of the bank reference leave no room for this one, or differ in total, method or direction |
| `ESTABLISHMENT_REQUIRED` | 409 | The company has two or more [establishments](establishments.md) and the request names none |
| `ESTABLISHMENT_DEFAULT_REQUIRED` | 409 | Nobody chose the default establishment yet |
| `ESTABLISHMENT_CLOSED` | 409 | The declaration was withdrawn, so it takes no new business |
| `ESTABLISHMENT_PAIR_REFUSED` | 409 | The two establishments cannot exchange stock |

Every other conflict stays `CONFLICT`, such as a changed account revision, a second
reversal of one record or a second draft of one sale. The panel explains each code in
its own words.

## Checks

```sh
(cd backend && go test ./internal/modules/fiscalissuance/domain/... ./internal/modules/fiscalissuance/application ./internal/modules/fiscalissuance/adapters/http)
(cd backend && go test -race -tags=integration -run '^TestFiscal(PurchaseCorrection|CorrectedPurchase|DraftReplacement|UnitChange|ReferenceAfterReversal|DividedTransaction|Opening|Occurrence|EverydayClients)' ./internal/modules/organization/adapters)
(cd backend && go test -race -tags=integration -run '^TestFiscalEverydayUpgrade' ./internal/platform/migrate)
(cd business-web && npm run build && EMP_EXPORT_BROWSER=0 python3 -B tests/fiscal_correction.py --chrome)
```
