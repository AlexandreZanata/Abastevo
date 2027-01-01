# Fiscal merchandise and operating costs

This is the calculation contract for the [Go ledger](../../../backend/internal/modules/fiscalissuance/domain/ledger).
It covers one stock pool per organization, [establishment](establishments.md),
item and compatible unit. It keeps merchandise separate from [internal fuel tanks](../modules/fuel-stock.md).
The ledger produces management figures. [Fiscal issuance](../modules/fiscal-issuance.md)
has independent permissions, evidence and state transitions under BR-FIS-011.

## Posting rules

**B-BR-FIS-LED-001 — Exact balances.** Follow [BR-MONEY](../business-rules.md)
and the existing `MOVING_AVG_UNIT_V1` method. Quantities are integer
thousandths of a unit up to 1,000,000,000. Amounts are integer BRL centavos
up to 1,000,000,000,000. Check both inputs and resulting balances. Reject
negative stock and value. Zero quantity must have zero value. Positive
stock can retain zero value after a rounding residual. A source total is
authoritative. Never replace it with quantity times a displayed unit price.

**B-BR-FIS-LED-002 — One fact per economic origin.** Under
[BR-EXP-001, BR-EXP-002 and BR-FIN-001](../modules/expenses-finance.md),
a purchase adds stock value. A sale recognizes revenue and cost of goods
sold (COGS). A withdrawal recognizes consumption as an operating cost.
A direct expense records only the company amount attributable to that
origin. Never add the same cost again from a receipt, fueling, approved
expense, settlement or Stripe event. These figures do not change budget,
approval, payable or reimbursement state. Consolidation must reconcile
origin identifiers and review status before adding figures across modules.

**B-BR-FIS-LED-003 — Physical counts.** Require the measured quantity,
including an explicit zero for an empty pool. A shortage removes its
moving-average value. A surplus requires its own supported acquisition
value. Record the signed variance separately for review. A discrepancy
alone establishes neither an expense nor revenue. Keep the reason,
authority and evidence with the operation.

**B-BR-FIS-LED-004 — Corrections.** Append a compensating posting.
A full customer return restores the original merchandise quantity and
cost and negates its revenue, even after later receipts changed the average.
[Returns by quantity](corrections.md#returns-by-quantity) can do this in
several steps or send merchandise back to a supplier. A full service refund negates only the original service revenue.
A reversal corrects one original posting using the recorded amounts.
Require the original closing balance for an inventory reversal. Do not
undo another correction or guess a replacement
value. Never cancel a tax document, move money or alter the original as
a side effect. After later movements use the
[compensating purchase correction](corrections.md#purchases) instead.

**B-BR-FIS-LED-005 — Services.** A service sale contributes only the
agreed service price to revenue. No inventory, COGS, settlement or tax
amount follows from that entry. A refund or reversal compensates the
full original amount with no product or stock reference. Split a mixed
service and merchandise order by origin before recording either line.
An NFS-e draft can reference a service. Models 55 and 65 can reference
a merchandise sale. These model choices do not establish eligibility
to issue or assign a tax classification.

## Command and result

| Kind | Quantity in thousandths | Amount in centavos | Posted effect |
|---|---|---|---|
| `PURCHASE` | Received, positive | Positive acquisition total | Increase stock and valuation |
| `SALE` | Sold, positive | Positive sale total | Decrease stock, recognize revenue and COGS |
| `SERVICE` | Zero | Positive service total | Recognize service revenue without moving inventory |
| `WITHDRAWAL` | Consumed, positive | Zero | Decrease stock and recognize operating cost |
| `COUNT` | Absolute measurement | Positive surplus value for increases, otherwise zero | Adjust quantity and signed inventory variance |
| `EXPENSE` | Zero | Positive company cost | Increase operating cost without changing stock |
| `CORRECTION` | Signed difference | Signed difference | [Compensate a stored purchase](corrections.md#purchases) after later movements |
| `OPENING` | Held, positive | Positive carrying value | [Start the stock of an item](corrections.md#openings) with no result |
| `OPENING_RECEIVABLE`, `OPENING_PAYABLE`, `OPENING_CASH` | Zero | Positive amount | Record an earlier account or the cash held, with no result |
| `TRANSFER` | Moved, positive | Zero | [Move stock at cost to another establishment](establishments.md#rules) with no result |
| `CUSTOMER_RETURN` | Positive part of a sale | Omitted | Restore the original proportional cost and reduce revenue |
| `SUPPLIER_RETURN` | Positive part of a purchase | Omitted | Remove stock at current cost and record the credit difference |
| `RETURN` | Zero | Zero | Compensate a stored goods or service sale in full |
| `REVERSAL` | Zero | Zero | Compensate an eligible stored original in full |

For an issue of `x` out of `q` with value `v`, the cost is
`round_half_up(v × x / q)`. Split `v` into the integer quotient and
remainder before multiplication so every intermediate fits a signed
64-bit integer. Deduct exactly that cost from the carrying value.
The final issue always drains the entire remaining value.

Sum signed revenue and COGS once per posting. Report merchandise revenue
less COGS as merchandise gross margin. Show service revenue separately
when its direct costs are unknown. Subtract operating costs once for the result
before inventory variances and taxes. Report the signed variance on a
separate line. Derive stock on hand from the current balance per pool.
Never sum successive closing balances, quantities of incompatible units
or aggregate figures in an unchecked integer type.

## BUC-FIS-LED-01 — Record and reconcile

1. Authorize the operator for the organization and operation. Resolve
   the item and immutable unit on the server. Require explicit quantities
   for stock movements. Reject missing values before decoding a count
   into an integer. A direct expense needs no stock pool.
2. In one transaction, bind the operation ID to the exact request,
   serialize the affected balance and check for a replay. Return the
   stored result for an identical retry. Refuse a different request
   reusing that ID. Keep each source unique within its organization.
3. For a correction load the immutable original under the same scope
   and pool, verify eligibility and allow **one** full compensation
   or successive portions up to the source quantity. A caller supplies
   the source and, for a portion, the quantity and reviewed stock revision.
   The arithmetic check in `Apply` cannot establish provenance, freshness
   or uniqueness.
4. Apply the command to the locked balance. On error, roll back. Store
   the complete posting, closing balance and audit facts atomically.
   Read balances and history only within the same authorization scope.

Example from the [stock vectors](../../../contracts/testdata/enterprise/stock/stock-valuation-v1.psv).
Receive 50,000 thousandths worth 33,000 centavos into 100,000 worth
60,000. Selling 30,000 for 25,000 posts 18,600 of COGS, leaves 120,000
worth 74,400 and yields a margin of 6,400. Returning that sale restores
30,000 worth 18,600 and cancels the margin exactly.

The [domain tests](../../../backend/internal/modules/fiscalissuance/domain/ledger/ledger_test.go)
exercise the arithmetic contract. A storage adapter must additionally
prove isolation, replay, rollback, simultaneous withdrawals and competing
corrections on disposable PostGIS before deployment.

## Monthly operating expenses

**B-BR-FIS-045 / BUC-FIS-EXPENSES.** A manager or scoped ledger client
may assign one management category to a direct expense on posting and
reconcile the month's operating expenses to the result. These labels
have no legal, tax deductibility, payroll, payment or approval effect.
Keep the original immutable. Reverse it and post again to correct a label.

- Only `EXPENSE` accepts optional `expense_category`. Allow exactly
  `RENT`, `UTILITIES`, `PAYROLL`, `TAXES`, `SERVICES`, `MAINTENANCE`,
  `TRANSPORT` or `OTHER`. Reject blank, null, aliases, free text, output-only
  buckets and the field on other operations. Include the supplied key in
  replay identity and the original overview row. Preserve the old identity
  and wire shape on omission, including for existing data.
- Request `include_expenses: true` on the existing monthly report to
  receive `expense_breakdown`. Omission or false retains the existing
  report. Return one row per occupied `category` in ascending ASCII order,
  including zero-valued withdrawals. An empty month returns an empty list.
  Direct costs without a category use `UNCLASSIFIED`. Stock withdrawals
  use `STOCK_CONSUMPTION`. A reversal inherits its source's bucket in the
  same organization and contributes only in its own reporting month.
- Use the same authorized ledger snapshot and local calendar as the
  report. Sum original charges and absolute reversals separately into
  `charges_centavos` and `reversed_centavos`. Return their difference as
  `net_centavos`. Use exact integer strings throughout. The sum of all
  net values must equal `expense_centavos`, even in negative months.
  Exclude merchandise purchases, sales, service revenue, stock counts,
  payments, schedules, matches and refunds of sales.

### Verification

Run `TestFiscalExpenseCategories` on disposable PostGIS with the race
detector. It checks the owner and signed surface, including independent
concurrent requests for one business operation. With the same isolated
setup run `TestFiscalUpgradeRecoveryAndRuntimeIsolation` and
`go test -tags=integration -run '^$' -bench '^BenchmarkFiscalReads$/^expenses$' -benchtime=30x ./internal/platform/migrate`
from `backend`. The benchmark uses 16,000 direct expenses and 4,000
reversals. Its expected net of `11999999999999999` exercises a one-cent
difference beyond the JavaScript safe integer range.

After building `business-web`, run `EMP_EXPORT_BROWSER=0 python3 -B tests/fiscal_api.py --chrome`
there against a disposable local database. For the same-month example,
1,975 rent plus 1,950 services, 5,000 consumption and 1,015 unclassified
give 9,940 gross. Reversing 1,150 rent leaves 8,790 expense. The separate
inventory variance still affects the result. An empty reporting month
must clear the categories. See [panel rules](panel.md) and
[scoped client examples](clients.md).
