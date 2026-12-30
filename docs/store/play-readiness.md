# Google Play readiness — Abastevo Android

Audit date: 2026-11-15. Audited source: `origin/main` `93f3a88d` (tree equal to
`origin/dev` `f17f57ec`) plus the fixes in this branch. Official requirements
were read on 2026-11-15 from the sources listed in [Sources](#sources). Recheck
them at submission time; Play policy changes often.

The app is on Google Play (`com.abastevo`). This is the audit made before the
first submission, kept as the checklist of requirements.

**Verdict on the audit date: NOT READY for a production Play submission.** The store
listing assets, privacy/deletion URLs, 16 KB alignment, the API 36 target and
(since the 2026-11-15 follow-up, item 2.5) user-generated-content reporting and
blocking are in place in source. Two items still block a first submission: a
signed AAB (release channel or a manual upload signed with the owner's upload
key) and the Play Console declarations (Data safety, foreground services,
content rating). Neither can be completed by code alone. The UGC changes reach
users only after the backend release that carries migration 000239 and an app
build that includes them.

Legend: **VALID** — meets the requirement with evidence; **FIXED** — was
failing, corrected in this branch; **BLOCKING** — must be resolved before
submission; **TO CONFIRM** — needs an owner decision or a Play Console answer.

Privacy depth (Data safety inventory, LGPD duties, Apple privacy) lives in
STORE_PRIVACY_READINESS.md;
this checklist does not repeat it. Apple asset specs for a future iOS release:
APPLE_APP_STORE_ASSETS.md.

## 1. Build and technical requirements

| # | Requirement | Verdict | Evidence / action |
|---|---|---|---|
| 1.1 | Target API level: new apps and updates must target **API 36** since 2026-08-31; the extension window closed 2026-11-01 [S1][S2] | **FIXED** | Was `targetSdk = 35` (submission would be rejected). Now `compileSdk = 36`, `targetSdk = 36` in `gradle/libs.versions.toml`. `:app:assembleDebug` and `:app:bundleRelease` (R8, resource shrinking, lint vital) pass offline; `aapt2 dump badging` reports `targetSdkVersion:'36'`. The API 36 build was installed on the API 36 emulator and driven through the tablet captures (home, map, forum, history, stations, week sheet) without crashes. |
| 1.2 | Android 16 behavior changes that apply at targetSdk 36 [S3] | **VALID** (TO CONFIRM on a physical Android 16 device) | No `onBackPressed` override, no `KEYCODE_BACK`, no `screenOrientation`/`setRequestedOrientation`, no `resizeableActivity`, no `windowOptOutEdgeToEdgeEnforcement`, no `elegantTextHeight`, no `scheduleAtFixedRate`. Back handling is Compose `BackHandler`; edge-to-edge is already enabled in `MainActivity`. Predictive back on a real device was not exercised. |
| 1.3 | Android Gradle Plugin support for compileSdk 36 | **TO CONFIRM** | AGP 8.7.3 builds with compileSdk 36 but prints *"We recommend using a newer Android Gradle plugin to use compileSdk = 36"*. Upgrade AGP (≥ 8.9, Gradle wrapper ≥ 8.11) as its own task with the full Android gate; it is not needed to produce a valid API 36 artifact. |
| 1.4 | New apps must be published as an **Android App Bundle**, enrolled in Play App Signing [S30][S31] | **VALID** (owner secrets pending for CI upload) | `:app:bundleRelease` builds a signed AAB (`-PandroidDistribution=play` sets `applicationId = "com.abastevo"`). `.github/workflows/android-play-deploy.yml` automates signed AAB verification (`scripts/android/play_bundle.py`) and Play Console upload using the `android-play-release` environment secrets (`PLAY_UPLOAD_KEYSTORE_*` and `PLAY_SERVICE_ACCOUNT_JSON`), while `android-release` keeps the `com.anpfuel.app` GitHub APK channel separate. |
| 1.5 | Signing continuity with the existing sideloaded APK | **VALID** (owner decision) | Owner decided on 2026-11-15 to use Play App Signing with a **new upload key** instead of the GitHub-release key. Consequence: APKs installed from GitHub releases (signed by the pinned key in `release/android/`) cannot be updated by the Play build; those users uninstall once to move to Play. The upload key and its password stay outside Git (stored only in the protected `android-play-release` GitHub environment for automated Play deploys). |
| 1.6 | 16 KB memory page size for native libraries [S32][S33] | **VALID** | Every `.so` in the APK (arm64-v8a and armeabi-v7a: `liborganicmaps`, `libmonocypher_ed25519`, AndroidX/CameraX libs) has ELF `LOAD` alignment 16384, and `zipalign -c -P 16 -v 4` reports *Verification successful*. |
| 1.7 | Size limits: 500 MB base module, warning above 200 MB on mobile data [S34] | **VALID** | AAB 53.9 MB; Play serves per-ABI splits. The existing 80 MiB APK ceiling stays enforced for the sideload channel. |
| 1.8 | ABIs | **VALID** (note) | arm64-v8a and armeabi-v7a only. x86_64 devices (some Chromebooks) cannot install. Acceptable for a phone-first launch. |
| 1.9 | Package name is permanent after the first upload | **VALID** | `com.abastevo` on Google Play (with `-PandroidDistribution=play`); `com.anpfuel.app` remains the GitHub sideload staging channel and the internal Kotlin `namespace`. |
| 1.10 | versionCode monotonic, ≤ 2,100,000,000 [S7] | **VALID** | Derived by `scripts/android/release_flow.py`; Play's first upload must use a code ≥ every sideloaded build users have. |
| 1.11 | Release hygiene | **VALID** | Non-debuggable release, `usesCleartextTraffic=false`, base network config forbids cleartext, auth keys/sealed vault/Room DB/vehicle photos excluded from backup and device transfer. |

## 2. App content declarations (Play Console → Policy → App content)

| # | Requirement | Verdict | Evidence / action |
|---|---|---|---|
| 2.1 | Privacy policy: public, non-PDF, non-geofenced URL in the Console **and** inside the app [S9] | **VALID** | `https://abastevo.com.br/privacidade/` returns HTTP 200 HTML. In-app: Terms gate (`TermsGate.kt`) and Privacy screen (`PrivacyDocumentLinks.kt`). [docs/security/privacy-policy.md](../security/privacy-policy.md) now points at the official domain (it still linked the retired `teste.` host). |
| 2.2 | Account deletion: in-app path **and** a web resource naming the app, how to request, what is retained [S10] | **VALID** (operational TO CONFIRM) | In app: Perfil → Gerenciar conta → Excluir minha conta → Sim, excluir (`POST /v1/accounts/deletion`). Web: `https://abastevo.com.br/excluir-conta/` (HTTP 200) names Abastevo and the controller (ZAFLAS INOVA SIMPLES), the in-app path, a WhatsApp/phone/post route and retained records. Completed production erasure is still an open obligation in STORE_PRIVACY_READINESS. |
| 2.3 | Data safety form [S8] | **VALID** | The Console answers follow [§5](#5-data-safety), checked against the Play build. Only the analytics purpose of Photos is still missing there (see §5). Never declare "no data collected". |
| 2.4 | Government information / misrepresentation: non-government apps showing government data must cite the source and state non-affiliation in the listing; the Government apps declaration is mandatory [S21][S22] | **FIXED** (listing) | The old [listing draft](play-store-listing.md) claimed "no account, no backend, 100% on-device" and linked the privacy policy on GitHub — false for the current app. It is rewritten: the description cites `https://www.gov.br/anp/pt-br` as the source and says the app is not affiliated with ANP or any government body. The app shows the same statement on the first-launch Terms gate. App name "Abastevo" has no "ANP"/"oficial". Declaration answer: **not a government app**. |
| 2.5 | User-generated content: terms before posting, defined objectionable content, moderation, **in-app reporting of content and users, and blocking of users** for publicly accessible UGC [S19] | **FIXED** (source; live after the next release) | First-launch terms acceptance; [Terms](https://abastevo.com.br/termos/) §2 now lists the forbidden content and behaviour explicitly and §3 describes reporting content and users, blocking users and what moderation does; forum topics and comments are pre-moderated (`PENDING_REVIEW`). Reporting covers forum topics (new menu on the topic), comments and replies, station comments and charging observations. New: **report a user** and **block a user** from any forum topic, comment or reply and any station comment, plus *Profile → Manage account → Blocked users* to unblock ([community safety contract](../product/community/safety.md), B-BR-SAFE-01…09). Blocks are server-side per account (follow the user across devices, hide that author's forum and station content for the blocker only); user reports open a `COMMUNITY_ACCOUNT` moderation case. Public driver photos have their own report action with eight reasons on the public profile. An operator removes the photo without suspending the account ([public drivers contract](../product/community/public-drivers.md), B-BR-DRIVER-PHOTO-02…04; live after the release that carries it). Those profiles offer no block action, because their alias must not reveal a forum identity. Station comments and ratings stay behind the local `feedback_enabled` flag (default off), so production shows no station UGC today. Evidence: [UGC safety evidence](ugc-safety.md). |
| 2.6 | Location permissions: prefer foreground; background needs a declaration [S12][S13] | **VALID** | Only `ACCESS_COARSE/FINE_LOCATION`; no `ACCESS_BACKGROUND_LOCATION`. Onboarding shows its own prompt ("Encontrar sua cidade automaticamente?") with a manual alternative before the system dialog. The `ACCESS_FINE_LOCATION` declaration names navigation and real-time tracking (trip recording, driver shift, organization trip), all user-started foreground services; nearby search works with coarse location. City detection sends OSM Nominatim only a 0.02° grid position (BR-021, [ADR-003](../decisions/003-nominatim-reverse-geocode.md)). |
| 2.7 | Foreground service types must be declared with description, impact and a video [S14] | **TO CONFIRM** (Console) | The source manifest lists `GuidanceService` (turn-by-turn navigation), `TripRecordingService` (save a trip), `DriverGpsService` (driver shift GPS, reachable from Veículos → Central do motorista even when enterprise features are off) and `OrganizationTrackingService` (an authorized organization trip). Each uses `foregroundServiceType="location"`. Compare the signed Play manifest and enabled flows with the Console. Document the visible start, notification, stop action and impact of interruption for each available use case. Record the demonstrations with synthetic data. |
| 2.8 | Camera | **VALID** | Used only when the user photographs a price board; OCR runs on-device (ML Kit). No Play declaration; uploaded photos go in Data safety. |
| 2.9 | Photo and video permissions policy [S11] | **VALID** | No `READ_MEDIA_*`; the vehicle photo uses the system Photo Picker and stays on the device. |
| 2.10 | Notifications | **VALID** | `POST_NOTIFICATIONS` requested when the user enables a price-drop alert; alerts are decided locally (WorkManager). The Play build may join the FCM topic `anp_week` while notifications are allowed; the data message only schedules the import (B-BR-NOTIF-07, ADR-029). |
| 2.11 | Exact alarms | **VALID** | Not used. |
| 2.12 | Ads declaration [S20] | **TO CONFIRM** (owner, before the first build with AdMob IDs) | A Play build made with `ANPFUEL_ADMOB_APP_ID` carries the Google Mobile Ads SDK for opt-in rewarded video that earns Premium time ([rewarded ads](../product/payments/rewarded-ads.md)). A build without it has no ads SDK and still declares **No ads**. Before uploading the first build with the IDs: declare **Contains ads**, Advertising ID **not used** (the manifest removes `AD_ID`), and add the [AdMob Data safety rows](#ads-admob-rewarded-video). |
| 2.13 | In-app purchases / payments policy | **VALID** | The app sells Premium only through Google Play Billing; the server verifies and restores each purchase token ([store billing](../product/payments/store-billing.md)). Stripe and Asaas stay web-only and the app shows no web price or link. |
| 2.14 | Financial features declaration [S23] | **VALID** | Answer "My app doesn't provide any financial features" (the private fuel/expense log is personal record keeping). |
| 2.15 | Target audience and content [S24] | **TO CONFIRM** (owner) | Recommended: 18+ only (drivers; public forum), which keeps the app out of the Families policy. No age gate exists in the app; the privacy page says the service is not presented as a children's service. |
| 2.16 | Content rating (IARC; ClassInd in Brazil) [S17][S18] | **TO CONFIRM** (Console) | Answer truthfully: no violence/sexual content/gambling; **users can interact** (forum, comments); no location sharing with other users; no digital purchases. |
| 2.17 | News apps declaration | **TO CONFIRM** | The forum carries editorial articles, but the app is not a news publisher; expected answer "No". |
| 2.18 | Health apps / other declarations | **VALID** | Not applicable; answer "No". |
| 2.19 | App access for review | **TO CONFIRM** | Prices, map and forum reading need no account. Give reviewers the username-only sign-up steps for posting; never share a real person's account. |

## 3. Developer account and release track

| # | Requirement | Verdict | Evidence / action |
|---|---|---|---|
| 3.1 | Account type: organization accounts need a **D-U-N-S number** [S26] | **VALID** (owner report) | The owner reported on 2026-11-15 that the organization developer account already exists (controller ZAFLAS INOVA SIMPLES (I.S.), CNPJ 67.852.667/0001-93). Not verified from here. |
| 3.2 | New personal accounts: closed test with **≥ 12 opted-in testers for 14 consecutive days** before production [S25] | **n/a** | Applies only to personal accounts; the app is published from an organization account. An internal or closed test before production is still advisable. |
| 3.3 | Android developer verification, enforced in Brazil since 2026-09-30 [S27][S28][S29] | **TO CONFIRM** (owner) | Play-distributed apps are registered through Play App Signing. Direct APK sideloads are not enforced yet (global rollout planned for 2027) and ADB installs are exempt, but register the package and the existing signing key in the Android Developer Console to keep the GitHub APK installable later. |
| 3.4 | Store listing contact email (required) and website | **TO CONFIRM** (owner) | Website: `https://abastevo.com.br`. No public contact email is documented, and the project rules forbid inventing one — the owner must supply it. |

## 4. Store listing and graphics

| # | Requirement | Verdict | Evidence / action |
|---|---|---|---|
| 4.1 | App name ≤ 30, short description ≤ 80, full description ≤ 4000 characters [S7] | **VALID** | [play-store-listing.md](play-store-listing.md) (pt-BR default, en-US): lengths are checked in the doc. |
| 4.2 | App icon 512 × 512, 32-bit PNG, ≤ 1024 KB, full square (Play applies the mask) [S4][S5] | **VALID** | `listing-assets/icon-512.png`, rendered from the approved `docs/assets/brand/abastevo-app-icon-1024.png`. |
| 4.3 | Feature graphic 1024 × 500, JPEG or 24-bit PNG without alpha, key content centered, no pure white/black background, no badges [S4] | **VALID** | `listing-assets/feature-graphic-1024x500.png` (RGB, brand navy gradient, logo + name + tagline centered, decoration only at the edges). |
| 4.4 | Phone screenshots: 2–8, 320–3840 px, ≤ 2:1; for promotion ≥ 4 at ≥ 1080 px in 9:16/16:9 [S4] | **VALID** | 8 cards at 1080 × 1920 (9:16, RGB) in `listing-assets/phone/`. Raw captions-free captures in `screenshots/raw/phone/`. |
| 4.5 | 7-inch and 10-inch tablet screenshots: ≥ 4, 1080–7680 px, 9:16 or 16:9 [S4] | **VALID** | 6 cards each from the [photographic kit](README.md#photographic-kit-for-portuguese-brazil): `tablet-7in/` (1080 × 1920) and `tablet-10in/` (1440 × 2560), in São Paulo and Sorriso, captured on the emulator at tablet densities (sw ≈ 617 dp and 720 dp). |
| 4.6 | Screenshot content rules: real UI, captions ≤ 20 % of the image, no device frames, no "best/#1/new/free/sale", no calls to action, no store badges, no cut-off text on large screens [S4][S6] | **VALID** | Captions are one short pt-BR line pair in the top band (well under 20 %), the UI is an unedited emulator capture, there is no device frame, and no claim/CTA wording is used. If the large-screen preview ever crops the caption band, upload the raw tablet captures instead. |
| 4.7 | Screenshots privacy | **VALID** | Production data (public ANP station names/addresses), a synthetic emulator location, the generic vehicle label "Meu carro", no account signed in, no personal data, no photos of people. |
| 4.8 | Category and tags | **TO CONFIRM** (Console) | Target: Auto & Vehicles. The Console still has Tools. |
| 4.9 | Promo video (optional) | n/a | Not produced. |

## 5. Data safety

Source audit of the Play build (`-PandroidDistribution=play`) without AdMob or
Firebase values: it carries no ads SDK, and Firebase never starts
(`FirebaseSetup.options` is null), so no FCM token or installation ID exists.
Encryption in transit: **yes**. Account creation: username with other
authentication (email code, device key) and OAuth (Google). Deletion: the
account at `https://abastevo.com.br/excluir-conta/`, specific data at
`https://abastevo.com.br/excluir-conta/#outros-pedidos`; users also remove
their own topics, comments and public driver photo in the app. Nothing is
declared ephemeral. Independent security review: **no**.

The analytics purpose of Photos is the optional check of the photo reader. No
evaluator runs yet: add the purpose in the Console before one is turned on.

| Data type (Play category) | Collected | Shared | Optional | Purposes | Source |
|---|---|---|---|---|---|
| Location — approximate | Yes | Yes: OSM Nominatim gets the 0.02° grid position when the user asks to find their city (BR-021) | No: the chosen city's IBGE code goes with regional reads | App functionality | Feed, catalog and ranking reads; `NominatimReverseGeocodeClient.kt`. |
| Location — precise | Yes | No | Yes | App functionality | Device fix to `/v1/stations/nearby` (Explorar city follow once permission is granted, "near me", the price-capture station picker); organization trip tracking batches for company members. Guidance, trip recording and the driver hub stay on the device. |
| Personal info — name | Yes | No | Yes | App functionality, account management | Profile name at sign-up and edit (`AccountHttpApi.kt`). |
| Personal info — email address | Yes | No | Yes | Account management | Email-code sign-up and recovery email; the server keeps a hash and a masked hint. |
| Personal info — user IDs | Yes | No | Yes | App functionality, account management, fraud prevention | Username, account ID, public name, session tokens. |
| Financial info — purchase history | Yes | No | Yes | App functionality, account management | Play purchase token verified and restored by the server, bound to the account. |
| Financial info — other | Yes | No | Yes | App functionality | Fuel and expense ledger sync (default off, consent per dataset); company fuelings and expenses for organization members. |
| Photos | Yes | No | Yes | App functionality, fraud prevention, analytics | Price-board photo (EXIF removed, 24-hour window), which may also check the reading quality when the person authorizes it and selects the photo; public driver photo (EXIF removed); company receipt originals, image kept and metadata removed on the device (EDR-450). The vehicle photo stays on the device. |
| Files and docs | Yes | No | Yes | App functionality | Signed PDF of a station claim. |
| App activity — app interactions | Yes | No | Yes | App functionality, fraud prevention | Price contributions, votes, reports, blocks, the authorization to check the photo reader. |
| App activity — other user-generated content | Yes | No | Yes | App functionality | Forum, charging observations, quality reports, station corrections, the optional contributor profile. |
| App info and performance — diagnostics | Yes | No | Yes | Analytics | Google ML Kit through Play services, only when OCR runs ([ML Kit data disclosure](https://developers.google.com/ml-kit/android-data-disclosure)); image content stays on the device. |
| App info and performance — crash logs and diagnostics (first-party, gated) | Only if activated | No | Yes | Analytics | [Consent, retention and declaration before activation](../operations/android-crashes.md). |
| Device or other IDs | Yes | No | Yes | App functionality, fraud prevention, analytics | App-generated P-256 device key fingerprint on signed requests; ML Kit diagnostics. |

Not collected: contacts, SMS, call logs, calendar, audio, health, web history,
installed apps, payment card data (Google Play handles payment).

### Abastevo Coins

Applies before the program is turned on: one new type, one new purpose and
three checks, screen by screen in the
[store answers for Abastevo Coins](coins-store-answers.md).

### Help reports

Applies before the first Play build with [help reports](../product/helpdesk.md):
two new types (other in-app messages and videos), one new purpose for
diagnostics and two checks, screen by screen in the
[store answers for help reports](helpdesk-store-answers.md).

### Push notices (FCM)

Applies from the first Play build with the `ANPFUEL_FIREBASE_*` values
([push delivery](../operations/push-delivery.md)): add **Device or other IDs**
for the FCM token and Firebase installation ID, collected while notifications
are allowed, not shared, optional, for app functionality. Google processes
them to deliver the new-week notice; the Abastevo server never receives them.

### Ads (AdMob rewarded video)

Applies from the first Play build that carries `ANPFUEL_ADMOB_APP_ID` and
`ANPFUEL_ADMOB_REWARDED_UNIT` ([rewarded ads](../product/payments/rewarded-ads.md),
B-BR-ADS-08). The rows follow Google's
[Mobile Ads SDK Play data disclosure](https://developers.google.com/admob/android/privacy/play-data-disclosure)
(read 2026-12-19, SDK 25.6.0): the SDK collects and shares these types with
Google for advertising, analytics and fraud prevention, encrypted in transit.
The SDK starts only after the user taps to watch an ad and UMP allows ads, so
the rows are optional for the user.

| Data type (Play category) | Collected? | Shared? | Optional? | Purpose | Notes |
|---|---|---|---|---|---|
| Location — approximate | Yes (AdMob SDK) | Yes (Google) | Optional | Advertising or marketing, Analytics, Fraud prevention | Google may estimate a general area from the IP address. Abastevo sends AdMob no location. |
| App activity — app interactions | Yes (AdMob SDK) | Yes (Google) | Optional | Advertising or marketing, Analytics, Fraud prevention | Ad views and taps. |
| App info and performance — crash logs, diagnostics | Yes (AdMob SDK) | Yes (Google) | Optional | Analytics, Fraud prevention | SDK diagnostics. |
| Device or other IDs | Yes (AdMob SDK) | Yes (Google) | Optional | Advertising or marketing, Analytics, Fraud prevention | App set ID and other device identifiers. The manifest removes `AD_ID`, so on Android 13+ the advertising ID reaches the SDK as zeros; declare the type anyway, because older Android versions and the app set ID still apply. |

Abastevo gives AdMob only a random ticket ID as server-side verification
custom data: no account ID, name, e-mail, vehicle or location. The server
keeps a SHA-256 digest of the AdMob transaction ID, never the ID. Ads are
requested non-personalized and rated for teens at most.

## 6. Changes made in this branch

- `compileSdk`/`targetSdk` 35 → 36; the `android-release` workflow now installs
  `platforms;android-36`. Build docs updated.
- The Settings "Share app" message pointed at a GitHub APK download under the old
  repository/app name. A Play-distributed app should not steer users to install
  APKs from another source (Device and Network Abuse), so it now shares
  `https://abastevo.com.br/` with the current name in all 8 locales.
- [play-store-listing.md](play-store-listing.md) rewritten for the current app.
- [privacy-policy.md](../security/privacy-policy.md) links the official domain.
- Store screenshots, cards, feature graphic and icon added under `docs/store/`
  with a reproducible generator ([README](README.md)).

## 7. Follow-ups (not done here)

1. ~~**UGC compliance**~~ — done in source on 2026-11-15 (item 2.5); live after
   the next backend release (migration 000239) and app build.
2. ~~**AAB release channel**~~ — workflow `.github/workflows/android-play-deploy.yml`
   and `scripts/android/play_bundle.py` wired for `com.abastevo` (`-PandroidDistribution=play`);
   remaining owner setup is populating the `android-play-release` environment secrets.
3. ~~**Console declarations**~~ — every App content declaration is answered.
   Update Data safety and Ads before a build adds AdMob IDs or Firebase values.
4. **Account path** — developer verification for the GitHub APK channel and the public contact email (the organization account exists).
5. ~~**Nominatim precision**~~ — Nominatim gets only a 0.02° grid position (BR-021).
6. **AGP upgrade** to a version that supports compileSdk 36 without the warning.

## Sources

Fetched 2026-11-15.

- S1 [Target API level requirements (Play Console Help)](https://support.google.com/googleplay/android-developer/answer/11926878)
- S2 [Meet Google Play's target API level requirement](https://developer.android.com/google/play/requirements/target-sdk)
- S3 [Android 16 behavior changes for apps targeting 16](https://developer.android.com/about/versions/16/behavior-changes-16)
- S4 [Add preview assets to showcase your app](https://support.google.com/googleplay/android-developer/answer/9866151)
- S5 [Google Play icon design specifications](https://developer.android.com/distribute/google-play/resources/icon-design-specifications)
- S6 [Metadata policy](https://support.google.com/googleplay/android-developer/answer/9898842)
- S7 [Create and set up your app](https://support.google.com/googleplay/android-developer/answer/9859152)
- S8 [Data safety section](https://support.google.com/googleplay/android-developer/answer/10787469)
- S9 [User Data policy / privacy policy](https://support.google.com/googleplay/android-developer/answer/10144311)
- S10 [Account deletion requirements](https://support.google.com/googleplay/android-developer/answer/13327111)
- S11 [Photo and video permissions](https://support.google.com/googleplay/android-developer/answer/14115180)
- S12 [Location permissions](https://support.google.com/googleplay/android-developer/answer/9799150)
- S13 [Location permission updates](https://support.google.com/googleplay/android-developer/answer/17033915)
- S14 [Foreground service declarations](https://support.google.com/googleplay/android-developer/answer/13392821)
- S17 [Content ratings](https://support.google.com/googleplay/android-developer/answer/9898843)
- S18 [Rating systems by region](https://support.google.com/googleplay/android-developer/answer/188189)
- S19 [User-generated content policy](https://support.google.com/googleplay/android-developer/answer/9876937)
- S20 [Ads declaration](https://support.google.com/googleplay/android-developer/answer/9859455)
- S21 [Government apps / government information](https://support.google.com/googleplay/android-developer/answer/9514050)
- S22 [Misrepresentation and government affiliation](https://support.google.com/googleplay/android-developer/answer/9887877)
- S23 [Financial features declaration](https://support.google.com/googleplay/android-developer/answer/13849271)
- S24 [Target audience and content](https://support.google.com/googleplay/android-developer/answer/9867159)
- S25 [Testing requirements for new personal accounts](https://support.google.com/googleplay/android-developer/answer/14151465)
- S26 [D-U-N-S number for organization accounts](https://support.google.com/googleplay/android-developer/answer/13628312)
- S27 [Android developer verification](https://developer.android.com/developer-verification)
- S28 [Developer verification guides](https://developer.android.com/developer-verification/guides)
- S29 [Developer verification FAQ](https://developer.android.com/developer-verification/guides/faq)
- S30 [Android App Bundles](https://developer.android.com/guide/app-bundle)
- S31 [Play App Signing](https://support.google.com/googleplay/android-developer/answer/9842756)
- S32 [Support 16 KB page sizes](https://developer.android.com/guide/practices/page-sizes)
- S33 [Technical quality requirements](https://support.google.com/googleplay/android-developer/answer/17492799)
- S34 [App size limits](https://support.google.com/googleplay/android-developer/answer/9859372)
