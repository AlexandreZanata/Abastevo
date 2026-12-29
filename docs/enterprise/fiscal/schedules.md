# Fiscal installments and due dates

## Rules

**B-BR-FIS-020 / BUC-FIS-TERMS.** A direct finance member or owner with
both [cash permissions](cash.md) may record the payment terms agreed for
a SALE, SERVICE, EXPENSE or PURCHASE in the operating journal. Use the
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
match changes no balances. When the journal source is corrected, all
scheduled lines are CANCELLED with zero paid allocation and zero balance.
Show any remaining refund as a single undated balance in the direction
given by the corrected cash account. Do not count a payment obligation
twice in company closure. Mark unpaid or partly covered lines OVERDUE if
before the current organization-local day, TODAY if equal and UPCOMING
otherwise. A fully covered line is PAID. Preserve original face amounts
and due dates for PAID and CANCELLED lines. Derive the local day from the
database clock and current organization time zone.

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
  Return [] when absent or cleared. A clear preserves the new revision.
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
duplicate versions. Validate the original face and the cash revision under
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

After a restore, keep writes closed until audit receipts, original faces,
cash balances and version chains agree. Inside an authorized transaction
for one organization, the following diagnostic should return no rows.
It reports counts only and never repairs history.

```sql
WITH versions AS (
  SELECT s.entry_id, s.schedule_revision, s.face_centavos, e.kind,
         e.expense, e.value_after - e.value_before AS purchase, e.revenue,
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
   OR face_centavos IS DISTINCT FROM CASE
     WHEN kind='PURCHASE' THEN purchase WHEN kind='EXPENSE' THEN expense
     WHEN kind IN ('SALE','SERVICE') THEN revenue END
GROUP BY kind;
```

On a missing scope this query also returns no rows. Verify current scope,
authorized row visibility and independent source/destination counts first.
Review [recovery limits](clients.md#read-only-reconciliation) before opening
the signed API.

## Local load sample

A PostgreSQL 18 / PostGIS 3.6 disposable run under the non-owner runtime
role on 2026-12-28 (MT) used 20,000 purchases with partial payments, 2,000
services, 15,000 schedule versions including 2,000 clears and 11,000 open
rows per filter. The [benchmark](../../../backend/internal/platform/migrate/fiscal_capacity_integration_test.go)
checks totals, ordering, a later payment to each group and the frozen
cursor. Each timed query returns up to 51 rows including the lookahead.

| Filter | First page mean | Page 111 mean |
| --- | ---: | ---: |
| Due month | 180.9 ms | 185.1 ms |
| Overdue | 203.7 ms | 136.9 ms |
| Undated | 139.1 ms | 100.7 ms |

These are ten iterations per case on a shared development host using
loopback and memory-backed storage. They do not establish production
latency or throughput. Reproduce with the [disposable setup](workspace.md#disposable-load-sample)
and the following command from the backend directory.

```sh
GOMAXPROCS=3 go test -p=2 -tags=integration -run '^$' -bench '^BenchmarkFiscalReads$/^agenda-' -benchtime=10x -benchmem ./internal/platform/migrate
```

## Local recovery sample

On 2026-12-28 (MT) the [isolated restore procedure](clients.md#disposable-restore-exercise-on-2026-12-28-in-mt)
was repeated through migration 605 with six independent client scopes.
PostgreSQL 18.6 / PostGIS 3.6.4 ran two template0 databases on one server.
The source applied 395 migrations. The destination had zero pending after
restore. A temporary non-owner role without superuser or RLS bypass used
the generated runtime grants in each database.

- A 3,578,944-byte custom dump took 1.69 s and restore took 4.87 s.
  Normalized digests and counts matched for 495 rows in 18 tables,
  including 395 migration ledger rows. The catalog checks covered 27
  foreign keys, 63 checks and 43 indexes in 11 Fiscal tables. Ten had
  forced organization policies. The provider inbox is separate.
- Two synthetic organizations held six schedule versions, including two
  clears. Each database passed 48 agenda queries and 74 negative probes.
  Repeated checks included earlier cutoffs, replacements, undated accounts,
  partial payment, statement matching and overdue balances. The diagnostic
  above found zero discrepancies with three visible versions per company.
  An intentionally incorrect audit target in a separate transaction
  produced one discrepancy and rolling back restored zero.
- Net receipts were BRL 3.50. Remaining receivables were BRL 11.50 and
  payables BRL 20.00. Twenty-eight charged calls across all ten operations
  reconciled to four term counters. Two command retries were uncharged.
  Eight schedule receipts were linked. Both active and revoked client
  grants retained the original permissions.

This checks a local logical restore only. Global role recovery, remote
storage, credential rotation, point-in-time recovery and a second host
require separate exercises before commercial release.
