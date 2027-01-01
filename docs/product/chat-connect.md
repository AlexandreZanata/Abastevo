# Chat connections

## Rules

- **B-BR-CHAT-01.** A separate, opt-in web portal grants a named, preconfigured
  OAuth client at most ten minutes of access. The account holder signs
  in on Abastevo, sees the destination and scopes and explicitly consents.
  No AI API key, dynamic registration, refresh, organization access, account
  identifier or general-purpose API proxy. Refuse incomplete configuration.
- **B-BR-CHAT-02.** Reuse key login, active web session checks and the frozen
  request signature profile. Keep all credentials out of storage on the web.
  Bind the browser key at login, spend each challenge and authorization code
  once, and recheck the underlying account and family. Bind grants to the
  exact client, callback, resource and S256 verifier. Revocation removes
  queued work and blocks later use, including concurrent retries.
- **B-BR-CHAT-03.** A read returns only the latest published weekly ANP sample
  for one state and liquid fuel, with survey dates and observation count.
  Use the official ranking policy. No community data or live-price claim.
  Preparing a monthly fuel budget requires an additional permission. Use the
  unrounded mean, round the final BRL amount half up to cents and freeze the
  preview for the owner. Only their separately signed confirmation produces
  the CSV, once. A denial produces no file. No payment or publication.
- **B-BR-CHAT-04.** Keep pending work and hashed grants in bounded volatile
  memory. One instance only. Restart disconnects everyone. Audit fixed events
  and outcomes without arguments, credentials, account or network identifiers.

### Hosted authorization language preference

- **B-BR-CHAT-11.** Accept one optional [`ui_locales`](https://openid.net/specs/openid-connect-core-1_0.html#AuthRequest)
  hint on authorization and signed preview. Allow up to 256 bytes of
  space-separated language tags in the common language-subtag form.
  Discard the preference before constructing the request. It never grants a
  scope, selects a redirect, changes the Portuguese UI or reaches the callback,
  token exchange or stored grant. Continue rejecting duplicates and other
  unexpected parameters.
- **BUC-CHAT-11.** A hosted chat sends its interface language with its
  authorization request. The account holder can review and approve or decline
  the same permissions as a client omitting the hint.

### Individual callbacks

- **B-BR-CHAT-12.** Operators must mark an individual OAuth registration
  `"unlisted":true` and use confidential client authentication. Exclude it
  from the shared setup directory, including its name, ID and callback.
  A client ID is not proof of identity. The issuer still checks the exact
  callback, PKCE, signed consent and the registered client credential.
- **BUC-CHAT-12.** A person connecting a custom chat receives its settings
  privately from the operator. The consent screen still shows the requesting
  client and its exact destination. Other people opening setup see only
  shared clients. Owners can inspect and revoke their own grants as usual.

### Monthly fuel for a fleet

- **B-BR-CHAT-13.** `prepare_fleet_budget` uses the existing `prices.read`
  and `budget.prepare` grant. Ask only for one state, one supported liquid
  fuel and three aggregate integers. `trip_km` is the entire distance of
  one trip, including any return leg (1–10,000 km). `trips_per_month`
  counts all such trips across the fleet (1–1,000,000). Express combined
  fuel economy as `km_per_litre_tenths` (5–1,000, meaning 0.5–100 km/L).
  The upper bounds keep monthly distance at or below 10 billion km and
  total cents within the exact integer range of a JavaScript number.
  Reject missing or additional fields. No driver, vehicle, route, account
  or organization identifiers, no location queries or access to fleet records.
  Multiply distance by trip count once. Divide by fuel
  economy as an exact fraction. Use the unrounded weekly ANP sample mean
  and round only the monthly amount to cents, half up. Keep the exact litre
  fraction alongside a three-decimal display volume. This estimates fuel
  alone at one statewide weekly price. It cannot quote tolls, freight or
  a live price. A mixed fleet can submit a separate scenario per group.
  Freeze the inputs, volume, survey and total together. Apply the same
  one-pending limit, replay protection, expiry, receipt and signed review
  as for a budget in litres. Only confirmation by the account holder
  produces the CSV once. It writes a whole volume without decimals and any
  other with a decimal comma, so that a Brazilian spreadsheet reads the
  litres correctly. Individual budgets keep their existing format.
- **BUC-CHAT-13.** A planner expects 900 trips of 120 km in total per trip
  across a fleet averaging 3.0 km/L. They ask for the monthly diesel S10
  estimate in SP. Abastevo shows 108,000 km, 36,000 litres, the survey
  week and sample size, and the monthly fuel cost. The owner checks these
  assumptions in **Orçamentos** before declining or downloading the CSV.

### Connector identity

- **B-BR-CHAT-14.** Legacy initialization and stateless discovery identify
  Abastevo using the canonical website and the same official PNGs in
  512 × 512 and 192 × 192. The website and asset URLs are fixed. Neither a
  request header nor the OAuth client can change them. The service still
  refuses an unexpected request host or origin. A client decides whether it
  can display these assets.
- **BUC-CHAT-14.** A person opening a compatible client sees the same
  connector title, site and available icons under either protocol.

- **B-BR-CHAT-16.** The public guide uses a fictional BRL 6.29 per litre.
  Changing the volume updates only the local estimate and calculation, even
  without JavaScript. It sends no data, saves no budget and leaves the URL intact.
- **BUC-CHAT-16.** A reader starts at 80 L (BRL 503.20). Selecting 40 L or
  120 L shows only the corresponding monthly total (BRL 251.60 or BRL 754.80)
  and the multiplication by the same unit price.

## What a user can do

The public guide at `/ia/` (also `/en/ai/` and `/es/ia/`) works without
JavaScript. Its example prices are fictional. The separate Portuguese portal
requires JavaScript, Web Crypto, a secure origin and an Abastevo account key.
The operator supplies a dedicated HTTPS origin. Open the portal at
`/conectar/` on that origin. Local labs can also open `/`. The guide
and portal run separately.

While no provider is open to everyone, the guide and the card of the Android
app say that the connections are in test. The guide also names what was
verified, in which chat and with which kind of account. Change those texts
only after a result recorded for that provider, as the
[deployment runbook](../operations/chat-activation.md) requires. The app opens
the guide in English or Spanish when it runs in that language, and in
Portuguese otherwise.

1. Open the operator's trusted portal. Sign in there only. Under **Conectar
   um chat**, copy the MCP URL and the listed client ID. Confidential clients
   require separate setup by their operator. Never enter a client secret here.
2. Configure the client for Streamable HTTP with OAuth. Check the client's
   name and callback before allowing access. Leave the additional checkbox
   clear for reads. Deny an unexpected request.
3. Ask for the most recent weekly regular gasoline survey in SP, with dates
   and sample size. For a budget, request both scopes before consent, check
   the extra box and ask for a monthly estimate for 80 litres. For fleet
   planning use **Copiar exemplo de frota** and replace its aggregate trip
   figures with your own. Never share addresses, names or licence plates.
4. Open **Orçamentos** in a separate tab, signing in again with the same
   account if necessary. Refresh the list. Review the client, survey,
   volume and amount. For a fleet, check the monthly trip count, distance
   including any return leg, and combined fuel economy. Reject or confirm
   and download the CSV. A lost download
   cannot be replayed. There is no upload, payment or change to a fuel price.
5. Ask the chat to check that budget using its receipt. It may see your
   decision while the connection is valid. A different grant cannot look up
   the receipt, even when it belongs to the same account.
6. Choose **Revogar acesso** under **Conexões** to disconnect. Closing a tab
   or signing out of a different session does not revoke a connection.
   Revocation cannot recall an existing file or a provider's conversation.

## Local verification

Use an isolated, disposable loopback PostGIS database only. Set
`ANPFUEL_TEST_DATABASE_URL` privately as for backend integration tests.
The browser cases require Python Playwright and Chromium. Set
`CHAT_CHROMIUM` to a local browser executable if needed and optionally
`CHAT_SCREENSHOTS` to a directory outside the checkout.

```sh
npm --prefix chat-web run build
npm --prefix chat-web test
npm --prefix chat-web/tests/sdk ci --ignore-scripts
npm --prefix chat-web/tests/sdk audit
(cd backend && CHAT_SDK=1 go test -race -tags=integration,chatbrowser -count=1 ./cmd/chatconnect ./internal/modules/chat/...)
npm --prefix landing ci
npm --prefix landing run build
npm --prefix landing run check
python3 landing/tests/ai_browser.py
```

The integration suite creates synthetic accounts and a weekly sample, starts
the handler over ephemeral loopback TLS and intercepts the callback in a test
browser. No AI account, provider app, shared secret or paid AI API is needed.
The [wire contract](../../contracts/chat-connect.md) is deliberately narrow.
The [interop suite](../../chat-web/tests/sdk/clients.mjs) enables a second
pass with `CHAT_SDK=1`. Its test-only npm lockfile pins the TypeScript clients
and adapters below. They provide independent protocol implementations and
real tool invocation. No SDK is included in the portal or Go executable.
Use Node 26, install with lifecycle scripts disabled, run the dependency audit
and keep the packages out of the served directory. The child process receives
only PATH and the ephemeral test CA. It uses in-memory OAuth state, a static
public client and an origin-restricted fetch. It has no model credentials.

| Local software | License | Behavior covered |
|---|---|---|
| [MCP TypeScript client](https://ts.sdk.modelcontextprotocol.io/v2/clients/connect) 2.6.0 | Apache-2.0 | Discovery, OAuth code + PKCE, consent in Chromium, 2026 metadata and receipt checks |
| MCP SDK 1.32.3 | MIT | Legacy initialization, listing and tool transport on the same grant |
| [OpenAI Agents Core](https://openai.github.io/openai-agents-js/guides/mcp/) 0.25.0 | MIT | Streamable HTTP server adapter, price, 40-litre estimate, status after download |
| [Anthropic SDK](https://platform.claude.com/docs/en/agents-and-tools/mcp-connector) 1.25.0 | Apache-2.0 | Runnable MCP tools, price, 80-litre estimate, status after rejection |
| [Google Gen AI](https://googleapis.github.io/js-genai/) 3.12.0 | Apache-2.0 | MCP tool declarations and calls, price, 120-litre estimate, status after download |

In the SDK pass, only the MCP client handles OAuth. Each adapter uses
its own grant, consent and revocation. Independent SDKs can reuse JSON-RPC
request IDs, which must remain distinct inside one grant. Each adapter also
exercises a second estimate for 40, 80 or 120 trips of 120 km at 3 km/L
using the same signed decision and receipt path as the single-volume
estimate. The separate loopback client also exercises
two confidential registrations with ephemeral credentials on its private
pipe. It checks PKCE, read-only consent, price lookup and authenticated
revocation for each method. No provider managed the redirect, logged in a user or
selected a tool through model inference. Check the exact protocol version,
client configuration, scopes, resource parameter, callback and workspace
policies before any provider trial. Provider plans or approvals may apply.

## Hosted connector requirements

The adapters above exercise tool calls locally. Testing a hosted connection
requires an eligible provider account, operator approval and a registered
redirect URI. Verify each URI against the provider's own configuration
before activation. Never register a wildcard or guess a callback ID.

| Hosted client | Prerequisites and limits |
|---|---|
| [ChatGPT](https://developers.openai.com/plugins/build/auth) | Use predefined OAuth with a public client when offered. The issuer in approval and denial responses enables the stable `https://chatgpt.com/connector_platform_oauth_redirect` callback for eligible clients. Some configurations display an individual callback instead. Register only the exact URI displayed. Verified-domain OIDC linking is outside this profile. |
| [Claude](https://support.claude.com/en/articles/11175166-get-started-with-custom-connectors-using-remote-mcp) | Choose OAuth and “Your own OAuth client” with the registered ID and exact `https://claude.ai/api/mcp/auth_callback`. Leave the secret blank for a public registration. Managed workspaces may require admin approval. |
| [Gemini Apps](https://support.google.com/gemini/answer/17209137) | Check availability in the account. A custom app may offer manual OAuth fields under advanced settings when automatic registration is unavailable. Copy the exact redirect URI there. Treat a user-bound callback as an individual registration. The separate [Google Connected Apps](https://developers.google.com/connected-apps/mcp/oauth) platform also describes manual credentials for Play Console. Neither form proves successful authorization. |

Use the MCP URL ending in `/mcp`. This service requires `resource` in both
requests, explicit scopes, S256, and authenticated discovery of tools.
A client requiring an anonymous tool list, automatic client registration,
refresh tokens or different authorization parameters needs a separate
compatibility review. Reconnect after expiry. No provider secret or account
key belongs in a chat, prompt, public client configuration or log.

[Claude Code](https://code.claude.com/docs/en/mcp) and
[Gemini CLI](https://geminicli.com/docs/tools/mcp-server/) are separate
clients. Verify their own exact callback and OAuth settings, including
a fixed port for any local loopback callback.

## Operator boundary

For signed image and two-server setup, follow the
[connector deployment runbook](../operations/chat-activation.md).

`backend/cmd/chatconnect` requires explicit operator configuration. Keep
database credentials outside the repository, command history, URLs shown to users
and all client settings.

| Variable | Requirement |
|---|---|
| `ABASTEVO_CHAT_ENABLED` | Explicit `true` |
| `ANPFUEL_PRICE_RANKING_ENABLED` | Explicit `true` for the official ranking feature |
| `ABASTEVO_CHAT_LISTEN` | Optional. Defaults to `127.0.0.1:8787`. Only that address or a literal private RFC 1918 IPv4 pod address on port 8787 is allowed |
| `ABASTEVO_CHAT_ORIGIN` | Dedicated HTTPS origin, including any port, without a path or trailing slash |
| `ABASTEVO_CHAT_PORTAL` | Absolute path to the built `chat-web/dist` with only trusted immutable assets |
| `ABASTEVO_CHAT_DATABASE_URL` | Dedicated server-only connection to a migrated database with just the account, web session and official reader privileges needed |
| `ABASTEVO_CHAT_REGISTRY` | JSON registration allowlist without secrets, for example `{"clients":[{"client_id":"demo","name":"Chat de teste","redirect_uri":"https://client.invalid/callback"}]}` |
| `ABASTEVO_CHAT_SECRET_DIGESTS` | Private JSON only for confidential registrations. Supply one unique digest per client as described below |

**B-BR-CHAT-10.** Default public clients use `none`. A confidential client
must explicitly register `token_endpoint_auth_method` as
`client_secret_basic` or `client_secret_post`. Bind that method to the same
client at exchange and revocation. Require S256 and the same explicit owner
consent for both client types. Refuse incomplete or ambiguous registration.

For an individual callback, generate a distinct random client ID, use
an unambiguous personal label and set `unlisted` in the registry before
starting the connector. Confirm the provider and destination with the
account holder. This limits directory disclosure. It does not bind the
registration to an Abastevo identity or replace authorization.

For each confidential client provision a unique, high-entropy secret
out of band. Use 32 or more random bytes encoded as unpadded base64url
or hex, with 43–128 unreserved ASCII characters. Supply only its SHA-256
digest of the exact encoded ASCII text without a trailing newline as
64 lowercase hexadecimal characters in a separate secret. The JSON
shape is `{"digests":[{"client_id":"<id>","sha256":"<hex>"}]}`. Never
put the digest in the client list. Rotation requires restarting the
single instance and reconnecting affected users.

After setting these privately, run `go run ./cmd/chatconnect` from `backend/`.
Run exactly one instance behind an HTTPS terminator forwarding only the
dedicated origin. Preserve Host. Keep the pod port internal and limit ingress
to the trusted proxy and the readiness probe. For a local lab use loopback.
Enforce TLS, reject unknown hosts and cross-origin traffic, cap request
rates and sizes and disable caches,
request tracing, access URL, header and body logs at every hop. Do not share
this origin with unrelated scripts or products. Keep the listener inaccessible
to untrusted local processes. The process caps concurrent posts at eight,
posts at 600 per minute and login attempts at 20 per minute in addition to
account policy. These shared limits can be exhausted by another client.

**B-BR-CHAT-08.** Refuse startup without a private listener, the built
portal entry point, its scripts and styles, and a writable primary database.
Both startup and readiness refuse a standby or read-only transaction. On
the private listener probe `GET /readyz` with the exact configured Host.
Keep this route off the public proxy. Expect an empty 204 while the portal
files remain present and the database responds, or 503 on dependency
failure. This probe reads no user data. It does not certify database
privileges, sample availability, provider enrollment or user consent.
Keep `/conectar/`, `/authorize` and the portal's absolute asset paths
on this same origin. A public proxy can redirect the bare root to the
public site. Clear the authorization query from the browser history
at `/conectar/`. Open the signed-in review at `/conectar/#budgets`.
Drain active requests before stopping the instance.

Authentication uses the existing account key login and fresh web family
(`company_web`). No company role or organization is selected. The token
returned by account login stays inside the adapter and is discarded after
verification. Standard account and session records follow account retention.
The portal has no persistent credential storage. Signed decisions and MCP
operations check current account and session status. Grants, pending budgets
and anti-replay records expire in memory and are swept on use. A restart
invalidates them. The audit records fixed event types and outcomes only.

Before public availability, require an independent OAuth and origin security
review, deployment and privacy review, provider-specific interoperability
tests and an operator decision about storage and failover. The current
single-process locks do not coordinate replicas. A future app can open
the trusted portal in the system browser. Native management would need its
own reviewed signed-session binding and the same owner confirmation rules.

## Interoperability rules

- **B-BR-CHAT-05.** Support both the 2025-11-25 initialization handshake
  and the 2026-07-28 stateless discovery flow. Reject inconsistent HTTP
  metadata before invoking tools. Keep OAuth required on both paths. The
  requested budget scope must be available to a standard SDK during initial
  discovery, with the actual choice left to the owner and off by default.
- **B-BR-CHAT-06.** Only the originating grant can check a budget's status
  using an opaque receipt. A receipt cannot approve, reject or retrieve a
  file. Review decisions are final. Include a human-readable BRL amount
  alongside the exact survey data so clients need no floating point math.
- **B-BR-CHAT-07.** The web panel identifies registered clients, lets the
  user copy public settings individually, shows the remaining lifetime and
  makes failures recoverable without resubmitting a decision automatically.

## Database access

**B-BR-CHAT-09.** Install the dedicated
[chat database grants](../../infra/db/chat-role.sql) as the migration owner.
The script creates the `abastevo_chat` NOLOGIN group and grants only the
columns needed by key login, live web sessions, logout and the ANP survey
reader. Use one separate ordinary login with INHERIT, membership only in
this group, no ownership or direct grants and no elevated attributes.
Supply its credential privately. Keep application, worker and migration
credentials out of the chat deployment. Provision after migrations with
`psql -v ON_ERROR_STOP=1 -f infra/db/chat-role.sql` and grant the group
to the dedicated login. The DB connection for tests must be disposable.

The existing account store locks an account using `SELECT FOR UPDATE`,
which requires UPDATE on at least one column. Its query reads the whole
account row to handle the optional display name. The chat adapter never
updates account metadata and does not expose the account row, key hashes,
session material or organization information through MCP.

## Planning in the chat

**B-BR-CHAT-15.** A read-only user can estimate a trip in the conversation.
A chat answer, including a confirmation prompt generated by the model, never
grants `budget.prepare`. Without that scope the connector lists only
`anp_weekly_price`. Keep a contract price, a reserve, multiple groups or
mixed fuels in the conversation. Ask before submitting a separate estimate
using the published ANP reference. A pending owner review must come from a
successful preparation call, with a server result of `pending_confirmation`.

The [travel and fleet skill](../../chat-web/plugin/skills/abastevo-trip-budget/SKILL.md)
is an instruction file for compatible clients. It is outside the web build.
Use the same relative path under the plugin's `skills/` directory. Preserve the
registered app mapping and app identity. Select the official PNGs from
`landing/static/assets/brand/` for the logo and composer icon. A cloud
plugin update is independent of the backend release. After updating, reopen
the published page to check its display name, image and skill separately.

Validate with an isolated scenario of 12 vehicles making 75 round trips each
per month. At 120 km per complete trip and 3 km/L, expect 108,000 km and
36,000 litres. At a supplied BRL 6.39/L, fuel is BRL 230,040.00 and an
8% reserve adds BRL 18,403.20. The total is BRL 248,443.20. No tool call,
draft or CSV is required for this scenario. For an ANP-based draft, follow the
separate review, rejection, revocation and exact rounding cases in the MCP
contract and SDK tests.
