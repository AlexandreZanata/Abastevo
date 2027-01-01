# Fiscal installments and due dates

## Rules

**B-BR-FIS-020 / BUC-FIS-TERMS.** A direct finance member or owner with
both [cash permissions](cash.md) may record the payment terms agreed for
a SALE, SERVICE, EXPENSE, PURCHASE or [opening account](corrections.md#openings)
in the operating journal. Use the
existing cash authorization, fresh proof for writes, period gate at the
time of recording, audit and paid or pilot admission. Signed integrations
use `schedule.read` and `schedule.write` with the same [meter](clients.md).
Existing cash grants must never gain schedule rights implicitly. Grant
`schedule.read` to see balances, dates and payment allocations. Grant
`schedule.write` separately to set, replace or clear a plan. Neither one
authorizes a settlement, a match, a refund or raw cash history.
This is a record of expected payments. Never move money, mark an invoice
paid, post ledger entries or alter actual cash flow here.

A plan has 1 to 60 installments with strictly increasing valid calendar
dates from 2000-01-01 to 2099-12-31 and positive integer BRL centavos.
The sum must exactly equal the amount due, including any amount already
paid. That is the original face unless the [purchase was corrected](corrections.md#purchases). Past due dates are allowed. Never backdate the plan recording itself.
Only OPEN and PARTIAL accounts can be scheduled or rescheduled. An empty
array clears an existing plan. Never clear an absent or already cleared
plan. Reject a replacement identical to the active plan. Use both the
observed cash revision and the latest schedule revision. A schedule changes
only its own revision, starting at zero before the first plan. Keep every
version, including a clear, linked to its audit receipt. A repeat with the
same operation and body returns the original receipt. A stale revision or
ineligible change conflicts. A mismatch with face or invalid line fails
validation. No scheduled amount accrues interest or changes by time alone.

**B-BR-FIS-021 / BUC-FIS-ALLOCATE.** Apply net paid centavos in ascending
due date order from the first installment. A partial amount reduces the
earliest open line. A reversed payment reopens the last covered line first.
A new plan reallocates current net payments in the same order. A statement
match changes no balances. When the journal source is returned or reversed,
all scheduled lines are CANCELLED with zero paid allocation and zero balance.
Show any remaining refund as a single undated balance in the direction
given by the corrected cash account. A [purchase correction](corrections.md#purchases)
cancels no line. While the plan does not add up to the new amount due, it
does not apply, the whole balance is undated and the plan revision stays.
Do not count a payment obligation twice in company closure. Mark unpaid or
partly covered lines OVERDUE if before the current organization-local day,
TODAY if equal and UPCOMING otherwise. A fully covered line is PAID. Preserve
original face amounts and due dates for PAID and CANCELLED lines. Derive the
local day from the database clock and current organization time zone.

**B-BR-FIS-022 / BUC-FIS-AGENDA.** Show outstanding installments by due
month across all source months. OVERDUE selects balances before the local
day across months. UNDATED selects positive balances without a current
plan, including overpayments owed back. Never include paid or cancelled
lines. Freeze local day, posting watermark, filter and full-result totals
across pages. Order ascending by due date, then entry ID and line number.
Use a bound private cursor. A new payment or reschedule appears on refresh.
The agenda is a forecast and is independent of payment and invoice dates.

## Wire contract

POST under `/v1/orgs/{org_id}/fiscal/` and `/v1/fiscal/organizations/{org_id}/`.
Apply the exact existing cash permissions and envelopes. Canonical UUIDs.
Each object is closed. Refuse unknown fields, aliases, duplicate fields,
nulls and malformed dates. Use positive safe revisions for cash, nonnegative
safe revisions for plans. Per-line amounts are integers up to 1000000000000.
Dates use YYYY-MM-DD. The maximum request size remains 8192 bytes.

- `cash/terms` (schedule.read) takes `{entry_id}`. Return
  `{item,today,schedule_revision,installments}`. Item is the unchanged
  [cash item](cash.md#company-http-contract). Each installment is
  `{number,due_date,amount_centavos,paid_centavos,balance_centavos,state}`
  with number 1..60 and state PAID, CANCELLED, OVERDUE, TODAY or UPCOMING.
  Return [] when the plan is absent, cleared or no longer adds up to the amount
  due. A clear preserves the new revision.
- `cash/schedule` (schedule.write) takes
  `{schema_version:1,operation_id,entry_id,revision,schedule_revision,installments}`.
  Each input installment is exactly `{due_date,amount_centavos}`. Empty []
  requests removal. Return the existing `{operation_id,replayed}` receipt.
  Refresh terms and the visible agenda after any committed change.
- `cash/agenda` (schedule.read) takes `{period,cursor?}`. Period is a due
  month YYYY-MM in 2000–2099, OVERDUE or UNDATED. Empty cursor or omission
  opens the first page. Return
  `{period,today,items,receivable_centavos,payable_centavos,more,next_cursor}`.
  Both totals are canonical nonnegative integer strings for all matching
  balances in direction IN and OUT respectively. Items has at most 50 rows.
  Each row is `{entry_id,kind,sku,direction,number,due_date,balance_centavos,state}`.
  Entry, kind, SKU and direction follow the cash item. Balance is positive.
  A scheduled row has number 1..60 and state OVERDUE, TODAY or UPCOMING.
  An undated row has number 0, empty due_date and state UNDATED.
  Use cash/history and cash/terms with the selected entry ID to see the
  latest account and its payments before a mutation. A cursor is at most
  2048 characters and is empty exactly on the last page.

## Storage and recovery

[Migration 605](../../../backend/db/migrations/000605_fiscal_schedules.sql)
stores one immutable version per accepted change. The three arrays in a
single row hold due dates, amounts and cumulative amounts in matching
order. A database constraint checks shape, nulls, strict chronology,
positive amounts, every cumulative step and the final amount before commit.
An empty triple is a clear. Runtime privileges allow only SELECT and INSERT.
Forced organization policies, scoped foreign keys and a unique pair of
source and plan revision per company prevent cross-company references and
duplicate versions. Validate the amount due and the cash revision under
the root lock. The storage constraint alone cannot infer the journal face.

The approval and the cash record have separate revision counters. The
[adapter](../../../backend/internal/modules/fiscalissuance/adapters/schedules.go)
uses the existing organization transaction for proof, audit and insertion.
For a lost response repeat the same operation and same document with
fresh transport proof. On a conflict refetch terms, compare with the
intended changes and obtain a new confirmation before replacing a plan.
A new attempt after a changed balance requires a new operation ID.

For each line the remaining amount is its cumulative total less net
payments, clamped to zero and the line amount. The
[Go allocation](../../../backend/internal/modules/fiscalissuance/domain/schedule/schedule.go)
and the [SQL forecast](../../../backend/db/queries/fiscal/schedules.sql)
must agree. The query resolves the latest version before filtering dates.
It resolves refunds outside the plan, excludes matches and uses the same
posting cutoff for plans, entries, corrections and cash. The first page
computes full totals. Later pages reuse authenticated totals even as new
facts arrive. Do not sum OVERDUE and a due month together. Their populations
can overlap. For an independent reconciliation, sum all distinct due months
once plus UNDATED at one cutoff. Compare both directions with the source
accounts across all posting months. Never add the forecast to the ledger.

After a restore, keep writes closed until audit receipts, plan totals,
cash balances and version chains agree. Inside an authorized transaction
for one organization, the following diagnostic should return no rows. It
compares each plan with the amount that its account owed when the plan was
recorded, also after a purchase correction. It reports counts only and
never repairs history.

```sql
WITH versions AS (
  SELECT s.schedule_revision, s.face_centavos, e.kind,
         COALESCE((SELECT c.acquired_value FROM org_fiscal_entries c
                   WHERE c.org_id=e.org_id AND c.corrects_id=e.operation_id
                     AND c.recorded_at<=s.recorded_at
                   ORDER BY c.sequence_no DESC LIMIT 1),
           CASE WHEN e.kind='PURCHASE' THEN e.value_after-e.value_before
                WHEN e.kind='EXPENSE' THEN e.expense
                WHEN e.kind IN ('SALE','SERVICE') THEN e.revenue
                ELSE e.opening END) AS owed,
         row_number() OVER (PARTITION BY s.org_id, s.entry_id ORDER BY s.recorded_at) AS seq,
         a.action, a.target_type, a.target_id, s.operation_id
  FROM org_fiscal_schedules s
  JOIN org_fiscal_entries e ON e.org_id=s.org_id AND e.operation_id=s.entry_id
  JOIN org_audit_events a ON a.org_id=s.org_id AND a.operation_id=s.operation_id
  WHERE s.org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid
)
SELECT kind, count(*) AS inconsistent
FROM versions
WHERE seq<>schedule_revision OR action<>'fiscal.schedule.recorded'
   OR target_type<>'fiscal.schedule' OR target_id IS DISTINCT FROM operation_id
   OR face_centavos IS DISTINCT FROM owed
GROUP BY kind;
```

On a missing scope this query also returns no rows. Verify current scope,
authorized row visibility and independent source/destination counts first.
Review [recovery limits](clients.md#read-only-reconciliation) before opening
the signed API.

## Local load sample

The [benchmark](../../../backend/internal/platform/migrate/fiscal_capacity_integration_test.go)
seeds 20,000 purchases with partial payments, 2,000 services, 15,000
schedule versions including 2,000 clears and 11,000 open rows per filter.
It reads the due month, overdue and undated filters under the non-owner
runtime role at the first page and at page 111. It checks totals, ordering,
a later payment to each group and the frozen cursor. Each timed query
returns up to 51 rows including the lookahead.

Times from a shared development host over loopback do not establish
production latency or throughput. Prepare the [disposable setup](workspace.md#disposable-load-sample)
and run the following command from the backend directory.

```sh
GOMAXPROCS=3 go test -p=2 -tags=integration -run '^$' -bench '^BenchmarkFiscalReads$/^agenda-' -benchtime=10x -benchmem ./internal/platform/migrate
```

## Local recovery sample

Repeat the [same-server restore exercise](clients.md#same-server-restore-exercise)
with schedules. Give each of the two synthetic organizations schedule
versions that include a clear, a replacement, an undated account, a partial
payment, a statement match and an overdue balance. Call the signed
operations of cash and schedules with one client per scope, and repeat two
commands. After the restore both databases must agree on

- the agenda answers of each filter, also with an earlier cutoff,
- the net receipts and the remaining receivables and payables,
- the charged receipts per term, without the repeated commands,
- the permissions of active and revoked client grants.

The diagnostic above must return no rows for each company. Prove that it
can fail. On the copy, as the database administrator, raise the
`schedule_revision` of the latest version of one account in a transaction
that is rolled back. Expect exactly one discrepancy, of that kind.

This checks a local logical restore only. Global role recovery, remote
storage, credential rotation, point-in-time recovery and a second host
require separate exercises before commercial release.
