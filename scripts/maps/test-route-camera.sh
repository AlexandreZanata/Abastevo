#!/usr/bin/env bash
# Compile the camera arithmetic verbatim without initializing a GPU or Android.
set -euo pipefail
source_dir=$(realpath "${1:?Provide the patched CoMaps source tree}")
libs=$source_dir/libs
controller=$libs/drape_frontend/my_position_controller
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
{
  sed -n '/^struct NavigationContext$/,/^};$/p' "$controller.hpp"
  sed -n '/^double constexpr kLookaheadTimeSpeedRatio/,/^}$/p' "$controller.cpp"
  cat <<'CPP'
double CameraDirection(NavigationContext const & navigationContext, location::GpsInfo const & info, double previous)
{
  bool const glueArrowInRouting = navigationContext.m_isNavigable;
  auto SetRouteDirection = [&previous](double angle) { previous = angle; };
CPP
  sed -n '/^  if (glueArrowInRouting/,/^  }$/p' "$controller.cpp"
  printf '  return previous;\n}\n'
} > "$work/camera.inc"
for mode in -fno-fast-math -ffast-math; do
  c++ -std=c++20 -DRELEASE -O2 "$mode" -fsanitize=undefined,float-divide-by-zero -fno-sanitize-recover=all \
    -ffunction-sections -fdata-sections -Wl,--gc-sections -I"$work" -I"$libs" -isystem "$source_dir/3party/boost" -I"$source_dir" \
    "$(dirname "$0")/test-route-camera.cpp" "$libs"/geometry/{angles,mercator,distance_on_sphere}.cpp \
    -o "$work/check"
  "$work/check"
done
