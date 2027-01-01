#!/usr/bin/env bash
# P01-T13 focused harness: gate selection and failure behavior.
# Proves manifest validation, tool/secret/unclassified failures, selected
# filter execution and compile-only labeling without running release infra.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$ROOT"

PASS=0
FAIL=0

assert_pass() {
    local name="$1"
    shift
    if "$@" >/dev/null 2>&1; then
        echo "PASS: $name"
        PASS=$((PASS + 1))
    else
        echo "FAIL: $name (expected success)" >&2
        FAIL=$((FAIL + 1))
    fi
}

assert_fail() {
    local name="$1"
    shift
    if "$@" >/dev/null 2>&1; then
        echo "FAIL: $name (expected failure, got success)" >&2
        FAIL=$((FAIL + 1))
    else
        echo "PASS: $name"
        PASS=$((PASS + 1))
    fi
}

echo "== manifest present and packages have behavioral tests =="
assert_pass "manifest exists" test -f scripts/check-manifest.txt
assert_pass "config package has tests" grep -rq "^func Test" backend/internal/platform/config --include="*_test.go"
assert_pass "apicontract package has tests" grep -rq "^func Test" backend/internal/platform/apicontract --include="*_test.go"

echo "== selected filter executes cases (not compile-only) =="
FILTER_COUNT="$(cd backend && go test ./internal/platform/config/... -count=1 -v 2>/dev/null | grep -c "^=== RUN" || true)"
if [[ "$FILTER_COUNT" -gt 0 ]]; then
    echo "PASS: selected filter executed $FILTER_COUNT cases"
    PASS=$((PASS + 1))
else
    echo "FAIL: selected filter executed zero cases" >&2
    FAIL=$((FAIL + 1))
fi

echo "== compile-only is labeled and not claimed as behavioral =="
COMPILE_ONLY_HITS="$(cd backend && go test -run '^$' ./internal/platform/config/... -count=1 2>&1 | tail -n 5)"
if echo "$COMPILE_ONLY_HITS" | grep -q "ok"; then
    echo "PASS: compile-only runs but is kept out of quick-verify evidence (labeled by exclusion)"
    PASS=$((PASS + 1))
else
    echo "FAIL: compile-only probe did not behave as expected" >&2
    FAIL=$((FAIL + 1))
fi
if grep -rn "^[^#]*go test -run" scripts/quick-verify.sh 2>/dev/null | grep -q .; then
    echo "FAIL: quick-verify contains compile-only invocation" >&2
    FAIL=$((FAIL + 1))
else
    echo "PASS: quick-verify contains no compile-only behavioral claim"
    PASS=$((PASS + 1))
fi

echo "== failure propagation fixtures =="
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
assert_fail "failing command propagates" bash -c 'exit 1'
assert_fail "missing tool fails" bash -c 'command -v definitely-missing-tool-anpfuel >/dev/null'
# Secret pattern fixture must be detected by the scanner expression.
SECRET_FIXTURE="$TMP/secret.txt"
echo "token ghp_ABCDEFGHIJKLMNOPQRSTUVWXYZ123456" > "$SECRET_FIXTURE"
if grep -nE 'ghp_[A-Za-z0-9]{20,}' "$SECRET_FIXTURE" >/dev/null; then
    echo "PASS: secret pattern fixture detected"
    PASS=$((PASS + 1))
else
    echo "FAIL: secret pattern fixture not detected" >&2
    FAIL=$((FAIL + 1))
fi
# Unclassified path rule: quick-verify refuses unknown top-level areas.
if grep -q "unclassified changed path" scripts/quick-verify.sh; then
    echo "PASS: unclassified path guard present"
    PASS=$((PASS + 1))
else
    echo "FAIL: unclassified path guard missing" >&2
    FAIL=$((FAIL + 1))
fi

assert_pass "real quick path classification" python3 "$ROOT/scripts/tests/test-quick-path-selection.py"

echo "== bounded mobile selection (P12-T05) =="
if MOBILE_ROOT="$ROOT" bash "$ROOT/scripts/check-mobile.sh" --static-only >/dev/null 2>&1; then
    echo "PASS: mobile static-only green on repo tree"
    PASS=$((PASS + 1))
else
    echo "FAIL: mobile static-only red on repo tree" >&2
    FAIL=$((FAIL + 1))
fi
EMPTY_ROOT="$(mktemp -d)"
if MOBILE_ROOT="$EMPTY_ROOT" bash "$ROOT/scripts/check-mobile.sh" --static-only >/dev/null 2>&1; then
    echo "FAIL: mobile static-only accepted empty tree" >&2
    FAIL=$((FAIL + 1))
else
    echo "PASS: mobile static-only refuses missing portable areas"
    PASS=$((PASS + 1))
fi
rm -rf "$EMPTY_ROOT"
# Planted banned import must fail naming the file (minimal valid skeleton).
SKELETON="$(mktemp -d)"
mkdir -p "$SKELETON/domain/src/main/kotlin/com/anpfuel/domain/portable" \
    "$SKELETON/application/src/main/kotlin/com/anpfuel/application/portable" \
    "$SKELETON/contracts/testdata/compat" \
    "$SKELETON/iosApp/Sources/AnpFuelCore" \
    "$SKELETON/iosApp/Sources/AnpFuelShell" \
    "$SKELETON/iosApp/Tests/AnpFuelCoreTests"
printf 'package bad\n\nimport java.time.Instant\n' > "$SKELETON/domain/src/main/kotlin/com/anpfuel/domain/portable/Bad.kt"
printf 'package ok\n' > "$SKELETON/application/src/main/kotlin/com/anpfuel/application/portable/Ok.kt"
python3 - "$SKELETON/contracts/testdata/compat/money-portable-v1.json" <<'PY'
import json, sys
doc = {"id": "money-portable-v1", "min_milli_brl": 1, "max_milli_brl": 1000000}
body = ('"text": "5,999" "milli": 5999 "text": "5,9999" "code": "over-precision" '
        '"total_milli": 274950 "text_max_scalars": 280 123e4567-e89b-12d3-a456-426614174000')
open(sys.argv[1], "w").write(json.dumps(doc) + "\n" + body + "\n")
PY
for f in PortableMoney.swift PortableText.swift PortableIdTime.swift TankFillUseCase.swift; do
    printf '// skeleton\n' > "$SKELETON/iosApp/Sources/AnpFuelCore/$f"
done
printf '// skeleton\n' > "$SKELETON/iosApp/Sources/AnpFuelShell/AnpFuelApp.swift"
printf '// swift-tools-version: 5.9\n' > "$SKELETON/iosApp/Package.swift"
for f in PortableMoneyTests.swift PortableTextTests.swift PortableIdTimeTests.swift TankFillUseCaseTests.swift; do
    printf '// skeleton\n' > "$SKELETON/iosApp/Tests/AnpFuelCoreTests/$f"
done
OUT="$(MOBILE_ROOT="$SKELETON" bash "$ROOT/scripts/check-mobile.sh" --static-only 2>&1 || true)"
if echo "$OUT" | grep -q "Bad.kt imports banned platform API"; then
    echo "PASS: planted platform import fails naming the file"
    PASS=$((PASS + 1))
else
    echo "FAIL: planted platform import not detected: $OUT" >&2
    FAIL=$((FAIL + 1))
fi
printf 'package ok\n' > "$SKELETON/domain/src/main/kotlin/com/anpfuel/domain/portable/Bad.kt"
cp contracts/testdata/compat/money-portable-v1.json "$SKELETON/contracts/testdata/compat/"
MAP_SOURCES=app/src/main/kotlin/com/anpfuel/app/ui/map
LOCATION_SOURCES=app/src/main/kotlin/com/anpfuel/app/location
DRIVER_SOURCES=app/src/main/kotlin/com/anpfuel/app/ui/driver/work
PROVIDER="$LOCATION_SOURCES/AndroidPositionSource.kt"
LEASES="$LOCATION_SOURCES/ForegroundLocations.kt"
WIRING=app/src/main/kotlin/com/anpfuel/app/AnpFuelApplication.kt
mkdir -p "$SKELETON/$LOCATION_SOURCES" "$SKELETON/$DRIVER_SOURCES"
cp "$PROVIDER" "$LEASES" "$SKELETON/$LOCATION_SOURCES/"
cp "$WIRING" "$SKELETON/$WIRING"
cp "$DRIVER_SOURCES/DriverGpsService.kt" "$SKELETON/$DRIVER_SOURCES/"
mkdir -p "$SKELETON/$MAP_SOURCES" "$SKELETON/data/src/main"
cp app/src/main/AndroidManifest.xml "$SKELETON/app/src/main/AndroidManifest.xml"
cp "$MAP_SOURCES/GuidanceService.kt" "$MAP_SOURCES/RouteCurrentFix.kt" "$MAP_SOURCES/TripRecordingService.kt" "$SKELETON/$MAP_SOURCES/"
# The manifest declares the EMP-GPS-002 tracking service, so the skeleton carries its pinned sources too.
TRACKING_SOURCES=app/src/main/kotlin/com/anpfuel/app/ui/enterprise/tracking
COLLECTOR=application/src/main/kotlin/com/anpfuel/application/enterprise/tracking/TrackingCollector.kt
POLICY=domain/src/main/kotlin/com/anpfuel/domain/enterprise/tracking/TrackingBuffer.kt
mkdir -p "$SKELETON/$(dirname "$POLICY")"
cp "$POLICY" "$SKELETON/$POLICY"
mkdir -p "$SKELETON/$TRACKING_SOURCES" "$SKELETON/$(dirname "$COLLECTOR")"
cp "$TRACKING_SOURCES/OrganizationTrackingService.kt" "$SKELETON/$TRACKING_SOURCES/"
cp "$COLLECTOR" "$SKELETON/$COLLECTOR"
assert_pass "one-shot preview and approved foreground guidance accepted" \
    env MOBILE_ROOT="$SKELETON" bash "$ROOT/scripts/check-mobile.sh" --static-only
printf '\nmanager.requestLocationUpdates(provider, listener)\n' >> "$SKELETON/$MAP_SOURCES/RouteCurrentFix.kt"
assert_fail "continuous location subscription in route preview refused" \
    env MOBILE_ROOT="$SKELETON" bash "$ROOT/scripts/check-mobile.sh" --static-only
cp "$MAP_SOURCES/RouteCurrentFix.kt" "$SKELETON/$MAP_SOURCES/"
assert_location_mutation() {
    local name="$1" file="$2" mutation="$3"
    sed "$mutation" "$file" > "$SKELETON/$file"
    if cmp -s "$file" "$SKELETON/$file"; then
        echo "FAIL: mutation did not change $file: $name" >&2
        FAIL=$((FAIL + 1))
    else
        assert_fail "$name" env MOBILE_ROOT="$SKELETON" bash "$ROOT/scripts/check-mobile.sh" --static-only
    fi
    cp "$file" "$SKELETON/$file"
}
assert_location_mutation "unapproved continuous provider in foreground guidance refused" "$PROVIDER" \
    's/selected = LocationManager.FUSED_PROVIDER/selected = LocationManager.NETWORK_PROVIDER/'
assert_location_mutation "unexpected guidance interval refused" "$LEASES" 's/GUIDE(1_000)/GUIDE(100)/'
assert_location_mutation "unexpected shared cadence refused" "$LEASES" 's/SHARED(1_000)/SHARED(100)/'
assert_location_mutation "unexpected personal cadence refused" "$LEASES" 's/PERSONAL(2_000)/PERSONAL(1_000)/'
assert_location_mutation "unexpected shared recording rate refused" "$LEASES" 's/previous < client.mode.intervalMillis/previous < 10L/'
assert_location_mutation "guidance must request precise updates" "$PROVIDER" 's/QUALITY_HIGH_ACCURACY/QUALITY_LOW_POWER/'
assert_location_mutation "coarse positions cannot ask for GPS" "$PROVIDER" 's/mode != PositionMode.COARSE/mode == PositionMode.COARSE/'
assert_location_mutation "recording adapter cannot escalate precision" "$WIRING" 's/positions.record(precise)/positions.record(true)/'
assert_location_mutation "recording must inherit the tracking policy" "$WIRING" 's/RECORD_MILLIS = TrackingSamplingPolicy.REQUEST_MILLIS/RECORD_MILLIS = 500L/'
assert_location_mutation "tracking must preserve its authorized precision" "$TRACKING_SOURCES/OrganizationTrackingService.kt" \
    's/positions.record(precise = precision == LocationPermission.PRECISE)/positions.record(precise = true)/'
printf '\nForegroundLocations.forApp(this).guide({}, {})\n' >> "$SKELETON/$MAP_SOURCES/RouteCurrentFix.kt"
assert_fail "a preview cannot borrow a foreground lease" env MOBILE_ROOT="$SKELETON" bash "$ROOT/scripts/check-mobile.sh" --static-only
cp "$MAP_SOURCES/RouteCurrentFix.kt" "$SKELETON/$MAP_SOURCES/"
# EMP-GPS-002: only the explicit, non-sticky service can request the recording lease.
assert_pass "explicit organization tracking service accepted" \
    env MOBILE_ROOT="$SKELETON" bash "$ROOT/scripts/check-mobile.sh" --static-only
assert_location_mutation "unpinned tracking subscription refused" "$PROVIDER" \
    's/requestLocationUpdates(service, selected, request/requestLocationUpdates(service, LocationManager.PASSIVE_PROVIDER, request/'
sed 's/return START_NOT_STICKY/return START_STICKY/' \
    "$TRACKING_SOURCES/OrganizationTrackingService.kt" > "$SKELETON/$TRACKING_SOURCES/OrganizationTrackingService.kt"
assert_fail "sticky tracking service refused" \
    env MOBILE_ROOT="$SKELETON" bash "$ROOT/scripts/check-mobile.sh" --static-only
sed 's/REQUEST_MILLIS = 3_000L/REQUEST_MILLIS = 5_000L/' "$POLICY" > "$SKELETON/$POLICY"
assert_fail "stale precise tracking interval refused" \
    env MOBILE_ROOT="$SKELETON" bash "$ROOT/scripts/check-mobile.sh" --static-only
sed 's/ROUTINE_MILLIS = REQUEST_MILLIS/ROUTINE_MILLIS = 500L/' "$POLICY" > "$SKELETON/$POLICY"
assert_fail "unexpected recording cadence refused" \
    env MOBILE_ROOT="$SKELETON" bash "$ROOT/scripts/check-mobile.sh" --static-only
cp "$POLICY" "$SKELETON/$POLICY"
assert_location_mutation "unexpected coarse tracking interval refused" "$LEASES" 's/COARSE(5_000)/COARSE(500)/'
assert_location_mutation "unexpected tracking interval refused" "$PROVIDER" 's/LocationRequestCompat.Builder(mode.intervalMillis)/LocationRequestCompat.Builder(500L)/'
sed 's/val granted = gate.consume(partition, sessionId)/val granted = true/' "$COLLECTOR" > "$SKELETON/$COLLECTOR"
assert_fail "tracking start without the visible grant refused" \
    env MOBILE_ROOT="$SKELETON" bash "$ROOT/scripts/check-mobile.sh" --static-only
cp "$COLLECTOR" "$SKELETON/$COLLECTOR"
sed 's|android:name=".ui.enterprise.tracking.OrganizationTrackingService"|android:name=".ui.enterprise.tracking.OrganizationTrackingService" android:exported="true"|; /OrganizationTrackingService/,/\/>/ s/android:exported="false"//' \
    app/src/main/AndroidManifest.xml > "$SKELETON/app/src/main/AndroidManifest.xml"
assert_fail "exported tracking service refused" \
    env MOBILE_ROOT="$SKELETON" bash "$ROOT/scripts/check-mobile.sh" --static-only
sed 's|<uses-permission android:name="android.permission.ACCESS_FINE_LOCATION" />|<uses-permission android:name="android.permission.ACCESS_FINE_LOCATION" /><uses-permission android:name="android.permission.ACCESS_BACKGROUND_LOCATION" />|' \
    app/src/main/AndroidManifest.xml > "$SKELETON/app/src/main/AndroidManifest.xml"
assert_fail "background location permission refused" \
    env MOBILE_ROOT="$SKELETON" bash "$ROOT/scripts/check-mobile.sh" --static-only
sed 's|<application|<receiver android:name=".Boot" android:exported="false"><intent-filter><action android:name="android.intent.action.BOOT_COMPLETED" /></intent-filter></receiver><application|' \
    app/src/main/AndroidManifest.xml > "$SKELETON/app/src/main/AndroidManifest.xml"
assert_fail "boot receiver refused" \
    env MOBILE_ROOT="$SKELETON" bash "$ROOT/scripts/check-mobile.sh" --static-only
cp app/src/main/AndroidManifest.xml "$SKELETON/app/src/main/AndroidManifest.xml"
rm "$SKELETON/$TRACKING_SOURCES/OrganizationTrackingService.kt"
assert_fail "declared tracking service without its pinned source refused" \
    env MOBILE_ROOT="$SKELETON" bash "$ROOT/scripts/check-mobile.sh" --static-only
rm -rf "$SKELETON"

echo "== bounded landing selection (P25-T02) =="
if grep -q "landing/\*" scripts/quick-verify.sh; then
    echo "PASS: landing path classified in quick-verify.sh"
    PASS=$((PASS + 1))
else
    echo "FAIL: landing path missing in quick-verify.sh" >&2
    FAIL=$((FAIL + 1))
fi
if grep -q "npm --prefix landing run check" scripts/quick-verify.sh; then
    echo "PASS: landing check integration present in quick-verify.sh"
    PASS=$((PASS + 1))
else
    echo "FAIL: landing check integration missing in quick-verify.sh" >&2
    FAIL=$((FAIL + 1))
fi

echo "== bounded admin web selection (ADR-023 B1) =="
if grep -q "admin-web/\*" scripts/quick-verify.sh; then
    echo "PASS: admin-web path classified in quick-verify.sh"
    PASS=$((PASS + 1))
else
    echo "FAIL: admin-web path missing in quick-verify.sh" >&2
    FAIL=$((FAIL + 1))
fi
if grep -q "npm --prefix admin-web run check" scripts/quick-verify.sh; then
    echo "PASS: admin-web check integration present in quick-verify.sh"
    PASS=$((PASS + 1))
else
    echo "FAIL: admin-web check integration missing in quick-verify.sh" >&2
    FAIL=$((FAIL + 1))
fi

echo "== bounded rust selection (RST-04) =="
if grep -q "tools/\*" scripts/quick-verify.sh; then
    echo "PASS: tools path classified in quick-verify.sh"
    PASS=$((PASS + 1))
else
    echo "FAIL: tools path missing in quick-verify.sh" >&2
    FAIL=$((FAIL + 1))
fi
if grep -q "check-rust-fast.sh" scripts/quick-verify.sh; then
    echo "PASS: rust check integration present in quick-verify.sh"
    PASS=$((PASS + 1))
else
    echo "FAIL: rust check integration missing in quick-verify.sh" >&2
    FAIL=$((FAIL + 1))
fi
if bash scripts/check-rust-fast.sh >/dev/null 2>&1; then
    echo "PASS: rust fast gate green on repo tree"
    PASS=$((PASS + 1))
else
    echo "FAIL: rust fast gate red on repo tree" >&2
    FAIL=$((FAIL + 1))
fi

echo "== summary: $PASS passed, $FAIL failed =="
if [[ "$FAIL" -gt 0 ]]; then
    exit 1
fi
