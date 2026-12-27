# Price OCR from real images

B-BR-PC02 / BUC-PC02: bounded local pixel recognition produces suggestions for
explicit human confirmation. Spatial proximity connects fuel labels and prices.
On tilted boards, compare price and label centres along a consistent
text angle. If angles are unavailable, infer the slope only from
multiple complete lines with matching word boxes and agreeing slopes.
The review separates regular, additive and Podium gasoline. Podium is the name
shown for the high-octane grade; the stored and wire value stays
`GASOLINE_PREMIUM_GRADE`. The Podium logo names that gasoline on its own or
beside the board's G icon, never on a row that says diesel. Other premium
brands need the word "gasolina". Bare diesel follows the existing S500 review
convention. A nearby S10 or S500 suffix can qualify a split diesel heading. A
conflicting price or unsupported specification requires manual choice.

Misspelled fuel words ("Gcsoling", "podiuri") are restored before any geometry
is read, against a closed vocabulary of board words. The accepted distance is
calibrated on real readings so that ordinary words stay as they are. "Aditivado"
agrees with etanol and diesel, so on its own it never becomes gasoline.

Board parsing preserves two or three decimal places, including a separated
decimal mark and a per-litre suffix. A raised third digit survives as a
superscript or as a single smaller digit immediately beside the cents and
aligned to the top. A detached number, a percentage or a fraction repeated
as a child of the full price cannot supply an extra price. Three digits
without a separator need a nearby fuel name.

The [live viewfinder](ocr-live-framing.md) and still photo use the same
board detector. A complete line with a fuel and a plausible amount can
locate a board on its own. An unlabelled amount returned twice by the
recognizer cannot. When straightening the photo, the output rectangle
includes the rotated corners and the scale fits the full rectangle into
the 2048-pixel budget.

Before framing or restoring split digits,
exclude numbers identified as contact details, dates, pump totals, volumes,
percentages or discounts by their own text, their enclosing line or an
adjacent label. A payment or membership hint anywhere in the readings
requires explicit confirmation of the standard price. No reading chooses
the cheapest offer or starts a submission.

Use `BoardDecisionTest` for exact amounts, payment warnings and negative
controls at the token level. Run `BoardDecisionDeviceTest` on an emulator
with the Play Services model installed for generated plain, rotated,
low-light, glare and non-price scenes. Its instrumentation status reports
correct fuels, spurious rows, spurious unassigned amounts and elapsed
recognition time per scene. It excludes JPEG generation and model setup.

Dependency review (2026-10-07): final Latin recognizer is the on-device
Play-Services `com.google.android.gms:play-services-mlkit-text-recognition:19.0.1`.
Initial comparison used bundled `com.google.mlkit:text-recognition:16.0.1`
for immediate offline recognition including first use. The prior comment incorrectly described this
artifact as unbundled and Apache-2.0. The SDK and models are governed by the
[ML Kit terms](https://developers.google.com/ml-kit/terms), incorporating Google
API terms. Apache-2.0 refers to their sample code, not the proprietary SDK.
[Official integration guide](https://developers.google.com/ml-kit/vision/text-recognition/v2/android).
No new capture permissions, no server recognition. SDK usage/performance metrics
may contact Google; input images and recognition output are processed on-device.
This disclosure must appear in app privacy text. Transitives are resolved from
Google Maven; no dynamic versions. Release size must remain below 15 MB.

Decoder probes headers first, rejects >32 MiB encoded input and >100MP bounds,
samples to bounded dimensions and normalizes JPEG EXIF orientation, then releases
native bitmap/recognizer resources. Work runs off the UI thread; cancellation
suppresses publication of stale analysis. Private device corpus is loaded only
at runtime by instrumentation; no real photos enter Git or APK assets.

Native adapter benchmark is complete; production review integration and statistical acceptance continue in PC03/PC06.

Initial genuine POCO run (2026-10-07), model 2311DRK48G / API 36:
12 private images recognized, synthetic pixel/invalid-input instrumentation
passed (2 tests). Cold first image 404ms, remaining 163–282ms. Baseline association
is NOT_ACCEPTED: 13/40 supported rows matched, three false suggestions (two variants and one LED digit).
Raw text/geometry and results stay in ignored `combustiveis/teste_ocr/device/`.
Android refused installation until the owner enabled USB installation; no app
user data was erased. ExifInterface 1.3.7 (AndroidX, Apache-2.0) normalizes rotations.

Model choice revised after measurement: bundled native libraries alone compress
to 16.16 MiB across required Android ABIs, exceeding the entire 15 MB release
budget before app/model assets. Production now uses pinned
`com.google.android.gms:play-services-mlkit-text-recognition:19.0.1` and
`play-services-base:18.11.0` per the
[official module-install guide](https://developers.google.com/android/guides/module-install-apis).
The API checks availability before recognizing; a missing model requests a
model-only download and returns a stable pending outcome for retry/manual entry.
Photos are never sent with that request. Offline first use without an installed
model cannot recognize and must not pretend otherwise. Once installed, pixels
remain local. The private harness waits at most 45 seconds for model readiness.

Measured model comparison: bundled release APK 46,454,168 bytes; final chosen
Play-Services release APK 4,048,037 bytes, below 15 MB. The size build passed
release compilation/R8/vital lint. Subsequent pure association corrections are
covered by the final native debug run; their next release build is part of PC03.

**B-BR-PC02-INIT-01.** Starting the application does not initialize ML Kit. The first
photo, receipt, model preparation or live board request initializes the SDK on a worker
thread with the application context, before creating a recognizer. The SDK is shared
within the process. Each request or camera session owns and closes its own recognizer.
Keep ML Kit component discovery in both the application and the standalone data tests.

**BUC-PC02-INIT-01.** A photo and live preview can start together. Neither client may be
constructed before initialization completes. Closing the camera while initialization
runs must not block the UI or leak its recognizer. If initialization fails, do not
start recognition or claim model readiness. Existing retry and manual entry remain available.

Selected regression validation: 34 unit tests passed across spatial association,
portable money/parser and fuel-wire mapping; native private-corpus and synthetic
pixel/corrupt tests passed on POCO. Mobile static/import/no-background-tracking
checks, `git diff --check` and tracked secret scan passed. No real photographs,
raw OCR or coordinates enter Git. Native raw diagnostics and per-image scores
stay private in ignored device artifacts.

Limits: a twelve-image challenge smoke is not statistical accuracy acceptance.
Generic diesel, true premium, absent labels, worn digits and conditional prices
require explicit manual review/crop. One LED digit remains wrong in the smoke;
no automatic submission is permitted. Training collection is not involved.

A verified-TLS staging probe from this host failed because the network presents
a Fortinet-issued certificate outside the local CA trust. TLS was not disabled;
this is an integration limitation, not proof of a backend outage or deployment.

Final genuine POCO run: 12/12 images processed, 21/40 supported exact rows,
19 misses and one incorrect LED digit on the explicitly conditional board.
Precision 21/22 (95.45%), recall 21/40 (52.5%); p50 331.5ms, p95/cold 769ms.
All other offered rows matched the manual smoke labels. This challenge corpus
makes crop, omission and human correction essential; no broad accuracy claim.
