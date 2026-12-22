#!/usr/bin/env bash
# A clean virtual phone without network, for the device tests in CI and on a Linux host with KVM.
#
#   scripts/android/emulator.sh start   create the phone and wait until it is ready
#   scripts/android/emulator.sh stop    stop it
#
# The phone stays in airplane mode: a test run must not depend on a remote server or send requests to one.
# The system image carries the ARM translation that the APK needs, which ships only ARM code.
set -euo pipefail

: "${ANDROID_HOME:?set ANDROID_HOME to the Android SDK}"
image="system-images;android-36;google_apis;x86_64"
name="${EMULATOR_NAME:-abastevo-device-tests}"
port="${EMULATOR_PORT:-5580}"
log="${EMULATOR_LOG:-${TMPDIR:-/tmp}/$name.log}"
serial="emulator-$port"
# Without this the tool that creates the phone follows XDG_CONFIG_HOME, which GitHub sets, and the emulator does not.
export ANDROID_AVD_HOME="${ANDROID_AVD_HOME:-$HOME/.android/avd}"

phone() { "$ANDROID_HOME/platform-tools/adb" -s "$serial" "$@"; }

case "${1:-}" in
  start)
    mkdir -p "$ANDROID_AVD_HOME"
    echo no | "$ANDROID_HOME/cmdline-tools/latest/bin/avdmanager" --silent create avd --force --name "$name" --package "$image" --device pixel_6
    nohup "$ANDROID_HOME/emulator/emulator" -avd "$name" -port "$port" -no-window -no-audio -no-boot-anim -no-snapshot -no-metrics \
      -gpu swiftshader -camera-back none -camera-front none -memory 4096 -cores 4 -partition-size 4096 >"$log" 2>&1 &
    emulator=$!
    until [ "$(phone shell getprop sys.boot_completed 2>/dev/null | tr -d '\r')" = 1 ]; do
      if ! kill -0 "$emulator" 2>/dev/null || [ "$SECONDS" -gt 420 ]; then
        tail -n 40 "$log" >&2
        echo "the virtual phone did not start" >&2
        exit 1
      fi
      sleep 2
    done
    phone shell cmd connectivity airplane-mode enable
    for scale in window_animation_scale transition_animation_scale animator_duration_scale; do
      phone shell settings put global "$scale" 0
    done
    # The dialog of a slow system process would cover the app. A crash of the app still fails its test.
    phone shell settings put global hide_error_dialogs 1
    phone shell input keyevent KEYCODE_WAKEUP
    phone shell wm dismiss-keyguard
    echo "$serial is ready after ${SECONDS}s: $(phone shell getprop ro.product.cpu.abilist | tr -d '\r')"
    ;;
  stop)
    phone emu kill
    ;;
  *)
    sed -n '2,8p' "$0" >&2
    exit 2
    ;;
esac
