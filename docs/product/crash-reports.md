# Optional Android crash reports

B-BR-CRASH-01. Both switches default off. With the Android switch on, keep
one sanitized crash in app-private, non-backed-up storage until the next
launch (maximum age one day). Delete expired or disabled files on the first
launch after expiry or deactivation, before consent UI, even when terms are
declined. An OS-only exit must be from the current installation or update.
On Android 11+ check ApplicationExitInfo for a crash of this process; never open raw traces. Native exits without a
managed stack have no frames. On older versions use the local recorder.
Consume before prompting. Suppress a second prompt within 24 hours, including
startup loops. Keep the platform uncaught handler. Only an explicit Send
allows one attempt; dismissal, decline or a failed send leaves no retry.

B-BR-CRASH-02. Anonymous first-party diagnostic counters only. Allow version,
Android API, model, fixed screen category and up to 24 class/method/line
frames. Never include messages, file names, input, coordinates, account,
device identifiers or user content. Do not use a session. Forbid redirects.
Reject unknown fields, invalid formats and bodies over 8 KiB. Spend a separate
client budget (six per hour) before recording. Count identical reports by
server-derived signature and UTC day. Show at most 100 groups from the last
90 UTC calendar days exclusively to the owner or crashes.read. Sweep expired
buckets even when collection is disabled. Drain overdue groups oldest first
in transactions of at most 500 rows, respecting cancellation and reporting
the oldest overdue instant to the retention worker.

BUC-CRASH-01. Launch after a crash, inspect the disclosure and decline or
send. On another crash before a stable launch the next process must still
start without a repeating modal. Admins see only accepted sanitized groups.

BUC-CRASH-02. On a disposable offline Android emulator with no accounts,
install a fresh debug build with `-PcrashReportsEnabled=true` and the
matching test APK. Launch the debug app without opening any personal data.
Run the following from that emulator shell. Keep the original PID to identify
the managed crash even if the test runner stops a new process during setup.

```sh
pid=$(pidof com.anpfuel.app.debug)
test -n "$pid" || exit 1
am crash com.anpfuel.app.debug
while test "$(pidof com.anpfuel.app.debug)" = "$pid"; do sleep 1; done
am instrument -w -e crashedPid "$pid" -e class com.anpfuel.app.diagnostics.CrashAfterExitTest \
  -e checkExit first com.anpfuel.app.debug.test/androidx.test.runner.AndroidJUnitRunner
```

Repeat the crash and use `-e checkExit repeat` within the same day.
Require a managed OS exit record on API 30+, a sanitized local stack on
both versions and a single offer across both launches. The test consumes
the offer without showing a dialog or contacting the service. A stock
build must pass the same test with no argument and no diagnostic.
