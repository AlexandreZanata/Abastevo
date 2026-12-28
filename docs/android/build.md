# Local Android build

Instructions for developers to build the Android app on a workstation, following [AGENTS.md](../../AGENTS.md).

For **signed release** artifacts (APK/AAB, Play Store), see [release-build.md](release.md).

## Prerequisites

| Requirement | Version / notes |
|-------------|-----------------|
| JDK | **17** (Temurin recommended) |
| Android SDK | **API 36** (`compileSdk` / `targetSdk`) — see `gradle/libs.versions.toml` |
| `minSdk` | **26** (Android 8.0) |
| Gradle | Wrapper included — run `./gradlew`, do not install Gradle globally |

### Android SDK setup

Create `local.properties` at the repository root (gitignored):

```properties
sdk.dir=/path/to/Android/Sdk
```

Alternatively, set `ANDROID_HOME` (or `ANDROID_SDK_ROOT`) and ensure the SDK platform **android-36** and **build-tools** are installed (Android Studio SDK Manager or `sdkmanager`).

Do **not** commit `local.properties`, keystores, `signing.properties`, or `.env`.

## First-time clone

```bash
git clone https://github.com/AlexandreZanata/Abastevo.git
cd Abastevo
```

Run the full JVM unit test suite (same gate as CI):

```bash
./gradlew test
```

## Compile the app (debug)

The standard local compile command for day-to-day development:

```bash
./gradlew :app:assembleDebug
```

**Output:** `app/build/outputs/apk/debug/app-debug.apk`

### Install on a device or emulator

With USB debugging enabled or an emulator running:

```bash
./gradlew :app:installDebug
```

Then launch **ANP Fuel Prices** from the launcher, or:

```bash
adb shell am start -n com.anpfuel.app/.MainActivity
```

### Faster iteration (compile + install)

```bash
./gradlew :app:installDebug --no-daemon
```

Use `--no-daemon` when you want Gradle to exit after the build (useful in scripts).

## Compile all modules

| Goal | Command |
|------|---------|
| Debug APK only | `./gradlew :app:assembleDebug` |
| All variants (debug + release) | `./gradlew assemble` |
| Full build + unit tests | `./gradlew build` |
| Clean outputs | `./gradlew clean` |

### Per-module compile (no APK)

Useful when working on a single layer:

```bash
./gradlew :domain:compileKotlin
./gradlew :application:compileKotlin
./gradlew :data:compileDebugKotlin
./gradlew :app:compileDebugKotlin
```

Layer boundaries are enforced by Gradle dependencies — see [architecture.md](../architecture/android.md) and [AGENTS.md](../../AGENTS.md).

## Checks before opening a PR

Follow the same workflow as agents and contributors:

2. **Domain terms** — [glossary.md](../product/glossary.md)
3. **Domain tests first** (TDD) — `./gradlew :domain:test`
4. **Full unit suite** — `./gradlew test`
5. **Security scan** — `./gradlew securityCheck`
6. **i18n keys** for every user-visible string (`values/strings.xml`, locale variants)

Optional coverage report for `:domain`:

```bash
./gradlew :domain:jacocoTestReport
# Report: domain/build/reports/jacoco/jacocoTestReport/html/index.html
```

CI on GitHub runs `./gradlew test` on every push and pull request to `main`.

### Device tests

`.github/workflows/android-device.yml` starts the app on a virtual phone for each pull request that changes the Android
sources, and every week. It is not a required check. It has three parts: the screens and the start of the debug app, the
database migrations and storage of `:data`, and the first screens of the minified release build. Three phones share the
screens. A later push of the same pull request that leaves the Android files alone reuses the result
(`scripts/ci-verified-tree.py`); the weekly run always repeats everything.

The same commands run on a Linux host with KVM and `ANDROID_HOME` set:

```bash
sdkmanager --install platform-tools emulator 'system-images;android-36;google_apis;x86_64'
scripts/android/emulator.sh start
export ANDROID_SERIAL=emulator-5580   # never a personal phone: the tests clear the data of the debug app
./gradlew :app:assembleDebug :app:assembleDebugAndroidTest
python3 scripts/android/device_run.py        # 2/3 runs only the second of three parts
./gradlew :data:connectedDebugAndroidTest "$(python3 scripts/android/device_tests.py select data)"
python3 scripts/android/device_tests.py check data
python3 scripts/android/release_start.py app/build/outputs/apk/release/app-release-unsigned.apk
scripts/android/emulator.sh stop
```

- The APK has ARM code only. The `google_apis` image translates it; other images were not tried.
- The phone runs in airplane mode. The signed map tests use a loopback server, a temporary Ed25519 key and synthetic
  packages. AndroidKeyStore signs on devices that support signing only. The app's native verifier checks those signatures
  and rejects modified inputs. The test removes its own alias after each case.
- `scripts/android/device_run.py` gives each class of `:app` a new process and cleared data. The tests of one class share
  them, so a test must not depend on an earlier one or leave anything behind. The classes of `OWN_PROCESS`, such as the
  startup journeys, get a new process and cleared data for every test. A class is never repeated after a failure.
- Fill a field with `typeWithoutKeyboard` unless the keyboard is what the test is about. The real keyboard opens some
  frames after the text and scrolls the page back to the field, and a tap on a button further down is then lost.
- `scripts/android/device_tests.py` holds the selection and the reason for each class that is left out. The map engine,
  navigation, recognition of photos, private company fixtures, GPS, the network and time limits stay outside it, and so
  does the whole `:maps:engine` module, which has no part in the workflow. Run those by hand.
- A new class of `:data` runs by itself. A new class of `:app` or `:maps:engine` must be added to the selection or to the
  list of classes left out, with a reason. Until then the quick verification fails and names it. Add a class to the
  selection only when it passes on the virtual phone without network.

### B-BR-NAV-07 · Require proof of each named offline journey

CI must see passing device results for both first use and a returning driver.
A successful first launch cannot stand in for reaching a station offline. Check
each named method for the station handoff, the company address after a
rotation, the route preview and turn list, the narrow-screen EV planner and
the packaged map credits. These screens use
synthetic data and require neither a map download nor an external application.

#### BUC-NAV-09 · Detect a partial Android device report

Use a clean build directory for the device commands above. The checker reads
all connected test reports, so keep results of other runs outside that directory.
Keep the first launch result and omit the
returning driver from a disposable copy of the XML. The checker must reject
the report even if another method passed twice. Check the same case with a
failed or skipped method. An intact report must pass. The named cases are in
[the device selection](../../scripts/android/device_tests.py) and the negative
controls run with `python3 -m unittest discover -s scripts/android`.

#### BUC-NAV-10 · Read the complete map notice offline

With double-size text, open the credits and scroll to the attribution and
source link. The complete notice must be present as soon as the dialog
appears, including after closing and reopening it. Use the same vendor file
for the compiled string and the packaged asset. Reject a missing or empty
input at build time. Locate the notice by its stable identifier, compare
all whitespace with the packaged file and check that the layout reaches
its end without overflow. Keep dismissal visible throughout.

## Release build (signed)

Debug builds are unsigned and suitable for local testing. Release builds require a keystore and signing config.

```bash
./gradlew assembleRelease bundleRelease   # after signing.properties or env vars
```

Full steps: [release-build.md](release.md).

## Troubleshooting

| Symptom | Fix |
|---------|-----|
| `SDK location not found` | Create `local.properties` with `sdk.dir=...` |
| `Failed to install` | Enable USB debugging; run `adb devices` |
| `compileSdk 35` missing | Install Android SDK Platform 35 in SDK Manager |
| Wrong Java version | `java -version` must report 17; set `JAVA_HOME` |
| Stale build artifacts | `./gradlew clean :app:assembleDebug` |

## Related docs

| Document | Purpose |
|----------|---------|
| [CONTRIBUTING.md](../../CONTRIBUTING.md) | Contributor guide — TDD, layers, i18n, PRs |
| [tech-stack.md](../architecture/android-stack.md) | Libraries and versions (do not substitute) |
| [architecture.md](../architecture/android.md) | Module layout and data flow |
| [release-build.md](release.md) | Signed APK/AAB for distribution |
