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
