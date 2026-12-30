# Fiscal integration clients

**B-BR-FIS-017 / BUC-FIS-GRANT.** Only a direct organization OWNER with
fresh company proof and `subs.plan.manage` may register a Fiscal client.
Use only the public part of an independently generated Ed25519 key pair.
Do not collect or deliver a private key via Abastevo. The client ID is
the UUID of the grant operation. Grant each permission explicitly. A grant
expires within 90 days and there may be at most 20 live grants per company.
To rotate, register a different key, test it, then revoke the old grant.
A receipt is bound to its original client ID. Recover uncertain results
under that grant before planned rotation. On suspected compromise revoke
immediately and reconcile with the owner using existing journal evidence.
Revocation is permanent. List and revoke remain available to the current
owner after billing access ends. Use the existing transactional audit and
never expose key bytes on read. Do not reuse keys between integrations.
A change of ownership invalidates the old owner's mandate. A grant can also
[name the establishments](establishments.md#rules) it reaches (B-BR-FIS-208).

**B-BR-FIS-018 / BUC-FIS-CALL.** Integration traffic requires a separate
signed proof, current direct owner mandate, active organization and verified
Fiscal test subscription for every call. Recheck under the same locks as
the corresponding ledger operation. No company cookie, Data API key,
station proof or web entitlement can invoke a machine route. Only the
fourteen listed operating routes are available. No Stripe administration,
legal emission, plan, credential or organization management via machine
proof. Bind requests to the exact body, path, account scope and a short
validity window. Reject duplicate signed requests. Preserve the original
operation ID on business retries with a new signed request ID.

**B-BR-FIS-047 / BUC-FIS-CONFIRM-MANDATE.** Verify the signed body and
requested scope against the immutable client grant before acquiring
company locks. After the account, entitlement, organization and direct
authority checks, reconfirm the exact organization, grant, account,
owner membership and original assignment in one statement. Use the
same database statement instant for the grant interval, assignment
interval and signed timestamp. A grant revoked or expired during the
wait is unauthorized. An ended or superseded owner assignment is
forbidden, even after reappointment of the same member. Reject stale
proofs before billing, proof reservation, observation or any ledger
effect. Keep the term check, locks, rollback and replay rules intact.
Never cache this decision across requests.

**B-BR-FIS-019 / BUC-FIS-METER.** All clients of the organization share
one allowance per verified paid term. Charge one accepted application call
per page or mutation, atomically with the result. Do not consume units for
an unsuccessful call, identical command replay, portal interaction or
webhook. Refuse excess usage without committing any business effect.
Starter allows 25,000, Business 150,000 and Scale 1,000,000 calls.
These are beta test limits. No overage purchases or document fees.

**B-BR-FIS-023 / BUC-FIS-RECOVERY.** After a signed request passes the
admission checks, reserve the proof before reading the term counter. If
the counter is already full, refuse a read with `429 QUOTA_EXCEEDED` before
business validation or querying the ledger. The reservation survives.
Concurrent reads still compete for the last unit at commit. Writes must
reach the normal idempotency check even at full quota. An identical retry
with a fresh proof recovers its receipt subject to both rolling limits
below. A different command under the same operation ID remains a conflict.

**B-BR-FIS-037 / BUC-FIS-ACTIVITY.** A direct owner with fresh proof
can distinguish calls charged against the current term from accepted
recoveries and refused attempts. Count one outcome per newly reserved
signed request committed in the verified company and paid term, across all
clients. Count a refusal only after the business savepoint has been rolled
back or before opening it on an exhausted read. A duplicate proof, failed
admission, browser interaction or aborted outer transaction adds nothing.
The counters contain no credentials, request contents or client breakdown.
A counter failure must roll back the entire transaction.

When quota is full, preserve input and operation identity checks. A new
well-formed write stops inside the audit callback before journal access.
An identical recovery still reaches the replay budget and a changed command
still conflicts. This never disables manual access or changes plan prices.

## Private owner interface

All paths use POST relative to `/v1/orgs/{org_id}/fiscal/` and the normal
private company proof, same-origin cookie and CSRF header. All three
require fresh proof. Use canonical UUIDs and exactly the documented fields.

- `clients/list` accepts `{}` and returns
  `{enabled,plan,term_start,term_end,limit,used,clients}`.
  Plan is STARTER, BUSINESS or SCALE while enabled. When disabled the
  plan is empty and all four numeric fields are zero. Term boundaries
  are integer Unix seconds. The array contains unexpired, unrevoked grants
  with `{client_id,fingerprint,scopes,created_at,expires_at}`.
  Send `{"include_activity":true}` to add an `activity` object. Omitting
  the flag or sending false preserves the original seven fields. Reject
  unknown fields and null. Activity contains five nonnegative integers.
  `since` is the Unix second of the earliest admission counted by the new
  instrumentation in this term. `replays` counts free recoveries.
  `refusals` includes the two disjoint subsets `quota_exceeded` and
  `rate_limited`. The latter covers the verified replay budget only.
  All five values are zero when disabled or before observation starts.
  Never infer zero historical failures from a missing observation.
  Fingerprint is lowercase SHA-256 hex of the 32 public bytes. Timestamps
  here are RFC3339. A changed mandate may make a listed grant unusable.
- `clients/grant` accepts `{schema_version:1,operation_id,public_key,scopes,days}`.
  Use `ed25519:` plus canonical unpadded base64url of the 32 public bytes.
  Days is an integer from 1 to 90. Scopes is a nonempty array of unique
  values from `ledger.read`, `ledger.write`, `cash.read`, `cash.write`,
  `schedule.read`, `schedule.write`.
  Each is independent. Registration requires active Fiscal billing.
- `clients/revoke` accepts `{schema_version:1,operation_id,client_id}`.
  Both writes return `{operation_id,replayed}`. A retry must be identical.

## Machine API

Use HTTPS POST under `/v1/fiscal/organizations/{org_id}/`. The body is
JSON with the same payload and success schema as the private workspace
except `overview/read` omits billing. Use `ledger.read` for `report/read`,
`overview/read`, `stock/read` and [`stock/history`](stock-card.md),
`ledger.write` for `entries/post` and `drafts/create`,
`cash.read` for `cash/read`, `cash/history` and `cash/movements`,
`cash.write` for `cash/record`,
`schedule.read` for `cash/terms` and `cash/agenda`, and `schedule.write` for
`cash/schedule`. Every grant may call `operations/read`. A grant created with only the older four scopes keeps
its original scope names after upgrade. Existing `ledger.read` grants
can read the current balance and full history of a selected SKU.
Existing `cash.read` grants
can list payments by month across source accounts. Review both grants
before rollout. Register a new public key with explicit
permission to view account balances and forecast dates or change payment
terms if that access is needed. Verify it before revoking the old grant.
Use the
[terms and agenda contract](schedules.md) for installments. A reschedule
requires both observed revisions. No redirects, query, cookies, content encoding or browser
origin. Keep cursors bound to the exact client and scope.

Use `Content-Type: application/json` and a single `Authorization` header
with value `Fiscal-Ed25519 CLIENT_ID.UNIX_SECONDS.REQUEST_ID.SIGNATURE`.
Generate fresh canonical lowercase UUIDs for request IDs. The timestamp
is a positive decimal integer with no leading zeroes. Allow at most 60
seconds of skew either way against the database. Signature is unpadded
base64url of the ordinary Ed25519 signature on these bytes in order,
using one LF at each line break and no added newline after the JSON.

```text
abastevo-fiscal-v1
CLIENT_ID
UNIX_SECONDS
REQUEST_ID
POST
HTTPS_ORIGIN
EXACT_PATH
EXACT_JSON_BYTES
```

Origin includes the scheme and has no trailing slash. Use the configured
canonical service origin. Path starts with / and uses no escapes. Body is
at most 8192 bytes. Return HTTP 200 on success with decimal response
headers `X-Fiscal-Limit`, `X-Fiscal-Used`, `X-Fiscal-Term-End` and
[`X-Fiscal-Key-End`](#expiry-notice) (the last two in Unix seconds). Failure is `{"code":"..."}` with HTTP 400 MALFORMED,
401 UNAUTHORIZED, 403 FORBIDDEN, 404 NOT_FOUND, 409 CONFLICT,
OPERATION_ID_REUSED, PERIOD_LOCKED, STOCK_INSUFFICIENT, STOCK_CHANGED,
OPENING_UNAVAILABLE, DRAFT_RESERVED, BANK_REFERENCE_IN_USE,
ESTABLISHMENT_REQUIRED, ESTABLISHMENT_DEFAULT_REQUIRED, ESTABLISHMENT_CLOSED
or ESTABLISHMENT_PAIR_REFUSED,
422 VALIDATION_FAILED or STOCK_PRODUCT_MISMATCH,
429 RATE_LIMITED or QUOTA_EXCEEDED, or 503 UNAVAILABLE.
See the [reason of each code](corrections.md#named-refusals). Treat an
unknown code by its HTTP status.
`QUOTA_EXCEEDED` also carries the same four headers and `Retry-After`,
the seconds left in the paid term and at least 60 (B-BR-FIS-115). No other
failure discloses usage or the end of the key. During the [renewal grace](stripe-operations.md#renewal-grace)
calls continue on the ended term, and `X-Fiscal-Term-End` is in the past.
Use a fresh signature after a failed request. Never retry a write with
a different operation ID or a different body after uncertain delivery.
[Confirm the operation](#confirm-an-operation) instead.

The proof format is specific to Abastevo, using the [Go Ed25519
implementation](https://pkg.go.dev/crypto/ed25519). Keep transport and
credential protections in the [OWASP REST guidance](https://cheatsheetseries.owasp.org/cheatsheets/REST_Security_Cheat_Sheet.html).

In a rolling minute the database accepts up to 120 successful uncharged
replays per client and two per organization and operation ID. The original
charged write consumes neither budget. The organization lock serializes
both checks across replicas. Renewal leaves the rolling window intact.
An accepted replay in a later paid term initializes that term at zero
usage and records its receipt against the new term.

When either limit is reached, wait at least 60 seconds after
`429 RATE_LIMITED` (`Retry-After: 60`), then sign the original command
with a new request ID. The refusal retains a short-lived proof
reservation and increments the verified aggregate. It creates no receipt,
charge or business change. The
[transport budget](client-cli.md#operational-limits) also applies.

`429 RATE_LIMITED` with `Retry-After: 2` has another cause: too many
[journal reads at once](operations.md#bounded-journal-reads). Nothing ran
and nothing was charged. Read the header, not a fixed delay.

Once the service accepts the identity, current mandate, scope, paid term
and timestamp, it reserves the request ID before evaluating the operation.
The reservation covers the entire remaining signature window, including
business refusals. Only successful results or idempotent receipts persist
in request history. Short-lived reservations contain no body or signature.
Each authenticated attempt prunes up to 32 expired reservations in its
own organization. A pre-admission refusal or an aborted outer transaction
may not reserve anything. Always generate a new request ID for a retry.

### Expiry notice

A key ends at most 90 days after its grant and then every call answers `401`.
Two places say so in time.

- **B-BR-FIS-237 / BUC-FIS-237 — Panel.** Whenever the owner consults the
  clients, a notice lists each one whose key ends within the next 14 days,
  earliest first, with the first eight characters of the client ID and the end.
  It names no key, no fingerprint and no integration. The clock of the device
  decides the 14 days; the server alone decides whether a key still works.
- **B-BR-FIS-238 / BUC-FIS-238 — Signed answer.** Every success and
  `QUOTA_EXCEEDED` carry `X-Fiscal-Key-End`, the second when the key that signed
  that call ends. It describes no other client. A refused proof never learns it.
  An [operation question](#confirm-an-operation) is free, so it can read the end
  even with a full allowance.

Warn the operator when fewer than 14 days remain, then
[rotate the key](client-cli.md#1-create-a-local-key). The owner can revoke a key
earlier, and a change of owner ends every key at once, so the second is the
latest end and not a promise. No email or push notice exists. The
[command-line client](client-cli.md) writes the warning to stderr.

### Confirm an operation

**B-BR-FIS-193 / BUC-FIS-193.** After a lost reply, ask before posting again.
Sign a POST to `/v1/fiscal/organizations/{org_id}/operations/read` with only
the original identifier, for example
`{"operation_id":"7b0e2a54-0000-4000-8000-000000002396"}`. Any current grant of
the company may ask, so a new client can confirm what the previous one sent,
also after its revocation.

| `state` | Meaning | What to do |
| --- | --- | --- |
| `RECORDED` | The company committed it. The answer adds `action`, `recorded_at` and `same_client`. | Do not post it again. Only with `same_client` true does an identical command return its receipt. From another client it answers `OPERATION_ID_REUSED`. |
| `USED_ELSEWHERE` | Something outside the areas of this grant has the identifier: another scope, or an action of the panel. | Do not post. Ask with a grant for that area or check the panel. |
| `NOT_RECORDED` | Nothing was committed until `checked_at`. | Final only if `checked_at` is more than 61 seconds after the timestamp of the last signed attempt. Then post the same command. |

The question waits for a write of the company that is in progress, so it never
answers too early. It needs the same proof, current owner mandate and active
paid term as every other call. It costs nothing, counts as a free recovery in
`replays`, and works with a full allowance. Status reads and replays share the
limit of 120 free calls per client in a rolling minute. A grant learns about
its own area only: `ledger`, `cash` or `schedule`, by reading or by writing.
The receipt of the question does not keep the identifier.

### Purchase corrections

**B-BR-FIS-130 / BUC-FIS-130.** With `ledger.write`, `entries/post` accepts a
`CORRECTION` with `corrects_id`, `quantity_delta_milli`,
`value_delta_centavos` and `expected_revision`, all required. Also send the purchase
state your differences start from, as in the example. These two fields are optional, but
only together. Without them, a correction by someone else can go unnoticed. Read the
[rules](corrections.md#purchases) before retrying a conflict.

```json
{"schema_version":1,"operation_id":"7b0e2a54-0000-4000-8000-000000002397","kind":"CORRECTION","corrects_id":"7b0e2a54-0000-4000-8000-000000002390","quantity_delta_milli":0,"value_delta_centavos":-9000,"expected_revision":2,"expected_acquired_quantity_milli":100000,"expected_acquired_value_centavos":10000}
```

### Quantity returns

With `ledger.write`, use `entries/post` with the sale or purchase in
`corrects_id`, the observed stock revision in `expected_revision` and a
positive `quantity_milli`. Use `CUSTOMER_RETURN` for a sale and
`SUPPLIER_RETURN` for a purchase. Recheck the [remaining quantity](corrections.md#returns-by-quantity)
and refresh the stock before retrying a conflict.

### Draft replacement

**B-BR-FIS-133 / BUC-FIS-133.** `drafts/create` accepts an optional
`replaces_id` with the current draft of the same merchandise sale. The
[rules](corrections.md#draft-model) are the same as in the workspace.

### Divided bank transactions

**B-BR-FIS-138 / BUC-FIS-138.** With `cash.write`, `cash/record` accepts an
optional `transaction_centavos` on `SETTLE` and `REFUND`. Send one command per
account with the same reference, method and total. See the
[rules](corrections.md#bank-transactions).

### Openings

**B-BR-FIS-141 / BUC-FIS-141.** With `ledger.write`, `entries/post` accepts
`OPENING`, `OPENING_RECEIVABLE` and `OPENING_PAYABLE`. See the
[rules](corrections.md#openings). `OPENING_CASH` returns `NOT_FOUND` to a client.
`cash/read` includes `balance` when the company has an opening cash.

### Day of the fact

**B-BR-FIS-145 / BUC-FIS-145.** `entries/post` and `cash/record` accept an optional
`occurred_on`. See the [rules](corrections.md#day-of-the-fact). A refused day returns
`VALIDATION_FAILED`. Reads include it only on a record that declared one. A `COUNT`
accepts no day before the latest movement of the item. A purchase, sale, withdrawal
or return accepts no day before an active count or opening. A quantity correction,
or a reversal, of a record made before a count returns `STOCK_CHANGED`.

### Monthly operating expenses

**B-BR-FIS-045 / BUC-FIS-EXPENSES.** Send an optional management
category on `entries/post` with `ledger.write`. Only a direct `EXPENSE`
accepts it. For example, this synthetic posting records BRL 4.50.

```json
{"schema_version":1,"operation_id":"7b0e2a54-0000-4000-8000-000000002396","kind":"EXPENSE","amount_centavos":450,"expense_category":"RENT"}
```

Use one of the eight [expense categories](ledger.md#monthly-operating-expenses)
or omit the field. Never send an empty string, null or a reporting
bucket. Preserve the label or its omission on an identical retry.
To correct the category, reverse the original posting and record a
new expense. With `ledger.read`, `overview/read` shows the supplied
label on the original expense only, even after a reversal.

For a breakdown, sign one `report/read` request with `ledger.read`.
The usual single charge for a successful read covers both the report
and the breakdown.

```json
{"month":"2027-01","include_expenses":true}
```

Omission or false preserves the original report. Null is invalid.
With true, expect `expense_breakdown` to contain zero to ten rows in
ascending ASCII order by category. Include `STOCK_CONSUMPTION` for
withdrawals, even at zero cost, and `UNCLASSIFIED` for unlabeled direct
expenses. A reversal uses its source category in the month of reversal.
Read the three centavo strings as exact integers. Check that each
`charges_centavos` minus `reversed_centavos` equals `net_centavos`,
then sum the signed net amounts and compare with `expense_centavos`.
An empty array reconciles to zero. The operating result already
includes these expenses.

### Current stock by SKU

**B-BR-FIS-044 / BUC-FIS-STOCK-LOOKUP.** Sign a POST to
`/v1/fiscal/organizations/{org_id}/stock/read` with only the exact SKU
in the body, for example `{"sku":"FILTER"}`. Use the same `ledger.read`
grant and active paid test term as for stock history. A successful
lookup consumes one unit. Omit revision and cursor.

The response is one inventory item, including when the balance is zero.

```json
{"sku":"FILTER","unit":"UN","quantity_milli":0,"value_centavos":0,"revision":2}
```

A missing, null or empty SKU gives 400. A nonempty string outside the
[SKU format](stock-card.md) gives 422. An absent or foreign-only SKU
gives 404. These failures consume no unit. Never infer revision zero
from a failed lookup. Use the returned SKU and positive revision to
read `stock/history` at that position. A subsequent stock movement
requires a fresh measurement before retrying a stale physical count.

### Cash movements by payment month

**B-BR-FIS-043 / BUC-FIS-MOVEMENTS.** To reconcile cash flow across
accounts, sign a POST to `/v1/fiscal/organizations/{org_id}/cash/movements`.
The normal `cash.read` grant, active test subscription and charge of
one unit per successful page apply. For all movements send only the
company-local reporting month, for example `{"month":"2027-02"}`.
To find pending outgoing PIX movements, send the following body.

```json
{"month":"2027-02","status":"PENDING","method":"PIX","direction":"OUT"}
```

Omit unused filters. Empty strings and nulls are invalid filters. The
[payment-month contract](cash.md#movements-by-payment-month) defines
which movements count as pending. Use `reporting_day` to group cash and
`origin_day` to locate the associated posting. A reversal adds an opposite
flow on its own day. A match changes the pending count without adding a
movement. Never add the repeated page totals together.

Repeat the same month and filters with `cursor` set to `next_cursor`
and a fresh signed proof until `more` is false. Each page returns up to
50 rows at the same cutoff, newest first. Keep the same client and
organization throughout. Browser and integration cursors are separate.
Restart without a cursor to refresh the snapshot or change the filters.

## Acceptance and recovery

For a two-company TLS exercise with real PostGIS accounting, see the
[concurrent signed workload](signed-load.md). It uses test billing only.

Use the [workspace checks](workspace.md#reproduce-the-beta-checks) with
a disposable database only. The [HTTP test](../../../backend/internal/modules/organization/adapters/fiscal_machine_integration_test.go)
uses an independent signer. Together with the
[stock card](../../../backend/internal/modules/organization/adapters/fiscal_stock_integration_test.go),
[SKU lookup](../../../backend/internal/modules/organization/adapters/fiscal_stock_lookup_integration_test.go),
[operation status](../../../backend/internal/modules/organization/adapters/fiscal_status_integration_test.go)
and [cash movement](../../../backend/internal/modules/organization/adapters/fiscal_machine_movements_integration_test.go)
tests it covers fourteen operations. Check the failure cases below.

| Risk | Required outcome |
|---|---|
| Altered bytes, stamp, key, organization or browser credentials | No result or usage header, no charge. |
| Narrow scope, expired grant, revocation or owner replacement | Fail closed. Reappointing the same member cannot restore the earlier assignment. |
| Reused signed attempt | Only the first accepted proof may reach the business operation, including a refused command. |
| Two purchases compete for one unit | Exactly one stock entry, audit receipt and charged request commit. |
| Known depleted SKU and a code held only by another company | Return a zero balance with a positive revision for the known SKU and 404 for the other. Charge only the successful lookup. |
| Response lost at the quota boundary | Recover the receipt twice with fresh proofs. The next replay in the same minute is rate limited. Another operation retains its own recovery window. |
| Read submitted at full quota | Stop before invoking the operation, preserve the attempt and reject the same proof on retry. |
| 51 matching cash movements | Return 50 rows and then one row, with identical totals and two charges. Refuse a changed filter or foreign cursor without charging. |
| Paid term ends | Stop until a full matched renewal. A replay in the new term creates its meter at zero. |
| Refund puts the subscription in review | Stop external access. Preserve ledger history and let an owner revoke credentials. |

The [browser test](../../../business-web/tests/fiscal_billing.py) exercises
owner consent, registration, revocation and four further grants over local
HTTPS. Legacy cash grants cannot read or modify a plan. A schedule writer
can assign the leap day of 2028 but cannot read balances. A separate reader
confirms the date and total and cannot write. Verify six metered calls for
the whole term. Two free recoveries and a third, rate-limited retry add
zero paid units. Refund review clears activity from the panel and suspends
access. Both tests use synthetic signed webhook events. They do not qualify
Stripe-hosted flows, signing certificates or government services.

### Upgrade and recovery of activity counters

Apply [migration 611](../../../backend/db/migrations/000611_fiscal_activity.sql)
and the generated runtime grants with the machine routes drained. Deploy
the API before the panel. Existing clients that send `{}` remain compatible.
A previous API cannot serve the new opt-in payload. If rolling back, stop
machine traffic first and keep the expanded table and its grants. Any
interval served by an older writer makes the free counters incomplete.
Preserve that interval in the incident record and compare only known
cohorts. Never synthesize historical refusals from expired attempts.

The [meter statement](../../../backend/db/queries/fiscal/clients.sql) stores
one aggregate row per company and term under the existing forced row
security. The first refused attempt can create a zero-use row. The
observation start takes the earliest committed admission time, even for
concurrent reads finishing out of order. Successful commands and charges
remain atomic. A refusal and its temporary proof commit together after
rolling back any tentative business work. An infrastructure error during
metering or receipt insertion aborts the outer transaction. Generate a
fresh proof for any retry, retaining the original command and client.

For a term served entirely under the new version, compare the free
recovery count with uncharged receipts for that same term in a scoped
read-only transaction. Skip this equality check for a partial term and
reconcile it against the actual cutover instead. Refused requests have
no permanent receipt. Verify those counters against the backup manifest.
Record no raw identities or payloads in operational metrics. See how to
count the [database work](signed-load.md#database-work-per-signed-request)
and the [offline margin check](economics.md#offline-check-for-one-organization-and-term).

### Read-only reconciliation

Run inside one authorized organization transaction after restoring the
database. Use the normal runtime role with the matching organization scope.
Check that the expected terms exist and match the verified provider
history first. This query must return zero rows. A missing term and its
missing receipts cannot be detected by an internal count alone.

```sql
SELECT u.term_start, u.plan, u.used, count(r.request_id) AS charged
FROM org_fiscal_usage AS u
LEFT JOIN org_fiscal_requests AS r
  ON (u.org_id, u.term_start) = (r.org_id, r.term_start) AND r.charged
GROUP BY u.org_id, u.term_start, u.plan, u.used
HAVING u.used <> count(r.request_id);
```

A mismatch blocks reopening. Compare the source backup and audit manifests
with the restored copies, verify grants and revocations, and investigate
the receipt chain. Do not reset counters, recreate payments, restore an old
mandate or send any invoice as a recovery shortcut. A stale backup can
resurrect revoked clients. Keep machine traffic off until the authorization
timeline from the backup cutoff to the incident has been reconciled.
Rotate uncertain credentials and verify each replacement explicitly.

### Cross-instance activity restore

Use two disposable loopback PostgreSQL and PostGIS instances of the release
version with separate system identifiers. The target must be empty except
for extensions. Start from the state that the [two-company TLS
workload](signed-load.md) leaves. That test does not start containers or
restore any database.

1. Retain the synthetic credentials in memory. In A, additionally submit
   an invalid month with a current signed proof. Expect a validation error.
   Retain the exact request in memory to test proof rejection on the copy.
2. Archive the disposable database in custom format using the data
   exclusions of the [backup script](../../../infra/scripts/backup.sh).
   Exclude owners and grants. Restore atomically with
   `pg_restore --no-owner --no-acl --exit-on-error --single-transaction`.
   Create a fresh unprivileged login and apply the release runtime grants.
3. Compare normalized usage, receipt, attempt and client rows in separate
   organization transactions. Verify row security on the four tables and
   no visible meters, reservations or receipts without scope. Finish within
   the proof window. The original servers must remain quiescent.
4. Repeat the rejected request byte for byte on the restored router.
   Expect HTTP 409. A new signed overview read must raise A from 24 to 25
   only on the copy. Check B on the copy and A on the source remain at 24.

The duplicate must fail and the new read must advance only the restored
A meter. A trial on one host does not cover remote storage, host failure,
point-in-time recovery or a live subscription. Never reactivate restored
credentials solely on this result.

### Same-server restore exercise

Create two databases from template0 on one isolated server, with a
temporary non-owner runtime role without superuser privileges or RLS
bypass. Apply all migrations and the release grants to the source. Seed
two synthetic organizations with purchases, sales, drafts, collections,
statement matches, test billing facts, revoked clients and two paid terms
each. Include two uncharged retries. Dump with the data exclusions of the
[backup script](../../../infra/scripts/backup.sh) in custom format. Restore
into the empty destination with `pg_restore --no-owner --exit-on-error` and
apply the same grants. Check the migration ledger again, then test each
organization separately as well as foreign and missing scopes using the
unprivileged role. Source and destination must agree on

- the row counts and normalized digests of every Fiscal and audit table
  outside the exclusions,
- the charged receipts of each term and its counter, without the retries,
- the audit receipts, foreign keys, indexes, forced row security and the
  refusal of a foreign or missing scope,
- revenue, collections, cost, operating result and inventory. A statement
  match never duplicates a collection.

This exercise does not restore global roles, credentials, object storage,
encrypted remote backups or production volumes. The maintained
[restore drill](operations.md#restore-drill) adds a second server and an
encrypted copy. Test a separate recovery host, point-in-time restore,
post-cutoff revocations and measured recovery objectives before release.
Preserve the journal and original provider facts.
