# Fiscal receivables, payables and statement matching

**B-BR-FIS-011 / BUC-FIS-CASH.** Each original Fiscal SALE or SERVICE has
one receivable. A PURCHASE or EXPENSE has one supplier or operating payable.
The face amount is the original revenue, acquisition value or expense
respectively. Never infer a payment from a document or a cost. These are
internal management records only. Keep fleet payables, reimbursements,
Stripe subscription receipts and legally issued documents separate. Do
not re-enter the same obligation. These routes cannot move funds.

An owner or finance officer must hold both organization-wide
`fin.payment.record` and `fiscal.ledger.manage`. Check both as direct grants at execution.
Delegated finance cannot access cash, including reads. The generic
organization target cannot enforce separation from the source actor
(B-BR-EMP-725).
Require fresh company proof, pilot or development admission or verified
beta access for writes, idempotent command receipts, organization isolation
and an open reporting period. Derive the reporting date at recording time
under the organization lock. Never backdate cash. A later correction
changes the current position of its origin without rewriting prior flows.
Authorized reads remain available after settlement admission ends.

**B-BR-FIS-012 / BUC-FIS-REFUND.** SETTLE records an externally observed
partial or full payment up to the outstanding balance. The net paid
amount is all settlements less refunds and compensating reversals.
A RETURN or REVERSAL of the underlying journal entry reduces its due to
zero. Any net paid amount then becomes an overpayment. REFUND records
its partial or full return. REVERSE compensates one SETTLE or REFUND
exactly once using stored values. It corrects a mistaken record and
invalidates its match. Never allow negative net payments, payment above
the original face, or a new settlement on a corrected source. Revision is
one plus the number of cash events and the number of source corrections.
A stale revision conflicts even if the original amount comes back.

**B-BR-FIS-013 / BUC-FIS-MATCH.** Record an opaque, synthetic external
reference per transaction. Persist only its company-scoped digest. Never
store bank credentials, names, account details or the clear reference.
A reference stays reserved once, even after reversal. MATCH means a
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

## Company HTTP contract

Use POST under `/v1/orgs/{org_id}/fiscal/`. All IDs are canonical UUIDs.
Amounts are integer centavos 1..1000000000000 for events and face,
0..1000000000000 for other per-entry amounts. Revisions are positive
safe integers. All timestamp fields are RFC3339 instants. Use empty
cursor or omit it on first read. Every response below is a JSON object.

- `cash/read` accepts `{month,cursor?}` for a YYYY-MM month in 2000–2099.
  Response `{month,items,more,next_cursor,receivable_centavos,payable_centavos,
  inflow_centavos,outflow_centavos,net_centavos,unmatched}`. The five
  money totals are canonical integer strings. Only net can be negative.
  Receivable and payable include the current outstanding amount of entries
  originally recorded in this month, flipping direction for overpayments.
  Unmatched is the nonnegative integer count of active unmatched payments
  and refunds on those entries. Inflow and outflow use the actual recording
  month of every cash event irrespective of origin month. A reversal adds
  to the opposite flow. Net is inflow less outflow. Return up to 50 items
  for this origin month. Keep a stable snapshot across pages.
- Each item is `{entry_id,kind,sku,recorded_at,face_centavos,due_centavos,
  paid_centavos,balance_centavos,direction,state,revision,unmatched}`.
  Kind is SALE, SERVICE, PURCHASE or EXPENSE. SKU is empty for SERVICE and
  EXPENSE. Direction is IN or OUT, the original direction unless overpaid,
  when it flips. Balance is the absolute difference of due and paid.
  States OPEN, PARTIAL, SETTLED, OVERPAID, CANCELLED. Unmatched is a count.
- `cash/history` accepts `{entry_id,cursor?}`. Response
  `{item,events,more,next_cursor}`. Each of up to 50 newest-first events
  is `{operation_id,kind,original_id,amount_centavos,direction,method,
  recorded_at,matched,reversed}`. Kind is SETTLE, REFUND, REVERSE or MATCH.
  Original ID is empty unless MATCH or REVERSE. Direction IN or OUT
  describes the actual cash flow or the flow being matched. MATCH repeats
  the linked amount for display only. Method PIX, CASH, CARD, TRANSFER or
  OTHER. Only SETTLE and REFUND can be matched or reversed. A reversed
  transaction shows matched=false. Never send a reference or digest back.
  All cursors are private, up to 2048 characters. Empty iff no more pages.
- `cash/record` accepts `{schema_version:1,operation_id,entry_id,revision,kind}`
  plus the following exclusive fields. SETTLE and REFUND require
  `amount_centavos,method,reference`. MATCH requires
  `original_id,amount_centavos,direction,reference`. REVERSE requires only
  `original_id`. Reference is a case-sensitive token matching
  `^[A-Z0-9][A-Z0-9_-]{5,63}$`. Use fictitious codes only, never PII.
  Return the existing `{operation_id,replayed}` receipt. Refresh after
  success. A 409 requires a fresh review. Retry uncertain delivery with
  the original ID and identical request. A period lock blocks changes.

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
