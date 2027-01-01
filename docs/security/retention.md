# Retention operations

Schedules, metrics and per-category behavior for the inventory
periods in [SECURITY_PRIVACY](security-privacy.md) and the
draft [privacy notice](privacy-notice.md). Values are
initial minimization choices pending pilot review, not statutory
periods.

## Schedules

| Schedule | Kind | Cadence | Covers |
|---|---|---|---|
| `evidence-sweep-every-minute` | `evidence-sweep` | Every minute | Every app-owned copy 24 h from first receipt (P15-T04; case extensions no longer extend photo bytes), documents of station requests, orphan/stuck sessions, 90 d hash purge |
| `privacy-retention-daily` | `privacy-retention` | Daily | Challenges, identity idempotency windows, closed moderation cases (12 mo after the closing), records of repeated photos and the photo code in upload records (12 mo after the first submission), expired export bytes (contributor and account exports; account export rows after 30 d), alert inbox items (30 d), ledger horizon (35 d), expired sessions and consumed sign-in nonces (7 d), history of erased identities (35 d), stored answers of backoffice commands (24 h after the session expired), observation-age metric |
| `account-erasure-every-minute` | `account-erasure-reconcile` | Every minute | Resumes account deletion (including offline feedback receipts) and purges expired email code verifiers (24 h after expiry) and recovery audit rows (180 d) in separate oldest-first batches |
| `account-provider-revoke-every-minute` | `account-provider-revoke` | Every minute | Revokes deleted accounts' sealed Sign in with Apple refresh tokens at Apple (≤20 per run); each row is deleted on acceptance or 30 days after deletion even if Apple never accepts (backoff 1 min doubling to 1 h) |

All enqueue through the durable job queue with dedupe keys; poison
jobs cap retries then park for audited replay. There is no manual
purge procedure: ad-hoc SQL deletes outside these jobs are findings,
not operations.

## Photo intake limits

Intake is bounded by three separate limits, so photos that only wait for their
scheduled deletion never stop new ones:

| Limit | Value | Counts |
|---|---|---|
| Stored photos | `ANPFUEL_EVIDENCE_MAX_PENDING_PHOTOS`: 0 closes intake, 1–2000 mean 2000, at most 3840 | Sessions whose original or sanitized copy may still exist (at most 3 MiB per copy, about 6 GB at 2000) |
| Photos in progress | 256 | Transfers under way, received photos waiting for their completion (10 min) and their running verifications (1 h) |
| One contributor | 20 places, never more than a quarter of the stored-photo limit | Open reservations plus stored photos; the daily allowance of 10 reservations also applies |

A reservation takes no shared place until its first byte is admitted, and one
that never starts a transfer closes without a storage call. The maximum of 3840
is what 32 deletions a minute remove within the two hours before the deadline.
Small configured values count as 2000 because a release never changes the
environment of a running deployment.

One API process reads 32 transfers at once (at most 96 MiB) and hashes and
stores 4 of them at a time, so phones with a weak signal do not stop the others.
An upload waits up to two seconds for a reading place before
`503 evidence.overloaded`. A transfer ends within 20 s and its answer leaves
within 25 s, before the 30 s lease lets a retry claim the same session.

A received photo is verified in the background with five attempts over 45
minutes (after 1, 4, 10 and 30 minutes), so a storage outage of half an hour
does not lose it. A photo that no attempt could verify expires and is deleted
like any other copy.

Cleanup starts 22 h after reception and runs every minute. New photos stop
(`503 evidence.enforcement-unhealthy`) when a copy is still there at 22 h
15 min, when the last pass failed, or when no pass succeeded for three minutes.
A running pass keeps the answer of the healthy pass before it. The 24 h promise
and its audit do not depend on these limits.

## History of erased identities

Which account used which contributor identity is kept while the identity lives,
whatever its age. The account export needs it: without it a later holder of the
identity would receive the prices of an earlier one (B-BR-EXP-08). It must never
be purged by age.

`erased-identities` and `account-erasure-requests`, in the daily job, end it 35
days (one backup horizon) after the erasure:

- An identity is due when every deletion request for it is complete and the last
  one ended more than 35 days ago. A failed, open or recent one keeps everything.
- Its binding history, its cloud devices and its completed erasure intents are
  deleted. A cloud device names the account and the identity that synced, and no
  request can use it once the keys of the identity are revoked. Then its
  deletion requests lose the identity, the attribution token and the submission
  ID, which names the account; the receipt itself stays under its own ID.
- Not covered: when a member enrolled a phone in an organization, the command
  receipt names the account and the key of the phone. It is immutable and stays
  as the accountability record of that organization (B-BR-EMP-170, EDR-123).
- The request of an account deletion goes 35 days after it was completed, once no
  intent of it is left. The daily survivor count reports
  `completed_since_rule` only while the request is kept.

The rules start on the date in `accountRetentionSince`
([`account_retention.go`](../../backend/cmd/worker/account_retention.go)), which
must be later than the release that brings them. An erasure completed before it is
left as it is: cleaning it needs the owner's confirmation. Expired sessions leave
from that date on, and with them the way back to
[an earlier release](../operations/rollback.md#until-when).

## Powered-off devices (frozen limitation, M05)

A powered-off device cannot run its cleanup job: transient copies
delete at the next launch/resume/read after their 24 h lifetime,
and server-side expiry denies every other access regardless. Never
promise remote physical deletion while a device is offline; restore
traffic gates on retention first (see [recovery](../operations/recovery.md)), and
the app discloses this limitation in its notice instead of hiding
it behind a sync spinner.

## Reading the metrics

Each `privacy-retention` run logs one structured line:

```text
retention sweep generated_at=... challenges/purged=12 challenges/oldest_overdue=... ...
```

- `*/purged`: rows cleared per category this run.
- `*/oldest_overdue`: oldest instant that was past its period before
  purging (empty when nothing was due). A non-empty value that never
  shrinks across runs means the purge is not keeping up: investigate
  the category before widening batches.

The account job reports `account-email-codes/purged`,
`account-recovery-audit/purged` and `account-recovery-audit/oldest_overdue`.
The audit timestamp describes the oldest row still overdue after the batch.
A consistently full code-verifier batch indicates a backlog. Logs carry
counts, timestamps and failure flags without account or address identifiers.

## Per-category behavior

- [Offline station feedback receipts](../product/community/feedback-delivery.md)
  prevent a delayed retry from duplicating a write. The account erasure
  worker removes up to 32 receipts for that account per feedback batch.
  A full batch requests another pass. The daily sweep leaves them intact.
- Challenges/identity idempotency: strictly-expired rows only (`expires_at`
  equality stays); 500-row batches, oldest first; totals plus oldest
  reported.
- Rate windows (`identity-rate-windows`): every expired per-client or
  per-fingerprint quota window is deleted by the same job. A check only
  replaces its own subject's window, so windows of clients that never return
  (account creation, email codes, invitation codes, device registration)
  would otherwise accumulate one row per address and operation.
- Company web sessions (`company-web-sessions`): the existing daily job
  removes revoked, idle-expired (30 min), absolute-expired (at most 8 h),
  inactive-account and revoked/expired-family credentials in 500-row batches
  using `SKIP LOCKED`. Reads deny them immediately, including equality at
  expiry. Metrics report the oldest overdue instant before deletion. Cleanup
  runs even when `ANPFUEL_ENTERPRISE_ENABLED=false`; a temporary backward
  clock jump denies use without deleting otherwise unexpired credentials.
  Account/family deletion also cascades. Login prunes that account's invalid
  rows before enforcing its separate ten-company-session limit.
- Driver licence data of a company (`company-driver-licences`): the daily job
  deletes the categories and the last valid day 90 days after the last
  membership of the person ended (BR-IDN-040, B-BR-EMP-693). Reads stop showing
  them at that instant. Somebody who never had an access keeps them, also when
  an invitation ended unused. Merged records count as one person. A legal hold on
  the person, or one without an exact target, keeps them, and the database
  refuses to delete any other profile.
- Account email code verifiers: purge up to 500 per minute after the
  10-minute verification lifetime and 24-hour purge grace.
- Account recovery audit: purge up to 500 rows per minute, oldest first,
  after 180 days. A row stores only an ID, account ID, action and timestamp.
  Account deletion clears the name and recovery address in its transaction.
  The recovery audit ages out at its own cutoff. At the maximum configured
  email issuance rate of 2,000 codes per hour, minute batches have capacity
  for 30,000 audit rows per hour.
- Sessions (`account-sessions`): families that expired without being revoked
  leave 7 days after their 30-day ceiling, with their refresh history, from
  the start date below on. A revoked family, which includes every family of a
  deleted account, stays: its row is what tells an app that still holds it to
  end the session for good. A family that a cloud device names stays with the
  device.
- Sign-in nonces (`account-oidc-nonces`): 7 days after their use.
- **B-BR-ADM-12 — Answers of backoffice commands** (`admin-command-answers`).
  For the replayable mutations of [ADM-12](../product/admin-tiers.md),
  `admin_idempotency`
  keeps the answer of each command, so that a repeated request does not run
  twice. An interrupted transaction leaves no answer. Within the same session,
  changing the command or request under a used key conflicts. Only that session
  can replay its answer, so the row leaves 24
  hours after that session expired, 500 per batch, oldest first. The sessions and
  the audit stay.
- Documents of station requests: private PDFs under `claims/`, deleted 24 h
  after they arrive or as soon as the account is deleted (B-BR-BO-38). The
  record keeps the digest and the decision, never the bytes. A document that
  cannot be deleted fails the storage sweep.
- Incidents of the [active defence](active-defense.md): the worker removes them
  every hour, 180 days after they closed. Orders leave after 7 days, the state
  of a stopped process after 1 day (30 days for the last one of a server, so that
  its silence is seen), and the daily spending per AI provider after
  400 days. None of these rows holds an address, an account or a text.
- Repeated photos (`photo-registry`): `evidence_final_outputs` keeps the SHA-256
  of each valid photo and the session that sent it first. The same bytes from
  another session are refused while that record exists (B-BR-C03): after the 24 h
  of the first copy, after the 90 d of the perceptual hash and after an account
  erasure. The daily job removes the record 12 calendar months, in UTC, after the
  first submission (`created_at`, which no retry moves), and from then on the same
  bytes are a new photo. Only a record in state `PURGED` with its deletion date
  leaves, and only after its row in `evidence_objects`: the 90-day purge and the
  review of a coins visit read both. A record whose bytes are being verified at
  that moment waits for the next day. Coins visits, their ledger and the panel
  answer the same without the record. 500 per batch and at most 100 batches a
  day.
- Code in the upload record (`photo-claims`): `evidence_sessions` keeps the
  SHA-256 that its own upload is checked against. It is cleared, and the row
  stays, with the registry record of the same bytes or 12 calendar months after
  the upload was reserved, whichever comes first. A repeated or refused photo has
  no record of its own, so the second limit covers it. An upload still open or
  being verified keeps its code until it ends. A replay of a request whose code
  left is refused as a conflict.
- Moderation closed cases: only `RESOLVED`/`REJECTED`, 12 months after the
  closing, whatever the date of the opening. A closed case takes no further
  action, so the instant of its last action is the closing; a closed case
  without any recorded action counts from its opening. A case and its audit
  rows go in one transaction, and a case in use waits for the next day; open
  and triaged cases are never touched.
- Driver photo reports leave with their closed case, at the same 12 months
  after the closing.
  The digest of an image moderation removed stays until its account is
  deleted, so the same account cannot publish it again. Account deletion
  erases both the digests and the reports the account filed.
- Station comments (`feedback_comments`): a comment that its author deletes
  leaves public reads and keeps its text for moderation. The erasure of the
  account removes the text of all its comments, and only the deleted mark stays
  (B-BR-F07). The rule covers erasures from migration 000475 on.
- Alert inbox items (`alert-inbox`): removed 30 days after they were created
  (B-BR-PR34), 500 per batch and at most 100 batches a day, also with alert
  evaluation off. A delivered community item whose amount still stands is kept
  unlisted until it no longer does. Saved alert rules stay until the person
  deletes them or the account.
- Export bytes: only `READY` rows past the 24 h window; receipts stay
  for audit.
- Ledger: only rows older than 35 days (no daily copy needs them, and the
  receipts cover an older dump of before a release); restores replay present
  rows before traffic (see [recovery.md](../operations/recovery.md)).
- Observations: metric only (`community-observations` reports the
  oldest fact, purges zero). The 24-month purge needs an
  FK-consistent cascade design across votes/decisions/projections;
  until that ADR lands, the metric keeps the horizon visible and no
  job deletes history.
- Rate windows self-clean on quota check; exact GPS/OCR have no
  long-lived store in v1 (derived-then-deleted by construction).

## Failure handling

A failing category fails its job after all categories ran, so one
stuck category cannot hide the others' metrics; completed categories
converge and the next tick resumes. The account job attempts erasure and
both retention batches independently and reports a failure after all three
operations return. A deletion that does not end is tried again after a minute
and the same run goes on to the next one due. Each attempt runs every part of
the account (quality reports, station comments and ratings, forum, blocks and
reports, station requests, suggestions and corrections, notifications, ledger,
alerts, cloud snapshots) and draws one of the identities it still has to erase. A part that
fails, or that needs more attempts, holds neither the others nor the identity,
and inside an identity a failed scope leaves the independent ones to run. The
deletion ends when all of them have. Never reduce thresholds, add skips or
suppress errors to green a sweep: fix the cause and rerun.
