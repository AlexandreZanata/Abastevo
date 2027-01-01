# Media and location integrity policy

Current initial-policy amendment: [ADR-021](../decisions/021-community-first-contribution.md) / PRM15–PRM21 supersedes mandatory 150m/GPS contribution admission and proximity-based price confidence. Identity, media, privacy and source-integrity checks remain. Historical location evidence and optional nearby geometry retain their original scope; future mandatory proximity is PRM22 DEFERRED.

Proposed user-requested amendment, 2026-10-07: optional AI-training consent plan defines a separate minimized training derivative with no automatic TTL for explicit consenters. This exception is NOT_IMPLEMENTED. All operational copies and non-consented images keep the 24-hour rule below; a checkbox or this planning note does not activate retention.

Existing v1 media limits/14-day sanitized retention remain an implementation gap until forward changes pass their tests. This policy supersedes the older target; it does not claim deployed compliance.

## B-BR-M01…M08: all app-owned photos expire within 24 hours

M01: Audit photos, including original/quarantine/sanitized/thumbnail copies, have a single deadline: server first receipt + **24 hours**. Retries, processing, copying, disputes and downloads cannot extend it. No 14-day review or 30-day case exception. App capture cache has its own capture-time deadline of at most 24 hours; delete originals immediately after successful encoding. Keep photos out of Gallery, logs, fixtures, public CDN and independent media backups.

M02: Sample-decode using native Android/iOS codecs before allocating full camera pixels; process off the UI thread, one image at a time. Supported device formats (including JPEG/PNG/HEIF where the platform decodes them) convert to the frozen wire format; malformed, animated or unsupported inputs fail safely with a useful error. “Any photo” is not permission to run arbitrary decoders. Strip EXIF/GPS/orientation/private metadata and re-encode locally. Proposed target JPEG ≤150 KiB, hard cap ≤256 KiB, longest edge ≤1600 pixels and ≤2 megapixels, at most three bounded encoding attempts. Preserve legible pump/price text; reject unreadable results instead of silently compressing away evidence. Freeze these measured limits in P15-T01 before changing OpenAPI's current 3 MiB limit.

M03: Additional mobile working-memory hypothesis ≤32 MiB per processed image, measured on the P12 low-resource devices. Backend streams capped uploads, checks magic/dimensions before decoding, strips metadata and performs one bounded re-encode. Worker concurrency is derived from measured per-image peak RSS and a configured memory budget; never rely on content-type/client dimensions or unbounded buffers. Test oversized pixels, compression bombs, corrupt headers, alpha/orientation, interrupted uploads and parallel pressure. Local hashing/dedup is not a substitute for readable proof.

M04: Private storage only. Access expires at the deadline even if cleanup fails; signed reads last at most min(60 seconds, remaining lifetime). Schedule deletion by deadline, retry failures, alert on overdue physical objects and stop new evidence intake if enforcement is unhealthy. Provider lifecycle/versioning must be proven to cover **every copy**, not assumed to meet 24-hour granularity. A failure that leaves physical bytes past 24 hours is a policy violation and blocks release; access denial alone is not physical deletion evidence.

M07: The files are in the private storage of this project or, when the owner switches it on, in one external S3-compatible service, never split between the two. The API stays the only door: no app, web page or partner receives an address or a key of the storage; only the audited command of a restricted operator prints one address, for 60 seconds. The bucket refuses anonymous requests and keeps no older version of a deleted file. Its rules expire only the prefixes that live one day, and that is a second net: the deadline of M01 is kept by the deletions of this product. A deletion counts only when the service answers that the file is absent; any other answer, also that the bucket does not exist, is a failure. Only the received parts of a help report are removed without waiting for that answer, because a rule erases what stays. The privacy notice names the service and its country before the switch.

M05: On-device encrypted ephemeral cache, expiry checks on launch/resume/read and OS background cleanup. A powered-off device cannot run a deletion job: expiry/key-access controls and cleanup at next execution must be tested and this limitation disclosed; do not promise remote physical deletion while offline. Scope excludes photos copied independently by the user outside the app. Restore must purge expired media before traffic, with deletion-ledger replay and no deadline reset. Do not back up transient photo bytes. Existing old objects need append-only timestamp migration and purge/recovery tests before rollout.

M06: Retain only necessary price facts and minimized validation outcomes after photos expire. Separate hash/privacy retention review; no indefinite cross-user photo fingerprint store: the perceptual hash ends after 90 days and the SHA-256 that refuses repeated bytes (B-BR-C03) 12 calendar months after the first submission ([retention](retention.md#per-category-behavior)). Expired evidence cannot be advertised as still available for audit; explicit confidence/explanation rules must be tested. Rights deletion purges sooner. Freeze notice and policies before public pilot.

M08: Strong compression of stored photos is a switch, `ANPFUEL_PHOTO_STRONG_COMPRESSION`, off by default. Off, the stored bytes are exactly the sanitized ones. On, it changes only the copy that the server keeps, after every check, and only for these kinds:

| Stored copy | Longest side | JPEG quality |
|---|---|---|
| Price photo, sanitized copy (`f/`) | 1600 px | 20 |
| Driver photo (`driver-photos/`) | 512 px | 20 |
| Help report picture (`helpdesk/`) | 2048 px | 20 |

- The claimed digest, the duplicate signals, the key and the recorded pixel size of a price photo come from the photo as it was sent, and the small copy of a help report picture from its full pixels.
- It never makes a file larger, never encodes again a photo that is already within the side and as coarse, and never refuses a photo: one that it cannot make smaller is stored as sanitized.
- It never touches the bytes a phone sent (`q/`, help report parts), recordings, small copies, documents, exports or files stored before. Switching it off does not bring detail back.
- API and worker need the same value, on both servers. The sizes and qualities are constants of the code: the digest of a stored driver photo also recognizes a photo removed by moderation ([B-BR-DRIVER-PHOTO-03](../product/community/public-drivers.md)). A release from before this rule compares only the sanitized bytes: after a rollback to one, a driver photo that was removed while the switch was on can be published again.

Measured with synthetic pictures through the whole chain (first JPEG at the qualities of the app, sanitized copy, strong compression). The Go encoder stands in for the one of the phone. `compact_measure_test.go` says how to repeat it and leaves samples to judge by eye. The height is the smallest from which a program that knows the place of each digit reads at least 99 of 100, on every kind of board or page, so a person needs larger ones:

| Picture | Setting | KiB | Digits read from |
|---|---|---|---|
| Price board, 1600 px | sanitized copy | 270 | 10 px |
| | **1600 px, quality 20** | 61 | 12 px |
| | 1600 px, quality 15 | 54 | 16 px |
| | 1600 px, quality 10 | 44 | 18 px |
| | 1280 px, quality 20 | 41 | 16 px |
| | 1024 px, quality 20 | 28 | 24 px |
| Phone screen, 1080x2400 | rewritten picture | 95 | 8 px |
| | 2400 px, quality 20 | 56 | 8 px |
| | **2048 px, quality 20** | 40 | 10 px |
| | 2048 px, quality 10 | 36 | 12 px |
| | 1600 px, quality 20 | 27 | 12 px |

A drawn face of 512 px goes from 38 KiB to 8.8 KiB at quality 30, 7.7 at 20, 6.7 at 15 and 5.9 at 10, with a block similarity of 0.91, 0.90, 0.88 and 0.87 (0.95 as sent). The similarity does not show the loss of colour: at 20 the darkest skin already has red and green patches, at 10 every skin has them, and at 30 none is visible. No real photo was measured, and digits on real boards can be harder to read.

WebP and AVIF are not used. The Go standard library encodes neither, so they need a new dependency with its security and licence review, and the sanitizing code, the API and the apps handle these stored copies only as JPEG.

BUC-M01 capture/encode/upload, M02 revalidate/sanitize, M03 expiry/delete/read refusal, M04 restore/reconcile. Contract and device/backend fixtures precede implementation.

## B-BR-L01…L04: location integrity

L01: Block location-sensitive contribution/proximity claims when the OS reports simulated/mock location. Android has LocationCompat.isMock; iOS has CLLocationSourceInformation.isSimulatedBySoftware. These detect platform-marked simulation, not all spoofing on compromised devices. [Android API](https://developer.android.com/reference/androidx/core/location/LocationCompat), [Apple API](https://developer.apple.com/documentation/corelocation/cllocationsourceinformation/issimulatedbysoftware).

L02: Missing/unsupported signal, stale or inaccurate fix, permission denial and clock anomalies yield UNKNOWN or a denied location-dependent claim, never “verified GPS”. Keep anonymous browsing/manual station lookup and existing offline functions available. Do not block accessibility, development settings or unrelated apps. Specify the allowed degraded contribution policy before code; do not silently promote manual location to trusted proximity.

L03: Shared risk state with native ports; backend independently validates bounded freshness/proximity and consumes the signal as untrusted input. A forged isMock=false cannot alone grant HIGH confidence. Optional Play Integrity/App Attest are a later measured risk decision, server-verified if adopted; hardware availability is not universal. Debug location injection is limited to nonrelease builds and isolated tests, with release artifact assertions.

L04: Exact fixes remain private, short-lived and unlogged; persist only distance/accuracy/risk bands permitted by privacy policy. Test Android mock provider, iOS simulation, missing source info, coarse permission, stale/teleport/replay/clock cases, offline resume and release-debug exclusion on real/simulated devices. No “100% fake GPS prevention” claim.

BUC-L01 obtain/classify fix, L02 authorize location-dependent action, L03 present denial/degraded state and recovery. Implement before app contribution integration; performance checks ensure no busy polling or background tracking.

## Private OCR evaluation

B-BR-PC02 / BUC-PC02 and privacy policy 1.7. The separate
[Portuguese decision](../../backend/internal/platform/legalterms/text/training-consent-pt-BR.txt)
uses the existing signed owner flow. A camera grant, public terms, consent
to contribute, a v1 decision and a v2 grant alone all leave the image out.
The account must be active and bound to the signing contributor. The choice
starts off and is independent of free participation.

On Android each eligible capture starts unchecked. The signed upload
reservation may carry `ocr_evaluation_consent_revision` identifying the
current v2 grant. The recorded purpose is `OCR_EVALUATION`. Reaffirming
the same identity binding across app restarts preserves the decision. A
different binding instance requires a new decision even on the same key.
A grant or retry must use the active key of the same binding instance from
request validation through persistence. Status only presents effective consent
to the current binding key. Withdrawal stays available to the signed contributor.
The server records grant time after locking the owner and binding. A retry cannot add permission to a session. Replacing a
photo requires a new selection. An offline withdrawal blocks new local
selection immediately. Server confirmation is required to stop eligibility
on the server. Re-granting cannot restore permission for earlier photos.

A grant without an answer stays on the phone and is never sent again by
itself. When the person confirms again, the same text keeps its revision and
another text takes the revision after the one that the server shows. A refusal
for outdated terms, a stale revision, a conflict or an invalid request leaves
nothing pending, so the next confirmation is a new decision. On Android the
status confirms a grant whose reply was lost, and confirming a text that the
server already holds sends nothing. A withdrawal comes before all of this, and
a late copy of a grant that the phone sent cannot undo it.

The internal [eligibility query](../../backend/db/queries/privacy/ocr_evaluation.sql)
checks one capture at a time. It requires a current version, digest, grant
revision, account binding and signing key, a fresh camera proof issued after
the grant, a matching verified final object and all original deadlines. Erasure
and revocation fences take precedence. A positive result is a snapshot. It
does not grant a persistent right to download or hold the object. This change
enables no automatic reader, exporter, training job or derivative storage.
The original 24-hour cap from first receipt applies even after a retry.
The legacy training path rejects this grant.

A server that still pins `ANPFUEL_TRAINING_TERMS_DIGEST` to the v1 text starts
with the v2 text, and grants need the v2 digest. Any other value stops the
start. Afterwards replace the pinned value with the SHA-256 of the canonical v2
file, including its final newline, or remove the variable. The previous images
refuse to start with the v2 value, so do this only when a return to them is no
longer planned. Without the variable both start.
Roll out the accepting server before the new client. The previous API answers
400 to an upload that carries the selection. After a return to it Android
tries again until the photo expires, so a long return loses those prices.

Before enabling any evaluation worker, require a fresh gate at use time with
revocation and expiry enforced through the operation, owner-scoped access and aggregate
results only. After restoring a backup, keep processing disabled until
revocation and erasure fences are reconciled. Never use a restored grant
as standalone authority. No production picture, transcript or identifier
belongs in the repository, a public evaluation suite or third-party AI.

## Native iOS legacy preference and driving location

The iPhone app does not send the per-photo selection. Its preference
alone cannot make a photo eligible. The published legal text and digest
follow v2. Updating the screens, purpose handling and submission flow is
pending in the [parity register](../ios/parity-register.json).


The training preference page reads the current server terms and checks the reviewed Portuguese bytes against the server digest. A signed owner can record a grant or request revocation. The protected journal retains a confirmed revocation across restart and uses the same operation identifier on retry. The display distinguishes a pending revocation from the server receipt. A decision revision is a whole number up to 2^53-1, and a grant stops one short of it, so the owner can always withdraw; the server refuses anything else with 400. An account erasure withdraws the consent at any stored revision. Training sample creation and upload remain disabled under the server's collection boundary. The ordinary evidence grant and its capture and retention clocks apply independently. Local vehicle photos use protected device storage and follow the vehicle and owner removal rules in [vehicle registration](../product/vehicle-registration.md).

Native driving guidance uses When-In-Use location permission and requests continuous precise updates only during an explicitly started session. A visible location indicator accompanies background updates. Fixes are held in memory for MapKit route progress and are excluded from Abastevo requests and persisted tracks. Driver distance collection has a separate opt-in and stores metres only. Company trips keep tracking disabled. Physical-device acceptance covers permission denial and revocation, lock-screen updates and the end of each active session.
