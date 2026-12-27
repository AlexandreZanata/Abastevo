#!/usr/bin/env bash
# Host contracts never need an Android device or a network connection.
set -euo pipefail
cd "$(dirname "$0")"
case "${1:-}" in
    ""|--android) ;;
    *) echo "usage: $0 [--android]" >&2; exit 2 ;;
esac
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
compiler="${CXX:-g++}"
# Exercise the actual SDK policy from the patch without downloading upstream.
patch_path="$PWD/upstream/guidance-render-queue.patch"
git -C "$work" apply --include='libs/drape_frontend/route_frame_budget.hpp' "$patch_path"
"$compiler" -std=c++17 -Wall -Wextra -Werror -pedantic -I"$work/libs" \
    -g -O1 -fno-omit-frame-pointer -no-pie -fsanitize=address,undefined -fno-sanitize-recover=all \
    ../../scripts/maps/test-route-frame.cpp -o "$work/route-frame"
ASAN_OPTIONS=detect_leaks=1 "$work/route-frame"

common=(-std=c++17 -Wall -Wextra -Werror -pedantic -Isrc/main/cpp
    src/main/cpp/navigator.cpp src/test/cpp/navigator_test.cpp)
"$compiler" "${common[@]}" -g -O1 -fno-omit-frame-pointer -no-pie \
    -fsanitize=address,undefined -fno-sanitize-recover=all -o "$work/contracts"
ASAN_OPTIONS=detect_leaks=1 "$work/contracts"
"$compiler" "${common[@]}" -O2 -o "$work/benchmark"
"$work/benchmark" --benchmark

if [[ "${1:-}" == --android ]]; then
    sdk="${ANDROID_HOME:?Set ANDROID_HOME to the Android SDK}"
    ndk="$sdk/ndk/27.0.12077973"
    tools="$sdk/cmake/3.22.1/bin"
    readelf="$ndk/toolchains/llvm/prebuilt/linux-x86_64/bin/llvm-readelf"
    for abi in arm64-v8a armeabi-v7a; do
        "$tools/cmake" -G Ninja -S src/main/cpp -B "$work/$abi" \
            -DCMAKE_MAKE_PROGRAM="$tools/ninja" -DCMAKE_BUILD_TYPE=Release \
            -DCMAKE_TOOLCHAIN_FILE="$ndk/build/cmake/android.toolchain.cmake" \
            -DANDROID_PLATFORM=android-26 -DANDROID_ABI="$abi" \
            -DANDROID_SUPPORT_FLEXIBLE_PAGE_SIZES=ON -DANDROID_STL=c++_static
        "$tools/cmake" --build "$work/$abi" --parallel 2
        lib="$work/$abi/libabastevo_navigation.so"
        "$readelf" -lW "$lib" | awk '
            $1=="LOAD" { print; seen++; if ($NF != "0x4000") bad=1 }
            END { exit (bad || !seen) }'
        symbols=$("$readelf" --dyn-syms -W "$lib")
        for method in create destroy advance fastest; do
            grep -q "Java_com_anpfuel_maps_engine_NavigationJni_${method}$" <<< "$symbols"
        done
        echo "$abi ready for JNI, 16 KiB ELF LOAD alignment verified"
    done
fi
