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
