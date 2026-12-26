# Station feedback on intermittent connections

## B-BR-COM-OFFLINE-01 — Keep a private, bounded intent until confirmed

The offline terms remain [DRAFT / NOT_ACTIVE](terms-pt-br.md). This is
disabled by default. Only a synthetic debug build with
`-PstationFeedbackOfflineEnabled=true` and the existing feedback switch can
queue a station comment, vote on a comment, or report a comment. No change
to ratings, replies, forum posts, reporting a person or proof of a price.

1. Freeze the validated write **before** attempting delivery. Keep a random
   UUID, action, target, exact content and, for votes and reports, the
   revision actually shown. No credential, GPS, photo or actor in WorkManager
   input. Bind each intent to server, account and login family. The app
   encrypts it with Android Keystore in private, backup-excluded storage.
   Limit to 100 intents, 8 KiB each and 24 hours of retry eligibility. Fail
   visibly on a full disk, damaged file or unavailable key. Do not evict an
   unexpired intent to acknowledge a new one.
2. Only an explicit positive response to `GET /v1/feedback/capabilities`
   allows sending. Recheck both flags and the active login before sending,
   including after refresh. Use fresh session credentials, the same
   `Idempotency-Key`, `offline: true` and the original `expected_revision`
   where applicable. Unknown capability, outage or ambiguous delivery
   leaves the command pending. Never downgrade an offline attempt to the
   old endpoint shape. Process restart resumes pending work.
3. A confirmed receipt or a terminal refusal retires the attempt. If local
   cleanup fails after acknowledgement, keep the same operation identity
   for recovery and report the server result to the original member. A changed,
   moderated or missing target must not inherit the original vote or report.
   Drop old comment snapshots on reconnect, refusal or successful delivery.
   Fresh first pages replace previous results. Offline copies have dates.
   Purge the signing-out account's pending copies on local erasure.
4. Roll back by rebuilding without the offline switch. Neither a build flag
   nor a test authorizes release. Retention, disclosure, consent and release
   verification remain separate prerequisites.

## BUC-COM-OFFLINE-01 — Lost reply

A synthetic member writes while disconnected. Show pending only after the
sealed file is committed. Reopen without a network and retain that attempt.
Another account cannot send it. Reconnect as the original member. If the
reply is lost after the server commits, retry with the original operation
identity. A confirmed duplicate leaves one effect and no unsent copy.

## Reproduce the process boundary on an isolated emulator

Use the data module's instrumentation APK. Confirm the installed test
package and runner with `adb shell pm list instrumentation`. Select an
isolated emulator using `ANDROID_SERIAL` before running these commands.
The ordinary CI invocation omits `stationFeedbackPhase`, uses a temporary
directory and exercises the complete in-process scenario.

```sh
./gradlew :data:assembleDebugAndroidTest
adb install -r data/build/outputs/apk/androidTest/debug/data-debug-androidTest.apk
adb shell am instrument -w -r -e class com.anpfuel.data.repository.StationFeedbackDeviceTest -e stationFeedbackPhase persist com.anpfuel.data.test/androidx.test.runner.AndroidJUnitRunner
adb shell am force-stop com.anpfuel.data.test
adb shell am instrument -w -r -e class com.anpfuel.data.repository.StationFeedbackDeviceTest -e stationFeedbackPhase recover com.anpfuel.data.test/androidx.test.runner.AndroidJUnitRunner
```

Require `OK (1 test)` from both invocations. Keep app storage and the
Keystore intact between them. The first process sees an outage, persists
one sealed synthetic comment and checks that the real worker requests
retry. Recovery requires the first process's marker and a different process
ID. It runs without submitting a new command. Another account cannot
deliver it. The original account sends the original operation, target and
text once across two worker runs. Recovery erases the isolated fixture.
HTTP is intercepted in the test process. This exercises Android storage,
Keystore and the worker across processes, independent of radio behavior,
WorkManager scheduling and backend deduplication.
