# Issuing Brazilian invoices for Abastevo Empresas

**Management beta in [Sorriso, MT](../fiscal/sorriso-mt.md). Official issuance
remains proposed under [CX-13 and OQ-17](../decisions.md). No issuer enabled.**
See the [implemented workspace](../fiscal/workspace.md) and [cash controls](../fiscal/cash.md) for operations available today.
[Fiscal operations](../fiscal/operations.md) has the switch, limits, health check and recovery steps (B-BR-FIS-190 to 197).
Mistakes found later follow [everyday corrections](../fiscal/corrections.md), B-BR-FIS-130 to 148.
The people and companies on the other side of a document are in the
[customer and supplier registry](../fiscal/parties.md), B-BR-FIS-230 to 236 and 239.
The end of a signed-client key is [announced](../fiscal/clients.md#expiry-notice), B-BR-FIS-237 and 238.
This is the entry point for an agent evaluating issuance. Read the
[regulatory calendar](../fiscal/regulatory-calendar.md), [official sources and interfaces](../fiscal/official-sources.md)
and [implementation and acceptance guide](../fiscal/implementation.md) in that order.
The [current product boundary](../product-vision.md) remains in force.

## 1. Purpose

Let a company document **its own supply** through an authorized establishment,
give the recipient the right files and retain the evidence needed to explain
each amount and later event. The first decision is who supplied what, where,
when and under which regime. A company buying fuel normally needs the seller's
document. Giving that buyer a button to issue a second invoice would create a
different legal act.

## 2. Scope

Apply [Joint Act 12, arts. 1–40](../fiscal/regulatory-calendar.md#document-choice),
the sector rules and the applicable local law before selecting an adapter.

| Situation in Empresas | Who acts and what to do |
|---|---|
| Fleet fills up at a third-party station, with or without an agreement | Seller issues. Buyer uses [documents](documents.md) and reconciliation. A monthly settlement, card debit, authorization or voucher cannot replace the individual supply evidence. |
| Station sells fuel, lubricant or goods | Admitted seller selects NF-e (55) or eligible final-consumption NFC-e (65). Confirm product, destination, transaction, establishment, POS, state rules and timing. An accepted station profile alone grants no fiscal powers. |
| Workshop supplies labour and parts | Classify each line and the statutory exception for parts. Link NFS-e and NF-e when required. Allocate the commercial total once. |
| Company provides an ordinary service or rents an asset | Establish the service or right, place, competence, recipient and provider. Select national or applicable municipal NFS-e route. Rental and continuous performance have distinct clocks. |
| Company moves its own stock, returns goods, sells a used vehicle or imports | Require a supported movement, entry, return, asset or import profile and references. An internal dispense alone creates no automatic sale. Never use 65 for a vehicle sale. |
| Freight, transport of own goods, travel, electricity or piped gas | Evaluate CT-e/CT-e OS, MDF-e, BP-e, NF3e or NFGas separately. A freight estimate, mission, charging stop or pump label is insufficient to choose a document. |
| Abastevo charges for its own software or intermediates a sale | Separate supplier, municipality, classification, platform-liability and billing decisions. [Subscriptions](subscriptions.md) and payment webhooks grant no issuance power. |

The first candidate for review is one eligible Simples Nacional ME/EPP service provider,
one municipality using the national issuer, one domestic service and one
recipient class in restricted production. It exercises the legal and technical
chain without a pump, retail contingency or a state POS. Select a different
first slice if the owner prioritizes sellers of fuel. Model 55, 65 and each
local adapter require independent acceptance. No tax filing, payment initiation,
public lookup, autonomous AI submission or universal fallback is included.

## 3. Entities and ownership

| Record | Immutable identity and evidence |
|---|---|
| Issuer profile | Private organization, legal entity, establishment, representation, scope, regime intervals, enrollment, permitted environments, certificate handle, route and number-space ownership. A successor closes the predecessor. |
| Supply and revision | Server-owned sale or service reference, purpose, legal time, parties, item facts, calculations, selected rules, reviewer and digest. Approval binds one revision. |
| Fiscal identity | Model, environment, establishment, series and number or DPS identity in the applicable domain. Keep the access key, remote document number and authorization protocol separately. |
| Attempt and observation | Immutable signed request digest and private object reference, actor, lease, sent time, authority, receipt, per-document result and raw response reference. An event has its own type, issuer, sequence and protocol. |
| Delivery and archive | Authorized original, protocol where applicable, auxiliary representation, linked events, delivery receipts, retention class and holds. No organization gains access by sharing a CNPJ root. |

## 4. Business rules

- **BR-FIS-001 — Mandate.** Require current issuer, representative, establishment, signer, registration, environment and operation authority before reserving and again before dispatch.
- **BR-FIS-002 — Routing.** Resolve exactly one admitted legal route per fiscal component or block with a reason before consuming a number. Record an explicit exception for buyer-issued entry documents.
- **BR-FIS-003 — Time.** Choose tax, display, layout, validation, collection and event policies on their own legal clocks. Preserve the original decision on replay.
- **BR-FIS-004 — Calculation.** Validate each line, unit, classification, benefit, base, tax and total with the effective rules. Refuse an unknown value, ambiguous regime, unsupported combination or unbalanced result.
- **BR-FIS-005 — Identity.** One supply component and purpose can have only one live original in an environment. Serialize number allocation across all writers for the same fiscal series. Never recycle a used number.
- **BR-FIS-006 — Approval.** A change to the reviewed facts, rules, route or authority invalidates pending approval. Never silently recalculate signed content.
- **BR-FIS-007 — Authorization.** Require a matching positive authority result and durable evidence. A queue receipt, signature, QR, successful HTTP status, payment, PDF or structural check alone cannot authorize.
- **BR-FIS-008 — Recovery.** Reconcile unknown outcomes with the same identity before retry or replacement. Preserve conflicting observations for review.
- **BR-FIS-009 — Events.** Accept only permitted actor, reason, time, sequence, actor mandate and references. Apply legal effects only after the authority registers the event.
- **BR-FIS-010 — Privacy and delivery.** Give the legally required files to the entitled parties, audit each access, preserve originals through applicable holds and destroy expired copies under the approved schedule.
- **BR-FIS-011 — Separation.** Issuance, inbound consultation, accounting, payment, physical stock, review, entitlement and community trust are independent facts. A fiscal event cannot silently duplicate or reverse an expense.
- **BR-FIS-012 — Containment.** Keep issuing off for every unapproved combination. A pause must preserve authorized recovery, statutory deadlines and archive access under an independent mandate.
- **B-BR-FIS-150 to 159. Tax calculation.** The [offline engine](../fiscal/tax-calculation.md) calculates only from supplied facts and dated, evidenced rates. It keeps displayed and collectible tax separate, traces each rounding and refuses every unsupported profile. It contains no rate and approves nothing.
- **B-BR-FIS-281 to 284 / BUC-FIS-281 to 284. Financial settlements.** [Separate principal from bank movements](../fiscal/settlements.md), preserve write-off evidence and review selected synthetic statement lines locally.
- **B-BR-FIS-278 to 280 / BUC-FIS-278 to 280. Commercial sales.** [One document](../fiscal/commercial.md) binds up to twenty lines, their allocated amounts, one receivable and one rehearsal draft.
- **B-BR-FIS-275 to 277 / BUC-FIS-275 to 277. Returns.** [Returns by quantity](../fiscal/corrections.md#returns-by-quantity) adjust remaining receivables and payables at the original establishment and keep supplier variances separate.
- **B-BR-FIS-200 to 209. Establishments.** Each posting belongs to one [declared establishment](../fiscal/establishments.md) with its own stock, average cost, cash and drafts. A transfer between two of them keeps quantity and value and never changes the result.

The private journals add B-BR-FIS-120 to 127 and BUC-FIS-120 to 126 for
abandoned, rejected, reopened and succeeded attempts. See
[journal outcomes](../fiscal/journal-outcomes.md).

B-BR-FIS-210 to 214 and BUC-FIS-210 number synthetic consumer invoices in the
same private journal. See the [NFC-e 65 journal](../fiscal/nfce-journal.md).

B-BR-FIS-215 to 222 and BUC-FIS-215 to 217 keep a second private journal for the
events of those documents: cancellation, correction letter and substitution.
Its dispatcher refuses while the official event schemas are absent. See the
[event journal](../fiscal/event-journal.md). B-BR-FIS-223 and BUC-FIS-223 render
an unsigned [NFS-e cancellation](../fiscal/nfse-cancellation.md#request-builder)
for review.

B-BR-FIS-240 to 243 govern the synthetic [operator process](../fiscal/operations.md#operator-process):
a separate command, bounded polling, the rights of the person who reserved and
the lookup-only path of a suspended company.

**B-BR-FIS-250 to 255 and BUC-FIS-251 to 254** separate the rights over a
document and cover the [archive of confirmed documents](../fiscal/archive.md):
register, retention setting, legal hold, monthly package and audited access
after the plan ends. They implement the synthetic part of BR-FIS-010 and approve
no term.

**B-BR-FIS-256 to 259 and BUC-FIS-257 to 259** cover the
[figures for the accountant](../fiscal/accountant.md): the management result of up
to twelve months, the open balance by age and four lists of the export job, all
at one cutoff.

The rehearsal rules with dates or limits live beside their feature. Read
[B-BR-FIS-100 and 101](../fiscal/goods-preview.md) for the goods scenario
periods and the consumer on model 65, [B-BR-FIS-102 and 103](../fiscal/nfe-integration.md)
for the accepted NF-e replies and clock tolerance, and [B-BR-FIS-104](../fiscal/nfse-preview.md)
for the RTC group of the DPS. [B-BR-FIS-260 to 263](../fiscal/goods-document.md)
hold the goods layouts with several items, discount, freight, cards and Pix.
[B-BR-FIS-264 to 268](../fiscal/nfse-variants.md) hold the service previews with
a CPF, a buyer in another city, withheld ISS or a discount.
[B-BR-FIS-269](../fiscal/code-tables.md) holds the code tables whose search shows
candidates and never selects one.
None of them enables issuance.

## 5. Use cases

| Case | Preconditions and main path | Alternative and observable result |
|---|---|---|
| **UC-FIS-01 — Enroll** | Legal representative supplies registration, powers and route evidence. Independent reviewer binds a tested signer and exclusive series. | Revoked representation or shared ERP range leaves issuing blocked. |
| **UC-FIS-02 — Prepare** | Authorized operator selects a supply. Server resolves model, deadlines and lines. Reviewer inspects the calculation and accepts the exact revision. | A third-party receipt routes to intake. Unsupported facts return a field and rule reference with no fiscal identity allocated. |
| **UC-FIS-03 — Issue** | Approved revision, current proof and route. Reserve identity, sign, persist and dispatch. Match protocol or generated NFS-e, archive and deliver. | Timeout enters reconciliation. Definitive rejection preserves reason and original bytes. No second sale is created. |
| **UC-FIS-04 — Recover** | Authorized operator reviews an uncertain attempt. Worker consults by receipt, key or DPS and imports a matching result once. | Mismatch or unresolved absence goes to controlled investigation with the deadline visible. |
| **UC-FIS-05 — Correct** | Authorized operator selects the original, reason and permitted event or linked successor. Recheck deadline and register the outcome. | Reject a forbidden correction or late ordinary cancellation. Original remains available with its full history. |
| **UC-FIS-06 — Deliver and reconcile** | Recipient or authorized accountant gets the permitted package. A reconciliation worker links the result to the supply and existing entries. | Foreign reads reveal nothing. Delivery failure retries delivery alone. Account closure preserves the legal archive and reviewed exit path. |

**BUC-FIS-150 to 154** admit rates, calculate an operation, service or Simples
payment and reconcile a document. See the [offline engine](../fiscal/tax-calculation.md#use-cases).
No screen or API exposes them.

## 6. States and transitions

| From → to | Actor, guard and effect |
|---|---|
| Draft → reviewed → reserved | Operator then reviewer, matching revision. Transaction rechecks authority, sequence and outbox. Before reservation a changed draft requires new review. |
| Reserved → signed → submitted | Restricted signer and dispatcher. Persist immutable bytes before network I/O. A pre-send failure leaves the reservation accounted for. |
| Submitted → processing / uncertain | Receipt awaits per-document result. Timeout, malformed reply, lost lease or crash after send freezes resubmission. |
| Submitted / processing / uncertain → authorized / rejected | Verified authority evidence for that attempt. Query results follow the same guard. A rejection can lead only to an explicitly allowed correction path. |
| Any non-final attempt → manual review | Contradictory responses, missed deadline, revoked mandate or unsupported status. An operator may attach evidence and resume reconciliation, never force authorization. |
| Authorized → cancelled / replaced | Registered cancellation or substitution with linked successor. Event pending, failure or rejection leaves the prior legal state visible. Other registered events append history without rewriting XML. |

**B-BR-FIS-160 to 167 and 170 to 174.** The [offline event and trust
library](../fiscal/nfe-events.md) decides 110110, 110111, 110112 and number
disposal from reviewed rules, and verifies or signs with operator anchors. Its
profile is `UNSUPPORTED`, with no route or credential. The private [event
journal](../fiscal/event-journal.md) therefore stays closed outside its tests.

Model contingency as a separate mode with a pending transmission obligation.
[B-BR-FIS-270 to 273](../fiscal/nfce-contingency.md) hold the read rules and the
open points for model 65. No code implements them.
Track delivery, retention, payment, event processing and reconciliation separately.
Keep historical denied-use records where applicable. Never collapse these
into rejection or make their numbers available.

## 7. Roles and permissions

The [permission registry](../permissions.md) already separates
`fiscal.document.{read,prepare,approve,export}` for the beta
([B-BR-FIS-250](../fiscal/archive.md#rules)) and keeps `issue` and `cancel`
granted to nobody. The other keys below are candidates for a later revision, and
no role receives them here. Every grant is limited to the selected
organization and explicit establishment and environment. Enforce current
membership, server-side entitlement, scope and proof on every protected action.

| Proposed holder | Candidate actions | Further restriction |
|---|---|---|
| Legal delegate and independent enrollment reviewer | `fiscal.issuer.manage`, `fiscal.issuer.approve` | No self-approval or private-key extraction. |
| Operator and independent finance reviewer | `fiscal.document.prepare`, `fiscal.document.approve`, `fiscal.document.issue` | Approval and dispatch bind a digest. Step up for issuance and sensitive changes. |
| Authorized fiscal delegate | `fiscal.event.request`, `fiscal.document.reconcile` | Reason and current evidence required. No arbitrary status writes. |
| Scoped reader or accountant | `fiscal.document.read`, `fiscal.document.export` | Metadata, original and bulk export need distinct checks. Review export purpose and record delivery. |

Drivers, station claimants, support, auditors and admins receive no implicit
signing rights. Separate worker, signer and read-only reconciliation credentials.
Require a reviewed legal handoff for access after an organization closes.

## 8. Offline, concurrency, idempotency and corrections

Allow private draft editing only within approved storage controls. No ordinary
offline issue, cancellation or automatic dispatch on reconnect. An authorized
fiscal contingency requires its own policy, local signer, printing, deadlines
and recovery. Keep it disabled until tested. For transaction boundaries, concurrent
ERP writers and corrected retries see [failure handling](../fiscal/implementation.md#dispatch-and-recovery).

## 9. Events, notifications and integrations

Consume an explicit operator command on a supply revision. Domain events
`fiscal.document.authorized`, `fiscal.document.rejected`, `fiscal.event.registered`
and `fiscal.delivery.failed` carry opaque references and revision only. Dedupe
consumers by event identity. Reauthorize the reader before showing detail.
An internal notification is neither legal delivery nor an authority event.
Keep the [official adapters](../fiscal/official-sources.md) isolated from public
ANP ingestion, exports, AI connectors and general webhooks.

## 10. Data, formulas and examples

Use the [input contract and test vectors](../fiscal/implementation.md#input-contract).
For example a synthetic workshop order of BRL 300.00 has labour of BRL 180.00
and separately classified parts of BRL 120.00. If both routes are required,
create two linked components. A pending service response leaves the goods
protocol untouched. Reconcile the 300.00 order once, without adding either
document to the cost again. This example assumes no other charges.

## 11. Screens

PANEL only. Apply the [web defaults](../ux-web.md) for loading, empty, error,
unavailable and forbidden states. Clear stale details on organization change,
label errors by field, move focus to the summary, announce status changes,
allow keyboard review and show status as text. Use the action grants in §7.

| Screen | Actor, data and action | Critical validation and unavailable state |
|---|---|---|
| **SCR-FIS-01 — Issuer** | Delegate and reviewer inspect establishment, mandate expiry, credential status, series, route and test environment. | Block collisions and missing approvals. Show the blocking rule without secrets. |
| **SCR-FIS-02 — Review and issue** | Operator and reviewer compare source, model, parties, items, tax basis and totals. Confirm the precise revision. | Persistent homologation label, no enabled submit for obsolete evidence, show the failed field. |
| **SCR-FIS-03 — Monitor and deliver** | Reader follows protocol, event history and delivery. Delegate resolves uncertainty, requests an event or exports with the relevant grant. | Show remaining legal window and last authority observation. “Aguardando confirmação” disables duplicate submission. |

## 12. Acceptance, dependencies, risks, phase and microtasks

No F0–F8 exit changes. This proposed expansion needs the scope decision,
a licensed and reviewed source set, fiscal and privacy review, route-specific
homologation and explicit release authority. The [ordered work and negative tests](../fiscal/implementation.md#agent-work-order)
define the review units before any backlog allocation. The critical risks are
wrong supplier, duplicate liability, missed deadlines, inaccessible originals
and unauthorized signing. A successful test for one route enables no other route.

## 13. Subscription recovery, renewal and quota rules

These rules govern the test-mode Fiscal subscription, never a tax document.
[Sandbox billing](../fiscal/stripe-operations.md#abandoned-checkouts-renewal-grace-and-closure)
has the operating detail. Values marked **pending owner approval** are beta
settings chosen by the implementation, not a commercial decision.

- **B-BR-FIS-110 / BUC-FIS-110 — Abandoned checkout with signed evidence.** An unbound reservation closes when a signed `checkout.session.expired` event matches its provider link, reference, plan and amount, and every session opened inside the reservation window has had time to expire. The company may then start again. The closed reservation keeps its record and its link. A signed completion that arrives later always takes precedence over the closure.
- **B-BR-FIS-111 / BUC-FIS-111 — Operator resolution.** Without that event, an accountable operator may close the same kind of reservation once, after the same waiting time and after checking at the provider that its link is inactive with zero completed sessions. One append-only row and one audit event commit together. The command cannot close a reservation with any payment evidence, grant access or erase history.
- **B-BR-FIS-112 / BUC-FIS-112 — Renewal grace.** After the end of a fully paid term, access continues as `GRACE` for `RenewalGraceSeconds` (six hours, **pending owner approval**) while renewal evidence is incomplete. Require an active subscription without a scheduled cancellation and no refund, dispute or failed charge for the paid term or its renewal. Calls consume the allowance of the paid term. Grace ends at the exact second and becomes `REVIEW`.
- **B-BR-FIS-113 / BUC-FIS-113 — Full refund after termination.** When the subscription is terminal, a payment refunded in full closes the attempt as `ENDED`. It never becomes `ACTIVE`. A partial refund, an unresolved or lost dispute, or a full refund while the subscription is not terminal stays in `REVIEW`.
- **B-BR-FIS-114 / BUC-FIS-114 — Closure while a term renews.** Refuse company archive and closure while a checkout is pending or a Fiscal term is `ACTIVE`, `GRACE` or `REVIEW` without a signed scheduled cancellation. Check again when the scheduled closure runs. Restore and closure cancellation stay available.
- **B-BR-FIS-115 / BUC-FIS-115 — Quota refusal.** `QUOTA_EXCEEDED` states the limit, the use, the end of the paid term and the seconds until a new term can start. No other refusal discloses usage.
- **B-BR-FIS-116 / BUC-FIS-116 — Webhook admission.** Bound the provider endpoint by network address and by concurrent deliveries before reading the body or checking its signature. A refusal asks for a retry and records nothing.
- **B-BR-FIS-117 / BUC-FIS-117 — Offer text.** Every offer and confirmation states the enforced signed-call allowance. It also states the document allowance of B-BR-FIS-245, as test documents without fiscal value.
- **B-BR-FIS-244 / BUC-FIS-244 — Document count.** With test billing on, a journal reservation takes one place of the term that is valid at that moment, in the same transaction, under the lock of the company. The term and the plan never change afterwards. The journal decides what the place is worth: `MATCHED` confirms it, `REJECTED` and `ABANDONED` release it, and everything else, `REVIEW` and a lost answer included, keeps it pending. A repeated command, a retry and another lookup are the same operation and count once. A successor is another document. An answer that arrives after the end of a term counts in the term of its reservation.
- **B-BR-FIS-245 / BUC-FIS-245 — Document allowance.** A term includes 100 (Starter), 1,000 (Business) or 5,000 (Scale) documents, shared by goods and services. Confirmed plus pending never pass it. A full term refuses only a new reservation, before any number is taken. The allowance never stops the signature, submission or lookup of a reserved one. The end of the term still stops the first two, like every other write. `GRACE` uses the paid term. There is no overage and no carry-over. The allowance exists in test mode only: without test billing the beta counts nothing. The server, the panel, the price model and the public page must name the same values. The values are **pending owner approval**.
- **B-BR-FIS-246 / BUC-FIS-246 — Redacted journal status.** A person with `fiscal.ledger.manage` for the whole company may see how many attempts of goods (models 55 and 65 together) and of services are in each state, since when the oldest open one waits, and the use of the document allowance. The answer has no identifier, document number, access key, person, client, product or amount, and it has no filter. The serving login reads only the redacted copy of B-BR-FIS-244 and still cannot open the journals. An unknown state refuses the whole answer, because a partial count would look complete. The status changes nothing, gives no fiscal value and does not exist while Fiscal is closed.
