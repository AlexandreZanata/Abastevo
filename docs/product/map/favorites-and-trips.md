# Favorites, saved trips and track exchange

Scope: private favorites, saved trips, safe KML/GPX/KMZ exchange and an optional
explicit local track recorder. MAP-26+ and any new server dataset are outside this
phase. Written 2026-10-26 before behavior.

B-BR-MAP25-01 (ownership): saved places and trips belong to exactly one owner
(`guest` or an account id) and one API origin, like the ledger drafts. Every read,
write, delete, export and import is filtered by that owner; another account or the
guest never sees, exports, overwrites or deletes the record. Logout hides nothing
destructively and deletes nothing; signing in as another account shows only that
owner's rows. When the server confirms that an account was deleted, Android erases
that account's places, plans, trips, unfinished recording and the route kept for an
interrupted guidance, and nobody else's. An erasure that fails or is interrupted is
finished when the app starts again. A file or envelope never carries authority to
choose an owner: imports always land in the current owner, and a record that names another owner is not
honoured. No automatic cross-account or guest-to-account restore exists.

B-BR-MAP25-02 (data): a station favorite keeps the station UUID (compatible with the
existing cloud-sync `favorites` dataset `{station_id}`), name, position, source kind
(ANP, COMMUNITY, MANUAL, IMPORT) and the original source id. A trip is a ROUTE_PLAN
(ordered origin/stops/destination plus avoid options, never the computed geometry), a
RECORDED_TRACK or an IMPORTED_TRACK. Coordinates are exact micro-degrees: a text with
up to 18 decimals, as track files of other apps write, is rounded half-up; invalid,
non-finite, out-of-range or longer input is refused, never clamped. Bounds: 5,000
places, 500 trips, 10,000 points per track, 102 route-plan points, 120-character
names, 500-character notes. Quotas refuse; they never evict.
The suggested name of a planned route shows both ends: when they do not fit, each
keeps at least half of the room, and a shortened one ends with an ellipsis.
No home/work classification and no server sync is created: this phase does not claim
cloud backup. The cloud-sync client for `favorites` is not wired in the app yet, so
cross-device restore, stale-restore and signed private backup are NOT delivered here.

B-BR-MAP25-03 (privacy): everything is local. Nothing is uploaded, logged, sent to
analytics or placed in the SDK bookmark store. Export is an explicit user action
through the system file chooser and warns that files can reveal home addresses and
routes. Deleting a record removes it and its points; a tombstone of the record id only
(no name, position or note) prevents a later import from silently resurrecting it.
Re-importing a tombstoned id requires an explicit second confirmation.

B-BR-MAP25-04 (safe exchange): GPX 1.1 and KML 2.2 are read by an in-repo strict
subset reader (no dependency is admitted). DOCTYPE, ENTITY, processing instructions
other than the leading XML declaration, non-UTF-8 encodings, user-defined entities,
external references, nesting deeper than 64 levels, more than 200,000 elements,
oversized files (>5 MiB) and unknown top-level formats are refused before any record
is created. KMZ is read in memory from a zip: at most 64 entries and 20 MiB expanded,
no nested archives, no absolute/`..`/backslash/drive names, only a root `.kml`
document is used, nothing is written to disk. Import is all-or-nothing per file and
idempotent by canonical content hash (re-importing the same file creates nothing).
Original source ids are kept in `abv:` extensions; exported files carry a license
notice for public data (ANP open data; community contributions under the Abastevo
terms; OpenStreetMap map data attribution when a route plan is exported). Android
exports only what it can import again: a selection beyond the limits above creates no
file, says so and suggests exporting one trip at a time.

B-BR-MAP25-05 (recording): a track is recorded only after an explicit start with
precise foreground location, a visible notification and an explicit stop. Starting
guidance never starts recording and recording never starts at boot or from a map
view. Fixes follow the guidance quality policy (finite, accuracy <= 50 m, fresh).
Points are appended to an owner-scoped local row; stopping saves a RECORDED_TRACK,
discarding deletes it. At 10,000 points the Android recorder saves the trip, stops the
GPS and says why, on the screen and in a notification that can be dismissed. A message
shown before a recording starts or ends with a reason is removed, so it never hides that
reason. Process
death never restarts recording; an interrupted recording is shown as interrupted, never
as active, and is offered for explicit save or discard. On Android the foreground
service binds fixes and stop actions to the owner and recording ID accepted at
start. Changing owner ends acquisition and leaves interrupted tracks available
to their own owner. Recovery requires the same owner and ID shown on screen.

BUC-MAP25: save a station -> restart -> appears only for its owner -> logout/other
account/guest isolation -> export GPX/KML -> malicious file refused with no row -> import
valid file once (second time no-op) -> delete -> same file cannot resurrect without
confirmation -> record a short track with explicit start/stop -> export it.

## Native iOS saved places and GPX

The native iOS client stores private saved places and imported routes or tracks within the current account or guest and API origin. The app purges the departing protected scope on logout, account deletion or an origin switch. Imports are local and atomic, converge on the canonical content identifier, and require explicit restoration of a previously deleted record.

The exporter writes GPX 1.1. The GPX reader accepts UTF-8 within 5 MiB, 64 levels and 200,000 elements and refuses DTDs, external entities, unsafe processing instructions, unknown formats and coordinates or point counts beyond the existing bounds. The caller previews an import and chooses whether to share an export that can disclose private locations. Device acceptance covers Files import and sharing, restart and owner isolation. GPX exports contain saved places and imported routes or tracks.

B-BR-MAP25-06 (reachability): expanded map controls open saved places and
trips, including when location is denied. The list composes visible entries
on demand, wraps actions at large font sizes and keeps each action at least
48 dp tall. Opening a route plan restores its ordered waypoints through the
owner-scoped loader. A recorded or imported track never opens as a plan.

B-BR-MAP25-07 (document handling): document streams and exchange parsing
run off the UI thread. Refuse unavailable, empty, truncated by a read error
or oversized inputs. Report success only after writing and closing a real
output stream. A failed export must not silently duplicate a pending export
when the screen is recreated. A cancelled picker clears pending state. The answer of
the file chooser and of the recording permission survives recreation of the screen and
is compared with the stored session, not with a list that is still loading.
