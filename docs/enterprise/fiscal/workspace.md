# Fiscal workspace in Empresas

**Construction contract.** [Ledger rules](ledger.md) govern this operational
subledger. [Cash rules](cash.md) cover balances, external payments, refunds,
corrections, statement matching and organization lifecycle reporting.
[Payment schedules](schedules.md) project outstanding balances by due date.
[Integration clients](clients.md) use independent grants and metered proofs.
[Goods profiles](products.md) pair current declarations with inventory or open sales.
[NFS-e review](nfse-review.md) checks open synthetic service drafts.
[Operations](operations.md) covers the switch, read limits, health and recovery.
[Issuance](../modules/fiscal-issuance.md) has its own release gates.

- **B-BR-FIS-002 / BUC-FIS-LEDGER.** A current, organization-wide owner,
  administrator or finance officer with `fiscal.ledger.manage` may read the
  workspace through the private company session. Recheck current membership,
  company, assignment and entitlement inside the transaction. Require fresh
  proof and a unique operation ID for each mutation. A direct unit role can reach only
  its [assigned establishment](establishments.md) under B-BR-FIS-207.
  Station badges, developer tokens and Stripe payments grant no access.
- **B-BR-FIS-003 / BUC-FIS-POST.** Record one stock or operating expense fact
  and its audit receipt atomically. The server computes costs and balances.
  A stock code keeps one unit in the organization. Corrections name a single
  original entry and use its stored amount. A confirmed replay returns the
  same reference. Reusing a reference for different facts is a conflict.
  Use expenses here for independent operating costs only. A reviewed fleet
  expense or a supplier payable already in Empresas must not be re-entered.
  Use [operating expense categories](ledger.md#monthly-operating-expenses)
  to explain the monthly expense total, including corrections and consumption.
- **B-BR-FIS-004 / BUC-FIS-PREPARE.** Prepare at most one draft per unreversed
  sale. Check `fiscal.document.prepare` and the ledger permission for the
  establishment of the original sale, resolved by the server. A
  correction invalidates its open draft. The selected document model is a
  requested classification for review. There is no reserved series or number,
  tax calculation, legal representation, submission, or authorization here.
  Display **SEM VALOR FISCAL**. Never reuse an incoming document as a draft.
- **B-BR-FIS-005 / BUC-FIS-SUBSCRIBE.** Only the current owner with fresh
  `subs.plan.manage` authority can start checkout. Use a dedicated Stripe
  [single-completion Payment Link](stripe-operations.md#single-completion-link-reservations) with a random reference. Verify signatures,
  environment, subscription, scope, price, period and settlement server-side.
  Only a current direct OWNER receives the checkout availability flag
  or test portal URL. For every other member return `sales=false` and an
  empty `portal_url`. Only the original owner may receive the
  [resume operation](stripe-operations.md#resume-a-pending-checkout)
  for an unexpired, still eligible reservation. The signed API omits billing entirely.
  A return URL never confers access. Keep sales closed until acceptance.
  Reconciliation and access to existing evidence must survive a sales stop.

Operations use integer centavos and thousandths. Internal management figures
are not statutory books, declared tax or evidence of payment. Reconcile the
actual invoice, collection, stock and accounting records separately.

- **B-BR-FIS-006 / BUC-FIS-READ.** A single private cursor binds the
  organization, account, membership and route. Read at most 100 balances,
  100 journal entries and 100 open drafts at the watermark from the first
  page. Later writes appear on refresh. An invalid or foreign cursor cannot
  select another organization's records. Each entry carries optional
  `corrected: true` after a full return or reversal. A
  [return by quantity](corrections.md#returns-by-quantity) marks the
  sale or purchase and its purchase corrections with `returned: true`.
  Either flag blocks another full compensation. The source alone carries
  the remaining quantity and amount. A sale can also include
  `draft_model` (55, 65 or NFSE as a string) if a draft was prepared at
  that cutoff. Omission means no such fact. On a corrected sale the
  model, if present, is historical. Never offer correction of an already
  corrected source or preparation of an already drafted sale. Derive both
  facts server-side even if the linked records are on a different page.
  Recheck both facts under lock on writes. A monthly report covers the entire
  Fiscal subledger in the organization's configured time zone, even if the
  overview is truncated. Use the half-open local calendar month and exact
  integer sums. Operating result equals revenue less cost of sales and
  expenses plus signed adjustments. Count original sale and service postings
  separately from corrections. Count drafts opened that month and still
  awaiting review. Never classify this report as a filed tax statement.

- **B-BR-FIS-007 / BUC-FIS-CLOSE.** Use the existing Empresas period
  gate under the same transaction and exact database timestamp as the
  posting. A closed local month rejects new movements and corrections.
  Preserve prior facts and allow authorized replays of prior success.
  A later correction belongs to its own open month. Preparing a draft
  does not rewrite the sale, backdate a posting or open a period.

## Beta admission

The [Fiscal switch](operations.md#switch) comes first: closed, none of the
routes below exists.

**B-BR-FIS-008 / BUC-FIS-PILOT.** With billing disabled, writes are limited to
development or an active company admitted through the existing Empresas
pilot. A server-side lookup of the pilot declaration, the organizations
capability and the current role are mandatory on the pilot route. Use invented
data only. Outside these conditions preserve read access for authorized
members. With isolated test billing configured, require verified active
settlement for new ledger, cash and draft operations. Existing receipts remain
readable. There is no signing role or live sales switch in this beta.

## Concurrent stock and reporting dates

**B-BR-FIS-009 / BUC-FIS-COUNT.** An absolute count uses the revision of the
SKU that the operator measured. The first observation of a new SKU uses
revision zero. A new movement of any kind advances the revision, even when
a later correction restores the same balance. A stale count returns a
conflict under the organization lock. Refresh, measure and confirm again.
An exact replay of a committed operation still returns its receipt.
A fact from before the count is [already inside it](corrections.md#day-of-the-fact).

**B-BR-FIS-010 / BUC-FIS-DATE.** Freeze the local calendar date and zone
of every posting and draft from the period gate at creation. A later
company time zone change cannot move the entry to another month or
reopen closed books. Corrections use the date of their own posting.
A posting that declares the [day of the fact](corrections.md#day-of-the-fact) uses that day.
The count of open drafts is a current view of records opened in the month.

## Agent navigation

| Question | Source |
| --- | --- |
| What can a beta operator do? | [Private panel](panel.md), [public product page](../../../landing/static/fiscal/index.html), [operating rules](ledger.md) |
| How does a client authenticate? | [Company gateway](../../../backend/internal/modules/fiscalissuance/adapters/http/routes.go), [versioned API](../../../contracts/openapi/v1.yaml), [role matrix](../permissions.md) |
| Where is authority checked at commit? | [Fiscal authority](../../../backend/internal/modules/organization/adapters/fiscal_authority.go), [transaction adapter](../../../backend/internal/modules/fiscalissuance/adapters/workspace.go), [period gate](../../../backend/internal/modules/review/adapters/periods.go) |
| How can an operator resume a restricted Sorriso DPS? | [Reservation and recovery](dps-recovery.md), [operator tests](../../../backend/internal/modules/organization/adapters/fiscal_dps_integration_test.go) |
| How does a model 55 attempt survive a lost reply? | [Numbering and recovery](nfe-recovery.md), [restore test](../../../backend/internal/modules/organization/adapters/fiscal_nfe_restore_integration_test.go) |
| How does an operator close, reopen or correct a stuck attempt? | [Journal outcomes](journal-outcomes.md), [outcome tests](../../../backend/internal/modules/organization/adapters/fiscal_journal_outcomes_integration_test.go) |
| Where does a confirmed document go, and who may take it? | [Stored documents](archive.md), [archive tests](../../../backend/internal/modules/organization/adapters/fiscal_archive_integration_test.go) |
| What can a company give to its accountant? | [Figures for the accountant](accountant.md), [accountant tests](../../../backend/internal/modules/organization/adapters/fiscal_accountant_integration_test.go) |
| How can finance review a whole statement? | [Batch contract](cash.md#reviewed-statement-batches), [transaction rules](../../../backend/internal/modules/fiscalissuance/domain/cash/statement.go), [failure and concurrency tests](../../../backend/internal/modules/organization/adapters/fiscal_statement_integration_test.go) |
| How did a SKU reach its current value? | [Stock card](stock-card.md), [movement checks](../../../backend/internal/modules/fiscalissuance/domain/ledger/card.go), [indexed page](../../../backend/db/queries/fiscal/stock.sql) |
| What has the company collected or paid? | [Cash rules](cash.md), [payment decisions](../../../backend/internal/modules/fiscalissuance/domain/cash/cash.go), [account and event queries](../../../backend/db/queries/fiscal/cash.sql) |
| What is due across all posting months? | [Terms and agenda](schedules.md), [allocation rules](../../../backend/internal/modules/fiscalissuance/domain/schedule/schedule.go), [time-bounded queries](../../../backend/db/queries/fiscal/schedules.sql) |
| How do payments affect access? | [Sandbox operations](stripe-operations.md), [event intake](../../../backend/internal/modules/fiscalissuance/adapters/stripehook/doc.go), [settlement reducer](../../../backend/internal/modules/fiscalissuance/domain/settlement/doc.go), [estimates](economics.md) |
| When may the product issue? | [Admission in Sorriso](sorriso-mt.md), [issuance workflow](implementation.md), [calendar](regulatory-calendar.md), [source directory](official-sources.md) |
| What has been validated against official files? | [National restricted schema](nfse-integration.md), [offline signed DPS](nfse-signing.md), [55 and 65 verification](nfe-validation.md), [MT status and protocol](nfe-integration.md) |

## API exercise

Use the [isolated company setup](../../operations/enterprise-activation.md)
and a synthetic active company. The beta uses the private Empresas API.
It does not accept Commercial Data keys or disclose organization data through
the developer site. For a server integration, follow the [signed API](clients.md)
and [CLI setup](client-cli.md). That interface has fourteen operational routes
on a separate prefix. It never receives the owner's cookie, a company
session token or access to checkout. It requires the isolated Fiscal
billing service. The web gateway has thirty-nine routes including the three
[owner controls](clients.md#private-owner-interface).

Use `POST /v1/orgs/{org_id}/fiscal/` followed by the operation below. Use
the same-origin company cookie and CSRF header. Never put credentials in
a URL, example, test output or prompt. The organization comes only from the
authorized path. Send JSON, no query parameters. Use a new canonical UUID
per independent write. Retain the same operation ID and original body on
an ambiguous retry. An unknown write result does not justify a second sale.

1. Read `overview/read` with `{}`. Check `billing.can_write` and the current
   permission. The `sales` flag permits a new checkout. With `sales=false`,
   only an explicit `resume_operation_id` allows the owner to confirm a
   pending attempt. Use the original plan and operation with fresh proof.
2. Post the three synthetic bodies below to `entries/post`, in order.
   Use a clean organization. A repeated first command returns its receipt
   with `replayed=true`. A changed amount with the same ID returns
   `409 OPERATION_ID_REUSED`.
3. Read the overview again. Expect 1,000 thousandths of FILTER, valued at
   1,000 centavos, 1,500 in revenue, 1,000 in costs and 200 in expenses.
   For the local posting month `report/read` returns a result of `"300"`
   centavos. Use [`stock/read`](stock-card.md#exact-inventory-lookup)
   to find the current position without paging. Read [`stock/history`](stock-card.md) with
   `{"sku":"FILTER","revision":2}`. Expect a sale and a purchase in that
   order, with zero opening and the same closing balance as the overview.
   A period closure prevents additional ledger entries.
4. Review the sale with `drafts/create`. Only SERVICE accepts NFSE. Only
   SALE accepts 55 or 65. Never present this record as an XML, authorization,
   receipt or printable fiscal representation. A full return compensates
   the sale and removes that draft from the open projection.
5. For a separate synthetic service, use the saved NFS-e draft ID with
   [`drafts/review`](nfse-review.md). Use the explicit service competence
   and check the original gross amount. Every outcome blocks issuance.
6. For a synthetic company, a member with both `fiscal.ledger.manage`
   and `org.legal_entity.manage` can use [`drafts/preview`](nfse-preview.md)
   to inspect the unsigned DPS for a qualifying service. Keep the preview
   transient and display SEM VALOR FISCAL. Never send it to an authority.
7. With the same two permissions, use [`drafts/goods-preview`](goods-preview.md)
   on an eligible synthetic merchandise draft in Sorriso. Read the saved
   product, company and establishment revisions first. Confirm the narrow
   2026 scenario explicitly. Discard the unsigned XML on any source change.
   A 409 requires a fresh review. No number is reserved.

```json
[
  {"schema_version":1,"operation_id":"7b0e2a54-0000-4000-8000-000000005201","kind":"PURCHASE","sku":"FILTER","unit":"UN","quantity_milli":2000,"amount_centavos":2000},
  {"schema_version":1,"operation_id":"7b0e2a54-0000-4000-8000-000000005202","kind":"SALE","sku":"FILTER","unit":"UN","quantity_milli":1000,"amount_centavos":1500},
  {"schema_version":1,"operation_id":"7b0e2a54-0000-4000-8000-000000005203","kind":"EXPENSE","amount_centavos":200}
]
```

Send each object separately. The array above is example notation only.
The draft request for the example sale is a separate command.

```json
{"schema_version":1,"operation_id":"7b0e2a54-0000-4000-8000-000000005204","sale_id":"7b0e2a54-0000-4000-8000-000000005202","model":"55"}
```

For the [merchandise profile](products.md), read `products/read` with
`{"sku":"FILTER"}`. A known SKU without a declaration returns `MISSING`
and revision 0. After reviewing the synthetic fields, use `products/save`
with that profile revision and a new operation ID. Read `products/read`
with `{"draft_id":"7b0e2a54-0000-4000-8000-000000005204"}` to inspect
the latest profile beside the original sale of 1,000 thousandths for
1,500 centavos. Stock and profile revisions advance independently.
A declaration leaves issuance blocked.

### Recording an external receipt and checking its statement

Before closing the period, use an owner or finance member with direct
whole-company rights. Read `cash/read` for the posting month. Use
[`cash/movements`](cash.md#movements-by-payment-month) to explain the flow
for the payment month across all source months. The three
entries above create 1,500 receivable and 2,200 payable centavos. Check
`cash/history` for the sale. Starting at revision 1, post each object to
`cash/record` separately. Use MATCH only after comparing the corresponding
statement, including its amount, direction and reference. The example
assumes a synthetic receipt already reflected in a synthetic statement.

```json
[
  {"schema_version":1,"operation_id":"7b0e2a54-0000-4000-8000-000000005205","entry_id":"7b0e2a54-0000-4000-8000-000000005202","revision":1,"kind":"SETTLE","amount_centavos":500,"method":"PIX","reference":"SYNTHETIC-5205"},
  {"schema_version":1,"operation_id":"7b0e2a54-0000-4000-8000-000000005206","entry_id":"7b0e2a54-0000-4000-8000-000000005202","revision":2,"kind":"MATCH","original_id":"7b0e2a54-0000-4000-8000-000000005205","direction":"IN","amount_centavos":500,"reference":"SYNTHETIC-5205"}
]
```

Expect 1,000 remaining receivable centavos, a PARTIAL sale at revision 3
and no unmatched cash events. The month of the receipt has one 500-centavo
inflow. The operating result stays 300. Read the current revision again
after every conflict or correction. If this sale is subsequently returned,
the 500 becomes payable until the customer receives a refund. Follow the
[cash contract](cash.md) to record that refund. None of these actions
transfers funds or creates a legal invoice.

For multiple payments or refunds, see [reviewed statement batches](cash.md#reviewed-statement-batches).
Use `cash/compare` before `cash/reconcile`. Do not reconcile an event that
was already matched individually. A reversal frees the reference, and the old
match stays with the reversed payment.

### Scheduling the outstanding amount

Before the return, read `cash/terms` for the example sale. At cash revision
3 and schedule revision 0, submit the following to `cash/schedule`. These
figures cover the original sale including the collected portion.

```json
{"schema_version":1,"operation_id":"7b0e2a54-0000-4000-8000-000000005207","entry_id":"7b0e2a54-0000-4000-8000-000000005202","revision":3,"schedule_revision":0,"installments":[{"due_date":"2028-02-29","amount_centavos":750},{"due_date":"2028-03-31","amount_centavos":750}]}
```

Read `cash/terms` again. Expect cash revision 3, schedule revision 1,
250 still due on the first installment and 750 on the second. For this
example company, `cash/agenda` with `{"period":"2028-02"}` returns
`"250"` receivable. The undated purchase and expense still total 2,200
payable. A subsequent return cancels both lines and moves the 500 owed
back to the customer into the UNDATED filter. See the
[snapshot and recovery rules](schedules.md#storage-and-recovery).

## Persistence, capacity and recovery

- Migrations [600](../../../backend/db/migrations/000600_fiscal_workspace.sql),
  [601](../../../backend/db/migrations/000601_fiscal_billing.sql),
  [602](../../../backend/db/migrations/000602_fiscal_access_indexes.sql),
  [603](../../../backend/db/migrations/000603_fiscal_cash.sql),
  [604](../../../backend/db/migrations/000604_fiscal_clients.sql),
  [605](../../../backend/db/migrations/000605_fiscal_schedules.sql),
  [606](../../../backend/db/migrations/000606_fiscal_replay_index.sql),
  [607](../../../backend/db/migrations/000607_fiscal_link_reservations.sql),
  [608](../../../backend/db/migrations/000608_fiscal_products.sql),
  [609](../../../backend/db/migrations/000609_fiscal_stock_history.sql),
  [610](../../../backend/db/migrations/000610_fiscal_dps_recovery.sql),
  [611](../../../backend/db/migrations/000611_fiscal_activity.sql),
  [612](../../../backend/db/migrations/000612_fiscal_nfe_recovery.sql),
  [613](../../../backend/db/migrations/000613_fiscal_journal_permits.sql),
  [614](../../../backend/db/migrations/000614_fiscal_cash_movements.sql),
  [615](../../../backend/db/migrations/000615_fiscal_stock_lookup.sql),
  [616](../../../backend/db/migrations/000616_fiscal_expense_category.sql),
  [620](../../../backend/db/migrations/000620_fiscal_checkout_resolution.sql),
  [625](../../../backend/db/migrations/000625_fiscal_journal_outcomes.sql),
  [630](../../../backend/db/migrations/000630_fiscal_purchase_correction.sql),
  [631](../../../backend/db/migrations/000631_fiscal_draft_replacement.sql),
  [632](../../../backend/db/migrations/000632_fiscal_bank_transactions.sql),
  [633](../../../backend/db/migrations/000633_fiscal_openings.sql),
  [634](../../../backend/db/migrations/000634_fiscal_occurrence_day.sql),
  [640](../../../backend/db/migrations/000640_fiscal_append_only.sql),
  [641](../../../backend/db/migrations/000641_fiscal_operation_status.sql) and
  [642](../../../backend/db/migrations/000642_fiscal_health.sql)
  require regenerated least-privilege grants. The three DPS and four NF-e tables are
  reserved for a dedicated operator. The web login has no grants on them
  or on the [local permit table](restore-fence.md). Migration 614 adds an
  ordered index. Both 614 and 615 extend the signed read constraint.
  Migration 616 adds a checked column with an empty default and validates
  existing entries. Rehearse the table lock on a restored copy first.
  Upgrade all API instances before enabling the new report in the web app.
  On rollback, withdraw the new controls first. Preserve the column, the
  original receipts and their category-aware replay path. Older API
  versions cannot replay a categorized write or display its label.
  Migration 630 adds nullable [correction](corrections.md) columns and revalidates
  the movement checks. An API older than it cannot read a corrected purchase,
  so do not roll the API back after the first correction.
  Migration 631 lets a sale keep earlier drafts and indexes organization audit
  events, which scans that table under a lock. An older API would show a
  replaced draft as open, so do not roll the API back after the first replacement.
  Migration 632 replaces the unique bank reference index. An older API keeps
  refusing every repeated reference, but its statement check would compare a part
  with its own amount. An older API does not know the kinds of migration 633 and
  would hide opening accounts, so do not roll it back after the first opening.
  Allow for index creation and constraint validation locks before
  upgrading a populated database. Deploy the schema and its runtime grants before enabling
  signed movements and stock lookup. Disable these routes on rollback and retain receipts.
  The new operating rows and checkouts use forced RLS. The provider inbox stores restricted test event
  facts and digests, separate from company rows. Digests remain sensitive.
- User writes hold the existing organization root lock. This serializes
  conflicting stock effects per company. There is no external I/O inside
  the transaction. Each posting carries its post-balance, original link and
  attributable receipt. The database rejects a second correction or draft.
  Treat a retry after a deadlock as the same command.
- The keyset cursor expires after 15 minutes. Refresh after new operations.
  A month uses each record’s original reporting day.
  It is an operating report. Before any statutory use, review historical
  attribution rules, time zone changes and reconcile source records.
- The provider inbox deduplicates authenticated event IDs and hashes of the normalized facts.
  An unrelated return URL, invoice or adjustment cannot enable access.
  The reconciliation query follows subscription, session, invoice and intent.
  After 32 attempts, decline new checkouts. Preserve existing settlements
  and the last pending replay. Over 32 historical attempts or over 1,024
  related facts for one checkout require manual review. Never grant from
  a partial set.
- Retain the existing organization, account and device admission limits.
  Benchmark root contention, page reads, statement latency, provider bursts,
  isolation from public search and recovery under representative data before
  any commercial SLA. No production throughput is certified.
- Roll back by closing new sales, preserving the webhook for unsettled
  evidence, disabling the new UI or reverting the application through the
  normal release path. Never drop history to roll back a release. Restore a
  backup to an isolated database and reconcile audit receipts, inventory and
  provider evidence before reopening. Never replay a fiscal transmission.

## Reproduce the beta checks

1. Run `make test-fiscal` at the repository root for the isolated domain,
   adapters, pricing, schema guards, CLI orchestration, configuration and
   contract projection. It uses synthetic events and no merchant account.
   The Go SDK and other repository dependencies must be available.
   `python3 scripts/fiscal-checks.py` runs the same suites as the
   [continuous gate](operations.md#continuous-checks) and refuses a silent skip.
2. With a dedicated disposable loopback PostGIS DSN, run the integration
   checks below from `backend/`. They create temporary databases and
   ordinary runtime roles. Do not use a database shared with any deployment.
3. Follow the [browser setup](../../../business-web/README.md#commands).
   The [journal test](../../../business-web/tests/fiscal_api.py) uses a
   synthetic owner. The [billing test](../../../business-web/tests/fiscal_billing.py)
   intercepts the hosted checkout navigation, signs local events and exercises
   the real HTTP receiver. It checks resuming the same reservation after
   a new login, a stale click after confirmation, invalid signatures,
   duplicate delivery, activation, isolated client grants, scope refusals,
   six metered calls, revocation and suspension after a refund. It does not
   open Stripe, authorize payment, use an issuer or confirm sandbox delivery.
   The [cash test](../../../business-web/tests/fiscal_cash.py) records
   payments, handles a competing write, checks a match with a local
   synthetic CSV and compensates a payment and sale. The [schedule
   test](../../../business-web/tests/fiscal_schedule.py) covers leap days,
   partial payment allocation, changes, stale revisions, clearing and
   returns. The [NFS-e test](../../../business-web/tests/fiscal_review.py)
   verifies a gross amount after partial settlement and a concurrent return.
   The [stock card test](../../../business-web/tests/fiscal_stock.py)
   checks return valuation and stable pagination across a concurrent purchase.
   No bank credentials or payment instructions are used.
4. The [national](nfse-integration.md) and [state](nfe-validation.md) schema
   exercises require separate public files. Run the external checks with
   their documented digest pins. Never infer approval from XSD validation.

```sh
go test -race -count=1 -timeout=45m -tags=integration \
  -run '^TestFiscal|^TestAuthorizationMatrixActualCompanyHTTP$|^TestRuntimeScriptMatchesHead$' \
  ./internal/modules/organization/adapters ./internal/platform/migrate \
  ./internal/platform/runtimegrants ./internal/platform/apicontract
```

## Disposable load sample

Run the following from `backend/` with the explicit disposable loopback
PostGIS test DSN configured as in the [test instructions](../../../backend/README.md).
The benchmark creates and drops its own database. It seeds 20,000 journal
entries over 1,000 SKUs and 20,000 partial payments. Under the ordinary
runtime role, sub-benchmarks check stock and journal reads, the opening
cash page with exact totals, page 201 and the lifecycle payable count.
Test movement totals and page 201 independently. Match 19,800 payments
in a separate transaction, page through pending movements, then roll
back the matches. Then add 2,000 services and
15,000 [schedule versions](schedules.md#local-load-sample). Exercise three
filters at opening and at page 111, checking balances before and after
two late-arriving payments. The benchmark excludes gateway costs,
provider activity, concurrent writers,
storage growth over time and network latency beyond loopback. Use a
dedicated host and production-shaped workloads before setting any SLA.

```sh
go test -tags=integration -run '^$' -bench '^BenchmarkFiscalReads$' -benchtime=100x -benchmem ./internal/platform/migrate
```

## Request boundaries

For `entries/post`, omit optional fields that do not apply. Explicit
`null`, empty product identifiers, empty units and empty original references
are malformed. A count requires `expected_revision` in addition to its
absolute quantity. A transfer, a purchase correction and a return by quantity
also require it (B-BR-FIS-WEB-007 in [the panel](panel.md)). Every other entry
rejects that field. An unexpected key or a duplicated key is always malformed,
even if values agree.

## Contract for agents

Generate a narrow OpenAPI 3.1 JSON document for offline tooling with Python
and the existing PyYAML tooling. The [generator](../../../scripts/fiscal_contract/export.py)
accepts the thirty-nine documented same-origin operations only. It follows local
references from the canonical contract. It refuses missing guards, changes to
proof or permission requirements, unreviewed paths and external references.
The output contains no active server, login key, issuer, client token or
Stripe endpoint. Inspect it offline in a trusted tool. Do not publish the
private API as a service for third-party keys.

The [second generator](../../../scripts/fiscal_contract/machine.py) exports
the fourteen server integration operations separately. Its authentication
scheme, refusal format, usage headers and cursor scope are specific to this
transport. The external overview excludes all billing fields. Run both
projections after changing the canonical contract or operating vocabulary.

```sh
python3 -B -m unittest discover -s scripts/fiscal_contract
python3 -B scripts/fiscal_contract/export.py > /tmp/abastevo-fiscal-beta.json
python3 -B scripts/fiscal_contract/machine.py > /tmp/abastevo-fiscal-api.json
```
