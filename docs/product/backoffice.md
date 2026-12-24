# Backoffice: team, roles and reviews

The admin panel (`admin-web/`) serves the owner and the owner's employees. The
owner keeps the single administrative key of
[admin tiers](admin-tiers.md) §2; each employee has a personal key and only the
permissions of the roles the owner gave. Rule IDs: `B-BR-BO-*`; use cases:
`BUC-BO-*`. Public staff badges (admin tiers §5) are a different thing: they
credit an app account and open nothing here.

## 1. Permissions

The catalog is code (`admin/domain/permission.go`). A role is a named set of
these permissions that the owner creates and edits.

| Permission | Opens |
|---|---|
| `accounts.read` | [Account directory](admin-accounts.md), search and detail |
| `accounts.benefits` | Granting and revoking tiers |
| `accounts.badges` | Public staff badges |
| `contributors.read`, `contributors.manage` | Contributor queue; decisions, links and hiding |
| `forum.read`, `forum.publish`, `forum.comments` | Editorial list and [agenda](forum/contract.md) (B-BR-FOR-20); writing, scheduling and publishing; pending comments |
| `moderation.read`, `moderation.decide`, `moderation.block` | Reports and reported content; decisions; blocking a contributor |
| `claims.read`, `claims.documents`, `claims.decide`, `claims.authority` | Station requests; opening the PDFs; deciding; suspending or ending a representation |
| `companies.read`, `companies.manage`, `companies.support` | Company list and pilots waiting; approval, suspension and reactivation; support requests |
| `usage.read` | Usage funnel |
| `audit.read` | Audit |

Team management and ending every session belong to the owner and are not
permissions, so nobody can raise their own access or someone else's. The
[owner indicators](../operations/owner-overview.md) (site, store, regions,
subscriptions and service health) and the
[Pauta affiliates](pauta-affiliates.md) (commissions) are also the owner's
only.

## 2. Rules

- **BO-01** Every `/v1/admin/*` route names one permission, `any` (own session)
  or `owner` in one table. A route missing from the table refuses every
  employee. A test walks the composed router and fails on a missing route.
- **BO-02** Permissions are read from the database on every request, together
  with the session. Removing a role, suspending or removing a person takes
  effect on the next request; no token carries a permission.
- **BO-03** A mutation checks the person, the permission and the session again
  inside its own transaction, holding the person's row, so a removal that
  commits first always wins.
- **BO-04** A refused permission answers `403 admin.forbidden`, changes nothing
  and says nothing about the target.
- **BO-05** The owner invites a person by name. The answer shows a single-use
  invitation (`abv_invite_` + 43 base64url characters, 32 random bytes) once.
  It expires after 72 hours; a new invitation cancels the earlier one. A retry
  of the same command answers without the value.
- **BO-06** The person exchanges the invitation for a personal key
  (`abv_staff_` + 43 characters) shown once to them only. The owner never sees
  it, so an audited action belongs to that person. The server stores SHA-256 of
  both values; the entropy makes a slow hash unnecessary.
- **BO-07** Login, limits, cookie, CSRF, idle and absolute times, network fence
  and refusals are those of ADM-03 to ADM-09, with the same answer for an
  unknown, suspended, expired or removed person.
- **BO-08** Suspending, removing or re-inviting a person ends their sessions in
  the same transaction. A person can have an end date. Removal is final and
  keeps the name for the audit.
- **BO-09** Role names are unique; a role has 1 to 32 permissions of the
  catalog. Editing uses the revision that was read; a stale one is `409`. A role
  in use can be archived, and then opens nothing.
- **BO-10** Every mutation and every opened document writes the append-only
  audit in the same transaction, with the person who acted.
- **BO-11** At most 200 people who are not removed and 50 active roles.

### Moderation

- **BO-20** The queue lists open cases, highest priority and oldest first, by
  type. The detail adds the reported content that is already public or was
  public, its state and the earlier decisions. It never shows who reported. A
  quality report is itself the case, so its private text is shown, and so is
  the note of a charging observation that waits for its review.
- **BO-21** Decisions are the operator actions of
  [the runbook](../operations/moderation-feedback.md) and run the same code:
  audit, visibility and jobs commit together. `BLOCK` needs `moderation.block`.
- **BO-22** Hiding a station comment (`INVALIDATE` on `COMMENT`) also changes
  its visibility in that transaction.
- **BO-23** A closed case never reopens; a concurrent second decision is `409`.

### Station requests

- **BO-30** The queue lists open requests to represent a station, oldest first,
  with station, registered CNPJ, role, state, number of documents and the hour
  the last one expires. Two open requests for one station are marked as
  competing.
- **BO-31** Documents need `claims.documents`. Each opening is audited before
  the first byte is sent. The answer is `application/pdf`, `no-store`,
  sandboxed and never a storage address. An expired document answers `404`. A repeated
  idempotency key shows no document: one key opens one document once.
- **BO-32** The bytes are checked against the stored SHA-256 before they are
  shown; a difference is `503`.
- **BO-33** Approval states what was checked (identity, authority and CNPJ),
  needs a document that is still available, an active account and the same
  registered CNPJ as when the request was made. The registered CNPJ is the
  active one of the official station registry. It creates one narrow grant,
  records the company as the station's operator and shows the public badge.
- **BO-34** Denial and requests for more information need a reason that the
  person who asked will read. Internal notes stay in the audit.
- **BO-35** Nobody decides a request of the app account linked to them.
- **BO-36** A representation can be suspended, reactivated or ended with a
  reason. It takes effect on the next check of the station surface. Ended is
  final. A new
  request never lifts a suspension: the suspended representation is
  reactivated or ended first.
- **BO-37** Receiving requests from the public stays behind
  `ANPFUEL_STATION_CLAIMS_ENABLED` (default off), because it starts the
  collection of personal documents. It needs private storage, a device
  signature over the whole body and a session of the same account. Editing the
  profile, official replies, prices and agreements stay closed either way.
- **BO-38** Deleting an account ends its open requests and representations and
  makes its documents due at once. The private storage sweep runs every
  minute, deletes the bytes first and then marks the record, so a failed
  deletion is tried again and no copy outlives its 24 hours by more than one
  pass. One account
  keeps at most 6 documents. When storage gives no clear answer, the record
  stays so that the sweep still deletes the bytes; the bucket rule for
  `claims/` is the second barrier.

### Companies

The page **Empresas** (`/admin/pilots/`) has the pilots that wait for approval
and the list of every company, with suspension and reactivation. It exists only
with `ANPFUEL_ENTERPRISE_ENABLED`. The rules are B-BR-EMP-648 (approval),
B-BR-EMP-69 and 70 (what a suspension stops) and B-BR-EMP-686 to 689 (the list)
of the [enterprise contract](../enterprise/contract.md); the story is
BUC-EMP-369. `GET /v1/admin/organizations?state=&name=&cursor=&limit=` needs
`companies.read`; the commands need `companies.manage`. A suspension sends no
message: the company sees the notice in its own panel, so tell the owner.

### Second factor (optional one-time code)

A person of the backoffice, the owner included, may protect their login with a
code from an authenticator application. Nobody is made to enrol. The code is
asked only of someone who confirmed an enrolment, and only while the server has
its sealing key.

- **BO-40** The feature exists only with `ANPFUEL_ADMIN_TOTP_KEY` (32 random
  bytes in base64). Without it there is no enrolment and login is exactly as in
  B-BR-BO-07, also for a person who enrolled before. A malformed key stops the
  server at start.
- **BO-41** The code is RFC 6238: SHA-1, 6 digits, 30 seconds, one step of
  clock difference each way. A time step is accepted once: the same code, or an
  older one, is refused afterwards, the confirmation code included.
- **BO-42** The secret is 20 random bytes, stored sealed with AES-256-GCM and
  bound to the person, so a row copied to another person opens nothing. It is
  shown only in the answer that starts the enrolment.
- **BO-43** An enrolment is pending until a valid code confirms it; a pending
  one is never asked at login and a new start replaces it. A confirmed one is
  replaced only after it is disabled or reset. A person acts only on their own.
  Starting asks for the person's own key again, so a session alone cannot bind
  an authenticator. A wrong one is `403 admin.key-refused`, counts against the
  login limits and starts nothing.
- **BO-44** Starting gives 10 recovery codes of 80 random bits with the secret,
  shown once, stored as SHA-256 and each usable once in place of the
  authenticator code after the confirmation. They come before activation so
  that a lost answer to the confirmation locks nobody out. A new start replaces
  them. Confirming also ends every other session of the same person in the same
  transaction, so a session opened with the key alone does not outlive it.
- **BO-45** At most 5 refused codes per person in any 15 minutes, from any
  address. Then every code, a right one included, is refused until the oldest
  of them leaves the window, except an unused recovery code, which cannot be
  guessed. Starting again does not clear the count. Disabling has its own count
  of 5, so a session alone cannot lock the person out of login. A missing code
  is not a refused one and counts nothing, and neither is a right code whose
  time step was already used: it is refused and counts nothing. Refused codes
  count against the person, not against the login limit of the address.
- **BO-46** Disabling asks for an authenticator or recovery code. It deletes
  the secret and the recovery codes.
- **BO-47** Start, confirmation, refused code, recovery code used, disabling
  and reset write the append-only audit in the same transaction, never with the
  secret or a code. A right key sent without a code at login, and a used code
  sent again, are audited once per person and address in 15 minutes.
- **BO-48** An operator with server access can reset one person, with a reason.
  The reset ends every session of that person in the same transaction.
  Removing a person deletes their second factor.

At login the code is judged only after a right key: without a code the answer
is `403 admin.code-required`, with a refused one `403 admin.code-refused`, and
no session is opened. The person's own state and changes are under
`/v1/admin/second-factor`; steps in
[the runbook](../operations/backoffice-second-factor.md).

## 3. Use cases

| ID | Actor | Flow | Key failures |
|---|---|---|---|
| BUC-BO-01 | Owner | Creates a role, invites a person, gives roles | duplicate name 409, unknown permission 400 |
| BUC-BO-02 | Employee | Exchanges the invitation, keeps the key, logs in | used or expired invitation 401, limits 429 |
| BUC-BO-03 | Owner | Suspends, returns or removes a person | their next request is 401 |
| BUC-BO-04 | Moderator | Opens a case, reads the content, decides | missing permission 403, closed case 409 |
| BUC-BO-05 | Reviewer | Opens a station request, reads the documents, decides | document without permission 403, stale CNPJ 409 |
| BUC-BO-06 | Owner | Suspends or ends a representation | already ended 409 |
| BUC-BO-08 | Anyone in the team | Starts an enrolment with their key, keeps the recovery codes, adds the secret to the authenticator, confirms with a code | wrong code refused, too many 429 |
| BUC-BO-09 | Anyone in the team | Disables their own second factor with a code | wrong code refused |
| BUC-BO-10 | Operator | Resets the second factor of a person who lost the authenticator and the recovery codes | nobody enrolled: nothing changes |
| BUC-BO-07 | Anyone in the team | Sees the pending work they may handle, on the first screen and beside the area in the menu | counts of other areas are absent |
