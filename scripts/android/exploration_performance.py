#!/usr/bin/env python3
"""Run B-BR-MEX-19 on a fresh offline emulator named abastevo-mex-* only.

Install :app:assembleDebug and :app:assembleDebugAndroidTest artifacts on the
disposable API 36 AVD first. This session reseeds the debug app's local data.
Pass its explicit serial, e.g. python3 scripts/android/exploration_performance.py emulator-5588.
"""
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys

APP = "com.anpfuel.app.debug"
RUNNER = f"{APP}.test/androidx.test.runner.AndroidJUnitRunner"
CLASS = "com.anpfuel.app.startup.ExplorationPerformanceTest"
CATALOG = Path(__file__).resolve().parents[2] / "data/src/main/assets/ibge_municipalities.json"
DIGEST = "00c7ea4f76a6b90b3cdf6427cb5fe210fa4c0c5e95cf6ef5da8d43f606a086a6"


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def launch_time(output, expected, limit):
    state = re.search(r"(?m)^LaunchState:\s+(\w+)", output)
    duration = re.search(r"(?m)^TotalTime:\s+(\d+)", output)
    require("Status: ok" in output and state and state[1] == expected, f"Expected {expected}: {output}")
    require(duration and 0 < int(duration[1]) <= limit, f"{expected} outside 1..{limit} ms: {output}")
    return int(duration[1])


def run(serial):
    require(re.fullmatch(r"emulator-[0-9]{4}", serial), "An explicit emulator serial is required")
    require(hashlib.sha256(CATALOG.read_bytes()).hexdigest() == DIGEST, "Rebaseline the changed catalog")
    adb = str(Path(os.environ["ANDROID_HOME"]) / "platform-tools/adb")

    def phone(*args):
        return subprocess.check_output([adb, "-s", serial, *args], text=True, timeout=150).strip()

    def sh(*args):
        return phone("shell", *args)

    avd = phone("emu", "avd", "name").splitlines()[0]
    require(avd.startswith("abastevo-mex-"), "Use an exclusive disposable abastevo-mex-* AVD")
    require(sh("getprop", "ro.kernel.qemu") == "1" and sh("getprop", "ro.build.version.sdk") == "36",
            "Expected an API 36 emulator")
    require(sh("getprop", "ro.product.cpu.abi") == "x86_64", "Expected the x86_64 image")
    require(sh("settings", "get", "global", "airplane_mode_on") == "1", "Enable airplane mode first")
    for key in ("wifi_on", "mobile_data"):
        require(sh("settings", "get", "global", key) == "0", "Disable Wi-Fi and mobile data first")
    for key in ("window_animation_scale", "transition_animation_scale", "animator_duration_scale"):
        require(float(sh("settings", "get", "global", key)) == 0, "Disable animations first")
    require(len(re.findall(r"(?m)^processor\s*:", sh("cat", "/proc/cpuinfo"))) == 2, "Expected two cores")
    memory = re.search(r"MemTotal:\s+(\d+)", sh("cat", "/proc/meminfo"))
    require(memory and 2_450_000 < int(memory[1]) < 2_625_000, "Expected the API 36 2560 MiB configuration")
    require("1080x2400" in sh("wm", "size") and "420" in sh("wm", "density"), "Expected Pixel 6 display")
    require(RUNNER in sh("pm", "list", "instrumentation"), "Debug instrumentation is missing")
    started = sh("date", "+%s")
    result = sh("am", "instrument", "-w", "-e", "explorationFixture", "disposable-emulator",
                "-e", "class", CLASS, RUNNER)
    require("OK (2 tests)" in result, result)
    log = sh("logcat", "-d", "-T", started + ".000", "-v", "raw", "MexPerformance:I", "*:S")
    metrics = {k: int(v) for k, v in re.findall(r"(\w+)=(\d+)", log)}
    require({"fts_ms", "keystroke_to_result_ms", "first_record_ms", "frame_p95_ms", "cache_read_ms",
             "loopback_headers_max_ms", "pss_kib", "requests", "conditional", "frames"} <= metrics.keys(),
            "Missing instrumentation metrics")
    target = ["-a", "android.intent.action.MAIN", "-c", "android.intent.category.LAUNCHER",
              "-n", f"{APP}/com.anpfuel.app.MainActivity"]
    cold = sh("am", "start", "-S", "-W", *target)
    metrics["cold_draw_ms"] = launch_time(cold, "COLD", 12_000)
    process = sh("pidof", APP)
    # Recreate the activity in its existing process. Resuming an existing instance is HOT.
    warm = sh("am", "start", "-W", "-f", "0x10008000", *target)
    require(process and sh("pidof", APP) == process, "Warm launch changed process")
    metrics["warm_draw_ms"] = launch_time(warm, "WARM", 6_000)
    return metrics


if __name__ == "__main__":
    require(len(sys.argv) == 2, "Pass just the serial of the dedicated emulator")
    print(json.dumps(run(sys.argv[1]), sort_keys=True))
