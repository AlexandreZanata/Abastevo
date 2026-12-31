# Imports, notifications and integrations

## 1. Purpose

Bring authorized organization data into existing workflows and deliver scoped outcomes without creating parallel business rules or mandatory external providers.

## 2. Scope

The panel previews and applies employee and asset sheets (B-BR-EMP-695..698), imports the fuelings from before the company used Abastevo (B-BR-EMP-830..839) and shows in-app notices. Later imports use existing fueling, meter and expense rules. External email, push, telematics, fiscal retrieval, extraction and accounting connections require their own decision, reviewed dependency and activation.

## 3. Entities and ownership

An employee or asset import has no record of its own: the created employee or asset and its audit event are the record (EDR-417). Imported fuelings are different: they are statements of the company about the past, so a batch, its accepted lines and its reversal are append-only facts of their own (EDR-448). They are never fuelings, readings or expenses. The sheet is not stored, only its fingerprint. The organization owns notification preference, inbox event and integration connection. Secrets stay in the approved protected store and only safe references appear in records. A connection has no authority outside its assigned organization and purpose.

## 4. Business rules

- **BR-IMPORT-001 — Preview precedes apply.** Validate mapped rows and require explicit authorized confirmation. Applying uses the owning command and records each result.
- **BR-NOTIF-001 — Current scoped recipient.** Preferences, current membership and event scope decide delivery. Duplicate events do not create repeated effects.
- **BR-INTEG-001 — Reviewed boundary.** Each integration records permitted data, purpose, provider, secret scope, budget and fallback before activation.
- **BR-INTEG-002 — No secret payloads.** Logs, notification text and retry evidence carry bounded references under BR-PRIV-008.

## 5. Use cases

**UC-IMPORT-01 — Preview and apply.** A permitted member uploads a bounded admitted file, maps columns and reviews valid rows and errors. Confirmation rechecks current scope and applies each eligible row through its owning workflow. Retry preserves accepted row identities.

**UC-IMPORT-02 — Bring past fuelings.** A member whose `import.batch.run` covers the company pastes or opens a sheet. The server judges the lines against the vehicles, the closed months and everything already recorded, and names each problem by line. The confirmation carries the proof of that preview and stores the accepted lines as one batch. The member answers for it. The company can undo the whole batch once, with a reason (BUC-EMP-414..416).

**UC-NOTIF-01 — Dispatch a notice.** A scoped accepted event identifies eligible recipients. The worker checks preferences and current authority, stores one inbox outcome and uses only enabled approved channels. A failed external send leaves the in-app path available.

**UC-INTEG-01 — Configure a connection.** An authorized member selects an admitted adapter and scope. Secret material is entered through its protected path. Health reports expose safe status. Disabling stops new work without deleting prior facts.

## 6. States and transitions

An import on the panel is read, mapped, validated, confirmed, applying and finished, all in the page. Failure and cancellation keep each row's result. A batch of past fuelings is stored whole (`APPLIED`) or not at all, and undone whole (`REVERTED`). Reversal uses the owning correction path and never deletes approved history. Notifications are pending, delivered, failed or suppressed. Connections are configured, active, degraded or disabled. [The state catalog](../state-model.md) is canonical.

## 7. Roles and permissions

Use [import, notification and connection permissions](../permissions.md). Import confirmation needs the target workflow's create authority. Viewing a preview never grants the authority to apply it. Each report link rechecks the recipient's current resource permission. Platform support requires the approved scope.

## 8. Offline, concurrency, idempotency and corrections

Apply and provider setup require the server. Imported data obeys the same revision, money and scope rules as entered data. Each row and delivery has stable identity. Partial failure records exact outcomes. A batch of past fuelings has one operation identity: a retry answers the stored batch, and a company that changed after the preview refuses the confirmation. Retry is bounded for provider work, preserves idempotency and never silently discards durable accepted facts.

## 9. Events, notifications and integrations

The panel drives an import row by row. Existing PostgreSQL jobs drive delivery and health work. Adapters use typed ports and reviewed allowlists. Manual entry, CSV export and in-app notification remain useful when an optional integration is disabled. No new broker or service is implied.

## 10. Data, formulas and examples

Import values use explicit mapping, units and time zones. Unknown input remains an error or review result. An error report carries authorized row number and safe reason. Notification links contain no document bytes or activation secret. Each provider has recorded limits and costs before enablement, with no guessed production capacity.

## 11. Screens

| ID | Surface | Objective | Actor | Data and actions | Validation |
|---|---|---|---|---|---|
| SCR-IMPORT-01 | PANEL | Preview and confirm mapped rows | Permitted importer | Mapping, row errors and apply summary | Explicit confirmation, keyboard access and no false success |
| SCR-IMPORT-02 | PANEL | Bring past fuelings and undo a batch | `import.batch.run` over the company | Mapping, problems by line, totals, who answers, stored batches and their lines | Nothing stored before confirmation, a file of the lines to correct, one reversal with a reason |
| SCR-NOTIF-01 | APP, PANEL | Read own notices | Current member | Scoped event and authorized link | Context visible, safe lock-screen behavior and five shared states |
| SCR-INTEG-01 | PANEL | Manage an admitted connection | Authorized manager | Safe metadata, health and disable | Secrets never redisplayed, permission checked on every action |
| SCR-INTEG-02 | PANEL | Register and monitor vehicle trackers | Company integration manager with fleet access | Active vehicle, equipment code, provider, expected interval, connection and last reception | Scoped reads, explicit activation, signed observations, no credential entry |

## 12. Acceptance, dependencies, risks, phase and microtasks

[EP18](../backlog/ep18-imports-notifications-integrations.md) owns the microtasks and phases. Immediate tests cover foreign rows, apply permission loss, malformed files, money/unit conversion, duplicate delivery, partial apply and provider outage. External legal, rights, email/push and fiscal decisions stay explicit prerequisites.

The in-app notification core (EMP-NOTIF-001, module `orgnotify`, migration 000204) follows B-BR-EMP-215..218 and EDR-150/151: producer-keyed de-duplication, current authority at dispatch, per-kind preferences with mandatory kinds, hourly limits recorded as suppression, in-app channel only.

### Company connection registry

An integration approval binds a company, adapter, optional resource, payload
budget, review and readiness instant. An opaque lookup reference grants
no access by itself. Credential values live in the owning provider's
protected provisioning path.

The company commands configure, activate and disable a connection using
current `integ.connection.manage` authority. Configuration and activation
also require the current `integrations` capability. A connector operation
checks current company state, the exact connection version and the newest
approval under retained locks. A new approval revision can withdraw the
previous connection's authority without erasing its metadata. Listing
returns the provider, recorded state and whether its approval is still
current. It omits the credential and review references.

The vendor-neutral telematics port accepts signed quality observations for
the reviewed vehicle while its company trip and driver recording are
current. It keeps one scoped receipt with provider-attributed counts and
uses the existing company trip lock. Version 1 accepts only quality categories
and observation times. Its key never authorizes coordinates.

Version 2 requires a separate `VehicleGPSKey` resolver bound to the approved
company, resource, purpose and approval revision. The default absent resolver
denies intake. A provider adapter calls `Telematics.Accept` with the approved
scope, connection ID, untouched JSON bytes and a hexadecimal HMAC-SHA256
signature over `abastevo.telematics.v2\n<org_id>\n<connection_id>\n` followed
by those bytes. The signed envelope contains `schema_version` (2), `batch_id`,
`trip_id`, `asset_id` and `observations`. Each observation supplies
`observed_at`, `quality` (`PRECISE`), integer `lat_e7`, `lon_e7` and
`accuracy_m` (at most 50 m). Times must strictly increase within the
current recording and cannot be in the future. Both approval limits and
the 200-observation intake limit apply.

The same transaction checks the active driver and trip, records the
idempotent receipt and projects the latest fix and geofence events.
Identical retries do not reapply effects. The phone retains its own device
proof and track history. There is no public receiver or default vendor key.
Vendor transport and credential provisioning need their recorded external
approvals.

### Company tracker registry

Pilot workspaces cannot access the tracker list, compare signal quality
or save equipment. This keeps identifiers and reception times outside the pilot
boundary. The signed positioning channel separately refuses pilot intake.

A company session with organization-wide `integ.connection.manage` and
`fleet.asset.read` can list and save equipment under
`/v1/orgs/{org_id}/integrations/trackers/`. A write also needs fresh proof,
the current `integrations` entitlement and a unique operation ID. Send the
tracker ID and revision together on updates. A retry cannot silently accept
a subsequent review. Save records a single `integ.tracker.saved` audit event
in the transaction that creates or updates the tracker and its binding.

Register one tracker per active vehicle with the provider's non-secret,
case-sensitive equipment code. A provider and equipment code pair can only
appear once within a company. The expected interval, from 3 to 3,600 seconds,
is the monitoring threshold. It does not send commands to the hardware. The
panel calls a signal late after two intervals plus ten seconds. It asks for a
clock check only when the reception is more than 30 seconds ahead of the
computer.
Credential files and signing secrets remain outside the company panel.

Without a ready review, the tracker remains pending with no connection.
The manager can correct its vehicle, provider and equipment code while
pending. At registration the server checks for a single ready telematics
approval for that exact company, vehicle and provider. Ambiguity fails closed.
A match reuses the corresponding connection or creates a configured one.
A new connection needs explicit activation. An already active connection
retains its state. Once bound, vehicle, provider and equipment identity stay
fixed. The manager can change the label and interval or disable the connection.

For a later approval, including one replacing a withdrawn or expired review,
refresh the list, check the device, provider and vehicle, and choose
**Confirmar vínculo**. This sends the single matching `binding_token` with
the current tracker revision and settings. A metadata edit alone cannot
bind it. A change in either revision invalidates the confirmation. Activation
remains a separate action.

The external reviewer may specify an exclusive `expires_at` for a ready
telematics approval. It must be later than `ready_at`. Only the most recent
revision can be current, even when it expires. A review without a deadline
continues until superseded. Confirmation, activation and fresh deliveries
require a current review. Coverage stops counting expected observations at
the recorded deadline even without a subsequent status change.

To replace a bound device, disable its current connection first. Confirm
the new equipment code with `replace_connection_revision` equal to that
disabled connection's revision, along with the existing tracker ID and
revision. The operation requires the same vehicle and provider and a
current approval. It creates a fresh tracker with the operation ID,
retires the old record, preserves existing evidence under the old ID and
leaves the connection disabled. Review the new device and reactivate it
explicitly. A failed substitution rolls back both steps. Retired codes
remain reserved and never accept new positions for the old registration.

The list accepts a vehicle filter and a scoped continuation cursor.
`last_received_at` is the server receipt time of the most recent accepted
version 2 batch for the current binding. It remains null until one arrives.
A replay, version 1 quality report or phone fix cannot refresh it. The list
does not return positions, drivers, trips or review references. Reading
positions still requires separate location authority.

The `quality` read uses the same two permissions as the tracker list and
accepts up to ten distinct vehicles in one common half-open period of up to
seven days. The effective end is capped at the server clock. A reporting
window begins at installation or activation and changes when equipment,
approval, connection state or the expected cadence changes. Existing active
equipment starts at rollout. Earlier receipt times cannot establish
historical collection times.

Only periods of precise authorized recording during a running trip count.
Each uninterrupted interval contributes its duration divided by the
configured cadence, rounded up to whole slots. A slot is covered once
even if multiple fixes arrive together. Identical observation times use
their earliest signed receipt. Mean and peak delay use receipt time minus
collection time. Coverage in thousandths is withheld until at least two
slots have observations. Unobserved intervals, missing evidence and delay
are separate fields. The comparison returns no coordinates, driver or trip
identifiers. The receipt stores only the additional observation times of
bound, accepted version 2 batches.

After binding, include the exact `device_code` in the signed version 2 JSON.
A different or missing code cannot contribute a fix. Vehicles with no bound tracker
continue to use the original envelope without an equipment code.
A provider may supply integer `speed_cm_s` and `bearing_deg` with each
position. Valid movement data reaches the live map alongside the
`VEHICLE_GPS` source. Neither field is inferred. The intake checks the
current vehicle, approved connection and recording under retained locks.
Disabling delivery takes effect on the next operation, including retries.

### Local delivery of vehicle GPS batches

A reviewed provider bridge can feed one already signed version 2 batch to
`vehicle-gps --config /absolute/path/to/binding.json`. Build the command
from `backend` with `go build ./cmd/vehicle-gps`. Run it under a dedicated
local account with a trusted private directory outside the checkout.
The bridge supplies only stdin. The operator controls the command and path.
There is no listener or automatic activation.

The binding is one regular JSON file, mode `0400` or `0600`, up to 16 KiB.
Use a separate file per approved connection and asset. Its fields are

| Field | Meaning |
|---|---|
| `purpose` | Exactly `vehicle-gps-v2` |
| `organization_id`, `connection_id`, `asset_id` | Canonical lowercase UUIDs of the authorized company, connection and vehicle |
| `approval_id`, `approval_revision`, `provider_code`, `credential_ref` | Current approval UUID, positive integer revision, provider code and credential UUID |
| `key_hex` | 32 random bytes in hexadecimal, dedicated to this approved purpose |
| `database` | Object with `name`, `user`, `password` and integer `port` for an ordinary restricted PostgreSQL login on the same host at `127.0.0.1` |

Leave `PGSERVICE`, `PGOPTIONS` and `PGPASSWORD` unset. Keep credentials,
signatures and locations out of command arguments, environment and logs.
Write the 64 hexadecimal characters of the signature to stdin, then a
single LF, then the exact JSON bytes covered by the signature, and close
the pipe. A trailing newline in the body is significant. The body is
limited to 64 KiB before application of the approval limits.

The command rechecks the current entitlement and binding for every delivery.
Exit zero prints `accepted` or `replayed`. A nonzero exit does not confirm
delivery. For a retry, preserve the exact message and batch ID. Disable
the connection to revoke delivery, then withdraw the binding file. This
command does not provision a key or grant an approval.

### Fuel card statement reconciliation

The company routes accept the reviewed `fuel-card-csv-v1` mapping for an
active connection bound to one opaque fuel card account. The mapped
columns are `transaction_id,fueling_id,occurred_at,currency,paid_centavos`.
Amounts are positive integer BRL centavos and times use canonical UTC
instants. An optional fueling candidate links only when its current
review is approved and its company payer, card method, instant and amount
match exactly. Other rows retain a review outcome without a foreign or
unverified fueling reference.

The preview returns row numbers, amounts, outcomes and a short-lived
proof. Confirmation resends the same mapped file and requires current
`import.batch.run` and `fuel.fueling.review` authority. A matching retry or
overlapping file never creates a second reconciliation row. Raw statement
files and card numbers are outside the stored record. A review item or
link from the statement has no independent expense effect.

### Outbound fleet webhooks

EMP-INTEG-006 applies REQ-17.3, BR-PRIV-003, BR-PRIV-008 and
BR-AUD-001 to vehicle deactivation and reactivation. A reviewed destination
pins the exact connector approval revision and vehicle. An organization
manager activates the connection with `integ.connection.manage`. Each
committed transition of the approved vehicle schedules one independent
delivery per authorized endpoint. A rejected or replayed command schedules
no new delivery. The version 1 JSON contains only the delivery ID, event
code, vehicle ID and UTC event time. The receiver uses the delivery ID for
idempotency. Account identities, reasons, credentials and other private
records are outside the contract.

The worker proves current organization, capability, connection and endpoint
authority at the durable claim. Each delivery attempt sends UTC Unix seconds
in `Abastevo-Timestamp` and sets `Abastevo-Signature` to `v2=` followed by the
hex HMAC-SHA256 of `timestamp + "." + raw_body` using the reviewed credential.
Consumers compare tags in constant time, reject timestamps more than five
minutes from their clock and deduplicate the authenticated delivery ID.
They must require v2 before admitting a destination. HTTPS is restricted to the exact
reviewed destination and public addresses. The worker refuses redirects and
records only bounded outcomes. Delivery can be attempted three times. An
interrupted send may have reached the receiver before the outcome was
recorded, so receivers must deduplicate the delivery ID. The default worker
configuration has no key directory. Recorded provider approval and key
provisioning precede activation.

### Accounting export layout

EMP-INTEG-007 uses the existing private export worker and integer BRL
centavos (BR-RPT-002, BR-RPT-008, EDR-013). Competence and cash are distinct
kinds. When present, `period_start` and `period_end` are inclusive calendar
dates. Competence uses the stored reporting day of the approved operating
cost, including the independent review of a fueling expense. Cash groups
settled statements by their payment day in the organization time zone. The export cutoff is the recorded request instant. Manual exports may
omit either limit. A connector needs a fixed period and explicit layout
version, plus current authorization for the exact generated file. Delivery of
the same file retains its export ID and checksum.

A reviewed `accounting-csv-v1` connection binds one `layout_version: 1`
export by ID. The API checks the current approved connection, the original
requester's current company-wide permissions and the approval's size and
row limits. The consumer presents a bearer proof in the form
`<credential_uuid>.<lowercase-hex-hmac>`. The HMAC-SHA256 input is the UTF-8
sequence `abastevo-accounting-v1`, organization UUID, connection UUID and
export UUID separated by line feeds, with no final line feed. A repeated
request may use the returned checksum ETag. It carries the same bytes and
file ID, and creates no accounting entry. The standard manual download
remains available with its existing company checks.

To qualify a receiver, provision the reviewed credential in the API's
private `ANPFUEL_ENTERPRISE_ACCOUNTING_KEY_ROOT` directory. A file named
for the approved credential UUID contains exactly 32 raw random bytes.
Withhold the key directory until the recipient and data contract have
recorded approval. The connector uses a different credential directory
from outbound vehicle webhooks.

### Fiscal lookup and server extraction readiness

EMP-INTEG-004 and EMP-INTEG-005 can retain a scoped provider registration
while the reviewed adapter is pending. Required evidence includes the
organization's authorized fiscal route and certificate custody for fiscal
consultation, and the processor, retention and dependency review for
server extraction. A registration can stay `CONFIGURED` in that period.
Activation requires installed transport. Structural checks, personal OCR
and manual entry retain their own status, with fiscal consultation shown
as `NOT_CONSULTED` until an authorized source returns a result.

The fiscal recorder retains the source status code and response digest, scoped
to the stored document and the current reviewed connection. Its transaction
records one result and advances the document's fiscal revision together. The
document's stored-original audit event must fall between its declaration and
the new consultation. An exact retry reuses that result and its observation
time. The serving API and worker use an ordinary database login without
consultation write access. A qualified provider still needs its permitted route,
certificate custody and recorded authority before provisioning a recorder.
The provider adapter must use the existing integration entitlement and
connector authorization before accessing the source. The migration preserves
historical observations in place and creates no receipts for them.
