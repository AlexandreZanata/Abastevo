# Enterprise web experience

## 1. Purpose

Managers need to review field records, manage scoped resources and understand
what the server accepted. Platform reviewers need a separate privileged
surface. Each screen shows its active organization or station and the
current authority for each action.

## 2. Surfaces and information architecture

The panel uses the frame of the [portal design system](../product/portal-design-system.md).
The menu groups the sections by task (operation, people and fleet, management
and finance, company) and shows one section at a time. The address keeps the open
section after `#`. A section the membership may not open is not in the menu and
not in the search.

The company panel lives at `/empresas/` on the configured API origin.
It uses a separate static TypeScript build, cookie session and middleware
from `admin-web/`. Authentication, exact-origin and CSRF checks precede
mutations. Private responses are `no-store`.

- Company setup leads to organizations, units, employees, invitations,
  assets and role scopes. Context switching is explicit.
- Operations include trips, fuelings, documents, expenses and review queues.
  Finance, budgets, maintenance, internal stock, indicators and exports
  appear only when their capability and permission permit them.
- A future station portal has its own station-scoped navigation under an
  admitted business surface. Company-panel approval grants no Stage D
  override.
- Internal staff continue to use the separate admin suite and its network,
  session and staff-role controls. Support content needs an organization-
  approved support session with the exact scope and validity.

### Planning the first mission

Keep the selected company visible when scrolling: it is in the black strip. The overview reads only
permitted pages of invitations, assets and missions on request. A partial
page is labelled as such. A failed request or unavailable count is never
reported as zero. Start from the applicable next step, then check the
vehicle, its meter and its driver before planning. The board refreshes its
authorized choices before selecting a vehicle. The server rechecks the
assignment and reservation on write.

A missing permission omits its summary counts. Supervisors can consult
their authorized fleet and mission pages without access to invitations.
Only complete, organization-wide pages support first-mission advice.
The agenda names a vehicle only when it matches the authorized fleet page.

### Dispatch and review

Fleet search applies text, asset kind and lifecycle on the server, before
pagination. The continuation uses the same criteria. Opening a row keeps
its position. The schedule shortcut reads the same asset and its reservations
and blocks again under the current context. It cannot interrupt a pending
operation or grant permission to reserve, transfer or change the asset.

Mission search covers the loaded pages only. Words match the title and the
available vehicle label without regard to accents or case. A day includes
any planned interval overlapping that day in the displayed browser time zone.
An interval ending at midnight does not occupy the next day. Start order
uses the instant, then the mission ID. Loading more reapplies all filters.
If the active vehicle picker reaches its ten-page bound, a vehicle chosen
in the fleet can still be selected after an individual server read verifies
the ID, active state, kind and unit. It must never silently select a substitute.

Before assigning a mission a dispatcher can select up to ten active assets
from that picker. An explicit comparison reads current availability,
reservations and blocks for each selection in sequence. The requested
interval is half-open. A removal ends a block at the earlier of its removal
and expiry. Pending requests, confirmed reservations and blocks are separate.
A vehicle in the workshop is in conflict with every interval until its return.
Current availability carries its own evaluation time. A missing source,
an unknown reservation state or another page makes the result partial.
An unavailable read leaves the asset unconfirmed. Denial clears the set.
A result applies only to its exact interval and set of vehicles. Editing
either hides the old result, including when the next request is invalid.
Opening a row exposes its schedule without copying free text or changing
the selected mission. Only the server can grant a reservation.

Preventive maintenance groups open occurrences on active plans by company
calendar day. A meter estimate is distinct from a due date even when they
fall on the same day. The month and priority filters count distinct plans.
Plans with no date keep their own filter. Opening an entry retains the
existing reading, recompute and completion checks. A vehicle shortcut keeps
the schedule scoped to that vehicle. The browser never advances a due state.

Operators can hide confirmed empty approval queues. A failed or partial
queue stays visible even if no actionable count could be read.

A manager can consult an individual trip or fueling, read its history and
choose a decision. A return or rejection needs a reason. Reload after a
revision conflict. On an ambiguous transport failure retry the original
command with its original operation ID. Discard private drafts and ignore
late replies on membership or company changes.

## 3. Shared screen states and accessibility

Loading preserves the named context and gives a bounded progress indication.
Empty state explains the permitted next action without fabricating data.
Error state preserves entered data and names a safe retry or correction.
Unavailable state states the disabled capability or offline requirement.
Forbidden state reveals no foreign content or existence hint.

Use semantic labels, keyboard navigation, visible focus, associated field
errors and adequate contrast. State is text as well as color. Large text
must retain primary actions. Confirmation controls state the target,
scope and consequence. A pending request cannot appear successful before
the server acknowledges it.

## 4. Main flows

Company onboarding signs in through the approved session, creates one
organization and first unit, then shows server-confirmed setup state.
Invitations are issued under fresh current authority and their secret
appears once. Managed activation remains outside C1.

Fueling review opens the scoped record and warnings. Document content
requires its independent permission and audited capability. The decision
names the current revision. Returned work includes a reason and the author
sees it at the next sync.

Sync review separates held facts from ordinary approved records. A reviewer
can resolve only the owning record types and cannot approve their own
benefiting record. A competing decision produces a visible conflict.

Export begins with current scope and filters. The job state is visible.
Downloads recheck authority and use an expiring private capability. Full
organization export requires its stronger permissions and fresh proof.

Support approval shows staff actor, exact categories and time. The
organization approves explicitly. Access outside the session remains
closed and the resulting audit is visible to the organization.

## 5. Data and freshness

Lists and details use server pagination and revision. Changing organization
clears prior private results and cancels incompatible pending view work.
A late response must not render into a new context. Filters show time zone,
period and source. Indicator values include their method and basis.
Missing data remains insufficient, never a default zero.

Live operations show collection time, receipt age and quality. Polling
follows [architecture](architecture.md) and a stale location is visibly
stale. Navigation visibility never substitutes for API permission.

With live access the panel refreshes immediately on opening or returning
to the visible map. It reconciles the requested roster every 15 seconds.
In between, the visible map checks the individual revisions of all loaded
trips in groups of 100 every three seconds, even while further pages remain.
The list view keeps the full reconciliation cadence. Hidden tabs and hidden
sections do not poll. A denial suspends automatic reads until explicit retry
or a new context. Network recovery adds randomized backoff and respects the
server delay. A stored change ends the backoff of a lost answer, never the
server delay: the panel then says that it was saved and the list waits.
The roster covers the requested pages of up to 100 trips each plus
a selected trip that has just moved beyond them. Keeping that trip
requires a successful individual live read. Counts
describe those pages before filtering by vehicle, driver, unit or signal.
Between reconciliations, a changed position revision retrieves new points
and corrected metadata for the selected track only with track permission.
Every full reconciliation and manual refresh rechecks that track separately.
Its permissions, retention, gaps and logbook can change even when the
position is unchanged or the historical trip is outside the live roster.
A reader with only track access rechecks the open track every 15 seconds
while visible without requesting live positions. Missing continuity requires
a fresh track. Changing company or profile cancels pending track reads and
prevents a late response from starting a repair read in the new context.
A separate alert revision avoids repeating unchanged facts.
With `gps.geofence.manage`, operators can claim an alert with a future
deadline, revise the deadline, escalate it, or record a solution. The
queue keeps open and resolved cases available after their alert leaves
the live list. Reopening preserves the previous decisions.
Collection and upload delays remain visible. Expired positions disappear
on the next successful read. A failed read clears private results.

Operators can pan, zoom, frame a trip or return to the fleet. The list is
usable without canvas. Gaps split the track. Dashed lines indicate reduced
precision. A manager can pick a circle center and preview its radius, or edit a
simple polygon of 3 to 100 ordered vertices. Map taps and numeric fields
edit the same coordinates. Both shapes let a manager choose
entry, exit and dwell events, and pause or resume a saved fence at its
current revision. Editing either shape retains its recipients, activation
state and unit. Alerts and crossings link only to trips already authorized
in the roster. An older observation cannot reverse a newer fence state.
Keyboard users can enter coordinates directly. Selecting a fence on
the map shows its rules and offers a closer view. The
optional GeoJSON reference overlay accepts WGS84 lines and polygons,
including multipart features, up to 2 MiB, 1,000 shapes and 25,000 points.
No tile or geocoding service receives positions. Reference data stays in
memory and clears on failure, sign-out or a company change.

The street layer automatically requests the [national archive](../../business-web/README.md#street-maps-for-company-operations)
from the project origin. The street view shows named roads. Wider areas
use three scales of major highways. Operators can load a regional file
with buildings, parks and water, then switch back to the automatic map.
A public coverage centre lets the manager place a first yard with no
vehicle present. At most 16 cells are read per view, with eight cached
in memory. Beyond coverage the map asks for a closer view. The operator
can toggle the background, track and fences independently, expand the
map and follow the selected vehicle without losing nearby vehicles.
At national scale the renderer moves captions around visible vehicle
markers and controls. If there is no room it leaves the name in the
roster. A selected vehicle draws last at a shared stop. Labels never
change the coordinates or the hit target.
A location observation never becomes a street match or a predicted fix.

The live icon moves on a new collection. Direction and speed come from
a current, precise observation while the trip and recording are active.
A replay hides live pins, highlights the recorded portion and advances
one actual sample per step. Playback speed is independent of driving
time. A slider selects an instant and the live control returns to the
latest fix. Pauses, changes of precision, explicit gaps and intervals
over 180 seconds split the line even before a summary is ready.
A successful live list, fence list and replay are respectively bounded
to 512 KiB, 2 MiB and 4 MiB. Error responses keep the 64 KiB ceiling.

### Dispatch evidence

The analysis desk uses the loaded pages and the selected authorized trip.
A precise live observation requires current, non-coarse recording during
a trip in progress, with valid coordinates, collection time and reported
accuracy of at most 50 m. The nearest-vehicle list uses straight-line
distance from a pin or typed point. A yard count respects the fence unit.
A missing or uncertain observation, including an accuracy radius touching
the boundary, cannot establish whether the vehicle is inside.

Speed review uses a reference entered for that consultation. It makes no
legal classification. Stationary periods require successive zero-speed
measurements within 50 m of the first point for the requested duration.
Missing speed, unreliable measurements, pauses, gaps, reversed timestamps
and intervals over 180 seconds split observations. A review link moves to
an actual sample. These readings cannot establish engine or working hours.

The route editor reads and saves the current mission or trip revision.
A planner can mark and frame stops on the map without live location access.
Switching to another trip clears the old revision even if the new read fails.
Removing an app-calculated distance requires confirmation against the
loaded plan, independently of the route consulted for visit analysis.
It accepts endpoints and up to 100 intermediate stops, with ordered pins,
direction preferences and the heavy-vehicle notice. The app calculates the
road route. With plan and track access, a dispatcher can compare the trip
plan with its raw replay. A match needs a separate precise observation
inside the search radius including its uncertainty. An earlier visit,
ambiguous overlap or absent evidence stays distinct. This action creates
no delivery, arrival or driver declaration.

### Vehicle equipment

The [tracker registry](modules/imports-notifications-integrations.md)
requires both company-wide integration management and fleet read access.
Pilot workspaces cannot register devices or inspect reception. An unlisted tracker remains unknown until the registry
pages are complete. The device diagnostic uses its own last accepted batch
and the configured reporting interval. It never reads driver coordinates.
Operators can compare accepted signals for up to ten vehicles over a
common one-hour, eight-hour, day or week window ending at a chosen local
time. Results distinguish missing intervals from insufficient samples.
Changing the period, end time or vehicle selection cancels a pending
comparison and discards its results. A cleared selection stays empty
when a receipt or another registry page arrives. Refreshing equipment or
connections invalidates the previous comparison.
The provider queue prioritizes expired approvals and degraded connections.
A replacement rechecks both revisions while disabled, preserves the previous
device history and requires explicit activation. Provisioning, provider
approval and device firmware remain outside the company panel.

### Reviewing the next shift

Operational comparisons use the signed-in company's authorized pages. Changing
company or scope clears the records, selections and drafts. The views have no
export, persistent cache, background polling or authority to approve work.
Opening a record still uses the owning panel's server read.

* **Employee register.** Active company members with organization-wide
  `idn.employee.read` outside the pilot may explicitly select up to ten active,
  unmerged employees. The browser reads their driver profiles sequentially
  only on request. The renewal list keeps the expiry, eligibility and the
  server's evaluation day for each employee. It orders expired, due and
  incomplete records for a 7, 30, 60 or 90 day horizon. A refusal or disabled
  control clears all results. The comparison never blocks a trip.
* **Roles.** With `auth.role.assign`, review grants in force that end within
  7, 30 or 90 days. Opening a membership and choosing to end or replace a role
  previews the activities with no other loaded grant for the same membership,
  scope type, target and channel (assigned or own). This requires the server's
  activity guide. The preview does not infer effective access, broader grants,
  delegation or the proposed replacement. The full membership identifier is
  available on demand.
* **Vehicles and drivers.** With `fleet.asset.read`, compare nominal capacity
  for active vehicles and machines on the loaded pages by compatible product.
  Each tank contributes once per comparison. Totals keep units separate and
  say nothing about current levels. A second, explicit read checks up to ten
  selected assets together in one request. For the next 8, 12, 24 or 168
  hours it merges active and scheduled half-open periods and shows gaps
  in the recorded assignments. An asset that can no longer be read has
  unconfirmed coverage. Both cases mark the comparison as partial.
  A link does not confirm availability or permission to drive.
* **Missions.** With `trip.mission.manage`, compare all loaded open missions
  before local filters. Each new departure shows one overlapping example per
  resource (vehicle or assignee). Declined assignments no longer count for the
  person. A separate view groups future departures by origin unit, destination
  unit or normalized text, and load kind within 15, 30, 60 or 120 minutes of
  each group's first departure. Confirm destination, seats and route before
  combining trips. Organization-wide planners can prefill the existing new
  mission form for another date. Only the title, duration and a still-listed
  active vehicle carry over. An unsupported end time requires manual entry.
  Planning, assignment, acceptance and reservation are separate server actions.
* **Checklists and incidents.** Under `check.incident.manage`, compare the same
  item of the same template version for the same vehicle across distinct runs.
  Inspect the first and latest occurrence, including previously released runs.
  For incidents, filter open reports by hours since the last update and the
  reporter's restriction flag. Confirm availability separately on the server.
* **Trip list.** Within the last authorized `trip.trip.read` query, compare
  each departure with the latest recorded end for the same asset ID. Ignore
  cancellations. Flag overlapping records or gaps shorter than 15, 30 or 60
  minutes. For completed trips with a complete timeline and no held records,
  pair explicit pauses and resumptions. Missing or inconsistent events prevent
  the calculation. Time outside recorded pauses includes stops and other work
  and must never be presented as driving time.

### Finance and consumption reviews

Use the authorized query in the current company. Each review names its
population, warns when another page exists and clears on a new result,
loss of authority or company change. A shortcut opens the existing record
with its normal server checks. No review posts a payment or decides a claim.

* Group outstanding payable balances by the company's local day and an
  inclusive planning date. Separate overdue, due today, future, later and
  undated bills. Keep undated bills out of the dated cash requirement.
  Compare non-cancelled documents by supplier identity and document number.
  A match is an invitation to inspect both records.
* Group outstanding reimbursements by employee ID, even for identical
  display names. Sort unclosed advances by elapsed calendar days and show
  the outstanding total at the selected threshold. Neither team review is
  available from the personal query.
* Separate already exceeded limits from those that would be exceeded by
  approving pending charges. The expense simulator applies the full amount
  separately to each selected limit, with and without pending charges.
  Use integer cents throughout. It confers no authorization or reservation.
* Compare only valid intervals for the same product, measurement basis and
  source. Use the ratio of totals for the fleet and keep hours and distance
  separate. Missing readings open the affected vehicle's intervals.

### Issuing and checking reports

Show only the permitted models in the export section. Each PDF uses the
same authenticated job, recent-login download and audit flow as other
exports. Show the serial for a published issuance, including one whose
private file has expired. Never synthesize a serial for a historical export.
The report action opens the public verifier without an opener. A recipient
can read the QR or enter the serial. Without a file the result confirms only
registration. A whole-file mismatch is conclusive even if the selected page
matches. Bound the page decompression, display only verified reference pixels
and clear old results when the reference, page or file changes. The
[report contract](modules/intelligence.md#pdf-issuance-and-verification)
defines the byte and page comparisons.

### Help without a session

Every section in the company navigation has a corresponding web lesson.
Guides also cover account selection, setup, tracking equipment, routes,
external verification and the Android company workflows. Keep screenshots
in step with the controls and mark the relevant action in red. Instructions
must still work without color or images. Search, navigation and zoom need
to work on a keyboard and at 320 CSS pixels. Do not display protected
Android screens. Use the existing public profile entry and written steps
for the private flow. See the [capture procedure](../../business-web/README.md#company-guides-and-public-pdf-verification).

## 6. Action and failure boundaries

Server-dependent decisions, role changes, budget holds and voucher redemption
are online-only. Forms retain safe input across a retry. An identical
operation retries with its original identity and a correction follows
the owning revision contract. Conflicts present the current result and
preserve the user's proposal where allowed.

Receipt images, location, credentials and tokens stay out of client logs,
URLs, analytics and generic error text. A token intended for a fragment
never enters server request logs. A private capability is neither a
permanent URL nor authority to another document.

## 7. Screen indexes

The indexes below are generated from the canonical module screen rows.

### Company panel

<!-- SCREEN-INDEX:PANEL:BEGIN -->
| Screen | Objective | Specified in |
|---|---|---|
| SCR-AGREE-01 | Review own contract side | [modules/station-commerce.md](modules/station-commerce.md) |
| SCR-APPR-01 | Review the current submission | [modules/expenses-finance.md](modules/expenses-finance.md) |
| SCR-AUTH-01 | See who has which access | [07-permissions.md](permissions.md) |
| SCR-AUTH-02 | Give, change or end a role | [07-permissions.md](permissions.md) |
| SCR-AUTH-03 | Delegate to a substitute | [07-permissions.md](permissions.md) |
| SCR-AUTH-05 | Understand own access | [07-permissions.md](permissions.md) |
| SCR-AUTH-06 | Explain a denial | [07-permissions.md](permissions.md) |
| SCR-BACK-02 | Approve a support request | [modules/back-office.md](modules/back-office.md) |
| SCR-BUDG-01 | Manage budget basis | [modules/expenses-finance.md](modules/expenses-finance.md) |
| SCR-CHECK-04 | See checklist runs and their issues | [modules/maintenance.md](modules/maintenance.md) |
| SCR-CHECK-05 | Handle reports and release blocked assets | [modules/maintenance.md](modules/maintenance.md) |
| SCR-CHECK-06 | Maintain templates and the critical-item policy | [modules/maintenance.md](modules/maintenance.md) |
| SCR-DATA-01 | Manage authorized keys | [modules/data.md](modules/data.md) |
| SCR-DATA-02 | Inspect usage and methodology | [modules/data.md](modules/data.md) |
| SCR-DOC-02 | Inspect linked receipt | [modules/documents.md](modules/documents.md) |
| SCR-DOC-03 | Confer and allocate | [modules/documents.md](modules/documents.md) |
| SCR-FIN-01 | Distinguish cost and settlement | [modules/expenses-finance.md](modules/expenses-finance.md) |
| SCR-FIND-01 | Work the queue of findings | [modules/intelligence.md](modules/intelligence.md) |
| SCR-FIND-02 | Review one finding and decide | [modules/intelligence.md](modules/intelligence.md) |
| SCR-FIND-03 | Configure detection and reprocess | [modules/intelligence.md](modules/intelligence.md) |
| SCR-FLEET-01 | Find an asset and see the fleet at a glance | [modules/fleet.md](modules/fleet.md) |
| SCR-FLEET-02 | Understand one asset and its history | [modules/fleet.md](modules/fleet.md) |
| SCR-FLEET-03 | Register or edit an asset | [modules/fleet.md](modules/fleet.md) |
| SCR-FLEET-04 | Say who is responsible for and who may use an asset | [modules/fleet.md](modules/fleet.md) |
| SCR-FLEET-05 | Change lifecycle, tenure, unit or cost centre | [modules/fleet.md](modules/fleet.md) |
| SCR-FLEET-06 | Reserve and block assets | [modules/fleet.md](modules/fleet.md) |
| SCR-FLEET-07 | Maintain suppliers | [modules/fleet.md](modules/fleet.md) |
| SCR-FUEL-04 | Find fuelings | [modules/fuelings.md](modules/fuelings.md) |
| SCR-FUEL-05 | Review one fueling | [modules/fuelings.md](modules/fuelings.md) |
| SCR-FUEL-06 | Decide a suspected duplicate | [modules/fuelings.md](modules/fuelings.md) |
| SCR-FUEL-07 | Amend or void an approved fueling | [modules/fuelings.md](modules/fuelings.md) |
| SCR-FUEL-08 | Read the consumption of an asset | [modules/fuelings.md](modules/fuelings.md) |
| SCR-GPS-05 | Follow operations in progress | [modules/gps-navigation.md](modules/gps-navigation.md) |
| SCR-GPS-06 | Replay a trip with its logbook | [modules/gps-navigation.md](modules/gps-navigation.md) |
| SCR-GPS-07 | Compare the four distances of a trip | [modules/gps-navigation.md](modules/gps-navigation.md) |
| SCR-GPS-08 | Maintain geofences | [modules/gps-navigation.md](modules/gps-navigation.md) |
| SCR-GPS-09 | Set tracking policy and alert rules | [modules/gps-navigation.md](modules/gps-navigation.md) |
| SCR-IDN-01 | Find employees and see who has access | [modules/identity.md](modules/identity.md) |
| SCR-IDN-02 | Create or edit an employee record | [modules/identity.md](modules/identity.md) |
| SCR-IDN-03 | Give access by invitation | [modules/identity.md](modules/identity.md) |
| SCR-IDN-04 | Follow invitations and codes | [modules/identity.md](modules/identity.md) |
| SCR-IDN-05 | Give or recover corporate access | [modules/identity.md](modules/identity.md) |
| SCR-IDN-06 | Manage one member's access | [modules/identity.md](modules/identity.md) |
| SCR-IDN-07 | Offboard with handover | [modules/identity.md](modules/identity.md) |
| SCR-IDN-08 | Resolve duplicates | [modules/identity.md](modules/identity.md) |
| SCR-IDN-09 | Enter a company with a code | [modules/identity.md](modules/identity.md) |
| SCR-IDN-10 | Decide on an invitation | [modules/identity.md](modules/identity.md) |
| SCR-IDN-13 | See my access, devices and data in this company | [modules/identity.md](modules/identity.md) |
| SCR-IMPORT-01 | Preview and confirm mapped rows | [modules/imports-notifications-integrations.md](modules/imports-notifications-integrations.md) |
| SCR-INTEG-01 | Manage an admitted connection | [modules/imports-notifications-integrations.md](modules/imports-notifications-integrations.md) |
| SCR-INTEG-02 | Register, link, inspect and replace vehicle trackers | [modules/imports-notifications-integrations.md](modules/imports-notifications-integrations.md#company-tracker-registry) |
| SCR-KPI-01 | See the state of the fleet for a period | [modules/intelligence.md](modules/intelligence.md) |
| SCR-KPI-02 | Break a figure down by a dimension | [modules/intelligence.md](modules/intelligence.md) |
| SCR-KPI-03 | Understand how a figure was computed | [modules/intelligence.md](modules/intelligence.md) |
| SCR-KPI-04 | See a price comparison and its reference | [modules/intelligence.md](modules/intelligence.md) |
| SCR-MAINT-01 | See what is due, overdue and scheduled | [modules/maintenance.md](modules/maintenance.md) |
| SCR-MAINT-02 | Create and edit a preventive plan | [modules/maintenance.md](modules/maintenance.md) |
| SCR-MAINT-03 | Follow work orders by state | [modules/maintenance.md](modules/maintenance.md) |
| SCR-MAINT-04 | Run one work order from request to closing | [modules/maintenance.md](modules/maintenance.md) |
| SCR-MAINT-05 | Track expiries of asset documents and, when enabled, licences | [modules/maintenance.md](modules/maintenance.md) |
| SCR-MAINT-08 | Insurance policies and claim records (evolution) | [modules/maintenance.md](modules/maintenance.md) |
| SCR-MAINT-09 | Tyres, components and parts stock (evolution) | [modules/maintenance.md](modules/maintenance.md) |
| SCR-METER-02 | See what a meter said over time | [modules/fleet.md](modules/fleet.md) |
| SCR-METER-03 | Correct or void one reading | [modules/fleet.md](modules/fleet.md) |
| SCR-METER-04 | Replace or reset a meter, confirm a rollover | [modules/fleet.md](modules/fleet.md) |
| SCR-METER-05 | Decide every suspect reading | [modules/fleet.md](modules/fleet.md) |
| SCR-NOTIF-01 | Read own notices | [modules/imports-notifications-integrations.md](modules/imports-notifications-integrations.md) |
| SCR-OFFL-03 | Resolve what the server kept for review | [10-offline-sync.md](offline-sync.md) |
| SCR-ORG-01 | Create the organization and finish setup | [modules/organizations.md](modules/organizations.md) |
| SCR-ORG-02 | See and change organization settings | [modules/organizations.md](modules/organizations.md) |
| SCR-ORG-03 | Maintain units | [modules/organizations.md](modules/organizations.md) |
| SCR-ORG-04 | Maintain cost centres | [modules/organizations.md](modules/organizations.md) |
| SCR-ORG-05 | Maintain teams and their members | [modules/organizations.md](modules/organizations.md) |
| SCR-ORG-06 | Declare legal entities and establishments and see their status | [modules/organizations.md](modules/organizations.md) |
| SCR-ORG-07 | Request verification of a legal entity | [modules/organizations.md](modules/organizations.md) |
| SCR-ORG-09 | Transfer ownership | [modules/organizations.md](modules/organizations.md) |
| SCR-ORG-10 | Manage consolidation grants | [modules/organizations.md](modules/organizations.md) |
| SCR-ORG-11 | Archive, restore or close the organization | [modules/organizations.md](modules/organizations.md) |
| SCR-ORG-12 | Tell members the organization is suspended, archived or closing | [modules/organizations.md](modules/organizations.md) |
| SCR-PRIV-02 | Set retention inside limits and see the schedule | [11-privacy-security.md](privacy-security.md) |
| SCR-PRIV-03 | Handle a person's data request | [11-privacy-security.md](privacy-security.md) |
| SCR-PRIV-04 | Manage legal holds | [11-privacy-security.md](privacy-security.md) |
| SCR-PRIV-06 | See who opened sensitive items | [11-privacy-security.md](privacy-security.md) |
| SCR-ROUTE-01 | Plan the route of a mission or trip | [modules/gps-navigation.md](modules/gps-navigation.md) |
| SCR-ROUTE-05 | Choose where to fuel on the route | [modules/gps-navigation.md](modules/gps-navigation.md) |
| SCR-RPT-01 | Export the current list or table | [modules/intelligence.md](modules/intelligence.md) |
| SCR-RPT-02 | Follow own exports | [modules/intelligence.md](modules/intelligence.md) |
| SCR-RPT-03 | Generate and schedule reports | [modules/intelligence.md](modules/intelligence.md) |
| SCR-RPT-04 | Export all organization data | [modules/intelligence.md](modules/intelligence.md) |
| SCR-RPT-05 | Consult the audit trail | [modules/intelligence.md](modules/intelligence.md) |
| SCR-STOCK-01 | Inspect tank movements | [modules/fuel-stock.md](modules/fuel-stock.md) |
| SCR-SUBS-01 | Inspect own organization plan | [modules/subscriptions.md](modules/subscriptions.md) |
| SCR-SUBS-02 | Resolve authorized overage | [modules/subscriptions.md](modules/subscriptions.md) |
| SCR-TRIP-02 | Inspect and review | [modules/trips.md](modules/trips.md) |
| SCR-TRIP-03 | Plan and hand over work | [modules/trips.md](modules/trips.md) |
<!-- SCREEN-INDEX:PANEL:END -->

### Station portal

<!-- SCREEN-INDEX:PORTAL:BEGIN -->
| Screen | Objective | Specified in |
|---|---|---|
| SCR-AGREE-01 | Review own contract side | [modules/station-commerce.md](modules/station-commerce.md) |
| SCR-AGREE-02 | Redeem an eligible voucher | [modules/station-commerce.md](modules/station-commerce.md) |
| SCR-CLAIM-01 | Find the station in the catalog and start a claim | [modules/station-claims.md](modules/station-claims.md) |
| SCR-CLAIM-02 | Declare the relation and submit the evidence | [modules/station-claims.md](modules/station-claims.md) |
| SCR-CLAIM-03 | Follow a claim and answer an information request | [modules/station-claims.md](modules/station-claims.md) |
| SCR-CLAIM-04 | See every station of the organization and its representation state | [modules/station-claims.md](modules/station-claims.md) |
| SCR-CLAIM-05 | Manage the station team | [modules/station-claims.md](modules/station-claims.md) |
| SCR-CLAIM-06 | Contest a decision or report impersonation | [modules/station-claims.md](modules/station-claims.md) |
| SCR-STN-01 | Manage authorized station commerce | [modules/station-commerce.md](modules/station-commerce.md) |
<!-- SCREEN-INDEX:PORTAL:END -->

### Internal administration

<!-- SCREEN-INDEX:ADMIN:BEGIN -->
| Screen | Objective | Specified in |
|---|---|---|
| SCR-BACK-01 | Review a permitted case | [modules/back-office.md](modules/back-office.md) |
| SCR-BACK-03 | Act inside a support session | [modules/back-office.md](modules/back-office.md) |
| SCR-CLAIM-07 | Work the review queue | [modules/station-claims.md](modules/station-claims.md) |
| SCR-CLAIM-08 | Decide a claim or a concurrent set | [modules/station-claims.md](modules/station-claims.md) |
| SCR-CLAIM-09 | Act on authorities and contest cases | [modules/station-claims.md](modules/station-claims.md) |
| SCR-ORG-08 | Decide a verification request | [modules/organizations.md](modules/organizations.md) |
<!-- SCREEN-INDEX:ADMIN:END -->

## 8. Acceptance and dependencies

Each owning backlog specifies V-WEB, V-AUTHZ and V-ISO evidence for its
screens. Exercise keyboard and large-text flows, loading, empty, error,
unavailable and forbidden states. Test session confusion, context switches
with a late response, revoked permission, stale revision and expired files.

Backend behavior and authority must be locally proved before dependent
screen acceptance. The F1 entry conditions remain M0
closure and protected integration of the current ADR-019 batch. Existing
real-data, station and release gates still govern activation.
