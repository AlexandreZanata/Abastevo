# Agent guide for fiscal issuance

**Sorriso beta implemented for internal records. Official issuance disabled.**
Start with [workspace behavior](workspace.md), [signed integrations](clients.md),
[Sorriso admission](sorriso-mt.md), [unsigned DPS preview](nfse-preview.md),
[national NFS-e](nfse-integration.md), [state model validation](nfe-validation.md) and [MT reconciliation](nfe-integration.md). Read the [module rules and use cases](../modules/fiscal-issuance.md),
[calendar](regulatory-calendar.md) and [official sources](official-sources.md)
first. The [traceability matrix](traceability.md) has the state, code and tests
of each requirement. Start with the smallest unapproved decision. A
documentation PR does not grant authority to change the product boundary,
handle customer files or call an issuer.

## Repository audit

Baseline `244b2f1a9` on the joined main and dev history. The labels describe
source evidence. None is a production readiness assertion.

| Finding | Source and test or contract | Implication |
|---|---|---|
| IMPLEMENTED legal declarations | [Organization legal types](../../../backend/internal/modules/organization/domain/legal.go) and [CNPJ tests](../../../backend/internal/modules/organization/domain/legal_cnpj_test.go) | Scope and format checks are useful. The declared purpose `VERIFICATION_AND_AGREEMENTS` does not establish a new processing purpose, tax registration or power of attorney. |
| IMPLEMENTED structural checks | [Access key](../../../backend/internal/modules/document/domain/fiscal/key.go), [bounded XML](../../../backend/internal/modules/document/domain/fiscal/xml.go) and [tests](../../../backend/internal/modules/document/domain/fiscal/fiscal_test.go) including `TestResultHasNoAuthorizationSurface` | A 44-character 55/65 key is not a DPS ID. The current inspector does not read signatures or protocol status. Keep its guarantees intact. |
| PARTIAL incoming consultation | [Connection kinds](../../../backend/internal/modules/orgconnector/domain/connection.go), [scoped observation test](../../../backend/internal/modules/organization/adapters/fiscal_consultation_integration_test.go) and [integration limits](../modules/imports-notifications-integrations.md) | `FISCAL_LOOKUP` records a different authority and evidence path. Do not expand it into permission to sign, issue or register events. |
| IMPLEMENTED access controls | [Catalog](../../../backend/internal/modules/orgaccess/domain/catalog.go), [matrix tests](../../../backend/internal/modules/orgaccess/domain/matrix_test.go), [audit access tests](../../../backend/internal/modules/orgaudit/domain/access_test.go) | Reuse scope checks through ports. No existing grant implies a fiscal role. Add explicit grants and tests before routing. |
| DOCUMENTED independent financial facts | [Contract](../contract.md) B-BR-EMP-619, BUC-EMP-330, BUC-EMP-411 and BUC-EMP-412, [stock](../modules/fuel-stock.md) and [station commerce](../modules/station-commerce.md) | A subscription receipt, fleet settlement, dispensing or redemption is not evidence of authority to issue. A reviewed supply needs its own owner and lifecycle. |
| DOCUMENTED limit | [Product vision](../product-vision.md), [decisions](../decisions.md), [privacy](../privacy-security.md) and [activation](../../operations/enterprise-activation.md) | Resolve CX-13 independently from receipt retention, F7, billing, lookup and live activation. No override of personal or public product constraints. |

## Route admission

Keep one signed-off record for **each establishment × environment × model ×
jurisdiction × operation × regime × effective interval**. Initially every
combination is blocked, including all 26 states, DF and every municipality.
Sorriso, MT is the selected municipality. No representative company, approved regime or POS was specified. Neither
an official directory entry nor success in one city admits another.

| Owner | Required proof and questions to resolve |
|---|---|
| Product and legal | Who sells, who buys, who operates the software and which entity signs? Is this own issuance, delegated software, PAA, platform intermediation, inbound receipt or Abastevo billing? Approve terms, authority limits, revocation and responsibilities. |
| Company and accountant | Current registration and regime, establishment, IE/IM, CNAE and authorized activities, licenses, CRT, Simples election history, address, competent UF and city, applicable exemptions, special regimes, documented representative and delegation chain. Validate against authoritative records, including suspension. |
| State reviewer | Pin RICMS and implementing acts, issuer and software accreditation, environment credentials, responsible technician/CSRT if required, applicable model, POS and payment integration, series, thresholds, QR, printing, cancellation, contingency, CSC policy, fiscal benefits, state validation differences, station automation and reporting. |
| Municipal reviewer | Record local law and gazette, issuer election, authorization and service codes by competence, ISS jurisdiction, withholding/substitution, base, deductions, local benefits, foreign trade and construction rules if admitted, RPS/DPS ranges, submission and event deadlines, local homologation evidence. |
| Security and privacy | Controller/operator roles, purpose-specific lawful basis, DPA, support and cross-border access, location, retention and legal holds, signer custody, incident and exit plans. Reject enrollment via uploaded chat attachments, logs or raw form secrets. |
| Operations | ERP coexistence and exclusive number ranges, migrations, outstanding contingency and event reconciliation, clock drift, dependency approvals, route-specific tests, paper and fallback facilities, restore drill, independent signatories and rollback authority. |

Record exact URL, act, article, validity, dated evidence digest, responsible
reviewer, expiration, denial reason and next review per field. A future agent
must check the original legal text and technical annex, record a conflict
without guessing, and stop only the affected combinations. Unknown means
unsupported, never a default rate, zero tax or a different document.

## Input contract

The following is a requirements checklist, not an XSD. Derive presence,
format, length, precision, mutually exclusive groups, cardinality, field IDs
and rejection codes from the approved package per model. Do not collect
optional personal data without purpose. Keep original structured inputs and
rendered bytes separate.

| Group | Inputs and validations |
|---|---|
| Context | Organization, establishment, signed principal, delegation, environment, source kind and revision, operation ID, purpose, linked originals, supply instant, issue, movement, payment, competence and authority times, local zone and UTC. |
| Header | Version, model, issuer municipality and UF, normal or contingency mode, series, number, key and check digit where applicable, operation nature, destination, entry/exit, consumer/presence/intermediary indicators and document purpose. Preserve leading zeros and supported alphanumeric characters. |
| Parties | Full establishment identity, legal name, registrations, regime, buyer, recipient, pickup, delivery and intermediary as legally distinct roles. Validate registration indicators, foreign identifier, address, IBGE municipality, country, evidence of destination and exceptions to identification. Never infer destination from GPS. |
| Items | SKU, description, GTIN or sanctioned absence, NCM, CEST when applicable, CFOP by operation, origin, quantities and units for sale and tax, conversion evidence, unit price, discounts, freight, insurance, other charges, return quantities and references. |
| Fuel | `cProdANP`, `descANP`, `UFCons`, mixture and origin fields including `pBio` and `origComb` where required, commercial, ambient and converted quantities, product stage and supplier references. For covered pumps validate `nBico`, `nBomba`, `nTanque`, `vEncIni` and `vEncFin` against the approved controller and authorized interventions. Never silently correct a meter reset. |
| Legacy taxes | Taxpayer profile, CST or CSOSN, ICMS own, ST, deferred, previously retained or monophase, FCP, destination differential, reductions, incentives, `cBenef`, IPI, import, PIS/Cofins and withholding groups only as applicable. Keep tax status distinct from a nil amount. |
| RTC | Per item and applicable event, CST, `cClassTrib`, operation indicator, taxable base, state and city IBS, CBS, effective and nominal rates, reductions, deferrals, refunds, presumptive credit, regular and specific treatment, monophase groups, IS classification and amounts, references and totals. Enforce table indicators across groups. |
| Services | Provider, customer, intermediary, competence, place of supply and incidence, national and local service codes, NBS, service description, gross consideration, deductions, discounts, ISS withholding and liable party, applicable federal/social withholdings, net amount, DPS series and sequence, substituted key and reason where applicable. |
| Completion | Document, tax, net and payment totals, change, installments, applicable payment method and transaction reference, freight mode and carrier, packages and authorized XML recipients. Distinguish cash, on-account and no-payment cases. Never store PAN, CVV or payment credentials. |

### Exact calculations

Use bounded decimal values with units and field-specific scales. Reject
overflow or precision loss. Do not reuse the display rounding of pump prices.
Resolve the place, taxable moment, base inclusions and exclusions, discounts,
returns, benefits and rate hierarchy before arithmetic. Keep intermediate
precision, the applied rounding rule and each component in a reproducible
trace. Apply the model's line, total and tolerance rules. Reconcile XML,
auxiliary output, tender and accounting separately, with no forced balancing. Keep separate taxable, exempt and out-of-scope
components. Apply the legal base and tax-exclusive rules under LC 214 art. 12.
Calculate a percentage component from the approved base times its effective
percentage divided by 100, and a specific component from the taxable quantity
times the applicable amount per unit. Use the official per-field rounding
point. Recompute totals from the required components and reconcile tax
included in or added to price independently of what is payable.

The [tax calculation engine](tax-calculation.md) implements this section for
rehearsals under B-BR-FIS-150 to 159. No route or serializer uses it.

Synthetic oracles for review, **not** production rate configuration:

| Scenario | Expected result |
|---|---|
| Ordinary fully taxable BRL 1,000.00 base on 1 Mar 2027, no adjustments and the December guidance still applicable | CBS 104.00, state IBS 0.50, city IBS 0.50. The same covered February display example has zero CBS/IBS collectible. Independently compute the price and invoice total under the effective note. |
| Covered 2027 taxable fuel stage, BRL 1,000.00 value, 200.000 approved tax litres and a fictional BRL 0.5000/L CBS rate | Specific CBS 100.00, state and city IBS 0.50 each on value. Do not deduct IBS in the line or levy those amounts anew downstream. |
| Hypothetical legacy rate 15%, no exceptions | 13.5% for 2029 and 12% for 2030 if the statutory factor applies. IBS requires its own rate instrument. |
| Two components allocate BRL 0.01 of discount | Exact sum remains 0.01 with a documented allocation rule, deterministic tie break and no negative line. Include zero, half-step, mixed units and maximum precision tests. |

## Dispatch and recovery

The [restricted DPS worker](dps-recovery.md) implements part of this workflow within the
[existing modular monolith](../architecture.md). Pure Go domain owns route
selection, exact values, validation and transitions. Application commands use
explicit ports to organization, access, mandate, clock, supply, approved rules,
signer, authorizer, archive, audit, events and delivery. Adapters supply
parameterized sqlc/pgx transactions, private storage and reviewed protocols.
No new service or library is approved. Record need, license and security
review before adding any XML signature, schema or rendering dependency.

1. **Prepare.** Protected company-panel session and CSRF or the appropriate
   existing proof for the client. Resolve active scope on the server, validate
   current mandate, entitlement and source revision. Return field paths,
   effective authority and a preview clearly marked `SEM VALOR FISCAL`.
2. **Confirm.** Bind explicit intent to server-computed digest, actor,
   revision and expiry. Scope the idempotency key by organization, establishment,
   environment and command. Same key and same digest reads the prior result
   after reauthorization. Different digest conflicts. A second key for the
   same underlying operation must hit a separate business uniqueness guard.
3. **Reserve.** In one transaction under forced RLS, recheck authority,
   lock the supply and sequence, allocate once, persist immutable snapshot,
   idempotency record, audit and transactional outbox. Use organization-bearing
   foreign keys and unique constraints. The legal number space must remain
   unique even if the CNPJ appears in another organization or an external
   ERP. Require proven exclusive allocation or refuse enrollment. The UI
   must never reveal a competing company's identity. Keep DPS numbering
   separate from the authority-assigned NFS-e number.
4. **Sign.** With a fenced lease, recheck mandate and credential, validate
   the complete payload against the approved layout and business rules.
   Verify the selected certificate, chain, revocation, usage, time and issuer
   binding. Sign only the expected element under the approved profile.
   Reject duplicate IDs, wrapping, external references, DTDs, unbounded
   expansion or unapproved algorithms. Verify signature and schema before
   storing exact signed bytes and digest in private durable storage.
5. **Send.** Record the attempt and delivery intent before dispatch. No
   database lock over network I/O. Send only the stored artifact, through the
   pinned route. A crash after marking the attempt may mean the authority
   received it. Fence stale workers. Never promise exactly-once network I/O.
6. **Observe.** Verify response origin and integrity, environment, key or DPS,
   issuer, receipt, status, content binding, timestamps and protocol as required.
   Preserve raw authority evidence privately. Write the observation and
   transition atomically with delivery intent. An authorized response with
   pending archival must trigger immediate recovery, never a second issue.
7. **Deliver.** Supply the legal files on time, render the appropriate
   DANFE, DANFE NFC-e or DANFSe from the matching version and retain proof.
   The [marked rehearsal](print-preview.md) is not that delivery.
   Enforce recipient checks and short-lived audited capabilities. Recheck
   authority at download. Reconcile events across accounting, inventory
   and agreements via deduplicated references. Use linked compensating
   entries for closed periods, preserving the original revision.

| Failure | Required behavior |
|---|---|
| Timeout, ambiguous duplicate, remote throttle or missing receipt | Query original identity using the approved method and enforced waiting period. Bound retries with backoff, jitter, expiry and operator escalation. No alternate model, new number or automatic resend on absence. |
| Definitive rejection | Keep evidence, field-specific reason and allowed remedy. Revalidate corrections and reapprove. Reuse an identity only for a legally permitted correction to that same rejected attempt. Never return a used number to the pool. |
| Conflicting protocols for one number, wrong issuer or wrong environment | Preserve both records separately, isolate, block fulfillment and investigate. Decree art. 124 §4 distinguishes protocols. Never overwrite one with the other. |
| Organization suspended, membership ended, secret rotated or lease lost | Refuse new issue. Preserve reconciliation and statutory duties through an independently authorized recovery role. Escalate if none exists. |
| One component rejected, another authorized | Keep each legal outcome, expose partial fulfillment and block duplicate recognition. Never roll back an external authorization with a database transaction. |
| Unknown event or failed delivery | Keep the last proven legal state. Query the same event identity or retry delivery only. Alert before the legal cutoff. |
| Outage or offline device | Pause ordinary issue. Only a separately approved statutory mode may issue in contingency. Record reason, start, paper evidence, series, transmission cutoff and unresolved pre-outage requests. |

### Interface and controls

Design separate authenticated organization commands for prepare, approve,
issue, reconcile and request-event, and separate reads for status, original
and export. Document actual routes, payload bounds, session proof and errors
in [OpenAPI](../../../contracts/openapi/v1.yaml) only after approval. Accept
opaque local references, expected revision, operation ID and typed facts.
Never accept arbitrary XML, destination URL, signing algorithm or status from
a client. A queued result returns an opaque attempt reference and pending
state. Use the existing error envelope, distinguish denied scope, validation,
conflict and temporary unavailability, and return no foreign identifiers.

Keep signing keys non-exportable where supported. Select an approved
custodian, key handle and purpose per issuer and environment. Separate
transport, signing, provider and CSC secrets. Prohibit private-key material
in database rows, client devices, chat, CI, source, support tools and logs.
Test renewal, revocation, lost credential, trust-chain rollover, emergency
suspension and migration off retiring profiles. No signing from AI tools.

Archive immutable encrypted originals, protocols, signed events, authority
observations, calculation inputs, underlying evidence and delivery history
with integrity checks, key rotation, audited access, separate backups and
restore tests. Isolate rejected inputs and quarantine unsafe content. Mask
identifiers. Never expose raw keys, XML, QR, recipient details or provider
messages in logs, metrics, URLs of internal routes, support or AI contexts.
Keep lawful archive access independent of subscription expiry. Apply holds
through backups, restore and offboarding, then audit deletion.

## Agent work order

Each row is a proposed unit of review. Follow [conventions](../conventions.md)
and [backend testing](../../backend/testing.md). No generated backlog,
permission catalog or milestone changes until the owner accepts the scope.
For an authorized change document the owning B-BR/BUC first and run domain
RED → GREEN → REFACTOR with synthetic fixtures. Split again per model.

| Start after | Rules and use cases | Deliverable and required negative evidence |
|---|---|---|
| Owner decision | BR-FIS-001, BR-FIS-002, UC-FIS-01 | One reviewed profile, responsible taxpayer, legal basis and source manifest. Reject a buyer trying to issue the seller's sale, a revoked delegation, expired IE and missing local law. V-DOC, V-PRIV. |
| Profile agreed | BR-FIS-003, BR-FIS-004, UC-FIS-02 | Pure selection and arithmetic with independent accountant vectors, boundary dates and rounding. Missing, overlapping or expired versions fail closed. V-DOM, V-MONEY. |
| Pure rules pass | BR-FIS-005, BR-FIS-006, UC-FIS-03 | Scoped commands, grants, additive migrations, sequence, audit and outbox. Race two actors, two keys, competing ERP and lease loss on disposable PostGIS. Test populated upgrade, interrupted migration and recovery. V-SQL, V-ISO, V-AUTHZ, V-IDEM, V-API. |
| Durable attempts | BR-FIS-007, BR-FIS-008, UC-FIS-04 | One homologation adapter and signer. Reject mismatched key, tampered payload, wrong certificate, invalid chain, stale reply, duplicate event, lost ack and crash mid-dispatch. V-JOB, V-IDEM, V-PRIV. |
| One round trip proven | BR-FIS-009, BR-FIS-010, UC-FIS-05 | Test permitted and forbidden corrections, cancellation at and just beyond the limit, substitution, contingency, gap reporting, document retrieval, print and restore. V-SQL, V-API, V-AUTHZ, V-PRIV. |
| Lifecycle proven | BR-FIS-011, BR-FIS-012, UC-FIS-06 | Panel, reconciliation and release rehearsal. Two-organization denial on every action, object, cursor, job and export. Double delivery, closed period, failed archive and kill switch. V-WEB, V-ISO, V-JOB, V-PRIV, V-PERF. |

**Minimum time fixtures.** Test each instant on both sides of 1 Jan,
1 Feb, 1 Mar, 5 Apr and 5 May 2027, each revised technical deployment,
1 Jul election changes, 1 Jan 2028, 1 Jan and 3 Mar 2029, and 1 Jan 2030.
Include February service paid in March, return of a legacy invoice,
year-crossing cancellation, late authority response, timezone boundary,
new tax table mid-retry, expired certificate and legal change after approval.
For 65 add BRL 9,999.99 / 10,000 and 199,999.99 / 200,000 fixtures,
CNPJ final consumption, a different destination UF and a public buyer.
For fuels include mixed ordinary and monophase lines, resale versus fleet
use, GNV versus GLP, missing 20 °C evidence and meter discontinuity.

**Release evidence.** Require one trace per supported operation with legal
citations, artifact digests, code revision, environment, masked fixture,
expected and observed outcomes, signed homologation evidence where
available, fiscal/security approval and release owner. Observe pending age,
gaps, rejection categories, authority failures, clock skew, expiring keys,
delivery failures and approaching deadlines without personal labels. Rehearse
route isolation, backup recovery, key recovery and migration back to the ERP.
Freeze new reservations and sends, reconcile in-flight attempts, transfer
the last numbers, unresolved events and archives under acknowledgment, then
revoke the old authority. Never revert a live series by restoring a snapshot.
An unproven combination stays disabled.
