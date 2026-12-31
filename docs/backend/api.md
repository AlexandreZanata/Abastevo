# API semantics

This document explains API semantics; [`contracts/openapi/v1.yaml`](../../contracts/openapi/v1.yaml) owns wire syntax. Conflicts require an explicit correction before implementation.

## Common conventions

HTTPS JSON under `/v1`; UUID identifiers; UTC RFC3339 timestamps; dates `YYYY-MM-DD`; exact integer milli-BRL prices with currency and unit. Limit JSON bodies to 64 KiB (observation metadata/OCR included). No base64 image in JSON. Limit text lengths (reason detail 500 characters, OCR normalized text 2,000). Reject duplicate JSON keys, malformed enum values, unknown write fields and noncanonical numeric forms; tolerate additive response fields in clients.

Success: resource or `{items, next_cursor, generated_at}`. Error: `{error:{code,message,trace_id,details:[{field,code}]}}`; message is safe, localized by the client using code. No SQL, keys, raw input or precise coordinates in errors. Status mapping: 400 malformed input/cursor; 401 missing/invalid proof or nonce; 403 prohibited action; 404 missing or non-owned resource (avoid ownership oracle); 409 conflict/idempotency mismatch; 413 body/file cap; 422 domain rejection; 429 quota with Retry-After; 503 unavailable dependency. Public 500 responses are generic and traced.

Pagination uses an opaque authenticated cursor containing filter hash, last sort key and expiry; no raw SQL offset parameter. Default limit 20, maximum 100. Directory sort by distance then station UUID, computed against the same request coordinate; reject cursor/filter changes. Results are live pages, not a full consistent snapshot; clients deduplicate IDs. For owner history use immutable `(received_at,id)` descending order and a snapshot cutoff in the cursor.

## Public reads (no contributor account)

- `GET /v1/stations?state=MT&municipality_code=...&q=...&limit=20&cursor=...`: directory search; q 2…100 characters; returns station ID, normalized CNPJ, display name, address, location quality and optional public station coordinates. Allowlisted filters; no arbitrary sort expressions. Only the stations returned on this page receive identifiers and official evidence. One extra row indicates whether there is a next page. Cache 60 s only for non-sensitive queries. A [delisted station](../product/stations/catalog.md) (B-BR-D13) is in neither this list nor the nearby one, and its own routes keep answering.
- `GET /v1/stations/nearby?lat=...&lon=...&radius_m=3000&limit=20&cursor=...`: lat/lon bounds, radius 100…15000 m; returns public station fields plus distance_m. Exact request location is never returned, logged or cached; Cache-Control `no-store`. The API answers from its own copy of the positioned stations, checked against the database every 30 seconds: a changed station shows at most 60 seconds late, and an older or missing copy leaves the page to the database, with the same bytes. PostGIS selects candidates for the fallback. Both paths use the same distance calculation, UUID tie-break and cursor to select the final page. A failed check is repeated after 250 ms, doubling up to 30 seconds, and a new process reports ready only with its first copy loaded, or after 20 seconds without one. `ANPFUEL_NEARBY_INDEX_ENABLED=false` turns the copy off. Stations lacking verified coordinates are not fabricated into results.
- `GET /v1/stations/{station_id}` returns public station metadata and coordinate provenance and quality. Each database read gets the station, its active CNPJ if present and the latest complete official source for that identifier in a single statement. ETag and `public,max-age=30,s-maxage=60` apply.
- `GET /v1/stations/by-cnpj/{cnpj}` reads the same station view in one database snapshot. An invalid CNPJ returns 400. A retired or unknown identifier returns 404. The read never creates a station.
- `GET /v1/stations/{station_id}/prices`: product/condition groups with independent official/community sections; optional validated fuel filter. ETag/version and bounded cache TTL. Missing community data is null/UNKNOWN, not an ANP substitution.
- `GET /v1/stations/{station_id}/official-prices?fuel_product=...&limit=20&cursor=...`: revision-aware official history with survey_week, collected_on, source URL/checksum reference and exact amount. The current official value uses the last published revision and is at most 12 survey weeks old (B-BR-HIST-10); older revisions remain queryable.
- `GET /v1/prices/ranking?...`: ANP weekly ranking of one published revision by station, municipality or state. Without `survey_week_start` it is about the latest published survey, and each station row has its public `name`. The published revision is resolved in the database on every request, so a database outage is never answered from memory. A page is kept for `ANPFUEL_PRICE_RANKING_CACHE_TTL_SECONDS`; the coverage counts and city means behind it, which are the same for every cursor, limit and sort, are read once per revision, product and country or state for the same time and shared by concurrent readers. Within one revision a station that changes city or is delisted can therefore show in the counts up to two of those periods late. The list, the counts and the means of the rows of a week leave the delisted stations out (B-BR-D13); the averages of a past week counted from the whole sheet (B-BR-HIST-03) do not change. `ANPFUEL_PRICE_RANKING_CACHE_ENTRIES=0` turns both off.
- `POST /v1/prices/comparison`: Premium. Up to 20 stations: usual difference from the city average over 4, 12 and 52 weeks and the trend of the city, or `INSUFFICIENT_SAMPLE` ([rules](anp-ingestion.md#weekly-price-history)). Signed body, `no-store`.

Defer `/prices/nearby`: station-nearby plus batched station price summaries is sufficient for MVP; do not create a second competing nearby contract without a measured client need. API v1 is new; the existing Android release does not call it.

Example price group (UUIDs illustrative, not fixture identities):

```json
{
  "station_id": "d6c74c23-63db-4c24-a2e5-408cb23bad26",
  "fuel_product": "GASOLINE_REGULAR",
  "unit": "L",
  "condition": {"kind": "STANDARD", "qualifier_id": null},
  "official": {
    "source": "ANP", "amount_milli_brl": 6030, "currency": "BRL",
    "collected_on": "2026-09-24", "survey_week": {"start": "2026-09-20", "end": "2026-09-26"},
    "revision_id": "aac027be-d331-40e4-8d63-52ec3b8d2f41"
  },
  "community": {
    "source": "COMMUNITY", "availability": "AVAILABLE", "amount_milli_brl": 5890,
    "currency": "BRL", "confidence": "MEDIUM", "freshness": "FRESH",
    "independent_supporters": 2, "confirmation_count": 1,
    "representative_observation_id": "45d0e8bc-01b1-441e-9b28-f8c16df7cb35",
    "last_observation_received_at": "2026-09-28T12:00:00Z",
    "expires_at": "2026-09-30T12:00:00Z", "algorithm_version": "consensus-v1"
  },
  "generated_at": "2026-09-28T12:05:00Z", "projection_version": 7
}
```

DISPUTED/UNKNOWN returns `amount_milli_brl:null`; historical/stale data may be included as a labelled separate last-known value. AVAILABLE includes a representative eligible observation ID for confirmation/dispute, bound to the displayed amount/product/condition. This opaque public reference grants no access to owner-only observation details. Public output omits contributor identities and the remaining private supporting event IDs. Revalidate target eligibility on write; a stale representative may return 409 and require refreshing the projection.

### Simple answer for people and agents

**B-BR-AGENT-01 One price, one request.** `GET /v1/public/fuel-prices` says what one fuel cost in one area in the latest published ANP survey, with the dates, the source and a citation ready to copy.

- Query: `fuel` and either `state` (`MT`) or `city` (the IBGE code, `5107925`); with neither of the two the area is Brazil. `fuel` is a product code or the word of the page address (`gasolina-comum`). Four everyday words also work: `gasolina` is regular gasoline, `diesel` is diesel S10, `alcool` is ethanol and `gas-de-cozinha` is LPG. The answer names the product and the area that it used. A missing, unknown or repeated parameter, or `state` together with `city`, is 400 `prices.invalid-query`: `details` names `fuel`, `state` or `city`, or `query` for anything else.
- The figures are those of `GET /v1/prices/ranking` (`AREA_MEAN`): same revision, same stations, the latest price of each. Brazil is the sum of the states. A station without a known city is in no area.
- `mean_brl`, `min_brl` and `max_brl` are decimal strings in reais with three places, the one exception to integer milli-BRL, because readers of this route quote them. The mean is rounded half up and needs five stations, as on the pages of the site (B-BR-SEO-10): below that, `status` is `SMALL_SAMPLE` and `mean_brl` is null. An area without a price is `NO_DATA` with null figures, never zero.
- The survey is a sample. `notice` says that it does not cover every station, in every answer, and the contract calls the lowest and the highest price those of the surveyed stations. No text presents one of them as the lowest or the highest of a place.
- `page_url` is the page of the site about the area. A city without a price may have no page, so it points to the state. A new or corrected survey is in the answer at once, but on the page only after the export and the site have been built again: until then the answer cites the new week and its page still shows the one before.
- `citation` says "Média calculada pelo Abastevo." only when the answer has a mean, and is null without data. It carries the Brasília day of the access, so the ETag changes with that day and with the revision, never with `generated_at`.
- Only ANP figures: no community price, station, CNPJ or person.
- It has the switch (`ANPFUEL_PRICE_RANKING_ENABLED`), the room and the allowance of the ranking, and a memory of its own with the same size (`ANPFUEL_PRICE_RANKING_CACHE_ENTRIES`), so a reader who asks for every city does not push the pages of the apps out. A city or a state costs three queries and Brazil four, once in `ANPFUEL_PRICE_RANKING_CACHE_TTL_SECONDS`; each request also resolves the current revision.
- The coverage behind a state or Brazil (counts and city means) is kept in the reader, once for the ranking and this answer, in a store with that same number of places, 128 by default. 27 states for 8 fuels do not fit in it, so a reader who asks for all of them makes the next ranking of the apps read its coverage again, [about 10 ms](../operations/capacity.md). This is accepted: with a store for each, the two could not share what both read.
- It is not a step of the [usage funnel](../product/usage-funnel.md), which follows people toward a subscription: agents and scripts read here too. `http_requests_total` and the request log count it by its route.

**B-BR-AGENT-02 A contract for tools.** `GET /v1/public/openapi.json` is an OpenAPI 3.1 file with the simple answer alone, for tools that import one. It has no list of stations, no history of a station and no route that asks for a proof: history and large volumes belong to the [commercial API](../enterprise/modules/commercial-api.md).

- The operation and its schemas are copied from `v1.yaml` into `backend/internal/modules/official/adapters/http/public_openapi.json`, and `TestPublicOpenAPIIsACopyOfTheContract` fails on any difference. After a change of the contract, run that test with `ANPFUEL_PUBLIC_OPENAPI_WRITE=1` and review the file. Its title, texts and server are written there by hand.
- It has the switch of the answer and is held in memory: `public, max-age=3600` with an ETag, no database, no room and no allowance.

## Identity and proof of possession

- `POST /v1/identity/challenges`: bounded anonymous request with purpose REGISTER or SIGN and public-key fingerprint for registration, otherwise key_id. Response challenge_id, random nonce, server_time, expires_at (5 min). No indication whether an arbitrary key belongs to a blocked contributor. Rate limit and cap outstanding challenges.
- `POST /v1/contributors`: public JWK (EC/P-256), challenge_id and proof over exact request; registration proof uses the candidate key and a nonce bound to its fingerprint. Response 201 contributor_id, key_id, registered_at. Unique key fingerprint makes a lost registration response retry safe; do not allow overwriting the owner.
- `GET /v1/contributors/me`: signed request; private no-store; identity status, aggregate trust tier, quota information and rights-request availability. No other contributor's data.
- `POST /v1/contributors/me/keys/rotate`: old-key signed request containing new public key and new-key proof bound to a challenge. Rotate atomically, revoke old key for new writes, preserve contributor ID. If the old key is lost there is no anonymous recovery. Optional account recovery is later.

Signed requests follow the frozen [signature profile](../security/identity-profile.md), which is inspired by [RFC 9421](https://www.rfc-editor.org/rfc/rfc9421.html): it fixes the algorithm, the covered components, the time window and the signature format, with shared vectors in `contracts/testdata/identity`. Reject duplicate auth fields, algorithm substitution and incomplete covered components. Body digest covers exact transmitted bytes. Configure a canonical public authority behind trusted proxies. Never invent a new crypto algorithm.

Nonce expiry is enforced with server time, signature timestamps tolerate at most 5 min. Consume nonce atomically with accepted mutation; signed reads also atomically consume their nonce. Retry obtains a new challenge/signature with the same operation ID. Storing nonces/limits solely in API memory is prohibited. P-256 is a compatibility recommendation; the Android Keystore matrix is verified in P10 before app release. Ed25519 remains an alternative requiring evidence of supported secure key storage across minSdk 26 devices.

## Free account access

All requests below use strict JSON and return `Cache-Control: no-store`.
For private profile and linking routes, send the session's flat
`family_id` and `access_token` fields in the JSON object. The server
derives the account from those fields. See the [account rules and retention](../security/free-account-access.md)
and the [operator setup](../operations/account-sign-in.md).

| POST path under `/v1/accounts` | Request | Success and account-specific verdicts |
|---|---|---|
| `/email/codes` | `email`, optional `purpose` (`signup`, `recovery`, `attach`) and `locale` | 202 `{status:"sent"}` for valid requests regardless of address ownership, quota or delivery failure. 400 `account.bad-body` for invalid requests. 429 `account.client-rate-limited` with `Retry-After` after 10 requests from one client in the clock hour, independent of the address. |
| `/keys/signup` | `name`, `email`, `code` | 201 with `account`, `session`, `account_key`, `created:true`. 400 `account.name-invalid` / `account.email-invalid`. 409 `account.address-linked` after consuming the code. 429 `account.client-rate-limited` with `Retry-After` after 5 account-creating requests from one client in the clock hour, before the code is consumed. 429 `account.admission-exhausted` at the national signup ceiling. |
| `/recovery` | `email`, `code` | 200 with `account`, `session`, the replacement `account_key`, and `sessions_revoked:true`. 404 `account.recovery-no-account` after valid proof for an unbound address. 403 `account.account-suspended` preserves the code. |
| `/profile` | Session proof | 200 private profile. |
| `/profile/name` | Session proof, `name` | 200 updated profile. 400 `account.name-invalid`. |
| `/recovery-email` | Session proof, `email`, `code` | 200 updated profile. 403 `account.reauthentication-required` for a login family older than 600 seconds. 409 `account.address-linked` when another account owns the address. |
| `/providers/login` | `provider`, `id_token`, raw `nonce`. Apple may also send `authorization_code`. | 200 account and session, with `created` and, for Google, `profile_complete`. 401 `account.oidc-*` for a rejected token or nonce. 409 `account.provider-email-in-use` for an authoritative Google address already bound elsewhere. 503 `account.provider-unavailable` when disabled or `account.oidc-unavailable` for JWKS failure. |
| `/providers/link-native` | Session proof, `provider:"google"`, `id_token`, raw `nonce` | 200 `{provider_link}`. 403 `account.reauthentication-required` for a stale login family. 409 `account.link-cross-account-refused` when another account owns the subject. 401 for rejected provider proof and 503 for unavailable provider. |
| `/providers/link` | Session proof and original link-audience proof | Existing link flow uses the `anpfuel-backend` audience. 403 `account.reauthentication-required` for a stale login family. 403 `account.link-cross-account-refused` when another account owns the subject. |
| `/keys/login` | `account_key`, optional `purpose` (`standard` by default, or `company_web` for the company web exchange) | 200 account and session. Old or unknown keys return 401 `account.key-invalid`. 400 `account.bad-body` for another purpose. A `company_web` family never refreshes and is consumed by `/v1/org-access/session/login`. |
| `/keys` | Legacy `username` | 201 username and key for older clients. Shares the per-client creation allowance of `/keys/signup` (429 `account.client-rate-limited`). |
| `/email/consume` | Retired route | 410 `account.email-login-retired`. |

The email-code proof errors are 401 `account.code-unknown`,
`account.code-expired`, `account.code-consumed`, and
`account.code-attempts-exhausted`. A six-digit code has a 10-minute
lifetime. The request purpose and locale only change the message. Wrong
recovery codes return `account.code-unknown` for both bound and unbound addresses.

A session family that is no longer kept answers 401 `account.session-expired`, as
an expired one does: the app then signs in again with the account key saved on the
device. `account.session-revoked` and `account.account-deleted` stay final.

A failure no rule names (database, commit, provider) is 503 `account.unavailable`
on every account route, and 503 on the private Revendas, Pauta and developer
routes. The station feedback routes answer 503 `feedback.unavailable`, and a
helpfulness vote whose account could not be checked answers 503
`community.unavailable`; both carry Retry-After. 401 always means that the proof itself was refused, so a client may end
the session only on 401.

The profile returns `account_id`, `public_name`, `name` (nullable),
`profile_complete`, `recovery_email_hint` (nullable), `has_account_key`
and `providers`. The display name takes precedence over the legacy
alias. The masked email hint stays within the owner's profile. Recovery
rotates the key and revokes existing account session families, including
their derived company web access, before the new session is issued.

## Account notifications

Rules: [B-BR-NOTIF-02/03](../product/notifications.md). Module
`internal/modules/notifications`, table `account_notifications` (migration 000303).

- `POST /v1/notifications/list` (session read): `{family_id, access_token, limit 1..50 = 30, before?}` →
  `{items:[{notification_id, kind, created_at, read, payload}], next_before, unread}`. `before` is the
  sealed `next_before` of the same account (owner-bound, 15-minute expiry); `next_before` is `null` on
  the last page.
- `POST /v1/notifications/read` (signed write, key bound to the session account):
  `{family_id, access_token, operation_id, notification_ids 1..50}` or `{..., all:true}` → `{marked}`.
  `marked` counts the caller's unexpired notifications the request covers, so a replay answers the same.
- Any session or proof failure is `401 notifications.auth-required`; bad input `400
  notifications.invalid`; store failure `503 notifications.unavailable`. Always `no-store`.
- Producers join the event's transaction through the `notifications/application.Notifier` port:
  `forum.reply` when a comment is first published (premoderation makes it visible there, not at
  creation) on a published, visible post with an account author, never for the replier; contribution
  decisions in `community` `Store.RecordDecisionTx`, the decision log the public projection reads,
  resolved attribution token → contributor → bound account. No account means no row. Account erasure
  deletes the inbox in the worker.

## Community commands (signed; private responses)

- `POST /v1/observations`: body fields from COMMUNITY_PRICING_SPEC; Idempotency-Key required; 201 `{id,validation_state:"RECEIVED",received_at,status_url}`. The 201 means durably received, not validated/published. A job is persisted in the same transaction.
- `GET /v1/observations/{id}`: owner-only full status/reason-safe fields, processing state and decision timeline; no-store. Moderators use a separate restricted interface.
- `GET /v1/contributors/me/observations`: own history with cursor pagination; no-store.
- `POST /v1/observations/{id}/confirmations`: `{client_submission_id}`; 201 confirmation_id/received_at. Natural uniqueness contributor+observation, no self-confirmation; optional supporting photo should be submitted as a new observation instead of expanding v1 confirmation complexity.
- `POST /v1/observations/{id}/disputes`: `{client_submission_id,reason,detail?,replacement_observation_id?}`; 201 dispute_id/status OPEN. Deduplicate active repeated reports. Dispute metadata is private.

Request idempotency scope = contributor_id + method + route template + key; store request hash, status and safe response transactionally for 7 days. Same key/body returns original status/resource; different body→409. Registration/rotation have additional unique-key safeguards. Observations/confirmations/disputes retain permanent client_submission_id uniqueness for their retained lifetime, so a mobile retry after seven days cannot create duplicate history. A replayed nonce is always rejected even when the operation ID is valid.

## Private media

- `POST /v1/uploads`: signed `{client_submission_id,content_type:"image/jpeg",size_bytes,sha256}`; reserve quota, generate server-only object key; 201 `{upload_id,method:"PUT",url,required_headers,expires_at,max_bytes}`. Initial upload URL TTL 5 min. Client hash is a claim, validated later.
- `POST /v1/uploads/{id}/complete`: signed/idempotent completion intent; 202 `{upload_id,state:"VERIFYING"}`. No arbitrary URL/bucket/object key accepted.
- `GET /v1/uploads/{id}`: owner-only status ISSUED/VERIFYING/READY/REJECTED/EXPIRED; READY returns evidence_id, never a public object URL.

Only restricted moderation can get a short-lived evidence download (60 s) through its application command. Private originals/sanitized photos are not public API resources. HEAD/GET validation and final immutable snapshot behavior are detailed in SECURITY_PRIVACY.

## Rights and operations

- `POST /v1/contributors/me/exports`: signed command; 202 export request ID; `GET /v1/contributors/me/exports/{id}` polls until it can issue a private short-lived download. Reauthenticate to download; download audit and expiry 24 h.
- `POST /v1/contributors/me/deletion-requests`: signed confirmation of deletion intent; 202 request ID; allow owner to see status while key remains active. Revoke contributor writes immediately, finish deletion and key removal through documented workflow. Losing the key prevents cryptographic proof; a support procedure must not disclose unrelated data.
- `/health/live` and `/health/ready`: operational responses, no config or secrets. Liveness touches no dependency. Readiness pings the database and compares the migration ledger with checksums of the embedded chain computed once at startup. One verdict answers every caller for one second and concurrent callers share the check in flight, so a probe storm costs at most one ping and one ledger read per second. The checks use two connections of their own, so a full request pool never makes the process unready, and share one 1.5-second limit, below the 2 seconds the probe waits. An outage turns readiness to 503 within that second plus the limit. A new process also waits, at most 20 seconds, for its first copy of the positioned stations. [On a standby](#on-a-standby-database) it asks for more. `/metrics`: private network only. No public admin HTTP endpoints in MVP; restricted CLI over controlled operator access invokes audited application commands.

## On a standby database

The API may run beside a standby, a copy of the database that follows the
primary, serves reads and refuses every write. The process finds this out by
itself and becomes a normal one when the standby is promoted, without a
restart.

- **Readiness** also requires every migration that the program knows (a primary
  may be one release behind) and a last applied transaction at most 10 minutes
  old. A standby that has applied none since it started is not ready: nothing
  tells how old its data are.
- **Live conversations** need a primary. The listener logs `forum.stream` with
  `standby` once, asks again every 10 seconds on the connection it holds, and
  logs `listening` after a promotion; streams open by then reload.
- **Usage counts** go to the database named by `ANPFUEL_USAGE_DATABASE_URL`
  through one connection of its own, opened with the first count. While that
  database is away they wait in memory, with one `usage.flush_failed` a minute.
- **Writes** answer the 503 of their module, as in an outage. So do the
  enforcement and sanction reads that lock their rows.
- **Which reads it may answer** is in `backend/cmd/api/testdata/split_reads.json`,
  the one list for the edge and the tests. `TestAnAPIBesideAStandby` asks a
  primary and a real standby for every example and compares status, cache headers
  and body; `TestEverySplitReadHasAnExample` fails when a new public read falls
  under a split path without an example. The weather alerts have no comparison:
  they come from an outside service and not from the database.

## Compatibility and cache safety

No silent enum rename or unit/amount reinterpretation in v1. Additive fields are allowed only after tolerant-reader tests; new mandatory write fields or changed semantics require a compatible rollout or v2. Capture the previous OpenAPI and run breaking-change checks. Domain values and language-neutral fixtures are reviewed together. Unknown future confidence values must display cautiously in the future client.

Cache allowlist is method+route+public response class. Strip authorization/cookies from public-read caching only after confirming responses are invariant to those headers; preferably reject auth on cacheable routes as unnecessary. No cache of errors containing owner data. Purge on moderation and bound TTL to expiration; CDN outage uses the origin, not a disabled-security shortcut.
