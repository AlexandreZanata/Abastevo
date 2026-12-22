# EP19 — Internal administration and support

Task IDs, titles, phase, cut, type, effort, priority and dependencies
follow the existing [generated index](INDEX.md). Task descriptions
were reconstructed from the [existing admin contract](../../product/admin-tiers.md), [support journey](../journeys.md), [privacy and security](../privacy-security.md) and [decision register](../decisions.md).

Local F1 requires M0 closure and protected integration of the current
ADR-019 construction batch. See the
sequencing decision.

The [back-office](../modules/back-office.md) and [web](../ux-web.md) designs now record their boundaries. The recovered tasks preserve the existing staff boundaries and approved support rules. New staff powers, station expansion and billing activation retain their separate gates.

### EMP-BACK-002 — Legal-entity verification queue in the admin suite
- **Meta:** module BACK · phase F7 · cut - · priority P1 · type INT · size M · state TODO
- **Objective:** Let an authorized employee check that a company is the legal entity it declares.
- **Rules and use cases:** EDR-020, BR-ORG-016, BR-ORG-018, BR-TEN-008, BR-AUD-001, BR-AUD-003, BR-PRIV-021, UC-ORG-05, VAL-17
- **Depends on:** none
- **Read first:** [organization verification](../modules/organizations.md), [backoffice](../../product/backoffice.md), [decision register](../decisions.md)
- **Scope:** in: queue, evidence view, decision and admin screen for legal-entity verification · out: station requests, moderation, company list and support, which the backoffice already has
- **Areas:** existing: backoffice permissions, audit and queues · proposed: one permission and one queue for the verification
- **Steps:** Add the permission to the closed catalog. Prove review-state transitions, concurrency and bounded evidence handling.
- **Deliverable:** An admin queue and decision for the legal-entity workflow.
- **Acceptance:** Each item exposes only the evidence and actions allowed for its reviewer. A decision records what was checked, the outcome and its audit trail.
- **Negative cases:** Unapproved staff access, duplicate or stale decision, evidence of an unrelated case or a declaration shown as verified.
- **Validation:** V-API, V-SQL, V-AUTHZ, V-ISO, V-IDEM, V-PRIV, V-WEB · migration: rehearse additive queue state if needed · rollback: close admission and preserve recorded outcomes
- **Risks and assumptions:** Queue access does not confer general organization-content access.
- **Done when:** Normal review, forbidden access and concurrent decision checks pass with isolated synthetic cases.
