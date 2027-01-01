# Android first-use terms acceptance and consent confirmation

Scope: Android only; no backend change.

This document owns the first-use acceptance. The optional training consent
stays owned by B-BR-CS06 in
COMMUNITY_SAFETY_EXECUTION_PLAN
and AI_TRAINING_IMAGE_CONSENT_PLAN; only
its confirmation step is refined here.

## Behavior contract

- **B-BR-TA01 — Terms come first.** GIVEN no acceptance record for the current
  document versions, WHEN the app opens, THEN the only content is the terms
  screen: what is being accepted, links to the complete Terms of Use and
  Privacy Policy, their versions, one unticked box and the accept action. No
  other screen, navigation or deep link is composed before acceptance. The
  accept action stays disabled until the box is ticked; the box is never
  pre-ticked. Declining closes the app and records nothing.
  The box and both actions stay in view at the bottom while the text above
  scrolls, so a ticked box never leaves the driver without a visible way on.
  The document links come first in that text. On a window too short to show
  them above the actions, or with large text, the whole screen scrolls instead:
  the links are never traded for the button.
- **B-BR-TA02 — The record.** Accepting stores the Terms of Use version, the
  Privacy Policy version and the acceptance instant (UTC epoch milliseconds) on
  the device. Nothing else is stored: no name, account, key, location or device
  identifier. The record is never logged and never sent by this feature. An
  acceptance without a tick, without a positive instant or for versions other
  than the current ones is refused.
- **B-BR-TA03 — Versions.** The accepted versions are the identifiers published
  on the public documents: the Terms of Use "Última atualização" month
  (`2026-12` for Revendas, the pilot and Abastevo Pauta, previously `2026-11`
  since the 2026-11-15 objectionable-content and report/block update,
  B-BR-SAFE-09; `2026-10` before) and the Privacy Policy version (`1.7` for
  optional private OCR evaluation, which still requires separate consent and an
  individual photo selection, previously `1.6` for
  the 12 months of the repeated-photo record and what the auditor of a company
  sees, previously `1.5` for the city price radar, B-BR-NOTIF-11, and help reports and their files,
  previously `1.4` for Abastevo Coins, `1.3` for Pauta billing and the regional
  aggregates, `1.2` for Revendas and the pilot, `1.1` since the 2026-12-19
  rewarded-ads disclosure, B-BR-ADS-08; `1.0` before). The help reports section
  of the terms keeps the month: the new policy version already asks for a new
  acceptance. When either public
  document changes, the constant changes with it and every earlier record stops
  being current: the terms screen returns and says the documents changed. A
  unit test compares the constants with `landing/static/termos/index.html` and
  `landing/static/privacidade/index.html`.
- **B-BR-TA04 — Revocable.** Privacy shows the stored record (versions and
  local date and time) and a "revoke acceptance" action behind a confirmation.
  Revoking deletes the record and returns to the terms screen at once. It does
  not delete the account or server data; those keep their own paths (account
  deletion, training-consent revocation).
- **B-BR-TA05 — Not a consent for optional processing.** Accepting the Terms
  of Use and acknowledging the Privacy Policy is the condition to use the app.
  It never grants the optional training consent, never ticks it and never
  changes what the server holds. No "general advance consent" is introduced
  (B-BR-STOREPRIV-01).
- **B-BR-STOREPRIV-01 — No general advance consent.** Accepting or revoking
  the mandatory Terms of Use and Privacy Policy is stored in its own preference
  record (`TermsAcceptancePrefsStore`) and never grants optional processing
  consent (such as training data consent in `TrainingConsentStateStore`) and
  never cancels or alters a queued offline revocation.
- **B-BR-TA06 — Corrupt or foreign data.** An unreadable, partial, future-dated
  or blank stored record counts as no record.

### B-BR-CS06 refinement — confirming the optional training consent

The complete training terms and the unticked box are shown together in one
modal. Ticking is possible there, and "accept and record" sends the grant for
exactly the displayed version and digest. Closing the modal, or ticking without
accepting, sends nothing. On the Privacy card the box opens that modal while
the complete document has not been displayed for the current owner and terms;
a tap is never a no-op. The server stays the only record of the grant: the
card shows the server's state, terms version and decision time, and offers
revocation at all times. Collection remains OFF.

The document and decision area scroll independently. In short windows and
at double font size, reserve room for the document and keep the entire
reading action reachable above system navigation. Scrolling, closing and
changing orientation never count as acceptance.

## Use cases

- **BUC-TA01:** first open → terms screen → tick → accept → app. Test: no tick
  refuses, decline records nothing, record carries versions and instant.
- **BUC-TA02:** a later open with a current record goes straight to the app; a
  changed document version, a corrupt record or a future-dated record returns
  to the terms screen.
- **BUC-TA03:** Privacy → revoke acceptance → confirmation → terms screen;
  cancelling the confirmation keeps the record.
- **BUC-CS05 (refined step):** Privacy → box or "read the complete terms" →
  modal → tick → accept → server grant → card shows the server state; later
  revoke → server revocation.

## Known limits

- The record is device-local. A signed-in account does not carry it to another
  device, and the server keeps no proof of the first-use acceptance. A
  server-side account record needs a backend contract and is not part of this
  task.
- The gate is a UI gate. Background work that the application schedules at
  process start (for example the pending-revocation retry) is not held back.
- The document links point at the staging host, like the existing Privacy
  links.
