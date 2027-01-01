# Fiscal receivables, payables and statement matching

**B-BR-FIS-011 / BUC-FIS-CASH.** Each original Fiscal SALE or SERVICE has
one receivable. A PURCHASE or EXPENSE has one supplier or operating payable.
The face amount is the original revenue, acquisition value or expense
respectively. Never infer a payment from a document or a cost. These are
internal management records only. Keep fleet payables, reimbursements,
Stripe subscription receipts and legally issued documents separate. Do
not re-enter the same obligation. These routes cannot move funds.

An owner or finance officer must hold `fin.payment.record` and
`fiscal.ledger.manage` over the same [establishments](establishments.md).
Check both as direct grants at execution. Company-wide reports require
company-wide access.
Delegated finance cannot access cash, including reads. The generic
organization target cannot enforce separation from the source actor
(B-BR-EMP-725).
Require fresh company proof, pilot or development admission or verified
beta access for writes, idempotent command receipts, organization isolation
and an open reporting period. Derive the reporting date under the organization
lock from the recording time or from the declared
[day of the fact](corrections.md#day-of-the-fact). Never backdate the record. A later correction
changes the current position of its origin without rewriting prior flows.
Authorized reads remain available after settlement admission ends.

**B-BR-FIS-012 / BUC-FIS-REFUND.** SETTLE records an externally observed
partial or full payment up to the outstanding balance. Compute cleared
principal from settlements and write-offs less refunds, adjusting for
reversals. Only actual cash payments can support a refund. A full RETURN
or REVERSAL of the underlying journal entry reduces its due to zero. Any net paid amount then becomes an overpayment. REFUND records
its partial or full return. REVERSE compensates one SETTLE, REFUND or WRITE_OFF
exactly once using stored values. It corrects a mistaken record and
invalidates its match. Never allow negative net payments, payment above
the amount due, or a new settlement on a reversed source. A
[corrected purchase](corrections.md#purchases) owes its corrected value.
Revision is one plus the number of cash events and the number of source corrections.
A stale revision conflicts even if the original amount comes back.

**B-BR-FIS-277 / BUC-FIS-277.** A [return by quantity](corrections.md#returns-by-quantity)
changes the amount due on its sale or purchase. Each return advances the
account revision once, even when the share rounds to zero. The original face,
payments and matches stay on the account. Only the excess over the new due
amount can be refunded. A customer refund is payable and counts for closure.
A supplier refund is receivable. A plan that no longer adds up to the due
amount leaves the agenda and the remaining balance becomes undated. A
replacement plan uses the reduced amount, including what was already paid.

**B-BR-FIS-013 / BUC-FIS-MATCH.** Record an opaque, synthetic external
reference per transaction. Persist only its company-scoped digest. Never
store bank credentials, names, account details or the clear reference.
An active payment holds its reference. A reversal frees it, and several
accounts can share [one divided transaction](corrections.md#bank-transactions). MATCH means a
finance member independently checked a statement line against an active
unmatched SETTLE or REFUND of this origin. Require an exact reference,
amount and cash direction. Bind the match to that operation once. It
moves no money and is not bank confirmation. Do not change the original
entry, reported revenue, cost, tax, invoice or stock. Reject replay with
changed inputs, crossed companies, mismatched evidence and duplicates.

**B-BR-FIS-014 / BUC-FIS-CLOSURE.** Add one open payable per remaining
outgoing Fiscal obligation to the existing organization lifecycle count.
Include refunds owed after paid sales or services are corrected. Exclude
receivables and matches. Return only the total count alongside existing
fleet obligations. Do not change the conditions for company closure.

Cut each cash listing at the last committed posting under the company
lock. Bind the cutoff and monthly totals to the authenticated cursor.
Reject new postings if database time does not advance beyond the latest
company entry, draft or cash event. Never hide existing corrections or
create a backdated posting during a clock regression.

For a bank observation with components or a noncash write-off, follow
[the settlement rules](settlements.md). They also cover local OFX review
and private reference storage.

## Movements by payment month

**B-BR-FIS-043 / BUC-FIS-MOVEMENTS.** Finance must be able to explain
every centavo of monthly cash flow even when an account originates in a
different month or has already closed. Use the stored company reporting
day of each cash event. Show the source posting day independently and link
to the current account. A November sale paid in December contributes one
December inflow. A January match clears its pending flag on a fresh
December read without adding a flow. A February reversal is a February
outflow and leaves the original December inflow visible as reversed.

Apply the same direct finance and Fiscal grants as `cash/read`. Signed
clients with `cash.read` pay for each successful page. Filter on the
effective direction and method of the movement. Count as pending only
SETTLE and REFUND without MATCH or REVERSE at the snapshot. MATCH has
zero flow and never appears here. Exclude write-offs and their reversals
for the same reason. A cash reversal keeps the original method and
its own opposite direction. Never expose a statement reference, digest
or actor. No filter changes a posting, a match or the account balance.

Use one cutoff across all months for events and their follow-ups. Bind
the month, all filters, the last sorting key and the exact totals to the
authenticated cursor. A new page in the same traversal must neither
lose pending rows after concurrent reconciliation nor gain new postings.
Restart from the first page to refresh after any correction.

## Company HTTP contract

Use POST under `/v1/orgs/{org_id}/fiscal/`. All IDs are canonical UUIDs.
Amounts are integer centavos 1..1000000000000 for events and face,
0..1000000000000 for other per-entry amounts. Revisions are positive
safe integers. All timestamp fields are RFC3339 instants. Use empty
cursor or omit it on first read. Every response below is a JSON object.

With two or more [establishments](establishments.md#requests), `cash/read`,
`cash/movements`, `cash/agenda` and `cash/compare` also need `establishment_id`.

- `cash/read` accepts `{month,cursor?}` for a YYYY-MM month in 2000–2099.
  Response `{month,items,more,next_cursor,receivable_centavos,payable_centavos,
  inflow_centavos,outflow_centavos,net_centavos,unmatched}`. The five
  money totals are canonical integer strings. Only net can be negative.
  Receivable and payable include the current outstanding amount of entries
  originally recorded in this month, flipping direction for overpayments.
  Unmatched is the nonnegative integer count of active unmatched payments
  and refunds on those entries. Inflow and outflow use the reporting
  month of every cash event irrespective of origin month. A reversal adds
  to the opposite flow. Net is inflow less outflow. Return up to 50 items
  for this origin month. Keep a stable snapshot across pages. Add `balance`
  when the company has an [opening cash](corrections.md#openings).
- Each item is `{entry_id,kind,sku,recorded_at,face_centavos,due_centavos,
  paid_centavos,balance_centavos,direction,state,revision,unmatched}`.
  Kind is SALE, SERVICE, PURCHASE, EXPENSE or an
  [opening account](corrections.md#openings). Only SALE and PURCHASE have an
  SKU. Direction is IN or OUT, the original direction unless overpaid,
  when it flips. Balance is the absolute difference of due and paid.
  States OPEN, PARTIAL, SETTLED, OVERPAID, CANCELLED. Unmatched is a count.
  A sale with one or more customer returns by quantity adds `returned: true`,
  even when their shares of revenue round to zero. All other accounts omit it.
- `cash/movements` accepts `{month,status?,method?,direction?,cursor?}`.
  Use `PENDING` for status, any history method, and `IN` or `OUT` for
  direction. Omit unused filters. Reject empty or null filters. Return
  `{month,items,more,next_cursor,inflow_centavos,outflow_centavos,net_centavos,unmatched}`.
  The three canonical integer strings and pending count cover **all**
  filtered movements. With no filters the three amounts equal `cash/read`
  flows at the same cutoff. Its count instead follows the origin month.
  Return up to 50 `{entry_id,entry_kind,sku,origin_day,reporting_day,event}`
  rows ordered by reporting day, event instant and operation UUID, all
  descending. Days are company-local YYYY-MM-DD. Entry kind and SKU
  follow the source account. Only events with positive cash amounts other than MATCH appear.
- `cash/history` accepts `{entry_id,cursor?}`. Response
  `{item,events,more,next_cursor}`. Each of up to 50 newest-first events
  is `{operation_id,kind,original_id,amount_centavos,direction,method,
  recorded_at,matched,reversed}` with optional [components](settlements.md#panel-contract).
  Kind is SETTLE, REFUND, WRITE_OFF, REVERSE or MATCH.
  Original ID is empty unless MATCH or REVERSE. Direction IN or OUT
  describes cash flow or the direction cleared for a noncash event. MATCH repeats
  the linked amount for display only. Method PIX, CASH, CARD, TRANSFER or
  OTHER. Only SETTLE and REFUND can be matched. Either can be reversed,
  as can WRITE_OFF. A reversed
  transaction shows matched=false. Never send a reference or digest back.
  All cursors are private, up to 2048 characters. Empty iff no more pages. The
  cursor of a month carries its frozen totals, whatever their size.
  A part of a larger bank transaction also has `transaction_centavos`, and
  an event with a declared [day](corrections.md#day-of-the-fact) has `occurred_on`.
- For SETTLE, REFUND, MATCH and REVERSE, `cash/record` accepts
  `{schema_version:1,operation_id,entry_id,revision,kind}`
  plus the following exclusive fields. SETTLE and REFUND require
  `amount_centavos,method,reference` and accept `transaction_centavos` with
  the total of a [divided transaction](corrections.md#bank-transactions). MATCH requires
  `original_id,amount_centavos,direction,reference`. REVERSE requires only
  `original_id`. Reference is a case-sensitive token matching
  `^[A-Z0-9][A-Z0-9_-]{5,63}$`. Use fictitious codes only, never PII.
  Return the existing `{operation_id,replayed}` receipt. Refresh after
  success. A 409 requires a fresh review. Retry uncertain delivery with
  the original ID and identical request. A period lock blocks changes.
  The [panel commands](settlements.md#panel-contract) WRITE_OFF and
  ALLOCATE also use this route. ALLOCATE names each entry in its own
  allocation and has no top-level `entry_id`.

## Synthetic statement import

**B-BR-FIS-015 / BUC-FIS-CSV.** When matching a single known transaction,
a direct finance member or owner can read a synthetic UTF-8 extract locally.
Use a semicolon, the exact header below, 1–500 unique references, positive
integer centavos in canonical form, LF or CRLF and a maximum of 64 KiB.
No free text, quotes, formulas, account data, original bank exports or
extra columns are accepted. A UTF-8 BOM is permitted at the beginning.
Refuse the entire file if one line is invalid, including an unrelated line.

```csv
referencia;sentido;valor_centavos
SYNTHETIC-5205;ENTRADA;500
TEST-3001;SAIDA;12345
```

Offer only rows matching both amount and direction. Do not preselect a
candidate, including when there is only one. The operator chooses the line,
reviews its reference and explicitly confirms the existing MATCH command.
The server verifies the reference against the original payment. Do not send
file bytes, filenames, unselected lines or CSV errors to any endpoint.
Clear the selection on context change, cancellation, replacement or
submission. This is assisted manual review, with no bank connection.

## Reviewed statement batches

**B-BR-FIS-036 / BUC-FIS-STATEMENT.** A direct company finance member or
owner can reconcile multiple observed settlements or refunds in one
transaction. Reuse the strict synthetic CSV format above. Keep the file
local. Require explicit selection of 1–20 distinct references for comparison
and separate confirmation of the exact matches to record. Never upload
unselected lines, file metadata, credentials or account details. No default
selection, implicit writes, bank confirmation, real banking integration or
money movement. Preserve single-payment review as a separate operation.

- Company-only POST `cash/compare` takes `{lines}`. Each line has exactly
  `reference`, `direction` (IN or OUT) and `amount_centavos` as in MATCH.
  Resolve only active unmatched original cash flows by company-scoped
  digest, amount and direction. Return `{items}` in request order. Each
  result is exactly `{status:"UNRESOLVED"}` or
  `{status:"READY",item,event}` with the same item and event shapes as
  `cash/history`. Never echo references or digests. Unrelated, missing,
  changed, matched and reversed observations are indistinguishable. A
  comparison moves nothing and creates no receipt.
- Company-only POST `cash/reconcile` takes exactly
  `{schema_version:1,operation_id,lines}`. Each line has the three comparison
  fields plus `entry_id`, `original_id` (the cash event) and `revision` of
  that entry at review. Require 1–20 distinct references and original IDs.
  Several payments of one entry must carry the same reviewed revision.
  Check all current revisions before applying the first match. Recompute
  every match against the original evidence under the organization lock.
  Any stale, incorrect or repeated match fails the entire batch with 409.
  Invalid shapes or inconsistent input use 400. A batch requires fresh
  company proof, writable access and an open recording period, as for
  `cash/record`. Both routes require direct cash and Fiscal permissions.
- Record one parent receipt and one attributable MATCH per line in order,
  increasing the source revision for each match even within one batch.
  Use one posting time and period. Bind the parent receipt to actor,
  membership and all ordered fields using only scoped reference digests.
  Return the standard `{operation_id,replayed}` receipt. An identical retry
  must return the same receipt without adding any rows. A changed order,
  subset or parameter with the same ID conflicts. Refresh after success
  or a stale comparison. Pending delivery can be retried only as the same
  operation. Cancel or change company to clear private review state.
- Do not expose either operation to machine clients, statement references
  in logs or new bank exports. Compare and record do not change paid
  balances, reported flows, stock, tax, billing or issuance status.

### Client and operator checks

Use JSON integer literals without decimal points or exponents. Keep each
request within 8192 bytes. Use distinct entry and event IDs per line.
For example, after recording two separate synthetic PIX receipts, compare
only the two chosen observations.

```json
{"lines":[
  {"reference":"SYNTHETIC-A001","direction":"IN","amount_centavos":3000},
  {"reference":"SYNTHETIC-B002","direction":"IN","amount_centavos":7000}
]}
```

Check the length and pair the results with the local observations by
index. Only for a confirmed READY line, copy `item.entry_id` to `entry_id`,
`event.operation_id` to `original_id` and `item.revision` to `revision`.
Keep all three original fields. For two settlements on one otherwise
unchanged service both input revisions are 3. The final revision is 5.
The paid amount stays 10000 centavos. No third payment exists.

The [adapter](../../../backend/internal/modules/fiscalissuance/adapters/statement.go)
uses [two set queries](../../../backend/db/queries/fiscal/cash.sql), with
no account read when every reference is absent. The transaction retains
the original company lock and writes a `fiscal.cash.reconciled` receipt.
Each `fiscal.cash.recorded` child has its own internal operation ID and
targets that parent. No new schema or grant is needed. The statement
token is low entropy. Treat even the scoped digest as sensitive.

With a disposable local PostGIS database and the test environment set,
run these commands from the repository root.

```sh
(cd backend && go test -race -tags=integration -count=1 -run '^TestFiscalStatement|^TestFiscalCash|^TestFiscalMachineMovements' ./internal/modules/organization/adapters)
(cd backend && go test -tags=integration -run '^$' -bench '^BenchmarkFiscalReads$/(statement-20|cash-month|cash-page-201|cash-movements-.*)$' -benchtime=12x -benchmem ./internal/platform/migrate)
(cd business-web && npm run build && EMP_EXPORT_BROWSER=0 python3 -B tests/fiscal_cash.py --chrome)
```

Repeat the Chrome command with `--drop-ack` to forward the final batch
to the local API, verify its committed receipt, then drop the reply. The
browser retry must send identical bytes and recover `replayed=true` with
the same operation ID. Check the final event count and unchanged money
totals. `--screenshots` accepts a local directory for synthetic review
screens at 390 and 1440 pixels. Keep private forms out of print.

Exercise the last-line failure, overlapping batches, stale review,
independent company with the same token, closed period, proof expiry and
denied delegated finance role. The query benchmark uses twenty thousand
synthetic payments with forced RLS. For movements, compare the first
page, page 201 and the next page after matching 99% of the inputs.
The 51-row limit includes a continuation sentinel and bounds source
lookups. A sparse filter can still require scanning many cash events.
The first page computes totals for the full selection.
The benchmark excludes gateway work, authorization,
the company lock and all writes. Test hosted concurrency and sustained
throughput separately before making a latency commitment.
