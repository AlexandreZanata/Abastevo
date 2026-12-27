#include "navigator.hpp"

#include <cassert>
#include <chrono>
#include <cmath>
#include <iostream>
#include <limits>
#include <vector>

namespace {
using namespace road;
constexpr int64_t second = 1000000000;
constexpr double degree = 111195.08;
constexpr double nan = std::numeric_limits<double>::quiet_NaN();
Point point(double east, double north = 0) { return {north / degree, east / degree}; }
bool close(double a, double b) { return std::abs(a - b) < 0.1; }

Frame feed(Navigator& n, int time, Point p, double speed = 10, double bearing = 90) {
    auto frame = n.update({p, 5, speed, bearing, time * second}, time * second);
    assert(frame);
    return *frame;
}

void graph() {
    const std::vector<Leg> legs{{0, 1, 20, 100}, {0, 2, 9, 120}, {2, 1, 6, 80}, {0, 2, 9, 100},
                                {2, 0, 2, 90}, {1, 3, 8, 100}};
    assert((fastest(4, 0, 3, legs) == std::vector<int>{3, 2, 5}));
    const std::vector<Leg> alternatives{{0, 1, 20, 100}, {0, 1, 20, 99}, {0, 1, 20, 99}};
    assert(fastest(2, 0, 1, alternatives) == std::vector<int>{1});
    assert(fastest(2, 1, 0, alternatives).empty());
    assert(fastest(4, 3, 0, legs).empty());
    assert(fastest(4, 0, 0, legs).empty());
    assert(fastest(4, 0, 4, legs).empty());
    for (Leg invalid : std::vector<Leg>{{0, 4, 3, 2}, {0, 1, -1, 1}, {0, 0, 5, 1}, {0, 2, 2, nan}}) {
        auto bad = legs;
        bad.push_back(invalid);
        assert(fastest(4, 0, 1, bad).empty());
    }
    assert(fastest(maxStops + 1, 0, 1, legs).empty());
}

void validation() {
    Navigator n;
    assert(!n.bind({}, 0));
    assert(!n.bind({point(1), point(1)}, 12));
    assert(!n.bind({point(1), {nan, 0}}, 20));
    assert(!n.bind({point(1), point(2)}, nan));
    assert(!n.bind({point(1), point(2)}, 0));
    assert(!n.bind(std::vector<Point>(maxPoints + 1), 1));
    assert(!n.update({point(100), 5, 1, 0, second}, second));
    assert(n.bind({point(0), point(2000)}, 2000));
    auto a = feed(n, 1, point(10));
    assert(a.snapped && close(a.traveled, 10));
    for (auto bad : std::vector<Fix>{
        {point(20), 5, 10, 0, second}, {point(10), 5, 10, 0, 0},
        {point(20), 5, 10, 0, 3 * second}, {point(500), 5, 10, 0, 2 * second},
        {{91, 0}, 5, 10, 0, 2 * second}, {{0, nan}, 5, 10, 0, 2 * second},
        {point(20), 51, 10, 0, 2 * second}, {point(20), 0, 10, 0, 2 * second},
        {point(20), nan, 10, 0, 2 * second}, {point(20), 5, 91, 0, 2 * second},
        {point(20), 5, 10, nan, 2 * second}, {point(20), 5, 10, 361, 2 * second}}) {
        assert(!n.update(bad, 2 * second));
    }
    assert(!n.update({point(20), 5, 10, 0, 2 * second}, 18 * second));
    assert(close(feed(n, 2, point(20)).traveled, 20));
    assert(!n.bind({point(0)}, 20));
    assert(!n.update({point(20), 5, 1, 0, 3 * second}, 3 * second));
}

void progress() {
    Navigator n;
    assert(n.bind({point(0), point(0), point(100), point(100), point(100, 100)}, 220));
    auto a = feed(n, 1, point(10, 3));
    assert(a.snapped && a.segment == 1 && close(a.traveled, 11) && close(a.remaining, 209));
    assert(close(a.percent, 5) && close(a.lateral, 3) && close(a.position.lat * degree, 0));
    assert(close(a.bearing, 90) && a.camera.lon > a.position.lon);
    assert(close(feed(n, 2, point(13), 0).traveled, 11));
    assert(close(feed(n, 3, point(4)).traveled, 11));
    auto fast = feed(n, 6, point(80), 29);
    assert(fast.speed > a.speed && fast.zoom < a.zoom && fast.lookAhead > a.lookAhead);
    assert(fast.camera.lat > 0 && close(fast.camera.lon * degree, 100));
    auto turn = feed(n, 7, point(100, 5), 20);
    assert(turn.segment == 3 && turn.bearing > 0 && turn.bearing < 90);
    auto finish = feed(n, 13, point(100, 100), 15);
    assert(close(finish.percent, 100) && close(finish.remaining, 0) && close(finish.lookAhead, 0));
}

void sharedJunctions() {
    for (int degrees = 1; degrees <= 360; ++degrees) {
        double angle = degrees * std::acos(-1.0) / 180;
        double x = std::sin(angle), y = std::cos(angle);
        auto corner = point(10 * x, 10 * y);
        auto end = point(10 * (x + y), 10 * (y - x));
        int outgoing = (degrees + 89) % 360 + 1;
        for (bool duplicate : {false, true}) {
            std::vector<Point> road{point(0), corner};
            if (duplicate) road.push_back(corner);
            road.push_back(end);
            Navigator n;
            assert(n.bind(road, 20));
            assert(feed(n, 1, point(0), 10, degrees).segment == 0);
            auto before = feed(n, 2, point(9.99 * x, 9.99 * y), 10, degrees);
            assert(before.snapped && before.segment == 0 && before.percent < 50);
            auto at = feed(n, 3, corner, 2, outgoing);
            int next = duplicate ? 2 : 1;
            assert(at.snapped && at.segment == next && close(at.percent, 50));
            assert(std::abs(std::remainder(at.bearing - outgoing, 360.0)) < 20);
            auto arrival = feed(n, 4, end, 10, outgoing);
            assert(arrival.snapped && arrival.segment == next && close(arrival.percent, 100));
        }
    }
}

void crossings() {
    Navigator n;
    assert(n.bind({point(0), point(100), point(0), point(0, 100)}, 300));
    assert(close(feed(n, 1, point(0)).traveled, 0));
    for (int t = 2; t <= 11; ++t) {
        auto f = feed(n, t, point(10 * (t - 1)));
        assert(close(f.traveled, (t - 1) * 10));
    }
    for (int t = 12; t <= 21; ++t) {
        auto f = feed(n, t, point(100 - 10 * (t - 11)), 10, 270);
        assert(close(f.traveled, (t - 1) * 10));
    }
    assert(close(feed(n, 22, point(0, 10), 10, 0).traveled, 210));
    assert(n.bind({point(0), point(0, 80), point(80, 80), point(80), point(0), point(0, -100)}, 420));
    assert(close(feed(n, 1, point(0)).traveled, 0));
    assert(feed(n, 2, point(0, -5)).traveled < 10);
    // A noisy start near the end of a loop must not lock progress to the final street.
    const std::vector<Point> loop{point(0), point(100), point(100, 100), point(0, 100), point(0, 10)};
    assert(n.bind(loop, 390));
    const auto origin = n.update({point(0, 9), 10, 0, 0, second}, second);
    assert(origin && origin->snapped && close(origin->traveled, 0));
    for (int t = 2; t <= 9; ++t) {
        auto f = feed(n, t, point(10 * (t - 1)));
        assert(f.snapped && !f.offRoute && close(f.traveled, (t - 1) * 10));
    }
    // A first fix far from the origin can still acquire an intermediate leg.
    assert(n.bind(loop, 390));
    assert(close(feed(n, 1, point(100, 60)).traveled, 160));
    // The angle crosses true north and the road crosses the longitude seam.
    assert(n.bind({point(2), point(0, 30), point(2, 60)}, 60));
    assert(feed(n, 1, point(2), 10, 358).bearing > 350);
    auto north = feed(n, 4, point(0, 31), 10, 2);
    assert(north.bearing < 10 || north.bearing > 350);
    // At first acquisition choose the earliest traversal of overlapping geometry.
    for (int x = 1; x < 100; ++x) {
        assert(n.bind({point(0), point(100), point(0)}, 200));
        assert(close(feed(n, 1, point(x)).traveled, x));
    }
    assert(n.bind({{0, 179.999}, {0, -179.999}}, 220));
    auto seam = feed(n, 1, {0, 180});
    assert(close(seam.percent, 50) && seam.camera.lon < -179);
}

void hysteresis() {
    Navigator n;
    assert(n.bind({point(0), point(500)}, 500));
    auto start = feed(n, 1, point(20));
    assert(!feed(n, 2, point(20, 48)).offRoute);
    assert(feed(n, 3, point(20)).snapped);
    assert(!feed(n, 4, point(20, 50)).offRoute);
    assert(!feed(n, 5, point(25, 50)).offRoute);
    auto far = feed(n, 6, point(30, 50));
    assert(far.offRoute && !far.snapped && close(far.traveled, start.traveled));
    assert(close(far.position.lat * degree, 50));
    auto near = feed(n, 7, point(35));
    assert(near.offRoute && !near.snapped);
    auto back = feed(n, 8, point(40));
    assert(!back.offRoute && back.snapped && close(back.traveled, 40));
    assert(n.bind({point(0), point(500)}, 500));
    auto outside = feed(n, 1, point(300, 60));
    assert(!outside.snapped && close(outside.traveled, 0));
    assert(close(feed(n, 2, point(300)).traveled, 300));
    // A burst of fast samples must not count as a sustained deviation.
    for (int i = 1; i <= 10; ++i) {
        const int64_t tick = 3 * second + i * second / 20;
        const auto frame = n.update({point(300, 50), 5, 0, 0, tick}, tick);
        assert(frame && !frame->snapped && !frame->offRoute);
    }
    assert(feed(n, 5, point(300, 50)).offRoute);
    assert(feed(n, 6, point(300)).offRoute);
    assert(!feed(n, 7, point(300)).offRoute);

}

void stationaryCar() {
    Navigator n;
    assert(n.bind({point(0), point(500)}, 500));
    auto anchor = feed(n, 1, point(20), 0);
    assert(close(anchor.traveled, 20));
    // Each sample has a five metre accuracy radius. Hold until the two no longer overlap.
    assert(close(feed(n, 2, point(28), 0).traveled, anchor.traveled));
    auto moving = feed(n, 3, point(32), 0);
    assert(close(moving.traveled, 32));
    auto reacquired = feed(n, 22, point(32, 50), 0, 0);
    assert(!reacquired.snapped && close(reacquired.bearing, moving.bearing));
}

// B-BR-NAV-02: the position of a car at rest can settle behind the place it reached.
void stoppedBehindItsProgress() {
    const auto stop = [](double back, double aside, double speed) {
        Navigator n;
        assert(n.bind({point(0), point(5000)}, 5000));
        for (int t = 1; t <= 20; ++t) assert(feed(n, t, point(12 * t), 12).snapped);
        Frame last{};
        for (int t = 21; t <= 110; ++t) {
            const double settled = std::min(1.0, (t - 20) / 12.0);
            const auto f = n.update({point(240 - back * settled, aside * settled), 12, speed, 0, t * second}, t * second);
            assert(f && f->traveled >= 240 - 0.1);
            last = *f;
        }
        return last;
    };
    for (double back : {0.0, 30.0, 45.0, 90.0}) {
        const auto rest = stop(back, 0, 0);
        assert(!rest.offRoute && close(rest.traveled, 240) && close(rest.lateral, 0));
        assert(close(rest.position.lon * degree, back > 18 ? 240 - back : 240));
    }
    // The distance to the road still counts, and so does a place far behind or a moving car.
    const auto aside = stop(45, 40, 0);
    assert(aside.offRoute && close(aside.lateral, 40));
    assert(stop(160, 0, 0).offRoute);
    assert(stop(45, 0, 3).offRoute);
}

void courseContinuity() {
    Navigator n;
    assert(n.bind({point(0), point(500)}, 500));
    const auto east = feed(n, 1, point(20));
    // No bearing outside the corridor, even though the speed sensor is reporting motion.
    const auto gap = feed(n, 2, point(28, 16), 10, 0);
    assert(!gap.snapped && close(gap.bearing, east.bearing));
    assert(close(feed(n, 3, point(36), 10, 0).bearing, east.bearing));
    const auto resume = feed(n, 24, point(44, 16), 10, 0);
    assert(!resume.snapped && close(resume.bearing, east.bearing));
    // True north is a valid new course. The next lost sample holds that measurement.
    const auto north = feed(n, 45, point(52, 16), 10, 360);
    assert(!north.snapped && close(north.bearing, 0));
    assert(close(feed(n, 46, point(60, 16), 10, 0).bearing, north.bearing));

    assert(n.bind({point(0), point(500)}, 500));
    const auto unknown = feed(n, 1, point(20, 16), 10, 0);
    assert(!unknown.snapped && unknown.bridgeCourse() == 0);
    // An unmeasured initial course is not a north-facing starting point for smoothing.
    assert(close(feed(n, 2, point(28), 10, 0).bearing, 90));

    assert(n.bind({point(0), point(0, 500)}, 500));
    assert(feed(n, 1, point(0, 20), 10, 0).bridgeCourse() == 360);
    const auto stopped = feed(n, 2, point(16, 20), 0, 90);
    assert(!stopped.snapped && stopped.bridgeCourse() == 360);
    assert(n.bind({point(0), point(0, 500)}, 500));
    assert(feed(n, 1, point(16, 20), 0, 0).bridgeCourse() == 0);
}

void cameraBands() {
    for (int threshold : {6, 16, 26}) {
        Navigator n;
        assert(n.bind({point(0), point(5000)}, 5000));
        auto zoom = feed(n, 1, point(5), threshold - 0.1).zoom;
        assert(feed(n, 9, point(8 * threshold), threshold + 0.4).zoom == zoom);
        assert(feed(n, 17, point(16 * threshold), threshold + 1.1).zoom == zoom - 1);
        assert(feed(n, 25, point(24 * threshold), threshold - 0.3).zoom == zoom - 1);
        assert(feed(n, 33, point(32 * threshold), threshold - 1.2).zoom == zoom);
        assert(feed(n, 50, point(49 * threshold), threshold + 0.1).zoom == zoom - 1);
    }
}

// The camera keeps this zoom beside the line, so it must follow the speed there too.
void zoomBesideTheLine() {
    Navigator n;
    assert(n.bind({point(0), point(5000)}, 5000));
    assert(feed(n, 1, point(4), 4).zoom == 18);
    int last = 18;
    for (int t = 2; t <= 40; ++t) {
        const auto f = feed(n, t, point(4 + 28 * (t - 1), 16), 28);
        assert(!f.snapped && !f.offRoute && f.zoom <= last);
        last = f.zoom;
    }
    assert(last == 15);
}

void retracedStreet() {
    auto replay = [](int seconds, int speed, int bearing, int east = 58) {
        Navigator n;
        assert(n.bind({point(0), point(100), point(0)}, 200));
        const auto start = n.update({point(64), 2, double(speed), 90, second}, second);
        assert(start && close(start->traveled, 64));
        const auto now = (seconds + 1) * second;
        auto turn = n.update({point(east), 2, double(speed), double(bearing), now}, now);
        assert(turn && turn->snapped);
        return *turn;
    };
    // A missed U-turn with course and movement in agreement and enough elapsed time.
    const auto back = replay(4, 20, 270);
    assert(back.segment == 1 && close(back.traveled, 142));
    // Do not jump visits on inconsistent course or insufficient time.
    assert(replay(4, 20, 90).segment == 0);
    assert(replay(4, 20, 90, 55).segment == 0);
    assert(replay(4, 10, 270, 55).segment == 0);
    assert(replay(1, 5, 270).segment == 0);

    // Movement north without a reported course cannot confirm a U-turn.
    // The JNI bridge sends 0 for missing course and 360 for true north.
    for (double bearing : {0.0, 360.0}) {
        Navigator south;
        assert(south.bind({point(0), point(0, -100), point(0)}, 200));
        const auto outbound = south.update({point(0, -64), 2, 20, 180, second}, second);
        assert(outbound && outbound->segment == 0 && close(outbound->traveled, 64));
        const auto next = south.update({point(0, -58), 2, 20, bearing, 5 * second}, 5 * second);
        assert(next && next->snapped);
        if (bearing == 0) {
            assert(next->segment == 0 && close(next->traveled, 64));
        } else {
            assert(next->segment == 1 && close(next->traveled, 142));
        }
    }

    // Parallel carriageways seven metres apart are distinct at two metre accuracy.
    Navigator divided;
    assert(divided.bind({point(0), point(100), point(100, 7), point(0, 7)}, 207));
    assert(divided.update({point(64), 2, 20, 90, second}, second));
    const auto opposite = divided.update({point(70, 7), 2, 20, 270, 5 * second}, 5 * second);
    assert(opposite && opposite->segment == 2 && close(opposite->traveled, 137));
}

// B-BR-NAV-02: acquisition can happen after leaving the origin's snap radius.
// A noisy fix between opposing carriageways must not lock progress to the return.
void firstMovingFixPrefersEarlierParallelPassageWithMatchingCourse() {
    const std::vector<Point> road{point(0), point(500), point(500, 6), point(0, 6)};
    Navigator n;
    assert(n.bind(road, 1006));
    for (int i = 0; i < 6; ++i) {
        const auto time = (i + 1) * second;
        const auto east = 17 + 10 * i;
        const auto f = n.update({point(east, i == 0 ? 5 : 0), 7, 10, 90, time}, time);
        assert(f && f->snapped && !f->offRoute && f->segment == 0);
        assert(close(f->traveled, east) && close(f->bearing, 90));
        assert(f->camera.lon > f->position.lon && f->percent < 7);
    }

    // Only ambiguous, opposite passages are candidates. Respect a real return,
    // a distinguishable carriageway, and the snap limit even at poor accuracy.
    auto acquire = [&](double accuracy, double speed, double bearing) {
        assert(n.bind(road, 1006));
        const auto f = n.update({point(17, 5), accuracy, speed, bearing, second}, second);
        assert(f && f->snapped);
        return *f;
    };
    assert(acquire(7, 10, 270).segment == 2);
    assert(acquire(2, 10, 90).segment == 2);
    assert(acquire(7, 0, 90).segment == 2);
    assert(acquire(7, 0.9, 90).segment == 2);
    assert(n.bind({point(0), point(500), point(500, 45), point(0, 45)}, 1045));
    const auto far = n.update({point(60, 44), 50, 10, 90, second}, second);
    assert(far && far->snapped && far->segment == 2);

    // A crossing is not an opposing carriageway. Use the outgoing edge at the junction.
    assert(n.bind({point(0), point(500), point(500, 5), point(17, 5), point(17, -100)}, 1093));
    const auto junction = n.update({point(17, 5), 7, 10, 90, second}, second);
    assert(junction && junction->snapped && junction->segment == 3 && close(junction->bearing, 180));

    // The Android bridge reserves zero for missing course and encodes true
    // north as 360. A missing heading must never be interpreted as north.
    for (double bearing : {0.0, 360.0, 359.0, 1.0}) {
        assert(n.bind({point(0), point(0, 500), point(6, 500), point(6)}, 1006));
        const auto f = n.update({point(5, 17), 7, 10, bearing, second}, second);
        assert(f && f->snapped);
        assert(f->segment == (bearing == 0 ? 2 : 0));
        assert(close(f->bearing, bearing == 0 ? 180 : 0));
    }
}

// B-BR-NAV-02: the session guard marks the third displaced fix that agrees with the two before it.
void relocation() {
    const auto send = [](Navigator& n, int time, Point p, double speed, double bearing, bool relocated = false) {
        return n.update({p, 5, speed, bearing, time * second}, time * second, relocated);
    };
    const std::vector<Point> thereAndBack{point(0), point(3000), point(0)};
    for (double speed : {10.0, 22.0}) {
        Navigator n;
        assert(n.bind(thereAndBack, 6000));
        // Three kilometres off the road. An unconfirmed jump leaves the matcher as it was.
        assert(n.update({point(0, 3000), 30, 0, 0, second}, second));
        assert(!send(n, 2, point(speed), speed, 90));
        assert(!send(n, 3, point(2 * speed), speed, 90));
        const auto found = send(n, 4, point(3 * speed), speed, 90, true);
        assert(found && found->snapped && !found->offRoute && found->segment == 0);
        assert(close(found->traveled, 3 * speed) && close(found->bearing, 90));
        const auto next = send(n, 5, point(4 * speed), speed, 90);
        assert(next && next->snapped && close(next->traveled, 4 * speed));
    }

    // A minute without movement ends on the leg of the drive, outbound and on the return.
    for (bool returning : {false, true}) {
        Navigator n;
        assert(n.bind(thereAndBack, 6000));
        const auto place = [returning](double along) { return point(returning ? 3000 - along : along); };
        const double course = returning ? 270 : 90;
        const double origin = returning ? 3000 : 0;
        if (returning) {
            assert(send(n, 1, point(2990), 10, 90));
            assert(send(n, 2, point(3000), 10, 90));
        }
        for (int t = 3; t <= 13; ++t) assert(send(n, t, place(10 * (t - 3)), 10, course));
        for (int t = 14; t <= 73; ++t) {
            const auto frozen = send(n, t, place(100), 10, course);
            assert(frozen && close(frozen->traveled, origin + 100));
        }
        assert(!send(n, 74, place(1420), 22, course));
        const auto found = send(n, 76, place(1464), 22, course, true);
        assert(found && found->snapped && close(found->traveled, origin + 1464));
        assert(found->segment == (returning ? 1 : 0));
    }

    // The wrong position lay further along the same road. Progress returns to the car.
    Navigator ahead;
    assert(ahead.bind(thereAndBack, 6000));
    const auto wrong = send(ahead, 1, point(2500), 20, 90);
    assert(wrong && close(wrong->traveled, 2500));
    const auto recovered = send(ahead, 4, point(60), 20, 90, true);
    assert(recovered && recovered->snapped && recovered->segment == 0 && close(recovered->traveled, 60));

    // A stopped car cannot tell the two legs apart. It stays where it was observed until it moves.
    Navigator stopped;
    assert(stopped.bind(thereAndBack, 6000));
    assert(send(stopped, 1, point(100, 3000), 0, 0));
    const auto waiting = send(stopped, 4, point(1000), 0, 0, true);
    assert(waiting && !waiting->snapped && !waiting->offRoute && close(waiting->position.lon * degree, 1000));
    assert(!send(stopped, 5, point(1000), 0, 0)->snapped);
    const auto moving = send(stopped, 6, point(1010), 10, 90);
    assert(moving && moving->snapped && moving->segment == 0 && close(moving->traveled, 1010));
    // Waiting beside a part of the road that was already driven is not a detour either.
    assert(stopped.bind(thereAndBack, 6000));
    assert(send(stopped, 1, point(2500), 20, 90));
    assert(send(stopped, 4, point(1000), 0, 0, true));
    for (int t = 5; t <= 9; ++t) {
        const auto still = send(stopped, t, point(1000), 0, 0);
        assert(still && !still->snapped && !still->offRoute && close(still->lateral, 0));
    }
    assert(close(send(stopped, 10, point(1010), 10, 90)->traveled, 1010));
    // On a street with a single passage there is nothing to wait for.
    assert(stopped.bind({point(0), point(3000)}, 3000));
    assert(send(stopped, 1, point(100, 3000), 0, 0));
    const auto only = send(stopped, 4, point(1000), 0, 0, true);
    assert(only && only->snapped && close(only->traveled, 1000));

    // Relocated beside the road: a detour is still a detour and the road is found again later.
    Navigator detour;
    assert(detour.bind(thereAndBack, 6000));
    assert(send(detour, 1, point(10), 10, 90));
    assert(!send(detour, 4, point(900, 200), 10, 90, true)->snapped);
    assert(!send(detour, 5, point(910, 200), 10, 90)->offRoute);
    assert(send(detour, 6, point(920, 200), 10, 90)->offRoute);
    const auto back = send(detour, 9, point(950), 10, 90);
    assert(back && back->snapped && !back->offRoute && close(back->traveled, 950));

    // The mark changes only the comparison with the previous place, never the other limits.
    assert(!send(detour, 9, point(950), 10, 90, true));
    assert(!detour.update({point(950), 51, 10, 90, 10 * second}, 10 * second, true));
}

// The current leg onward comes first, with or without a course, and only then an earlier passage.
void relocationKeepsTheLap() {
    // Two laps of one block. The second lap runs 4 m beside the first.
    const std::vector<Point> laps{point(0), point(400), point(400, 300), point(0, 300), point(0),
                                  point(0, 4), point(400, 4), point(400, 304), point(0, 304)};
    const auto segment = [&](bool laterLap, double course) {
        Navigator n;
        assert(n.bind(laps, 3200));
        int time = 0;
        const auto drive = [&](double x, double y, double bearing) {
            ++time;
            assert(n.update({point(x, y), 5, 10, bearing, time * second}, time * second));
        };
        if (laterLap) {
            for (int x = 0; x < 400; x += 10) drive(x, 0, 90);
            for (int y = 0; y < 300; y += 10) drive(400, y, 360);
            for (int x = 400; x > 0; x -= 10) drive(x, 300, 270);
            for (int y = 300; y > 4; y -= 10) drive(0, y, 180);
        }
        for (int x = 0; x <= 50; x += 10) drive(x, laterLap ? 4 : 0, 90);
        // One metre from the second lap and three from the first.
        ++time;
        const auto f = n.update({point(350, 3), 5, 10, course, time * second}, time * second, true);
        assert(f && f->snapped && !f->offRoute);
        return f->segment;
    };
    assert(segment(false, 90) == 0);
    assert(segment(true, 90) == 5);
    assert(segment(true, 0) == 5);

    // The new place sets speed and heading at once. Smoothing them from the old place would turn the map slowly.
    Navigator turned;
    assert(turned.bind(laps, 3200));
    for (int t = 1; t <= 5; ++t) assert(turned.update({point(5 * t), 5, 5, 90, t * second}, t * second));
    const auto f = turned.update({point(400, 150), 5, 20, 360, 6 * second}, 6 * second, true);
    assert(f && f->segment == 1 && close(f->speed, 20) && close(std::remainder(f->bearing, 360), 0));
}

void benchmark() {
    Navigator n;
    std::vector<Point> road;
    for (int i = 0; i < 50000; ++i) road.push_back(point(i * 5));
    using Clock = std::chrono::steady_clock;
    const auto start = Clock::now();
    assert(n.bind(road, 249995));
    const auto indexed = Clock::now();
    double last = 0;
    for (int i = 1; i <= 20000; ++i) {
        auto f = feed(n, i, point(i * 10, (i % 5) - 2));
        assert(f.snapped && f.traveled > last);
        last = f.traveled;
    }
    auto elapsed = [](auto t) { return std::chrono::duration<double, std::milli>(t).count(); };
    std::cout << "synthetic points=50000 fixes=20000 bind_ms=" << elapsed(indexed - start)
              << " update_total_ms=" << elapsed(Clock::now() - indexed) << '\n';
}
} // namespace

int main(int argc, char**) {
    graph();
    validation();
    progress();
    sharedJunctions();
    crossings();
    hysteresis();
    stationaryCar();
    stoppedBehindItsProgress();
    courseContinuity();
    cameraBands();
    zoomBesideTheLine();
    retracedStreet();
    firstMovingFixPrefersEarlierParallelPassageWithMatchingCourse();
    relocation();
    relocationKeepsTheLap();
    if (argc > 1) benchmark();
    std::cout << "Road navigation contracts passed\n";
}
