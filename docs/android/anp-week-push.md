# New ANP week push

Rule: [B-BR-NOTIF-07](../product/notifications.md#b-br-notif-07-new-anp-week-notice).
Decision: [ADR-029](../decisions/029-push-delivery-from-the-vps-through-fcm.md).
Code: `push/` (app), `SyncWorkScheduler.enqueueWeekNoticeSync` (data).
Server side: [Push delivery](../operations/push-delivery.md).

- `FirebaseSetup` starts Firebase by hand from `BuildConfig.FIREBASE_*`, and
  only when `BuildConfig.PLAY_STORE_BUILD` is true and the values are set.
  The manifest removes `FirebaseInitProvider` and turns messaging auto-init
  off, so a device that never joins the topic gets no FCM token.
- `WeekNoticeTopic.reconcile` runs at every start and whenever an activity
  starts. It joins topic `anp_week` while Android lets the app post
  notifications, and joins again every 7 days in case FCM rotated the token.
  When notifications stop, it unsubscribes, deletes the token and turns
  auto-init off again. The join time lives in SharedPreferences, which OS
  backup excludes.
- **B-BR-NOTIF-07 / BUC-NOTIF-PREF-01.** An existing join marker with the wrong
  storage type has an unknown timestamp. Recheck it as a stale membership.
  Reading it does not grant consent. If notifications are disabled, the next
  reconciliation must still leave the topic. An absent marker remains absent.
- `AnpWeekMessagingService` hands the data message to `WeekNoticeReceiver`. A valid notice for a week
  newer than the local alert baseline schedules the automatic sync after a
  random 0–30 minute wait, with the same network rule as the daily sync. The
  import then runs the B-BR-NOTIF-05 evaluation, which posts the alert.
- The app never sends the token to the Abastevo server.

## Build values

The Play bundle build passes four repository variables, which the build
validates and accepts only together. They come from the Android app
registered in the Firebase console (`com.abastevo`).

| Gradle property | Repository variable | Example shape |
| --- | --- | --- |
| `firebaseAppId` | `ANPFUEL_FIREBASE_APP_ID` | `1:123456789012:android:0a1b2c…` |
| `firebaseProjectId` | `ANPFUEL_FIREBASE_PROJECT_ID` | `abastevo-push` |
| `firebaseApiKey` | `ANPFUEL_FIREBASE_API_KEY` | `AIza…` (39 characters) |
| `firebaseSenderId` | `ANPFUEL_FIREBASE_SENDER_ID` | the number inside the app ID |

They ship in every APK, as `google-services.json` would, so they are not
secrets. Restrict the API key in Google Cloud to the Android app
(`com.abastevo` plus the Play app-signing SHA-1) and to the Firebase
Installations and FCM Registration APIs. Without the variables the bundle
builds as before and the app never starts Firebase.

## Check it

1. Install the Play build from an internal test track and allow notifications.
2. Open the app once: it joins the topic.
3. [Send a test notice](../operations/push-delivery.md#send-a-test-notice)
   for a week the device does not have yet.
4. Within 30 minutes the sync runs. If the import brings a newer week, the
   usual alert appears.

## Dependency review: Firebase Cloud Messaging

- **Need:** Android delivers a server push to an app only through FCM.
  Without it, the alert waits for the daily periodic sync, up to a day late.
  OneSignal also needs FCM underneath and adds a third party (ADR-029).
- **Artifact:** `com.google.firebase:firebase-messaging:25.0.1`, pinned in
  `gradle/libs.versions.toml` and used only by `:app`. 26.x raises the
  shared `transport-runtime` from 3.1.8 to 5.0.0 under Play Billing and ML
  Kit. 25.0.1 keeps the stack those libraries already use. Move to 26.x when
  they move.
- **Transitives (resolved graph diff):**
  - New: `firebase-common` 22.0.1, `firebase-installations` 18.0.0,
    `firebase-datatransport` 18.2.0, `firebase-iid-interop`,
    `firebase-installations-interop`, `firebase-measurement-connector`,
    `play-services-cloud-messaging` 17.2.0, `play-services-stats` 17.0.2,
    `kotlinx-coroutines-play-services` 1.9.0, and three DataStore artifacts.
  - Patch or minor bumps of artifacts the app already had: DataStore
    1.1.1 → 1.1.7 (it stores the preferences), `transport-runtime`/`cct`
    3.1.8 → 3.1.9, `transport-api` 3.0.0 → 3.1.0, `firebase-components`
    16.1.0 → 19.0.0 (also used by ML Kit), `error_prone_annotations`.
  - No Analytics, Crashlytics or advertising ID artifact.
- **License:** Apache License 2.0 (the Firebase Android SDK is open source);
  `play-services-*` artifacts under the Android SDK License. Listed in
  `THIRD_PARTY_NOTICES.md`.
- **Security and privacy:**
  - Published by Google and fetched over HTTPS.
  - The merged manifest gains `com.google.android.c2dm.permission.RECEIVE`
    and the library's `FirebaseInstanceIdReceiver`. That receiver is exported
    but guarded by `com.google.android.c2dm.permission.SEND`, which only
    Google Play services holds.
  - Delivery metrics export to BigQuery stays off.
  - Google receives the FCM token and the Firebase installation ID. The
    Abastevo server receives neither. The privacy policy (section 3) and
    the Play Data safety form declare this.
  - Messages carry no personal data, and the app ignores any message that
    is not a valid notice.
