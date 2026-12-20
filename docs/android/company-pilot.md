# Abastevo Empresas on Android

## Company access and the manager handoff

B-BR-EMP-ANDROID-HOME-01. Profile keeps the existing membership gate. The invitation screen gives an already approved member an explicit way to look up companies, even after a device remembered an empty membership list. The lookup requires sign-in and connectivity. Opening the company website never confirms a membership or transfers a session. In the panel, sign in separately and choose the intended company.

B-BR-EMP-ANDROID-HOME-02. The currently confirmed context can display one company panel shortcut when the selected membership has a recognized management or review hint. A list response never supplies these hints. Only the current signed context read can supply them. An incomplete or malformed hint list leaves the shortcut hidden. Keep the guide in memory only and withdraw it while unconfirmed, busy, locked, offline or denied. The URL is fixed and contains no organization, user, invitation, session or permission data. All decisions remain on the web and the server validates the account, scope and role on every request.

B-BR-EMP-ANDROID-HOME-03. A web management hint cannot grant or remove an Android field right. Keep the assigned asset, trip, checklist, expense, fueling and pending-send flows under the existing device custody, enrollment, lifecycle and server checks. Use the shared monochrome action, contrast, shape and grouping rules. Keep the current organization and pending work easy to find, including at large font sizes.

## Pilot data and rollout

B-BR-EMP-ANDROID-HOME-04. The server assigns the data mode per company. Allow exactly `SYNTHETIC` (demonstration data only) and `PILOT` (admin-approved free pilot with internal operational references). For compatibility only a missing mode on a company selector defaults to synthetic. A malformed or unknown mode refuses that response. A decision must match its invite preview, and context-bound reads carrying a mode must match the selected company. The mode is never a grant.

Use only internal operational references in the pilot. Keep personal documents, sensitive information, receipt photos and employee location out of the pilot. Play builds disable company receipt capture, extraction and employee tracking even if an old build switch is set. Personal features and previously queued deliveries retain their existing boundaries.

## Verification

Use synthetic accounts and records only. Never attach a personal device to pilot tests.

1. From Profile, open Join a company. Check that the application button opens exactly `https://abastevo.com.br/empresas/`. Returning to the app cannot create a membership. With no browser available, the app shows the same public URL.
2. With a signed-in account whose last lookup had no memberships, choose View my companies after approval. A list can suggest an organization, but the current read and device check must succeed before field access. With an invitation, verify the company, data mode and granted roles before consenting. A pending acceptance still requires the company's confirmation.
3. Select a current manager membership. The panel action must use a separate browser session. Switch to a driver membership or disconnect. The action disappears. A delayed click from the previous account cannot open it.
4. For the driver, inspect assigned vehicles, open trips and checklists, save a manual fueling or expense, and check the pending count in Synchronization. Reconnect and confirm the server result for that same company. A locally saved operation is never evidence of server acceptance.
5. Repeat with a demonstration company. Its notice must explicitly require synthetic data. Neither Play mode may offer employee tracking, camera, image import or receipt extraction. An internal build can expose these tools only to a synthetic context with the individual rollback switches enabled.

The JVM checks cover selection, gate failures, request/response fixtures, presentation policy, browser handoff, localization and palette contrast. Device navigation, keyboard, large-font layouts and successful delivery to a deployed pilot require separate device evidence.
