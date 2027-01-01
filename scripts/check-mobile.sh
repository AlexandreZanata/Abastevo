#!/usr/bin/env bash
# P12-T05 bounded mobile check selection for the KMP foundation phase.
# Static guards run everywhere (CI-safe, no JDK/Xcode): portable import bans,
# golden-fixture validity and the iosApp skeleton shape. Full mode additionally
# runs the Android baseline when JDK+SDK are present and the Swift suite when a
# Swift toolchain is present; absent toolchains report an explicit loud SKIP
# (SKIP is not evidence) instead of failing or faking green.
# Usage: scripts/check-mobile.sh [--static-only]
# Test override: MOBILE_ROOT=<dir> points at a fixture tree (see test-gate).
set -euo pipefail

SCRIPT_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
ROOT="${MOBILE_ROOT:-$SCRIPT_ROOT}"
MODE="full"
if [[ "${1:-}" == "--static-only" ]]; then
    MODE="static"
elif [[ -n "${1:-}" ]]; then
    echo "ERROR: usage: check-mobile.sh [--static-only]" >&2
    exit 1
fi

fail() { echo "FAIL: $1" >&2; exit 1; }
pass() { echo "OK: $1"; }

echo "== mobile static guards ($MODE) =="

# 1. Portable import bans: pure commonMain-ready code keeps zero platform deps.
for pkg in \
    "domain/src/main/kotlin/com/anpfuel/domain/portable" \
    "application/src/main/kotlin/com/anpfuel/application/portable"; do
    dir="$ROOT/$pkg"
    [[ -d "$dir" ]] || fail "missing portable dir: $pkg"
    [[ -n "$(ls "$dir"/*.kt 2>/dev/null)" ]] || fail "no Kotlin sources in $pkg"
    while IFS= read -r f; do
        while IFS= read -r line; do
            trimmed="$(echo "$line" | sed 's/^[[:space:]]*//')"
            case "$trimmed" in
                "import android."*|"import androidx."*|"import java."*|\
                "import javax."*|"import dagger."*|"import dagger "*|\
                "import com.google.dagger"*|"import kotlinx.coroutines"*)
                    fail "$f imports banned platform API: $trimmed"
                    ;;
            esac
        done < "$f"
    done < <(find "$dir" -name '*.kt')
    pass "no platform imports in $pkg"
done

# 2. Golden fixture validity plus key-vector presence (mirrors parity tests).
FIXTURE="$ROOT/contracts/testdata/compat/money-portable-v1.json"
[[ -f "$FIXTURE" ]] || fail "missing golden fixture contracts/testdata/compat/money-portable-v1.json"
python3 - "$FIXTURE" <<'PY' || fail "golden fixture invalid or missing key vectors"
import json, sys
body = open(sys.argv[1]).read()
doc = json.loads(body)
assert doc.get("id") == "money-portable-v1", "fixture id"
assert doc.get("min_milli_brl") == 1 and doc.get("max_milli_brl") == 1000000, "bounds"
for needle in ['"text": "5,999"', '"milli": 5999', '"text": "5,9999"',
               '"code": "over-precision"', '"total_milli": 274950',
               '"text_max_scalars": 280', "123e4567-e89b-12d3-a456-426614174000"]:
    assert needle in body, needle
print("fixture vectors ok")
PY
pass "golden fixture valid with key vectors"

# 3. iosApp skeleton shape plus force-unwrap heuristic in the core target.
for f in "iosApp/Package.swift" \
    "iosApp/Sources/AnpFuelCore/PortableMoney.swift" \
    "iosApp/Sources/AnpFuelCore/PortableText.swift" \
    "iosApp/Sources/AnpFuelCore/PortableIdTime.swift" \
    "iosApp/Sources/AnpFuelCore/TankFillUseCase.swift" \
    "iosApp/Sources/AnpFuelShell/AnpFuelApp.swift" \
    "iosApp/Tests/AnpFuelCoreTests/PortableMoneyTests.swift" \
    "iosApp/Tests/AnpFuelCoreTests/PortableTextTests.swift" \
    "iosApp/Tests/AnpFuelCoreTests/PortableIdTimeTests.swift" \
    "iosApp/Tests/AnpFuelCoreTests/TankFillUseCaseTests.swift"; do
    [[ -f "$ROOT/$f" ]] || fail "missing $f"
done
pass "iosApp skeleton files present"
python3 - "$ROOT/iosApp/Sources/AnpFuelCore" <<'PY' || fail "force-unwrap found in AnpFuelCore"
import os, re, sys
root = sys.argv[1]
hits = []
for name in sorted(os.listdir(root)):
    if not name.endswith(".swift"):
        continue
    for n, line in enumerate(open(os.path.join(root, name)), 1):
        for m in re.finditer(r"[A-Za-z0-9_\)\]]!(?![=])", line):
            # '!=' already excluded by lookahead; prefix '!' has no alnum/paren before.
            hits.append(f"{name}:{n}:{line.strip()}")
assert not hits, "postfix unwrap: " + "; ".join(hits)
print("no force-unwrap in AnpFuelCore")
PY
pass "no force-unwrap in AnpFuelCore"

# 4. Release artifact assertion (P16-T02): no test-injection hook in
# production sources. Debug injection lives only behind the
# LocationEnvironment port (BuildConfig.DEBUG) and in test fakes;
# setting testInjected=true in shipped code would smuggle an
# always-simulated path into release. Static only; device run still
# proves the provider wiring on hardware.
if grep -rn "testInjected *= *true" "$ROOT/data/src/main" "$ROOT/app/src/main" 2>/dev/null; then
    fail "test-injection hook found in production sources"
fi
pass "no test-injection hooks in release sources"

# 5. No-background-tracking assertion (P16-T04, B-BR-L02/L04; EMP-GPS-002 EDR-323).
# Browsing and route preview use one-shot requests. Only the four explicitly
# started location foreground services may subscribe to updates. Guidance can
# use high-accuracy fused location or GPS, and the two recorders use GPS. The
# organization trip tracking service (owner decision EDR-271) has one pinned
# subscription, starts only after consuming the visible trip screen's grant,
# is never sticky, and no boot receiver or background permission exists.
[[ -d "$ROOT/app/src/main" && -d "$ROOT/data/src/main" ]] || fail "missing Android location guard source roots"
if grep -rn "ACCESS_BACKGROUND_LOCATION" "$ROOT/app/src/main" "$ROOT/data/src/main" 2>/dev/null; then
    fail "background location permission found in shipped sources"
fi
# Pin both the only physical subscription source and its foreground-only callers.
python3 - "$ROOT" <<'PYLOC' || fail "unexpected continuous location source, consumer, precision or cadence"
from pathlib import Path
import re
import sys

root = Path(sys.argv[1])
app = root / "app/src/main/kotlin/com/anpfuel/app"
provider = app / "location/AndroidPositionSource.kt"
owner = app / "location/ForegroundLocations.kt"
wiring = app / "AnpFuelApplication.kt"
guidance = app / "ui/map/GuidanceService.kt"
tracking = app / "ui/enterprise/tracking/OrganizationTrackingService.kt"
personal = [app / "ui/map/TripRecordingService.kt", app / "ui/driver/work/DriverGpsService.kt"]


def require(condition, where):
    if not condition:
        raise SystemExit(f"Location policy violated in {where}")


for base in (root / "app/src/main", root / "data/src/main"):
    for path in base.rglob("*"):
        if path.suffix not in {".kt", ".java"}:
            continue
        code = path.read_text()
        if path != provider:
            require(not re.search(r"requestLocationUpdates|requestUpdates\s*\(", code), path)
        if path not in (provider, owner, *personal):
            require(not re.search(r"\b(?:AndroidPositionSource|PositionSource|PositionMode)\b", code), path)
        if path not in (guidance, wiring, owner):
            require(not re.search(r"\bForegroundLocations\b", code), path)

source = provider.read_text()
calls = [line.strip() for line in source.splitlines() if re.search(r"requestLocationUpdates|requestUpdates\s*\(", line)]
require(calls == [
    "LocationManagerCompat.requestLocationUpdates(service, selected, request, listener, Looper.getMainLooper())",
    "LocationManagerCompat.requestLocationUpdates(service, LocationManager.GPS_PROVIDER, request, listener, Looper.getMainLooper())",
], provider)
for line in (
    "mode != PositionMode.COARSE -> LocationManager.GPS_PROVIDER",
    "Build.VERSION.SDK_INT >= 31 && manager.allProviders.contains(LocationManager.FUSED_PROVIDER) ->",
    "LocationManager.FUSED_PROVIDER",
    "else -> LocationManager.NETWORK_PROVIDER",
    "var selected = provider(service, mode)",
    "if (mode == PositionMode.GUIDE && Build.VERSION.SDK_INT >= 31 && service.isProviderEnabled(LocationManager.FUSED_PROVIDER)) {",
    "selected = LocationManager.FUSED_PROVIDER",
    "if (mode != PositionMode.GUIDE || selected == LocationManager.GPS_PROVIDER) throw error",
    "val priority = if (mode == PositionMode.COARSE) LocationRequestCompat.QUALITY_BALANCED_POWER_ACCURACY",
    "else LocationRequestCompat.QUALITY_HIGH_ACCURACY",
    "val request = LocationRequestCompat.Builder(mode.intervalMillis)",
    ".setMinUpdateIntervalMillis(mode.intervalMillis).setQuality(priority).build()",
):
    require(sum(row.strip() == line for row in source.splitlines()) == 1, provider)
require(len(re.findall(r"\bselected\s*=(?!=)", source)) == 2, provider)
leases = owner.read_text()
for fragment in (
    "GUIDE(1_000), SHARED(1_000), RECORD(AppLocationLeases.RECORD_MILLIS), COARSE(5_000), PERSONAL(2_000)",
    "acquire(LocationConsumer.GUIDANCE, Client(PositionMode.GUIDE, status, accept))",
    "acquire(LocationConsumer.TRACKING, Client(if (precise) PositionMode.RECORD else PositionMode.COARSE, {}, accept))",
    "if (consumers.size == 2) PositionMode.SHARED else client.mode",
    "sample.elapsedRealtimeNanos - previous < client.mode.intervalMillis * 1_000_000L",
):
    require(leases.count(fragment) == 1, owner)
bridge = wiring.read_text()
for statement in (
    "const val RECORD_MILLIS = TrackingSamplingPolicy.REQUEST_MILLIS",
    "private val book = LocationLeaseCoordinator()",
    "private val positions by lazy { ForegroundLocations.forApp(application) }",
    "positions.record(precise) { point ->",
    "OrganizationTrackingHost.Installed(trackingRuntime, trackingService, enterpriseQueueSource, AppRecordingSource(this))",
):
    require(bridge.count(statement) == 1, wiring)
require(bridge.count(".record(") == 1 and ".guide(" not in bridge, wiring)
for path in personal:
    code = path.read_text()
    require(code.count("positions.listen(PositionMode.PERSONAL,") == 1 and code.count(".listen(") == 1, path)
require(guidance.read_text().count("positions.guide(") == 1, guidance)
if tracking.exists():
    require(tracking.read_text().count("positions.record(precise = precision == LocationPermission.PRECISE)") == 1, tracking)
PYLOC
guidance_block=$(awk '/GuidanceService/ {found=1} found {print} found && /\/>/ {exit}' "$ROOT/app/src/main/AndroidManifest.xml")
if ! grep -q 'android:exported="false"' <<<"$guidance_block" || ! grep -q 'foregroundServiceType="location"' <<<"$guidance_block"; then
    fail "GuidanceService must stay a non-exported location foreground service"
fi
driver_gps_block=$(awk '/DriverGpsService/ {found=1} found {print} found && /\/>/ {exit}' "$ROOT/app/src/main/AndroidManifest.xml")
if ! grep -q 'foregroundServiceType="location"' <<<"$driver_gps_block"; then
    fail "DriverGpsService must stay a location foreground service"
fi
trip_block=$(awk '/TripRecordingService/ {found=1} found {print} found && /\/>/ {exit}' "$ROOT/app/src/main/AndroidManifest.xml")
if ! grep -q 'android:exported="false"' <<<"$trip_block" || ! grep -q 'foregroundServiceType="location"' <<<"$trip_block"; then
    fail "TripRecordingService must stay a non-exported location foreground service"
fi
if grep -rn "BOOT_COMPLETED\|LOCKED_BOOT_COMPLETED" "$ROOT/app/src/main" "$ROOT/data/src/main" 2>/dev/null; then
    fail "boot receiver found in shipped sources (no location work may start at boot)"
fi
tracking="$ROOT/app/src/main/kotlin/com/anpfuel/app/ui/enterprise/tracking/OrganizationTrackingService.kt"
tracking_block=$(awk '/OrganizationTrackingService"/ {found=1} found {print} found && /\/>/ {exit}' "$ROOT/app/src/main/AndroidManifest.xml")
if [[ -n "$tracking_block" || -f "$tracking" ]]; then
    [[ -f "$tracking" ]] || fail "OrganizationTrackingService is declared without its pinned source"
    sampling="$ROOT/domain/src/main/kotlin/com/anpfuel/domain/enterprise/tracking/TrackingBuffer.kt"
    if ! grep -Fxq '    const val REQUEST_MILLIS = 3_000L' "$sampling" ||
       ! grep -Fxq '    const val ROUTINE_MILLIS = REQUEST_MILLIS' "$sampling"; then
        fail "OrganizationTrackingService must request three-second GPS (precise) or five-second fused/network (approximate) updates"
    fi
    if grep -nE 'START_STICKY|START_REDELIVER_INTENT' "$tracking" || ! grep -Fq 'return START_NOT_STICKY' "$tracking"; then
        fail "OrganizationTrackingService must never be restarted by the system"
    fi
    if ! grep -Fq 'val granted = gate.consume(partition, sessionId)' "$ROOT/application/src/main/kotlin/com/anpfuel/application/enterprise/tracking/TrackingCollector.kt" 2>/dev/null; then
        fail "organization tracking must consume the visible trip screen's start grant"
    fi
    if ! grep -q 'android:exported="false"' <<<"$tracking_block" || ! grep -q 'foregroundServiceType="location"' <<<"$tracking_block" ||
       grep -q 'android:exported="true"' <<<"$tracking_block"; then
        fail "OrganizationTrackingService must stay a non-exported location foreground service"
    fi
fi
ios_location_sources="$(grep -rnE --include='*.swift' 'requestAlwaysAuthorization|startUpdatingLocation|allowsBackgroundLocationUpdates|showsBackgroundLocationIndicator|startMonitoringSignificantLocationChanges|CLBackgroundActivitySession|CLLocationUpdate|liveUpdates|CLMonitor' "$ROOT/iosApp/Sources" 2>/dev/null || true)"
while IFS= read -r match; do
    case "$match" in
        '') ;;
        *requestAlwaysAuthorization*) fail "Always authorization found in shipped iOS sources" ;;
        "$ROOT/iosApp/Sources/AnpFuelShell/ActiveNavigationLocation.swift:"*) ;;
        *) fail "continuous location found outside active iOS navigation and driver sessions" ;;
    esac
done <<< "$ios_location_sources"
pass "iOS location updates are limited to active navigation and driver sessions"

# MOBILE_ROOT may point to a synthetic tree for the shell guards. The Python
# suites require the complete repository and run when checking the real tree.
if [[ "$ROOT" -ef "$SCRIPT_ROOT" ]]; then
    (
        cd "$ROOT"
        python3 -m unittest -v scripts.tests.test_ios_app_integrity scripts.tests.test_ios_localization
    ) || fail "iOS integrity or localization checks failed"
    pass "iOS project integrity and localization catalogs"
fi

if [[ "$MODE" == "static" ]]; then
    echo "check-mobile: static-only ok"
    exit 0
fi

echo "== mobile full mode (toolchain-gated) =="
if command -v java >/dev/null 2>&1 && [[ -n "${ANDROID_HOME:-}" || -d "$ROOT/local.properties" || -d "$HOME/Android/Sdk" ]]; then
    echo "-- Android baseline --"
    (cd "$ROOT" && ./gradlew :domain:test :application:test :data:testDebugUnitTest :app:testDebugUnitTest :app:assembleDebug --no-daemon) \
        || fail "Android baseline failed"
    pass "Android baseline green"
else
    echo "SKIP: Android baseline needs JDK + SDK (absent here); run it at task level/phase exit — SKIP is not evidence"
fi

if command -v swift >/dev/null 2>&1; then
    echo "-- Swift suite --"
    (cd "$ROOT/iosApp" && swift test) || fail "Swift suite failed"
    pass "Swift suite green"
else
    echo "SKIP: Swift toolchain absent (macOS + Xcode 26.4 required); BLOCKED until Mac access — SKIP is not evidence"
fi

echo "check-mobile: full ok (executed checks passed; SKIPs above are outstanding work, not green)"
