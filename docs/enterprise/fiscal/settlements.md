# Synthetic settlements and local statements

Fiscal is off. Use only invented accounts and references. These are
management observations. Their accounting and tax treatment is UNCONFIRMED.
No payment, transfer, charge, bank lookup or invoice is authorized.

## One bank observation

**B-BR-FIS-281 / BUC-FIS-281.** An owner or finance member with current
Fiscal and cash rights at the establishment can allocate one observed
transaction to 1–20 distinct open accounts of that establishment. Only a
company session can submit this command. Each allocation supplies an entry,
its reviewed revision, principal, interest, discount and fee in integer
centavos. All components are required. Principal is positive and bounded by
the remaining obligation. The other amounts are nonnegative. Discount
cannot exceed principal. Every amount and every resulting bank leg is at
most 1,000,000,000,000 centavos. Reject any zero or negative bank leg.

* For a receipt, the bank leg equals principal plus interest less discount
  and fee. Interest is financial income. Discount and fee are expenses.
* For a payment, the bank leg equals principal plus interest less discount
  plus fee. Discount is financial income. Interest and fee are expenses.

The legs must add to the observed bank amount. The account, installment,
aging and closure projections apply principal only. Bank balances and
movements apply only the cash amount. Keep the financial components on
the immutable event. Report their income and expense separately for the
movement month. Preserve original sales, purchases, costs, stock and tax
facts. A reversal restores principal and reverses the banking and
financial effects in the reversal month. A match has no financial effect.

For example, one receipt covers 1000 and 500 of principal. The first
line carries 50 interest, 20 discount and 10 fee. The second has no
components. A receipt of 1520 closes both obligations, records 50 income
and 30 expense, and increases cash by 1520. The same components on two
payables require a payment of 1540, with 20 income and 60 expense.

Use one operation ID and one organization lock for the whole command.
Require a fresh proof, a writable day, an active establishment and the same
direction for every account. A changed reference, order or amount conflicts
on a retry. A stale revision, a duplicate active reference, a mixed scope
or failure on the last entry rolls everything back. Recheck access even
to recover a committed receipt. The original single-event commands and
the existing [split payment rules](corrections.md#bank-transactions) remain.

## Write-off

**B-BR-FIS-282 / BUC-FIS-282.** A finance member or owner with the same
rights may close the entire remaining open principal without a cash flow.
Require the exact reviewed balance, account revision and an explicit
reason code. Use UNCOLLECTIBLE for an incoming debt or FORGIVEN for an
outgoing debt. Neither accepts text, reference, interest, discount or fee.
A write-off is an expense on a receivable and income on a payable.
No money moves and no match is pending. Reject a write-off of an excess,
a second write-off, an altered replay or a match of a write-off. Undo it
by a separate reversal before changing the underlying obligation. Keep
the original reason and the compensating event visible in history.

## Local selection

**B-BR-FIS-283 / BUC-FIS-283.** The browser may read a bounded synthetic
OFX statement locally in addition to the [CSV review](cash.md).
Read only the transaction identifier, signed decimal amount and direction.
Convert digits directly to centavos. Reject malformed, ambiguous, duplicate
or oversized input, entities and external references. Never transmit or
persist the file, file name, bank details, unselected lines or parser
diagnostics. A new file, context change or cancellation clears the selection.
No preselection. Require separate review and explicit confirmation.
A selected reference can match only once per original payment. For a divided
transaction use the [existing individual review](corrections.md#bank-transactions)
with the full bank amount as evidence on each allocation. The ordinary
batch comparison leaves a divided transaction unresolved. Do not settle
another account while matching or match a changed selection.

## Reference privacy

**B-BR-FIS-284 / BUC-FIS-284.** For new references use HMAC-SHA-256 under
a server secret with a dedicated context and organization scope. Persist
only the digest. Support earlier synthetic evidence and retries by computing
the old digest in memory when a reference is presented again. No new
unkeyed reference may be written. Neither the reference nor its digest
belongs in a response, log or export. A real rollout stays blocked pending
a durable secret, rotation and recovery procedure and a privacy review.
The closed synthetic beta derives a dedicated statement key from the
configured cursor secret. Missing or short material fails closed. Changing
that secret breaks recovery of keyed synthetic evidence. Keep the same
secret across restarts and all instances that share a ledger.
When Fiscal is enabled, configuration must supply an explicit nonblank
`ANPFUEL_CURSOR_SECRET` of at least 32 bytes, including in development.
An ephemeral cursor key would let a second payment use an active reference
after a restart. Local cursor generation remains available with Fiscal off.

## Panel contract

Use `cash/record` with `schema_version:1`, a new `operation_id` and an
optional `establishment_id` (required when several exist). Both commands
allow `occurred_on` under the [same day rules](corrections.md).

* `ALLOCATE` takes `revision` (must equal the first allocation revision),
  `direction`, `method`, `reference`, `amount_centavos`
  (the bank total) and `allocations`. Each element has exactly `entry_id`,
  `revision`, `principal_centavos`, `interest_centavos`, `discount_centavos`
  and `fee_centavos`. The direction is IN or OUT. The method must be an
  existing cash method. Each settlement uses its own message in the
  account history, its actual cash amount and the shared transaction total.
* `WRITE_OFF` takes `entry_id`, `revision`, `amount_centavos` (the exact
  outstanding principal) and `write_off_reason`. The history shows zero
  cash with method OTHER and no reference.
* A history event for these commands also carries `principal_centavos`,
  `interest_centavos`, `discount_centavos`, `fee_centavos` and, for a
  write-off, `write_off_reason`. A reversal preserves the component
  breakdown of the event it reverses. An account's `paid_centavos` is the
  principal cleared, including any write-off. Cash totals on `cash/read`
  for a month containing component events add the signed decimal strings `financial_income_centavos` and
  `financial_expense_centavos` for the period of the payment.
