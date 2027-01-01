# Rewarded ads on Android

Android half of [rewarded ads](../product/payments/rewarded-ads.md)
(B-BR-ADS-01..11, BUC-ADS-01..04): a signed-in user without paid Premium can
watch one rewarded video at a time, from a button in the Premium screen, to
earn server-credited Premium time.

## Flow

1. The Premium screen reads the verified status. When a store, web, admin or
   unknown source is active (`PremiumStatus.hasPaidSource`), the user is
   signed out, or the build has no AdMob IDs, nothing else happens: no offer
   read, no SDK.
2. Otherwise `AdRewardViewModel` reads the offer
   (`POST /v1/premium/ad-rewards/offer`, session proof only) and the card
   appears when `AdRewardRules.offerVisible` holds (`enabled`).
3. A tap on **Watch an ad** runs `EarnPremiumWithAdUseCase`:
   - a ticket from `POST /v1/premium/ad-rewards/tickets`, session proof plus
     the device signature, with a fresh lowercase UUID `operation_id`;
   - only with a ticket, the ad: `RewardedAdPlayer.show` with the ticket ID as
     SSV custom data;
   - only when the SDK reported the reward before the ad closed, the read-back:
     the offer with `ticket_id`, every 2 s for at most 10 reads
     (`AdRewardPollPolicy.DEFAULT`);
   - when the ad closed early or never played, the use case (one per process)
     keeps that open ticket. The next tap reuses it when the offer read with
     its `ticket_id` still says `open` and `AdRewardRules.reusable` holds (5 of
     its 30 minutes left), so ads that never played do not fill the 2 open
     tickets (BUC-ADS-02). A ticket whose ad earned the reward is never reused,
     because its callback may still arrive.
4. The card reports **credited** with the new end only when the server says
   the ticket is `credited`. A read-back that never sees it says the reward is
   still being confirmed. Both bump `creditVersion`, which makes the Premium
   screen read the status again.

A `429` ticket refusal shows no ad; the use case reads the offer once to name
the limit and its reset time. An account switch at any step drops the result.

| Outcome | Card |
| --- | --- |
| Ticket credited | "Reward confirmed. Premium until …" |
| No credit in ~20 s | "Still being confirmed", Premium refreshed |
| Ticket refused or expired | "Not credited, nothing changed" |
| Ad closed before the reward | "Closed before the end, nothing earned" |
| No consent, no fill, show failed | "No ad available, nothing lost" |
| Daily limit / bank full / busy | Button disabled, reason and reset time |
| 401 or no session | "Sign in again" |
| Offline, 403, 503 | "Could not reach Abastevo" |

## Layers

| Layer | Code |
| --- | --- |
| domain | `premium/AdReward.kt` (offer, ticket, reasons, rules, poll policy, `hasPaidSource`, `onlyAdEarned`, `adEarnedUntil`), `repository/AdRewardGateway.kt`, `PremiumSource.ADS` |
| application | `port/RewardedAdPlayer.kt`, `usecase/premium/EarnPremiumWithAdUseCase.kt` |
| data | `remote/premium/AdRewardHttpClient.kt` (strict JSON, signed tickets through `PhotoProofTransport`), wired in `di/PremiumModule.kt` |
| app | `src/ads` (`AdMobRewardedAdPlayer.kt`, `RewardedAdPlayerModule.kt`) or `src/noAds` (no-ads player), `di/AdsModule.kt`, `ui/premium/AdRewardViewModel.kt`, `ui/premium/AdRewardComponents.kt`, `res/values*/premium_ads.xml` |
| `:app:ads-admob` | `AdMobRewardedBridge.java`, the only code that touches the Mobile Ads and UMP SDKs |

Ad-earned Premium is not a subscription: `purchaseEligibility()` keeps the
Play plans on sale while only `ads` is active, and the status card shows
"Earned with ads, until …" with the time instead of a second date.

## SDK boundary

- **Kotlin metadata.** `play-services-ads` 25.6.0 ships `.kotlin_module`
  files with metadata 2.4, which the project's Kotlin 2.0.21 compiler cannot
  read. As with `:app:credential-google`, the SDKs are `implementation`
  dependencies of the Java-only module `:app:ads-admob`, so they never reach
  the app's Kotlin compile classpath. No `-Xskip-metadata-version-check`.
  The bridge's public API uses only Android and JDK types.
- **Guava.** The ads SDK brings full Guava (through
  `androidx.privacysandbox.ads:ads-adservices-java`), which replaces the
  standalone `listenablefuture` that CameraX's and WorkManager's APIs expose.
  The app declares `compileOnly(libs.guava)` and
  `androidTestCompileOnly(libs.guava)` at the same version so its Kotlin code
  and device tests still see `ListenableFuture`; nothing new ships because of
  it.
- **Start-up.** `MobileAdsInitProvider` is removed from the merged manifest.
  On the first tap, the bridge runs UMP `requestConsentInfoUpdate`, then
  `loadAndShowConsentFormIfRequired`. Only when `canRequestAds()` it sets
  `MAX_AD_CONTENT_RATING_T` and `PublisherPrivacyPersonalizationState.DISABLED`
  and calls `MobileAds.initialize` once per process. A load that takes more
  than 30 s is dropped and never shown. A second consent check before
  loading and another before presentation cover revocation while waiting.
  Timeout, failure and success compete for the same single delivery.
  Invalid ticket shapes stop before UMP. The bridge accepts only the
  canonical ticket ID format of `AdRewardIds`. The offline SDK doubles in
  `scripts/android/test_rewarded_privacy.py` record the order, settings and
  verification fields without requesting an ad.
- **Reward.** `EARNED` only when `onUserEarnedReward` fired before
  `onAdDismissedFullScreenContent`. The custom data is the ticket ID; the SSV
  `user_id` is never set.
- **Privacy options.** After consent has run in the process, when UMP says
  privacy options are required, the card shows **Ad privacy choices**
  (`showPrivacyOptionsForm`).
- **Permissions.** `com.google.android.gms.permission.AD_ID` and
  `android.permission.ACCESS_ADSERVICES_AD_ID`, `_ATTRIBUTION` and `_TOPICS`
  are removed with `tools:node="remove"`.

## Build values

| Property | Environment | Format |
| --- | --- | --- |
| `admobAppId` | `ANPFUEL_ADMOB_APP_ID` | `ca-app-pub-<16 digits>~<10 digits>` |
| `admobRewardedUnit` | `ANPFUEL_ADMOB_REWARDED_UNIT` | `ca-app-pub-<16 digits>/<10 digits>` |

Both or neither, from the same publisher; a bad value fails the build. They
are public client IDs, not secrets. The release build uses them only with
`androidDistribution=play` (the `com.abastevo` package the AdMob app is
registered for); `android-play-deploy.yml` passes them from the repository
variables of the same names. A release without them has empty IDs and no ad
offer (B-BR-ADS-11).

The SDK ships only where an ad can play: debug and `mapProbe` (sample IDs)
and a Play release built with the AdMob IDs compile `src/ads` and depend on
`:app:ads-admob`. Every other release compiles `src/noAds`: no SDK and no ad
offer. That covers the GitHub APK (`android-release.yml`, staging
distribution), which stays inside its 80 MiB budget (`verifyReleaseApkSize`,
80.70 MB with the SDK), and Play releases before the owner sets the
repository variables, so the Play Ads declaration and the AdMob Data safety
rows apply only from the first build with the IDs. The Play release is an
AAB, split per ABI by Play. Debug and `mapProbe` builds use Google's sample app
`ca-app-pub-3940256099942544~3347511713` and rewarded unit
`ca-app-pub-3940256099942544/5224354917`: test ads that pay nothing and send
no SSV callback, so a debug flow ends in "still being confirmed".

## Dependency review: Google Mobile Ads and UMP SDKs

AGENTS rule 11 review for [rewarded ads](../product/payments/rewarded-ads.md).

- **Need:** B-BR-ADS-01 shows one rewarded video on request, credited only
  through AdMob server-side verification. The Google Mobile Ads SDK is
  AdMob's Android client; Google's User Messaging Platform (UMP) SDK is its
  consent step (B-BR-ADS-08) and is required for EEA/UK users.
- **Artifacts:** `com.google.android.gms:play-services-ads:25.6.0` and
  `com.google.android.ump:user-messaging-platform:4.0.0`, the latest stable
  releases on Google Maven when added, pinned in `gradle/libs.versions.toml`
  and used only by `:app:ads-admob`. No dynamic versions.
- **Transitives** (`./gradlew :app:dependencies --configuration
  releaseRuntimeClasspath`, 2026-12-19), new to the APK:
  `play-services-ads-api` 25.6.0, `play-services-ads-identifier` 18.0.0,
  `play-services-appset` 16.0.1, `play-services-measurement-base` and
  `-measurement-sdk-api` 20.1.2, `com.google.android.play:hsdp` 2.2.0,
  `androidx.browser` 1.8.0, `androidx.webkit` 1.12.1,
  `androidx.privacysandbox.ads:ads-adservices` and `-java` 1.0.0-beta05,
  `com.google.guava:guava` 31.1-android with `failureaccess` 1.0.1,
  `j2objc-annotations` 1.3 and `checker-qual` 3.12.0. `listenablefuture`
  resolves to `9999.0-empty-to-avoid-conflict-with-guava`. Every other
  transitive (`androidx.core`, `-datastore`, `-work`, `-room`,
  `play-services-basement` / `-tasks`, `kotlin-stdlib`, coroutines) is a floor
  the app already exceeds; the SDK raises none of them.
- **License:** the Google artifacts' POMs declare the Android Software
  Development Kit License (`https://developer.android.com/studio/terms.html`),
  proprietary Google terms; their AARs carry `third_party_licenses.txt`. The
  AndroidX artifacts, Guava, `failureaccess` and `j2objc-annotations` are
  Apache 2.0; `checker-qual` is MIT. Use of AdMob is also bound by the AdMob
  terms and policies the owner accepts with the account. Listed in
  `THIRD_PARTY_NOTICES.md`.
- **Security:** published by Google on Google Maven, fetched over HTTPS. The
  SDK runs only after a tap and consent. The merged debug manifest gains the
  non-exported `AdActivity`, `AdService`, `OutOfContextTestingActivity`,
  `NotificationHandlerActivity` and `HsdpShimActivity`, `<queries>` for
  browsers, custom tabs and MRAID intents, an optional
  `android.ext.adservices` library and the `OPTIMIZE_AD_LOADING` and
  `OPTIMIZE_INITIALIZATION` flags; no provider or start-up initializer of the
  SDK remains. `INTERNET` and `ACCESS_NETWORK_STATE` were already declared;
  the four ad-ID and Privacy Sandbox permissions are removed, so no new
  permission ships. Ad creatives run in the SDK's WebView.
- **Privacy:** Google's [Play data disclosure for the Mobile Ads SDK](https://developers.google.com/admob/android/privacy/play-data-disclosure)
  (read 2026-12-19; the page shows no date and lists 25.6.0) says the SDK
  collects and shares, for advertising, analytics and fraud prevention: the
  IP address (approximate location), product interactions (launches, taps,
  video views), diagnostics (performance, crashes) and device identifiers
  (advertising ID, app set ID), encrypted in transit. Removing `AD_ID` stops
  advertising-ID collection; the app set ID and the rest remain. Ads are
  requested non-personalized. Abastevo gives AdMob only the ticket ID. The
  Play Data safety form must declare these types for the Play build that
  carries AdMob IDs (owned by the store documentation).
- **Size:** check `verifyReleaseApkSize` and the AAB size on the first Play
  build with the SDK.
