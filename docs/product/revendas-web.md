# Abastevo Revendas on the web

A buyer comparing two vehicles should be able to check the fuel or charging
budget for their own mileage before deciding. A dealership can give the
buyer a branded explanation of the same calculation to take home and edit.

## Rules

- **B-BR-REV-WEB-01.** The comparison is public. Display the two inputs,
  monthly, yearly and selected-period energy costs and their difference.
  Support gasoline, ethanol, diesel and electricity with explicit units.
  Defaults are editable examples, never market prices or official vehicle
  ratings. Exclude purchase price, financing, insurance, taxes, maintenance
  and depreciation. State these limits before any export. No promise of
  savings, range or total ownership cost.
- **B-BR-REV-WEB-02.** Use the buyer's inputs locally until an explicit
  sharing or generation action. Validate formatted values, clear stale
  results after edits, treat tied costs as ties and give accessible error
  messages. No identifiers, license plates or private customer notes are
  needed. Links open the free calculator. A buyer needs no account.
- **B-BR-REV-WEB-03.** The optional Revendas subscription costs BRL 79.90
  per month. Disclose the recurring charge and management path before the
  checkout. Only backend-confirmed subscribers can issue branded materials.
  A redirect cannot unlock an export. Keep keys and session proofs out of
  browser storage, URLs, logs and generated materials. Clear the private
  workspace when the user leaves, exits or loses authorization.
- **B-BR-REV-WEB-04.** Serve a canonical Portuguese page accessible through
  the home and navigation. Static HTML explains the example, method,
  limitations and plan without JavaScript. Preserve native controls, clear
  focus, mobile reading order, high contrast and reduced motion.

## Journeys

1. **BUC-REV-WEB-01.** Enter a typical monthly distance and compare two
   vehicles. Change an energy type and verify the unit, rates, break-down
   and chosen period. A zero difference is not a recommendation.
2. **BUC-REV-WEB-02.** Sign in with an existing account or create a free key
   and guard it. Review the price and recurring terms before proceeding to
   hosted Stripe checkout. Retrieve subscription status and manage renewal.
3. **BUC-REV-WEB-03.** An active seller confirms their store identity,
   generates a branded printable comparison and WhatsApp image, and shares
   the public simulation. A recipient can adjust the supplied assumptions
   for free. The seller can reuse their store identity on the next visit.
