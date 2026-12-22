# EP10 — Expenses, approvals, budgets and operational finance

Task IDs, titles, phase, cut, type, effort, priority and dependencies
follow the existing [generated index](INDEX.md). Task descriptions
were reconstructed from the [shared rules](../business-rules.md), [domain model](../domain-model.md), expense and finance requirements and [validation scenarios](../testing.md).

Local F1 requires M0 closure and protected integration of the current
ADR-019 construction batch. See the
sequencing decision.

The [expense and finance specification](../modules/expenses-finance.md) records the recovered design. This recovery preserves the approved and documented one-cost rule, scoped review, synthetic fixtures and the separation of accounting records from actual payment.

### EMP-APPR-007 — App: my submissions and returned items
- **Meta:** module APPR · phase F3 · cut - · priority P1 · type APP · size S · state TODO
- **Objective:** Show a member their own submissions, returned reasons and pending corrections.
- **Rules and use cases:** BR-REV-002, BR-REV-005, BR-REV-007, BR-OFFL-010, BR-OFFL-013, BR-TEN-004
- **Depends on:** EMP-APPR-001, EMP-OFFL-004
- **Read first:** [shared rules](../business-rules.md) §§4–8, [domain model](../domain-model.md) §§3–5, expense and finance requirements §11 and [validation scenarios](../testing.md) §4
- **Scope:** in: Android submissions and correction entry with accurate state · out: offline approval or other members' data
- **Areas:** existing: app sync status and review outcome feed · proposed: own-submissions UI
- **Steps:** Exercise returned, resubmitted, offline and stale-revision flows in the original context. Ask the own expense with `include_approved_amount` and show the approved amount beside the submitted share (B-BR-EMP-754).
- **Deliverable:** A scoped Android submissions and correction view.
- **Acceptance:** The member sees the original reason and current revision. Durable pending work is not shown as accepted early.
- **Negative cases:** Foreign record, correction retagged, missing reason or terminal decision inferred from transport success.
- **Validation:** V-APP, V-SYNC, V-AUTHZ, V-ISO · migration: none in this task · rollback: close new admission and preserve accepted costs, exact balances, decisions and audit
- **Risks and assumptions:** The [expense and finance design](../modules/expenses-finance.md) and the owning reviewed policy govern detailed states and choices.
- **Done when:** The stated outcomes and negative cases pass the applicable profiles at the affected entry points.

### EMP-FIN-007 — Panel: payables, reimbursements and payments
- **Meta:** module FIN · phase F3 · cut - · priority P1 · type WEB · size M · state TODO
- **Objective:** Present supplier payables beside the delivered reimbursements and their recorded payments in the company panel.
- **Rules and use cases:** EDR-013, BR-TRUTH-001, BR-AUTH-013, BR-RPT-002, REQ-11.1
- **Depends on:** EMP-FIN-002, EMP-FIN-004, EMP-PLAT-008
- **Read first:** [shared rules](../business-rules.md) §§4–8, [domain model](../domain-model.md) §§3–5, expense and finance requirements §11 and [validation scenarios](../testing.md) §4
- **Scope:** in: scoped lists and authorized settlement actions · out: real payment initiation and duplicating expense totals
- **Areas:** existing: /empresas/ scaffold and financial record APIs · proposed: finance screens
- **Steps:** Verify scope, clear pending and settled states, permission denial and exact amount display.
- **Deliverable:** Accessible company settlement views.
- **Acceptance:** The member can distinguish an obligation, recognized expense and recorded payment.
- **Negative cases:** Foreign account data, apparent payment execution, rounded base amount or stale state shown as settled.
- **Validation:** V-WEB, V-AUTHZ, V-ISO, V-MONEY, V-PRIV · migration: none in this task · rollback: close new admission and preserve accepted costs, exact balances, decisions and audit
- **Risks and assumptions:** The [expense and finance design](../modules/expenses-finance.md) and the owning reviewed policy govern detailed states and choices.
- **Done when:** The stated outcomes and negative cases pass the applicable profiles at the affected entry points.

### EMP-BUDG-003 — Reservations: pre-authorisation, release and expiry
- **Meta:** module BUDG · phase F3 · cut - · priority P1 · type API · size M · state TODO
- **Objective:** Reserve capacity before authorization and release it exactly once.
- **Rules and use cases:** BR-MONEY-001, BR-AUTH-001, BR-AUD-001, REQ-11.3, VAL-14
- **Depends on:** EMP-BUDG-002
- **Read first:** [shared rules](../business-rules.md) §§4–8, [domain model](../domain-model.md) §§3–5, expense and finance requirements §11 and [validation scenarios](../testing.md) §4
- **Scope:** in: bounded hold, release and expiry · out: performing a payment or creating a duplicate expense
- **Areas:** existing: budget transactions and scoped jobs · proposed: reservation commands and expiry handling
- **Steps:** Pin last-capacity races, expiry, release and transition to the owning consumption outcome.
- **Deliverable:** A tested pre-authorization hold lifecycle.
- **Acceptance:** Only an active authorized hold reserves capacity. Release and expiry restore only the documented available amount once.
- **Negative cases:** Two holds consume the same last balance, wrong owner releases, late retry revives hold or expiry loses accepted cost.
- **Validation:** V-API, V-SQL, V-AUTHZ, V-ISO, V-IDEM, V-JOB, V-MONEY · migration: prove additive upgrade and recovery if persistent state changes · rollback: close new admission and preserve accepted costs, exact balances, decisions and audit
- **Risks and assumptions:** The [expense and finance design](../modules/expenses-finance.md) and the owning reviewed policy govern detailed states and choices.
- **Done when:** The stated outcomes and negative cases pass the applicable profiles at the affected entry points.

### EMP-BUDG-006 — Driver and asset limits at submission and after sync
- **Meta:** module BUDG · phase F3 · cut - · priority P2 · type DOM · size S · state TODO
- **Objective:** Check driver and asset limits at submission and again at authorized intake.
- **Rules and use cases:** BR-AUTH-001, BR-OFFL-008, BR-OFFL-009, BR-REV-004, REQ-11.3
- **Depends on:** EMP-BUDG-002
- **Read first:** [shared rules](../business-rules.md) §§4–8, [domain model](../domain-model.md) §§3–5, expense and finance requirements §11 and [validation scenarios](../testing.md) §4
- **Scope:** in: scope and time-aware limit decisions and review evidence · out: treating cached data or client time as authority
- **Areas:** existing: budget lines, fleet scope and sync history · proposed: pure limit decisions
- **Steps:** Pin exact boundary, changed configuration, wrong asset and stale reference cases.
- **Deliverable:** Deterministic limit decision vectors for online and synchronized submissions.
- **Acceptance:** The current scoped policy and recorded history decide the disposition. Offline facts follow the documented review rules.
- **Negative cases:** A stale cache authorizes an overrun, scope changes silently, missing limits treated as a guessed amount or no reason retained.
- **Validation:** V-DOM, V-SYNC, V-AUTHZ, V-MONEY · migration: none in this task · rollback: close new admission and preserve accepted costs, exact balances, decisions and audit
- **Risks and assumptions:** The [expense and finance design](../modules/expenses-finance.md) and the owning reviewed policy govern detailed states and choices.
- **Done when:** The stated outcomes and negative cases pass the applicable profiles at the affected entry points.
