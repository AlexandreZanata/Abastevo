#pragma once

#include <cstddef>
#include <cstdint>
#include <optional>
#include <vector>

namespace road {

constexpr std::size_t maxPoints = 100000;
constexpr int maxStops = 4096;
constexpr std::size_t maxLegs = 32768;

struct Leg {
    int from, to, seconds;
    double meters;
};

// Edge indices refer to the caller's previews, preserving alternative-leg identity.
std::vector<int> fastest(int count, int from, int to, const std::vector<Leg>& legs);

struct Point {
    double lat, lon;
};

struct Fix {
    Point position;
    double accuracy, speed, bearing;
    int64_t nanos;
};

struct Frame {
    Point position, camera;
    double bearing, speed, remaining, traveled, percent, lateral, lookAhead;
    int zoom, segment;
    bool offRoute, snapped, hasBearing;

    // On the location bridge, zero is reserved for an unknown course.
    double bridgeCourse() const { return hasBearing && bearing == 0 ? 360 : bearing; }
};

class Navigator final {
public:
    bool bind(const std::vector<Point>& path, double meters);
    // The caller sets relocated for a fix confirmed by the two before it.
    std::optional<Frame> update(const Fix& fix, int64_t now, bool relocated = false);

private:
    struct Segment {
        Point start, delta;
        double scaleX, length, prefix, heading;
        int index;
        Point point(double fraction) const;
        double lineDistance(Point p) const;
    };
    struct Projection {
        double along, lateral;
    };

    const Segment& at(double along) const;
    Projection nearest(const Fix& fix, double lower, double upper) const;
    std::optional<Projection> passage(const Fix& fix, double lower, std::optional<double> course) const;
    std::optional<Projection> relocate(const Fix& fix) const;
    void deviation(bool far, bool near, int64_t time);

    std::vector<Segment> segments_;
    double length_ = 0, meters_ = 0, along_ = 0, speed_ = 0;
    std::optional<double> heading_;
    std::optional<Fix> previous_;
    int64_t lastSnap_ = 0, candidateSince_ = 0;
    double anchorAccuracy_ = 0;
    int streak_ = 0, zoom_ = 0;
    bool off_ = false, relocated_ = false;
};

} // namespace road
