# 034 — Android on `main` is the base of the iPhone app

- **Status:** Accepted (owner decision, 2026-12-23)
- **Related:** [Android and iOS stay equal](../ios/parity.md), [iOS journeys](../../iosApp/PARITY.md)

## Context

The iPhone app was brought level with Android once, by hand. Android then kept
changing every day, and nothing said so to the iPhone app: of 14 real changes,
the checks of that time noticed one, a new screen. Its Swift tests need a Mac and
do not start for a change of Android files.

## Decision

1. **Android on `main` is the base.** Whoever changes it adjusts the iPhone app
   in the same change, records what is missing, or says why it is not concerned.
2. **One register** holds the pairs of files, the open work and the differences
   on purpose. Lists for people are printed from it and never kept by hand.
3. **A check without a Mac** compares the content of both apps in Quick
   verification, which every merge needs. It reads what a user could notice, so a
   refactoring costs nothing.
4. **Shared rules live in one file** that a Kotlin and a Swift test both run.

## Consequences

- An Android change costs a few minutes more: a Swift change, or one command with
  a reason.
- Work may stay pending. The list makes that visible; it does not decide when it
  is done.
- The check reads sources with its own small reader of Kotlin and Swift. Unusual
  code may ask for a record without need. The answer is the record, or a better
  reader with a test, never a skipped check.
- Equal sources do not prove equal pixels. The tests of `ios.yml` and a real
  device still do that.

## Alternatives

- **Shared Kotlin code for both apps:** removes the cause for the rules only, and
  asks for a rewrite of a finished Swift app.
- **Comparing pictures of both apps:** needs a Mac for every Android change and
  fails for each difference that is there on purpose.
- **A checklist in the pull request:** nobody has to read it, so it drifts.
