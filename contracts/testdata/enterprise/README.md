# Enterprise domain vectors

## Authorization catalog v1

EMP-AUTH-001 checks all 84 rows × 13 roles = 1,092 cells of
authorization-catalog-v1.psv. This oracle was pinned from 07-permissions
§§7.1–7.3 before implementation, independently of the compiled source rows.
The consumer checks exact header/row count, unique keys, known role/key
lookups, coverage and complete sorted requirements; no cell is skipped.

O means assigned-scope coverage; S means own records and assigned assets;
dash means denied. A colon introduces additional comma-separated matrix
restrictions. Every positive cell also retains ACTIVE_MEMBERSHIP,
LIVE_SCOPED_ASSIGNMENT, ORGANIZATION_AND_PLAN and RECORD_RULES. Footnotes
preserve admin's OWNER exclusion, driver own trips, auditor recorded tracks
and fleet-side agreements. Station descriptors require live station
authority; station/fleet agreement sides stay separate.

The registry has 84 literal keys, including stock.reconcile as its only
two-segment compatibility exception. The matrix covers 61; the other 23
are registered and denied for every role. No manage/read inheritance,
wildcard, subscription role or station permission is inferred. Proposed
module mappings do not add grants without a new matrix/catalog version.

These cases test static source descriptors. Actual scoped memberships,
assignments, last-owner locking, fresh authentication, record rules and the
complete router suite remain AUTH-002/003/009 work. No runtime permission,
database/provider activation, native or cross-client acceptance is claimed.

```sh
(cd backend && go test -race ./internal/modules/orgaccess/domain -count=1)
```

## Authorization catalog v2

EMP-ORG-004 preserves v1 as historical evidence and pins the explicit
[version 2 oracle](authorization-catalog-v2.psv). Only OWNER and ADMIN gain
ORG coverage for org.legal_entity.manage, following EDR-037 and the
module's recommended mapping. The other 1,090 cells are unchanged. The
registry still contains 84 keys; 62 have matrix coverage and 22 remain
unassigned. Roles and additional restrictions retain their version 1 values.
The regression compares both independent files and requires exactly those
two amendments; this declaration permission conveys no verification or
station authority. Current membership, proof, capability and record checks
remain mandatory at runtime.

## Authorization catalog v5

The reservation and checklist amendment (EDR-190/191) keeps v1–v4 as
historical evidence and pins the [version 5 oracle](authorization-catalog-v5.psv):
the v4 shape (85 keys × 13 roles = 1,105 cells, same row order) with exactly
eleven cells changed from dash to O. fleet.reservation.manage takes the
fleet.asset.assign column (OWNER, ADMIN, FLEET_MANAGER, SUPERVISOR);
check.template.manage the maint.workorder.manage column (OWNER, ADMIN,
FLEET_MANAGER); check.incident.manage OWNER, ADMIN, FLEET_MANAGER and
SUPERVISOR. No restriction is added; AUDITOR and the station/data roles gain
nothing; 18 keys stay unassigned. The regression compares both files, the
compiled source and the v1 retention test; consumers (route inventory, HTTP
matrix, export gating) read v5. Granting a key routes nothing.

```sh
(cd backend && go test -race ./internal/modules/orgaccess/domain -count=1)
```

## Authorization catalog v10

The auditor amendment (EDR-455) keeps every earlier file as historical evidence
and pins the [version 10 oracle](authorization-catalog-v10.psv): the v9 shape and
row order with exactly eleven cells of the AUDITOR column changed from O to dash.
AUDITOR keeps audit.event.read and org.ownership.respond. The regression compares
both files and the compiled source; consumers (route inventory, HTTP matrix,
export gating) read v10.

## Authorization catalog v11

The [version 11 oracle](authorization-catalog-v11.psv) preserves the v10 rows
and appends fiscal.ledger.manage for a total of 86 permissions. OWNER, ADMIN and
FINANCE receive organization-wide access to the Fiscal beta ledger, monthly
reports and drafts. The existing subs.plan.manage permission keeps test checkout
exclusive to OWNER. No role may authorize or transmit a tax document in this beta.
The current route inventory, HTTP permission matrix and export checks use v11.

## Identity lifecycle v1

EMP-IDN-001 executes all 29 rows of identity-lifecycle-v1.psv in Go. The
oracle comes from the employee, membership and device graphs in the identity
specification before implementation: all 9 employee, 16 membership and 4
device state pairs. The consumer checks header, count, unique consistent
IDs, known entity/states and expected outcomes without skips.

These synthetic identity/lifecycle cases assume positive server-resolved
conditions. Complementary tests deny missing admission/confirmation/roles,
inactive or mismatched employees, unsafe ownership/handover facts, mixed
access models, absent proof, exceeded device limits, foreign scopes and
stale/exhausted revisions. Rehire never reopens ENDED; automatic employee
return never lifts managerial suspension; revoked device classes persist.
Tests also cover immutable sharing and nested formatting/JSON/slog redaction.

The pure core stores no person record, descriptive employee data, licence
contents, credential material or permission. Reference construction does
not prove an existing account/device, issue a session or enroll a real
installation. Temporal periods, concurrent uniqueness, owner locking and
atomic access effects remain persistence/application obligations. No native
or cross-client acceptance is claimed.

```sh
(cd backend && go test -race ./internal/modules/membership/domain -count=1)
```

## Exact-value vectors v1

EMP-PLAT-009 executes all 112 rows of exact-values-v1.psv in Go and Kotlin.
Each consumer checks the header, row count, unique IDs, known operations and
the complete expected output map. There are no language-specific skips.

The synthetic oracle follows BR-MONEY-001/003/004/005/006/007/010/011,
VAL-08 and VAL-09 and the existing financial-v1 bounds. Expected results
were recorded before implementation; they are not generated from either
implementation. Existing premium/driver fixtures remain unchanged.

The four columns are id, operation, args and expected, separated by a
literal vertical bar. Argument/result fields use semicolon-separated
key=value pairs; allocation lines use order:weight. The question mark is
fixture-only notation for absence, never a monetary zero. Spaces in parser
inputs are intentional. All identifiers and source text are synthetic.

The parser operations accept canonical unsigned integer text only.
Centavos allow 0..10^12; quantity allows 1..10^9 milli-units; recorded unit
price allows 1..10^6 milli-BRL. Signs, leading zeros, whitespace, exponent,
fraction, Unicode digits and overflowing values are refused.

RECONCILE uses canonical L/M3, existing integer representations and
nullable facts. Expected cents are half-up(quantity * price / 10000).
The explicitly supplied paid and discount facts produce a widened gross
sum (up to 2*10^12); a difference above one cent flags a warning while
preserving paid. Missing paid/quantity/discount/price stays unknown. A
missing price additionally yields a labelled exact rational milli-BRL
price from paid/quantity, rather than a manufactured recorded price.
Known expected/derived values remain calculable when an independent fact
is absent. Difference/warning remains absent until gross and expected are known.
An unknown discount therefore skips the arithmetic check (vector
missing-discount). A fueling command whose receipt states no discount must
pass an explicit zero; BR-FUEL-002's "Paid R$ 221.00 with no discount" warning
depends on that mapping, which the EMP-FUEL command owns.

Source-price text is preserved verbatim as metadata. The helper does not
interpret, truncate or round original decimal text, and does not claim
that source extraction/normalization has been implemented. DOC/FUEL owns
that conversion and record acceptance. This consistency check uses the
explicitly supplied milli-BRL value, as specified by BR-MONEY-005.

ALLOCATE uses largest fractional remainder, with ascending explicit line
order for ties. Output is canonical by order and sums exactly to source.
Weights and their sums use widened exact intermediates; a weight sum may
exceed int64. Missing basis is unknown; a known zero source with positive
basis produces known zeros. Duplicate/negative orders, negative weights,
over-bound source and more than the existing 1,000-item budget are refused.
The personal driver allocator retains its ID-based tie rule.

Run from the repository root:

```sh
(cd backend && go test -race ./internal/modules/orgvalue/domain -count=1)
./gradlew :domain:test --tests 'com.anpfuel.domain.enterprise.EnterpriseValuesTest' --offline --no-daemon
```

These are pure domain vectors. They activate no route, payment, fueling,
document persistence or client feature and require no database or provider.

## Operation-time vectors v1

EMP-PLAT-015 executes all 99 rows of time-v1.psv in Go orgtime/domain and
Kotlin EnterpriseTimeTest, checking the same complete output maps, header,
row count, unique IDs and known operations without language skips. The
synthetic oracle was recorded before implementation from BR-TIME-001/002/
003/004/006 and the clock case in VAL-23. The format is the same four-column
PSV; question mark means absent unit or default skew limit, not zero.

INSTANT accepts the shared bounded RFC3339 profile: years 0001–9999 both
before and after UTC normalization, seconds 00–59, at most nine fractional
digits, uppercase T/Z and Z or numeric minute offsets through ±18:00.
Unknown -00:00, leap seconds, calendar rollover, whitespace and excess
precision fail. Canonical output uses Z and trims trailing fractional zeros.

RECORD keeps the declared instant, trusted receipt, entry zone and declared
integral-second device offset (±18h) separately. Entry/reporting zones do
not reinterpret the instant or silently correct a mismatched device offset.
UTC and valid slash-separated IANA names/aliases are accepted; Local,
abbreviations, single-segment names, raw offsets, path/posix/right/SystemV
names and unknown zones fail. Go applies this profile in kernel.LoadTimeZone,
which organizations share, so a stored organization zone always reports.
The optional unit overrides organization reporting; a supplied invalid unit
does not fall back. Both context zones must be valid. Persist the resulting
day, zone and unit/organization source with the operation. The trip vector
uses its start instant. Historical snapshots survive later context changes.

PERIOD includes start and excludes end, rejecting empty/reversed ranges.
Authority uses server receipt, even when the declared time is earlier.
A server receipt equal to the minimum instant 0001-01-01T00:00:00Z is
refused in RECORD and SKEW: it is Go's unset time value and must never
pass as an authority time. Device samples may still be that instant.
SKEW compares a sync device clock sample to its server receipt sample,
not a historical operation. Signed difference is seconds + nonnegative
nanos (−0.1s is −1s + 900000000ns). CLOCK_SKEW applies strictly above
the nonnegative seconds limit, default 300; zero is a valid explicit limit.
The estimate includes possible transit delay and changes neither time.
Extreme-year cases guard against Go Duration saturation/nanosecond overflow.

Run from the repository root (existing JDK17/Android SDK environment):

```sh
(cd backend && go test -race ./internal/modules/orgtime/domain -count=1)
./gradlew :domain:test --tests 'com.anpfuel.domain.enterprise.EnterpriseTimeTest' --offline --no-daemon
```

Vectors cover Brazil/local-midnight boundaries, New York gaps and repeated
hours, the Apia skipped day, historical Brazilian DST, quarter-hour zones,
invalid contexts, nanosecond edges and offset/clock bounds. They map
instants to local days only; no operation converts a local time to an
instant, so gaps and repeated hours need no policy yet. A future builder of
local boundaries must define one with Go/JVM vectors first. This certifies
these vectors on the recorded Go/JVM providers, not every IANA database or
native Android device. No sync route, receipt retention or live feature is
activated; owners still provide trusted clock/context and review wiring.

## Organization lifecycle v1

EMP-ORG-001 executes all 111 rows of organization-lifecycle-v1.psv in Go
organization/domain. This is a backend domain oracle, not client parity or
runtime acceptance. Expected maps were recorded from BR-ORG-001/002/004/
025/027/037 and the organization state graph before implementation.
Consumers check the header/count/unique IDs, known operation and complete
output map; no case is skipped. The four-column PSV format is unchanged.

The 25 from/to pairs cover all five states. All 32 activation combinations
cover name, valid IANA zone, active unit, active owner and terms.
Other rows pin registered reasons, malformed kinds/zones/states, descriptive
tags/name, stale/exhausted revisions, archive blockers and unknown/pending/
cancelled/elapsed closure conditions. Kind tags are sorted/deduplicated as
a set, without manufacturing OTHER for absence. Name/zone text is retained;
spaces and invisible format characters are examined only for name presence.
The display name is free text bounded at 120 code points without control or
bidirectional override characters (BR-PRIV-007, BR-ORG-005). Zones follow
the shared operation-time profile: GMT, EST, Japan, Factory, localtime,
posixrules and SystemV/ names fail even when the host resolves them, and
Etc/ and slash-separated aliases are accepted.

All transition conditions are server-resolved facts, never client authority.
CLOSED cannot leave even through a self-edge. No clock, scheduler, owner/unit
write, grant, audit, repository or physical closure occurs. Rehydrate is a
trusted-storage constructor and cannot serve as a client command decoder.
Fresh-ID uniqueness and cross-record truth remain owning-command/DB work.

```sh
(cd backend && go test -race ./internal/modules/organization/domain -count=1)
```

## Amendment kernel v1

EMP-PLAT-016 executes all 193 rows of
[amendment-v1.psv](amendment/amendment-v1.psv) (DECIDE 165, RESOLVE 28) in Go.
The [oracle README](amendment/README.md) fixes the grammar, defaults, decision
order and outputs. It is server-side only: no client mirror exists; any future
client must consume the same file.

```sh
(cd backend && go test -race ./internal/modules/orgamend/domain -count=1)
```

## Expense vectors v1

EMP-EXP-001 executes all 222 rows of
[expense/expense-v1.psv](expense/expense-v1.psv) in Go and Kotlin (ENUM 40,
AMOUNTS 36, CATEGORY 24, PERIOD 17, EXPENSE 57, TOTALS 48). The oracle pins
cost-origin kinds and refused settlement kinds, exact paid/company amounts
without a false zero, the category key profile, competence reporting days
and approved-versus-pending totals. See [expense/README.md](expense/README.md).
No persistence, review, settlement or runtime acceptance is claimed.

```sh
(cd backend && go test -race ./internal/modules/expense/domain -count=1)
```

## Expense submit vectors v1

EMP-EXP-002 pins the exact `expense.submit` operation of the Android
producer in [expense/expense-submit-v1.psv](expense/expense-submit-v1.psv):
40 rows (OK 7, MALFORMED 28, UNSUPPORTED 4, PROTOCOL 1) built and decoded by
Kotlin `ExpenseOperations` and parsed by the Go intake codec. See
[expense/README.md](expense/README.md). Persistence, authority and the
fueling projection are proven on real PostGIS, not by the rows.

## Document vectors v1

EMP-DOC-001 executes all 251 rows of
[document/document-v1.psv](document/document-v1.psv) in Go and Kotlin (ENUM 64,
ALLOWED 29, SCENARIO 146, REPLACE 12): six independent status dimensions,
original identity and replacement, same-organization links and exact
allocations with derived reconciliation. See
[document/README.md](document/README.md). No persistence, upload, fiscal
consultation or runtime acceptance is claimed.

```sh
(cd backend && go test -race ./internal/modules/document/domain -count=1)
```

## Budget vectors v1

EMP-BUDG-001 executes all 261 rows of
[budget/budget-v1.psv](budget/budget-v1.psv) in Go (ENUM 24, LINE 44,
CAPACITY 94, RESERVE 40, POST 35, SEQUENCE 24). The oracle pins closed
dimensions and hold states, required exact limits, exact dimension and
period matching, capacity derived from approved consumption and active
holds, claimed-available comparison, reservation and posting decisions and
serialized hold sequences including VAL-14. See
[budget/README.md](budget/README.md). It is server-side only: no client
mirror exists; any future client must consume the same file. No
persistence, concurrency proof, overrun policy or runtime acceptance is
claimed.

```sh
(cd backend && go test -race ./internal/modules/budget/domain -count=1)
```

## Payables vectors v1

EMP-FIN-001 executes all 275 rows of
[payable/payable-v1.psv](payable/payable-v1.psv) in Go (ENUM 27,
SETTLEMENT 25, PAYABLE 183, LEDGER 40). The oracle pins supplier,
reimbursement and card statement obligations from approved expenses, exact
line and settlement amounts, the derived settlement state, cancellation and
separate cost and settlement views in which obligations and payments never
become a cost. It is server-side only: no client mirror exists; any future
client must consume the same file. See [payable/README.md](payable/README.md).

```sh
(cd backend && go test -race ./internal/modules/expense/domain/payable -count=1)
```

## Fiscal structure vectors v1

EMP-DOC-006 executes all 307 rows of [fiscal/fiscal-v1.psv](fiscal/fiscal-v1.psv)
(KEY 64, QR 110, XML 111, COMPARE 13, FEED 9) in Go; the 189 key, QR and
comparison rows also run in Kotlin, while the XML rows are server-only
(EDR-159). Results are STRUCTURE_OK, STRUCTURE_INVALID or UNSUPPORTED and never
a fiscal authorization. See [fiscal/README.md](fiscal/README.md).

```sh
(cd backend && go test -race ./internal/modules/document/domain/fiscal -count=1)
```

## Trip vectors v1

EMP-TRIP-001 executes all 207 rows of [trip/trip-v1.psv](trip/trip-v1.psv) in
Go and Kotlin (ENUM 49, TRANSITION 40, STANDING 14, START 57, FINISH 47). The
oracle pins the closed operational, command and review vocabularies, the C1
transition table (pause, resume and cancel refused as unsupported), the
eligible start context with its ordered missing list, the start reporting
day, the operational completion by the starting member and meter usage that
is never invented. See [trip/README.md](trip/README.md). No persistence,
intake, authority, review decision or runtime acceptance is claimed.

```sh
(cd backend && go test -race ./internal/modules/trip/domain -count=1)
```

## Trip time-crossing vectors v1

EMP-TRIP-017 executes all 66 rows of
[trip/trip-time-v1.psv](trip/trip-time-v1.psv) in Go and Kotlin (CLOCK 12,
CROSSING 17, ELAPSED 37). The oracle pins the device run-clock profile, the
start reporting day kept across midnight and zones with an informational end
day, separate entry-zone and offset changes, and elapsed time derived only
from instants, confirmed by a monotonic witness or flagged as a gap. No
paid-hours, time-clock, persistence or runtime acceptance is claimed.

## Checklist template vectors v1

EMP-CHECK-001 executes all 127 rows of
[checklist/checklist-v1.psv](checklist/checklist-v1.psv) in Go and Kotlin
(TEMPLATE 40, POLICY 11, EVALUATE 38, RESOLVE 22, POLICY_AT 16). The oracle
pins the bounded immutable template definition (a critical item is never
optional), the critical-item policy values, the answer check with its fixed
error order (`INVALID`, `ANSWER_NOT_ALLOWED`, `PHOTO_REQUIRED`, `INCOMPLETE`)
and the computed outcome with the WARN acknowledgement, the asset → category
→ organization default resolution and the policy in force at an instant. See
[checklist/README.md](checklist/README.md). No run, intake or runtime
acceptance is claimed; EMP-CHECK-002 consumes the rule.

```sh
(cd backend && go test -race ./internal/modules/maintenance/domain/checklist -count=1)
```

## Tracking session vectors v1

EMP-GPS-001 executes all 359 rows of
[tracking/session-v1.psv](tracking/session-v1.psv) in Go and Kotlin (ENUM 64,
OPEN 55, START 53, RESUME 30, SUSPEND 23, INTERRUPT 28, REDUCE 13, END 23,
FOLLOW 22, COLLECT 22, QUALITY 26). The oracle pins the closed session
vocabularies, the trip-bound opening, the explicit start and resume with the
device permission stated, typed suspension, interruption, reduction and end
causes, the trip-follow rule, collection, recorded history and periods, and
the track quality classification. Synthetic only; no coordinates, runtime
collection, persistence or device acceptance is claimed. See
[tracking/README.md](tracking/README.md).

```sh
(cd backend && go test -race ./internal/modules/tracking/domain -count=1)
```
