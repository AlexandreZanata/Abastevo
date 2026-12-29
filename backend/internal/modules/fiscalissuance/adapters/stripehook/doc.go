// Package stripehook receives test-mode Stripe events for Abastevo Fiscal.
//
// B-BR-FIS-BILL-001 requires an authenticated, version-matched snapshot from
// the shared merchant. Only the fiscal scope and approved BRL monthly offers
// can contribute to a subscription. No individual event grants access.
//
// BUC-FIS-BILL-01 authenticates the original request and forwards a normalized
// observation for transactional recording before acknowledging delivery.
// The sink deduplicates by EventID and PayloadHash, hashes private references,
// resolves order independently of delivery and quarantines invalid facts.
// Signatures cover the original bytes. The evidence hash ignores delivery
// count, key order and whitespace while preserving the event's contents.
// Signed events for other products are acknowledged without recording them.
//
// Checkout supplies Session, PaymentLink, ClientReference, Customer,
// Subscription, Invoice, Plan and Amount. Under B-BR-FIS-026 the sink must
// bind the signed provider link to its reservation and independently verify
// the browser-controlled reference. Keep even a link-only invalid checkout
// for scoped quarantine. Never use the reference to select a different owner.
//
// An expired checkout session supplies the same references without a
// Customer, Subscription or Invoice (B-BR-FIS-110). It can only close an
// unpaid reservation. An invalid one keeps its link and has no effect.
//
// Subscription changes supply Customer, Subscription, latest
// Invoice when present, Plan, Amount, period, native Status and Cancelling.
// Invoice facts supply Customer, Subscription, Invoice, Plan, Amount, Initial,
// period, native Status and PaidUnix for paid invoices. Unix times are seconds
// and amounts are BRL centavos. The customer return URL carries no authority.
//
// Invoice payments relate an Invoice to a PaymentIntent. Their plan is only
// an amount match. Refunds carry Charge, PaymentIntent, original Amount and
// cumulative Refunded. Disputes carry Charge, PaymentIntent, Dispute, Amount,
// Status and Disputed. These unscoped facts must remain inert until joined to
// the exact scoped invoice and binding. Valid means the shape and applicable
// offer checks passed. No raw payload, customer contact or metadata is sent
// to the sink. Persist only digests of the opaque IDs and reference.
//
// See docs/enterprise/fiscal/stripe-operations.md and infra/stripe/fiscal.py.
package stripehook
