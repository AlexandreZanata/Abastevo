# Commercial sales with several items

The company panel records an invented commercial sale in a single open
period of one [establishment](establishments.md). The existing single
posting and its preview keep their wire shapes and bytes. Fiscal stays closed.

## One sale and one account

**B-BR-FIS-278 / BUC-FIS-278 — Record a document.** Use `entries/post`
with kind `COMMERCIAL`, the establishment (optional for one place) and a
`document`. The operator needs current ledger, finance and draft-preparation
rights at that place. The command is reserved for the company panel. Verify
those rights on receipt recovery too. Only a fresh proof may change state.
A fresh company-wide preparation grant adds `fiscal_document_preparation:
true` to the account context only when Fiscal is mounted. This is a
display hint. The write checks both the current grant and its reach.
The pilot restriction on the document field still applies. An earlier
occurrence day affects the sale and payments. The draft always records
its own preparation day in the company time zone.

Give the document a synthetic external number of 1 to 9 digits, starting
with a nonzero digit. It is unique in its establishment. It is neither a
reserved fiscal number nor a business identifier. Choose model 55 or 65.
Send 1 to 20 ordered merchandise lines with SKU, unit, positive quantity
in thousandths and positive gross centavos. Preserve repeated items in order.
Send nonnegative discount and freight in centavos. Apply the [same allocation
as the preview](goods-document.md#rules) to the gross amounts. The net of
each line must be a positive ledger sale. Reject freight for model 65.

Post each net sale to the same stock pool as an ordinary sale. The first
sale uses the command ID. Further sales have their own audit events.
Create one draft and one receivable for the document, both keyed by the
first sale. Never offer the component lines for independent preparation,
payment, full return or reversal. A [quantity return](corrections.md#returns-by-quantity)
names the individual sale and credits its net share. It retires the draft
for the entire document and updates the one account. Preserve the commercial
number and the evidence even after all units come back.

**B-BR-FIS-279 / BUC-FIS-279 — Recorded payments.** Record one to four
positive synthetic payments using CASH, PIX, CREDIT_CARD or DEBIT_CARD.
Together they must equal the document total. Post the observations to the
same account as settlements, preserving the specific card type in the
document and using CARD in the cash journal. For matching, use the synthetic
reference `ORDER-<uppercase document UUID>-<one-based payment position>`.
Only its digest is stored. Never charge a card, transfer
money, contact a bank or infer payment from a draft. Any difference, missing
permission, duplicate number, stock shortage or error on a later line rolls
back the whole command, including receipts. Under the organization lock,
an identical authorized retry recovers the same result. A different command
competing for the number cannot succeed as well.

For example, two lines of 100 and 200 centavos share a discount of 10 as
3 and 7, and freight of 5 as 2 and 3. Their net values are 99 and 196.
Payments of 200 by Pix and 95 in cash settle the single account of 295.
Returning the first line in full results in 99 to refund.

## Rehearsal

**B-BR-FIS-280 / BUC-FIS-280 — Review all items.** Resolve the current
products and their revisions for every line, recheck the issuer and the
selected party, and calculate limits on the final document amount. Reject a
stale product, a changed line order, a retired draft or an attempt to use
the one-item serializer or numbering journal for just the first line.
Use `SIMPLES_RESALE_ITEMS_V1` for this unsigned rehearsal. Preserve the
simulated electronic payment details. The assessed layout remains restricted
to tests under [B-BR-FIS-263](goods-document.md#rules) pending a reviewed
rate table. No request approves tax treatment or authorizes issuance.

## Data contract

The `document` object has exactly `model`, `external_number` (strings),
`discount_centavos`, `freight_centavos`, `items` and `payments`. An item
has `sku`, `unit`, `quantity_milli` and `amount_centavos` (gross). A
payment has `method` and `amount_centavos`. No person, tax identifier,
card detail or financial reference belongs here. Use the ordinary operation
ID and optional establishment and occurrence day. The first sale ID is the
document ID. Each overview entry for a component sale adds `document_id`
and `line_number` (one-based). The draft on the first sale is the only one
the panel offers.

The draft lookup through `products/read` adds `document` to `draft`. It
repeats the stored header, lines and payments and includes `total_centavos`.
Each item also gives `sale_id`, `product_revision`, `discount_centavos`
and `freight_centavos`. A revision of zero means a missing declaration.
The ordinary draft fields still identify the first product. Submit its usual
preview references plus `document_items`, an ordered array of the
`sale_id`, `sku` and `product_revision` of each line. The response adds
the same `document` as the draft lookup, uses `amount_centavos` for the
total, and identifies the first product in the single-product fields. Its
unsigned XML contains all the items.
