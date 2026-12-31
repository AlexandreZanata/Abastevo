# Internal fuel stock

## 1. Purpose

Track an organization's internal fuel inventory and attribute the recorded consumption cost to its assets without duplicating the purchase.

## 2. Scope

F6 adds tanks, receipts, dispensing, transfers, measured adjustments and reconciliation. It does not initiate provider payments. Metering and valuation depend on exact approved evidence.

## 3. Entities and ownership

The organization owns internal tank, product stock, movement, measurement and reconciliation. A dispense links one source tank and one same-organization asset fueling. Movements preserve their original identity and supporting references.

## 4. Business rules

- **BR-STOCK-001 — Exact compatible stock.** Quantity and value are exact and product units remain distinct.
- **BR-STOCK-002 — Moving average.** Valuation follows EDR-029, with the input basis retained. Missing quantity or valuation is not zero: a receipt without `amount_centavos` and a measurement without `measured_milli` are refused with `VALIDATION_FAILED`, and only a sent zero means a gift or an empty tank.
- **BR-STOCK-003 — One consumption cost.** Inventory purchase does not duplicate the cost recognized at the approved dispense (EDR-013).
- **BR-STOCK-004 — Audited reconciliation.** Measurements and adjustments record their reason and authority and never rewrite prior movements.

## 5. Use cases

**UC-STOCK-01 — Receive stock.** An authorized member records the tank, product, accepted quantity, source value and evidence. The transaction changes scoped inventory once. A retry reuses the result.

**UC-STOCK-02 — Dispense.** An authorized member records the asset and quantity. Intake checks the current source, records the movement and links the internal fueling. A concurrent shortage follows review or the approved policy and remains visible.

**UC-STOCK-03 — Reconcile.** An authorized member compares measured and recorded stock, records a reason and an approved adjustment. Difference alone does not establish loss.

## 6. States and transitions

Movements are append-only facts with reviewed corrections. Reconciliation follows open, explained or adjusted under the [state catalog](../state-model.md). An explanation records evidence and makes no change. An adjustment is a separate authorized movement. Retry cannot reopen a terminal decision or dispense twice.

## 7. Roles and permissions

Use [stock permissions](../permissions.md), asset scope and current organization authority. Receiving, dispensing, adjusting and viewing are distinct powers. Whoever records movements (`stock.movement.record`) receives, dispenses, transfers and measures. Correcting the balance, by an adjustment or by a measurement that adjusts, also needs the management of the tanks (`stock.tank.manage`): owner, administrator and fleet manager. A driver cannot adjust stock by recording a fueling. Private evidence access is checked independently.

## 8. Offline, concurrency, idempotency and corrections

Field dispensing follows the approved offline matrix. Cached availability does not prove current stock. A late or conflicting fact stays for review. Transactions serialize the affected product stock and preserve movement idempotency. In-place edits to approved movements are prohibited.

### Synthetic web operation

The company panel requires both tank management and movement recording
hints. A dispense also needs an active asset from the permitted fleet.
Review the company, tank, quantity and applicable value or destination
before confirming. A lost reply locks the fields and retains the exact
command in memory for a retry in that context. If the page is closed or
the company changes, consult tank history before entering a new command.
This browser workflow requires connectivity. It does not certify offline
field dispensing, a real inventory or a supplier payment.

## 9. Events, notifications and integrations

The scoped stock module calls fueling and expense ports without crossing table ownership. Accepted movements notify projections through the existing job queue. Reports carry movement and method provenance. External purchasing and payment services are separate.

## 10. Data, formulas and examples

With recorded stock of 100 000 mL worth 60 000 centavos and a receipt of 50 000 mL worth 33 000, the pool is 150 000 mL worth 93 000. A 30 000 mL issue has a proportional cost of 18 600 centavos, leaving 120 000 mL and 74 400 centavos. Residual allocation follows exact rounding policy and source value is conserved. Different products are never combined in this calculation.

### Replenishment planning

In **Indicadores, manutenção e estoque → Quando pedir combustível**, the
operator chooses one active tank. A single statement on the movement list
with `replenishment_only=true` reads the scoped current balance, capacity,
product, unit, database time, count and sum of dispensations in the preceding
720 hours. It checks both `stock.movement.record` and `stock.tank.manage`.
The history page size is irrelevant. Transfers, adjustments and purchases
change the balance without becoming consumption. The observation window is
30 days, shortened for newer tanks to their observed history, rounded up to
whole days including days with no withdrawals. A backdated withdrawal can
extend that history up to 30 days. A shorter sample is called out.

Daily usage is dispensed quantity divided by days unless the operator enters
a positive daily assumption. Without either, show the missing basis and no
date. Usable stock is the positive part of balance minus minimum reserve.
Coverage is usable stock divided by daily usage. Order by the time of the
read plus coverage less delivery days and the supplier delay, or now when
that deadline has passed. The reorder level is reserve plus usage during
the combined lead time, rounded up to the nearest thousandth of the unit.
Surface the shortfall and warn when the tank capacity cannot cover that
level. Recalculate with a new balance on each request. Assumptions stay in
the current company screen and create no purchase, movement or expense.

## 11. Screens

| ID | Surface | Objective | Actor | Data and actions | Validation |
|---|---|---|---|---|---|
| SCR-STOCK-01 | PANEL | Inspect tank movements | Scoped stock manager | Recorded quantity, value, history and reconciliation | Source basis, exact units and five shared states |
| SCR-STOCK-02 | APP | Record an authorized dispense | Scoped field member | Tank, asset and quantity | Durable save, stale availability labelled and accessible errors |

## 12. Acceptance, dependencies, risks, phase and microtasks

[EP12](../backlog/ep12-fuel-stock.md) owns the tasks (implemented in F6 under [EDR-376](../decisions.md)). VAL-32 proves one-cost recognition (`MOVING_AVG_UNIT_V1`, `contracts/testdata/enterprise/stock/stock-valuation-v1.psv`, Go `fuelstock/domain` + Kotlin `EnterpriseFuelStock`, and real PostGIS flow in `TestManagementF6EndToEndFlow`). Concurrent issues, exact value conservation, product/unit checks (`422 STOCK_PRODUCT_MISMATCH`), overdraft refusal (`409 STOCK_INSUFFICIENT`), transfers, replay, rollback, and measurement adjustments are verified locally before dependent indicators.
