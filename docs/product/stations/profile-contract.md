# Station profile contract freeze

Items marked `[OPEN]` are explicitly unresolved and block their owning task — never silently defaulted. No `OWNER` role exists anywhere in this scope.

## Claim ceremony bounds

- Challenge: 256-bit server entropy per declaration; exact declaration
  binds station UUID, full operating CNPJ/revision, claim + account
  reference, requested scopes, purpose, policy version, server
  issued/expiry times. TTL 30 minutes; max 5 proof attempts per claim;
  one active declaration per claim, held by a unique index (reissue
  versions and invalidates earlier unused challenges in one transaction,
  and a claim without an active one goes on with the next version); max 3
  open claims per account. The limits of an account hold however many
  requests arrive at once, and a repeated request gets its stored answer
  also at the limit.
- Declaration template fields (exact, in this order): `station_id`,
  `operator_cnpj`, `operator_revision`, `claim_id`, `account_ref`,
  `scopes[]`, `purpose`, `policy_version`, `challenge`,
  `issued_at`, `expires_at`. Consent text states the station, role,
  scopes and the 24 h photo cap; signing it authorizes verification
  checks, not data sale or marketing.
- Proof intake: PDF only (`application/pdf` by magic bytes), ≤ 5 MB,
  no encryption, scripts, attached files, dynamic or sent forms, started
  programs or embedded media, however the PDF name is written; original
  bytes preserved verbatim (rasterization/compression destroys evidence
  and is refused). The check reads names without opening the document and
  does not see inside compressed objects, so an accepted document is still
  untrusted content for its reviewer. A delivery is confirmed only while
  its bytes are stored; otherwise the sender is asked to send it again.
  Never request private keys, passwords, PFX/P12 or remote signing
  credentials.
- Signature check: the certificate chain must allow client authentication
  or e-mail protection, or limit no purpose, and the signer and every
  issuer below the root must be known as not revoked; an unknown answer
  counts as an attempt and never approves. The result and the end of the
  declaration are stored together.

## Roles, scopes and authentication

- Roles: `administrator` {`profile.edit`, `reply.official`,
  `invite.propose`, `revoke.request`}, `manager` (accepted subset of
  the above, never broader than the mandate). No generic `OWNER`, no
  moderator powers, no community privilege.
- Sensitive writes (claim/proof/admin/transfer) require a fresh
  session (access token issued < 15 min ago) plus existing
  contributor-key proof. Hardware attestation: deferred explicitly
  (no client-side role flags ever decide).
- Invitations: scoped, 7-day expiry, recipient account/key acceptance;
  transfer needs recipient-bound proof + fresh confirmations + review.

## Business fields

- Editable: `opening_hours` (structured), `services[]` (closed enum:
  fuel, convenience, carwash, tire-service, oil-change, restaurant,
  atm, restroom, wifi, parking), `phone`, `website`, `description`
  (≤ 280 Unicode scalars). `website` is a complete `https` address with a
  host and no user name; it, `phone` and `opening_hours` hold no control
  or reading-direction characters. No gallery, no sponsored ranking, no price
  authority; canonical name/address/location/operator edits route to
  Directory review; official replies reuse 280-scalar feedback rules
  with current-grant checks.

## Retention, backup and privacy

- Every document, whatever kind its sender declares: 24 h, all copies.
  One account keeps at most 6 at a time. The sender reads kind, size, time
  received and outcome, never the content or the file name. The decision and the digest
  stay as audit. An expired challenge that no document used is erased 24 h
  later; its version stays, so the next one goes on from it. Backups inherit retention and purge expired proof
  before restore; restore replays deletion/revocation ledgers first.
- Public DTOs/logs/jobs/fixtures carry: badge state, business fields,
  at-time reply attribution. Never: CPF, private documents, keys,
  account/provider identity, contributor GPS, access URLs.
- Account deletion revokes its grants first (background cleanup
  after); other representatives' documents never enter an owner's
  export; station/community history survives.

## States and transitions (wire-frozen)

- Claims: `DRAFT`, `AWAITING_PROOF`, `CHECKING`, `NEEDS_INFORMATION`,
  `IN_REVIEW`, `APPROVED`, `DENIED`, `CANCELLED`, `EXPIRED`. Terminal:
  approved/denied/cancelled/expired (appeal opens a linked new
  claim). Source/verifier failure stays pending with a safe reason.
- Audit: a reviewer's decision is in the audit of the back office. A request,
  its cancellation, a received document and the end of a grant with its
  account write one append-only event (`station_claim_events`) in the same
  transaction, with the actor, the target and a closed reason, and no content
  of the document. An event lives as long as its request.
- Grants: `ACTIVE`, `SUSPENDED`, `REVOKED`, `EXPIRED` with query-time
  validity/account/operator checks; suspension/restoration need fresh
  audited decisions; jobs/replays/offline commands never restore
  expired or revoked scope.

## Explicitly open (blocking, not defaulted)

- `[OPEN/P31-T01]` automatic signature verifier (maintained tool or
  contracted adapter) after access/license/security verification; gov.br
  signing-API eligibility for this private app; VALIDAR automation
  suitability (public interface is not assumed to be an app API). Until then
  a person verifies and decides in the [backoffice](../backoffice.md)
  (BO-30..BO-38).
- `[OPEN/P31-T02]` Receita/QSA access path and corporate-act
  retrieval procedure; joint-signature and matrix/filial rules
  source; ANP Consulta Posto Web automation rights.
- `[OPEN/P31]` review staffing/coverage and impersonation-triage
  capacity evidence (objective: 24 h triage, measured later).
- `[OPEN/P30-T02]` moderation claim target/command enum extension
  (designed in schema task, not invented as strings).

## Source/provider decisions

- No new service/broker/tenant DB; Go monolith + `stationprofile`
  module + PostgreSQL/PostGIS + existing jobs. No dependency is added
  by this freeze; the verifier decision above carries its own
  license/security review in P31-T01.
