# Android and iOS stay equal

The iPhone app is the same product as the Android app. This contract says what
that means, who keeps it true and how a test proves it
([decision 034](../decisions/034-android-main-is-the-base-of-the-ios-app.md)).
The behavior of each journey is in [PARITY.md](../../iosApp/PARITY.md).

| File | What it holds |
|------|---------------|
| [parity-register.json](parity-register.json) | Which iOS files answer to which Android files, what is missing and what differs on purpose |
| [screen-order.json](screen-order.json) | The texts that each screen shows in the same order on both sides; written by the command |
| [contracts/testdata/parity/](../../contracts/testdata/parity) | Rules with their input and result, run by Kotlin and by Swift |
| [scripts/ios_parity/](../../scripts/ios_parity) | The command `python3 scripts/ios_parity` and its tests |

## When you change Android

Run `python3 scripts/ios_parity check`. If it names your change, do one of these
in the same pull request:

1. **Change iOS too.** Nothing else to do.
2. **Say what it means for iOS**, with the `record` line that the check prints:

| The iPhone app | Command, after `python3 scripts/ios_parity record UNIT` |
|----------------|---------|
| must follow later | `--pending "what is missing" --risk high` (or `medium`, `low`) |
| already does it | `--equivalent "why"` |
| stays different on purpose | `--different "what" --why "reason"` |
| is not concerned | `--not-ios "reason"` |

A text that changed is copied to iOS in all eight languages with
`python3 scripts/ios_parity texts --write`. A new screen needs its name and its
iOS files in the register, then `python3 scripts/ios_parity order --write`.
`python3 scripts/ios_parity pending` prints what is still missing, the most
important first.

## Rules

**B-BR-PARITY-01 · Android on `main` is the base.** The Kotlin code decides what
is right, never an old picture or a document. When iOS is better, change Android
first or record the difference.

**B-BR-PARITY-02 · What is equal and what may differ.** Equal: rules, numbers,
limits, texts and their translations, requests and answers of the API, the order
and the states of each screen, colors, fonts and sizes. Different on purpose:
navigation and gestures of iOS, pickers and permission dialogs of the system,
Apple Maps in place of the map engine and its downloads, StoreKit in place of
Play Billing, Sign in with Apple, and what the system draws by itself. Every
other difference needs an item in the register with its reason.

**B-BR-PARITY-03 · Texts.** Every text that Android can show exists on iOS with
the same words in the eight languages, under the key `android.NAME` or another
one, or an item of the register names it. A text that Android dropped leaves iOS.

**B-BR-PARITY-04 · The gate.** `check` compares the branch with `main`. A unit
whose Android side changed for the user needs a change of its iOS files or a
record. A record holds the fingerprint of the change it saw, so a later change
of the same unit asks again. Quick verification runs it, so a pull request
without an answer does not merge.

**B-BR-PARITY-05 · What counts as a change.** Texts, values with their unit,
constants, comparisons, branches, calls, requests, pictures and the order of the
blocks. What does not count: comments, layout of the code, names, moved or
renamed files and functions, previews, tests, logs, state plumbing and build
files. A refactoring passes without a record. Only a file that the register
names (a screen, a theme file, the single file of a unit) needs its new name
there, and the check says so.

**B-BR-PARITY-06 · Shared rules.** A rule with a number in it belongs in
`contracts/testdata/parity`, one line per case. `SharedRulesTest` (Kotlin) and
`SharedRulesTests` (Swift) read the same files, and an unknown rule name fails.
Each example of `contracts/testdata` that an Android test reads is read by an
iOS test too, or the register says why not.

**B-BR-PARITY-07 · Screens.** The texts of `screen-order.json` stand in the same
relative order on both sides: moving a section on both passes, on one fails. What
a screen offers on Android (loading, pull to refresh, dialog, switch, slider,
text field) exists on iOS. Empty, error and offline states are proven by their
texts.

**B-BR-PARITY-08 · Look.** The `look` list of the register pairs the color, font
and size names of both apps. Their values are equal.

**B-BR-PARITY-09 · Only open work.** An item leaves the register in the change
that settles it, and the check asks for it when a listed text or example arrived.
No dates, no history, no list of what was done. Work of iOS that Android does not
have either belongs in [ROADMAP.md](../../ROADMAP.md).

## What this does not prove

The check reads sources. It does not run the iPhone app, so it proves neither
pixels, focus and gestures nor camera, purchases and notifications. A change of
any iOS file of a unit answers for the whole change of that unit: whether it was
the right one is for the review and for the tests of
[ios.yml](../../.github/workflows/ios.yml), which need a Mac.
