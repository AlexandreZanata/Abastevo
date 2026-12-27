#include "geometry/angles.hpp"
#include "geometry/mercator.hpp"
#include "platform/location.hpp"

#include <algorithm>
#include <array>
#include <bit>
#include <cmath>
#include <cstdint>
#include <iostream>
#include <vector>

namespace df
{
#include "camera.inc"
}

int main()
{
  m2::PointD const vertex(0, 0), north(0, 0.001), west(-0.001, 0);
  int failures = 0;
  auto check = [&](char const * label, std::vector<m2::PointD> points, double turn, double degrees,
                   double expected, bool navigable = true)
  {
    location::GpsInfo info;
    info.m_bearing = degrees;
    df::NavigationContext context(navigable, turn, 14, vertex, std::move(points));
    double const heading = df::CameraDirection(context, info, 1.25);
    auto const bits = std::bit_cast<uint64_t>(heading);
    if (((bits >> 52) & 2047) == 2047 || std::abs(heading - expected) > 1e-8)
    {
      std::cerr << label << ": got " << heading << ", expected " << expected << '\n';
      ++failures;
    }
  };
  check("vertex", {vertex, vertex, north}, 0, 90, math::pi2);
  check("no bearing", {vertex, vertex, north}, 0, -1, 1.25);
  check("no distance", {vertex, north}, -1, 180, math::pi);
  check("coincident samples", {vertex, vertex}, 15, 270, 3 * math::pi2);
  check("one point", {vertex}, 15, -1, 1.25);
  check("empty", {}, 30, 180, math::pi);
  check("missing direction", {}, 30, -1, 1.25);
  check("exit", {vertex, vertex, north}, 30, 90, 0);
  check("west", {vertex, west}, 60, 90, 3 * math::pi2);
  check("not following", {vertex, west}, 60, 90, 1.25, false);
  if (failures)
    return 1;
  std::cout << "Route camera: 10 heading checks passed\n";
}
