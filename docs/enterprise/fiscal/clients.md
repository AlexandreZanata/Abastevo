# Fiscal integration clients

**B-BR-FIS-017 / BUC-FIS-GRANT.** Only a direct organization OWNER with
fresh company proof and `subs.plan.manage` may register a Fiscal client.
Use only the public part of an independently generated Ed25519 key pair.
Do not collect or deliver a private key via Abastevo. The client ID is
the UUID of the grant operation. Grant each permission explicitly. A grant
expires within 90 days and there may be at most 20 live grants per company.
To rotate, register a different key, test it, then revoke the old grant.
Revocation is permanent. List and revoke remain available to the current
owner after billing access ends. Use the existing transactional audit and
never expose key bytes on read. Do not reuse keys between integrations.
A change of ownership invalidates the old owner's mandate.

**B-BR-FIS-018 / BUC-FIS-CALL.** Integration traffic requires a separate
signed proof, current direct owner mandate, active organization and verified
Fiscal test subscription for every call. Recheck under the same locks as
the corresponding ledger operation. No company cookie, Data API key,
station proof or web entitlement can invoke a machine route. Only the
eleven listed operating routes are available. No Stripe administration,
legal emission, plan, credential or organization management via machine
proof. Bind requests to the exact body, path, account scope and a short
validity window. Reject duplicate signed requests. Preserve the original
operation ID on business retries with a new signed request ID.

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
`overview/read` and [`stock/history`](stock-card.md), `ledger.write` for `entries/post` and `drafts/create`,
`cash.read` for `cash/read` and `cash/history`, `cash.write` for `cash/record`,
`schedule.read` for `cash/terms` and `cash/agenda`, and `schedule.write` for
`cash/schedule`. A grant created with only the older four scopes keeps
its original scope names after upgrade. Existing `ledger.read` grants
can now read the full history of a selected SKU. Review these grants before rollout. Register a new public key with explicit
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
headers `X-Fiscal-Limit`, `X-Fiscal-Used` and `X-Fiscal-Term-End`
(Unix seconds). Failure is `{"code":"..."}` with HTTP 400 MALFORMED,
401 UNAUTHORIZED, 403 FORBIDDEN, 404 NOT_FOUND, 409 CONFLICT,
OPERATION_ID_REUSED or PERIOD_LOCKED, 422 VALIDATION_FAILED,
429 RATE_LIMITED or QUOTA_EXCEEDED, or 503 UNAVAILABLE.
Use a fresh signature after a failed request. Never retry a write with
a different operation ID or a different body after uncertain delivery.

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
with a new request ID. The refusal retains only the short-lived proof
reservation. It creates no receipt, charge or business change. The
[transport budget](client-cli.md#operational-limits) also applies.

Once the service accepts the identity, current mandate, scope, paid term
and timestamp, it reserves the request ID before evaluating the operation.
The reservation covers the entire remaining signature window, including
business refusals. Only successful results or idempotent receipts persist
in request history. Short-lived reservations contain no body or signature.
Each authenticated attempt prunes up to 32 expired reservations in its
own organization. A pre-admission refusal or an aborted outer transaction
may not reserve anything. Always generate a new request ID for a retry.

## Acceptance and recovery

For a two-company TLS exercise with real PostGIS accounting, see the
[concurrent signed workload](signed-load.md). It uses test billing only.

Use the [workspace checks](workspace.md#reproduce-the-beta-checks) with
a disposable database only. The [HTTP test](../../../backend/internal/modules/organization/adapters/fiscal_machine_integration_test.go)
uses an independent signer. Together with the
[stock card test](../../../backend/internal/modules/organization/adapters/fiscal_stock_integration_test.go)
it covers eleven operations. Check the failure cases below.

| Risk | Required outcome |
|---|---|
| Altered bytes, stamp, key, organization or browser credentials | No result or usage header, no charge. |
| Narrow scope, expired grant, revocation or owner replacement | Fail closed. Reappointing the same member cannot restore the earlier assignment. |
| Reused signed attempt | Only the first accepted proof may reach the business operation, including a refused command. |
| Two purchases compete for one unit | Exactly one stock entry, audit receipt and charged request commit. |
| Response lost at the quota boundary | Recover the receipt twice with fresh proofs. The next replay in the same minute is rate limited. Another operation retains its own recovery window. |
| Read submitted at full quota | Stop before invoking the operation, preserve the attempt and reject the same proof on retry. |
| Paid term ends | Stop until a full matched renewal. A replay in the new term creates its meter at zero. |
| Refund puts the subscription in review | Stop external access. Preserve ledger history and let an owner revoke credentials. |

The [browser test](../../../business-web/tests/fiscal_billing.py) exercises
owner consent, registration, revocation and four further grants over local
HTTPS. Legacy cash grants cannot read or modify a plan. A schedule writer
can assign the leap day of 2028 but cannot read balances. A separate reader
confirms the date and total and cannot write. Verify six metered calls for
the whole term, with no increases on refusals. Refund review suspends
access. Both tests use synthetic signed webhook events. They do not qualify
Stripe-hosted flows, signing certificates or government services.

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

### Disposable restore exercise on 2026-12-28 in MT

On PostgreSQL 18.6 with PostGIS 3.6.4, two databases created from template0
on one isolated server shared a temporary non-owner runtime role without
superuser privileges or RLS bypass. Apply the project migrator through 527
and the release grants. In the source, seed two synthetic organizations with
purchases, sales, drafts, collections, statement matches, test billing facts,
revoked clients and two paid terms each. Include two uncharged retries.
Use the five table-data exclusions in the [backup script](../../../infra/scripts/backup.sh),
a custom-format dump at compression level 1 and
`pg_restore --no-owner --exit-on-error` in the empty destination. Check
the migration ledger again, then test each organization separately as well
as foreign and missing scopes using the unprivileged role.

- The in-memory dump was 3,567,644 bytes. Dump and restore took 2.72 and
  3.46 seconds. Row counts and normalized digests matched across 17 tables.
- Six charged receipts reconciled across four term counters. Both retries
  were excluded. Sixteen audit receipts, 25 foreign keys and 42 indexes
  were checked. Nine tables enforced RLS. The same visibility and
  refusal probes passed against source and destination.
- Combined revenue and collections were each BRL 16.60. Cost was BRL 10,
  leaving BRL 6.60 in operating result and two units worth BRL 10.
  Statement matching did not duplicate a collection.

This exercise did not restore global roles, credentials, object storage,
encrypted remote backups or production volumes. Test a separate recovery
host, point-in-time restore, post-cutoff revocations and measured recovery
objectives before release. Preserve the journal and original provider facts.
