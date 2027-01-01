# Intelligence: indicators, findings, reports and exports

Module code(s) `KPI`, `FIND`, `RPT`. This file also owns the indicator definitions (`IND`) and the finding types (`FT`) named in [00-conventions](../conventions.md) §2.

Evidence. `IMPLEMENTED`: a pure consumption and cost engine in `backend/internal/modules/metrics/` (`consumption.go`: full-to-full `Interval.Compute`; `cost.go`: `FuelPurchasePerKm`, `MatchedWindowCost`, `SumIntervals`, calculation version 1), its Kotlin twin `domain/src/main/kotlin/com/anpfuel/domain/premium/PremiumConsumption.kt` and shared vectors in `contracts/testdata/premium/`; the engine is reached today only through an account-keyed reader (`backend/internal/modules/metrics/application/ports.go`). Public price read models exist for official ANP prices with revision, survey week, collection date and source checksum (`backend/internal/modules/official/application/queries.go`, `PriceReader`, fixed `STANDARD` condition) and for the community projection with query-time expiry (`backend/internal/modules/community/adapters/read/`). The Android app exports the personal monthly indicators as CSV with formula-injection-safe escaping (`application/src/main/kotlin/com/anpfuel/application/usecase/ledger/MonthlyIndicatorsUseCases.kt`, object `MonthlyIndicatorsCsv`), and the public data portal writes CSV with the same protection (`backend/internal/modules/enterpriseexport/portalgen/downloads.go`, `csvSafe`). The job queue has de-duplication keys, `not_before` and per-kind serial dispatchers (`backend/internal/platform/jobs/`, `backend/cmd/worker/dispatchers.go`). `PARTIAL`: audit exists only as module ledgers and `admin_audit_events`; there is no organization audit trail (01-diagnosis §3.7). `PROPOSED`: organization indicators, price comparisons, findings, export jobs, reports, the audit viewer and the module `backend/internal/modules/insight/` (proposed). `backend/go.mod` lists no PDF or spreadsheet-writing library.

### Local implementation evidence for reviewed costs and consumption

The company overview resolves `ORG`, `ASSET` and `UNIT` against the authorized organization. Asset and unit require a `dimension_id`. Costs use the allocation captured on each record. Both period parameters are inclusive reporting dates. Indicators without attribution in the selected scope return `INSUFFICIENT_DATA` and no display value. The scoped response excludes company-wide price comparisons.

- IND-001, IND-008 and IND-011 use the latest review of each expense origin. Corrected direct expenses use the resubmitted category and company share. An approved fueling contributes its projected expense exactly once. Pending counts and centavos stay separate. Only an explicit `include_pending` adds submitted and in-review amounts to the labeled dashboard totals.
- The competence CSV and period PDF use the same cost query at the export request cutoff. The CSV includes approved rows only. The PDF can show the pending amount on its own line. Cash settlement remains separate.
- IND-002 has one line in `products` for each fuel product and unit, the additive among them. Its own value is filled only while the scope has one fuel in litres, and is never a sum of two products. IND-003, IND-004 and IND-006 use complete spans between approved full fills on the same asset and odometer segment. The opening purchase is excluded. The closing reporting day selects the span. A partial purchase must also be approved and measured. A missing reading, other product, gap, incompatible tank or intervening purchase outside the unit cannot be skipped. These values are calculated at read time. Persisted interval revisions, trip allocations and multiple-tank anchors remain separate work.

`TestApprovedExpenseBasisInKPIAndExports` uses signed submissions, company HTTP, the runtime database role and the private export worker with disposable PostgreSQL/PostGIS and object storage. It checks an out-of-order approval, correction, cutoff, exact file contents, empty scopes and foreign organization refusals.

### Local implementation evidence for export access and the audit viewer

The session hints expose `rpt.export.run` only with current fresh proof and organization coverage. Trip and fueling read hints use the organization target. Export admission still rechecks the data permission for each format. `TestAccountContextsThroughActualCompanyHTTP` covers proof expiry.

For BR-RPT-013 the server applies category, actor, action, target type, target ID and an inclusive start and exclusive end in a single scoped query before limiting results. Each sensitive access has one audit row. Neither its access reference nor the capability is returned. The same query names who acted (B-BR-EMP-868, 869); `TestAuditTrailNamesWhoActedActualCompanyHTTP` proves it with the production grants, after a departure, a merge and an erasure. `TestAuditFilterThroughActualCompanyHTTP` covers unknown and foreign targets, timestamp boundaries and malformed filters. `TestManagementF6EndToEndFlow` checks one issuance and one delivery for each private download.

### Activation metrics in the company overview

For the onboarding journey the `kpi.dashboard.read` organization overview can include `activation` when no unit, asset or reporting date is selected. The server verifies the current organization-level grants of the membership inside the dashboard transaction. Unavailable sections are omitted. A visible zero means there were no such rows. The response contains totals and elapsed whole seconds only.

- Invitation counts require `idn.invitation.manage` and fresh company authentication. Each issued invitation counts once, including replacements. Accepted invitations are those in `ACCEPTED`.
- Mission counts require `trip.mission.manage`. A completion requires the recorded `COMPLETE` transition from a linked trip. Elapsed time starts at organization creation and ends at the earliest such server confirmation, including any delay before offline synchronization. Until completion, the elapsed value is omitted.
- Sync counts use each acknowledged operation once. They cover mission responses, trips, meter readings, purchases and direct expenses only when their management or review permission covers the organization. Device retries without a server receipt and GPS tracks are excluded. Accepted, rejected and sent-for-review totals reflect the original acknowledgement. The open review count requires an authorized trip or meter queue and excludes resolved items. These counts disclose no operation, person, device, location or document identifiers.

### Observed usage and hour-meter consumption

IND-017 and IND-018 use the current valid readings of the selected organization or asset. Each unit window uses the asset's effective unit assignment at the instant of each reading. Separate assignments to the same unit have separate windows. Readings without a known unit cannot be attributed to a unit. The reporting dates use the unit time zone, falling back to the organization zone. At least two distinct observed instants are needed per window. Usage follows the segment chain in [fleet §10.3](fleet.md#103-usage-formulas). A final reading missing from a replacement yields `METER_GAP` across that boundary. The overview sums eligible windows and counts exclusions. No window crosses another unit's assignment.

IND-005 and IND-007 use the same approved full-fill rules as IND-003, with seconds from a single hour-meter segment. The server sends litres per hour with two decimals and centavos per hour as an integer. A missing, pending or incompatible purchase invalidates the span. Distance and operating time never share a denominator.

IND-009 and IND-010 count the approved company share of each operating cost once in the same asset and assignment window as IND-017 and IND-018, respectively. As in `MatchedWindowCost`, the first instant is included and the last is excluded, preserving submicrosecond order. A pending amount can appear in the labeled IND-008 total but never enters a matched ratio. The server divides summed centavos by summed metres or seconds and scales once, rounding half up to whole centavos per kilometre or hour. Missing windows, an unknown replacement and a zero denominator have distinct reasons. A cost outside every observed window stays in IND-008.

### Parts, basis and comparison of the overview

Every part below is an optional field of the overview answer, so an older reader keeps working.

- `basis` names the first and the last day asked for, the time zone that divides the days (the one of the unit asked for, or of the company) and the instant of the computation. The figures are computed at each read; stored revisions (BR-KPI-008) and a list of the records behind a figure are separate work.
- `products` has one line per product in IND-002 to IND-007, with its own value, counts and `excluded_by`, which counts what has no figure by its reason. A span that changes the product belongs to the product that opened it. Volume is in mL, in thousandths of m³ (`milli_m3`) or in Wh. The value of IND-002 is the volume of the only liquid fuel; with gas, electricity or the additive alone the line has the figure, and the panel shows it in place of the value.
- `groups` divides IND-013 by record type, IND-014 by reconciliation state, IND-015 by reason and IND-019 by type and severity, each with `oldest_seconds`. The wait of a record starts at the submission it still has; a returned record is in a group of its own, marked `returned`, and is not in the count. Each count covers only what the member reads in the whole company. A record type that the member does not read is left out of IND-013. IND-014 needs `doc.document.view_content` and IND-019 needs `find.finding.read`. IND-015 counts the unresolved items of the review queues that the member decides: trips, meter readings, fuelings with their corrections and cancellations, and direct expenses. Without the permission the figure has no number and no group. A finding type that the company switched off is left out. No document stores a total, so IND-014 has no sum.
- `left_out` names up to 50 assets that IND-009 or IND-010 does not cover, with the reason, and `left_out_count` counts all of them. Very long names shorten the list: the panel reads no answer above 64 KiB, so each list takes at most 7 KiB. The assets are the vehicles and machines in service, and any asset with a cost in the period or with readings that gave no usage.
- With both ends of a period, `compare_previous` adds `changes` to IND-020: each indicator against the same number of days right before the period, in the same scope and by the same method, by product once there are two or when the only one is not what the figure adds up. A side without a figure gives a reason instead of a change.

## 1. Purpose

Managers need to know what the fleet costs and consumes, where a record deserves a second look, and how to take the data out of the system. This module turns approved facts into figures with a stated method, raises differences for human review without accusing anyone, and produces files that say what they contain. The expected result is that every number can be traced to its records and its method, every missing input is shown as missing, and every finding ends with a justified human decision.

## 2. Scope

- **Basic (F3):** export jobs with private files and expiring access; CSV and spreadsheet exports of operational lists.
- **Next (F6):** indicator registry; read models by organization, unit, cost centre, driver, vehicle, trip, supplier and period; price comparison with stored reference and methodology; dashboards and drill-downs; findings with detection, review, justification and outcome; reprocessing; additional scheduled report formats; full organization data export; audit trail viewer.
- **Later:** indicators defined by the organization as combinations of registry indicators; consolidated reading across an organization group ([organizations](organizations.md)); station-announced and negotiated prices as reference sources when [station-commerce](station-commerce.md) exists.
- **Out of scope:** fraud scores, automatic penalties or blocks, rankings of employees, forecasts shown as facts, accounting layouts (they use the export infrastructure and are specified in [expenses-finance](expenses-finance.md)), and market datasets ([data](data.md)), which never read organization records (BR-SRC-005).

## 3. Entities and ownership

| Entity | Owner | Content | Invariants |
|---|---|---|---|
| Indicator definition | Platform (code-defined registry, versioned) | Identifier, name, formula, inputs, unit, dimensions, inclusion criteria, insufficiency reasons, method version | A change of formula or inclusion is a new method version. An identifier is never reused. |
| Indicator snapshot (derived) | Organization | Indicator, method version, dimension values, period, value or `INSUFFICIENT_DATA` with a reason, numerator and denominator, record counts, source revision, computed-at instant, revision, link to the revision that superseded it | Rebuildable from facts; never the source of truth ([09-architecture](../architecture.md) §5). One current revision per (indicator, dimension values, period). |
| Price comparison (analysis) | Organization | Fueling revision compared, the reference used (source, source revision, place rule, period, condition, coverage, unit price), methodology version and parameters, result or `INSUFFICIENT_DATA` with a reason, computed-at instant | Immutable. A recomputation is a new analysis linked to the one it supersedes. |
| Finding type | Platform (catalog, versioned) | Identifier, trigger, default threshold and range, severity rule, statement of what it does not prove | §10.8. |
| Detection setting | Organization | Finding type, enabled flag, threshold inside the catalog range, reference source for price findings, who changed it and when | Out-of-range values are refused. Changes are audited. |
| Detection run | Organization | Run identifier, finding types, method versions, parameters, period or subject range, start, end, counts | Append-only. |
| Finding | Organization | Type, subject key, severity, evidence (references and the values compared), state, responsible member, decision, justification, follow-up link, detection run, revision | At most one finding that is not terminal per (type, subject key). |
| Export job | Organization | Kind, format, parameters, requester, rights recorded at request, state, file key, size, row count, SHA-256, expiry | File under the organization's export prefix; access bound to the requester. |
| Report schedule | Organization | Report kind, parameters, cadence, owner, recipients, last run, paused flag with reason | Each run uses each recipient's own rights. |
| Audit event (read only here) | Organization; stored by the audit module of [09-architecture](../architecture.md) §2 | Actor, action, target, time, reason | This module reads events and writes only the events of its own actions. |

Relations: a snapshot points to the indicator definition and to the source revision it was computed from; a finding points to its evidence records, to one detection run and, for price findings, to one price comparison; an export job points to its requester and, when scheduled, to its schedule.

## 4. Business rules

Indicators:

- **BR-KPI-001 — Figures come from the registry.** Every figure on a dashboard, report or export is an indicator of the registry with identifier, formula, inputs, unit, inclusion criteria and method version; no screen computes a figure of its own.
- **BR-KPI-002 — Approved by default.** An indicator counts approved, non-voided revisions only; a view that adds submitted or in-review records labels the figure "inclui pendentes" and shows the pending part separately (BR-REV-009).
- **BR-KPI-003 — Insufficient data is a result.** When an input required by the formula is missing or a denominator is zero, the indicator returns `INSUFFICIENT_DATA` with a reason code and no number, and a chart shows a gap (BR-TRUTH-003).
- **BR-KPI-004 — Ratios divide sums.** For any group and period a ratio is the sum of the numerators divided by the sum of the denominators of the included records, never an average of per-record or per-vehicle ratios (BR-MONEY-008).
- **BR-KPI-005 — Numerator and denominator match.** A ratio uses a numerator and a denominator that cover the same records and the same window; the cost of a whole period is never divided by the distance of part of it.
- **BR-KPI-006 — Incompatible units stay apart.** Volume and efficiency are reported per fuel product and unit; a group with several products shows one line per product and no combined efficiency (BR-MONEY-009).
- **BR-KPI-007 — The basis is shown.** Each value carries its method version, period, time zone, filters, counts of records included, excluded by reason and pending, its computed-at instant and its revision, and the panel can list the records behind it (BR-TRUTH-004).
- **BR-KPI-008 — A recalculation is a new revision.** When a source record is approved late, amended or voided, or a method version changes, the affected snapshots are recomputed as a new revision and the previous revision is kept and marked superseded (BR-AMD-005).
- **BR-KPI-009 — Period attribution.** A record enters the period of its reporting day (BR-TIME-004); a consumption interval enters the period of its closing fueling; periods are half-open in the time zone of the unit, or of the organization when there is no unit.
- **BR-KPI-010 — Dimensions use the record's own values.** Grouping by unit, cost centre, vehicle, driver, trip or supplier uses the values stored on the record when it was created or allocated, not the current allocation of the asset or person (BR-AUTH-005).
- **BR-KPI-011 — Scope filters the data.** An indicator request returns only records inside the caller's role scope, and a figure computed on a narrower scope is labelled with that scope and never presented as the organization total.
- **BR-KPI-012 — A price comparison needs a comparable reference.** A recorded price is compared only with one reference that matches fuel product, unit, place rule, period and payment and offer conditions, and that states its coverage and origin; sources are never blended (BR-SRC-001); otherwise the result is `INSUFFICIENT_DATA`.
- **BR-KPI-013 — The reference and the method are preserved.** Each price comparison stores the reference it used, the methodology version and parameters and the computed-at instant; a later revision of the public data does not change a stored analysis.
- **BR-KPI-014 — A difference is not a loss.** A price difference is shown as "diferença em relação à referência" for review; no screen, export or notification calls it loss, overpayment, waste or savings (BR-TRUTH-005).
- **BR-KPI-015 — Rounding only at display.** Stored values are exact integers and rationals; half-up rounding is applied only when a value is formatted, and machine exports carry the exact base-unit values.
- **BR-KPI-016 — Sample size is visible.** Every ratio shows the number of observations behind it; below the configured minimum (default 3 closed intervals, range 2 to 10) it is labelled "amostra pequena" and is not used as a baseline by any detection. The minimum is one of the limits of the company and counts closed intervals, so availability shows its number of assets without the label.

Findings:

- **BR-FIND-001 — A finding describes a difference.** The text of a finding states what was observed, the rule that triggered and the values compared; it never states fraud, theft, misuse, loss or savings (BR-TRUTH-005).
- **BR-FIND-002 — Evidence is attached.** A finding stores references to the records, readings, documents and price comparison it used, the values at detection time, the method version and the threshold applied.
- **BR-FIND-003 — Types come from the catalog.** Only the finding types of §10.8 are raised, each with its trigger, threshold, severity rule and statement of what it does not prove, which the finding screen always shows.
- **BR-FIND-004 — One open finding per subject.** For one type and one subject key at most one finding is not terminal; detecting the same difference again creates nothing.
- **BR-FIND-005 — Every finding has a responsible person.** A new finding is routed to the members who hold `find.finding.resolve` on the record's scope; one of them takes it or is assigned; a finding nobody took after the escalation age (default 15 days, range 1 to 60) is notified to the organization administrators. Today the age is the default: no setting changes it yet. It is counted from the instant the finding was raised, each finding is told once, and the run waits for the unattended-work switch (B-BR-EMP-850..852).
- **BR-FIND-006 — A decision needs a justification.** `CONFIRMED`, `JUSTIFIED`, `FALSE_POSITIVE` and `DISMISSED` each require a written justification of bounded length; `CONFIRMED` also records the follow-up chosen (amend the record, void it, or none) as a link, never as an automatic effect. The link is the record of the evidence that the person chose; the panel says what to do with it and where the record has its own screen. `JUSTIFIED` is stored and answered as `EXPLAINED`.
- **BR-FIND-007 — Nobody decides on their own record.** The member who authored a record under a finding, or the employee the record concerns, cannot take or decide that finding, whatever roles that person holds; the attempt fails with `SELF_APPROVAL`.
- **BR-FIND-008 — A finding changes nothing by itself.** Raising or deciding a finding never rejects, voids, amends or blocks a record, a payment, an asset or a person; corrections go through the review and amendment flows of the owning module (BR-AMD-001).
- **BR-FIND-009 — Severity orders the review.** Severity is `LOW`, `MEDIUM` or `HIGH`, derived from the type and the size of the difference by the catalog rule; it orders queues and notifications and says nothing about intent.
- **BR-FIND-010 — Thresholds are bounded configuration.** An organization adjusts a threshold only inside the catalog range; the change is audited, applies to later detections and never rewrites existing findings.
- **BR-FIND-011 — Reprocessing is identifiable.** Every detection belongs to a run with identifier, method versions, parameters and range; when a later run no longer supports a finding that is not decided, the finding becomes `SUPERSEDED` with a link to that run; decided findings keep their outcome and receive a note (BR-TRUTH-004): the run that first no longer found the difference, which the list shows beside the decision. The note says what the analysis found and not why: a changed record, a changed limit or a pair that a person kept have the same note. It leaves when a later run finds the difference again.
- **BR-FIND-012 — Detection waits for accepted records.** Detection reads records the server accepted; operations held in the sync review queue are not analysed until resolved, and a finding whose record is later rejected or voided becomes `SUPERSEDED`.

Reports and exports:

- **BR-RPT-001 — Every export is a job.** Every export first commits one job, audit event and dispatcher entry. The API tries the same worker inline for a bare accounting CSV estimated at up to 2 000 rows and returns `READY` with its manifest upon publication. Larger files, archives (including zipped lists), reports and other formats return a `QUEUED` receipt. Contention, a missing estimate or a transient failure leaves the original job for the dispatcher (B-BR-EMP-227).
- **BR-RPT-002 — An export repeats the screen's authorization.** The job records requester, permission, scope, filters and an "as of" instant; when the worker starts it re-evaluates the requester's membership and scope and writes only rows the requester may read then; a requester who lost the right gets a `FAILED` job and no file.
- **BR-RPT-003 — Sensitive columns need their own permission.** Location columns need `gps.track.read` and document files need `doc.document.view_content`; without the permission the columns or files are left out and the export says so (BR-AUTH-011).
- **BR-RPT-004 — Files are private and expire.** The file is stored under the organization's export prefix, is delivered only through a capability of at most 5 minutes bound to the requester and the job, and is deleted at expiry (default 7 days, range 1 to 30); no storage address reaches a client (BR-PRIV-004).
- **BR-RPT-005 — Every export is audited.** Creating a job and each download write an audit event with requester, kind, a digest of the filters and the row count, and no content (BR-AUD-003, BR-AUD-004).
- **BR-RPT-006 — Cells cannot become formulas.** In CSV a text cell that begins with `=`, `+`, `-`, `@`, a tab or a carriage return is prefixed with an apostrophe (as is a cell that already begins with one, so the scheme is reversible), the field is quoted when it holds a separator, a quote, a line break or a leading space, and embedded quotes are doubled; in a spreadsheet every text cell is written as a string and no cell is ever a formula; numbers are written as plain canonical values.
- **BR-RPT-007 — An export states its basis.** Organization, requester, generation instant, time zone, period, filters, review basis ("somente aprovados" or "inclui pendentes"), indicator method versions and row count are stated inside a spreadsheet or PDF and in the manifest that accompanies a CSV; `INSUFFICIENT_DATA` is written as that text with its reason, never as 0 or an empty numeric cell.
- **BR-RPT-008 — Machine formats carry exact values.** CSV and spreadsheet exports carry integer base units (centavos, millilitres, metres, seconds) in columns named with the unit, beside optional formatted columns; a PDF shows formatted values rounded half-up at display.
- **BR-RPT-009 — Limits fail loudly.** A requester has at most 3 jobs that are not terminal (default), and a job has a row ceiling (default 500 000) and a time ceiling; a job over a ceiling ends `FAILED` with `EXPORT_TOO_LARGE` and is never delivered truncated; export jobs run on their own serial dispatcher.
- **BR-RPT-010 — Content is deterministic.** The same input records, parameters and reference instant produce the same rows in the format's documented order. The default order is reporting day, then identifier. Each list, accounting table or full package reads its header and rows in one statement snapshot after checking permissions. The request instant (`as_of`) cuts off audit events, received readings and accounting history. Mutable registers use the generation snapshot (`generated_at`) stated in their manifest. A new generation may see changed source records. Replaying the same published job returns the same file until it expires. An independent PDF issuance has its own serial and QR, so the bytes differ across jobs.
- **BR-RPT-011 — A new file-format dependency is a decision.** CSV and ZIP use the standard library; PDF or spreadsheet generation that needs a new dependency is admitted only by a recorded review inside the task that needs it (CX-10); until then the format is not offered and the request fails with `EXPORT_FORMAT_UNAVAILABLE`.
- **BR-RPT-012 — The full export is complete and restricted.** The full export requires fresh authentication and organization-wide `rpt.export.run`, `audit.event.read` and `org.settings.manage` (BR-AUTH-010, B-BR-EMP-867). Every owner receives a notice on request. One ZIP covers the company data categories, with a manifest naming files, columns, ordering, counts, sizes, SHA-256 digests, cutoffs and exclusions. Empty tables retain their header. The allowlist covers company structure, employees, memberships and roles, assets, meters and readings, missions, trips, tracking summaries, fuelings, document metadata, expenses, payables and payments, budgets, maintenance plans, stock movements, price comparisons, notifications, tanks, work orders, findings and audit events. It excludes other organizations, secrets, account and device identifiers, employee names and contacts, plates and serial numbers, original documents and OCR, GPS coordinates and routes, notification content and recipients, and free-text notes. Access to document files remains separate and requires `doc.document.view_content` (BR-RPT-003).
- **BR-RPT-013 — The audit viewer reads and never edits.** Members with `audit.event.read` list audit events inside their scope by actor, action, target and period; the viewer shows references, bounded reasons and the name of who acted only (BR-AUD-004, B-BR-EMP-869), and exporting the list is itself an audited export (BR-AUD-006).
- **BR-RPT-014 — A schedule runs with each recipient's rights.** A scheduled report creates one export job per recipient under that recipient's permission and scope at run time; a recipient who lost the right is skipped and the schedule owner is told; a schedule whose owner lost the right is paused; delivery is a notification with a link to the panel, never a file attachment.
- **BR-RPT-015 — A logbook report says what it is not.** A trip logbook report states on every page that it is an operational record and not a time or journey record, and it computes no working hours (EDR-028).

- **BR-RPT-016 — Each published PDF has one receipt.** Manual and scheduled jobs use the same issuer. A new server-generated export UUID gives a distinct public serial, including for each recipient of a schedule. The serial remains stable on a retry. A failed, unfinished or legacy export has no registered serial. The requester sees `report_serial` in their own ready or expired job view only when a matching receipt exists.
- **BR-RPT-017 — External verification discloses no document.** The public check accepts a serial, an optional page number and an optional full-file SHA-256. It never receives the file. Possession of a serial discloses the UTC issuance time and the number of pages. The two reference digests of the selected page come only with `VERIFIED`, which requires the complete matching file digest: given for a serial alone they would confirm a guess of a value covered on a printed copy. A copied QR, a matching page, a photograph or a print cannot prove file integrity.

### PDF issuance and verification

The admitted PDF reports are `rpt.trip_logbook.pdf`, `rpt.fueling_statement.pdf` and
`rpt.period_summary.pdf`. Each has a Portuguese A4 layout, selectable text and
a QR on every page. With empty parameters the logbook and statement each show the latest 200 eligible
records, ordered by occurrence descending and identifier, with the limit printed.
When older eligible records exist, every page says that they are left out. Counts
and the statement total cover the printed records only. The value of an internal
fueling is the cost of the fuel taken from the company's own tank, not a payment.
Products have the names of the company panel.

For a complete series, pass inclusive reporting days `period_start` and
`period_end` with an optional `asset_id`. This requests a PDF index, including
for an empty period. The trip uses its recorded start day. An external
fueling uses the day on its expense and an internal one uses the recorded
tank dispense day. Updating the company time zone never moves these records
between periods. The statement labels the recorded day separately from
the local time at headquarters. A legacy purchase awaiting expense projection
can appear in the unfiltered list with a pending day. A date-filtered series
for that scope must wait for the projection to avoid certifying a partial list.
A single cutoff orders the records. Each index entry
commits to an ordered group of at most 200 rows with a SHA-256 fingerprint,
its one-based row interval and count, plus the total value or vehicle count.
More than 200 groups fails the export. No extra row is discarded to fit.

A separate job of the same kind takes only `index_id` (the export UUID) and
`volume` (one-based). It requires the same organization and requester, current
rights and a live READY index. The issuer reruns the original filters at the
index cutoff and reproduces the published index using the original export
identifier. If any byte differs, the part fails and the requester needs a
fresh index. Each part has a distinct receipt and cites its parent serial and
row fingerprint. Both the index and each volume identify the selected asset
when the request filters by asset. The export worker consumes the bounded output buffer once.
No template, page, file or receipt is cached across requesters.

Approval and corrected quantities use the admitted export rules. The summary
uses the competence basis and rejects cash, a reversed interval and invalid days.
Its optional period applies to operating cost. Work orders and open findings are
organization-wide counts at generation. Pending amounts, if requested, are
separate. The report shows the reference instant in company time. The receipt
records actual publication time. The job fails if its output exceeds the row,
time or byte limit or text cannot fit on the page. Only the company name is
shortened, with a visible `…`, when two lines cannot hold it.

The issuer takes the first 32 lowercase hex digits of SHA-256 over UTF-8
`abastevo-report-v1:` followed by the lowercase server-assigned export UUID.
The QR contains `https://abastevo.com.br/empresas/verificar/#<serial>/<page>`
with one-based decimal page numbers. The serial is an identifier, never a
download capability. Private read, membership, export and storage rules still
apply. A retry producing different bytes must replace the provisional object
under the existing lease protocol before the new file can be published.

A worker can stage object metadata before upload. The list and read views
withhold file size, rows, media type, digest and serial until publication.
The worker inspects only its own generated bytes. The fenced transition to
`READY`, receipt insertion and cleanup scheduling share one database
transaction after object storage succeeds. The insert trigger checks the
current tenant's newly published PDF, kind, serial, file digest and publication
time. The runtime may only insert and read receipts. The append-only
`report_issuances` projection keeps the SHA-256 of the serial, file digest,
publication timestamp and two arrays of page digests. It has no organization,
user, job identifier, content or storage reference. These fingerprints persist
after the private download expires so a recipient can still verify a retained
copy. They stay while the service exists and a company cannot withdraw one
([retention schedule](../privacy-security.md#101-retention-schedule-defaults-every-period-needs-legal-validation)).
No old job is backfilled.

The private download carries the whole file as base64 inside one JSON answer,
about 10 MB for 200 rows. The panel and the API give that request two minutes,
so a slow connection can finish it. Every other panel request keeps its
ten-second limit.

The [anonymous verification contract](../../../contracts/openapi/v1.yaml)
uses `POST /v1/reports/verify` and a no-store JSON response. Hash the *original*
file locally, including the header, cross-reference table, trailer and any
trailing bytes. The maximum file size is 16 MiB. Request bodies are limited to
512 bytes. Supply lowercase hexadecimal digests. Unknown serials and unknown
pages return the same 404. Each client address has a small allowance, and above
it the answer is `429`. A serial-only lookup returns `REGISTERED`. A
different file digest returns `MISMATCH`, including for reordered pages,
re-saved files, changed fonts, overlays or appended objects. A page check
cannot override this result. `REGISTERED` and `MISMATCH` carry no page digest,
so the public page compares text and pixels only for the original file.
Verification relies on the live Abastevo HTTPS service and its issuance ledger.
It does not provide an offline digital signature or establish that the
underlying business entries were truthful.

#### Reference format v1

The first two lines are `%PDF-1.4` and
`%ABASTEVO-REPORT 1 <serial> <page-count>`. All delimiters use ASCII LF.
There are 1–32 pages. For each page, in ascending order, the uncompressed
content stream comes first and the lossless RGB image stream second. Each
has a comment immediately before the PDF stream keyword, of the form
`%ABASTEVO-<layer> <page> <length>\nstream\n`. Page and length use decimal
integers without padding. Read exactly that many bytes, followed by
`\nendstream\n`. Validate lengths, counts and order before hashing.

- `TEXT` hashes the exact stream bytes including drawing instructions, the
  Unicode ActualText labels, coordinates, complete source identifiers and
  base-unit values. There is no whitespace or character normalization during
  verification.
- `IMAGE` hashes the decompressed zlib stream. The complete page image
  contains every visible element including the QR and is 1190 × 1684 pixels
  at 144 dpi. Read left to right, top to bottom, unsigned 8-bit RGB without
  padding or alpha, exactly 6,011,880 bytes. Reject any other size. This is
  a reproducible pixel reference independent of viewer zoom or print settings.
  For an independent comparison, extract the embedded image (for example
  with `pdfimages -png`) and hash the decoded RGB bytes. A rendered screenshot
  can be resampled even at 144 dpi. Hashing a PNG file includes its container
  and compression and therefore does not give the reference digest.

#### Dependency review (BR-RPT-011)

The renderer writes its small, fixed PDF object graph directly in Go.
`github.com/skip2/go-qrcode` (MIT, pinned commit `da1b6568686e`) encodes
only a fixed first-party URL, the generated serial and bounded page index.
`golang.org/x/image` v0.46.0 (BSD-3-Clause) rasterizes the bundled Go Regular,
Bold and Mono fonts with their own redistribution terms. These are the only
font inputs. Neither package parses uploaded files, follows URLs, runs a
browser or loads system fonts. Database text is normalized to NFC, unsupported
glyphs and controls are printed as code points and PDF strings are hex encoded.
The dependencies are pinned by Go checksums. Include the
[redistribution notices](../../../backend/THIRD_PARTY_REPORTS.md) with binaries.

For synthetic fixtures only, set `ABASTEVO_SYNTHETIC_REPORT_DIR` to a writable,
disposable absolute directory and run
`go test -count=1 -run '^TestReportProofMatchesEveryTextStreamAndEveryReferencePixel$' ./internal/modules/intelligence/adapters`
in `backend`. The test writes the three example reports and
`pdf-vectors.json` with mock receipts, without creating a public issuance.

## 5. Use cases

**UC-KPI-01 — Read a dashboard.** Actor: member with `kpi.dashboard.read`. Preconditions: active membership; the indicator capability is enabled for the organization. Main flow: open the overview → choose period and, when the role allows, unit or cost centre → the server returns each indicator with value or `INSUFFICIENT_DATA`, unit, basis and revision, limited to the caller's scope → the panel shows the figures, the pending items and the series over the chosen periods. Alternatives: scope narrower than the organization → figures labelled with the scope (BR-KPI-011); "inclui pendentes" switched on → pending part shown separately (BR-KPI-002); a snapshot is being recomputed → the last revision is shown with its computed-at instant. Result: figures with their basis; nothing is written.

**UC-KPI-02 — Drill down from a figure to its records.** Actor: as UC-KPI-01, plus the read permission of the record type opened. Main flow: select a figure → break it down by one dimension (unit, cost centre, driver, vehicle, trip, supplier) → open the indicator detail with formula, numerator, denominator, counts and revisions → list the records included and the records excluded with the reason. Alternatives: the dimension does not apply to the indicator (§10.3) → not offered; a record outside the caller's read permission → counted, not listed; a previous revision is selected → shown as superseded with what changed. Result: the member can explain the number.

**UC-KPI-03 — Compare a fueling price with a reference.** Actor: system when a fueling is accepted or amended; a member with `kpi.dashboard.read` and `fuel.fueling.read` reads the result. Preconditions: the fueling carries product, unit, quantity, paid total, place and price condition ([fuelings](fuelings.md)). Main flow: for each reference source enabled, select the candidate reference captured for the fueling → test the comparability criteria of §10.6 → compute the difference in centavos → store the analysis with the reference and the methodology version. Alternatives: a criterion fails → analysis stored as `INSUFFICIENT_DATA` with the reason and no number; no candidate → `NO_REFERENCE`; fueling from an internal tank → not compared. Result: one immutable analysis per fueling revision and source.

**UC-KPI-04 — Recalculate after a correction (system).** Actor: recalculation job. Trigger: a source record was approved late, amended or voided, a consumption interval was recomputed, or a method version changed. Main flow: find the snapshots whose inputs include the record → recompute them from facts → write a new revision → mark the previous one superseded → emit the event. Alternatives: the job runs twice → the second run finds the same source revision and writes nothing; the result becomes `INSUFFICIENT_DATA` → stored as such, never left as the old number. Result: the recalculation is identifiable by revision (BR-KPI-008).

**UC-FIND-01 — Detect and raise a finding (system).** Actor: detection job. Preconditions: the finding type is enabled; the record was accepted by the server. Main flow: an event of an owning module arrives → the detector of each type evaluates its trigger with the organization's threshold → when it fires, compute severity, build the subject key, collect evidence → create the finding in `OPEN` unless a non-terminal one exists for the key → route it (BR-FIND-005) → notify by digest. Alternatives: inputs missing (no baseline, no comparable reference) → nothing is raised, because insufficient data is not a finding; job retried → the de-duplication key prevents a second finding. Result: at most one open finding per subject.

**UC-FIND-02 — Review and decide a finding.** Actor: member with `find.finding.resolve` whose scope covers the record, who is neither the record's author nor the employee concerned. Main flow: open the queue → take a finding (`IN_REVIEW`) → read the evidence, the threshold and what the type does not prove → open the linked records as far as the member's permissions allow → decide `CONFIRMED`, `JUSTIFIED` or `FALSE_POSITIVE` with a justification → when confirmed, choose the follow-up and go to the owning module's amendment or void flow. Alternatives: not worth analysing → `DISMISSED` with a reason; the author's explanation is needed → the reviewer records it in the justification, or returns the underlying record for correction when it is still in review; another member decided first → `CONFLICT`; own record → `SELF_APPROVAL`. Result: outcome, justification, actor and time recorded and audited; no record changed by the decision itself.

**UC-FIND-03 — Adjust detection settings.** Actor: member with `org.settings.manage`. Main flow: open detection settings → enable or disable a type, change its threshold inside the range, or choose the reference source of price findings → save with a reason. Alternatives: value outside the range → `VALIDATION_FAILED` with the allowed range; the member wants existing findings re-evaluated → UC-FIND-04. Result: applies to later detections; audited.

**UC-FIND-04 — Reprocess an analysis.** Actor: member with `org.settings.manage`, or the system after a method version change. Main flow: choose finding types and a period → a detection run is created → records of the period are re-evaluated with the current method and thresholds → new findings are raised, findings that are not decided and are no longer supported become `SUPERSEDED` with a link to the run, decided findings get a note → the run is listed with its counts. Alternatives: a run for the same types and period is in progress → `CONFLICT`; period longer than the limit (default 13 months) → `VALIDATION_FAILED`. Result: every finding names the run that produced or superseded it.

**UC-RPT-01 — Export a list.** Actor: member with `rpt.export.run` and the read permission of the list, in the same scope. Main flow: on a list or indicator table choose "Exportar" → choose CSV or spreadsheet and the columns (EMP-RPT-002 admits CSV for assets, meter readings and the employee register with fixed columns) → the server creates the job with the current filters → the dialog polls the job → when `READY` the member downloads through a short-lived capability → the download is audited. Alternatives: small CSV → `READY` in the same response; too many open jobs → `EXPORT_QUEUE_FULL`; over the row ceiling → `FAILED` with `EXPORT_TOO_LARGE` and advice to narrow the filter; the member closes the dialog → the job continues and appears in "Minhas exportações" with a notification when ready. Result: a file that states its basis and expires.

**UC-RPT-02 — Generate and check a PDF report.** The requester in UC-RPT-01 selects a trip logbook, fueling statement or period summary and confirms the parameters. The worker publishes the private file and its receipt together. After the requester downloads the original, a recipient can scan any page or select the file on the public verification page. A serial alone confirms registration. A file mismatch remains a mismatch even when an individual page matches. A failed job has no public receipt.

**UC-RPT-03 — Schedule a report.** Actor: member with `rpt.export.run`. Main flow: choose a report or export, a cadence (weekly or monthly) and recipients among members → at each run one job per recipient is created under that recipient's rights → each recipient receives a notification with a link. Alternatives: a recipient lost the right → skipped, owner told; the owner lost the right → schedule paused, owner and administrators told; the organization is suspended → runs stop. Result: recurring exports that never widen anyone's access.

**UC-RPT-04 — Export all organization data.** A freshly authenticated member with all three rights in BR-RPT-012 selects the company package and confirms. The service creates one job, notifies every owner and makes the private ZIP available to its requester on completion. The requester can verify each CSV against its manifest. Missing freshness requires authentication. The package takes no filters (B-BR-EMP-585). Above a ceiling the job fails with `EXPORT_TOO_LARGE` and publishes nothing. Individual lists and period exports remain available under their respective permissions. Original attachments use the separately audited document flow. The package supports portability or closure ([organizations](organizations.md)).

**UC-RPT-05 — Consult the audit trail.** Actor: member with `audit.event.read`. Main flow: open the viewer → filter by period, actor, action or target → open an event to see actor, delegation when present, target reference, time and reason → follow the link to the target when the member may read it. Alternatives: target outside the member's read permission → reference shown, link disabled; export of the list → UC-RPT-01, audited. Result: accountability without exposing content.

## 6. States and transitions

Finding (review kind; names from [08-state-model](../state-model.md) §3):

| From | To | Actor | Validation | Effect | Reversal |
|---|---|---|---|---|---|
| — | `OPEN` | Detection job | Trigger fired; no non-terminal finding for the key | Routed and notified by digest | — |
| `OPEN` | `IN_REVIEW` | Member with `find.finding.resolve` | Scope covers the record; BR-FIND-007 | Member becomes responsible | Release back to `OPEN` |
| `IN_REVIEW` | `OPEN` | Responsible member, or an administrator reassigning | — | No responsible member | Take again |
| `IN_REVIEW` | `CONFIRMED` | Responsible member | Justification; follow-up chosen; expected revision | Outcome recorded; follow-up link created | None; a wrong decision is corrected by a new finding linked to this one |
| `IN_REVIEW` | `JUSTIFIED` | Responsible member | Justification | The difference is real and explained | Same |
| `IN_REVIEW` | `FALSE_POSITIVE` | Responsible member | Justification | The detection was wrong; counted for threshold tuning | Same |
| `OPEN`, `IN_REVIEW` | `DISMISSED` | Member with `find.finding.resolve` | Reason | Closed without analysis | Same |
| `OPEN`, `IN_REVIEW` | `SUPERSEDED` | System | A later run no longer supports it, or its record was rejected or voided | Closed with a link to the run or event | A new detection creates a new finding |

```mermaid
stateDiagram-v2
    [*] --> OPEN: detection
    OPEN --> IN_REVIEW: taken
    IN_REVIEW --> OPEN: released
    IN_REVIEW --> CONFIRMED: justified decision
    IN_REVIEW --> JUSTIFIED: justified decision
    IN_REVIEW --> FALSE_POSITIVE: justified decision
    OPEN --> DISMISSED: reason
    IN_REVIEW --> DISMISSED: reason
    OPEN --> SUPERSEDED: reprocessing or record removed
    IN_REVIEW --> SUPERSEDED: reprocessing or record removed
    CONFIRMED --> [*]
    JUSTIFIED --> [*]
    FALSE_POSITIVE --> [*]
    DISMISSED --> [*]
    SUPERSEDED --> [*]
```

Export job (lifecycle kind):

| From | To | Actor | Validation | Effect | Reversal |
|---|---|---|---|---|---|
| — | `QUEUED` | Requester | Permissions, scope, format available, open-job limit | Job stored; audit event | Cancel while queued (ends `FAILED` with `EXPORT_CANCELLED`) |
| — / `QUEUED` | `RUNNING` | Request (inline CSV) or worker | Requester's rights re-evaluated | Rows read as of the recorded instant | Lease lost → back to `QUEUED` |
| `RUNNING` | `READY` | Worker | File written; size, rows and hash recorded | Requester notified; download allowed | — |
| `RUNNING`, `QUEUED` | `FAILED` | Worker or requester | Ceiling exceeded, rights lost, cancelled, or attempts exhausted | Partial file deleted; code recorded | Request again |
| `READY` | `EXPIRED` | Time | Expiry reached (also checked at download) | File deleted; metadata kept for the audit period | Request again |

```mermaid
stateDiagram-v2
    [*] --> QUEUED
    QUEUED --> RUNNING
    RUNNING --> QUEUED: lease lost
    RUNNING --> READY
    RUNNING --> FAILED
    QUEUED --> FAILED: cancelled or rights lost
    READY --> EXPIRED
    FAILED --> [*]
    EXPIRED --> [*]
```

An indicator snapshot and a price comparison have no state machine: each is a revision that is either current or superseded by a later one, and its result is a value or `INSUFFICIENT_DATA`. A report schedule is enabled or paused by a flag with a reason.

## 7. Roles and permissions

| Permission | Allows here | Roles in [07-permissions](../permissions.md) §7.3 |
|---|---|---|
| `kpi.dashboard.read` | Read indicators, breakdowns, bases and price comparisons | OWNER, ADMIN, FLEET_MANAGER, SUPERVISOR, FINANCE |
| `find.finding.read` | List and open findings in scope | Registry key with no matrix row; the roles that hold `find.finding.resolve` |
| `find.finding.resolve` | Take, release, decide and dismiss findings | OWNER, ADMIN, FLEET_MANAGER, FINANCE |
| `rpt.export.run` | Create export jobs, reports and schedules | OWNER, ADMIN, FLEET_MANAGER, FINANCE |
| `audit.event.read` | Read the audit trail | OWNER, ADMIN, AUDITOR (its only company read, B-BR-EMP-865) |
| `org.settings.manage` | Change detection settings, start a reprocessing, request the full export (with `rpt.export.run`) | OWNER, ADMIN |

Every action also needs the read permission of what it shows: an export of fuelings needs `fuel.fueling.read`, a drill-down into expenses needs `exp.expense.read`, location columns need `gps.track.read`, document files need `doc.document.view_content`. Scopes follow BR-AUTH-004 and BR-AUTH-005. Drivers and operations staff hold none of these permissions, so the app shows no indicators in this plan. An entitlement gate applies to dashboards, findings and scheduled reports; exporting existing data stays available when a capability is turned off ([09-architecture](../architecture.md) §10). For exports this is enforced by EMP-AUTH-011: every admitted kind declares one registered `<module>.<resource>.read` key outside location, checked with `rpt.export.run` in the request transaction, at each worker attempt and at each capability issue and download (EDR-167). The complete export checks `org.settings.manage` at the same places and tells the owners in the transaction of the request (B-BR-EMP-867).

## 8. Offline, concurrency, idempotency and corrections

- **Offline:** everything here needs the server ([10-offline-sync](../offline-sync.md) §10.3: exports, reports and indicators are online). Records still waiting on a device or in the sync review queue are not in any figure; the count of the review queue is itself an indicator so that the gap is visible.
- **Concurrency:** a finding command names the expected revision; the second of two members acting on one finding receives `CONFLICT`. Two reprocessing runs for the same types and period cannot run together. Snapshot writes are serialised per (indicator, dimension values, period).
- **Idempotency:** commands carry `operation_id`. Detection uses the key (finding type, subject key, method version). Snapshot recomputation is keyed by the source revision. An export job is created once per `operation_id`; the worker handler is safe to re-run and replaces a partial file.
- **Corrections:** amendments and voids of source records lead to new snapshot revisions and re-evaluated findings (BR-AMD-005). A wrong finding decision is never edited: a new finding linked to it is opened. A wrong export is requested again.

## 9. Events, notifications and integrations

Produced: `kpi.snapshot.recomputed`, `kpi.comparison.computed`, `find.finding.raised`, `find.finding.taken`, `find.finding.decided`, `find.finding.superseded`, `find.run.completed`, `rpt.export.requested`, `rpt.export.ready`, `rpt.export.failed`, `rpt.export.downloaded`, `rpt.export.expired`, `rpt.schedule.paused`.

Consumed: approval, amendment and void events of fuelings, expenses, trips and work orders; consumption interval recomputation ([fuelings](fuelings.md)); reading recorded, corrected or voided and availability changes ([fleet](fleet.md)); conference and reconciliation changes ([documents](documents.md)); sync review items opened and resolved ([10-offline-sync](../offline-sync.md)); membership ended and organization suspended (to stop schedules and fail queued exports).

Notifications, through [imports-notifications-integrations](imports-notifications-integrations.md): new findings as a digest per responsible member, `HIGH` severity at once; findings past the escalation age to administrators; export ready or failed to the requester; full export requested to every owner; schedule paused to its owner. No notification text carries a value judgement about a person.

Integrations: none of its own. Accounting layouts and connectors reuse the export job. Reference prices come only from the public read models of the existing `official` and `community` modules and, later, from announced and negotiated prices; no private record of this module ever leaves the organization (BR-SRC-003, BR-SRC-005).

## 10. Data, formulas and examples

### 10.1 Indicator definitions

Unless a row says otherwise, an indicator includes only records of the organization, inside the caller's scope, approved and not voided (BR-KPI-002), attributed to the period by reporting day (BR-KPI-009) and grouped by the values stored on the record (BR-KPI-010). Periods offered: day, week (Monday to Sunday), month, quarter, year or a custom range. Consumption intervals themselves, including the full-to-full method, partial fuelings, anchors and segment boundaries, are defined in [fuelings](fuelings.md); the rows below define only the indicators built on them.

| ID | Indicator (interface) | Formula | Inputs | Unit (stored → shown) |
|---|---|---|---|---|
| IND-001 | Fuel spend (Gasto com combustível) | `Σ company_amount_cents` of expenses whose origin is a fueling | Expense company amount, origin, reporting day, allocation rows | centavos → R$ |
| IND-002 | Fuel volume by product (Volume por produto) | `Σ quantity` per fuel product and unit | Fueling quantity, product, unit | mL → L; milli-m³ → m³; Wh → kWh; one line per product |
| IND-003 | Distance per unit of fuel (km/L) | `Σ distance_m ÷ Σ quantity_ml` over closed consumption intervals (numerically kilometres per litre) | Intervals in state `COMPUTED`: distance, eligible quantity, product | exact rational → km/L, 2 decimals (km/m³ for gas) |
| IND-004 | Fuel per 100 km (L/100 km) | `Σ quantity_ml × 100 ÷ Σ distance_m` over the same intervals as IND-003 | Same as IND-003 | exact rational → L/100 km, 2 decimals |
| IND-005 | Fuel per hour (L/h) | `Σ quantity_ml × 3 600 ÷ (Σ hour_meter_seconds × 1 000)` over closed intervals measured by hour meter | Intervals in state `COMPUTED` on an hour-meter basis: seconds, eligible quantity | exact rational → L/h, 2 decimals |
| IND-006 | Fuel cost per km (Custo de combustível por km) | `Σ interval_cost_cents × 1 000 ÷ Σ distance_m` over the same intervals as IND-003 | Interval eligible cost, distance | centavos per km → R$/km, 2 decimals |
| IND-007 | Fuel cost per hour (Custo de combustível por hora) | `Σ interval_cost_cents × 3 600 ÷ Σ hour_meter_seconds` over the same intervals as IND-005 | Interval eligible cost, seconds | centavos per hour → R$/h, 2 decimals |
| IND-008 | Total operating cost (Custo operacional total) | `Σ company_amount_cents` of expenses whose category counts as operating cost | Expense company amount, category flag, allocation rows | centavos → R$ |
| IND-009 | Total operating cost per km (Custo operacional por km) | Per asset: `Σ operating cost inside the observed window × 1 000 ÷ distance_m of that window`; group: sum of the assets' numerators ÷ sum of their denominators | Expenses as IND-008 with their asset; observed window and distance of IND-017 | centavos per km → R$/km, 2 decimals |
| IND-010 | Total operating cost per hour (Custo operacional por hora) | As IND-009 with `× 3 600 ÷ hour_meter_seconds` of the observed window of IND-018 | Expenses as IND-008; observed window and hours of IND-018 | centavos per hour → R$/h, 2 decimals |
| IND-011 | Maintenance cost (Custo de manutenção) | `Σ company_amount_cents` of expenses whose origin is a work order or whose category is maintenance | Expense company amount, origin, category | centavos → R$ |
| IND-012 | Availability (Disponibilidade) | `Σ available_seconds ÷ Σ active_seconds`, where available seconds are active seconds not spent in `IN_MAINTENANCE`, `BLOCKED` or `UNAVAILABLE` | Availability history and lifecycle periods of each asset | ratio → %, 1 decimal |
| IND-013 | Records pending review (Registros aguardando revisão) | Count of records in `SUBMITTED` or `IN_REVIEW` per record type, with the age of the oldest; `RETURNED` shown apart as "aguardando correção" | Review state of trips, fuelings, expenses and work orders | count; seconds → days |
| IND-014 | Documents not reconciled (Documentos não conciliados) | Count and `Σ document_total_cents` of known totals, with missing totals counted separately, for stored documents whose reconciliation is `UNALLOCATED`, `PARTIALLY_ALLOCATED` or `OVER_ALLOCATED` | Document reconciliation status and totals | count; centavos → R$ |
| IND-015 | Sync items awaiting review (Envios aguardando decisão) | Count of sync review items not yet resolved, by reason code, with the age of the oldest | Review items of [10-offline-sync](../offline-sync.md) §6 | count; seconds → days |
| IND-016 | Price difference against reference (Diferença em relação à referência) | `Σ (paid_cents − reference_cents)` over fuelings with a comparable reference, with `reference_cents = round_half_up(quantity_milli × reference_unit_price_milli ÷ 10 000)` | Fueling quantity and paid total; stored price comparison (§10.6) | centavos, signed → R$; always with "n de m comparados" |
| IND-017 | Distance travelled (Distância percorrida) | Per asset: usage between the first and the last valid odometer reading of the observed window; group: sum | Valid odometer readings, meter replacements | metres → km |
| IND-018 | Hours operated (Horas operadas) | As IND-017 with hour meters | Valid hour-meter readings, meter replacements | seconds → h |
| IND-019 | Open findings (Achados em aberto) | Count of findings in `OPEN` or `IN_REVIEW` by type and severity, with the age of the oldest | Findings | count; seconds → days |
| IND-020 | Change against a previous period (Variação) | `(current − baseline) ÷ baseline` for one indicator, same dimension values and same method version | Two snapshots of one indicator | ratio → %, 1 decimal |

The observed window of an asset in a period runs from its first to its last valid reading inside the period. It follows the matched-window rule already implemented in `MatchedWindowCost`: costs outside the window are left out of the ratio, and the window's dates are shown with the figure.

### 10.2 Inclusion, missing data, update, source and limits

Update classes: **event** — recomputed by a job after each approval, amendment or void of a source record (target lag under 5 minutes, hypothesis to be measured) and rebuilt nightly for the current and the previous month; **query** — computed from current rows when read; **analysis** — stored when the fueling is accepted and recomputed as a new analysis on amendment or on a new methodology version. A sum over zero included records is stored as 0 with a record count of 0 and is shown as "sem registros aprovados no período", never as a bare zero.

| Indicator | Inclusion criteria | Behaviour with missing data | Update | Source | Limits of interpretation |
|---|---|---|---|---|---|
| IND-001 Fuel spend | Approved fuel expenses; fuel from an internal tank at the cost recognised when dispensed; company amount only | Sum rule above; pending amount shown beside | event | Expenses projected from fuelings ([expenses-finance](expenses-finance.md)) | Follows the day of the fueling, not the day of payment; a late approval changes a past period, with a new revision |
| IND-002 Fuel volume | Approved fuelings; additives as their own product line | Sum rule above | event | [fuelings](fuelings.md) | Volume bought, not volume burned; fuel left in tanks at the period edges is not measured |
| IND-003 km/L, IND-004 L/100 km | Intervals `COMPUTED` whose fuelings are all approved; one product per line; superseded intervals excluded | No closed interval → `INSUFFICIENT_DATA` (`NO_CLOSED_INTERVAL`); intervals in `INSUFFICIENT_DATA` are counted and listed, never estimated; product not supported by the method → `METHOD_UNSUPPORTED` | event, after interval recalculation | Consumption intervals of [fuelings](fuelings.md), computed with the existing engine | Purchase-to-purchase measure, sensitive to load, route, idling and weather; not comparable across products; below the minimum sample it is labelled (BR-KPI-016) |
| IND-005 L/h | As IND-003, hour-meter assets | `NO_CLOSED_INTERVAL`, `NO_HOUR_BASIS` | event | Same | Engine hours include idling |
| IND-006 Fuel cost per km, IND-007 per hour | Same intervals as the consumption figure; cost of the fuel counted in those intervals | Same as IND-003 or IND-005 | event | Same | A purchase-based estimate between two full fills; excludes the anchor fill; not the total cost of running the asset |
| IND-008 Total operating cost | Approved expenses whose category is flagged as operating cost in [expenses-finance](expenses-finance.md); each cost once: payments, reimbursements and stock purchases are not costs | Sum rule above; categories with no record listed as such | event | Expenses and allocation rows | Not an accounting result: no depreciation or capital, and salaries only if recorded as expenses; recurring costs fall in their competence period; not comparable between organizations with different category flags |
| IND-009 Operating cost per km, IND-010 per hour | Assets with an observed window (two valid readings in the period, no replacement gap inside); costs dated inside the window; other assets excluded from the ratio and listed | No asset with a window → `INSUFFICIENT_DATA` (`NO_DISTANCE_BASIS` or `NO_HOUR_BASIS`); zero usage → `ZERO_DENOMINATOR` | event | Expenses; meter readings of [fleet](fleet.md) | The window may be shorter than the period; periodic costs such as insurance distort short windows; only costs allocated to an asset enter |
| IND-011 Maintenance cost | Approved expenses from work orders (parts and services) and maintenance categories; each work order once | Sum rule above | event | [maintenance](maintenance.md), expenses | Recognised when the cost is approved, not when the failure happened; covered repairs show only the company amount |
| IND-012 Availability | Assets with lifecycle `ACTIVE`, for the seconds they were active; calendar time, 24 hours a day; `RESERVED` and `IN_USE` count as available | No availability history for the period → `INSUFFICIENT_DATA` (`NO_AVAILABILITY_HISTORY`); never assumed to be 100 % | event | Derived availability of [fleet](fleet.md) and [maintenance](maintenance.md) | Calendar-based, not shift-based; depends on maintenance start and end being recorded on time |
| IND-013 Records pending review | Records in the caller's scope, of every type the caller may read | A module not enabled for the organization is omitted, not shown as zero | query | Review states (BR-REV-001) | A count, not a quality measure; a high number may mean that reviewers are missing |
| IND-014 Documents not reconciled | Documents in storage state `STORED`; replaced and deleted ones excluded | Documents not enabled → omitted | query | [documents](documents.md) | Not reconciled does not mean irregular; says nothing about fiscal authenticity (BR-TRUTH-002) |
| IND-015 Sync items awaiting review | Items the caller may resolve or read, including those past the escalation age | — | query | [10-offline-sync](../offline-sync.md) | While this is above zero the other figures may be understated, because held records count nowhere |
| IND-016 Price difference | Approved fuelings whose stored comparison is a number, one reference source at a time; internal-tank fuelings excluded | No fueling with a comparable reference → `INSUFFICIENT_DATA` with the most frequent reason; the share compared is always shown | analysis | Stored price comparisons; references from the public read models of `official` and `community` | A difference for review, not loss or savings (BR-KPI-014); covers only the compared share; positive and negative parts are shown beside the net |
| IND-017 Distance, IND-018 Hours | Readings in state `VALID`; `SUSPECT` and `VOIDED` excluded; a meter replacement closes one segment and opens another | Fewer than two valid readings in the period → `INSUFFICIENT_DATA` (`NO_DISTANCE_BASIS`, `NO_HOUR_BASIS`) | event | Meter readings of [fleet](fleet.md) | Usage of the observed window, not necessarily of the whole period; meter values, never replaced by GPS or planned distance |
| IND-019 Open findings | Findings in scope that are not terminal | Detection off for a type → omitted | query | Findings | Open questions, not irregularities |
| IND-020 Change | Both periods computed for the same indicator, unit, dimension values and method version | Baseline zero → `ZERO_BASELINE`; either side insufficient → `INSUFFICIENT_DATA`; different versions → `METHOD_MISMATCH` | with its snapshots | Snapshots | A change between two periods is not a trend; small samples swing widely; periods may differ in number of days |

### 10.3 Dimensions and evolution

| Indicators | Organization | Unit | Cost centre | Driver | Vehicle | Trip | Supplier |
|---|---|---|---|---|---|---|---|
| Fuel spend, fuel volume, price difference | yes | yes | yes | yes | yes | yes, fuelings linked to the trip | yes |
| Consumption and fuel cost per km or hour | yes | yes | yes | only intervals driven entirely by one driver; otherwise `MIXED_DRIVERS` | yes | per-trip allocation defined in [fuelings](fuelings.md) | — |
| Total operating cost | yes | yes | yes | yes | yes | yes, expenses linked to the trip | yes |
| Operating cost per km or hour | yes | yes | yes | — | yes | yes, with the trip's own readings | — |
| Maintenance cost | yes | yes | yes | — | yes | — | yes (workshop) |
| Availability, distance, hours | yes | yes | — | — | yes | distance and hours only | — |
| Pending records, sync items, open findings | yes | yes | yes | yes (author) | yes | — | — |
| Documents not reconciled | yes | yes | yes | — | — | — | yes (issuer) |

Evolution over time is a series of one indicator over consecutive periods with the same dimension values. Each point is a snapshot with its own basis; a point with insufficient data is a gap, not a zero. A series that crosses a method version change shows a marker at the change and computes no variation across it.

### 10.4 Reasons for insufficient data

`NO_CLOSED_INTERVAL`, `METHOD_UNSUPPORTED`, `NO_DISTANCE_BASIS`, `NO_HOUR_BASIS`, `ZERO_DENOMINATOR`, `NO_AVAILABILITY_HISTORY`, `MIXED_DRIVERS`, `ZERO_BASELINE`, `METHOD_MISMATCH`, and for price comparisons `NO_REFERENCE`, `PLACE_UNKNOWN`, `REFERENCE_STALE`, `LOW_COVERAGE`, `CONDITION_MISMATCH`, `CONDITION_UNKNOWN`. Each has a plain-language text in the interface and is written as a code in machine exports.

### 10.5 Worked examples for ratios

Synthetic data. Two vehicles of one unit, both fuelled with diesel S10, October:

| Closed interval | Distance | Quantity | Cost |
|---|---|---|---|
| Truck A, interval 1 | 612 000 m | 180 000 mL | 116 820 centavos |
| Truck A, interval 2 | 588 000 m | 170 000 mL | 110 330 centavos |
| Van B, interval 1 | 400 000 m | 40 000 mL | 23 960 centavos |
| Sum | 1 600 000 m | 390 000 mL | 251 110 centavos |

- Distance per unit: `1 600 000 ÷ 390 000 = 160/39 = 4.1026…`, shown as 4.10 km/L. Per vehicle: A `1 200 000 ÷ 350 000 = 24/7`, shown 3.43; B `400 000 ÷ 40 000 = 10`, shown 10.00. The average of the two vehicle figures would be 6.71 and is never used (BR-KPI-004).
- Fuel per 100 km: `390 000 × 100 ÷ 1 600 000 = 24.375`, shown as 24.38 L/100 km.
- Fuel cost per km: `251 110 × 1 000 ÷ 1 600 000 = 156.94375` centavos per km, shown as R$ 1.57/km.
- A tractor with one closed interval of 180 000 s (50 h), 600 000 mL and 359 400 centavos: `600 000 × 3 600 ÷ (180 000 × 1 000) = 12` L/h; `359 400 × 3 600 ÷ 180 000 = 7 188` centavos per hour, R$ 71.88/h.
- Total operating cost of Truck A in October: fuel 227 150 + maintenance 84 000 + tolls 12 640 + parking 3 000 = 326 790 centavos (R$ 3 267.90). Its observed window has readings 184 532 000 m and 185 782 000 m, so the distance is 1 250 000 m and the cost per km is `326 790 × 1 000 ÷ 1 250 000 = 261.432` centavos, shown as R$ 2.61/km. Had Truck A only one valid reading in October, the result would be `INSUFFICIENT_DATA` (`NO_DISTANCE_BASIS`).
- Availability of Truck A in October: 31 days are `31 × 86 400 = 2 678 400` s; it spent 2 days and 6 hours in maintenance, `194 400` s; `(2 678 400 − 194 400) ÷ 2 678 400 = 2 484 000 ÷ 2 678 400 = 115/124`, shown as 92.7 %.

### 10.6 Price comparison: comparability and methodology

Methodology `price-comparison-v1`. A comparison is made per reference source; the four sources of BR-SRC-001 are never merged, averaged or used as a fallback for one another inside one analysis.

The dashboard reads stored comparisons for the configured source (default
`OFFICIAL`) and the approved revision, using the reporting day and unit of
the expense and the selected asset. When multiple active records exist, the
latest one wins, breaking ties by ID. Each fueling contributes once. The
positive and negative sums and the share compared cover the entire selection.
Only readers with `fuel.fueling.read` can receive examples, capped at 50 and
further limited to fit the 64 KiB response budget. The same transaction as the expense freezes one record for each source.
It uses the unit's reporting day. No catalog match gives `PLACE_UNKNOWN`,
which counts as excluded without a station example. A historical purchase
with no snapshot cannot be reconstructed from today's prices.

The official candidate comes from the latest eligible published survey,
preferring a station price to the municipality's station-weighted mean
within the same week. A community projection must be available at the
fueling instant and respect moderation, removal and expiration. An announcement
must be active. A negotiated price requires an active agreement of that same
organization and station accepted by the fueling instant. Only explicit,
matching terms are comparable. A free-text offer or a promotion without a
shared identifier has no numeric difference. A corrected amount creates a
new analysis linked to the earlier one, keeping the original reference and
source revision. A replay cannot change either the expense or its four
snapshots. A partial capture aborts the transaction.

| Criterion | Rule | When it is not met |
|---|---|---|
| Fuel product | Same product code; different grades are different products | No candidate: `NO_REFERENCE` |
| Unit | Same unit as the fueling | `NO_REFERENCE` |
| Place | `SAME_STATION`: the fueling is linked to a catalog station and the reference is that station's price; or `SAME_MUNICIPALITY`: the reference is the figure of that station's municipality. The rule used is stored | Fueling with no catalog station or municipality: `PLACE_UNKNOWN` |
| Period | The reference was valid at the fueling instant: official survey → the survey week containing the reporting day, or the latest published week ending at most 14 days before it (default, range 7 to 28); community → projection not expired at that instant; announced → inside its validity; negotiated → table in force | `REFERENCE_STALE` |
| Coverage | The reference states how many observations or stations it represents; a municipal figure needs at least 3 stations (default, range 1 to 10) | `LOW_COVERAGE` |
| Payment form and offer conditions | The reference's condition equals the fueling's price condition, in the vocabulary of the public price model (`STANDARD`, `CASH`, `DEBIT`, `CREDIT`, `APP`, `LOYALTY`, `OTHER`); a promotional price compares only with a fueling under the same offer | `CONDITION_MISMATCH`; unknown on either side: `CONDITION_UNKNOWN` |
| Origin | Exactly one source, named in the analysis with its revision | One analysis per source |

Computation, when every criterion is met: `reference_cents = round_half_up(quantity_milli × reference_unit_price_milli ÷ 10 000)`; `difference_cents = paid_cents − reference_cents`; `difference_per_unit_milli = effective_unit_price_milli − reference_unit_price_milli`, where the effective unit price is the paid total divided by the quantity (BR-MONEY-006). The paid total is the authoritative amount (BR-MONEY-001) and is never recomputed.

Stored with every analysis: methodology identifier and version, place rule, maximum reference age, minimum coverage, rounding rule; the reference's source, source revision, place, period, condition, coverage and unit price; the fueling revision; the computed-at instant. A new methodology version, a changed parameter or an amended fueling produces a new analysis that names the one it supersedes; the old one stays readable (BR-TRUTH-004).

### 10.7 Price cases

**Case A — comparable reference.** A fueling of 150 litres of diesel S10 recorded at R$ 6.49 per litre, paid total R$ 973.50, price condition `STANDARD`, at a catalog station. The reference is the official survey figure for the same product in the same municipality, in the survey week of the fueling, with 8 stations surveyed, condition `STANDARD`: R$ 6.09 per litre. Every criterion of §10.6 is met.

- Recorded: `150 000 × 6 490 ÷ 10 000 = 97 350` centavos (150 × 6.49 = 973.50).
- Reference: `150 000 × 6 090 ÷ 10 000 = 91 350` centavos (150 × 6.09 = 913.50).
- Difference: `97 350 − 91 350 = 6 000` centavos (973.50 − 913.50 = 60.00), R$ 0.40 per litre.

The panel shows "Diferença de R$ 60,00 em relação à referência", with the source, municipality, survey week, condition, coverage and methodology version. This indicates a difference for review. It does not prove a loss, and it does not prove savings that could have been realised: the reference is a figure observed at other stations and moments, the vehicle may not have been able to buy at that price on its route or at that hour, the product or the payment term may not have been available elsewhere, and the recorded price may simply be correct for that station. Without an adequate reference the result is `INSUFFICIENT_DATA`, and no number is shown.

**Case B — reference not comparable.** The same fueling was paid by credit card at the station's card price (condition `CREDIT`). The only candidate reference is R$ 6.09 per litre for condition `CASH`. The payment condition differs, so the analysis is stored as `INSUFFICIENT_DATA` with the reason `CONDITION_MISMATCH`. No difference is computed, the fueling does not enter IND-016, and no finding is raised. The detail screen lists the candidate as "não comparável: condição de pagamento diferente", so that the reviewer sees why there is no figure.

### 10.8 Finding types

Thresholds are defaults with the range an organization may set (BR-FIND-010). Where the owning module already validates the same condition at entry ([fuelings](fuelings.md), [fleet](fleet.md), [documents](documents.md)), the finding uses that module's parameter value: there is one configuration, not two. Not built: the fiscal access key of FT-001, which no table keeps, and the speed that a company chooses for FT-002; the plausible rate of the meter (BR-METER-010) marks readings at 150 km/h on the server and on the phone, and FT-002 asks about what it marked.

| ID | Type and trigger | Inputs | Default threshold | Severity | Evidence shown | What it does not prove |
|---|---|---|---|---|---|---|
| FT-001 | Suspected duplicate fueling: two accepted, non-voided fuelings with different record identifiers for the same asset and product, with equal quantity and equal paid total inside the time window; or two fuelings linked to the same fiscal access key or the same file hash, except two products of one asset inside the time window: they are one stop that shares its receipt (BR-FUEL-001) | Fuelings (asset, product, instant, quantity, paid total, author, device); document links (access key, content hash) | Window 30 minutes (5 to 1 440) | `MEDIUM`; `HIGH` when the same access key or file supports both | Both records side by side, authors, devices, sync times, documents, trip | That a fueling was invented or paid twice. Two real fuelings can be identical, and one receipt can cover two assets when it is allocated |
| FT-002 | Incoherent meter reading: a reading lower than an earlier valid reading of the same meter with no recorded replacement; or usage between two readings that implies more than the plausible average speed; or hour-meter usage greater than the elapsed time | Readings (value, instant, source, author), meter replacements, trips | Any decrease; average speed above 150 km/h (80 to 200); hour-meter usage above elapsed time | `MEDIUM`; `HIGH` when it invalidates a closed consumption interval or an approved trip distance | The readings in sequence with source and author, the implied usage, the trips and fuelings that use them | Tampering. Typing mistakes, misread photos, swapped vehicles and an unregistered meter replacement are common |
| FT-003 | Volume incompatible with the tank: quantity above the usable capacity of the asset's tanks for that product plus the tolerance; or a product the tank does not accept | Fueling quantity and product; tank capacities and accepted products; previous fueling and distance since | 5 % above capacity (0 to 20 %) | `MEDIUM`; `HIGH` above 20 % over capacity or for an incompatible product | Quantity against capacity, registered tanks, receipt, previous fueling and distance | That fuel went elsewhere. The registered capacity may be wrong, an auxiliary tank may be unregistered, or one receipt may cover two vehicles |
| FT-004 | Consumption outside the asset's pattern: a closed interval whose distance per unit differs from the asset's baseline by more than the threshold, in either direction. Baseline: sum of distances ÷ sum of quantities of the previous closed intervals of the same asset and product | The interval tested; the previous 6 closed intervals (minimum 3, BR-KPI-016) | 20 % (10 to 50 %) | `MEDIUM`; `HIGH` beyond twice the threshold | Interval and baseline figures, the fuelings and readings of the interval, trips in the interval | Misuse of fuel. Load, route, idling, weather, tyre pressure and a fueling that was never recorded all change consumption |
| FT-005 | Document divergent from the record: a linked document whose conference result is `DIVERGENT`; or structured fiscal data that differ from the record beyond tolerance in amount, quantity, date, product or issuer; or allocations above the document total (`OVER_ALLOCATED`) | Conference and reconciliation status, fiscal items, allocations; record amount, quantity, day, product, supplier | Amount 1 centavo (BR-MONEY-005); quantity 1 % (0 to 5 %); date 1 day (0 to 7) | `LOW` for date only; `MEDIUM` for quantity, product or an amount difference up to 5 %; `HIGH` for an amount difference above 5 % or a different issuer | Record and document values side by side, the document link, allocations, extraction confidence | That the document is false or the record wrong. The wrong photo may be attached, the receipt may cover operations not yet allocated, extraction may have misread; fiscal authenticity is not assessed (BR-TRUTH-002) |
| FT-006 | Price above the reference: a price comparison with a comparable reference (§10.6) whose effective unit price exceeds the reference by more than the percentage threshold and whose difference reaches the minimum amount | The stored price comparison and its reference; the organization's chosen reference source | 5 % (1 to 30 %) and R$ 10.00 (R$ 0.00 to R$ 500.00) | `LOW` below 10 %; `MEDIUM` from 10 % to below 20 %; `HIGH` from 20 % | Recorded unit price and total, the reference with source, place, period, condition and coverage, methodology version, difference per unit and in total | A loss, an overpayment or savings that could have been realised (BR-KPI-014). The reference comes from other stations, moments or conditions |

A type is evaluated only when its inputs exist. A missing baseline, a missing capacity or a comparison in `INSUFFICIENT_DATA` raises nothing.

### 10.9 Worked examples for findings

- FT-001: two fuelings of one truck, diesel S10, 150 000 mL and 97 350 centavos each, at 13:42 and 13:55 of the same day, with different record identifiers. 13 minutes ≤ 30: one finding, `MEDIUM`. The same operation sent twice by the app is not a duplicate: it has one identifier and is absorbed by the acknowledgement (BR-OFFL-004).
- FT-002: readings of 185 000 000 m at 08:00 and 185 900 000 m at 12:00. Usage 900 000 m in 14 400 s; `900 000 × 3 600 = 3 240 000 000` is greater than `150 000 × 14 400 = 2 160 000 000`, so the average speed exceeds 150 km/h (it is 225 km/h): one finding, `MEDIUM`.
- FT-003: tank of 275 000 mL, fueling of 300 000 mL. Limit `275 000 × 105 ÷ 100 = 288 750` mL; 300 000 > 288 750: one finding. Excess over capacity `25 000 ÷ 275 000 = 9.09 %`, below 20 %: `MEDIUM`.
- FT-004: baseline of six intervals, 3 600 000 m and 1 050 000 mL (24/7, shown 3.43 km/L). Interval tested: 500 000 m and 200 000 mL (2.50 km/L). Ratio to baseline `(500 000 × 1 050 000) ÷ (200 000 × 3 600 000) = 35/48 = 0.7292`, a deviation of 27.08 %. Above 20 % and below 40 %: one finding, `MEDIUM`.
- FT-005: record of 150 000 mL and 97 350 centavos; fiscal item of 150 000 mL and 98 350 centavos. Difference 1 000 centavos, above 1 centavo; `1 000 ÷ 97 350 = 1.03 %`, up to 5 %: one finding, `MEDIUM`.
- FT-006: Case A of §10.7. `6 490 × 100 = 649 000` is greater than `6 090 × 105 = 639 450`, and 6 000 centavos ≥ 1 000: one finding. `649 000` is less than `6 090 × 110 = 669 900`: `LOW`. Its text reads "Preço registrado 6,57 % acima da referência; diferença de R$ 60,00. Revise as condições da compra." Case B raises nothing.

### 10.10 Export formats and file contents

| Format | Used for | Writer | Notes |
|---|---|---|---|
| CSV | Lists, indicator tables, audit list, error-free machine reading | Standard library, as the existing CSV writers do | UTF-8 with byte-order mark, comma separator, header with stable column names; BR-RPT-006, BR-RPT-008; delivered with its manifest in a ZIP package (`application/zip`, `<list>.csv` + `manifest.json`, EMP-RPT-002). The two accounting tables stay one bare `text/csv`, because the accounting connector reads them, and their job answers the manifest |
| Spreadsheet (XLSX) | The same lists for people who work in spreadsheets | Proposed: a minimal in-repository writer on the standard ZIP and XML packages (one data sheet and one "Sobre este relatório" sheet, strings and numbers only, no formulas, macros or external links), mirroring decision D06 for reading; confirmed or replaced by the recorded review in EMP-RPT-002 (CX-10) EMP-RPT-002 did not admit it (no reviewed writer); the kinds stay `EXPORT_FORMAT_UNAVAILABLE`. | Text cells typed as strings |
| PDF | Trip logbook, fueling statement, period summary | In-repository Go writer with bundled fonts and a QR encoder. See [PDF issuance and verification](#pdf-issuance-and-verification) | A4, private delivery, page proofs and an independent public verification page |
| ZIP | Full export and multi-file exports | Standard library | `manifest.json` with file, row count and SHA-256 per category |

Full export categories: organization and structure; employees, memberships and role assignments; assets, meters and readings; missions, trips and logbook events; track summaries (raw fixes only while retained); fuelings and consumption intervals; documents (metadata, and files on request); expenses, allocations, payables and payments; budgets; maintenance; internal stock; findings and price comparisons; audit events; notification history. Never included: credentials, activation and voucher codes, key hashes, integration secrets, platform-internal records, and anything of another organization.

### 10.11 Error codes

Shared codes are in [09-architecture](../architecture.md) §6. Added here:

| Code | HTTP | Meaning |
|---|---|---|
| `EXPORT_TOO_LARGE` | 422 | The export exceeds a row, size or time ceiling; narrow the filter |
| `EXPORT_QUEUE_FULL` | 429 | The requester already has the maximum number of open jobs |
| `EXPORT_NOT_READY` | 409 | Download asked for a job that is not `READY` |
| `EXPORT_EXPIRED` | 410 | The file was deleted at expiry |
| `EXPORT_FORMAT_UNAVAILABLE` | 422 | The format is not admitted or not enabled |
| `EXPORT_CANCELLED` | — | Recorded on a job cancelled by its requester |
| `FINDING_CLOSED` | 409 | A command targeted a finding in a terminal state |

`INSUFFICIENT_DATA` is a result with a reason (§10.4), not an error: the request succeeds.

EMP-RPT-001 records `EXPORT_RIGHTS_LOST` and `EXPORT_ATTEMPTS_EXHAUSTED` as job
failure codes (no HTTP status; read on the job). F3 delivers files through a
base64 JSON capability exchange with a 16 MiB ceiling.

### Vehicle cost scenarios

**Indicadores, manutenção e estoque → Manter, comprar ou alugar** requires
`kpi.dashboard.read` and `fleet.asset.read`. Two independently editable
scenarios share a month count and projected distance per month. Operators
may select two fleet vehicles or enter assumptions for a replacement.
The reference for each selected vehicle is the approved IND-009 rate on
the validated odometer window. A short sample is labelled. Missing coverage
leaves the estimate blank. IND-008 shows booked spend separately. Neither
the booked total nor its individual expense components are added to the
projected costs. For a lease, enter the part of the operating rate already covered by
the agreement. That portion cannot exceed the entered operating rate. It
is subtracted once, with the excluded amount shown beside the simulation.

Operating cost equals projected kilometres times the entered centavos per
km. Add current resale value less the ending residual to keep a vehicle,
purchase price less ending residual for an acquisition, or monthly rent
times months for a lease. These are mutually exclusive. The difference
between initial and residual value already represents depreciation over
the term. Totals use integer cents, with rounding only on monthly and
per-kilometre displays. No interest or inflation is assumed. The comparison
is transient and posts no transactions, budgets or valuations.

## 11. Screens

| ID | Surface | Objective | Actor | Data | Actions | Rules and permissions | Validations and states |
|---|---|---|---|---|---|---|---|
| SCR-KPI-01 | PANEL | See the state of the fleet for a period | `kpi.dashboard.read` | Spend, volume, consumption, cost per km and hour, operating cost, maintenance, availability, pending items, series over periods | Choose period and scope, switch "inclui pendentes", open a figure, export | BR-KPI-001, 002, 007, 011 | Insufficient data shown as text with the reason, never as 0. Empty: "Ainda não há registros aprovados neste período", with the pending count. Scope label always visible. |
| SCR-KPI-02 | PANEL | Break a figure down by a dimension | `kpi.dashboard.read` | One indicator by unit, cost centre, driver, vehicle, trip or supplier, with sample size | Sort, filter, change dimension, open a row, export | BR-KPI-004, 006, 010, 016 | Dimensions that do not apply are not offered (§10.3). Rows below the minimum sample labelled "amostra pequena". |
| SCR-KPI-03 | PANEL | Understand how a figure was computed | `kpi.dashboard.read`, plus the record type's read permission to list records | Formula, numerator, denominator, method version, counts included, excluded and pending, revisions, records | Open a record, compare revisions | BR-KPI-007, 008 | Superseded revisions marked. Records the member cannot read are counted, not listed. |
| SCR-KPI-04 | PANEL | See a price comparison and its reference | `kpi.dashboard.read`, `fuel.fueling.read` | Recorded price and total, reference with source, place, period, condition, coverage, methodology version, difference, candidates not comparable with the reason | Open the fueling, open the finding | BR-KPI-012, 013, 014; BR-SRC-001 | No figure when insufficient; the reason is shown. Reference age shown (BR-TRUTH-006). |
| SCR-FIND-01 | PANEL | Work the queue of findings | `find.finding.read` | Findings by state, type, severity, age, responsible member, subject | Filter, take, assign, open | BR-FIND-004, 005, 009 | Empty: "Nenhum achado em aberto". Colour is never the only severity cue. Own records cannot be taken (BR-FIND-007). |
| SCR-FIND-02 | PANEL | Review one finding and decide | `find.finding.resolve` to act; `find.finding.read` to see | Evidence side by side, threshold and method, what the type does not prove, history, linked records | Take, release, decide with justification, choose follow-up, dismiss | BR-FIND-001, 002, 006, 007, 008 | Justification required. Conflict: "já decidido por outra pessoa". Links to records follow the member's permissions. |
| SCR-FIND-03 | PANEL | Configure detection and reprocess | `org.settings.manage` | Types with thresholds and ranges, reference source, runs with counts | Enable, change threshold, start a reprocessing | BR-FIND-010, 011 | Out-of-range values refused with the range shown. A run in progress disables a second one. |
| SCR-RPT-01 | PANEL | Export the current list or table | `rpt.export.run` and the list's read permission | Format, columns, filters in effect, estimated rows | Create the job, download when ready | BR-RPT-001, 002, 003, 006 | Progress by polling. Sensitive columns absent without their permission, with a note. Errors: queue full, too large, format unavailable. |
| SCR-RPT-02 | PANEL | Follow own exports | `rpt.export.run` | Jobs with kind, state, rows, size, expiry | Download, cancel while queued, request again | BR-RPT-004, 005, 009 | Expired jobs listed without a download. Empty: "Você ainda não gerou exportações". |
| SCR-RPT-03 | PANEL | Generate and schedule reports | `rpt.export.run` | Report catalogue, parameters, schedules with cadence, recipients and last run | Generate, schedule, pause, remove | BR-RPT-011, 014, 015 | Paused schedules show the reason. Recipients who lack the right are flagged before saving. |
| SCR-RPT-04 | PANEL | Export all organization data | `rpt.export.run`, `audit.event.read` and `org.settings.manage`, organization scope | Categories, exclusions, previous exports | Confirm with fresh authentication, download package | BR-RPT-012, BR-AUTH-010 | States that owners are notified and files expire. Document metadata only. |
| SCR-RPT-05 | PANEL | Consult the audit trail | `audit.event.read` | Events with the name of who acted, or that the system or the platform did, delegation, action, target reference, time, reason | Filter, open an event, follow the target, export | BR-RPT-013; BR-AUD-004, 005, 006 | Empty state explains what is recorded. No content is shown. The sensitive-access view SCR-PRIV-06 is a preset filter of this screen. |

## 12. Acceptance, dependencies, risks, phase and microtasks

Acceptance criteria:

1. The registry answers, for every indicator of §10.1, its formula, inputs, unit, inclusion criteria, missing-data behaviour, update class, source and limits, with a method version.
2. With the fixture of §10.5 the group distance per unit is 160/39 (shown 4.10) and never 6.71; every other figure of §10.5 is reproduced exactly.
3. A ratio with a zero denominator or a missing input returns `INSUFFICIENT_DATA` with its reason in the API, the panel, CSV, spreadsheet and PDF; no surface shows 0.
4. Dashboards count approved records by default; with pending records included the figure carries "inclui pendentes" and the pending part is separate.
5. Amending an approved fueling produces a new snapshot revision; the previous revision remains readable and marked superseded.
6. Case A of §10.7 yields exactly 6 000 centavos and no wording of loss or savings; Case B yields `INSUFFICIENT_DATA` with `CONDITION_MISMATCH` and no finding.
7. A stored price comparison keeps its reference after the public price is revised.
8. Each example of §10.9 raises exactly one finding with the stated severity; running detection again creates no second finding.
9. A finding cannot reach a decided state without a justification; the record's author is refused with `SELF_APPROVAL`; the second of two concurrent decisions receives `CONFLICT`.
10. Deciding a finding changes no fueling, expense, reading, payment or person.
11. A reprocessing run supersedes unsupported findings that are not decided, leaves decided ones unchanged with a note, and is named on each affected finding.
12. An export job, its file and its capability of organization A are not found by a member of organization B; a capability fails after 5 minutes, for another member and for another job; after expiry the file no longer exists.
13. A job whose requester's membership ended before the worker started ends `FAILED` and writes no file.
14. A text value beginning with `=` is exported as text in CSV and in the spreadsheet, and opening the file runs no formula.
15. The full export has a manifest whose row counts and hashes match its files, contains no secret, requires fresh authentication, writes an audit event and notifies every owner.
16. The audit viewer lists only events in the caller's scope and never shows document content, coordinates or credentials.

Dependencies: [fuelings](fuelings.md) (fuelings, intervals, price reference capture), [expenses-finance](expenses-finance.md) (expenses, categories, review), [fleet](fleet.md) (readings, availability, tanks), [maintenance](maintenance.md), [documents](documents.md), [trips](trips.md), [10-offline-sync](../offline-sync.md) (review queue), [07-permissions](../permissions.md), [09-architecture](../architecture.md) §7 to §9, [11-privacy-security](../privacy-security.md); decisions EDR-011, EDR-013, EDR-030 and conflict CX-10.

Risks: figures read as verdicts about people (wording rules, sample sizes, no rankings); findings ignored when too many are raised (bounded thresholds, severity, false-positive counts feeding threshold review); references rarely comparable while fuelings lack a price condition (the share compared is always shown); read models drifting from facts (nightly rebuild and revision checks); exports as a path for data to leave (permission repeat, audit, expiry, owner notification); a PDF or spreadsheet library admitted without review (BR-RPT-011); recalculation load after bulk amendments (keyed, batched jobs on a dedicated dispatcher).

Phase: F3 for the export infrastructure and list exports, because every operational list needs a way out before indicators exist and other modules build on the job (14-roadmap §2). F6 (`EMP-KPI-001..006`, `EMP-FIND-001..005`, `EMP-RPT-003..006`, `EMP-REL-007`, `EMP-REL-010`, recorded in [EDR-375..385](../decisions.md)) for indicators, price comparison, findings, PDF and scheduled reports, the full export and the audit viewer: they need approved fuelings, consumption intervals, expenses, readings, documents and maintenance. Announced and negotiated reference sources follow F7.

Microtasks: EMP-KPI-001 to EMP-KPI-006, EMP-FIND-001 to EMP-FIND-005, EMP-RPT-001 to EMP-RPT-006 (F3 + F6 local/integration implemented).
