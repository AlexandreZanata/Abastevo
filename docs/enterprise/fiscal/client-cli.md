# Fiscal API command-line client

Use [fiscal-client](../../../backend/cmd/fiscal-client/) to sign one
[beta integration request](clients.md#machine-api) at a time. The client
requires a registered grant, an active organization, the original owner's
current mandate and an eligible paid test term. It cannot grant permissions,
take payment or issue a legal tax document. Use synthetic records in an
approved test organization.

## 1. Create a local key

On a Unix system with the repository's Go toolchain, start at the repository
root. Keep the private directory on encrypted storage outside Git. This
example uses a new directory for every integration and key rotation.

```sh
cd backend
umask 077
client_dir=$(mktemp -d "$HOME/.abastevo-fiscal.XXXXXXXX") || exit 1
go build -o "$client_dir/fiscal-client" ./cmd/fiscal-client || exit 1
cli="$client_dir/fiscal-client"
key="$client_dir/private.der"
"$cli" keygen "$key" > "$client_dir/public.txt" || exit 1
```

Keep the directory path for later use. The new file is unencrypted
PKCS#8 DER with mode `0600`. Creation is exclusive. The client refuses
an existing destination and reads only regular private files with that
mode, rejecting symlinks. Protect the parent directory against replacement
or access by other users. Store no key bytes in arguments, environment
variables, logs, prompts or source files.

Only the public line `ed25519:` followed by unpadded base64url belongs in
the [owner's grant](clients.md#private-owner-interface). Omit the line
ending. Have the owner grant only the scopes needed for this integration
for 1–90 days. Choose one to six distinct scopes. Each scope is independent.
The grant operation UUID becomes the client ID. Keep a
separate key for every integration. Rotate by granting a new public key,
verifying a permitted operation and revoking the old grant. Revoke exposed
keys immediately.

## 2. Send a request

Set `FISCAL_ORIGIN` to the exact trusted service origin supplied by the
deployment operator. Use HTTPS, a lowercase DNS name or canonical IP
address, and the configured port if present. Omit the trailing slash.
The client rejects paths, escapes, credentials, fragments and queries.
Origin validation checks syntax and the TLS certificate. An operator must
still select the intended service before sending private data. Never
derive the destination from a request body or an untrusted integration.

Set `ORG_ID` and `CLIENT_ID` to canonical lowercase UUIDs. The executable
receives these identifiers as arguments, visible to local process monitors.
Run under a dedicated account. Keep shell tracing off and direct stdout to
a private consumer or a new private file. For a grant with `ledger.read`,
run the following in the same shell.

```sh
printf '%s' '{"month":"2027-01"}' > "$client_dir/request.json"
"$cli" call "$key" "$FISCAL_ORIGIN" "$ORG_ID" "$CLIENT_ID" report/read \
  < "$client_dir/request.json" > "$client_dir/report.json"
```

The operation is the final argument. Send one UTF-8 JSON object on stdin
with at most 8192 bytes including whitespace. Use the request shapes from
the [workspace](workspace.md), [cash ledger](cash.md) and
[installment contract](schedules.md#wire-contract). The server validates
the business fields.

| Operation | Required scope | Input |
|---|---|---|
| `overview/read` | `ledger.read` | `{}` or a cursor from this client. The result omits billing. |
| [`stock/read`](stock-card.md#exact-inventory-lookup) | `ledger.read` | `{"sku":"FILTER"}` for the current quantity, value, unit and revision even at zero. |
| [`stock/history`](stock-card.md) | `ledger.read` | `{"sku":"FILTER","revision":2}` from the overview or exact lookup. Add the previous `next_cursor` as `cursor` for older pages. |
| [`operations/read`](clients.md#confirm-an-operation) | any | `{"operation_id":"ORIGINAL_ID"}` to learn whether a write was recorded. Free. |
| `report/read` | `ledger.read` | `{"month":"2027-01"}` |
| `entries/post` | `ledger.write` | One stock, sale, expense or correction command with its own operation ID. |
| `drafts/create` | `ledger.write` | One draft command for an existing sale or service. No fiscal validity. |
| [`cash/movements`](cash.md#movements-by-payment-month) | `cash.read` | `{"month":"2027-01","status":"PENDING","method":"PIX","direction":"IN"}`. Keep the filters unchanged on later pages. |
| `cash/read` | `cash.read` | Month and optional cursor from this client. |
| `cash/history` | `cash.read` | Entry ID and optional cursor from this client. |
| `cash/record` | `cash.write` | One settlement, refund, match or reversal with the observed revision. |
| `cash/terms` | `schedule.read` | Entry ID for the current cash item, plan revision and installments. |
| `cash/agenda` | `schedule.read` | Due month, `OVERDUE` or `UNDATED` in `period`, plus an optional cursor. |
| `cash/schedule` | `schedule.write` | One plan replacement or clear with both observed revisions. |

The client signs the exact bytes, including any final newline. It creates
a fresh UUIDv4 and Unix timestamp per attempt. Keep the host clock within
60 seconds of the service. It uses system certificate trust, TLS 1.2 or
later, a 20-second timeout, no ambient proxy, cookies, redirect following,
compression or automatic business retries.

### Schedule an outstanding payment

Existing `cash.read` and `cash.write` grants keep their original access.
For a read-only agenda, ask the owner for `schedule.read` alone. The
following workflow reads and replaces a plan, so request both `schedule.read`
and `schedule.write` in a new grant. An integration with only `schedule.write`
cannot read the current revisions. Recording a payment requires a separate
`cash.write` scope.

Read `cash/terms` with the entry ID before editing a plan. For example,
suppose a synthetic service sale of 100 centavos has cash revision 1 and
no plan. After confirming the returned values, prepare a command like
the following in a private file. Replace the example identifiers with
the actual test entry and a fresh operation UUID.

```json
{
  "schema_version": 1,
  "operation_id": "10000000-0000-4000-8000-000000000004",
  "entry_id": "10000000-0000-4000-8000-000000000001",
  "revision": 1,
  "schedule_revision": 0,
  "installments": [
    {"due_date": "2027-01-31", "amount_centavos": 50},
    {"due_date": "2027-02-28", "amount_centavos": 50}
  ]
}
```

Send the file with `call` and the operation `cash/schedule`. Use 1–60
increasing due dates. Cover the entire amount due even if some money
has already been received. The earliest installment absorbs net payments
first. To remove an existing plan, use its latest revision and an empty
`installments` array. Reopen `cash/terms` and start a fresh `cash/agenda`
page, for example with `{"period":"2027-01"}`. A schedule records expected
dates only. Actual cash events use `cash/record`.

## 3. Interpret the result

- Exit zero means the client received HTTP 200, validated a JSON object
  up to 4 MiB and checked the decimal usage headers for consistency. Only
  the response body is written to stdout. When the key ends within 14 days, a
  [notice](clients.md#expiry-notice) with its end goes to stderr and the exit
  stays zero. The owner can see the shared
  paid-term allowance via `clients/list`.
- On failure the client exits nonzero and writes a bounded local message
  or a [documented HTTP status and code](clients.md#machine-api) to
  stderr. Treat any partial output as unusable. Quota is shared across
  clients. `QUOTA_EXCEEDED` requires a new eligible term or account review. Its
  `Retry-After` counts to the end of the paid term.
- A timeout, malformed response or output error can follow a committed
  write. Check the current record. If retrying, run `call` again with the
  **same file bytes and operation ID**. The new request proof prevents
  transport replay. The original operation ID identifies the business
  retry. On `OPERATION_ID_REUSED`, reconcile the original command before
  doing anything else.

## Operational limits

When the Fiscal test service is enabled, each API process admits
**10 Fiscal attempts per second with a burst of 100** per IPv4 address
or IPv6 /64. One token returns every 100 ms. All fourteen POST operations
share this budget across clients and organizations on that network.
The separate Data API, browser sessions and Stripe webhook do not spend
it. Disabling the anonymous read budget does not disable the private
Fiscal budget. Verify trusted proxy ranges before a pilot.

The process uses the direct peer unless it belongs to
`ANPFUEL_TRUSTED_PROXIES`, in which case the trusted proxy's observed
address is used. A failure to resolve an address stops the request with
503. The bounded in-memory allowance is approximate and resets on restart.
Even unsigned, invalid and repeated attempts spend network capacity before
a database lookup. A refusal returns 429 `RATE_LIMITED` with
`Retry-After` in seconds. This CLI prints only the error code and status.
When using the CLI, back off for at least a minute before retrying that
code, which also covers the [separate replay limit](clients.md#machine-api).
Network refusals consume no paid units.

A rolling minute admits up to two free recoveries of the same operation
within the organization across all clients, and at most 120 per client.
Preserve the command ID and body while signing each retry with a fresh
request ID. Changing clients cannot reset the command limit. At full
quota an admitted read can return `QUOTA_EXCEEDED` before the server
validates business fields. Stop that read until a new paid term. For
an uncertain write, retain the original command for recovery even when
the allowance is exhausted. A new operation ID could duplicate the posting.
Use the original grant to recover an uncertain receipt before a planned
rotation. A replacement grant produces `OPERATION_ID_REUSED` even under
the same owner. An exhausted term rejects a new well-formed write after
the operation identity check, before ledger access. The owner can check
[uncharged activity](clients.md#private-owner-interface) separately.

Private transport logs use server-generated correlation and the route
template. Do not use `X-Request-ID` as the signed request ID or business
operation ID. The CLI generates the former and reads the latter from the
unchanged command body.

## Local verification

From `backend/` run `go test -race -count=1 ./cmd/fiscal-client`. Tests
generate ephemeral keys and use loopback HTTPS. They verify all ten
signatures with both the standard library and the server's protocol
implementation. No Stripe account, real key or remote API is required.
