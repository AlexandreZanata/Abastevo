# Chat Connect wire contract

[Product rules and local setup](../docs/product/chat-connect.md) apply to a
dedicated HTTPS origin. The [local client](../chat-web/tests/browser.py) and
[SDK suite](../chat-web/tests/sdk/clients.mjs) exercise the contract end to end with an intercepted callback. They send
no model prompts or provider credentials. Cross-origin browser requests
are refused. Keep OAuth and MCP traffic on the client backend or native
client, with top-level browser navigation for authorization.

## Discovery and authorization

This profile follows [MCP authorization](https://modelcontextprotocol.io/specification/2025-11-25/basic/authorization)
and [OAuth security guidance](https://www.rfc-editor.org/rfc/rfc9700.html).
Use a pre-registered public or confidential OAuth client. No implicit flow,
dynamic registration, refresh token, cookies or third-party access tokens.

1. Read `GET /.well-known/oauth-protected-resource/mcp` (also at the
   root resource metadata path). Check the exact resource against the
   configured origin plus `/mcp`. Fetch `GET /.well-known/oauth-authorization-server`
   there and validate the issuer and endpoints. Missing or invalid MCP access
   returns HTTP 401 with a Bearer challenge and resource metadata URL.
   The generic challenge leaves scope selection to discovery. Metadata lists
   both scopes so SDKs can offer the optional permission. Read-only consent
   is the default even if both were requested. Check the actual token scope.
2. Generate a fresh unguessable state and PKCE verifier for this attempt.
   Navigate to `GET /authorize` with the following unique, URL-encoded
   fields. All are required except the language hint. The callback must
   match a configured URI byte for byte, including the path. HTTPS is required except for a fixed HTTP port
   on localhost or 127.0.0.1 in a local test. No query or fragment.
   Register at most 32 clients per instance. IDs and callbacks must be
   unique. Use canonical hostnames and literal paths without wildcards,
   dot segments or percent escapes. Use a callback host and port distinct
   from the issuer. Display names must also differ after folding case and spaces.

| Parameter | Value |
|---|---|
| `response_type` | `code` |
| `client_id`, `redirect_uri` | Registered client ID and corresponding return address |
| `state` | 1–512 visible ASCII characters, no spaces |
| `resource` | Absolute MCP URL |
| `scope` | `prices.read` or `prices.read budget.prepare` |
| `code_challenge_method`, `code_challenge` | `S256` and the unpadded base64url SHA-256 of the verifier |
| `ui_locales` (optional) | One display preference of up to 256 bytes. Separate language tags with one ASCII space. Each tag starts with 2–8 ASCII letters, optionally followed by hyphen-separated subtags of 1–8 ASCII letters or digits. Discarded before consent. |

3. Invalid input fails locally with HTTP 400. On the registered callback,
   compare both `state` and `iss` before handling `code` or `error=access_denied`.
   Discard state after use. Do not log callback URLs or retain them in
   history. Consent may narrow the requested scopes.
4. Within 60 seconds, POST a form (`application/x-www-form-urlencoded`) to
   `/token` with `grant_type=authorization_code`, `redirect_uri`,
   `resource`, `code`, `code_verifier`. Use 43–128 unreserved ASCII characters
   for the verifier. A successful JSON response includes `access_token`,
   `token_type=Bearer`, `expires_in` in seconds and the actual `scope`.
   Invalid forms or grants return HTTP 400. Reusing a redeemed code with
   the bound parameters invalidates the grant.
   The server advertises the methods used by its configured clients.
   Authenticate the same client at `/token` and `/revoke` according to its
   registered [OAuth client method](https://www.rfc-editor.org/rfc/rfc6749.html#section-2.3.1).

   - `none` (default) sends `client_id` in the form and no secret.
   - `client_secret_basic` sends the ID and secret via HTTP Basic only.
     Omit both fields from the form.
   - `client_secret_post` sends both `client_id` and `client_secret` as
     form fields without an Authorization header.

   Mixed or duplicate credentials and method changes are refused. Client
   authentication failures return `invalid_client` with HTTP 400 or, for
   an Authorization header, HTTP 401 and a Basic challenge. A client
   secret never substitutes for consent, matching resource or PKCE.
5. Send the opaque token only in the Authorization Bearer header to this
   resource. A bearer can be reused until expiry or revocation. It is not
   sender-constrained. Keep it out of prompts, URLs and browser storage.
   Authenticate the client as above and POST a form with `token` and optionally
   `token_type_hint=access_token` to `/revoke`. HTTP 200 does not disclose
   token existence. The user can also revoke in the portal.

## Tool calls

Use [Streamable HTTP](https://modelcontextprotocol.io/specification/2025-11-25/basic/transports)
with a single JSON-RPC 2.0 message per `POST /mcp`, `Content-Type: application/json`
and `Accept: application/json, text/event-stream`. This is the stateless
JSON response subset. No GET stream, batches, server requests or session
IDs. Both versions support `ping`, `tools/list` and `tools/call`.
Notifications return 202. Use distinct integer or string IDs.

- **2025-11-25.** Use `initialize` then send the negotiated
  `MCP-Protocol-Version` on subsequent requests.
- **[2026-07-28](https://modelcontextprotocol.io/specification/2026-07-28/basic/transports/streamable-http).**
  Use `server/discover` or call directly. Every request carries
  `MCP-Protocol-Version`, `Mcp-Method` and, for a tool call, `Mcp-Name`.
  Match these to the protocol version in `params._meta`, method and tool
  name. Include `io.modelcontextprotocol/protocolVersion` and
  `io.modelcontextprotocol/clientCapabilities` in that metadata.
  A header mismatch returns HTTP 400 with -32020. An unsupported version
  returns -32022 with supported and requested versions. Results carry
  `resultType=complete`. Tool lists use `cacheScope=private` and `ttlMs=0`
  because grants can differ or be revoked.

Both `initialize.result.serverInfo` and the discovery result's
`_meta["io.modelcontextprotocol/serverInfo"]` include the name `abastevo`,
title `Abastevo`, server version and `websiteUrl` of
`https://abastevo.com.br/`. The `icons` array advertises the public
`assets/brand/icon-512.png` and `assets/brand/icon-192.png` URLs under
that canonical website with MIME type `image/png` and sizes `["512x512"]`
and `["192x192"]`, respectively. These are presentation metadata. OAuth
discovery, the resource and the client callback continue to use their own
configured origins.

After legacy initialization and listing tools, send each example separately.

```json
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"anp_weekly_price","arguments":{"state":"SP","fuel":"GASOLINE_REGULAR"}}}
```

```json
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"prepare_fuel_budget","arguments":{"state":"SP","fuel":"GASOLINE_REGULAR","litres":80}}}
```

Use an uppercase Brazilian UF and one of `GASOLINE_REGULAR`, `ETHANOL`,
`DIESEL_S10` or `DIESEL_S500`. The second tool also requires
`budget.prepare` and an integer volume from 1 through 1000. Extra arguments
including owner IDs, organizations, destinations and approval flags are
refused. Results include text JSON and equivalent `structuredContent`.
Example of the latter using a synthetic sample, with the budget-only fields
from `status` onwards omitted for a price read.

```json
{
  "source": "ANP_WEEKLY", "sampled": true, "unit": "L", "mean_brl_per_litre": "6.290",
  "quote": {
    "state": "SP", "fuel": "GASOLINE_REGULAR",
    "survey_week_start": "2026-12-13", "survey_week_end": "2026-12-19",
    "observations": 1, "mean_milli_brl_numerator": 6290, "mean_milli_brl_denominator": 1
  },
  "status": "pending_confirmation", "receipt": "abcdefghijklmnopqrstuvwxyz", "litres": 80,
  "monthly_brl_cents": 50320, "review_url": "https://chat.invalid/conectar/#budgets"
}
```

The display price is rounded to three decimal places. Divide the numerator
by the denominator and 1000 for the exact mean in BRL per litre. Only the
exact ratio enters the budget. A successful preparation queues one immutable
snapshot. Use the returned receipt from that same grant to check the decision.

```json
{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"fuel_budget_status","arguments":{"receipt":"abcdefghijklmnopqrstuvwxyz"}}}
```

This read requires both scopes. Its structured result contains only `status`,
one of `pending_confirmation`, `confirmed` or `rejected`. Only a digest of
the receipt is retained. Unknown and other grants' receipts are indistinguishable.
The signed owner workflow uses a separate identifier. No MCP method can
retrieve the review list, confirm a budget or download a file. Each grant allows
120 MCP accesses and ten distinct budgets, one pending at a time. A previous
successful request ID or identical budget remains spent even after rejection.
There are at most six grants per owner. There is no durable recovery queue.

Malformed messages or version mismatch can return HTTP 400. Unknown methods
return JSON-RPC error -32601 and invalid calls -32602. Budget tools are hidden
for a read-only grant. An explicit attempt returns an MCP tool error with
`_meta["mcp/www_authenticate"]` so the client can request new consent.
The tool's OAuth requirements appear in `securitySchemes` and its `_meta`. A
missing sample, failed source or rejected preparation returns `isError: true`.
Do not invent a price or retry a disputed action automatically. Reconnect on
401, check the configured origin on 403, respect Retry-After on 429 and
retry later on 503. POST bodies are capped at 16 KiB.

### Aggregate fleet estimate

The fourth tool, `prepare_fleet_budget`, needs the same two scopes as
`prepare_fuel_budget`. Choose one representative journey at a time. A
monthly count already covers the entire fleet. Do not multiply it again
by vehicle count. Include return kilometres in the trip distance when
applicable. Send aggregate numbers only, without routes or identifiers.

```json
{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"prepare_fleet_budget","arguments":{"state":"SP","fuel":"DIESEL_S10","trip_km":120,"trips_per_month":900,"km_per_litre_tenths":30}}}
```

All five fields are required. The state and fuel use the same values as
the price tool. Supply integer `trip_km` from 1 to 10,000,
`trips_per_month` from 1 to 1,000,000, and `km_per_litre_tenths` from
5 to 1,000 (30 means 3.0 km/L). No `litres` override. Unknown or invalid
arguments fail before the survey lookup.

The response retains the same quote, receipt, status, review URL and cents
as the personal-budget format. In place of `litres`, it has
`fuel_only: true`, `monthly_brl` (a two-decimal string based on the final
cents) and a `fleet` object. Here is the latter for this example.

```json
{"trip_km":120,"trips_per_month":900,"km_per_litre_tenths":30,"monthly_km":108000,"monthly_litres":"36000.000","litres_numerator":36000,"litres_denominator":1}
```

The exact litre fraction is monthly kilometres times ten divided by
`km_per_litre_tenths`, reduced to lowest terms. The three-decimal
`monthly_litres` string is for display only. Apply the exact weekly mean
and round the final cents half up. The estimate covers fuel alone in
one state and excludes tolls or freight. Confirm or reject in the owner
portal. Check status with `fuel_budget_status` as for any other receipt.
Both forms share all pending and replay limits.

## Owner-only portal

The portal entry is `GET /conectar/`. The server also serves `GET /` in the
local lab. The public proxy may redirect the bare root to the public site.
Replace `/authorize` and its query in browser history with `/conectar/`
before asking the owner to sign in. The private operator probe `GET /readyz`
requires the configured Host and is excluded from public routing.

[Browser signing](../chat-web/src/app.js) and the [server adapter](../backend/internal/modules/chat/adapters/manage.go)
use the existing Abastevo signature profile with an ephemeral non-extractable
P-256 key. Both endpoints require exact same-origin JSON POSTs without bearer
authentication. Send the public JWK coordinates `x` and `y` to `/challenge`
for `keyid`, `created` (Unix seconds) and a one-time 60-second challenge.
Sign each exact `/manage` body with these coordinates, `action` and the
fields below. Bind the nonce to that challenge and a fresh UUID.
Proof failure returns 401 and consumed or unavailable decisions return 409.

| Action | Additional input | Response |
|---|---|---|
| `login` | `account_key` | Session expiry `expires` |
| `preview` | Original authorization query `request` without question mark | `client`, `scope`, single-use preview `id` |
| `allow`, `deny` | Preview `id`, optional boolean `prepare` | Validated `redirect` |
| `list` | None | Listed `clients` only (exclude registrations with `unlisted: true`) and the owner's `connections` with any pending snapshot |
| `revoke` | Connection `id` | Empty object |
| `confirm`, `reject` | Pending `id` | Semicolon-separated `csv` on confirmation only, otherwise an empty object |
| `logout` | None | Empty object |

A pending fleet snapshot includes the same aggregate `fleet` object. On
confirmation, the first ten CSV columns retain their order. Fleet rows
write a whole `monthly_litres` without decimals (`36000`) and any other with
three decimal places after a comma (`6666,667`), because a spreadsheet in
Brazilian Portuguese reads a dot as a thousands separator. The tool answer
keeps the dot and the three places. The exact total
`monthly_brl_cents` follows, and the rows append `trip_km`, `trips_per_month`,
`km_per_litre_tenths`, `monthly_km`, `litres_numerator` and
`litres_denominator`. The individual CSV and the status result are unchanged.
