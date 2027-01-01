# Fiscal in the company workspace

**Sorriso, Mato Grosso beta.** No establishment has been accredited. Use
synthetic data only. Production sales and legal issuance stay closed.

The private [Fiscal panel](../../../business-web/src/fiscalpanel.ts) uses
the [merchandise ledger](ledger.md). It opens in the Finance menu after
a company has been selected. It offers management entries, draft requests
and transient service reviews with an optional unsigned DPS preview.
Stock and merchandise drafts share a versioned company product profile.
A draft has no fiscal value, no number and no authorization. It cannot
substitute for the documents in the
[issuance workflow](../modules/fiscal-issuance.md).

## Rules

- **B-BR-FIS-WEB-001** Require organization-wide `fiscal.ledger.manage`
  and an active organization. Scope hints never authorize the backend.
  Load only on request. The current company owns the request, displayed
  records and unsent fields. Clear all on a context change. The server
  decides every access again and requires fresh proof for writes.
- **B-BR-FIS-WEB-002** Show only figures derived from validated entries
  and the latest inventory for each item. Label a truncated overview
  explicitly. Never mix company-wide totals with partial results. Count
  returns and reversals with their signed amounts. Keep the expense review
  and payable screens separate. Never repeat a cost already entered there.
- **B-BR-FIS-WEB-003** Require the server's write capability and a billing
  state that gives access before recording an entry or saving a draft. The
  states are `ACTIVE`, the renewal grace `GRACE`
  ([B-BR-FIS-112](../modules/fiscal-issuance.md)) and the unbilled beta state
  `DISABLED`. Select the original before a correction.
  Show the company, operation and relevant values before
  confirmation. Honor each original's optional `corrected: true` and
  `draft_model` at the overview cutoff, including links outside this page.
  Also check visible corrections and drafts, even without these fields.
  A corrected sale cannot be corrected or drafted again. A sale with a
  draft may still be corrected. When both fields are present the draft
  is historical and has no fiscal value. Recheck eligibility on the server
  under lock before accepting a command.
- **B-BR-FIS-281 to 282 / BUC-FIS-281 to 282** From a single
  establishment, [allocate a bank transaction](settlements.md) to one
  through 20 distinct open accounts on the current page. Review the
  direction, bank amount, each principal, interest, discount and fee
  before recording the whole allocation. Only the principal reduces
  the balance. Report financial income and expense separately. From
  one account, a write-off closes its entire remaining principal only
  after an explicit reason and confirmation. Keep that reason on the
  reversal. Do not offer a statement match for a write-off.
- **B-BR-FIS-283 / BUC-FIS-283** Read a synthetic OFX XML file locally
  in either the single-event review or batch selection, with the same
  64 KiB and 500 row limits as CSV. Use UTF-8, optionally with an XML 1.0
  declaration. Require a single OFX / BANKMSGSRSV1 / STMTTRNRS / STMTRS /
  BANKTRANLIST path containing only STMTTRN records. Each record contains
  TRNTYPE (CREDIT or DEBIT), TRNAMT (decimal point and up to two fractional
  digits, minus only for DEBIT) and FITID (a unique synthetic reference),
  in that order. Number records from row two as in the equivalent CSV.
  Reject entities, extensions and account details. Review only selected
  rows under the [settlement rules](settlements.md#local-selection).
- **B-BR-FIS-278 to 280 / BUC-FIS-278 to 280** Offer
  [a commercial sale](commercial.md) only to a synthetic company with direct
  ledger, payment and draft rights. Show up to 20 ordered items and four
  payments. Verify each centavo of the discount and freight allocation,
  then ask for confirmation before posting the document in one command.
  Its lines support quantity returns only. The first sale holds the only
  draft and account. The product view names each SKU, revision, gross amount,
  discount, freight and net amount. The preview checks the ordered references,
  profiles, net total and simulated payments. Hide the form from print.
- **B-BR-FIS-275 to 277 / BUC-FIS-275 to 277** In history, offer
  [returns by quantity](corrections.md#returns-by-quantity) for a merchandise
  sale or purchase with units left. Show its current quantity and value,
  the stock balance and revision, the selected establishment and the optional
  day of the return. Ask for a positive quantity in the original unit. Send
  the source ID, quantity and reviewed stock revision. The server apportions
  the amounts. Display any supplier variance separately from the credit.
  After a quantity return, show the remaining quantity and amount even at
  zero. Disable whole reversals, purchase corrections and sale drafts on the
  affected source. Services keep the full return only.
- **B-BR-FIS-132 / BUC-FIS-132** Offer `Corrigir compra` beside each listed
  purchase with an active balance and no supplier return. Start the
  form from the state in force and take the correct quantity and total, never
  signed differences. Compute both exact differences in the browser, show them
  with the item before confirmation and send the reviewed stock revision and
  purchase state. Explain
  that old sales keep their cost and that the rest appears as an inventory
  adjustment. The [correction rules](corrections.md#purchases) stay on the server.
- **B-BR-FIS-134 / BUC-FIS-134** Offer `Trocar para` the other model on each open
  merchandise draft. Confirm the sale and both models, and say that the old draft
  stays in the history without fiscal value. The [server](corrections.md#draft-model)
  decides whether a numbered job already uses it.
- **B-BR-FIS-136 / BUC-FIS-136** Let the operator pick a unit in a purchase of an
  item with a zero balance and explain the [condition](corrections.md#item-unit) beside the
  field. Lock the unit again in a count or while the item has a balance. Show each movement of
  the stock card in the unit it was recorded in.
- **B-BR-FIS-140 / BUC-FIS-140** Offer the optional total of the bank transaction
  in the payment form and explain that it is only for a transaction that paid more
  than one account. Show each part with the total of its transaction. Compare the
  [statement](corrections.md#bank-transactions) with the total, not with the part.
- **B-BR-FIS-144 / BUC-FIS-144** Offer [openings](corrections.md#openings) with the
  other operations and the opening cash with the monthly cash position. Show the
  closing balance only when the server sends one.
- **B-BR-FIS-147 / BUC-FIS-147** Offer an optional
  [day of the fact](corrections.md#day-of-the-fact) in the posting and payment forms and
  show it on the records that have one.
- **B-BR-FIS-WEB-004** Billing actions additionally require company-wide
  `subs.plan.manage`. Offer a new checkout only when the server enables
  sales in `UNPAID` or `ENDED`. For a [pending reservation](stripe-operations.md#resume-a-pending-checkout)
  show only the original plan. Require an explicit confirmation of the
  company, plan and price before sending the original operation again.
  Refresh the overview after a stale resume response. Keep checkout
  identifiers out of rendered text, storage, URLs and the machine API.
  Use the server-provided Stripe test payment link or
  billing login link only after validating its destination and shape.
  Never attach account keys, company identifiers or amounts to a link.
  No payment outcome comes from the browser redirect. Read the server
  state again after returning.
- **B-BR-FIS-WEB-005** Treat the cursor as a private opaque continuation
  bound to this organization. Keep a stack of at most one token per
  visited page in memory. Never add a token to a URL, cache a page as
  current or infer that an item outside this page has zero balance.
  Reject loops, inconsistent end markers and tokens over 2,048 characters.
- **B-BR-FIS-WEB-006** A monthly report covers the Fiscal subledger alone,
  in the organization's local calendar as resolved by the server. Require
  a month between January 2000 and December 2099. Verify the echoed month
  and the exact centavo identity
  `result = revenue − cost of goods sold − expenses + inventory adjustments`.
  Display signed adjustments separately. The result precedes any tax
  determination. It does not establish a statutory profit or cash balance.
  Ask for [monthly expenses](ledger.md#monthly-operating-expenses).
  Validate category order, charges, reversals, each net and their sum in
  integer centavos. Hide a stale report on a change of month or an attempted
  write, including a lost acknowledgement. Display an empty month separately
  from a month with charges and fully offsetting reversals.
- **B-BR-FIS-WEB-007** A physical count replaces the balance seen by the
  operator. Require a positive safe integer `revision` on each inventory
  item. Send exactly that revision in `expected_revision` for a count.
  Only an explicit initial count for a new SKU may send zero. Three other
  entries also depend on the balance that the operator reviewed and send its
  positive revision in this field: a transfer
  ([B-BR-FIS-205](establishments.md)), a purchase correction (B-BR-FIS-132)
  and a return by quantity (B-BR-FIS-275). No other ledger entry may send it.
  The server checks it atomically against the current SKU in the selected
  organization.
- **B-BR-FIS-WEB-008** The [cash workspace](cash.md) requires both
  `fiscal.ledger.manage` and `fin.payment.record` across the whole company.
  Both grants must be direct. Generic context hints can include temporary
  finance delegations. Explain this limit before loading any cash data.
  On a forbidden cash request, discard the data and suppress further cash
  requests until the company is reopened. The ledger remains available
  through an independently authorized refresh.
  Only users admitted for writes may record an event. Review the latest
  revision and explicitly confirm each change. Keep synthetic transaction
  references in memory only while entering or retrying a pending request.
  Never put them in URLs, logs, confirmation messages, history or storage.
  A company change or lost authority clears all private fields.
- **B-BR-FIS-WEB-009** Only the direct company owner may manage
  [Fiscal integration clients](clients.md). Prefer minimal explicit
  permissions. Use fresh proof on every list, grant and revocation. Only
  an active Fiscal subscription can grant access. Listing and permanent
  revocation remain available if billing stops. Keep key material out of
  storage, URLs, history and messages. The panel accepts public keys only.
  The server verifies the mandate on every request. Keep the six scopes
  independent. `schedule.read` reveals the agenda, installments and account
  balances. `schedule.write` creates, replaces or removes plans. Existing
  cash grants confer neither. Never preselect a scope or infer read access
  from write access. Show every selected scope in the confirmation.
- **B-BR-FIS-WEB-010** The [installment plan and agenda](schedules.md)
  use the same direct company-wide cash authority. Separate the month of
  origin, due date and actual payment. A plan records expectations for
  the full face amount and does not change revenue, expense or cash flow.
  Show the organization's calendar day supplied by the server. Never
  reinterpret date-only values as instants on the device.
- **B-BR-FIS-WEB-011** A plan has 1–60 positive amounts in integer
  centavos and strictly increasing dates in 2000–2099. In the optional
  monthly generator, divide by the count and allocate one extra centavo
  to each of the first installments until exhausted. Anchor each month
  to the day of the first due date, clamped to the last available day.
  For BRL 100.00 starting 2027-01-31, propose BRL 33.34 on Jan 31, BRL
  33.33 on Feb 28 and BRL 33.33 on Mar 31. All proposals require review.
  Already paid amounts apply from the earliest line, including after a
  replacement. A corrected account can have a separate undated refund.
- **B-BR-FIS-WEB-012** The workspace search may open the Fiscal beta
  by document name or abbreviation. Search does not authorize access or
  issue documents. Restrict owner actions, cash actions and their search
  aliases to the same permissions as their panels. Suppress cash actions
  after the server denies a finance delegation.
- **B-BR-FIS-WEB-013** Apply the [private NFS-e review](nfse-review.md)
  only to an open service draft. Require company-wide ledger access, even
  when recording entries is disabled. Start every field empty. Never infer
  a date, profile, location or service code from a sale or organization.
  Keep the review transient. No taxpayer, recipient, receipt, tax amount
  or credentials belong in this request. The only issuance status is
  blocked. Every outcome remains **SEM VALOR FISCAL**.
- **B-BR-FIS-WEB-014** Offer a [private DPS preview](nfse-preview.md)
  only for eligible synthetic companies and authorized members. Require
  the user to declare the profile. No signed API, production issuance,
  certificate uploads, file ingestion, remote validation or payments.
- **B-BR-FIS-WEB-015** Apply the [product profile](products.md) only
  to existing stock codes and open goods drafts. Display the current
  declaration separately from sale facts and proposed edits. Keep NCM
  membership tied to the listed source edition and saved code. Require
  a fresh user confirmation and version for every new declaration.
- **B-BR-FIS-WEB-016** A [merchandise XML preview](goods-preview.md)
  shares the legal establishment selector with DPS. Authorization, input
  lifetime, digest and source checks remain independent for each model.
  The user must opt in to the simulated tax and payment assumptions.
  A checked XML can be arranged as [marked pages for print](print-preview.md)
  under B-BR-FIS-180 to 185. It discards them with the XML.

- **B-BR-FIS-239** Keep the [registry of customers and suppliers](parties.md)
  in its own section with its own request lifetime. The rule there says what it
  shows, copies and discards.

## BUC-FIS-WEB-01 — Consult and post

1. Open Fiscal from Finance or find it with **nota fiscal**, **NFe**,
   **NFC-e** or **NFSe** in workspace search. Request the overview. Review the company and displayed
   coverage. The result includes at most 100 items, 100 entries and 100
   drafts. Missing detail on a partial page does not establish absence.
2. Record a purchase, merchandise or service sale, withdrawal, measured
   count or direct expense. A service has only a positive monetary amount.
   Use thousandths for quantities and centavos for money. Read a comma or a
   point as the decimal mark, but refuse a quantity such as `1.500`: the panel
   itself writes one thousand five hundred that way. A zero count
   must be explicit. A count surplus needs the value of the difference.
   Select the existing posting when correcting an entry.
   On a direct expense only, choose an optional management category.
   Check the amount and category together before confirming. A posting
   without a choice appears as **Sem categoria**. A reversal takes its
   category from the original, including across month boundaries.
3. An optional draft saves the selected sale and requested model. A service
   sale offers NFS-e only. A merchandise sale offers model 55 or 65. It never sends an invoice, calculates tax or reserves a number.
4. Each confirmed action has one operation ID. Lock input during a write.
   If the reply is lost, retry the same request in the same company.
   After acknowledgement, retry only the overview. When the session
   changes, consult the history before creating another operation.

## BUC-FIS-WEB-02 — Navigate and report

1. Open the overview. Use **Próxima** or **Anterior** to request another
   page. Each page replaces its predecessor. Its summary covers only the
   current page, including when the last page has no successor. Correction
   and draft choices refer only to visible entries. In history review
   the correction status and draft model even if their linked records
   are on other pages. A write or refresh starts the overview again
   and clears earlier report figures.
2. Open the monthly report, choose the month and request it separately.
   The server supplies the whole month even when an overview page is
   partial. Sales count the original sales of goods and services recorded
   in the month. A [commercial sale](commercial.md) counts once, whatever its
   number of products. Open drafts count drafts prepared in that month which
   remain open. They may relate to sales from other months.
3. The report uses signed decimal integer strings and exact integer
   arithmetic. The browser displays BRL without converting centavo amounts
   to floating point. It sends no invoice, produces no export and stores
   no report, organization or cursor in browser storage.

## BUC-FIS-WEB-03 — Confirm a physical count

1. Find the SKU on the inventory page or use the
   [exact lookup](stock-card.md#exact-inventory-lookup) and choose **Contagem
   física**. Check the quantity, unit, book value and revision against the
   measured total before confirming. The maximum safe revision is
   9,007,199,254,740,991.
2. Use Enter on the count SKU to find an item on another page without
   submitting a count. Keep that result separate from the paginated
   overview. A known zero still has a revision and a fixed unit.
   Only a new product permits an initial count with explicit consent.
   Changing the SKU or action clears this consent. The server must reject
   a claimed initial count for an existing SKU, including one on another
   page.
3. On HTTP 409 `STOCK_CHANGED`, discard the stale overview. Request updated
   data and confirm a new count against the current revision. Never
   refresh the revision on an old command. For a lost response retry only
   the same payload including operation ID and expected revision.

## BUC-FIS-WEB-04 — Reconcile recorded transactions

1. Consult Fiscal, open **Recebimentos e pagamentos** and request a month.
   The position covers obligations originating in the selected month.
   The flows include transactions recorded that month, even for earlier
   obligations. Totals cover all pages. Each request returns up to 50 rows.
   Show instants in the device time zone. The server fixes each reporting
   day in the company's zone at posting time. A displayed date can fall
   in the adjacent month. Never regroup rows by the browser clock.
2. Select a source and check its history, direction, balance and revision.
   Record only a payment already observed outside the application. Enter
   the exact amount, payment method and a unique synthetic reference. A
   corrected paid source may require a refund in the opposite direction.
3. For a manual statement check, select an unmatched transaction. Type the
   reference, direction and amount from independent evidence, or open
   **Conferir com uma planilha CSV** and use the [synthetic statement
   profile](cash.md#synthetic-statement-import). Select the matching line.
   Only amount and direction are compared locally. Verify the reference
   before confirming. A selection alone makes no network request. Matching moves no cash and does not certify bank settlement.
   Reverse only an incorrectly recorded transaction. Its reference becomes
   free and any previous match stays with the reversed payment.
4. A confirmed write refreshes both the month and the selected history.
   On a revision conflict request a new overview and recheck the item. On
   uncertain delivery repeat only the saved request before acknowledgement.
   A locked period prevents changes. No action moves funds or issues a note.

## BUC-FIS-WEB-05 — Manage integration access

1. Open **Clientes da API Fiscal**. Request the list and shared usage for
   the company's verified test period. At 80% warn the owner. At 100%
   explain that new calls are blocked but an original client can still
   recover a receipt within both retry limits. Show the start of
   [observed activity](clients.md#private-owner-interface), free recoveries,
   refusals and the breakdown of refusals. A zero start means no observation.
   Refresh the list after a navigation or overview reload. Clear all
   previous results if the company, subscription or permission changes.
2. Enter only a canonical `ed25519:` public key with 32 bytes encoded as
   unpadded base64url. Keep the corresponding private key outside the
   company portal. Choose one or more independent permissions and a
   lifetime of 1–90 days. Review the company, SHA-256 fingerprint, expiry
   interval and permissions before granting. At most 20 live clients are
   supported.
3. Copy the client UUID from the confirmed list. To rotate, add a new key,
   verify the replacement independently and reconcile outstanding receipts
   with the original client before revoking it permanently. For a compromised
   credential revoke immediately and reconcile using protected records. No revocation is automatic. Recheck any grants after an owner
   change. Unexpired grants may no longer have a valid owner mandate.
4. A lost write response can only retry the identical request. Once a
   receipt arrives, a failed refresh requires another list request.
   A company switch discards all forms, evidence and pending retries.

## BUC-FIS-WEB-06 — Plan installments and review outstanding amounts

1. In **Recebimentos e pagamentos**, choose the original month or a
   forecast by due month, overdue obligations or undated balances. Agenda
   totals cover all pages. Read only the selected page and retain its
   private continuation in memory. Refresh to see newer payments.
2. Open an account to check its latest history and terms. Require matching
   identity, cash revision and amounts before displaying them together.
   Review each allocation and remaining amount. Use the existing cash form
   to record a payment only after observing it externally.
3. For an open or partial account, generate a proposal from the first due
   date and installment count, or edit an existing plan. Review individual
   dates, amounts and the exact difference from face. A change to the
   generator keeps manual edits until the operator explicitly regenerates
   the proposal or restores the earlier inputs. Confirm a new plan,
   replacement or explicit removal against the company, source, cash
   revision and schedule revision. Never infer removal from missing inputs.
4. After a receipt, refresh the terms and any visible agenda. Discard a
   conflicting snapshot and require a new review. Never resend an accepted
   command if a refresh failed. An uncertain receipt permits resending
   only the original request. Switching company or losing permission
   clears the proposal, agenda, account data and pending command.

## BUC-FIS-WEB-07 — Check a synthetic service draft

1. In the draft list, select **Conferir NFS-e** on an open service draft.
   Enter the explicit competence day in 2000–2099, the provider's regime for
   that day, both IBGE codes and the proposed national service code.
   Show the chosen day with the month spelled out, independent of the
   browser's ordering of day and month. Preserve leading zeros. The format
   check cannot prove applicability.
2. Request a fresh review. Verify the returned draft, sale, amount when
   visible, Cuiabá calendar day, blocked state and ordered checks against
   [B-BR-FIS-024](nfse-review.md). Show the recorded gross revenue once.
   Never infer cash received or a tax base from it. Label the review as
   guidance for a professional, with no issuance or legal approval.
3. Changing a field removes the result. Closing the form, selecting another
   draft, loading another page, changing company or losing authority clears
   both inputs and results. Ignore late responses. A missing or corrected
   draft requires refreshing the overview. Never retry a review as a write.
4. **Consultar códigos** opens the [candidate search](code-tables.md)
   (B-BR-FIS-269) beside the review. It lists codes as text and fills in no
   field. Closing the review clears the search.

## BUC-FIS-WEB-08 — Prepare an unsigned DPS for rehearsal

1. Complete BUC-FIS-WEB-07. A user who can read the ledger and administer
   legal declarations can select a declared company and an establishment
   in Sorriso. The draft review remains available without legal access.
2. Check the simulated time in Cuiabá, the service, buyer and Simples
   declaration. Never suggest sequence availability or infer the tax
   profile. Only enter fabricated values. Confirm the scope explicitly.
   The four RTC codes are required from the competence of 1 March 2027.
   Before that day, one filled code requires the other three, and the message
   names what is missing. For
   January and February 2027, show the [source conflict](nfse-preview.md)
   beside them (B-BR-FIS-104).
   Send the [service variant](nfse-variants.md) only when the user chooses a
   person or fills in another city, a discount or a withheld rate. Check the
   returned XML against each of these choices.
3. Check the blocked issuance flags, identifiers, revisions, service value
   and digest before displaying the unsigned XML as text. Invalidate the
   result on changes and clear private inputs on close or context loss.
   Require fresh selection after a stale source. Never offer transmission.

## BUC-FIS-WEB-09 — Review goods in inventory or a draft

1. Open **Perfil fiscal** from stock or **Conferir produto** on a 55/65
   draft. Check the unit, the profile revision and any [NCM reference](ncm.md).
   For a draft, also verify the exact original sale, quantity and gross
   revenue, even after a partial payment. A depleted SKU is still available.
2. Check the description, NCM, CEST if applicable, origin and GTIN or
   explicit declaration of its absence. Preserve leading zeros and confirm
   the company-wide scope. Reconfirm after editing any field.
3. Refresh the same selection after a receipt. A competing revision must
   clear the stale editor. If the sale disappears during a refresh after a
   successful save, retain the acknowledgement and consult the stock code
   separately. Never resend the acknowledged declaration. A later change
   to the profile does not amend a historical sale or authorize issuance.

## BUC-FIS-WEB-10 — Rehearse the goods XML

1. From BUC-FIS-WEB-09 select an eligible saved declaration on a 55/65
   draft. Use a synthetic company with ledger and legal profile access.
   Review the original sale, draft model, product revision and current
   establishment. Missing or unsaved classifications cannot start a preview.
2. Select the simulation explicitly. Review the scenario and required
   local address, recipient and simulated numbering. The date limits follow
   the [scenario table](goods-preview.md) (B-BR-FIS-100). On model 65 collect
   only the CPF or CNPJ of the consumer. It is required from R$ 1.000,00 and
   optional below (B-BR-FIS-101). Never collect a name or address. Confirm
   only after checking the payment and tax assumptions.
3. Request the private preview. Verify all source IDs, body hash and
   quantity, monetary and environment fields before rendering. Keep the
   document as inert text. Require the [inert QR supplement](goods-preview.md#nfc-e-online-qr-rehearsal)
   for model 65 and show the simulation notice only after checking both
   addresses and the entire key. Model 55 stays unchanged. Clear the notice
   and private values on closure or loss of authority. Terminate the preview on any conflict or revoked source.
4. To exercise both models locally, build the company web app and run
   `node --test tests/fiscalgoods.test.mjs` from `business-web`. Then use
   `EMP_EXPORT_BROWSER=0 python3 -B tests/fiscal_review.py --chrome --xsd-zip "$NFSE_XSD_ZIP" --nfe-zip "$NFE_XSD_ZIP"`
   with the disposable browser settings and reviewed archives. The script
   covers fractional pricing, company selection, partial collection and a
   simultaneous change to the merchandise declaration. It also opens and
   prints each [representation](print-preview.md), which needs Poppler.

## BUC-FIS-WEB-11 — Reconcile an inventory balance

1. In the Fiscal inventory select **Ver extrato** beside the SKU in
   the inventory list or a current search result. Check
   the revision, opening, closing and the running quantity and amount in
   [newest-first order](stock-card.md). Follow the original operation ID
   for a return or reversal. The company day can differ from device time.
2. Use **Mais antigos** and **Mais recentes** to trace up to 50 movements
   per page. A concurrent posting becomes visible on a fresh overview.
   Stop if the pages do not reconcile. Reload before starting over.
3. **Fechar extrato** restores focus to the item. Closing inventory,
   refreshing or losing authority clears the transient rows. Exclude them
   from printing and browser storage. No posting or correction is made.

## BUC-FIS-WEB-12 — Compare a selection and confirm a batch

1. In Fiscal, load the cash month or the due-date agenda without opening
   a single entry. Open **Conferir extrato em lote**. Only the synthetic
   [statement profile](cash.md#synthetic-statement-import) is supported.
   Select 1–20 lines across local pages of ten. The initial display uses
   line number, amount, direction and the final four reference characters.
   Loading, paging, selection and cancellation do not contact the server.
2. **Comparar linhas** sends only the selected observations. This lookup
   spans the whole company even when the cash view filters one month.
   Read the original method, date, source and revision for every exact
   match. An unresolved line has no action. Choose the matches to record.
   Check incoming and outgoing subtotals separately. The server must never
   receive a filename or an unselected statement observation.
3. **Registrar conferências** opens a separate confirmation for the current
   company. Review each event before accepting. The [batch](cash.md#reviewed-statement-batches)
   succeeds or fails as one unit. Restart review on conflict. On ambiguous
   delivery use the existing retry action with the original command.
   Close the view to clear transient rows. Never print or cache them.

## BUC-FIS-WEB-13 — Explain monthly cash flow

1. Open **Recebimentos e pagamentos**. Choose movements and the company
   month of **payment**, which can differ from the sale or purchase month.
   With all filters clear, check the three amounts against the same
   month's flows in the origin view. The pending count follows the
   movements here, including payments against older accounts.
2. Filter by method, direction or pending status. Totals cover all pages
   of that selection. A reversal flows in its own direction. A matched
   payment and a reversed payment both leave the pending selection.
3. Open **Ver conta** to review the current source and history, even for
   a fully paid account. Use the existing manual statement checks.
   Return to the list or refresh to see newly committed changes.
   [Movement rules](cash.md#movements-by-payment-month) govern the cutoff.

## BUC-FIS-WEB-14 — Follow the test documents

1. Open **Rascunhos de notas** and choose **Consultar situação**. Nothing is
   read before that.
2. The counts cover the whole company even with one establishment selected.
   They group goods (NF-e and NFC-e together) and services by state, under
   [B-BR-FIS-246](../modules/fiscal-issuance.md#13-subscription-recovery-renewal-and-quota-rules),
   and says since when the oldest open one waits. With a valid test term it also
   shows how many documents of the period are in use.
3. No row opens a document. Loading the Fiscal data again, a failure or another
   company removes the counts.

Every count is zero outside a test database: the product has no screen or
command that reserves a document.

## Private transport

The shared [company API](../../../business-web/src/api.ts) handles session
and CSRF checks. Only these POST paths relative to `/v1/orgs/{org_id}/`
are used by this panel.

| Path | Payload |
|---|---|
| `fiscal/overview/read` | Empty object for the first page, then the unchanged `cursor` field |
| `fiscal/establishments/read` | Empty object, only after a refusal that asks for an [establishment](establishments.md#panel) |
| `fiscal/establishments/default` | Schema version 1, operation ID and the establishment chosen once |
| `fiscal/stock/read` | One exact merchandise SKU, outside overview pagination |
| `fiscal/stock/history` | Stock code, ledger revision and optional opaque history cursor |
| `fiscal/journal/read` | Empty object, without any filter |
| `fiscal/report/read` | One `month` field in `YYYY-MM` format |
| `fiscal/entries/post` | Operation ID, schema version 1 and [kind-specific fields](ledger.md) |
| `fiscal/drafts/create` | Operation ID, schema version 1, sale ID and requested model |
| `fiscal/drafts/review` | Draft ID, competence, regime, provider city, service city and national service code only |
| `legal-entities/list` | DECLARED filter, page limit and optional cursor |
| `legal-entities/{id}/establishments/list` | Page limit and optional cursor |
| `fiscal/drafts/preview` | Exact [preview fields](nfse-preview.md#contract), including source revisions |
| `fiscal/drafts/goods-preview` | Exact [goods fields](goods-preview.md#private-api) and source revisions |
| `fiscal/codes/search` | Table name and typed words only |
| `fiscal/products/read` | Exactly one stock code or goods draft ID |
| `fiscal/products/save` | Version 1, operation ID, stock code, observed profile revision and five declared fields |
| [`fiscal/cash/movements`](cash.md#movements-by-payment-month) | Payment month, optional pending, method and direction filters and opaque cursor |
| `fiscal/cash/read` | Origin month and optional opaque cursor |
| `fiscal/cash/history` | Selected entry ID and optional opaque cursor |
| `fiscal/cash/compare` | 1–20 selected reference, direction and centavo triples |
| `fiscal/cash/reconcile` | Version 1, batch operation ID and confirmed observations with entry, event and reviewed revision |
| `fiscal/cash/terms` | Selected entry ID |
| `fiscal/cash/schedule` | Version 1, operation and entry IDs, cash and schedule revisions, reviewed installments or an explicit empty array to remove |
| `fiscal/cash/agenda` | Due month, `OVERDUE` or `UNDATED`, and optional opaque cursor |
| `fiscal/cash/record` | Schema version 1, operation ID, entry ID, revision and [event fields](cash.md) |
| `fiscal/clients/list` | Empty object |
| `fiscal/clients/grant` | Version 1, operation ID, canonical public key, independent scopes, days and, with two or more establishments, the chosen ones |
| `fiscal/clients/revoke` | Version 1, new operation ID and selected client ID |
| `fiscal/checkout/start` | Operation ID, schema version 1 and plan code. On resume reuse both the ID and the plan. |

Run `npm run typecheck`, `node --test tests/fiscal.test.mjs`,
`npm run build` and `npm run check` in `business-web`. After the build, use
`python3 -B tests/fiscal.py` with Playwright Chromium, or append
`--chrome` for an installed Chrome. This browser exercise intercepts the
company API with synthetic answers on loopback. It does not open Stripe
or send a document.

For a real local API check, run `python3 -B tests/fiscal_api.py --chrome`
with the disposable loopback PostGIS settings from `tests/browser.py`.
A second write between the read and the count must cause a conflict and
preserve the updated balance until a newly reviewed count succeeds.

Run `node --test tests/fiscaljournal.test.mjs` for the document counts.
Run `node --test tests/fiscalreview.test.mjs tests/fiscalpreview.test.mjs` to verify the strict NFS-e
review contract. With the same local database settings, run
`EMP_EXPORT_BROWSER=0 python3 -B tests/fiscal_review.py --chrome`.
Verify gross revenue after partial collection, input and draft changes,
blocked issuance, an unsigned DPS and a concurrent correction. Supply
`--xsd-zip "$NFSE_XSD_ZIP"` to check the exact browser payload and a
wrong-version control using the [restricted package](nfse-integration.md).
Use a post-cutover test clock for this check. Optionally add
`--screenshots DIRECTORY` to capture the synthetic review at mobile and
desktop widths.

Run `node --test tests/fiscalproducts.test.mjs` and the same Chrome
review test with `--nfe-zip "$NFE_XSD_ZIP"` for both merchandise models.
Use the [pinned SVRS ZIP](nfe-validation.md). The test inserts the saved
profile and single-unit sale into local synthetic fixtures. It does not
construct a legal invoice. Check loss of a draft, stale edits, the
reference edition and preservation of leading zeros.

Run `node --test tests/fiscalcash.test.mjs` for cash rules and
`python3 -B tests/fiscal_cash.py --chrome` for the local API flow with
disposable PostGIS and the same prerequisites.

Run `node --test tests/fiscalsettlement.test.mjs tests/fiscalofx.test.mjs`
for the component rules and local statement profile, then run
`EMP_EXPORT_BROWSER=0 python3 -B tests/fiscal_settlement.py --chrome`
with disposable PostGIS for the split receipt, individual OFX matches,
write-off and reversal. Use `--screenshots` with a directory for images
of both forms at 390 and 1440 pixels.

Run `node --test tests/fiscalcommercial.test.mjs tests/fiscalgoods.test.mjs`
for commercial documents and the existing single-sale preview. Use
`EMP_EXPORT_BROWSER=0 python3 -B tests/fiscal_commercial.py --chrome` with
a disposable database on loopback to check both models with repeated SKUs,
split payments and a single draft. Add `--screenshots` and a directory to
capture the commercial form and product review at 390 and 1440 pixels.

Run `node --test tests/fiscalarchive.test.mjs` and
`python3 -B tests/fiscal_archive.py --chrome` for the stored documents, on a
synthetic loopback API.

Run `node --test tests/fiscalaccountant.test.mjs` and
`python3 -B tests/fiscal_accountant.py --chrome` for the
[figures of the accountant](accountant.md), also on a synthetic loopback API.

Run `node --test tests/fiscalschedule.test.mjs` for anchored proposals,
agenda snapshots, allocation checks, permission loss and retry behavior.
Use `python3 -B tests/fiscal_agenda.py --chrome` for synthetic responsive
checks. Add `--screenshots` and a directory to save the simulated calendar
and editor. Run `EMP_EXPORT_BROWSER=0 python3 -B tests/fiscal_schedule.py --chrome`
against a disposable loopback database to check the actual account,
plan, payment, correction and concurrent edit flow.

For the owner controls, run `node --test tests/fiscalclients.test.mjs` and
`python3 -B tests/fiscal_clients.py --chrome` in `business-web` after the
build. The browser receives only synthetic data on loopback. Use the
optional `--screenshots` directory for desktop and mobile views.

For the combined owner and machine proof, run `EMP_EXPORT_BROWSER=0 python3 -B tests/fiscal_billing.py --chrome`
with the same disposable database and no inherited service configuration.
This test signs with the `openssl` program that `browser.py` already needs.
Its in-memory Ed25519 key is separate from the browser. Check the
fingerprint against the grant consent, refuse an out-of-scope call for free,
charge one ledger read and refuse a new signature after revocation. The
Chrome session and signed requests use loopback HTTPS and synthetic billing
evidence only.
