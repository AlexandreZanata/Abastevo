# Revendas and the enterprise pilot

## Scope and business rules

* B-BR-REV-01. Anyone may compare two vehicles by distance, price per unit and consumption over a month, a year and one to ten years. Calculate in BRL using integers. Fuel or energy expenses are estimates. Registration, payment, location and purchase details are unnecessary.
* B-BR-REV-02. One monthly Revendas subscription costs BRL 79.90 per account. Only a confirmed, current, correctly scoped Stripe payment enables publishing. A checkout, redirect, portal visit or unrelated product never grants access. Cancellations at term preserve paid time. Billing must be recoverable after interruptions and repeated notifications. Personal Premium and enterprise permissions remain independent.
* B-BR-REV-03. The first published proposal binds the store name for the paid period. A confirmed proposal contains just the display name and two vehicle configurations. Require explicit consent before issuing an unguessable public link. Links expire after 90 days, remain usable after subscription expiry and can be withdrawn sooner by their owner. Suppress deleted accounts and remove their proposals. Never put buyer contact data, account identifiers or payment details into a shared proposal.
* B-BR-EMP-01. A new pilot organization accepts a versioned pilot declaration. Earlier synthetic organizations and their fixtures retain their original scope. An administrator must explicitly enable the enterprise capability before activation. No payment, public comparison, sign-up or owner action grants this capability. Revocation must deny further operational writes.
* B-BR-EMP-02. Existing organization proof, fresh session checks, permission, membership, audit and row isolation remain mandatory. Expose the immutable mode only through authorized responses. Use internal identifiers for fleet and staff. Block employee tracking, document collection and sensitive media for pilot use. Do not convert historical records or enroll real companies in tests.

## Journeys and evidence required

* BUC-REV-01. Compare gasoline and electric costs locally. Change one assumption, check the totals and open the app link.
* BUC-REV-02. Log in, begin one checkout, return before and after confirmation, publish a branded proposal, reopen the buyer link, export and revoke. Exercise mismatched payment, duplicate notifications, competing owners, invalid data, logout, renewal and expiry.
* BUC-EMP-01. Apply on the website, see pending status, attempt activation before approval, grant access using the operator command, activate, manage a fleet and verify scoped field access. Confirm denial to an unrelated account and after withdrawal.
* BUC-EMP-02. Select the organization on Android, distinguish manager permissions from field authorization, use the approved field workflow and return to personal use. No credentials in web links. Release verification is separate from simulated journeys.

The services are independently switchable. Keep the paused editorial product outside this batch.
