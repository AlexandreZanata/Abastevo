# Pinned CoMaps release builder

This is the owned MAP-14 builder. Local extraction acceptance is recorded in
MAP-14_ENGINE_GATE
and its exact receipt; static build tools do not run or certify Android runtime.
Upstream: `4587b8ad4d12c9f59982709fdaf03cc925948827` (Apache-2.0 core).
Preserve the upstream LICENSE/NOTICE and the separate transitive/asset audit.

## Why the source patch is necessary

The pinned SDK CMake 3.22.1 Clang module appends `-fuse-ld=gold` for IPO when
the legacy NDK toolchain leaves `CMAKE_ANDROID_NDK_VERSION` unset. NDK r28c
uses LLD and does not ship LLVMgold.so. Adding an earlier `-fuse-ld=lld` does
not fix the trailing IPO option. `AbastevoAndroidLld.cmake` removes only the
obsolete gold IPO option for NDK >=22 and retains ThinLTO for C and C++.
Release linking strips unshipped debug/symbol metadata before computing its
build ID, allowing identical native bytes across independent source paths.

`ndk-r28-lld.patch` records the root fix and the earlier explicit LLD/16 KB
SDK settings. It never modifies generated Ninja files or the diagnostic map
checker. Apply it only to the exact pin; preserve unrelated source edits.

## Build and consume

Use a prepared local source checkout with every pinned submodule and generated
map/style assets, the installed SDK/NDK, and a complete JDK 21 (a JRE alone is
insufficient). The builder is offline and refuses wrong pins or patch drift.

```sh
JAVA_HOME=/data/dev/java/candidates/java/current \
  bash scripts/maps/build-comaps-aar.sh \
    --source /data/dev/src/comaps-4587b8ad \
    --sdk /data/dev/android/sdk/Sdk \
    --output /tmp/abastevo-comaps-release-arm64 --abi arm64-v8a

JAVA_HOME=/data/dev/java/candidates/java/current \
  ./gradlew :app:assembleDebug :app:verifyReleaseApkSize \
    -PcomapsSdkDir=/tmp/abastevo-comaps-release-arm64 --offline --console=plain
```

For the all-device release, build the second ABI and merge the two verified
candidates (the merge script checks identical classes/manifest and writes
`multi-build.json`):

```sh
JAVA_HOME=/data/dev/java/candidates/java/current \
  bash scripts/maps/build-comaps-aar.sh \
    --source /data/dev/src/comaps-4587b8ad \
    --sdk /data/dev/android/sdk/Sdk \
    --output /tmp/abastevo-comaps-release-armv7 --abi armeabi-v7a

python3 scripts/maps/merge-comaps-aars.py \
  --arm64 /tmp/abastevo-comaps-release-arm64 \
  --armv7 /tmp/abastevo-comaps-release-armv7 \
  --output /tmp/abastevo-comaps-release-multi
```

The output contains the actual `sdk-release.aar`, its verified unpacked
contents, `build.json`, the source patch, runtime diff, submodule pins and build
log. The verifier refuses debug/hybrid classes, incorrect minSdk/ABI,
unstripped native libraries and misaligned 64-bit LOAD segments. The adapter
consumes the upstream release BuildConfig; it must not generate a duplicate
class or remove that class from the AAR. Consumer keep rules preserve JNI
class/member names while the final symbol-specific audit remains pending.

No patch to files under `.cxx`/`build.ninja`, debug-JAR/release-.so mixing,
ignored linker failure, algorithm substitution or changed size gate is needed.
The recorded user-approved APK budget remains 80 MiB.

## Patch reapplication and rollback

The builder accepts the pinned source revision and its pinned submodules.
Use the upstream preparation steps, including the Boost headers and generated
assets. The host needs a C++20 compiler with UBSan and GNU-compatible linker
section collection. The builder applies the patches in source-offer order,
accepts previously applied patches, then independently replays the full stack
and compares all touched files. To undo the changes in a disposable prepared
tree, run the following from the Abastevo repository root. Use a fresh tree
if any check fails.

```sh
(
  set -eu
  : "${COMAPS_SOURCE:?Set COMAPS_SOURCE to the isolated SDK checkout}"
  for change in route-camera-heading guidance-render-queue responsive-startup \
      explicit-guidance-voice private-diagnostics ndk-r28-lld
  do
    patch="$PWD/maps/engine/upstream/$change.patch"
    git -C "$COMAPS_SOURCE" apply --reverse --check "$patch"
    git -C "$COMAPS_SOURCE" apply --reverse "$patch"
  done
)
```

A changed upstream SHA or ABI set invalidates the audit, notices, SBOM and T08
runtime evidence; rebuild and re-audit from the new pin.

## Notices, SBOM and endpoint audit

```sh
python3 scripts/maps/audit-comaps-release.py \
  --source /data/dev/src/comaps-4587b8ad \
  --candidate /tmp/abastevo-comaps-release-arm64 \
  --out /tmp/abastevo-comaps-release-arm64/audit.json \
  --notices-dir /tmp/abastevo-comaps-release-arm64/notices \
  --sbom /tmp/abastevo-comaps-release-arm64/sbom.cdx.json
```

The audit covers 193 submodules and 22 vendored `3party` directories, resolves
`glm` (MIT), `just_gtfs` (MIT upstream) and the source-header/vendored licenses,
writes a CycloneDX 1.5 SBOM and a 231-license-file notice bundle, and classifies the
native endpoint strings. Resource admission is hash-pinned in `resource-admission.json`: 193 admitted
assets, Code2000/KhmerOS excluded, full notices embedded. Missing SDK localized
entries inherit explicit base/default fallbacks; existing translations remain.
The runtime scan expands compressed Java/JNI entries and fails on unknown
endpoints, credential patterns or license gaps. The distributed build input now carries a [source-access offer](../vendor/SOURCE_OFFER.md),
exact submodule pins, notices and SBOM. Any later public app/map distribution
must preserve and fulfill its own corresponding source/data obligations.

## Accepted artifact and test matrix

Persistent merged candidate:
`/data/dev/artifacts/abastevo-map-engine/d2ec37881ede4e22`.
SHA-256 `d2ec37881ede4e2288e1a929f01a1eabab193e7a6d518c76ff4342f085f2b10c`.
Both ARM AAR/classes/core comparisons pass in independent checkouts. Prepared
style/atlas inputs are explicit, pinned inputs in the evidence manifest.
Use the official source preparation scripts with its compatible Python venv
(protobuf 3.20.3), Boost bootstrap/headers and Serbian/desktop string generation;
never copy native `.cxx` or build outputs to impersonate a clean source build.
The prepared asset hashes are verified before admission.

Accepted native environments: ARM64 on an actual 16 KB API35 emulator through
the Android native bridge/OpenGLES3, and ARM32 on API30 through the native
bridge/Vulkan with Mesa Lavapipe. Four native rotations and Activity collection
pass on each; three ARM32 process restarts pass. ARM32 OpenGL recreation caused
host-emulator crashes in attempted configurations and is not accepted. The
receipt retains the precise environments; do not infer all-device certification.
The isolated official 37.2.12 emulator download/hash is recorded for repetition;
no global emulator upgrade or proprietary test-image component enters the APK.

The SDK surface must use `MapViewHelper.create` with an AndroidX lifecycle
owner, after readiness. It forwards create/start/resume/pause/stop and pauses
before buffer teardown. The adapter keeps the application core across surfaces;
construct one engine per application process. Future map UI and retained
MAP-15 integration work are listed in the current resume, not new owner gates.

For Android Ed25519, the pinned core already compiles
`libs/platform/crypto/ed25519_monocypher.cpp` and
`3party/monocypher/monocypher-ed25519.c`. The implementation route for MAP-15
is to expose that verifier behind an injected Abastevo port, without requiring
the platform Java Ed25519 provider or reimplementing cryptography. Its pinned
Monocypher source offers BSD-2-Clause (or CC0); retain the chosen BSD notices
and audit the shipped files. Before accepting the bridge, test exact Go-signed
manifest bytes, RFC 8032 vectors, altered message/key/signature, wrong lengths,
untrusted key IDs and key rotation on API 26. Do not use Java provider presence
as proof or treat this design choice as an already implemented verifier.

Room/download implementation is also an engineering task, not a pending human
choice: reuse the current database and add the next append-only migration after
checking the actual schema head, with crash/disk-full/cancellation tests.

## MAP-22 privacy revision

The MAP-22 build input was `9cdd3cda00e1025a4ba986bd385f07cf013b0584b41c9c14091ba2b4277c352c`.
It retained the same source/submodule/resource pins and added
[private-diagnostics.patch](private-diagnostics.patch): native and Java SDK
log sinks suppress GPS, route and exception payloads, including native assertion
fallbacks. Generic SDK diagnostics, native assertion source points and route error codes remain available.
See MAP-22 evidence for that revision's actual runtime matrix.

## MAP-23 explicit-guidance revision

The explicit-guidance input was `7ad828883c4aca8afc46601ea98ed340db5056cbc61df2e1896d8916d98d6837`
(40,063,612 bytes; `classes.jar`
`071120e96b1c27be14d166183dd96b37751119fc4da45c74cb76a3647e0ee66a`;
`arm64-v8a` `bb2aed7bdbc26e52fc90d0cfc0cf05e01b2e7aab96119b7f2e1d01533ba1c45b`;
`armeabi-v7a` `7d61b573c6a15bcb1bd7de463ec420a02b716f88c872099ff7d8e901f3fba842`).
It retains the same source/submodule/resource pins and adds
[explicit-guidance-voice.patch](explicit-guidance-voice.patch): the SDK no
longer auto-initializes Android TTS at startup and exposes
`TtsPlayer.configureNativeNotifications` so the host enables native turn
instruction text only during explicit foreground guidance. No cloud voice or
background tracking is added.
That builder applied the first three patches; actual release AARs for both ABIs are
verified/admitted before merge. No resource/endpoint/license gate is bypassed.
See MAP-23 evidence for this revision's actual runtime matrix; the earlier MAP-14
comparison and acceptance above describe the prior artifact, not a new clean-clone
comparison or production certification.

## Responsive startup

The responsive startup build used `b4d8bd3d1506d1a8e4ea7f699aa0c173fad7fd14d9648eb8fa107f9a138db902`
(40,071,671 bytes; `classes.jar`
`6ed9e9a3cc1292c5d8ce94120199b82dc3694d1ab77bb94b4727097360899afc`;
`arm64-v8a` `d9a2fecfbc768742078dd2a8ded522e7e3c15ee6b3069efabdd33eda79a1fbb0`;
`armeabi-v7a` `4b1bdbe158c0c5250e24ee4489237a8e8b35de1ca2939c08b532a9c900a61613`).
It preserves the MAP-23 assets, third-party licenses and explicit voice policy.
The app notice includes the current license alongside the original MIT text.
The fourth [startup patch](responsive-startup.patch) constructs the framework
on a worker. Thread checks for objects created in that scope change owner
exactly once. The Java bridge queues native tasks until UI binding finishes.
On terminal failure the JNI bridge frees queued and future tasks without invoking them.
The builder checks ownership, ordering and disposal on the host before compiling each ABI.
Run the [cold-start scenario](../ROUTING.md#b-br-nav-03--keep-input-responsive-during-a-cold-start)
in its own app process. A passing build alone does not prove responsiveness
or production hardware acceptance.

## Guidance render queue

The current build input is `dd882eb3e9c715dc72f7bb545232a5b64479fc66dccd099b728705d0de2cd6e6`
(40,071,814 bytes). The upstream and submodule pins, `classes.jar`, notices and
resources are unchanged from responsive startup. Only these two shared
libraries differ inside the AAR.

- `arm64-v8a` SHA-256 `906e1f5454422e3c67466cc3d5e17aae5776bf12fee76e51e38d8741bf27ea26`
- `armeabi-v7a` SHA-256 `82fc4ceaa62c61861c1e8a1ae50b9a02d7bb9f9eea5640a5ba89b3b5483b2e5c`

The fifth [patch](guidance-render-queue.patch) bounds the extra work a busy
frame can perform while following a route. It preserves the order of the
existing message queue. No new service, library, location source, permission,
logging or tracking is introduced. The sixth [patch](route-camera-heading.patch) handles coincident points and
zero distance at a maneuver. It preserves the last heading when neither
the route geometry nor a GPS bearing can supply a direction.

The builder reconstructs all 16 affected files from the pin and the six
patches, compares their bytes and runs the same C++ queue contract as [the navigation tests](../test-navigation.sh). Use
[BUC-NAV-07](../ROUTING.md#buc-nav-07--follow-a-street-through-a-busy-intersection)
for the Android replay. On a prepared checkout with Boost headers, the
builder also runs [camera tests](../../../scripts/maps/test-route-camera.sh)
using the actual CoMaps geometry, both with and without fast math. The
fourth patch now omits the voice initialization already applied by the third.
A fresh source tree and a previously prepared one must produce the same
initialization code. Recheck the
[release requirements](../../../docs/operations/map-release-review.md)
against the new artifact before distribution.
