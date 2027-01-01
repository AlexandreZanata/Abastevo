# Backend privacy notice

engineering draft, not a declaration of legal compliance. Review lawful bases, contact details, processor contracts and international transfers with the responsible operator before any pilot. The [LGPD text](https://www.planalto.gov.br/ccivil_03/_ato2015-2018/2018/lei/l13709.htm) is the legal reference. Contact process and regulatory response deadlines are set by legal review before pilot, not by engineering.

Anonymous installation keys and photographs can still constitute personal
data. The account inventory below covers public names, verification and
recovery email, and provider identifiers. See the [public privacy
policy](privacy-policy.md) for the wider Android inventory.

## Your rights

- Access: request an export of your ownership history; you receive a
  bounded archive within a 24 h download window.
- Deletion: request erasure; writes revoke immediately, links and
  payload purge scope by scope, and you keep an auditable receipt.
  A scope that fails is retried without holding the independent ones.
  Price facts stay for history with anonymized references (never as
  your data). Backed-up copies age out with the encrypted backup
  horizon (35 days max); notices explain this delay accurately.
- After your photo expires: the bytes are gone from storage (backups
  leave them out; database backups carry keys and hashes only),
  while the price fact you supported stays as history with an
  anonymized reference. The perceptual hash ages out at 90 days. The
  SHA-256 that refuses the same file again ends 12 months after the file
  was first sent, in the registry and in the upload record. This also
  holds after the erasure of the account. An expired photo is
  never advertised as still available for audit; reviewers see the
  retained fact with its confidence explanation instead.
- A powered-off device cannot run its cleanup job: on-device
  transient copies delete at the next launch/resume/read after the
  24 h lifetime, and expiry is enforced server-side regardless, so
  offline devices never extend what anyone else can access.
- Losing your device key loses the anonymous identity: data cannot be
  disclosed from unverifiable claims. A support procedure may help
  with alternate evidence, without disclosing unrelated data.

## Inventory: purpose, retention, access, deletion

| Data | Purpose | Retention | Access | Deletion |
|---|---|---|---|---|
| Contributor ID + public keys | Authentication, abuse control | Active lifetime, then rights-request processing | Restricted API/trust operators | Revoke keys, mark deleted, clear attribution token (erasure); no public browsing |
| Attribution token | Link owner rows without exposing identity | Same as contributor | Owning modules only | Cleared on erasure; facts unlink to opaque refs |
| Exact GPS/fix, OCR claims | Short-lived proximity derivation | Deleted after derivation, hard cap 24 h | Worker only | Immediate post-derivation delete (no long-lived store in v1) |
| Quarantine photo | Decoding/verification only | Deleted after sanitization, hard cap 24 h | Worker only | Retention sweeper (`evidence-sweep-every-minute`) |
| Sanitized evidence | Private review and, with separate versioned permission plus a per-photo selection, eligibility for [private OCR evaluation](media-location-policy.md#private-ocr-evaluation) | Every copy 24 h from first receipt (P15); reviews never extend it | Restricted moderation via 60 s audited download, denied at the deadline even before cleanup | Sweeper; erasure purges immediately |
| Perceptual hashes | Duplicate detection | 90 days, also after erasure | Restricted trust role | Sweeper |
| Risk codes and bands of a price | Review of suspicious prices | Same as the observation | Restricted trust role | None of their own |
| SHA-256 of a sent photo | Refuse the same file again, also after its copy was deleted; link the upload to its copy | 12 months after the first submission, in the output registry (and so the refusal) and in the upload record | Restricted trust role | Daily retention removes the registry record and clears the upload record. After erasure the opaque ref beside it names nobody |
| Observation facts (product/price/condition/provenance) | Product history | 24 months initially, then anonymization review | Public (source-separated, no identities) | Unlinked on erasure; timed purge needs FK-consistent cascade design (metrics visible, enforcement follows) |
| Confirmations/disputes | Independent support/reporting | Same as observations | Owner history private; aggregates public | Reporter refs unlinked per row on erasure; an unlinked confirmation supports no price any more |
| Helpful/not helpful votes | Show how useful a contribution was | Same as observations | Own vote private; counts public | Withdrawn and unlinked per row on erasure, the counts rebuilt with it |
| Trust verdicts | Reliability from reviewed outcomes | Current view rebuildable; decisions under review | Restricted operators | Current dropped, history unlinked on erasure; a block stays on the opaque ref of the unlinked prices, so they weigh nothing |
| Moderation cases/actions | Accountability | While open; 12 months after the closing, initially | Restricted operators | Daily retention removes a closed case together with its audit rows |
| Upload sessions/intents | Quota, idempotency, verification | 24 h idle/stuck expiry | Owner status only | Sweeper; erasure expires immediately |
| Challenges/nonces | Proof of possession, replay defense | Until expiry (5 min) | Server only | Retention sweeper (`privacy-retention-daily`) |
| Identity idempotency windows | Safe mobile retries | 7 days | Server only | Retention sweeper |
| [Offline station feedback receipts](../product/community/feedback-delivery.md) when enabled | Prevent duplicate comments, votes and reports after a lost acknowledgement | Until account erasure, subject to backup retention | Server only. Two digests, owner and optional created comment ID. Excluded from user archives | Account erasure worker |
| IP digests/quota windows | Abuse/cost bounding | ≤24 h rotating digest | Server only | Self-clean on check; provider edge retention configured consistently |
| [Mercado allowance](../product/market-subscription.md) | Count distinct analyses and bound bursts | One row per account, up to ten query digests. Replaced on the next analysis after a UTC month change | Server only, owner sees the balance | Account deletion clears usage |
| Mercado orders, Stripe customer reference and payment evidence | Serve, reconcile and cancel a paid plan | Financial records survive account closure. The billing tables retain identifiers and digests, not card details or raw webhooks | Server only, owner sees plan status and the hosted Stripe portal | End renewal before closing the account. Financial retention is separate from analysis usage |
| Public name, legacy alias | Author attribution on comments and the forum | While the account lives | Public | Clear profile name when the account is deleted, with content erasure handled by its owning module |
| Recovery email hash and masked hint | Verify control of address and recover access | Until replaced or the account is deleted | Server hash lookup and owner-only hint | Unbind and remove on replacement or deletion |
| SMTP message address and verification code | Deliver the account's verification or recovery message | Code valid for 10 minutes; delivery retention governed by the mail provider | SMTP provider and recipient | Verifier purged by the account job at the 24-hour expiry grace cutoff; no message payload retained by Abastevo |
| Google issuer and subject | Sign-in and explicit account linking | While linked | Account backend | Unlink/delete; verified authoritative email follows the recovery-address row |
| Recovery and recovery-email audit | Account security and accountability | 180 days | Restricted backend operations | Minute account sweeper; only ID, account ID, action and timestamp |
| Sessions: salted token hashes and times | Keep the person signed in | 30 days, then 7 days; a revoked one, or one that a cloud device names, has no fixed period | Server only | Daily retention; the deletion of the account revokes them |
| Optional [chat connection](../product/chat-connect.md): client, scope, session proof, grant and receipt digests, requested state, fuel, monthly litres or, for a fleet, distance per trip, trips per month and average fuel economy, estimate and decision | Share a weekly ANP sample, optionally prepare a budget and report its status | Volatile server state, usable for at most ten minutes from login. Expired entries are swept on use. The account session follows its own rule above. | The registered client sees only results within its grant. Only the owner can decide and download. The connector audit records event types and outcomes only. | Revoking the connection drops its grant and pending work. An inactive account fails the next check. Restart clears process memory. Copies held by a provider or downloaded by the user remain outside this control. |
| Consumed sign-in nonces (Google, Apple) | Refuse a sign-in token used before | 7 days after use | Server only | Daily retention |
| Which account used which contributor identity, and when; the phones that synced | Keep the prices of an earlier holder out of a later holder's export; let only a registered phone sync | While the identity lives; 35 days after its erasure. An erasure completed before the [start date of this rule](retention.md#history-of-erased-identities) keeps it. The 35 days do not run while a deletion request for the identity is open or failed. The receipt of a phone enrolled in an organization stays in the records of that organization | Account export of that account; restricted operators | Daily retention, 35 days after the identity is erased; none for the records of an organization |
| Account deletion queue and deletion receipts | Finish and prove the deletion | 35 days after it is complete; then only the receipt, naming nobody | Restricted operators | Daily retention |
| Station suggestions and corrections: proposal, note, evidence reference | Improve the station catalog | While the account lives | Owner and reviewers; an accepted fact is public without its author | With the account: open ones close, note, evidence reference and what was not accepted are emptied, and the account is taken off |
| Sign in with Apple grant (sealed refresh token) | Revoke the app's Apple authorization when the account is deleted (App Store 5.1.1(v)) | While the account lives; after deletion until Apple accepts the revocation, at most 30 days | Server only; AES-256-GCM, key outside the database | Moved to the revocation queue with the deletion; row deleted on revocation or at 30 days |
| Abastevo Coins membership, balance and ledger ([program](../product/community/coins.md)) | Run the program the driver joined | While the account lives, also after leaving | Owner; `coins.manage` reads the balance, counts and suspension of one account | Erased by the deletion transaction (`coin_erase_deleted_owner`, `premium_coin_erase_deleted_owner`) |
| Coins installation digest (SHA-256 of a random identifier) | One account per installation | While the account lives | Server only; never exported | Erased with the account |
| Coins visit: station, receipt, band, coins, reason, review | Pay, review and explain a visit | Station and receipt 90 days; the rest while the account lives | Owner (without review reasons); `coins.review` for a waiting visit | `coins-sweep-every-minute` forgets station and receipt; erased with the account |
| Location with the photo receipt of a joined driver | Near the station or not | Memory of one request; only the band stays, 24 h on the receipt | Server only | Nothing to delete: never stored or logged |
| Coins review audit | Accountability of the team | With the admin audit | `audit.read` | A decision names the visit and the reviewer, never the station or the account; a suspension names the account ID |
| Address of a connection, inside the [active defence](active-defense.md) (off by default) | Notice hostile use and slow it down for a limited time | Memory of the API: one hour of counts; some hours more after an incident with that connection, or a measure on it, ends. Lost at a restart, and when the defence is turned off | A command on the server, for the owner | Nothing to delete: never stored or logged |
| Incident of the active defence: rule, counts, times, state of Brazil suggested by the address, a random name for each connection | Protect the service and explain what happened | 180 days after it closes | Owner only; an AI provider, when the owner turns one on, receives only counts, times and states | Hourly removal by the worker |
| Help report: category, subject, messages, state and dates ([rules](../product/helpdesk.md)) | Answer the problem the person reports | While open; 12 months after it closes | Owner; `helpdesk.read` sees it with the public name, `helpdesk.reply` answers | `helpdesk-sweep-every-five-minutes`; removed with the account. In the account export |
| Help report diagnostics: app version, system version, device model (app only, shown before sending) | Diagnose the problem | With the report | Same as the report | With the report |
| Help report attachments: screenshots, pictures, screen recordings. They may show anything that was on screen; a recording from the phone's recorder may have sound | Show the problem | 30 days after the report closes, 180 days at most; one never used in a message 24 h; left out of backups and of the second server's file copy | Owner through a 5-minute link; support through the audited admin route | Sweeper and purge queue; removed with the account. Not in the account export |
| Help computer code and session (SHA-256 only) | Follow a report on a computer | Code 10 minutes, one use; session 1 hour | Server only; reaches help reports and nothing else | Sweeper; suspension, deletion or signing out everywhere |
| Help reply notice (report number and subject) | Tell the person about an answer | 30 days | Account session only | Notification expiry, account erasure |
| Help support audit | Accountability of the team | With the admin audit | `audit.read` | Identifiers and states, never the message text or a file |
| Second factor of a backoffice person, off by default ([rules](../product/backoffice.md#second-factor-optional-one-time-code)): sealed secret, SHA-256 of the recovery codes, times of refused codes | Protect the login of the team | Until the person disables it, an operator resets it or the person is removed from the team | Server only; the person sees the state and how many recovery codes are left; backups carry it sealed | At once, in those three cases; the admin audit keeps who and when, never the secret or a code |
| Operator ID and note of an [accepted survey file](../operations/anp-source-drift.md#accept-a-held-week) | Explain why a held week was published | No fixed period: append-only, with the published week | A command on the server | None; the note is for the reason, not for personal data |
| Export archives | Rights access | 24 h download window | Owner only | Bytes purged on expiry/erasure; receipts stay |
| Account data export (off by default) | Rights access for the account | 24 h download window; request rows 30 days | Account session only | Bytes purged on expiry or replacement and left out of backups; rows and bytes removed with the account |
| Saved price alert rules (stations, thresholds, schedule) | Alerts the person asked for | Until the person deletes them or the account | Account session only | Erased by the person or with the account |
| Alert inbox items | Show the alerts that matched | 30 days; a community item whose amount still stands is kept unlisted until it no longer does | Account session only | Daily retention, erasure of alerts, or with the account |
| Deletion ledger | Restore-safe replay | Backup horizon (35 days) | Restricted operators | Aged out by retention; never payload |
| Operational logs | Diagnosis | 14 days trace data; 12-month aggregates without individual labels | Operators | Rotation (no sensitive bodies/tokens/URLs ever logged) |
| Encrypted backups | Disaster recovery | 7 daily + 4 weekly (35 days max); database copies made before a release or an activation: 35 days max and the newest 20, except that the newest one stays until the next release. A server that stops being the primary makes no more copies, and [its last ones are deleted by hand](../operations/two-servers.md#planned-change-of-the-primary) | The owner only, who alone has the private half of the key and its password. The servers and one operator machine keep the files and cannot open them ([backup.md](../operations/backup.md#encryption)) | Expiry; [short-lived files and rows](../operations/backup.md#short-lived-data) are left out so short retention survives backup |

## Enforcement

Before entering a key and before approving an optional chat connection,
show the link to the [connector notice](https://abastevo.com.br/privacidade/#conexao-chat).
It accompanies the privacy policy in each published site language. Keep
this operational explanation separate from the versioned policy, terms and
their acceptance. A refusal issues no grant. A closed tab alone does not
revoke access.

- `evidence-sweep-every-minute`: quarantine/final/orphan/hash lifecycle.
- `privacy-retention-daily`: challenges, identity idempotency windows,
  closed moderation cases, records of repeated photos and their code in upload
  records, expired export bytes,
  aged-out ledger rows, expired sessions, consumed sign-in nonces and the
  history of erased identities, plus per-category overdue metrics in the
  structured log.
- `helpdesk-sweep-every-five-minutes`: closes quiet help reports and removes
  expired attachments, report text, computer codes and sessions.
- `account-erasure-every-minute`: account erasure, expired email code
  verifiers and recovery audit. Logs give counts and recovery-audit backlog
  age without account or address identifiers.
- Sweeps purge bounded oldest-first and report failures for retry after
  independent categories have run.

## Target revision pending P13/P14/P15

This remains an unapproved draft. The media rows above now reflect
the P15 forward rule (every copy 24 h, no 14/30-day exception);
the account rows cover sign-in and recovery. Other social rows still await their revision. [Account](free-account-access.md)
and [media/location](media-location-policy.md)
contracts own the remaining changes. Revise the full inventory/table
and verify enforcement before public G09/P10-T09 launch; this note
is not a claim that current jobs meet the target.
