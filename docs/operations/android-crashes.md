# Optional Android crash reporting

Keep both switches off for the initial release. No third-party SDK, stack
symbol server or credentials are required. The [contract](../product/crash-reports.md)
defines consent, admission and retention.

1. Let the normal migration and runtime grant procedure install 000520 on
   the primary and verify replication. This adds an empty table and primary
   key, with no scan or rewrite of existing tables. Verify the worker's
   retention pass for android-crash-counts even when intake is off.
2. Before enabling, review the disclosure and privacy policy and update the
   Play Data safety form. In addition to the [existing declarations](../store/play-readiness.md),
   declare first-party **App info and performance / Crash logs** and
   **Diagnostics** collected optionally for analytics (diagnosing failures),
   not shared, encrypted in transit, retained for 90 UTC days, not ephemeral.
   The report contains app version, Android API, device model, coarse screen
   category and stack symbols with line numbers. No account/device identifier
   is attached. The existing server client budget uses a separate keyed
   network digest, never joined to reports. Review normal backup expiry too.
3. Only after approval, set ANPFUEL_CRASH_REPORTS_ENABLED=true on the API
   through the regular deployment configuration for both sites. Assign the
   separate crashes.read power only to designated reviewers. Check the
   Travamentos view and aggregate counts with a synthetic staging build.
4. Build with -PcrashReportsEnabled=true only for an approved Android release.
   Without it the app installs no recorder, asks no question and sends nothing.
   With the server off a consented submission fails closed, without retry.
5. To stop intake and viewing, remove the server setting first, then ship the
   default app configuration. Retain the table and worker until the final
   buckets expire. Do not roll back migration history. The previous binary
   can ignore the additive table but cannot perform its cleanup.
