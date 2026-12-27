#include "navigator.hpp"

#include <algorithm>
#include <cmath>
#include <functional>
#include <limits>
#include <queue>
#include <iterator>
#include <utility>

namespace road {
namespace {
constexpr double radians = 3.141592653589793 / 180;
constexpr double earth = 6371008.8;
constexpr double scaleY = radians * earth;
constexpr double maxSpeed = 90;
constexpr double settledRoad = 100;
constexpr int64_t second = 1000000000;

double wrap(double value) {
    return std::remainder(value, 360.0);
}

double heading(double value) {
    return value - 360.0 * std::floor(value / 360.0);
}

int zoomFor(double speed) {
    return speed >= 26 ? 15 : speed >= 16 ? 16 : speed >= 6 ? 17 : 18;
}

double snapRadius(double accuracy) {
    return std::clamp(accuracy * 1.5, 12.0, 32.0);
}

bool valid(Point p) {
    return std::abs(p.lat) <= 90 && std::abs(p.lon) <= 180;
}

double distance(Point a, Point b) {
    const auto y = std::sin((b.lat - a.lat) * radians / 2);
    const auto x = std::sin(wrap(b.lon - a.lon) * radians / 2);
    const auto h = y * y + x * x * std::cos(a.lat * radians) * std::cos(b.lat * radians);
    return 2 * earth * std::asin(std::sqrt(std::clamp(h, 0.0, 1.0)));
}

bool valid(const Fix& f, int64_t now) {
    return valid(f.position) && f.accuracy > 0 && f.accuracy <= 50 &&
           f.speed >= 0 && f.speed <= maxSpeed && f.bearing >= 0 && f.bearing <= 360 &&
           f.nanos > 0 && f.nanos <= now && now - f.nanos <= 15 * second;
}
} // namespace

std::vector<int> fastest(int count, int from, int to, const std::vector<Leg>& legs) {
    const auto node = [count](int n) { return n >= 0 && n < count; };
    if (count > maxStops || !node(from) || !node(to) || from == to || legs.size() > maxLegs) return {};
    std::vector<std::vector<int>> exits(count);
    for (std::size_t i = 0; i < legs.size(); ++i) {
        const auto& e = legs[i];
        if (!node(e.from) || !node(e.to) || e.from == e.to || e.seconds <= 0 ||
            !std::isfinite(e.meters) || e.meters <= 0) return {};
        exits[e.from].push_back(static_cast<int>(i));
    }

    using Cost = std::pair<int64_t, double>;
    using Visit = std::pair<Cost, int>;
    std::priority_queue<Visit, std::vector<Visit>, std::greater<Visit>> pending;
    std::vector<Cost> best(count, {std::numeric_limits<int64_t>::max(), 0});
    std::vector<int> parent(count, -1);
    best[from] = {0, 0};
    pending.push({best[from], from});
    while (!pending.empty()) {
        const auto [cost, stop] = pending.top();
        pending.pop();
        if (best[stop] != cost) continue;
        if (stop == to) break;
        for (int index : exits[stop]) {
            const Leg& e = legs[index];
            Cost next{cost.first + e.seconds, cost.second + e.meters};
            if (std::isfinite(next.second) && next < best[e.to]) {
                parent[e.to] = index;
                best[e.to] = next;
                pending.push({next, e.to});
            }
        }
    }
    if (parent[to] < 0) return {};
    std::vector<int> route;
    for (int next = to; next != from; next = legs[parent[next]].from) route.push_back(parent[next]);
    std::reverse(route.begin(), route.end());
    return route;
}

Point Navigator::Segment::point(double fraction) const {
    return {start.lat + fraction * delta.lat, wrap(start.lon + fraction * delta.lon)};
}

double Navigator::Segment::lineDistance(Point p) const {
    const double cross = wrap(p.lon - start.lon) * delta.lat - (p.lat - start.lat) * delta.lon;
    return std::abs(cross) * scaleX * scaleY / length;
}

bool Navigator::bind(const std::vector<Point>& path, double meters) {
    *this = Navigator{};
    if (path.size() < 2 || path.size() > maxPoints || !std::isfinite(meters) || meters <= 0 ||
        !std::all_of(path.begin(), path.end(), [](Point p) { return valid(p); })) return false;
    segments_.reserve(path.size() - 1);
    Point start = path.front();
    for (std::size_t i = 1; i < path.size(); ++i) {
        const Point end = path[i];
        Point delta{end.lat - start.lat, wrap(end.lon - start.lon)};
        const auto scaleX = scaleY * std::cos((start.lat + end.lat) * radians / 2);
        const auto x = scaleX * delta.lon;
        const auto y = scaleY * delta.lat;
        const auto len = std::hypot(x, y);
        if (len < 0.01) continue;
        segments_.push_back({start, delta, scaleX, len, length_, heading(std::atan2(x, y) / radians),
                             static_cast<int>(i - 1)});
        length_ += len;
        start = end;
    }
    meters_ = meters;
    return !segments_.empty();
}

const Navigator::Segment& Navigator::at(double along) const {
    // At a shared vertex use the outgoing edge. The last edge owns the endpoint.
    auto it = std::upper_bound(segments_.begin(), segments_.end(), along,
                               [](double value, const Segment& s) { return value < s.prefix; });
    return *std::prev(it);
}

Navigator::Projection Navigator::nearest(const Fix& f, double lower, double upper) const {
    Projection best{};
    // A late first fix can fall nearer the opposite carriageway and lock the
    // monotonic progress floor to the return. Only compare plausible positions.
    // The bridge sends 0 for an absent course and 360 for true north.
    const bool hasMovingCourse = f.speed >= 1 && f.bearing != 0;
    const bool acquiringWithCourse = !lastSnap_ && hasMovingCourse;
    const double uncertaintyRadius = std::min(f.accuracy, snapRadius(f.accuracy));
    std::optional<Projection> aligned;
    double score = std::numeric_limits<double>::infinity();
    // Consecutive occurrences are distinct even if the path retraces itself.
    // The cumulative length index makes normal updates logarithmic plus a short window.
    const auto* first = &at(lower);
    const auto* last = &at(upper);
    // A repeated street can be traversed in opposite directions between two
    // updates. Trust a reversal only if movement exceeds both accuracy radii,
    // the reported course agrees and the car had time to drive the entire leg.
    double reverseReach = 0;
    if (first != last && previous_ && previous_->nanos == lastSnap_ &&
        f.nanos - lastSnap_ <= 15 * second && hasMovingCourse &&
        std::abs(wrap(first->heading - f.bearing)) >= 135) {
        const auto from = previous_->position;
        const auto east = wrap(f.position.lon - from.lon) * std::cos((from.lat + f.position.lat) * radians / 2);
        const auto north = f.position.lat - from.lat;
        const auto course = std::atan2(east, north) / radians;
        const double uncertainty = previous_->accuracy + f.accuracy;
        if (std::hypot(east, north) * scaleY > std::max(4.0, uncertainty) &&
            std::abs(wrap(course - f.bearing)) <= 45) {
            reverseReach = std::max(speed_, f.speed) * (f.nanos - lastSnap_) / second + uncertainty + 5;
        }
    }
    for (const auto* s = first; s <= last; ++s) {
        const double x = wrap(f.position.lon - s->start.lon) * s->scaleX;
        const double y = (f.position.lat - s->start.lat) * scaleY;
        const double dx = s->delta.lon * s->scaleX;
        const double dy = s->delta.lat * scaleY;
        // The dot product divided by hypot can land one ulp short even at the
        // exact endpoint. Preserve the shared prefix used by at() without
        // pulling any earlier fix into a turn or widening the search window.
        const double projection = x == dx && y == dy ? s->length : (x * dx + y * dy) / s->length;
        const double local = std::clamp(projection,
                                        std::clamp(lower - s->prefix, 0.0, s->length),
                                        std::clamp(upper - s->prefix, 0.0, s->length));
        const double t = local / s->length;
        const double lateral = std::hypot(x - t * dx, y - t * dy);
        const double along = std::clamp(s->prefix + local, lower, upper);
        if (acquiringWithCourse && lateral <= uncertaintyRadius &&
            (!aligned || lateral + 1e-6 < aligned->lateral) &&
            std::abs(wrap(s->heading - f.bearing)) <= 45) {
            aligned = Projection{along, lateral};
        }
        double penalty = lastSnap_ ? std::min(8.0, 0.08 * (along - lower)) : 0.0;
        if (lastSnap_ && s != first && score <= snapRadius(f.accuracy) &&
            std::abs(wrap(first->heading - s->heading)) >= 165 &&
            first->lineDistance(s->point(t)) <= f.accuracy) {
            // Both visits are plausible. The capped distance penalty alone
            // would switch legs on just over eight metres of backward drift.
            if (reverseReach == 0 || along - lower > reverseReach ||
                std::abs(wrap(s->heading - f.bearing)) > 45) continue;
            penalty *= 0.25;
        }
        // Reversing the same segment can change the projection by a few ulps.
        // Prefer its earliest occurrence when scores differ by under a micrometre.
        if (lateral + penalty + 1e-6 < score) {
            best = {along, lateral};
            score = lateral + penalty;
        }
    }
    if (aligned && aligned->along < best.along && best.lateral <= uncertaintyRadius) {
        // At a shared vertex at() chooses the outgoing edge. Check that exact
        // course before overriding the geometric match, including at turns.
        const auto earlier = at(aligned->along).heading;
        const auto later = at(best.along).heading;
        if (std::abs(wrap(later - earlier)) >= 165 &&
            std::abs(wrap(later - f.bearing)) >= 135 &&
            std::abs(wrap(earlier - f.bearing)) <= 45) return *aligned;
    }
    return best;
}

// The first stretch from lower onward within the snap radius, at its closest
// point. With a course, only edges that lead that way count.
std::optional<Navigator::Projection> Navigator::passage(const Fix& f, double lower,
                                                        std::optional<double> course) const {
    std::optional<Projection> best;
    const double radius = snapRadius(f.accuracy);
    const auto* end = segments_.data() + segments_.size();
    for (const auto* s = &at(lower); s != end; ++s) {
        const double x = wrap(f.position.lon - s->start.lon) * s->scaleX;
        const double y = (f.position.lat - s->start.lat) * scaleY;
        const double dx = s->delta.lon * s->scaleX;
        const double dy = s->delta.lat * scaleY;
        const double local = std::clamp((x * dx + y * dy) / s->length,
                                        std::clamp(lower - s->prefix, 0.0, s->length), s->length);
        const double t = local / s->length;
        const double lateral = std::hypot(x - t * dx, y - t * dy);
        const bool fits = lateral <= radius && (!course || std::abs(wrap(s->heading - *course)) <= 45);
        if (fits && (!best || lateral < best->lateral)) {
            best = Projection{std::max(lower, s->prefix + local), lateral};
        }
        if (!fits && best) break;
    }
    return best;
}

std::optional<Navigator::Projection> Navigator::relocate(const Fix& f) const {
    if (f.speed < 1) {
        // Two passages of one street look alike at rest. Wait for a moving fix.
        const auto only = passage(f, 0, std::nullopt);
        if (!only) return std::nullopt;
        const double after = only->along + 2 * snapRadius(f.accuracy);
        if (after < length_ && passage(f, after, std::nullopt)) return std::nullopt;
        return only;
    }
    if (f.bearing != 0) {
        if (const auto next = passage(f, along_, f.bearing)) return next;
        if (const auto earlier = passage(f, 0, f.bearing)) return earlier;
    }
    if (const auto next = passage(f, along_, std::nullopt)) return next;
    return passage(f, 0, std::nullopt);
}

void Navigator::deviation(bool far, bool near, int64_t time) {
    if ((off_ && !near) || (!off_ && !far)) {
        streak_ = 0;
        return;
    }
    if (streak_ == 0) candidateSince_ = time;
    ++streak_;
    if (streak_ >= (off_ ? 2 : 3) && time - candidateSince_ >= (off_ ? second / 2 : 3 * second / 2)) {
        off_ = !off_;
        streak_ = 0;
    }
}

std::optional<Frame> Navigator::update(const Fix& fix, int64_t now, bool relocated) {
    if (segments_.empty() || !valid(fix, now)) return std::nullopt;
    double dt = 0;
    if (previous_) {
        if (fix.nanos <= previous_->nanos) return std::nullopt;
        if (relocated) {
            // The old place says nothing about speed or course. The leg still does.
            previous_.reset();
            relocated_ = true;
        } else {
            dt = (fix.nanos - previous_->nanos) / static_cast<double>(second);
            const double tolerance = fix.accuracy + previous_->accuracy + 5;
            if (distance(previous_->position, fix.position) > dt * maxSpeed + tolerance) return std::nullopt;
        }
    }

    const double since = (fix.nanos - lastSnap_) / static_cast<double>(second);
    const double pace = std::min(maxSpeed, 12 + 1.8 * std::max(speed_, fix.speed));
    const double reach = pace * since + 2 * fix.accuracy + 5;
    const double snap = snapRadius(fix.accuracy);
    // A loop can end closer to a noisy first fix than its start. While the
    // origin is plausible, search the departure corridor before later visits.
    // A first fix received mid-trip still searches the full route.
    const bool atStart = !lastSnap_ && distance(segments_.front().start, fix.position) <= snap;
    const double end = atStart ? std::min(length_, 2 * snap) :
                       lastSnap_ ? std::min(length_, along_ + reach) : length_;
    const auto place = relocated_ ? relocate(fix) : std::nullopt;
    if (place) {
        relocated_ = off_ = false;
        streak_ = 0;
        along_ = place->along;
    }
    // Until a passage is chosen, measure the distance to the whole road.
    const auto match = place ? *place : relocated_ ? nearest(fix, 0, length_) : nearest(fix, along_, end);
    const double outside = std::max(25.0, fix.accuracy * 2);
    double lateral = match.lateral;
    if (lastSnap_ && !relocated_ && fix.speed < 1) {
        // The position of a stopped car can settle behind the held progress. That is still the road.
        lateral = std::min(lateral, nearest(fix, std::max(0.0, along_ - settledRoad), along_).lateral);
    }
    if (dt > 15) streak_ = 0;
    deviation(lateral > outside, match.lateral <= snap, fix.nanos);
    const bool snapped = !relocated_ && !off_ && match.lateral <= snap;
    if (snapped) {
        const bool stationary = !place && lastSnap_ && fix.speed < 1.0 &&
                                match.along - along_ <= fix.accuracy + anchorAccuracy_;
        if (!stationary) {
            along_ = std::min(length_, match.along);
            anchorAccuracy_ = fix.accuracy;
        }
        lastSnap_ = fix.nanos;
    }
    const auto& road = at(along_);
    const Point position = snapped ? road.point((along_ - road.prefix) / road.length) : fix.position;
    if (!previous_ || dt > 15) {
        speed_ = fix.speed;
        zoom_ = zoomFor(speed_);
    } else {
        speed_ += (1 - std::exp(-dt / 1.4)) * (fix.speed - speed_);
        // Leave a 1 m/s margin on both sides of each zoom boundary.
        zoom_ = std::clamp(zoom_, zoomFor(speed_ + 1), zoomFor(speed_ - 1));
    }
    // An absent course is not a turn towards north. Smooth only between known directions.
    if (snapped || (fix.bearing != 0 && (!previous_ || fix.speed >= 1.0))) {
        const double target = snapped ? road.heading : fix.bearing;
        if (!heading_ || !previous_ || dt > 15) {
            heading_ = heading(target);
        } else {
            heading_ = heading(*heading_ + (1 - std::exp(-dt / 0.6)) * wrap(target - *heading_));
        }
    }
    previous_ = fix;

    const double ahead = snapped ? std::min(length_ - along_, std::clamp(12 + speed_ * 4, 18.0, 180.0)) : 0;
    const double center = std::min(length_, along_ + ahead);
    const auto& future = at(center);
    const Point camera = snapped ? future.point((center - future.prefix) / future.length) : position;
    const double fraction = along_ / length_;
    const double traveled = fraction * meters_;
    return Frame{position, camera, heading_.value_or(0), speed_, meters_ - traveled, traveled, 100 * fraction,
                 lateral, ahead, zoom_, road.index, off_, snapped, heading_.has_value()};
}

} // namespace road
