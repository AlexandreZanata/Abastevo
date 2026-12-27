# Free account access

## B-BR-A01…A05 / BUC-A01…A04

A01: Android users can sign in with Google or with an account key. To create a FREE key account, enter a public name and verify a recovery email with a six-digit code. Existing username-only accounts and native Apple sign-in remain supported. No purchase, card, entitlement or paid plan prerequisite. Existing free local/offline browsing and the anonymous price-contribution baseline remain available. The new station/fuel social writes require an authenticated active account.

A02: Email codes are short-lived, single-use, hashed at rest with bounded attempts/resend and atomic consume. Responses avoid account enumeration; mail adapter has deterministic local tests, rate limits and redacted failures. Codes verify control of an address for sign-up, key recovery or adding/changing a recovery email. The optional purpose and locale select only the message text, and a code opens whatever its address can open. When the address already has an account, every purpose except recovery gets a text that says so: the code also replaces the key of that account and must not be shown to anybody. Only the mailbox owner reads this; the answer to the request stays the same. The code alone never issues a session. Issuance returns the same accepted response regardless of address ownership, per-address or national throttling, or delivery failure. Only the per-client allowance, which never looks at the address, answers 429 (see Per-client admission).

A03: Google/Apple use established OIDC flows, system browser/native supported integration and PKCE where applicable. Backend verifies issuer, audience, signature/JWKS, expiry, nonce and replay; client identity flags are untrusted. Apple relay emails are supported. Do not merge accounts solely by equal email without authenticated linking proof. Provider key rotation, revoked grants, wrong-client tokens and unavailable providers get tests.

A04: Bind account to device contributor key only with fresh account reauthentication and key proof. Recovery cannot transfer another contributor's observations/reputation. Sessions are short-lived with rotating/revocable refresh families; logout, lost device, email/provider change and deletion invalidate appropriate access. Every removed binding, by unbind or by account deletion, is audited as `unbind` in the same transaction. Native secure storage stays behind ports. An explicitly confirmed public name replaces the alias in public author projections. The recovery address, its hint and provider identity are private. No tenant model.

A05: FREE access includes registration and social participation. Future paid entitlements buy explicitly validated hosted benefits and never trust. Server roles control moderation; device/app signing proof remains required by the applicable write contract. Export/erasure covers account subjects, linked keys, social revisions/votes and replicas/deletion ledger without leaking identity.

BUC-A01 signup/login, A02 link/unlink and recovery, A03 logout/revoke, A04 rights operations. Freeze additive contracts and a data inventory before implementation. Tests first: code replay/expiry/concurrent consume, token substitution, cross-account linking, stolen IDs, refresh reuse, suspension, provider outage and erasure/restore. Local provider stubs prove protocol behavior; real Google/Apple sandbox and native callback/device evidence remain phase acceptance, without production deployment.

## Public name and account key

- Sign-up validates the name and email before storage, consumes the code once,
  and under the existing key-account admission ceiling atomically creates
  an account with a random alias, the display name, the verified address
  and the key credential. It then issues a session and returns the new key
  once. Parallel sign-ups with distinct valid codes converge on one address
  owner. After proof of address control, a sign-up for an already bound
  address consumes its code and returns `account.address-linked`. A code
  already used returns `account.code-consumed`. Legacy username sign-up remains
  available for older clients. The passwordless email-consume route returns
  410 `account.email-login-retired`.
- Normalize public names to NFC, trim and collapse inner whitespace. Allow
  2–40 runes, with Unicode letters and marks, spaces, apostrophes, hyphens,
  dots and digits. Require at least two letters and allow at most four
  digits. Reject control and format characters, `@`, `/`, `:`, and any
  name containing, case-insensitively, one of the reserved words abastevo,
  admin, administrador, moderador, moderacao, moderação, suporte, anp and
  oficial. A word is a run of letters and marks, so "Suporte Abastevo" and
  "Abastevo1" are refused while "Administradora" is allowed. These bounds
  reduce impersonation of the service and accidental publication of contact
  details. The Android and iOS clients run the same rule before they request
  a sign-up code or save a name; the server stays authoritative. The server
  and both clients test against `contracts/testdata/account/public-names-v1.tsv`. The chosen
  name appears on comments and as the default editable author name on forum
  topics. Public reads fall back to the alias for older accounts and keep
  their existing deletion and suspension behavior.
- For key credentials without usernames, keep the required unique username
  hash and store SHA-256 hex of `account:<account_id>`. The colon and UUID
  put this in a separate input space from a valid legacy username. Keeping
  the column non-null lets the previous image read credentials after a
  rollback. Schema changes are additive.
- The private profile gives the public name, completeness, key and linked
  provider state, and only a masked recovery address hint. A legacy account
  can dismiss the prompt to set a name and recovery address. Google users
  confirm their public name in the client. The server never receives a
  Google display name as part of the provider assertion.

## Key recovery and recovery address

- Recovery verifies control of the currently bound email, consumes the code
  and atomically replaces the key credential (or creates it if absent),
  revokes the previous account session families, and writes a recovery audit
  entry. It issues a new session and returns the new key once. The old key
  can no longer sign in. A valid code for an unbound address returns
  `account.recovery-no-account`. Suspended accounts are refused before code
  consumption after a correct code. Wrong guesses against a suspended
  account keep the generic verdict and use the same attempt budget as other
  guesses. Deleted accounts have no bound address or public display name.
- A moderator can remove a public name ([backoffice](../product/backoffice.md),
  B-BR-BO-45). The alias shows again and the person may choose another name.
- An active session can change the public name. Adding or replacing the
  single recovery address requires a login family at most 600 seconds old
  and a valid email code. A bound address owned by another account cannot
  be attached. A replacement unbinds the old address and audits the change.
  Refresh does not restart the freshness clock. The 600-second threshold
  caps the window in which a stolen access token can establish a new
  recovery method, below the 900-second access token lifetime.
- Email is normalized and hashed for address lookup. Persist only the hash
  and the hint (the first character of the local part, `***@`, and the
  domain). Never include the address or hint in a public response. Audit
  rows contain only an ID, account ID, action and timestamp, and expire at
  180 days. Delete the stored name and recovery address in the account
  deletion transaction.

## Native Google sign-in and link

- Require the configured Google Web client ID as the native audience.
  Unconfigured native login and linking return `account.provider-unavailable`.
  If authorized Android parties are configured, require the token's `azp`
  to match one of them. Native tokens use the same raw-nonce proof and
  single-use ledger as Apple's native flow. Existing provider linking keeps
  its separate audience and nonce contract.
- Accept Google's two documented issuer spellings, `https://accounts.google.com`
  and `accounts.google.com`, and canonicalize to the HTTPS form before
  subject lookup. This admits both legitimate token forms without
  separating their subject namespaces or trusting any other issuer.
- Identify a Google account by issuer and subject. On first sign-in only,
  bind a recovery address in the same transaction if the email is
  authoritative: a verified Gmail or Googlemail address, or a Workspace
  address whose domain equals the `hd` claim. Accept boolean true and the
  string `"true"` for Google's email verification claim. Treat an
  unverified email as ineligible. If the authoritative address is already
  bound, refuse with `account.provider-email-in-use` and create nothing.
  Third-party email claims do not establish a recovery channel. No provider
  signs in to a different account by a matching email string.
- Linking a provider, native or not, requires a login family at most 600
  seconds old. It is idempotent for the already linked account and refuses
  a subject owned by another account. The account and session are checked
  again under their locks at the time of the write, so a deleted or
  suspended account and a revoked session gain no link. A captured older
  access token cannot establish a new provider link.
- Removing a provider refuses the last login method. The account stays
  locked while the methods are counted, so removals sent together are
  decided one after the other.

## Code delivery

- SMTP supports implicit TLS and mandatory STARTTLS, with TLS 1.2 or later,
  certificate verification, PLAIN authentication only after TLS and a
  10-second context-bounded exchange. Accept exactly one recipient and
  reject control characters in addresses before I/O. Messages are plain
  text, with the purpose and ten-minute validity, no links and no code in
  the subject. The default language is pt-BR and English is available.
- SMTP failures are redacted and compensate the issuance so it does not
  consume the recipient's retry budget. Logs never include names,
  addresses, codes, credentials, account keys, provider tokens or nonces.
- The global mail budget defaults to 200 codes per hour, configurable from
  20 to 2,000 via `ANPFUEL_MAIL_MAX_CODES_PER_HOUR`. The former 20/hour
  ceiling would suppress legitimate sign-ups once SMTP is live. Operators
  choose a ceiling within the provider's delivery quota to bound cost and
  outbound abuse. Per-address limits, code entropy and expiry are unchanged.

## Per-client admission

The national budgets (1,000 account creations by default and the configured
mail budget per rolling hour) are shared by everyone, and the creation routes
need no proof. Without a per-client bound one client could exhaust sign-up or
mail for the whole country every hour, and send that mail to third parties.

- Each client may make 5 account-creating requests per clock hour, shared
  by `POST /v1/accounts/keys` and `/v1/accounts/keys/signup`, 10 email code
  requests and 20 key recoveries per clock hour. Every well-formed request
  counts, whatever its outcome. Malformed bodies are refused first and cost
  nothing.
- A client is one IPv4 address or one IPv6 /64, because an IPv6 line owns
  its whole /64. Many lines and free tunnels own a /48, so all /64 networks
  of one /48 also share a second allowance four times as large. Every other
  limit per client address groups IPv6 by /64 with the same function
  (`ClientNetwork` in the identity domain).
- The allowance is spent before any account work: before key generation,
  code consumption, the per-address checks and the national budgets. A
  refused request therefore consumes nothing from the national budgets,
  and a refused sign-up keeps its code usable.
- A refusal answers 429 `account.client-rate-limited` with `Retry-After`
  set to the seconds left in the client's window. It depends on the client
  only, so code requests keep the identical 202 for every address and no
  registration oracle appears. If the allowance cannot be checked the
  request fails closed with 503 `account.unavailable`.
- Why these numbers: ten codes cover one person's full per-address resend
  budget (5) plus a recovery. Five creations cover a household or a carrier
  NAT address at launch volume. The client window is a clock hour while the
  national budgets roll, so around a full hour one client counts twice.
  Draining the default mail budget therefore takes at least 10 IPv4
  addresses or 3 IPv6 /48 networks, and the creation budget 100 addresses or
  25 networks. This makes the attack visible and expensive, not impossible.
  Values change only with a new threat analysis
  (`MaxKeyAccountsPerClientPerHour`, `MaxCodesPerClientPerHour`,
  `MaxRecoveriesPerClientPerHour` in the account policy).
- The creation budget is a ceiling on harm, not a target: at 1,000 an hour a
  coordinated flood stores about 24,000 small rows a day, while real people
  of a campaign still sign up. The former 100 closed sign-up for everybody at
  the hundredth person. `ANPFUEL_ACCOUNT_MAX_CREATIONS_PER_HOUR` accepts 100
  to 10,000 and any other value stops the start. First sign-in with a
  provider does not use this budget.
- Every refusal by a national budget is a warning `account.budget_refused`
  and adds to `account_budget_refusals_total{budget="accounts"|"email_codes"}`
  on the private metrics listener. The person reads only "try later", or the
  usual 202 for a code, so alert on any increase.
- Sign-up, recovery and adding a recovery email go one after the other for one
  address. A request waits up to 3 s without holding a database connection,
  because the API has few and other people need them. Then it answers 503
  `account.unavailable`; no attempt is counted and the code stays valid.
- When the database refuses a statement, cannot be reached or is too slow, every
  account route answers 503 `account.unavailable` and never 401: a 401 says that
  the proof is wrong, and a person with a good key or session would sign in again
  during an outage. Any other failure that no rule names answers the same 503.
- The client address comes from the trusted-proxy resolver used by the
  identity quotas: forwarding headers count only from peers listed in
  `ANPFUEL_TRUSTED_PROXIES`, and only the address the trusted proxy
  appended. Storage keeps an HMAC digest under the cursor secret in the
  identity rate windows, never the address. The digest covers the allowance
  and the UTC day, so digests of two allowances or of two days cannot be
  matched.

The iOS client opens a session only with credentials issued by the account API.
The provider-link endpoint requires an existing account session with a recent
sign-in and does not issue one. Older iOS previews' locally generated Apple
sessions are refused.

Native Sign in with Apple (`POST /v1/accounts/providers/login`, P13-T05) is
an established provider flow that issues a session:

- The app generates a random raw nonce, puts its lowercase hex SHA-256 in the
  `ASAuthorizationAppleIDRequest` nonce (Apple copies it verbatim into the
  identity token's `nonce` claim) and sends the identity token plus the RAW
  nonce. The server hashes the raw nonce before comparing, so a captured
  token alone never signs in, and consumes the claim once in the shared
  nonce ledger (only the hash is stored).
- The expected audience is `ANPFUEL_APPLE_NATIVE_AUDIENCE` (the bundle ID),
  never a request field and never the link audience `anpfuel-backend`, so
  link tokens and sign-in tokens are not interchangeable. Unset answers 503
  `account.provider-unavailable`.
- Issuer plus subject is the only lookup key. A linked subject signs in to
  its account; an unknown subject creates one FREE account whose only login
  method is that link (it cannot be unlinked). Suspended accounts refuse
  with `account.account-suspended`; deletion drops the link, so a later
  sign-in mints a new account without carryover. Parallel first sign-ins
  converge on one account. Token email is stored like a linked one
  (display/relay only, never a merge key). The token and the raw nonce are
  never stored or logged.
- The response is the email-code consume shape (`account`, `session`,
  `created`). Refusals: 400 `account.bad-body` (shape, token over 4096
  bytes, nonce outside 16–128 visible ASCII characters, authorization code
  over 512 bytes or not visible ASCII), 401 `account.oidc-*` (issuer,
  audience, signature, expiry, nonce mismatch or reuse), 403/410 account
  status, 429 session budget, 503 provider unavailable or JWKS outage.
- Token revocation on deletion (App Store guideline 5.1.1(v)): the request
  may carry the native `authorization_code`. With `ANPFUEL_APPLE_TEAM_ID`,
  `ANPFUEL_APPLE_KEY_ID`, `ANPFUEL_APPLE_PRIVATE_KEY_FILE` (the `.p8` Sign
  in with Apple key) and `ANPFUEL_APPLE_GRANT_KEY_FILE` (32 random bytes)
  configured, the server redeems it at Apple's `/auth/token` (client secret:
  ES256 JWT, `iss` team, `sub` and `client_id` the native audience, `aud`
  `https://appleid.apple.com`, 5-minute lifetime), keeps the refresh token
  only sealed with AES-256-GCM bound to the grant id, and only when the
  returned identity matches the verified subject. One grant per account and
  subject; a newer sign-in replaces it. Capture is best-effort: an
  unavailable endpoint or stale code never blocks sign-in (a redacted
  warning is logged), and without the four variables the code is ignored
  and deletion has nothing to revoke. Deletion moves the account's sealed
  grants to the revocation queue in the deletion transaction (a grant saved
  concurrently with deletion is queued, never kept); the worker job
  `account-provider-revoke` calls `/auth/revoke` and deletes each row on
  acceptance, retrying with backoff and dropping the sealed token 30 days
  after deletion at the latest. The queue keeps no account, subject or
  email.

B-BR-EMP-783 and SEC04-D. A pending Android sign-out belongs to the
displayed owner. If that account changes, skip the pending send and purge,
close the prompt and reload the current session. Check the expected owner
under the auth lock before clearing credentials or revoking a session.
Continue to erase the original owner's local queue before signing out.

BUC-A04. An Android deletion confirmation belongs to the displayed account.
A change of owner or sign-out invalidates the dialog and any outstanding
wallet answer. Confirm once. Before issuing a deletion, check the expected
owner inside the same operation lock as session refresh and deletion. A
mismatch must never delete or clear the replacement account. Refreshing a
token for the same account preserves the confirmation.

For account deletion, the iOS client requires a deletion receipt with
`status: deleted` and `erasure_requested: true` before it confirms the request
and purges the local owner data. A transport failure keeps local data
available for a retry. The receipt acknowledges a recorded erasure request.

## Frozen parameters

Threat analysis behind each number; values change only with a new analysis,
never to make a failing test pass. Executable mirror:
`backend/internal/modules/account/domain/policy.go`.

- OTP (A02): 6 numeric digits, TTL 600s inclusive, 5 attempts then lock,
  resend cooldown 60s, max 5 issuances per address per hour. Guessing odds
  5/10⁶ per code; enumeration-safe identical responses for unknown
  addresses; codes stored as salted SHA-256 verifiers with constant-time
  compare, never plaintext or logs.
- Guess budget (A02): a wrong guess costs an attempt on every live code of
  the address, so five open codes give five guesses, not twenty-five. All
  codes issued in the last 6 hours share at most 30 failed checks (one
  guess against three live codes is three). A code whose mail failed keeps
  its count too, so hanging up during delivery buys no guesses. An account has
  one recovery address, so the bound is the same per account. When it is spent, right
  and wrong codes get the same `account.code-unknown` and nothing more is
  counted: a stranger can hold up email recovery for at most 6 hours after
  the last counted guess, while the account key, provider sign-in and open
  sessions keep working. Guessing without pause succeeds about 0.014 % of
  the time per day for one address.
- Per-client admission (A01/A02): 5 account-creating, 10 code and 20
  recovery requests per client (IPv4 address or IPv6 /64, four times that
  per IPv6 /48) per clock hour, spent before the national budgets of 1,000
  creations and 200 codes (defaults) per rolling hour.
- Sessions (A04): access TTL 900s, rotating refresh families, absolute
  30-day ceiling; refresh reuse revokes the whole family. A family that is
  no longer kept answers as an expired one, never as a wrong credential,
  because on that answer an app discards the account key it saved.
- Session budget (A04): at most 10 live families per account; a new login
  over the budget gets 429 `account.session-budget-exhausted`. A
  `standard` family counts until revocation or absolute expiry.
- Company web sign-in (A04): the company web app asks key login for
  `"purpose": "company_web"` and exchanges the family at
  `/v1/org-access/session/login` straight away. That family never
  refreshes (refresh answers like an invalid token) and counts toward the
  budget only while its access token is unexpired. The company exchange
  ends its access window in the same transaction, so the token works for
  one exchange and repeated web sign-ins never exhaust the budget. The
  company session keeps its own idle and absolute lifetime, and still ends
  when the family is revoked, the account is recovered or revoked, or the
  family's 30-day lifetime ends. Standard families used for the company
  exchange (Android) are not changed. Any other purpose value is a 400.
- OIDC (A03): Google's two canonicalized issuer spellings and Apple issuer
  exactly `https://appleid.apple.com`; exact audience match, and a token for
  several audiences must also name the expected one in `azp`; RS256 with a key
  of at least 2048 bits or ES256, with the key published for signatures and for
  the algorithm of the token when the key set says so; token parts in canonical
  base64url, without padding or line breaks; mandatory single-use
  nonce; 120s clock skew; JWKS cache 1h; outage/rotation refuses closed,
  never a weaker fallback. Apple relay accepted; equal-email merge refused.
  Native sign-in: raw nonce 16–128 visible ASCII characters hashed with
  SHA-256 before comparison; identity token at most 4096 bytes.
- Proof boundary: social writes require active account + live session +
  fresh device-key proof together; public reads stay anonymous.
- Inventory/retention: account row, provider links, sealed Apple grants
  (dropped ≤30d after deletion), code verifiers (purged
  ≤24h after expiry), sessions (purged by the first daily run 7d after
  absolute expiry; a revoked one, and one that a cloud device names, stays),
  consumed sign-in nonces (7d), which account used which contributor
  identity (while the identity lives; 35d after its erasure), public
  display name and masked verified address hint (cleared on
  deletion), recovery audit (180d). SMTP processes the address and code
  for delivery only. Provider-side delivery retention depends on the SMTP
  operator. Erasure cascades to keys, social
  revisions/votes and replicas via deletion ledger (P13-T04).
- Versioning: new account routes and fields are additive. The old email
  login route has an explicit retirement verdict. Legacy key sign-up and
  existing provider linking remain compatible.

## Server account data export (B-BR-EXP-01…11 / BUC-A04)

The server can produce one JSON document with the data of one account (LGPD
access right). It is off unless `ANPFUEL_ACCOUNT_EXPORT_ENABLED=true`; while
off, the routes do not exist. Before turning it on, the backup commands of both
servers must be
[updated by hand](../operations/backup.md#before-turning-the-account-export-on).
The signed contributor export of BUC-007
(`privacy_requests`) is a separate record and does not change.

- **EXP-01** Request, status and download need a live account session
  (`family_id`, `access_token`). The owner always comes from the session. A
  missing export and another account's export give the same `404`.
- **EXP-02** An account has at most one open (`REQUESTED`) export. A request
  while one is open returns it. A request open for more than one hour is
  `FAILED`: the status says so from then on, it is not built any more and it no
  longer blocks a new one.
- **EXP-03** An account can create at most 3 exports in any 24 hours (`429
  account.export-limit`, `Retry-After`). One that the server failed does not
  count; one that the person's own erasure cancelled does (EXP-06). Downloads have their own allowance.
- **EXP-04** A worker job builds the document in pages and stores it in parts.
  Memory does not grow with the size of the account.
- **EXP-05** A ready document can be downloaded for 24 hours, then `410`. A
  newer ready export removes the bytes of the older ones. The daily retention
  run removes expired bytes, fails abandoned builds and removes request rows
  older than 30 days.
- **EXP-06** Deleting the account removes its export requests and bytes in the
  same transaction. A build that is running then writes nothing more.
  Erasing all ledger data, all alerts, a whole cloud dataset or all cloud data,
  and asking for the erasure of a contributor identity, do the same to
  the documents already made in that transaction: a ready one answers `410` and
  its bytes are removed, an open one is `FAILED` and counts for EXP-03. The end
  of the identity's erasure does it again, for a document made in between. Both
  reach the account that holds the identity and, for what it asked for before it
  let the identity go, each earlier holder. This
  also happens with the switch off. A single cloud record erased stays in a
  ready copy for its 24 hours.
- **EXP-07** Every answer is `no-store`.
- **EXP-08** Sections: `profile`, `sign_in_methods`, `contributor_links`,
  `forum`, `ledger`, `cloud`, `subscription`, `alerts`, `coins`, `helpdesk`. Every query
  filters by the owner. Fields are listed one by one. A contributor identity that another
  account also held gives only the observations received since this account
  took it over: its first bind at or after the last release by another account
  (unbind or account deletion), and never earlier than one second after that
  account's last entry, because the audit holds whole seconds. Where an earlier
  holder has no recorded release, only what arrived since this account's latest
  bind is certain. Such an identity shows neither its first day nor its trust,
  and an erased one shows neither, whoever held it. The history that tells the
  holders apart therefore has no age limit while the identity is in use; it is
  removed 35 days after the identity is erased
  ([retention](retention.md#history-of-erased-identities)).
  What it sent between two holders is in nobody's document. If no other account
  ever held the identity, what it sent before the first bind counts as this
  account's.
  `coins` gives what the program keeps about the account
  ([B-BR-COIN-20](../product/community/coins.md)): the membership with the
  balance, the time each installation was first seen, the ledger and the visits
  with their location band, with no installation digest, review flag or
  reviewer. The Premium end earned with coins is in `subscription`.
  `helpdesk` gives the account's help reports and their messages; attachments
  are named in `not_included` ([B-BR-HELP-10](../product/helpdesk.md)).
- **EXP-09** Never included: passwords, keys, tokens, codes, salts, hashes,
  provider grants, push tokens, purchase tokens, key fingerprints, private
  object keys, precise location and the data of other people.
  [Station feedback receipts](../product/community/feedback-delivery.md)
  are technical retry records. Neither digest nor the optional result ID
  belongs in the archive. Station ratings and comments remain named in
  `not_included`.
- **EXP-10** Each list holds at most 20 000 entries and the document at most
  32 MiB. A list cut by a limit is named in `capped`. Data the document does
  not carry is named in `not_included` and can be asked from support.
- **EXP-11** A download is not cut by the request time limit: a write may wait
  up to 2 minutes for the client, enough to drain a full send buffer on a slow
  link, and each part is read within 10 seconds. If the bytes are removed or the account is deleted
  meanwhile, the answer ends shorter than its declared length, so it is never
  taken for a complete document.

### B-BR-EXP-12 / BUC-A04 · Request and save from the account page

The signed-in client checks the latest status without an export ID. A valid
status or the specific `account.export-not-found` reply confirms availability.
An absent route, a plain 404 or an unknown reply must never reveal a request
button. The request is explicit. A pending request can be checked again.
Failure or expiry permits a new request. A session denial requires a fresh
account session. Do not retry a write automatically.

Keep each operation, including the system file picker, bound to the account,
session family and API origin that opened the section. A changed session
invalidates the result. Check the expected length, 32 MiB limit and SHA-256
from the ready status against the response headers and actual bytes before
offering the document. No application cache, notification, analytics or logs
may contain its contents. The user chooses a destination and controls the
resulting copy. A saved document may outlive the online copy.

The public site has no signed personal account area. Keep this flow in the
native apps. The public site should direct owners to their account there when
the service launches. Do not introduce bearer links, a public file lookup or
a second sign-in flow on the landing site.

## Native iOS account data export

The account export uses the active owner, session family and API origin. It gathers the available owner-scoped cloud, subscription, ledger, community, station, privacy and other private projections in one shareable JSON document. Each paginated route uses its server cursor. When a route is unavailable, incomplete or bounded before the end of the data, the export names that section and explains the limit. Fields are allowlisted and authentication credentials, proof material and precise capture data are excluded. The existing local JSON export remains available. The native share interface only receives data after the user requests the export.

### B-BR-A04 / BUC-A04 — Returning after session cleanup

After an expired family leaves storage, access and refresh both refuse with
`account.session-expired`. Neither grants access. A client can then sign in
with its saved key, even when that is the only credential. A wrong proof for
an existing family, a revoked session and a storage error keep their distinct
verdicts. Before rolling back to an older API, exercise both checks and a
key-only sign-in against a restored database with a removed family. If the
older release fails this contract, keep the compatible API and fix forward.
