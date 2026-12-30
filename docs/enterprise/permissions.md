# Permissions, roles, scopes and active context

Module code `AUTH`. This file is both the module specification for authorization ([00-conventions](conventions.md) §4) and the single registry of roles and permission keys for every other module.

Evidence: EMP-AUTH-001 adds the code-frozen `orgaccess/domain` catalog and matrix evidence, without assigning roles or authorizing requests. Station representation (`administrator`, `manager` with four scopes, `backend/internal/modules/stationprofile/domain/claim.go`) and the admin-suite staff catalog (ADR-023, `backend/internal/modules/staff`) remain separate. EMP-AUTH-002 adds assignment persistence and locked membership/owner SQL policy; EMP-AUTH-003 adds the current authority service and guarded request binding. EMP-AUTH-004 adds the default-off pilot adapter; business record adapters and production routes remain owning-task work.

## 1. Purpose

Decide, on the server and for every action, whether this account may do this to this record now. The organization's managers need to give each employee exactly the access the job needs; employees need to see only what concerns them; the platform needs one rule that every module calls instead of ad-hoc checks.

## 2. Scope

- **Basic (F1):** fixed system roles, role assignments with organization and own-records scopes, the authorization service, organization context in every request, an entitlement gate, a conformance suite generated from the matrix in §7.3.
- **Next (F2–F3):** scopes by unit, cost centre, team and asset; auditor role and export gating.
- **Later (F6):** custom roles as named bundles of the same permission keys. Justification: fixed roles keep the authorization surface testable while the product is piloted; custom bundles are added when at least three pilot organizations need a combination the fixed roles cannot express, and they never introduce new permission keys.
- **Out of scope:** attribute-based policies written by customers, per-field permissions, and any permission decided on the client.

## 3. Entities and ownership

| Entity | Owner | Content | Invariants |
|---|---|---|---|
| Role | Platform (code-defined catalog, versioned) | Key, name, permission keys | A role's permissions change only with a new catalog version. |
| Permission key | Platform (code-defined) | `<module>.<resource>.<action>` | Defined once in §7.2. |
| Role assignment | Organization | Membership, role, scope type, scope target, `valid_from`, `valid_to`, assigned by, reason | Belongs to the membership's organization; scope target belongs to the same organization; periods never overlap for the same (membership, role, scope). |
| Delegation | Organization | Source assignment of the delegator, substitute, role, scope, start, end, reason | End date mandatory; never wider than what the delegator holds now; not a role assignment (EDR-423). |
| Active context | Device and web session | Personal, or one organization | Chosen by the user; never inferred from a record. |

Relations: an account has zero or more memberships; a membership has one or more role assignments; a role assignment points to one scope target. A station authority ([modules/station-claims](modules/station-claims.md)) is the scope target of station roles.

## 4. Business rules

- **BR-AUTH-001 — Four conditions.** An action is allowed only when all hold at the server's time: (1) the account has an active membership in the organization; (2) a valid role assignment of that membership contains the permission and its scope covers the target record; (3) the organization's state and plan allow the action; (4) the record's own rules (state, lock, separation of duties) allow it.
- **BR-AUTH-002 — Client identifiers are not proof.** Organization, membership, role or record identifiers sent by a client only select; the server recomputes every condition (BR-TEN-003).
- **BR-AUTH-003 — Permissions add up; restrictions do not disappear.** A member with several roles has the union of their permissions in each scope. Separation-of-duties rules still apply to each record (BR-REV-003).
- **BR-AUTH-004 — Scope coverage.** `ORG` covers every record of the organization. `UNIT` and `COST_CENTRE` cover records carrying that unit or cost centre. `TEAM` covers records authored by or assigned to an employee of that team. `ASSET` covers records of that asset. `STATION` covers one station under an active station authority. `SELF` covers records the member authored or is assigned to.
- **BR-AUTH-005 — Historical scope.** Coverage uses the unit, cost centre and asset stored on the record when it was created, not the current allocation of the asset or person.
- **BR-AUTH-006 — Last organization owner.** An organization always has at least one active `OWNER`. The last one cannot be removed, demoted, suspended or offboarded; ownership is transferred first ([modules/organizations](modules/organizations.md)).
- **BR-AUTH-007 — No escalation.** A member assigns only roles whose permissions are all within the member's own effective permissions for that scope (B-BR-EMP-740 for the two entry permissions). Only an `OWNER` assigns `OWNER`. Nobody changes their own assignments except an `OWNER` reducing their own, subject to BR-AUTH-006.
- **BR-AUTH-016 — Only an owner acts on an owner's access.** Suspending, reactivating or offboarding a membership that holds a live `OWNER` assignment (valid now, organization-wide) requires the acting member's current roles to include `OWNER`; anyone else, `ADMIN` included, receives `FORBIDDEN`, the same answer as ending an `OWNER` assignment without being one (BR-AUTH-007). The check runs inside the changing transaction after the organization lock, so a concurrent grant or end of `OWNER` is either seen or waits. It adds to BR-AUTH-006: an owner acting on another owner still cannot remove the last one. Reading the membership or its offboarding review stays under `idn.membership.manage`.
- **BR-AUTH-008 — Delegation is bounded.** A delegation has a mandatory end (default maximum 90 days, organization-configurable up to 180), cannot exceed the delegator's rights, ends when the delegator's right ends, and every action under it records the delegation (BR-AUD-005).
- **BR-AUTH-009 — Plans do not grant roles.** A subscription enables capabilities and limits for the organization. It never gives a person a role, and losing a capability never changes role assignments.
- **BR-AUTH-010 — Sensitive actions need fresh authentication.** Role and ownership changes, credential resets, full exports and API key issue require a session authenticated within the fresh window (existing convention: access token issued less than 15 minutes ago).
- **BR-AUTH-011 — Location and document content are separate permissions.** Seeing a live position, a recorded track or a document's content each needs its own permission, is not implied by reading the trip or expense, and is audited (BR-AUD-003).
- **BR-AUTH-012 — Context is explicit.** The app and the web always show whether the user is in personal mode or in a named organization. Changing context is a user action. A request names its organization in the path.
- **BR-AUTH-013 — Denials reveal nothing.** A caller without membership receives not-found (BR-TEN-006). A member without the permission receives `FORBIDDEN` with the missing permission key and no record data.
- **BR-AUTH-014 — Changes take effect at once.** Ending or changing an assignment or membership applies to the next request. Cached sessions, queued operations and open screens do not extend a removed right ([10-offline-sync](offline-sync.md) defines what happens to operations recorded offline before the change).
- **BR-AUTH-015 — Station roles need a live authority.** Station permissions are evaluated against the station authority's current state; a suspended, expired or revoked authority denies them whatever the role assignment says.

## 5. Use cases

**UC-AUTH-01 — Assign a role.** Actor: member with `auth.role.assign` on the target scope. Preconditions: target membership active; fresh authentication. Main flow: choose member, role, scope and optional end date → server checks BR-AUTH-007 and scope ownership → assignment created → audit event → the member's next request sees it. Alternatives: role not grantable by the actor → `FORBIDDEN`; overlapping identical assignment → `CONFLICT`; scope target archived → `VALIDATION_FAILED`. Result: assignment active from `valid_from`.

**UC-AUTH-02 — End or change an assignment.** Actor: as UC-AUTH-01. Main flow: set `valid_to` now (or create a new assignment with the new scope and end the old one in one transaction) with a reason. Alternatives: would remove the last `OWNER` → `LAST_OWNER`; actor changing own rights upward → `FORBIDDEN`. Result: effective on the next request (BR-AUTH-014).

**UC-AUTH-03 — Delegate temporarily.** Actor: member with `auth.delegation.manage` who holds the role being delegated. Main flow: choose substitute, role, scope, start and end → server checks BR-AUTH-008 → delegation created → the substitute is notified. Alternatives: end missing or beyond the maximum → `VALIDATION_FAILED`; substitute would approve their own records → allowed to hold the role, still blocked per record by BR-REV-003. Result: substitute acts until the end date; the delegation ends automatically.

**UC-AUTH-04 — Switch context.** Actor: any signed-in user. Main flow: open the context switcher → the app lists personal mode and each organization with an active membership → user picks one → the app shows that organization's enterprise home. Alternatives: membership suspended → listed as unavailable with the reason; no connection → last known list, marked "not confirmed"; pending operations of another context stay queued untouched (BR-TEN-004). Result: context changed on this device only.

**UC-AUTH-05 — Authorize a request (system).** Actor: authorization service. Flow: authenticate session (and device proof for app writes) → resolve organization and membership → check organization state → find a covering assignment → check entitlement → run record rules → allow, or answer with the first failing condition's error (§10). Result: decision plus audit event when the action is a write or a sensitive read.

**UC-AUTH-06 — See my access.** Actor: any member. Flow: open "My access" → list of roles, scopes, end dates and delegations received. Result: the member understands why something is or is not available.

## 6. States and transitions

Role assignment:

| From | To | Actor | Validation | Effect | Reversal |
|---|---|---|---|---|---|
| — | `SCHEDULED` | Assigner | BR-AUTH-007; `valid_from` in the future | None until start | End before start |
| — / `SCHEDULED` | `ACTIVE` | Assigner or time | Membership active | Permissions apply | End the assignment |
| `ACTIVE` | `ENDED` | Assigner, time (`valid_to`), offboarding | BR-AUTH-006 | Permissions stop on next request | New assignment; history kept |
| `ACTIVE` | `INEFFECTIVE` | System | Membership suspended, organization suspended, or station authority not active | Permissions denied while the cause lasts | Automatic when the cause ends |

`INEFFECTIVE` is derived at evaluation time, not stored. Assignments are never deleted.

## 7. Roles and permissions

### 7.1 System roles (catalog `org-roles-v1`)

| Role | Interface (pt-BR) | Intent | Typical scope |
|---|---|---|---|
| `OWNER` | Proprietário | Final authority over the organization, its plan and its owners | ORG |
| `ADMIN` | Administrador | Runs the organization: structure, people, access | ORG |
| `FLEET_MANAGER` | Gestor de frota | Assets, assignments, missions, maintenance | ORG or UNIT |
| `SUPERVISOR` | Supervisor | Follows operations and reviews trips of a unit or team | UNIT or TEAM |
| `FINANCE` | Financeiro | Expenses, documents, budgets, payables, periods | ORG, UNIT or COST_CENTRE |
| `APPROVER` | Aprovador | Decides on submitted records within a scope | UNIT, COST_CENTRE or TEAM |
| `DRIVER` | Motorista | Drives and records own operations | SELF (plus assigned assets) |
| `OPERATIONS_STAFF` | Funcionário operacional | Records fuelings, expenses, checklists and stock movements without driving | SELF or UNIT |
| `AUDITOR` | Auditor | Reads only the audit trail, the record of each change made in the company and of who made it; changes nothing | ORG |
| `STATION_ADMIN` | Administrador do posto | Manages a station's business data and team | STATION |
| `STATION_MANAGER` | Gerente do posto | Day-to-day station data: prices, promotions, replies | STATION |
| `STATION_ATTENDANT` | Atendente | Confirms voucher redemptions | STATION |
| `DATA_MANAGER` | Gestor de dados | Manages Data API keys and reads usage | ORG |

`STATION_ADMIN` and `STATION_MANAGER` map to the existing representation roles `administrator` and `manager` (STATION_PROFILE_CONTRACT_FREEZE). No generic account role `OWNER` is created outside an organization; the existing freeze ("No `OWNER` role exists anywhere in this scope") keeps applying to station representation.

### 7.2 Permission registry (`org-permissions-v6`)

Every permission used by any module is listed here. A module that needs a new key adds it here first.

| Key | Allows |
|---|---|
| `fiscal.ledger.manage` | Operating ledger, monthly summaries and non-fiscal drafts within the [permitted establishments](fiscal/establishments.md). No delegation, station authority, legal issuance or Stripe administration (org-permissions-v11, EDR-457). |
| `fiscal.ledger.read` | Read the accountant statement, ageing and lists of the Fiscal ledger. No posting (org-permissions-v12, B-BR-FIS-250). |
| `fiscal.document.read` / `fiscal.document.prepare` / `fiscal.document.approve` / `fiscal.document.export` | Read stored fiscal documents / prepare a draft / hold a stored document / take the package of a month (org-permissions-v12). |
| `fiscal.document.issue` / `fiscal.document.cancel` | Nothing. Registered and granted to no role (org-permissions-v12). |
| `org.settings.read` / `org.settings.manage` | Read / change organization settings and policies |
| `org.structure.manage` | Create, read in full and archive units, cost centres, teams; their active names are read with `org.settings.read` (B-BR-EMP-730) |
| `org.legal_entity.manage` | Declare legal entities and request verification |
| `org.ownership.transfer` | Start an ownership transfer |
| `org.ownership.respond` | Attempt a private ownership proposal read, acceptance or cancellation; actual participant check is mandatory |
| `org.lifecycle.manage` | Request archive or closure |
| `org.group.manage` | Propose and accept consolidation grants |
| `idn.employee.read` / `idn.employee.manage` | Read / create and edit employee records |
| `idn.invitation.manage` | Issue, resend, revoke invitations |
| `idn.credential.manage` | Issue activation codes, reset managed credentials, revoke devices |
| `idn.membership.manage` | Suspend, reactivate, offboard, rehire |
| `auth.role.read` / `auth.role.assign` | Read / change role assignments |
| `auth.delegation.manage` | Create and end delegations of own roles |
| `fleet.asset.read` / `fleet.asset.manage` | Read / register and change assets |
| `fleet.asset.assign` | Assign assets to employees |
| `fleet.reservation.manage` | Reserve and block assets |
| `fleet.supplier.manage` | Maintain the organization's suppliers |
| `fleet.supplier.manage` | Maintain suppliers |
| `meter.reading.record` / `meter.reading.correct` | Record a reading / correct or void one |
| `trip.mission.manage` | Plan and assign missions |
| `trip.trip.start` | Start and record own trips |
| `trip.trip.read` | Read trips in scope |
| `trip.trip.close_for_other` | Close another person's trip with a reason |
| `trip.trip.review` | Approve, return or reject trips |
| `check.checklist.execute` / `check.template.manage` | Fill a checklist / maintain templates |
| `check.incident.report` / `check.incident.manage` | Report / handle incidents and damages |
| `route.plan.manage` | Create and change route plans |
| `gps.location.read_live` | See live positions of trips in progress |
| `gps.track.read` | See recorded tracks |
| `gps.geofence.manage` | Maintain geofences and location alerts |
| `fuel.fueling.record` | Record own fuelings |
| `fuel.fueling.read` | Read fuelings in scope |
| `fuel.fueling.review` | Approve, return or reject fuelings |
| `fuel.fueling.amend` | Amend or void approved fuelings |
| `doc.document.attach` | Upload and link documents to own records |
| `doc.document.read` | See that documents exist and their metadata |
| `doc.document.view_content` | Open a document's content |
| `doc.document.confer` | Record a conference result |
| `doc.document.allocate` | Allocate document amounts |
| `exp.expense.record` | Record own expenses |
| `exp.expense.read` | Read expenses in scope |
| `exp.expense.review` | Approve, return or reject expenses |
| `exp.category.manage` | Maintain expense categories |
| `appr.policy.manage` | Maintain approval policies |
| `budg.budget.read` / `budg.budget.manage` | Read / maintain budgets and holds |
| `fin.payable.read` | Read payables and payments |
| `fin.payment.record` | Record payments, reimbursements, advances and supplier payables |
| `fin.period.close` / `fin.period.reopen` | Lock / reopen a period. Until a period read key exists, `fin.period.close` also gates period list and read (EDR-149); period grants must cover the whole organization. |
| `maint.request.create` | Ask for maintenance |
| `maint.workorder.manage` / `maint.workorder.review` | Run / approve work orders |
| `maint.plan.manage` | Maintain preventive plans and expiries |
| `stock.tank.manage` | Maintain internal tanks and correct their balance |
| `stock.movement.record` | Record receipts, dispensing, transfers and measurements |
| `stock.reconcile` | Reserved for the correction of a balance; unassigned, `stock.tank.manage` holds it today |
| `kpi.dashboard.read` | Read indicators |
| `find.finding.read` / `find.finding.resolve` | Read / decide findings |
| `rpt.export.run` | Run exports and reports; each export kind also needs the read permission it declares (EMP-AUTH-011), and the complete company export `org.settings.manage` as well (B-BR-EMP-867) |
| `audit.event.read` | Read the audit trail |
| `import.batch.run` | Import files |
| `notif.rule.manage` | Maintain organization alert rules |
| `integ.connection.manage` | Maintain integrations and their secrets |
| `subs.plan.read` / `subs.plan.manage` | Read / change plan and billing |
| `data.key.manage` / `data.usage.read` | Manage API keys / read usage |
| `claim.claim.submit` | Submit a station claim for the organization |
| `stn.team.manage` | Manage a station's team |
| `stn.profile.edit` | Edit a station's business profile |
| `stn.price.publish` | Publish announced prices and promotions |
| `stn.reply.official` | Reply to reviews as the business |
| `stn.metrics.read` | Read station interaction metrics |
| `agree.agreement.manage` | Propose, accept and end agreements |
| `agree.authorization.issue` | Issue fueling authorizations (fleet side) |
| `agree.redemption.confirm` | Confirm redemptions (station side) |
| `back.support.approve` | Approve a platform support session |

### 7.3 Matrix: action × role × scope

Cell values: `O` allowed in the whole assigned scope; `S` allowed on own records and assigned assets only; `—` not allowed. A role assigned to a unit, cost centre or team applies `O` inside that scope only. Station roles apply inside their station.

| Action (permission) | OWNER | ADMIN | FLEET_MGR | SUPERVISOR | FINANCE | APPROVER | DRIVER | OPS_STAFF | AUDITOR |
|---|---|---|---|---|---|---|---|---|---|
| Invite (`idn.invitation.manage`) | O | O | — | — | — | — | — | — | — |
| Manage employees (`idn.employee.manage`) | O | O | — | — | — | — | — | — | — |
| Read employees (`idn.employee.read`) | O | O | O | O | O | O | — | — | — |
| Reset corporate access (`idn.credential.manage`) | O | O | — | — | — | — | — | — | — |
| Offboard (`idn.membership.manage`) | O | O | — | — | — | — | — | — | — |
| Assign roles (`auth.role.assign`) | O | O¹ | — | — | — | — | — | — | — |
| Delegate own role (`auth.delegation.manage`) | O | O | O | O | O | O | — | — | — |
| Read settings (`org.settings.read`) | O | O | O | O | O | O | — | — | — |
| Fiscal beta ledger and drafts (`fiscal.ledger.manage`) | O | O | — | — | O | — | — | — | — |
| Read the Fiscal ledger, read and prepare documents (`fiscal.ledger.read`, `fiscal.document.read`, `fiscal.document.prepare`) | O | O | — | — | O | — | — | — | — |
| Hold and export Fiscal documents (`fiscal.document.approve`, `fiscal.document.export`) | O | O | — | — | — | — | — | — | — |
| Issue or cancel a Fiscal document (`fiscal.document.issue`, `fiscal.document.cancel`) | — | — | — | — | — | — | — | — | — |
| Change settings (`org.settings.manage`) | O | O | — | — | — | — | — | — | — |
| Manage structure (`org.structure.manage`) | O | O | — | — | — | — | — | — | — |
| Declare legal entities (`org.legal_entity.manage`) | O | O | — | — | — | — | — | — | — |
| Transfer ownership (`org.ownership.transfer`) | O | — | — | — | — | — | — | — | — |
| Respond to ownership proposal (`org.ownership.respond`) | O | O | O | O | O | O | O | O | O |
| Manage assets (`fleet.asset.manage`) | O | O | O | — | — | — | — | — | — |
| Read assets (`fleet.asset.read`) | O | O | O | O | O | O | S | S | — |
| Assign vehicle (`fleet.asset.assign`) | O | O | O | O | — | — | — | — | — |
| Reserve and block assets (`fleet.reservation.manage`) | O | O | O | O | — | — | — | — | — |
| Maintain suppliers (`fleet.supplier.manage`) | O | O | O | — | O | — | — | — | — |
| Record reading (`meter.reading.record`) | O | O | O | O | — | — | S | S | — |
| Correct reading (`meter.reading.correct`) | O | O | O | O | — | — | — | — | — |
| Plan missions (`trip.mission.manage`) | O | O | O | O | — | — | — | — | — |
| Start trip (`trip.trip.start`) | S | S | S | S | — | — | S | — | — |
| Read trips (`trip.trip.read`) | O | O | O | O | O | O | S | S | — |
| Close for another (`trip.trip.close_for_other`) | O | O | O | O | — | — | — | — | — |
| Review trips (`trip.trip.review`) | O | O | O | O | — | O | — | — | — |
| Fill checklist (`check.checklist.execute`) | S | S | S | S | — | — | S | S | — |
| Report incident (`check.incident.report`) | S | S | S | S | — | — | S | S | — |
| Handle incidents, release blocks (`check.incident.manage`) | O | O | O | O | — | — | — | — | — |
| Maintain checklist templates (`check.template.manage`) | O | O | O | — | — | — | — | — | — |
| Maintain geofences (`gps.geofence.manage`) | O | O | O | O | — | — | — | — | — |
| Plan routes (`route.plan.manage`) | O | O | O | O | — | — | — | — | — |
| See live location (`gps.location.read_live`) | O | O | O | O | — | — | S² | — | — |
| See recorded track (`gps.track.read`) | O | O | O | O | — | — | S² | — | — |
| Record fueling (`fuel.fueling.record`) | S | S | S | S | — | — | S | S | — |
| Read fuelings (`fuel.fueling.read`) | O | O | O | O | O | O | S | S | — |
| Review fuelings (`fuel.fueling.review`) | O | O | O | — | O | O | — | — | — |
| Amend approved fueling (`fuel.fueling.amend`) | O | O | O | — | O | — | — | — | — |
| Attach document (`doc.document.attach`) | S | S | S | S | O | — | S | S | — |
| See documents (`doc.document.view_content`) | O | O | O | — | O | O | S | S | — |
| Confer document (`doc.document.confer`) | O | O | — | — | O | — | — | — | — |
| Register expense (`exp.expense.record`) | S | S | S | S | S | — | S | S | — |
| Read expenses (`exp.expense.read`) | O | O | O | O | O | O | S | S | — |
| Approve (`exp.expense.review`) | O | O | — | — | O | O | — | — | — |
| Manage budgets (`budg.budget.manage`) | O | O | — | — | O | — | — | — | — |
| Record payment (`fin.payment.record`) | O | — | — | — | O | — | — | — | — |
| Close / reopen period (`fin.period.close`, `.reopen`) | O | — | — | — | O | — | — | — | — |
| Manage work orders (`maint.workorder.manage`) | O | O | O | — | — | — | — | — | — |
| Ask for maintenance (`maint.request.create`) | S | S | O | O | — | — | S | S | — |
| Record stock movement (`stock.movement.record`) | O | O | O | — | — | — | — | O | — |
| Read indicators (`kpi.dashboard.read`) | O | O | O | O | O | — | — | — | — |
| Resolve findings (`find.finding.resolve`) | O | O | O | — | O | — | — | — | — |
| Export (`rpt.export.run`) | O | O | O | — | O | — | — | — | — |
| Read audit trail (`audit.event.read`) | O | O | — | — | — | — | — | — | O |
| Import files (`import.batch.run`) | O | O | O | — | O | — | — | — | — |
| Manage integrations (`integ.connection.manage`) | O | O | — | — | — | — | — | — | — |
| Manage plan (`subs.plan.manage`) | O | — | — | — | — | — | — | — | — |
| Read plan (`subs.plan.read`) | O | O | — | — | O | — | — | — | — |
| Approve support session (`back.support.approve`) | O | O | — | — | — | — | — | — | — |
| Submit station claim (`claim.claim.submit`) | O | O | — | — | — | — | — | — | — |
| Manage agreements (`agree.agreement.manage`) | O | O | O⁴ | — | O | — | — | — | — |
| Issue fueling authorization (`agree.authorization.issue`) | O | O | O | O | — | — | — | — | — |

¹ `ADMIN` cannot assign `OWNER` (BR-AUTH-007). ² A driver sees the track and position of their own trips only. ⁴ Fleet side only.

Station and data roles:

| Action (permission) | STATION_ADMIN | STATION_MANAGER | STATION_ATTENDANT | DATA_MANAGER | OWNER / ADMIN |
|---|---|---|---|---|---|
| Represent a station: edit profile (`stn.profile.edit`) | O | O | — | — | by assignment only |
| Publish prices and promotions (`stn.price.publish`) | O | O | — | — | by assignment only |
| Official reply (`stn.reply.official`) | O | O | — | — | by assignment only |
| Manage station team (`stn.team.manage`) | O | — | — | — | by assignment only |
| Read station metrics (`stn.metrics.read`) | O | O | — | — | by assignment only |
| Station side of agreements (`agree.agreement.manage`) | O | — | — | — | by assignment only |
| Confirm redemption (`agree.redemption.confirm`) | O | O | O | — | by assignment only |
| Manage API keys (`data.key.manage`) | — | — | — | O | O |
| Read API usage (`data.usage.read`) | — | — | — | O | O |

An organization `OWNER` or `ADMIN` does not represent a station by being owner or admin. Station permissions always come from a station role assignment under an active station authority (BR-AUTH-015).

### 7.4 Initial source-catalog interpretation

EMP-AUTH-001 freezes the 13 canonical roles and 84 registry keys above.
The initial v1 matrix covers 61 keys; the other 23 remain registered but
unassigned, with denied coverage even for OWNER. Proposed role rows in
owning module documents do not silently extend this matrix. A later grant
needs an explicit matrix revision and catalog version change.
EMP-ORG-004 explicitly adopts the module's recommended legal-management row
for OWNER and ADMIN under the maintainer's autonomous decision authorization
(EDR-037). Version org-permissions-v2 covers 62 keys, leaving 22 unassigned.
These are exactly two new positive cells; all other 1,090 cells and the four
independent current-authority conditions remain unchanged. This row grants no
verification, station representation or external-registry authority.

The literal stock.reconcile key is retained as the registry's sole
two-segment compatibility exception; it stays unassigned. Measurements and
adjustments are recorded through `stock/movements/record`: a measurement
under `stock.movement.record`, and a correction of the balance under
`stock.tank.manage` as well. Other keys use the documented three-segment format; no new alias is inferred.

O and S are static coverage descriptors, not a request decision. Every
positive descriptor retains the four conditions of BR-AUTH-001. The four
footnotes are explicit restrictions. For agree.agreement.manage, main-table
roles act on the fleet side, and STATION_ADMIN acts on the station side
with live station authority; the station table's "by assignment only" does
not turn an organization OWNER/ADMIN into a station representative. Fleet
and station views retain separate party scopes (station-commerce §7).

Catalog lookup does not persist assignments, interpret a subscription as a
role, evaluate current scope/time, waive self-review rules or enable the
membership database policy. Actual authority remains AUTH-002/003 work.

EMP-AUTH-011 proves the AUDITOR column on every routed organization route
(EDR-166, EDR-455): the audit trail is the only company read it reaches, the
answer to an ownership proposal addressed to that person is the only write, and
every other route is `FORBIDDEN` with its key. `org.ownership.respond` stays a
personal consent key; period reads stay under `fin.period.close` (EDR-149).
Evidence

## 8. Offline, concurrency, idempotency and corrections

EMP-AUTH-002 persistence interpretation (2026-11-11): F1 stores ORG with
the organization's own ID and SELF with the assignment's membership ID.
OWNER uses ORG; station roles stay unavailable until STATION/live-authority
storage exists. A bound INVITED membership may hold staged periods for an
atomic admission, without becoming a current authorization candidate.
Managed memberships cannot receive OWNER. All intervals are half-open UTC;
PostgreSQL persists microsecond precision. Ending records a server timestamp
and revision, including cancellation before a scheduled start, without
rewriting the original validity or deleting history.

EMP-AUTH-006 interpretation (2026-11-14, EDR-160/161): `UNIT`, `COST_CENTRE`,
`TEAM` and `ASSET` assignments name one live structure of the same
organization (foreign → `NOT_FOUND`, archived or `DRAFT` asset →
`VALIDATION_FAILED`); archiving neither ends nor is blocked by them. Coverage
uses the record's stored snapshot (held meter readings today) or an asset's
FLEET-005 allocation at the evaluated instant; `TEAM` covers records whose
author or assignee was linked to the team at the record's instant.
Organization-level resources carry no structure. A structural
`auth.role.assign` manages no roles; an owner may only keep or narrow an own
assignment's scope.

EMP-FLEET-006 interpretation (2026-11-14, EDR-165): a current `SELF` grant with
a positive `fleet.asset.read` rule covers an asset while it is assigned to the
member at the evaluated instant (membership and assignment periods both contain
it); no other permission gains SELF coverage from an assignment, except
`meter.reading.record` in the signed intake (EMP-METER-002).

EMP-METER-002 interpretation (2026-11-14, EDR-173/174): in the signed meter
intake a `SELF` grant with a positive `meter.reading.record` rule covers an
asset while it is assigned to the member; a field reading applies only with
coverage continuous from its declared instant to its receipt, is held
`PERMISSION_CHANGED` when the coverage existed earlier, and is `FORBIDDEN` when
it never existed. Structural grants and `ORG`-scoped own-records cells stay
unsupported in the signed intake.

EMP-FUEL-002 interpretation (2026-11-14, EDR-177): in the signed intake
`fuel.fueling.record` (an `S` cell for every holder) is covered by an `ORG`
grant with a positive rule (the new fueling is the member's own record), and by
a `SELF` grant only while the asset is assigned to the member and the member is
the responsible employee, with EDR-118 continuity; structural grants stay
unsupported in the signed intake. A receipt replay needs current
`fuel.fueling.read` over the stored record and its unit/cost-centre snapshot.

EMP-AUTH-007 interpretation (EDR-423..426, B-BR-EMP-720..728): a delegation
is an extra live grant derived, at each decision, from the delegator's current
assignment. `OWNER` and `ADMIN` never pass; they pass `FLEET_MANAGER`,
`SUPERVISOR` or `APPROVER`, and `OWNER` also `FINANCE`. A fleet manager passes
the own role or `SUPERVISOR`; the others pass the own role. Rights over own
records, and every key outside the closed list in `orgaccess/domain`, never
pass, so a delegation has no effect in the signed intake. A
`SELF` scope is never a source or a target.

The shared organization lock protects assignment overlap and continuous
surviving-owner coverage through future expiry. The union of the surviving
active owners' periods must cover the remaining time without gaps; adjacent
finite and future intervals are valid. Account-deletion reservations do not
count. Membership end atomically ends every remaining assignment, and
personal-account status reductions use the same owner fence. These storage
guards do not establish an assigner's current permission or fresh session;
AUTH-003/009 and onboarding own those application checks and audit.

- **Offline:** the app caches the member's effective permissions per organization to shape the interface (hide what cannot be done). The cache never authorizes; the server decides when the operation arrives ([10-offline-sync](offline-sync.md)). The cached set carries the time it was confirmed and is shown as "not confirmed" after 24 hours offline.
- **Concurrency:** two administrators changing the same member's assignments act on a version of the member's assignment set; the second write on a stale version fails with `CONFLICT`. Removing the last owner is checked inside the transaction with a row lock on the organization.
- **Idempotency:** assignment commands carry an idempotency key; a repeat returns the first result.
- **Corrections:** an assignment made by mistake is ended, not deleted; the audit trail keeps both events.

## 9. Events, notifications and integrations

Produced: `auth.assignment.created`, `auth.assignment.ended`, `auth.delegation.created`, `auth.delegation.ended`, `auth.access.denied` (sampled, for security review). Consumed: `idn.membership.suspended`, `idn.membership.ended`, `org.organization.suspended`, `claim.authority.suspended` (to evaluate `INEFFECTIVE`). Notifications: the affected member is told when a role is given, changed, delegated or removed. No external integration.

Own inbox and notice preferences use the special SELF_NOTICE boundary (account-bound current membership, no catalog permission); a dedicated inbox permission is an AUTH-owned future decision (EDR-151).

## 10. Data, formulas and examples

Decision order and error codes (first failure wins):

| Step | Check | Error |
|---|---|---|
| 1 | Session valid; device proof valid for app writes | `UNAUTHENTICATED` |
| 2 | Active membership of the account in the path organization | `NOT_FOUND` |
| 3 | Membership not suspended | `MEMBERSHIP_SUSPENDED` |
| 4 | Organization state allows the action | `ORG_SUSPENDED`, `ORG_ARCHIVED` |
| 5 | A valid assignment has the permission and covers the record | `FORBIDDEN` (with the permission key) |
| 6 | Fresh authentication when required | `FRESH_AUTH_REQUIRED` |
| 7 | Capability enabled and limit not exceeded | `ENTITLEMENT_REQUIRED`, `LIMIT_REACHED` |
| 8 | Record rules | module error such as `SELF_APPROVAL`, `PERIOD_LOCKED`, `CONFLICT` |

Example 1. Ana is `SUPERVISOR` of unit Norte and `DRIVER`. Bruno, a driver of unit Sul, submits a trip. Ana opens it: step 5 fails, because her supervisor scope does not cover unit Sul and her driver scope covers only her own records. She receives `FORBIDDEN` with `trip.trip.read` and no trip data.

Example 2. Ana submits her own trip in unit Norte and then tries to approve it. Step 5 passes (`trip.trip.review` in unit Norte). Step 8 fails with `SELF_APPROVAL` (BR-REV-003).

Example 3. Vehicle V was in unit Norte in March and moved to unit Sul in April. A March fueling of V stays readable by the Norte finance role and not by the Sul finance role (BR-AUTH-005).

## 11. Screens

| ID | Surface | Objective | Actor | Data | Actions | Rules and permissions | Validations and states |
|---|---|---|---|---|---|---|---|
| SCR-AUTH-01 | PANEL | See who has which access | `auth.role.read` | Members, roles, scopes, end dates, delegations | Filter, open member | BR-AUTH-013 | Empty: "Only you have access so far" with an invite action. Forbidden: standard pattern. |
| SCR-AUTH-02 | PANEL | Give, change or end a role | `auth.role.assign` | Role catalog with plain descriptions, scope picker, end date, reason | Save, end | BR-AUTH-006, 007, 010 | Errors shown next to the field: `LAST_OWNER`, not grantable, overlap. Asks for fresh authentication when needed. |
| SCR-AUTH-03 | PANEL | Delegate to a substitute | `auth.delegation.manage` | Own roles, substitute, period; given and received | Create, end early | BR-AUTH-008; B-BR-EMP-720..728 | End date required; maximum shown. |
| SCR-AUTH-04 | APP | Choose personal mode or an organization | Any signed-in user | Personal mode, organizations with state, pending operations per context | Switch | BR-AUTH-012, BR-TEN-004 | Offline: list marked "not confirmed". Suspended membership: disabled with reason. Screen-reader label announces the active context. |
| SCR-AUTH-05 | APP, PANEL | Understand own access | Any member | Roles, scopes, end dates | None | — | Empty state not possible (a member has at least one role). |
| SCR-AUTH-06 | APP, PANEL | Explain a denial | Any member | The action that was denied and who can grant it | Go back | BR-AUTH-013 | Shared "no permission" pattern used by every module. Never shows record data. |

## 12. Acceptance, dependencies, risks, phase and microtasks

Acceptance criteria:

1. Every row of §7.3 is covered by a generated test that passes for allowed cells and is denied for `—` cells, in a two-organization fixture.
2. A request with a valid session and another organization's identifier returns not-found with an empty body beyond the error envelope.
3. Ending an assignment denies the member's next request without any session change.
4. The last owner cannot be removed through any path (role end, membership suspension, offboarding, account deletion).
5. A delegated action shows actor and delegation in the audit trail and stops at the end date.
6. Examples 1 to 3 in §10 pass as written.

Dependencies: [modules/identity](modules/identity.md) (memberships), [modules/organizations](modules/organizations.md) (scope targets), [09-architecture](architecture.md) (request context), EMP-GOV-001 (tenancy decision).

Risks: role sprawl (kept in check by the fixed catalog); scope confusion when assets move (BR-AUTH-005 and example 3); interface hiding mistaken for authorization (BR-AUTH-002 and the conformance suite).

Phase: F1 for the core; F2 scopes; F3 delegation and auditor; F6 custom roles. Microtasks: EMP-AUTH-001 to EMP-AUTH-011.

Settings-read amendment (EMP-ORG-008, EDR-043): org-permissions-v3 adopts only
its proposed read row above. All other cells retain v2, including the explicit
legal-management row. Roles without a published grant remain denied.

Ownership-response amendment (PR #203 review, EDR-048):
`org-permissions-v4` adds only `org.ownership.respond` with ORG descriptor
coverage for all thirteen fixed roles, including the four station/data roles.
Every v3 cell is preserved. This is permission to attempt a fresh, scoped
response, not to inspect any proposal in the organization. Server-owned attempt
facts bind SELF coverage to the current member; the source transaction checks
actual participant identities under the retained root lock before returning
private state/receipts or changing anything. Station authority requirements are
unchanged. An ACTIVE membership with no live role remains denied until an
ordinary authorized role grant restores coverage. UNIT/COST_CENTRE/TEAM/ASSET
grants are managed through the same role routes since AUTH-006
(B-BR-EMP-235..238).

AUTH-005 review clarification: permission containment is literal, including
coverage and requirements. Neither OWNER nor ADMIN receives a wildcard. Some
ORG templates exceed a single OWNER/ADMIN template; the actor's current union
must actually cover every descriptor. A SELF-narrowed grant is compared at
SELF coverage. OWNER may reduce its own assignment only within its existing
permissions and while another valid owner remains. `auth.role.assign` owns the
five POST management/read routes; there are no `auth.role.end`, `auth.role.read`
or `auth.role.list` aliases. Archived reads and access reductions remain allowed
under current proof; new grants/changes do not.

Authorization-conformance checkpoint (EMP-AUTH-009, EDR-063): the
independent v4 fixture covered85 keys × 13 roles (1,105 descriptor cells); the
current v5 fixture keeps that shape. The
[route inventory](../../contracts/testdata/enterprise/authorization-routes-v1.json)
and [current acceptance profile](testing.md#5-authorization-sampling)
distinguish current-source request coverage from future permissions/scopes.
The complete production-router gate already exists in cmd/api; this checkpoint
does not introduce a second runtime registry or expand the fixed policy.

Reservation and checklist amendment (EDR-190, EDR-191; B-BR-EMP-292/293):
`org-permissions-v5` grants three keys that were registered but unassigned.
`fleet.reservation.manage` takes exactly the `fleet.asset.assign` column
(OWNER, ADMIN, FLEET_MANAGER, SUPERVISOR), as [fleet](modules/fleet.md) §7
assumed; `check.template.manage` (OWNER, ADMIN, FLEET_MANAGER) and
`check.incident.manage` (OWNER, ADMIN, FLEET_MANAGER, SUPERVISOR) adopt the
[maintenance](modules/maintenance.md) §7 proposals. All eleven new cells are `O`
with only the four BR-AUTH-001 conditions; every other v4 cell is preserved,
AUDITOR gains nothing and 18 keys stay unassigned. Role assignments store role
keys, not permissions or a catalog version, so no migration is needed and a
current assignment gains the grants at its next evaluation. A grant is not a
route: each key stays `NOT_YET_ROUTED` until its owning task routes it, and
not to be confused with the record owner's review gate, which remains that task's.

F5 Live Navigation and Operations amendment (`org-permissions-v6`, EDR-370,
B-BR-EMP-564): `org-permissions-v6` activates three tracking/routing keys
across the four operational management roles (`OWNER`, `ADMIN`, `FLEET_MANAGER`,
`SUPERVISOR`, `O` coverage) plus driver self-access where documented:
`gps.geofence.manage` (`OWNER`, `ADMIN`, `FLEET_MANAGER`, `SUPERVISOR` = `O`),
`route.plan.manage` (`OWNER`, `ADMIN`, `FLEET_MANAGER`, `SUPERVISOR` = `O`), and
`gps.location.read_live` (`OWNER`, `ADMIN`, `FLEET_MANAGER`, `SUPERVISOR` = `O`,
`DRIVER` = `S` on own trips, `AUDITOR` = denied). Every existing v5 cell stays
unchanged and `AUDITOR` remains limited to recorded tracks (`gps.track.read`),
never live positions (VAL-16, VAL-21).

F6 Management and Intelligence amendment (`org-permissions-v7`, EDR-375,
B-BR-EMP-571): `org-permissions-v7` preserves every `v6` cell and all 13 fixed
The F7 fleet-side amendment (B-BR-EMP-597, EDR-389) routes `agree.agreement.manage`
(six endpoints: proposal, read, list, suspend, end and the redemption settlement list) and
`agree.authorization.issue` (four endpoints: issue, read, list, cancel) on the same catalog,
yielding `46` routed permissions (`460` matrix cells: `182` allowed, `278` denied) and `205`
routed endpoints. Station-scope keys (`agree.redemption.confirm`, `stn.*`) stay unrouted on the
organization matrix with the recorded station-scope reason: the station party acts through its
live station grant surface, never an organization session.
roles (with `DATA_MANAGER`, `STATION_*` denied on ordinary company routes) and
activates the 11 F6 routed permission keys: `stock.tank.manage` (`OWNER`,
`ADMIN`, `FLEET_MANAGER` = `O`), `stock.movement.record` (`OWNER`, `ADMIN`,
`FLEET_MANAGER`, `SUPERVISOR`, `OPERATIONS_STAFF` = `O`), `maint.plan.manage`
(`OWNER`, `ADMIN`, `FLEET_MANAGER`, `SUPERVISOR` = `O`),
`maint.workorder.manage` (`OWNER`, `ADMIN`, `FLEET_MANAGER`, `SUPERVISOR` = `O`),
`maint.workorder.review` (`OWNER`, `ADMIN`, `FINANCE`, `APPROVER` = `O`),
`maint.request.create` (`OWNER`, `ADMIN`, `FLEET_MANAGER`, `SUPERVISOR` = `O`;
`DRIVER`, `OPERATIONS_STAFF` = `S` on own requests), `kpi.dashboard.read`
(`OWNER`, `ADMIN`, `FLEET_MANAGER`, `SUPERVISOR`, `FINANCE`, `APPROVER`,
`AUDITOR` = `O`), `find.finding.read` (`OWNER`, `ADMIN`, `FLEET_MANAGER`,
`SUPERVISOR`, `FINANCE`, `APPROVER`, `AUDITOR` = `O`), `find.finding.resolve`
(`OWNER`, `ADMIN`, `FLEET_MANAGER`, `SUPERVISOR`, `FINANCE`, `APPROVER` = `O`;
`AUDITOR` = denied), `audit.event.read` (`OWNER`, `ADMIN`, `AUDITOR` = `O`), and
`org.group.manage` (`OWNER` = `O` under fresh auth). Total catalog
coverage yields `44` routed permissions (`440` role cells: `174` allowed, `266`
denied) across `195` routed endpoints (`37` `AUDITOR` positive, `158` denied
`FORBIDDEN`).
Evidence

The F8 lifecycle amendment (`org-permissions-v8`) adds organization-wide
`org.lifecycle.manage` for `OWNER` with fresh company authentication. The
other permissions and the 13 fixed roles retain the v7 definitions.

The supplier amendment (`org-permissions-v9`, EDR-413) grants
`fleet.supplier.manage` to `OWNER`, `ADMIN`, `FLEET_MANAGER` and `FINANCE` as
`O` over the whole organization. Every other v8 cell is preserved.

The auditor amendment (`org-permissions-v10`, EDR-455, B-BR-EMP-865) leaves
`AUDITOR` with `audit.event.read` and closes the eleven other reads of the
company it had: `idn.employee.read`, `org.settings.read`, `fleet.asset.read`,
`trip.trip.read`, `gps.track.read`, `fuel.fueling.read`,
`doc.document.view_content`, `exp.expense.read`, `kpi.dashboard.read`,
`find.finding.read` and `rpt.export.run`. Export is closed because no format
holds the trail alone and the schedules name other people of the company. Every
other v9 cell is preserved. A person with a second role keeps all of its
effect. Role assignments store role keys, so no migration is needed and a
current auditor is reduced at the next evaluation.

`audit.event.read` includes the name of who did each action (EDR-456,
B-BR-EMP-869), equal for the three roles that hold it. It is the only employee
data the key opens: the register and its search need `idn.employee.read`, and
any other name needs the permission of the screen that shows it.

The [Fiscal beta](fiscal/workspace.md) amendment (`org-permissions-v11`,
EDR-457) preserves every v10 cell and appends `fiscal.ledger.manage` for
OWNER, ADMIN and FINANCE. [B-BR-FIS-207](fiscal/establishments.md) limits a
direct unit role to its active establishment. A draft requires both ledger
and preparation rights there. The archive and the accountant reports and
files require company-wide rights. [Fiscal cash](fiscal/cash.md) and
[payment schedules](fiscal/schedules.md) require both direct ledger and
`fin.payment.record` permissions over the same scope, including reads.
This admits OWNER and FINANCE. An ADMIN with
delegated FINANCE has no cash access. Only the owner may start a
sandbox checkout under the existing `subs.plan.manage` permission. Neither
permission enables fiscal transmission.

The Fiscal document amendment (`org-permissions-v12`,
[B-BR-FIS-250](fiscal/archive.md#rules)) preserves every v11 cell and appends
seven keys. Reading the ledger, reading documents and preparing them belong to
OWNER, ADMIN and FINANCE. Approving and exporting belong to OWNER and ADMIN.
Issuing and cancelling belong to nobody. None is delegable. `AUDITOR` gains
nothing, and the complete company export keeps its own pair of permissions. The
company context omits every `fiscal.*` key while Fiscal is closed.

The [merchandise profile](fiscal/products.md) uses the existing
organization-wide `fiscal.ledger.manage` permission. A company session
may read the current declaration by stock SKU or open 55/65 draft.
Saving requires fresh authentication and write entitlement. These
two operations grant no integration client access or issuance rights.
The [code search](fiscal/code-tables.md) needs the same permission to read a
public table and stores nothing.

The registry of [customers and suppliers](fiscal/parties.md) uses the same
permission in its six operations. Saving, choosing and erasing require fresh
authentication; saving and choosing also need write entitlement. No
integration client reaches it.

The [DPS preview](fiscal/nfse-preview.md) and the [NF-e and NFC-e
preview](fiscal/goods-preview.md) are private company reads for synthetic
data. Each checks both `fiscal.ledger.manage` and
`org.legal_entity.manage` at organization scope in the same transaction.
OWNER and ADMIN hold both. FINANCE alone cannot preview an establishment.
Missing authority or pilot access returns 403. Neither preview has a
machine grant, signature, number reservation or transmission.

[Integration clients](fiscal/clients.md) require three additional fresh
owner operations using the existing `subs.plan.manage` permission. Listing
uses Read, a grant uses ConfigurationWrite and revocation uses ReduceAccess.
The grant belongs to one direct OWNER assignment. A replacement OWNER
can revoke it but cannot renew it or inherit the signing identity. The
external API enforces the original direct mandate, current operating
permissions, exact per-client scope, active organization and paid test
term per call. This does not add a permission to the organization matrix
or expose organization session routes to integration clients.
