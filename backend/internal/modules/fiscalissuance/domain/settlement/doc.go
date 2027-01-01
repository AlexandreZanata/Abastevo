// Package settlement resolves Abastevo Fiscal subscription access from
// previously authenticated and normalized test-mode Stripe observations.
//
// B-BR-FIS-BILL-002. Bind the reserved reference to exactly one successful
// checkout created in [issued, issued+1800) Unix seconds. The sink must
// deduplicate retries of one authenticated payload and supply all related
// events, including competing bindings and payment links. Never pass a
// truncated set. Only digests of identifiers enter this package. While an
// unbound reference is fresh, only its original owner command may resume.
// At expiry a missing webhook requires review until B-BR-FIS-110 or 111
// closes the reservation. A late signed event created
// within the reservation window can still reconcile that reservation.
//
// BUC-FIS-BILL-02. Resolve the subscription as of server time, independent
// of delivery order. The initial invoice and the current period's invoice
// must each have an exact payment-intent link. All amounts are BRL centavos.
// Event creation time orders snapshots. Conflicting observations in one
// second require review, except the first payment: active replaces
// incomplete for the same term and invoice, and still needs the paid
// invoice. A successful payment can supersede a strictly earlier failure
// of the same invoice. A scheduled cancellation retains the paid period.
// After that period, require review until a signed terminal state or
// settled renewal arrives. Only confirmed termination reopens checkout.
// Any unresolved or lost dispute of a linked payment requires review, and
// so does a refund, except a full one after termination (B-BR-FIS-113). An
// unlinked adjustment has no authority.
//
// B-BR-FIS-112 / BUC-FIS-112. For a short time after a fully paid term ends,
// Grace keeps that term while its renewal evidence is absent or incomplete.
// Adverse or contradictory evidence refuses it.
//
// Only related observations created between issuance and now, inclusive,
// can contribute. A paid time must fall within the invoice's half-open
// interval, on or after reference issuance and no later than event creation.
// The original term must cover checkout completion. Each later paid term
// needs its own invoice and intent. An active subscription must name the
// current invoice and match its exact interval. Equivalent snapshots taken
// in the same second may have different event types and IDs.
//
// B-BR-FIS-BILL-003 / BUC-FIS-BILL-03. A renewal cannot skip an invoice
// explicitly named by an earlier snapshot on this subscription. Before
// granting Active, require evidence of that exact term, its settled
// payment and resolved adjustments. Missing intermediate evidence leaves
// Review with zero usage rights. Re-evaluate when delayed facts arrive.
// Do not infer that foreign payments belong to this subscription or
// invent invoice IDs from elapsed time. Preserve terminal handling.
// The supported uninterrupted monthly plan must have one continuous
// chain of explicit paid periods from checkout to now. Gaps, overlaps
// or a changed billing anchor require review, never automatic credit.
package settlement
