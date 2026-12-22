# EP08 — Fuelings and consumption

Task IDs, titles, phase, cut, type, effort, priority and dependencies
follow the existing [generated index](INDEX.md). Task descriptions
were reconstructed from the [fueling specification](../modules/fuelings.md), [validation scenarios](../testing.md) and F0 decisions.

Local F1 requires M0 closure and protected integration of the current
ADR-019 construction batch. See the
sequencing decision.

The C1 fueling path uses the approved synthetic receipt scope. Consumption, reference comparisons, amendments and other later work keep their indexed dependencies.

### EMP-FUEL-004 — Choose the supplier or station while recording a fueling
- **Meta:** module FUEL · phase F3 · cut - · priority P1 · type API · size M · state TODO
- **Objective:** Let the driver choose a private supplier or a catalog station offline. Linking a stored fueling in the panel is delivered (B-BR-EMP-744..745).
- **Rules and use cases:** BR-FUEL-011, BR-FUEL-012, BR-FUEL-013, BR-FUEL-014, BR-SRC-004, UC-FUEL-05
- **Depends on:** EMP-FUEL-002
- **Read first:** [fueling specification](../modules/fuelings.md) §§4–12, [validation scenarios](../testing.md) and F0 decisions
- **Scope:** in: supplier names on the device, intake of a chosen place, contracted supplier · out: public station writes and device coordinates
- **Areas:** existing: directory read ports, organization suppliers and fueling place links · proposed: place kinds in the signed fueling and the names in the device references
- **Steps:** Verify authorized catalog reference, private supplier and typed fallback independently of issuer and contract roles.
- **Deliverable:** Scoped supplier linkage with a complete no-match path.
- **Acceptance:** A fueling can be complete without a public station. Linking changes only the fueling record.
- **Negative cases:** Foreign private supplier, typed name creates a station, raw location captured, or issuer overwritten by the place.
- **Validation:** V-API, V-SQL, V-AUTHZ, V-ISO, V-PRIV · migration: prove additive upgrade and recovery if persistent state changes · rollback: close the new admission or projection path and preserve approved records, revisions and private data
- **Risks and assumptions:** The owning specification supplies business rules. Keep scope, synthetic C1 evidence and the applicable phase gates explicit.
- **Done when:** The stated outcomes and negative cases pass the applicable profiles at the affected entry points.

### EMP-FUEL-014 — Price reference snapshot at fueling time
- **Meta:** module FUEL · phase F3 · cut - · priority P2 · type API · size M · state TODO
- **Objective:** Preserve the source-specific price reference available at fueling acceptance.
- **Rules and use cases:** BR-FUEL-039, BR-SRC-001, BR-TRUTH-004, BR-KPI-012, UC-FUEL-11, VAL-15
- **Depends on:** EMP-FUEL-004
- **Read first:** [fueling specification](../modules/fuelings.md) §§4–12, [validation scenarios](../testing.md) and F0 decisions
- **Scope:** in: immutable snapshot of reference or unavailability per source · out: blending sources and treating a reference as a live paid price
- **Areas:** existing: official and community read models and fueling persistence · proposed: reference capture port
- **Steps:** Exercise no match, coverage and payment differences and repeated acceptance. Preserve origin, period, method and conditions.
- **Deliverable:** Scoped source-specific snapshot with deterministic replay.
- **Acceptance:** Each enabled source has an immutable value and basis or a reasoned unavailable state.
- **Negative cases:** Later source revision rewrites the snapshot, incompatible condition silently substituted, sources merged or no reference shown as zero.
- **Validation:** V-API, V-SQL, V-ISO, V-IDEM, V-MONEY · migration: prove additive upgrade and recovery if persistent state changes · rollback: close the new admission or projection path and preserve approved records, revisions and private data
- **Risks and assumptions:** The owning specification supplies business rules. Keep scope, synthetic C1 evidence and the applicable phase gates explicit.
- **Done when:** The stated outcomes and negative cases pass the applicable profiles at the affected entry points.

### EMP-FUEL-015 — Fueling amendment after approval and period lock
- **Meta:** module FUEL · phase F3 · cut - · priority P1 · type API · size S · state TODO
- **Objective:** Amend an approved fueling in place, through review, while preserving the original and period controls. The void is delivered (B-BR-EMP-653).
- **Rules and use cases:** BR-FUEL-023, BR-AMD-001, BR-AMD-002, BR-AMD-003, BR-AMD-004, BR-AMD-005, UC-FUEL-08
- **Depends on:** EMP-FUEL-003, EMP-PLAT-016, EMP-APPR-006
- **Read first:** [fueling specification](../modules/fuelings.md) §§4–12, [validation scenarios](../testing.md) and F0 decisions
- **Scope:** in: scoped amendment, review and recalculation handoff · out: editing or deleting approved history in place
- **Areas:** existing: review API, period locks and amendment kernel · proposed: fueling amendment commands
- **Steps:** Pin prior revision visibility, period denial, competing decisions and downstream recalculation.
- **Deliverable:** Audited amendment commands with prior revision intact.
- **Acceptance:** The approved revision stays effective until a reviewed amendment applies. Locked-period work follows the authorized reopening or adjustment rules.
- **Negative cases:** Self-approval, stale revision, unreviewed lock bypass, lost original or duplicate effect in cost and consumption.
- **Validation:** V-API, V-SQL, V-AUTHZ, V-ISO, V-IDEM, V-MONEY · migration: prove additive upgrade and recovery if persistent state changes · rollback: close the new admission or projection path and preserve approved records, revisions and private data
- **Risks and assumptions:** The owning specification supplies business rules. Keep scope, synthetic C1 evidence and the applicable phase gates explicit.
- **Done when:** The stated outcomes and negative cases pass the applicable profiles at the affected entry points.
