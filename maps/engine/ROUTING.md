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
accuracy radii and 5 m of slack. Rejected samples must leave all state intact.
If the first usable fix is within snapping range of the origin, prefer the
departure corridor (two snap radii) over later visits to the same street.
Otherwise allow acquisition mid-route. Then search only the reachable part of
the current directed path. Motionless jitter must not increase progress.
Display distance is scaled to the preview length. Completion cannot go
backwards. Rebind on a rebuilt route. Arrival remains the route engine's call.

Show the observed position outside the snap tolerance. Three consecutive
outside observations over at least 1.5 s confirm a deviation. Two close
observations at least 0.5 s apart restore snapping. Hold progress during the
deviation. If only the matcher reports a deviation and three consecutive fresh
SDK updates over at least two seconds confirm OnRoute, resume the native
instructions and progress. A native detour always takes precedence. Smooth heading around true north and adapt guidance framing to
speed. Look ahead along the road up to the last vertex. Keep all fixes and
geometry in memory only. Clear on cancellation, replacement and teardown.
Never log or persist a route or a fix.

## BUC-NAV-01 · Acceptance

Replay generated fixes over both synthetic paths and a real offline CoMaps
preview. Check order, repeated junctions, turns, duplicates, stale fixes,
camera movement, distance, deviation recovery, missing routes and disposal.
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

Download the whole region first. Plan a drive and check the endpoint and
approximate entrances. Use the route editor to compare avoiding a toll or
motorway with the current preview. Identical results can occur. The time
estimate uses the installed road data without live traffic. Confirm the
choice before starting. A regional update uses the existing map download
manager outside navigation. Keep the previous generation until readers exit.

During guidance, the turn banner opens the written directions. Camera controls
offer zoom, orientation, overview and recenter. The footer contains progress,
arrival, voice and Stop. A lost signal or a detour invalidates the last list
and arrival estimate. Verify that no old voice cue plays on recovery. Stop
from the foreground notification as well as from the app. Without an
available local voice, follow the visual instructions. For an optional
[assistant search](../../docs/android/map-assistant.md), finish guidance first.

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
  sequence of fixes on the Curitiba route. Inspect the vehicle, turn, road
  and control overlap in the test-only cache image `vehicle-replay.png`.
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
