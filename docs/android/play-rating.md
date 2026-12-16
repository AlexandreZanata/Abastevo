# Google Play rating card

Rule: [B-BR-REVIEW-01](../product/notifications.md#b-br-review-01-google-play-rating-request).
Code: `review/PlayReviewRequest.kt` (app), `DriverEngagementRule` (domain),
`DriverEngagementStore` (data).

- `BuildConfig.PLAY_STORE_BUILD` is true only with `-PandroidDistribution=play`.
  The GitHub build never calls the library.
- `HomeScreen` claims the moment on resume. The visit flag is in memory, so a
  cold start cannot trigger the card.
- The request date is stored right before `launchReviewFlow`, because Play does
  not say whether the card appeared. If Play returns no review data, nothing is
  stored and the next visit may try again.

## Check it

Emulators without the Play Store and locally installed builds cannot show the
card. Use [internal app sharing or an internal test track](https://developer.android.com/guide/playcore/in-app-review/test)
with an account that has not rated the app: open a station list on two
different days and go back to Explorar.

## Dependency review: Play In-App Review

- **Need:** the card is the only way to rate without leaving the app, and Play
  ranks apps by rating. A link to the listing is the alternative Google names
  for a button, which this rule does not add.
- **Artifact:** `com.google.android.play:review:2.0.2`, the latest release on
  Google Maven when added, pinned in `gradle/libs.versions.toml` and used only
  by `:app`. `review-ktx` is not used; two callbacks do not need it.
- **Transitives (POM):** `com.google.android.play:core-common` 2.0.4 is new.
  `play-services-basement` 18.4.0 and `play-services-tasks` 18.2.0 are floors
  the app already meets.
- **License:** [Play Core Software Development Kit Terms of Service](https://developer.android.com/guide/playcore/license),
  proprietary Google terms. The AAR carries `third_party_licenses.txt`. Listed
  in `THIRD_PARTY_NOTICES.md`.
- **Security and privacy:** published by Google and fetched over HTTPS. The
  merged manifest gains one non-exported activity
  (`PlayCoreDialogWrapperActivity`) and no permission. The app sends no account,
  price or location to the library. The rating and comment go from the driver
  to Google Play ([Google's data safety note](https://developer.android.com/guide/playcore/in-app-review#data-safety)).
