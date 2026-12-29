# Merchandise stock card

**B-BR-FIS-033 / BUC-FIS-STOCK-CARD.** In the private Fiscal inventory a
company operator selects an item and audits how the recorded quantities
and carrying amounts reached the balance shown. Integrations with
`ledger.read` can request the same page. Use company-wide
`fiscal.ledger.manage` for the workspace and the usual signed client,
active mandate, paid term and metering checks for integrations. Charge
one unit per successful machine page. No write, legal issuance, personal
data, billing information, product classification, cross-company query
or access to the company's internal fuel tanks. Never expose inputs in
URLs, storage, logs or telemetry.

## Exact inventory lookup

**B-BR-FIS-044 / BUC-FIS-STOCK-LOOKUP.** Find a single merchandise
balance by its exact company stock code, including an item outside the
current 100-item overview page or one that has been depleted. Use
`POST /v1/orgs/{org_id}/fiscal/stock/read` or a freshly signed
`POST /v1/fiscal/organizations/{org_id}/stock/read`. Both accept exactly
`{"sku":"FILTER-01"}`, plus the optional [establishment](establishments.md#requests),
with the same limits and SKU grammar as history.
Apply the same company and client controls. Each successful signed
lookup consumes one `ledger.read` unit. A miss consumes no paid unit.
Refusals still count toward the existing abuse controls.

Return the latest committed `{sku,unit,quantity_milli,value_centavos,revision}`
as an overview item, independently of any overview cursor. A known
depleted SKU returns 200 with both amounts zero, the prior unit and a
positive revision. Unknown and foreign-only codes have the same 404.
No partial matches, wildcard search, normalization by the server,
per-item request for a full inventory page or creation on miss.
The ledger revision is independent of the product profile revision.

Use this revision for a history read. For an absolute count, show
the current balance and require confirmation with the same unit and
`expected_revision`. A zero balance is never sufficient to infer a new
SKU. After a conflict refresh and ask for a new count. Never transfer
the observed quantity to a newer revision without confirmation. A
failed lookup is no evidence of an absent SKU.

## Request

POST JSON to `/v1/orgs/{org_id}/fiscal/stock/history` or
`/v1/fiscal/organizations/{org_id}/stock/history`. Required `sku`
(uppercase ASCII letters or digits first, then also dot, hyphen and
underscore, 1–40 characters) and integer `revision` (1 through
9007199254740991) as returned by `overview/read` or `stock/read`. This identifies
an exact historical high-water mark for that SKU in one
[establishment](establishments.md#requests), sent in the same way. Optionally send
`cursor` (nonempty string up to 2048 characters) from the preceding page
with the same SKU and revision. Use the normal private proof or a fresh
[machine signature](clients.md) on every request. No nulls, missing
required fields, duplicates, unknown fields or aliases. Limit 8192 bytes.
Malformed fields, an empty SKU or an invalid or transplanted cursor give
400. Invalid nonempty SKU or revision range gives 422. Absent SKU, foreign-only SKU or revision
beyond this company's last posting gives 404. Missing authority fails
before data access. A broken chain fails closed.

## Response

Return 200 with exactly `sku`, `unit`, `revision`, `opening_quantity_milli`,
`opening_value_centavos`, `closing_quantity_milli`, `closing_value_centavos`,
`movements`, `more`, `next_cursor`. A page contains 1–50 consecutive
movements, newest first, beginning at the requested revision on the
first page. Page opening is before its oldest operation. Closing is after
its newest. For each page going back, check that its closing equals the
previous page's opening and its first revision is one less than the
previous last. Require `more` exactly when older revisions remain.
Only then return a nonempty next cursor bound to actor, organization,
route, SKU, revision and next position. The final page ends at revision
one with zero opening and an empty cursor. New sales, returns or counts
cannot change a previously selected history.

Every movement has exactly the following fields.

- `revision`, `operation_id`, `original_id`, `kind`, `recorded_at`,
  `reporting_day`. Use a canonical UUID for the operation and its
  correction source, empty original otherwise. Time is RFC3339 and
  the reporting day is the immutable local YYYY-MM-DD at posting.
- `unit` only on an undone movement in an [earlier unit](corrections.md#item-unit)
  of the item.
- `corrects_id` only on a `CORRECTION` and on its reversal, with the
  UUID of the [corrected purchase](corrections.md#purchases).
- `quantity_delta_milli`, `value_delta_centavos`,
  `quantity_after_milli`, `value_after_centavos`.
- `revenue_centavos`, `cost_centavos`, `expense_centavos`,
  `adjustment_centavos`. All quantities and money are exact integers.
  Preserve the signed [journal effects](ledger.md), including zero-cost
  residuals, a zero movement for an unchanged count, original cost on
  return and full reversal. Exclude services and direct expenses.

Do not infer carried amounts from a rounded unit price. A physical count,
reversal or return is a separate fact. Keep all earlier records unchanged.
Use the existing unique organization, SKU and sequence index for a bounded
range per page. Never scan all history to find totals. Use a snapshot from
the overview when a refresh is needed.

## Deployment and recovery

Review existing `ledger.read` clients with the owner before enabling
the route. The scope includes historical quantities and amounts.
Apply [migration 609](../../../backend/db/migrations/000609_fiscal_stock_history.sql)
before deploying history readers and [migration 615](../../../backend/db/migrations/000615_fiscal_stock_lookup.sql)
before deploying exact lookup. Each replaces the validated request action check.
Budget for a lock and validation scan on the request table and rehearse
on a representative copy. Retain every request and regenerate the runtime
grants as described in the [workspace](workspace.md). Roll back the
application first. Keep the expanded check while stock receipts exist.
After restore verify the validated action check, forced RLS and receipt
counts. Reconcile returned goods against the original sale and compare
the last balance with the overview before resuming traffic.

## Verification

From the repository root with a disposable loopback PostGIS administrator
connection supplied privately in `ANPFUEL_TEST_DATABASE_URL`, follow the
[workspace prerequisites](workspace.md#reproduce-the-beta-checks).

```sh
(cd backend && go test -tags=integration -race -count=1 -run '^TestFiscalStock(History|Lookup)' ./internal/modules/organization/adapters)
(cd backend && go test -tags=integration -run '^$' -bench '^BenchmarkFiscalReads$/^stock-(card|lookup)$' -benchtime=100x -benchmem ./internal/platform/migrate)
(cd business-web && npm run build && EMP_EXPORT_BROWSER=0 python3 -B tests/fiscal_stock.py --chrome)
```

The [fixture](../../../backend/internal/platform/migrate/fiscal_capacity_integration_test.go)
includes 10,000 purchases of one SKU and 10,000 reversals in reverse order.
In a loopback run of 100 reads per position the mean time per page was
0.325 ms for recent reversals, 0.246 ms in the middle and 0.251 ms for
the oldest page. This measures the generated query and Go row retrieval
under the runtime role, excluding HTTP, authentication and metering.
Remeasure under the intended concurrency before setting a service target.

The Chrome scenario used a return after a cost change and a second SKU
updated between pages. A same-server custom dump and restore reproduced
all 118 rows across 13 fiscal and audit tables, including 58 postings.
This checks data recovery in an isolated instance. Cluster failover,
off-site restoration and recovery time remain separate release checks.
