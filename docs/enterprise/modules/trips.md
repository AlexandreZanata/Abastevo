# Trips, missions and operational logbook

## 1. Purpose

Represent planned work and recorded field activity for one organization's assets and members. A trip is an operational record with independent delivery and review.

## 2. Scope

C1 starts and completes a driver-initiated trip offline. F4 adds missions, planned work, handovers, supervisor closure, checklist integration and amendments. Tracking and navigation remain their own approved capabilities. Payroll and electronic time recording are outside this contract.

## 3. Entities and ownership

The organization owns mission, trip, leg, stop and typed logbook event. A trip references its authorized asset, employee and meter evidence. Events retain actor and original time. Operational, sync and review state are independent. A completed trip can still await delivery and review.

## 4. Business rules

- **BR-TRIP-001 — Scoped execution.** Every event retains its creation organization, trip, asset and actor (BR-TEN-004).
- **BR-TRIP-002 — One active asset use.** Concurrent trip starts serialize against the asset. The second admissible field fact is held for review under VAL-07.
- **BR-TRIP-003 — Evidence survives closure.** Late facts and corrections preserve approved revisions and use the BR-AMD path.
- **BR-TRIP-004 — Operational time.** Instants, zones, gaps and source readings remain explicit. No working-hour, wage or time-clock result is derived (EDR-028).

## 5. Use cases

**UC-TRIP-01 — Execute offline.** An eligible driver selects a cached assigned asset, records the departure reading, starts, adds typed stops and finishes with the final reading or stated absence. Each event is durable before success. On reconnect current authority and asset state determine acceptance or review.

**UC-TRIP-02 — Submit and review.** The member checks related expense and document status and submits the current revision. An independent scoped reviewer approves, returns with a reason or rejects. Stale decisions fail and previous revisions remain.

For EMP-APPR-007, the submitting membership can request the latest field
decision with `POST /v1/orgs/{org_id}/trips/mine/{trip_id}/review/read`.
The server checks the current own-trips permission and the original submission.
An unsubmitted or foreign trip is indistinguishable from an unknown one.
Only a return opens another field submission. Its expected revision is the
returned revision. Acceptance advances it once. Later office amendments
have a separate review and never authorize field resubmission. Keep reviewer
identities, internal notes and correction evidence out of this projection.
Before it goes back, the author can add a note at the instant of the finish
(B-BR-EMP-782, BUC-EMP-402); the server holds any later one for review.

**UC-TRIP-04 — Look at any trip.** A member with `trip.trip.read` lists the
trips of the reach, whatever their state, with filters by operational state,
review state, reporting day and a part of the vehicle's or the responsible
person's identification, and opens one with its timeline, readings, usage,
handovers, closure and review entries
(`POST /v1/orgs/{org_id}/trips/list` and `/trips/{trip_id}/read`,
B-BR-EMP-703..706, BUC-EMP-373). The read shows no place and no text the driver
typed. Its fuelings and expenses come from their own review lists, with their
own permission (B-BR-EMP-707). Deciding stays in the review of UC-TRIP-02.

**UC-TRIP-03 — Hand over or close.** A currently permitted supervisor records the handover or justified closure of eligible open work. The panel offers only the people the server would accept as receivers and marks trips open for more than 30 hours. Missing final evidence remains missing and never becomes an invented distance (B-BR-EMP-636, BUC-EMP-347).

## 6. States and transitions

The [state catalog](../state-model.md) owns mission and trip states. Planning or assignment does not start execution. Pause and resume retain a continuous trip identity and event history. A cancellation is recorded under the allowed current state. Completion changes operational state only. Review uses BR-REV and void preserves history. An ended membership triggers handover rather than deleting or automatically completing work.

## 7. Roles and permissions

Use [trip and mission permissions](../permissions.md) with resource scope. Record, plan, review and amendment are independent actions. Author and beneficiary exclusions apply. Checklist or meter corrections use the respective owning permission. General trip reads grant no document-content or track read.

## 8. Offline, concurrency, idempotency and corrections

The [offline matrix](../offline-sync.md) governs each action. UUIDs and context are final locally. Intake records acknowledgement, audit and effect atomically. Hard dependencies retry. Conflicting admissible facts enter review. Last-write-wins never resolves a stale revision. Reporting days use the unit context stored with the fact.

## 9. Events, notifications and integrations

Typed trip events feed timeline, assignment and approved projection consumers through the existing job queue. Relevant membership ending and asset-state changes trigger scoped handover or review. Tracking consumes trip lifecycle through its explicit port and remains separately authorized.

## 10. Data, formulas and examples

A trip from 184 320 000 m to 184 610 000 m records 290 000 m of meter evidence. Correcting the final reading to 184 600 000 m requires a reviewed amendment and gives 280 000 m after acceptance. GPS, planned and provider distances remain separate. Crossing midnight does not split the trip's identity or fabricate duration.

## 11. Screens

| ID | Surface | Objective | Actor | Data and actions | Validation |
|---|---|---|---|---|---|
| SCR-TRIP-01 | APP | Execute an eligible trip | Scoped driver | Reading, start, typed events, pause and finish | Durable offline state, accessible controls and explicit gaps |
| SCR-TRIP-02 | PANEL | Inspect and review | Member with `trip.trip.read`; the decision needs `trip.trip.review` | List with filters, timeline, readings, linked costs, current revision | No self-approval, stale conflict and five shared states |
| SCR-TRIP-03 | PANEL | Plan and hand over work | Scoped planner | Missions, assignments and reasons | Current asset scope and permission, history retained |

### iOS driver lifecycle

The mission inbox reads `POST /v1/orgs/{org_id}/missions/mine/list` through the company
account session. It retains up to 100 entries for the verified employee. An accept or
decline produces a signed `trip.mission.respond` operation. Starting an accepted mission
binds its ID and the allowed asset to the trip. The app queues the start, pause, resume,
cancel and finish in the existing company outbox. Cancellation requires a reason. Changes
retain the trip identity and the revision sequence. A dependent command waits for its
predecessor's `ACCEPTED` receipt. Pending, held-for-review and refused commands remain
visible.

The return checklist reads the applicable template for the trip asset and keeps its answers
in the company partition. Required items, notes and acknowledgement are validated before the
app queues `check.run.complete`. A finished trip may link the run once the queue receives an
accepted result. An answer requiring a photo keeps the checklist draft since the current run
contract cannot carry that evidence. Tracking stays off and the trip carries no recorded
position or run clock. See the [iOS acceptance matrix](../../../iosApp/PARITY.md).

## 12. Acceptance, dependencies, risks, phase and microtasks

[EP06](../backlog/ep06-trips.md) supplies the detailed tasks and phases. VAL-01, VAL-07 and VAL-26 in [validation](../testing.md) prove the first cut, concurrency and amendment. Immediate SQL races, replay, revoked authority and scope cases are required. Field and device acceptance remains separate from source integration.
