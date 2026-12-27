#!/usr/bin/env bash
# Build the pinned MAP-14 candidate. This does not certify ENGINE_GATE.
set -euo pipefail

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
source_dir="" sdk_dir="" output_dir="" abi=arm64-v8a jobs=3
usage() {
  echo "Usage: $0 --source DIR --sdk DIR --output NEW_DIR [--abi arm64-v8a|armeabi-v7a|x86_64] [--jobs N]" >&2
  exit 2
}
while (($#)); do
  case "$1" in
    --source|--sdk|--output|--abi|--jobs)
      (($# >= 2)) || usage
      case "$1" in
        --source) source_dir=$2 ;;
        --sdk) sdk_dir=$2 ;;
        --output) output_dir=$2 ;;
        --abi) abi=$2 ;;
        --jobs) jobs=$2 ;;
      esac
      shift 2 ;;
    *) usage ;;
  esac
done
[[ -n "$source_dir" && -n "$sdk_dir" && -n "$output_dir" ]] || usage
[[ "$jobs" =~ ^[1-9][0-9]*$ ]] || usage
case "$abi" in
  arm64-v8a) arch=arm64 ;;
  armeabi-v7a) arch=arm32 ;;
  x86_64) arch=x86_64 ;;
  *) usage ;;
esac
[[ ! -e "$output_dir" ]] || { echo "Output already exists; choose a new directory" >&2; exit 2; }
source_dir=$(realpath "$source_dir")
sdk_dir=$(realpath "$sdk_dir")
pin=4587b8ad4d12c9f59982709fdaf03cc925948827
[[ $(git -C "$source_dir" rev-parse HEAD) == "$pin" ]] || { echo "Wrong CoMaps source revision" >&2; exit 2; }
ndk="$sdk_dir/ndk/28.2.13676358"
[[ -x "$sdk_dir/cmake/3.22.1/bin/cmake" && -f "$ndk/source.properties" ]] || { echo "Pinned NDK/CMake missing" >&2; exit 2; }
[[ -n "${JAVA_HOME:-}" && -x "$JAVA_HOME/bin/javac" ]] || { echo "JAVA_HOME must point to a complete JDK 21" >&2; exit 2; }
"$JAVA_HOME/bin/javac" -version 2>&1 | grep -Eq '^javac 21([.]|$)' || { echo "JDK 21 required" >&2; exit 2; }
patch_file="$repo_root/maps/engine/upstream/ndk-r28-lld.patch"
privacy_patch="$repo_root/maps/engine/upstream/private-diagnostics.patch"
voice_patch="$repo_root/maps/engine/upstream/explicit-guidance-voice.patch"
startup_patch="$repo_root/maps/engine/upstream/responsive-startup.patch"
render_patch="$repo_root/maps/engine/upstream/guidance-render-queue.patch"
camera_patch="$repo_root/maps/engine/upstream/route-camera-heading.patch"
patches=("$patch_file" "$privacy_patch" "$voice_patch" "$startup_patch" "$render_patch" "$camera_patch")
for applied_patch in "${patches[@]}"; do
  if git -C "$source_dir" apply --check "$applied_patch" 2>/dev/null; then
    git -C "$source_dir" apply "$applied_patch"
  elif ! git -C "$source_dir" apply --reverse --check "$applied_patch" 2>/dev/null; then
    echo "Source differs from the recorded patch; preserve local changes and reconcile them first" >&2
    exit 2
  fi
done
submodules=$(git -C "$source_dir" submodule status --recursive)
if grep -Eq '^[-+U]' <<< "$submodules"; then
  echo "Initialize all pinned submodules; mismatched revisions are refused" >&2
  exit 2
fi

work_dir=$(mktemp -d)
trap 'rm -rf "$work_dir"' EXIT
printf '%s\n' "$submodules" > "$work_dir/submodules.txt"
# Reconstruct all touched files from the public pin. A reverse check on a
# prepared tree can hide overlapping edits or changes outside patch hunks.
mapfile -t originals < <(sed -n 's|^--- a/||p' "${patches[@]}" | sort -u)
mapfile -t targets < <(sed -n 's|^+++ b/||p' "${patches[@]}" | sort -u)
(( ${#originals[@]} && ${#targets[@]} )) || { echo "Missing patch paths" >&2; exit 2; }
check_dir="$work_dir/checked"
mkdir "$check_dir"
git -C "$source_dir" archive "$pin" -- "${originals[@]}" | tar -x -C "$check_dir"
for patch in "${patches[@]}"; do
  git -C "$check_dir" apply --no-index "$patch"
done
for file in "${targets[@]}"; do
  cmp "$source_dir/$file" "$check_dir/$file" || { echo "Source differs from the public patches: $file" >&2; exit 2; }
done
# Capture added files too. An unstaged new file is absent from git diff HEAD.
git -C "$source_dir" diff --binary "$pin" -- "${targets[@]}" > "$work_dir/runtime-source.diff"
for file in "${targets[@]}"; do
  if ! git -C "$source_dir" ls-files --error-unmatch -- "$file" >/dev/null 2>&1; then
    git -C "$source_dir" diff --binary --no-index -- /dev/null "$file" >> "$work_dir/runtime-source.diff" || [[ $? == 1 ]]
  fi
done
echo "Verified ${#targets[@]} source files against ${#patches[@]} public patches"
c++ -std=c++17 -Wall -Wextra -Werror -I"$source_dir/libs" \
  "$repo_root/scripts/maps/test-route-frame.cpp" -o "$work_dir/test-route-frame"
"$work_dir/test-route-frame"
bash "$repo_root/scripts/maps/test-route-camera.sh" "$source_dir"
c++ -DRELEASE -std=c++20 -pthread -I"$source_dir/libs" -I"$source_dir" \
  "$source_dir/libs/base/thread_checker.cpp" "$repo_root/scripts/maps/test-startup-ownership.cpp" \
  -o "$work_dir/test-startup-ownership"
"$work_dir/test-startup-ownership"
bash "$repo_root/scripts/maps/test-startup-tasks.sh" --source "$source_dir"
export ANDROID_HOME="$sdk_dir" ANDROID_SDK_ROOT="$sdk_dir"
(
  cd "$source_dir/android"
  ./gradlew :sdk:assembleRelease "-P$arch" -PpropMinSdkVersion=26 "-Pnjobs=$jobs" \
    --offline --no-daemon --max-workers=2 --console=plain
) > "$work_dir/build.log" 2>&1 || { cat "$work_dir/build.log" >&2; exit 1; }

# The verifier publishes only the actual Gradle release AAR, never a debug AAR
# with a manually replaced .so. Invalid artifacts leave no output directory.
python3 "$repo_root/scripts/maps/verify-comaps-aar.py" --raw-build-input \
  --aar "$source_dir/android/sdk/build/outputs/aar/sdk-release.aar" \
  --abi "$abi" --ndk "$ndk" --output "$work_dir/raw"
cp "$source_dir/LICENSE" "$source_dir/NOTICE" "$source_dir/data/copyright.html" "$work_dir/raw/"
python3 "$repo_root/scripts/maps/audit-comaps-release.py" \
  --source "$source_dir" --candidate "$work_dir/raw" --out "$work_dir/core-audit.json" \
  --notices-dir "$work_dir/notices" --sbom "$work_dir/sbom.cdx.json"
python3 "$repo_root/scripts/maps/prepare-comaps-assets.py" \
  --aar "$work_dir/raw/sdk-release.aar" --notices "$work_dir/notices" \
  --profile "$repo_root/maps/engine/upstream/resource-admission.json" --output "$work_dir/admitted.aar" > "$work_dir/resources.json"
python3 "$repo_root/scripts/maps/verify-comaps-aar.py" \
  --aar "$work_dir/admitted.aar" --abi "$abi" --ndk "$ndk" --output "$output_dir"
cp "$work_dir/build.log" "$work_dir/submodules.txt" "$work_dir/runtime-source.diff" "$output_dir/"
cp "${patches[@]}" "$output_dir/"
cp "$source_dir/LICENSE" "$source_dir/NOTICE" "$output_dir/"
if [[ -f "$source_dir/data/copyright.html" ]]; then cp "$source_dir/data/copyright.html" "$output_dir/"; fi
printf 'Candidate ready: -PcomapsSdkDir=%s\nThis builder checks static inputs only; consult the versioned MAP-14 acceptance receipt for runtime/gate status.\n' "$(realpath "$output_dir")"

python3 "$repo_root/scripts/maps/audit-comaps-release.py" \
  --source "$source_dir" --candidate "$output_dir" --out "$output_dir/audit.json" \
  --sbom "$output_dir/sbom.cdx.json" --require-admitted
