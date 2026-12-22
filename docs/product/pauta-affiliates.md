# Pauta referrals

The Pauta affiliate program ships **off**. There is no automatic payout, live
referral invitation, registration by a public visitor or change in price,
editorial results, account privileges or community trust. An administrator
cannot enable the deployment switch from the panel.

## Rules

- **B-BR-PAF-01.** A disabled deployment sets no affiliate cookie, creates no
  partners or attributions, and issues no new commissions. Administrator reads
  keep the status and any historical totals available. Reversals for previously
  credited invoices remain possible after suspension.
- **B-BR-PAF-02.** Only the owner key opens the affiliate routes. No employee
  role does, and the refusal is `403 admin.forbidden`. A fresh owner session with
  a reason binds one existing active
  account to one immutable unique code (4–24 ASCII letters, digits or internal
  hyphens, uppercased) and explicitly sets 1–10,000 basis points. A revision of
  zero means creation. Later changes to rate or active status require the
  observed revision. The shared session, network fence, Origin, CSRF, request
  limits, idempotency and transaction audit apply. Reuse of a request key with
  different content conflicts. The UI shows rates as percentages.
- **B-BR-PAF-03.** A link of the form `/pauta/?ref=CODE` is a suggestion.
  Only an explicit same-origin JSON consent POST can set a 30-day signed
  Secure, HttpOnly, SameSite=Strict host cookie. The cookie carries a code
  and issue time, never a buyer or browser identifier. Consent can be withdrawn
  by POST. No lookup of valid partners is exposed through cookie issuance.
  Use a dedicated secret of at least 32 bytes. Rotation invalidates old cookies.
- **B-BR-PAF-04.** At authenticated checkout an explicit code wins over a
  cookie. An invalid, paused, missing or self-referring explicit code is refused.
  A stale, forged or ineligible cookie is ignored. Only the buyer and partner's
  active account IDs can be bound, and they must differ. Persist the checkout,
  code, buyer, source and rate snapshot in the checkout transaction. A retry
  cannot change the binding.
- **B-BR-PAF-05.** Credit only a verified Pauta invoice through the billing
  transaction, including renewals for the same checkout while the affiliate
  remains active. Rate changes affect future checkouts. Commission is
  floor((gross centavos − cumulative reversed centavos) × basis points / 10,000)
  per invoice. Duplicate invoices and repeated or older cumulative refunds have
  no additional effect. A dispute reverses the full credited basis. A dispute win requires manual review before any recredit. Billing
  serializes its canonical invoice before these callbacks, and never settles
  a previously reversed invoice again. The affiliate ledger stores an opaque
  invoice digest. No provider identifiers appear in admin results.
- **B-BR-PAF-06.** Administrative totals show attributed checkouts by source, credited
  invoices, gross, cumulative reversals and calculated net commission. The
  amounts describe accrual, never proof of payment or a payout authorization.
  The append-only financial entries and admin audit retain the information
  needed to reconcile a reversal. No IP, raw consent cookie, payment credentials,
  buyer name or address enter the affiliate tables.

## Journeys

1. **BUC-PAF-01.** Open **Afiliados** with the owner key. The disabled
   view explains why changes are unavailable. On an enabled test deployment,
   choose the account ID, code and rate, then submit with a reason. Re-read the
   saved row. Edit or pause it with the latest revision.
2. **BUC-PAF-02.** Accept or clear a suggested code, or enter one explicitly at
   checkout. A shopper without a referral uses normal checkout. Returning from
   the payment page alone earns nothing.
3. **BUC-PAF-03.** Reconcile each verified invoice and its reversals against
   the admin totals. For example, at 10% a R$ 49.90 invoice produces R$ 4.99.
   A cumulative refund of R$ 19.01 leaves R$ 3.08, and a full refund leaves zero.
   Never pay from an unverified, disputed or stale balance.

The administrative view is at `/admin/affiliates/`. The independent
`ANPFUEL_PAUTA_AFFILIATES` switch defaults to false. Only a separately
reviewed environment may enable it with a dedicated, randomly generated
`ANPFUEL_PAUTA_COOKIE_KEY` of at least 32 bytes.

Activation is a separate decision. Review the partner terms, rate, privacy
notice, accounting retention and settlement procedure before enabling it.
