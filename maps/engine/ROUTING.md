# Dynamic road navigation

## B-BR-NAV-01 · Preserve permitted travel

CoMaps plans streets using the installed maps, selected avoidances and stops.
Use junctions from a successful car preview. The C++ navigator tracks each visit
to a junction in order. Adjacent duplicates add no distance. Crossings, loops
and out-and-back journeys must retain their remaining legs even when two
coordinates are identical. No route can be inferred from a pair of fixes.

For stop selection, the directed graph accepts only successful car legs
between explicit stop IDs under the same restrictions. A stop is a place where
a new leg may start. A crossing is never implicitly a stop. Rank paths by
total seconds, then metres. Return ordered leg indices, or no result for
invalid input or unreachable destinations. The selected stops still go through
the full CoMaps route build before guidance so street restrictions, maneuvers
and voice remain consistent. A single existing preview needs no graph search.

## B-BR-NAV-02 · Follow the road without hiding a deviation

Use the app's NavigationFixPolicy. Reject duplicate or decreasing monotonic
timestamps, speeds above 90 m/s and displacements above 90 m/s plus both
accuracy radii and 5 m of slack. Rejected samples must leave the position and progress intact.
A wrong first position or a frozen sensor must not lock the trip to that place.
Accept the third displaced fix in a row when each one is valid by itself and
lies within the same displacement limit and the 15 s freshness limit of the one
before it. A fix that agrees with the last accepted one starts the count again,
so a single jump or positions that alternate between two places never move the
car. After such a relocation the matcher keeps the current leg as its
reference. It takes the first passage from that leg onward that is within the
snap radius and agrees with the measured course, and only then an earlier one.
A stopped car beside two passages of the same street has no course. Show its
observed position until it moves instead of choosing a leg.
The SDK never returns to an earlier edge of its road. If the wrong place lay
ahead on the route, the SDK keeps describing that place until it rebuilds. When
its remaining distance still differs from the relocated and matched car, beyond
the rounding of both distances, show recalculation instead of the instruction of
the old place, also for a stopped car. End this when the SDK progress advances,
both distances agree again or a rebuilt road arrives. The first SDK progress
after a relocation can be lower, and it is the reference for later
confirmations.
If the first usable fix is within snapping range of the origin, prefer the
departure corridor (two snap radii) over later visits to the same street.
For a moving first fix shared by two close parallel legs, prefer the earlier
leg aligned with a measured course over a conflicting return leg when both
are within the reported uncertainty. Missing course, a stationary sample
or a distinguishable road must not bias that choice. A due-north course
is a measurement. Otherwise allow acquisition mid-route.
Then search only the reachable part of the current directed path. On a
retraced street, a reversal within snapping range of the outbound leg
requires a measured course consistent with the displacement and enough
time to cover the return. The matcher uses 360 for north and 0 for absent
course on both acquisition and updates. Motionless jitter must not
increase progress.
Display distance is scaled to the preview length. Completion cannot go
backwards. Rebind on a rebuilt route. Arrival remains the route engine's call.

Forward each accepted fix once. The SDK updates its position asynchronously
on the main queue. Yield that queue before reading arrival, the next turn
and speech. Do not block the UI or require a second fix to see the first.
A superseded or expired fix, loss of signal, new route, stop or change
of owner must not publish late instructions. Consume speech at most once.
A watchdog tick during the wait may not discard a fresh recovery sample.
Provider shutdown still interrupts immediately. A rebuild during the wait
means recalculation, not signal loss. Recheck freshness after the owner check.

Show the observed position outside the snap tolerance. Three consecutive
outside observations over at least 1.5 s confirm a deviation. Two close
observations at least 0.5 s apart restore snapping. Hold progress during the
deviation. If only the matcher reports a deviation and three consecutive fresh
SDK updates over at least two seconds confirm OnRoute, resume the native
instructions and progress. Updates count as consecutive up to the 15 s
freshness limit, because some devices report a position only every few seconds.
A stopped car cannot give that confirmation, since its progress does not
advance. While it is below 1 m/s, the SDK reports OnRoute and the observed
position is within max(30 m, accuracy) of the road, keep the instruction on
screen instead of counting towards a failed recalculation. That is the SDK's
own matching limit. Beyond it the old instruction could belong to another
street, so the pause stays. The position of a stopped car can also settle
behind the place it reached. Measure its distance to the last 100 m of road
already driven as well, without moving progress back. A native detour always
takes precedence. Smooth heading around true north and adapt guidance framing
to speed. Look ahead along the road up to the last vertex.

When a moving fix projects exactly onto a junction shared by consecutive
edges, the outgoing edge owns the turn. Keep a fix just before it on the
incoming edge. Honor the permitted distance window, the stationary lock
and the final endpoint. Do not widen the turn to a proximity radius.
When a moving fix leaves the snap radius without a measured course, keep
the last known heading. Do not interpolate from an unknown heading on
first acquisition. Preserve zero as the missing-course sentinel when
forwarding a raw fix to the SDK. Encode true north as 360 for both
a measured course and a matched street, including after a signal gap.
When stopped outside the snap radius, a noisy course must not replace
a held heading, including due north. Clear the held heading on rebind.
Keep all fixes and
geometry in memory only. Clear on cancellation, replacement and teardown.
Never log or persist a route or a fix. While guiding, polling, a late
recenter callback, backgrounding and surface recreation must leave the
saved browsing camera untouched. Resume browsing updates after guidance.

## BUC-NAV-01 · Acceptance

Replay generated fixes over both synthetic paths and a real offline CoMaps
preview. Check order, repeated junctions, turns, duplicates, stale fixes,
a first position 3 km away, beside the road and on it further ahead, a position
frozen for a minute, a single jump, camera movement, distance, deviation
recovery, missing routes and disposal.
Report timings and counts only. Benchmark results depend on hardware.

### Reproduce

From the repository root run `bash maps/engine/test-navigation.sh` with a
Linux C++17 compiler and ASan/UBSan enabled in its toolchain. It checks the
contracts, then times a 50,000-point path and 20,000 generated fixes without
sanitizers. The initial projection scans all segments. Later updates use a
cumulative length index and the reachable window. Dijkstra visits directed
legs using a min-heap. The limits are 100,000 junctions, 4,096 stops and
32,768 candidate legs per search.

Set `ANDROID_HOME` and add `--android` to check JNI exports and 16 KiB ELF
LOAD alignment for the two pinned ARM ABIs. This uses CMake 3.22.1 and NDK
27.0.12077973, the same toolchain as the data module on AGP 8.7.3.

With the app and its test APK on a disposable emulator containing the verified
261004 World, WorldCoasts and Brazil_Parana_East fixtures, run

```sh
adb shell am instrument -w -e class \
  com.anpfuel.app.ui.map.DynamicRoadNavigatorInstrumentedTest \
  com.anpfuel.app.debug.test/androidx.test.runner.AndroidJUnitRunner
```

The device test builds three offline street routes, compares possible legs
and replays generated positions on the direct route without opening a map
surface. The `RoadNavigatorTest` tag reports counts and elapsed microseconds.
The test requires regional files and is separate from the empty-emulator CI
selection. Never include the fixtures in a release APK.

## BUC-NAV-02 · Follow a trip

Replay a right turn at each degree of approach. Compare a moving fix
one centimeter before the junction with one exactly at it. Only the
second advances to the next edge and starts smoothing its new bearing.
Repeat with a zero-length leg and check the last point stays on the road.

Download the whole region first. Plan a drive and check the endpoint and
approximate entrances. Use the route editor to compare avoiding a toll or
motorway with the current preview. Identical results can occur. The time
estimate uses the installed road data without live traffic. Confirm the
choice before starting. A regional update uses the existing map download
manager outside navigation. Keep the previous generation until readers exit.

During guidance, the turn banner opens the written directions. Camera controls
offer zoom, orientation, overview and recenter. The footer contains progress,
arrival, voice and Stop. A lost signal or a detour invalidates the last list
and arrival estimate. On recovery the voice announces the turn ahead of the
current position, never one already passed. Stop
from the foreground notification as well as from the app. Without an
available local voice, follow the visual instructions. For an optional
[assistant search](../../docs/android/map-assistant.md), finish guidance first.

In the offline replay compare the turn at the first two intersections with
the engine's post-update reading for that same position. At a turn the
driver should see the immediate cue when the distance is zero. Synchronize
the screen before sampling it. A projected position between two fixes can
legitimately show a different maneuver. Test interruption during the wait
and make sure the earlier update cannot restore directions or speech.

### Repeatable comparison

[Google Maps guidance](https://support.google.com/maps/answer/3273406?hl=pt-BR)
describes voice, alternatives and traffic. Check its
[offline limits](https://support.google.com/maps/answer/6291838?hl=pt-BR)
separately. Waze documents a
[vehicle marker](https://support.google.com/waze/answer/13775134?hl=pt-BR)
and [one tap to open steps](https://support.google.com/waze/answer/6273629?co=GENIE.Platform%3DAndroid&hl=pt-BR).
Use these behaviors as references. No third-party assets, traffic,
directions or map data are imported from those products.

- On the disposable emulator above, run `VehicleReplayTest` in a separate
  instrumentation process. It uses the actual map surface and a generated
  sequence of fixes along the computed Curitiba route. A successful match
  alone does not prove rendering. In the same light-style frame require
  painted downtown tiles, an extended route with its border and a nearby
  vehicle with a roof, windows and tail lights. Before planning, require
  visible street tiles within the existing camera timeout. During guidance, check
  both the lower street band and the area around the car. A distant skyline
  above blank tiles must fail even if the route and car are visible.
  Check street-level camera scale, then inspect the turn, labels and control
  overlap in the test-only cache image `vehicle-replay.png`. This check is
  specific to the pinned style and downtown fixture. Recheck its positive
  and negative controls if the vehicle art or map palette changes.
  Compare with `LiveDirectionsTest` at double font size in dark mode.
  Keep timings for route building separate from replay time and UI latency.
- For an authorized field study, use the same public endpoints, day, device,
  time window, avoidances and navigation language. Repeat in each direction.
  Record app and map version, cold and warm start, distance, estimated versus
  elapsed time, number of touches to see steps and mute, missed or late
  turns, time to a usable route after a deviation and frame delays. Compare
  median and worst run for each scenario. Split online and airplane mode.
  Mark unavailable features explicitly. Have a passenger record aggregate
  results without locations, personal destinations or identifiers.
- A synthetic replay cannot certify live traffic, road legality, audibility,
  accessibility, battery consumption or safety. Leave the field row open
  until an independent observer checks these on target hardware.

## B-BR-NAV-03 · Keep input responsive during a cold start

Initialize Android's platform bridge on the main thread. Construct the native
framework on a single worker. No UI task may see a half-built framework.
Transfer ownership of objects created inside that construction scope once,
after construction, to the original UI thread. Keep ordinary thread checks
unchanged. Finish Java routing, bookmarks and lifecycle subscriptions on
the main thread before delivering queued native events and map readiness.
A detached screen must not receive a callback. Reopening during startup
must reuse the same operation. Startup failure must leave a visible error.

BUC-NAV-03. On a fresh process, hold the native constructor and check that
the main queue remains responsive. Exercise two observers, detach, reopen,
and require one ready callback on the main thread for each current owner.
Check the system ANR history in addition to instrumentation output.

BUC-NAV-04. If the singleton fails after native initialization starts, discard
pending and future JNI tasks without calling the unfinished framework. Keep
the shared error message visible through the destination and mission screens.
Never expose controls that require readiness in this state. A recoverable
preparation failure offers retry, a terminal failure requires an app restart.
Run the error scenario in MapScreenInstrumentedTest and the queue and ownership
checks invoked by the upstream builder. Keep the cold test in its own process.

BUC-NAV-05. A ready framework is distinct from a visible map. On creation
or reattachment failure the SDK reports an unsupported surface. Stop the
loading indicator, hide map controls and offer to retry with a new surface
on the same framework. A detached or replaced surface must never mark its
replacement ready or failed. A rejected worker submission that aborts the
JNI queue requires a process restart, including a linkage error.

Run MapRouteInstrumentedTest on an emulator with an offline region. Its
failure case invokes the pinned SDK's registered rejection callback on an
attached surface after a real first render. Check that the replacement
renders, the singleton is retained and a stale callback has no effect.
This injects the SDK signal, not an actual GPU driver failure.

BUC-MAP-HOST-INIT-01. Inactive tabs retain the native host, while its
recenter action, location status, startup error and retry action leave
the accessibility tree. Returning to the selected map tab must show its
controls on the same engine, including after rotation and recreation.
Recenter offers coarse and fine location in a single request. Approximate
access is enough to explore. Starting turn guidance still requires precise
access. Returning from a permission prompt after leaving the tab must not
recenter a hidden map.

## B-BR-NAV-04 · Keep guidance tied to the current road and signal

One guidance session owns one monotonic sequence of accepted fixes. Apply
the speed, time and displacement bounds in B-BR-NAV-02 even while replacing
the C++ matcher or when a route exceeds its capacity. Replacing the geometry
must not reset the last accepted fix. Stop clears the sequence. A rejected
sample cannot move the car, advance the route or repeat an instruction.

Use elapsed sample times to confirm a return to the road. The pinned SDK
may keep reporting OnRoute while counting missed fixes. During a confirmed
deviation, unchanged native progress and distance do not count as evidence
of movement. A gap beyond the 15-second freshness limit breaks agreement.
Preserve a pending rebuild through RouteNotStarted until OnRoute returns.
Invalidate the previous geometry on a replacement, and never rebind the
same replacement twice when its callback precedes the OnRoute update.

During a pause, hide the last maneuver, spoken turn, secondary street and
cached directions. The SDK keeps no queue of turns. It creates a cue at the
moment of the call, from the current position on the current road, and does
not repeat it. The first reliable fix after a loss, a rejection, a superseded
fix, a pause or a replacement therefore restores the visible directions and
speaks its own cue. Never ask for a cue for a refused, superseded or expired
fix, for a road replaced while waiting, or during a pause, because an unspoken
cue is lost. The exception is a rebuild in progress. There the SDK only
answers with its recalculation notice, which is discarded. Stop speech that
belongs to the previous road before speaking on the new one. Never resurface a
cached progress snapshot past its freshness limit. Preserve the completed share
of the trip when switching between native and matched progress. After a
rebuild, scale only the remaining share from the new road position.
Reject invalid native percentages, distances or times before updating this
share. The SDK alone announces arrival.

At rest, displacement within the combined uncertainty of the last anchor
and current fix cannot advance the car. Preserve its heading without a
credible moving sample. Use a one metre per second margin around automatic
zoom transitions to prevent alternating camera commands near a threshold.
Keep the zoom for the current speed when the car leaves the snap radius too.
Only the camera centre changes to the observed position. A fixed zoom there
would alternate with the speed zoom beside a line drawn some metres off, and
the last zoom would stay wrong after a change of speed. Use a fixed level only
without a matcher.
When two visits to a retraced street are within snapping range, prefer the
earlier one unless movement and course both support reaching the reverse leg
in the elapsed time. Where accuracy distinguishes a separate return carriageway,
score that lane independently.

BUC-NAV-06. Replay a missed turn, identical SDK status, signal gaps, a route
replacement with and without a callback, stale fixes across that replacement,
a car stopped for 90 s on the road, beside it and behind its last progress, and
a return leg after missed samples. Verify that the first reliable update
restores visual instructions and speaks the cue the SDK gives for that
position, also when the next turn on a new road is already close.
Stop, a change of user, a disabled provider and a road replaced during the
wait must speak nothing. Progress never retreats and stopping clears all
guidance state. Check both the C++ matcher contracts and Kotlin session tests,
then repeat the offline route and vehicle replays from BUC-NAV-01 and
BUC-NAV-02.

## B-BR-NAV-05 · Keep the car current under rendering load

The driver should see the same trip that the instructions describe. During
active navigation, drawing a busy frame must not reduce the renderer to a
single queued update on every frame. Keep the SDK's message order, including
route changes, loss of location, manual controls and stops. Do not advance
the raw position, discard older control events, change the routing clock
or hide the problem by delaying the next instruction.

### BUC-NAV-07 · Follow a street through a busy intersection

Use an offline route with closely spaced turns. Compare the age of position
updates at the render thread with maneuver progress on the same trajectory.
Measure before and after under the same display, motion and drawing settings.
Inspect the car and road together. A correct distance, a screenshot with a
visible car, or an average frame rate alone cannot establish synchronization.

Keep the normal frame budget while time remains. Once it runs out, allow
navigation to continue through the same queue only while fewer than 12
messages have run in this pass and less than 2 ms have elapsed since message
processing started. Check both bounds after each message. An individual
handler cannot be preempted. Never wait for a message in the active-frame
path. Recheck routing after each message so starting or stopping guidance
changes the budget immediately. Preserve ordinary browsing and the separate
idle wait.

## B-BR-NAV-06 · Preserve heading through a turn

A position projected onto a route vertex can leave a repeated point and zero
metres before the turn. Never divide by a zero length or derive an orientation
from a point to itself. If there is no usable lookahead, convert the current
GPS bearing from degrees to radians once, or keep the previous heading when
there is no bearing. Do not anticipate a direction from behind the car.

### BUC-NAV-08 · Leave an intersection with a repeated vertex

Drive east to a right-angle junction, pause on the vertex and continue north.
At the vertex check that a bearing of 90 degrees yields π/2 radians. Without a
bearing keep the previous angle. Once the outgoing leg is available, follow it
even if the preceding two points coincide. Check normal and fast floating-point
builds against the same geometry.
