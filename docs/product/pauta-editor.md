# Abastevo Pauta web editor

## Audience and rules

One local newsroom uses a weekly fuel survey for a site story, radio script
and social post. Editors often have to retype the same date, sample size and
prices in each format. The editor keeps all outputs on one source edition.

- **B-BR-PAUTA-WEB-01 — Discovery.** The public, Portuguese-first `/pauta/`
  page explains the product, cost, coverage limits and workflow even without
  JavaScript. Home pages and project footers link to its canonical address.
  The authenticated editor shares that route and never puts private content in
  indexed HTML, analytics, query strings or persistent browser storage.
- **B-BR-PAUTA-WEB-02 — Try before purchase.** A source-labelled example
  shows how a local story is made without requiring payment, personal data
  or card details. The public ANP portal, price pages and participation stay
  free. The paid offer covers preparing new editions for a newsroom.
- **B-BR-PAUTA-WEB-03 — Editorial integrity.** Each output names the survey
  period, municipality, station count, ANP source and Abastevo calculation.
  Compare the range of a single sample for one volume, never claim savings,
  a live price, a national ranking or a change across different samples.
  The editor must review the result before publishing. No automatic posts.
- **B-BR-PAUTA-WEB-04 — Purchase and access.** One subscription at R$49.90
  per month covers a brand and up to two cities per term. The server decides
  the price, permitted selection, sale availability and paid access. A browser
  return cannot grant access. Send card entry and subscription management to
  the expected hosted Stripe origin only. Clear stale private content when
  switching users, leaving, losing authorization or expiring.
  Use the existing short-lived `company_web` account-key family (15 minutes,
  non-refreshable, counted only within the access window). Pauta keeps only
  its family ID and access token in memory, never exchanges a company cookie
  and revokes only this family on exit. A dropped page-hide request must not
  consume a standard app session for the whole refresh lifetime.
  Accept both raw account keys and the grouped key shown in Android.
- **B-BR-PAUTA-WEB-05 — Accessibility.** Keep the text equivalent for the
  graphic, a copy fallback, keyboard operation, responsive controls and
  explicit unavailable and retry states. Ordinary anonymous use introduces no
  tracking or referral cookie.

## Journeys

- **BUC-PAUTA-WEB-01.** A visitor discovers the plan from the home page,
  tries the free example, checks the source and decides whether to sign up.
- **BUC-PAUTA-WEB-02.** A signed-in editor reviews the recurring terms,
  continues to Stripe and waits for server confirmation on return. The editor
  can later manage the subscription with the email supplied to Stripe.
  Before cancellation, prompt the editor to check the exact subscription name
  and contact support for a duplicate or mismatch without sharing secrets. Warn
  against a second payment during reconciliation. A pending checkout requires
  explicit confirmation that no charge succeeded before reopening. Even if
  the account is inaccessible or the charge is unlinked, show receipt and
  support guidance. Subscription cancellation before the first receipt must
  never enable an unsupported replacement checkout.
- **BUC-PAUTA-WEB-03.** A subscriber selects an eligible city and a volume.
  They review the prices and date, copy the news story, radio script or
  caption and download the branded PNG. Edition changes replace all formats.
