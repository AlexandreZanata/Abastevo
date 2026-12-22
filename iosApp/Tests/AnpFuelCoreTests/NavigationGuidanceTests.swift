import Foundation
import XCTest
@testable import AnpFuelCore

final class NavigationGuidanceTests: XCTestCase {
    private let epoch = Date(timeIntervalSince1970: 10_000)

    private func tick(_ seconds: UInt64) -> UInt64 { seconds * 1_000_000_000 }

    private func point(_ east: Double, _ north: Double = 0, label: String = "") -> EvRoutePoint {
        EvRoutePoint(latitude: north / 111_194.9266, longitude: east / 111_194.9266, label: label)
    }

    private func fix(
        _ east: Double, _ north: Double = 0, seconds: UInt64, accuracy: Double = 5, age: TimeInterval = 0
    ) -> NavigationGuidanceFix? {
        let received = epoch.addingTimeInterval(Double(seconds))
        return NavigationGuidanceFix(point: point(east, north), accuracyMeters: accuracy,
                                     timestamp: received.addingTimeInterval(-age), receivedAt: received,
                                     receivedUptimeNanos: tick(seconds))
    }

    private func route(
        input: NavigationGuidanceInput? = nil, geometry: [EvRoutePoint]? = nil, distance: Double = 1_200
    ) throws -> NavigationGuidanceRoute {
        let input = input ?? NavigationGuidanceInput(origin: point(0), destination: point(1_000))
        return try XCTUnwrap(NavigationGuidanceRoute(
            input: input, geometry: geometry ?? [input.origin, input.destination], distanceMeters: distance,
            expectedTravelTime: 120, steps: [
                NavigationGuidanceStep(instruction: "", distanceMeters: 300),
                NavigationGuidanceStep(instruction: "First turn", distanceMeters: 400),
                NavigationGuidanceStep(instruction: "Second turn", distanceMeters: 300),
            ]
        ))
    }

    private func makeGuidanceRun() throws -> NavigationGuidance {
        let route = try route()
        return try XCTUnwrap(NavigationGuidance(route: route, input: route.input))
    }

    private func deviation(in run: inout NavigationGuidance, startingAt first: UInt64 = 20) throws -> NavigationGuidanceReroute {
        for elapsed in 0..<2 {
            let now = first + UInt64(elapsed)
            let update = run.ingest(fix(100, 120, seconds: now), nowNanos: tick(now))
            XCTAssertEqual(update.state, .offRoute)
            XCTAssertNil(update.reroute)
            XCTAssertNil(update.speech)
        }
        let now = first + 2
        let update = run.ingest(fix(100, 120, seconds: now), nowNanos: tick(now))
        XCTAssertEqual(update.state, .rerouting)
        return try XCTUnwrap(update.reroute)
    }

    private func leg(_ from: Double, _ to: Double, turn: String) -> NavigationGuidanceLeg {
        NavigationGuidanceLeg(geometry: [point(from), point(to)], distanceMeters: abs(to - from), expectedTravelTime: 60,
                              steps: [NavigationGuidanceStep(instruction: turn, distanceMeters: abs(to - from))])
    }

    func testARouteWithStopsJoinsItsStretchesAndKeepsTheStopsAhead() throws {
        let input = NavigationGuidanceInput(origin: point(0), destination: point(3_000))
        let route = try XCTUnwrap(NavigationGuidanceRoute(input: input, legs: [
            leg(0, 1_000, turn: "First stop"), leg(1_000, 2_000, turn: "Second stop"), leg(2_000, 3_000, turn: "End"),
        ]))
        XCTAssertEqual(route.distanceMeters, 3_000)
        XCTAssertEqual(route.expectedTravelTime, 180)
        XCTAssertEqual(route.stopMeters, [1_000, 2_000])
        XCTAssertEqual(route.steps.map(\.instruction), ["First stop", "Second stop", "End"])
        let stops = [point(1_000, label: "A"), point(2_000, label: "B")]
        XCTAssertEqual(route.pendingStops(stops, remainingMeters: nil), stops)
        XCTAssertEqual(route.pendingStops(stops, remainingMeters: 2_100), stops)
        XCTAssertEqual(route.pendingStops(stops, remainingMeters: 2_040), [stops[1]])
        XCTAssertEqual(route.pendingStops(stops, remainingMeters: 500), [])
        XCTAssertNil(NavigationGuidanceRoute(input: input, legs: []))
    }

    func testTheFirstFixOfAThereAndBackRouteBelongsToTheWayThere() throws {
        let input = NavigationGuidanceInput(origin: point(0), destination: point(10))
        let route = try XCTUnwrap(NavigationGuidanceRoute(input: input, legs: [
            leg(0, 1_000, turn: "Stop"),
            NavigationGuidanceLeg(geometry: [point(1_000, 8), point(10, 8)], distanceMeters: 990, expectedTravelTime: 60, steps: []),
        ]))
        var run = try XCTUnwrap(NavigationGuidance(route: route, input: input))
        // The way back is nearer to this fix than the way there.
        let update = run.ingest(fix(200, 7, seconds: 20), nowNanos: tick(20))
        XCTAssertEqual(update.state, .following)
        XCTAssertGreaterThan(try XCTUnwrap(update.progress?.remainingMeters), 1_700)
    }

    func testAdmissionRejectsInvalidCoordinatesAccuracyAndUTCWithInclusiveAccuracyAndAge() throws {
        let exact = try XCTUnwrap(fix(0, seconds: 20, accuracy: 50, age: 15))
        XCTAssertEqual(exact.sampledAtNanos, tick(5))
        XCTAssertTrue(NavigationGuidancePolicy.accepts(exact, nowNanos: tick(20)))
        XCTAssertFalse(NavigationGuidancePolicy.accepts(exact, nowNanos: tick(20) + 1))
        XCTAssertFalse(NavigationGuidancePolicy.accepts(exact, nowNanos: tick(5) - 1))
        for accuracy in [-1, 0, 50.01, Double.nan, .infinity] {
            XCTAssertNil(fix(0, seconds: 20, accuracy: accuracy))
        }
        XCTAssertNil(fix(0, seconds: 20, age: -1))
        XCTAssertNil(fix(0, seconds: 20, age: 15.01))
        XCTAssertNil(fix(0, seconds: 15, age: 15))
        XCTAssertNil(fix(.nan, seconds: 20))
        XCTAssertNil(fix(0, .infinity, seconds: 20))
        for (latitude, longitude) in [(91.0, 0.0), (0.0, -181.0), (Double.infinity, 0.0)] {
            XCTAssertNil(NavigationGuidanceFix(point: EvRoutePoint(latitude: latitude, longitude: longitude),
                                               accuracyMeters: 5, timestamp: epoch, receivedAt: epoch,
                                               receivedUptimeNanos: tick(20)))
        }
        let atEpoch = Date(timeIntervalSince1970: 0)
        XCTAssertNil(NavigationGuidanceFix(point: point(0), accuracyMeters: 5, timestamp: atEpoch,
                                           receivedAt: atEpoch, receivedUptimeNanos: tick(20)))
    }

    func testRouteBindsExactRequestedCoordinatesAndRequiresProviderGeometryAndMetric() throws {
        let route = try route()
        let relabeled = NavigationGuidanceInput(origin: point(0, label: "Origin"), destination: point(1_000, label: "Destination"))
        XCTAssertNotNil(NavigationGuidance(route: route, input: relabeled))
        XCTAssertNil(NavigationGuidance(route: route, input: NavigationGuidanceInput(origin: point(1), destination: point(1_000))))
        XCTAssertNil(NavigationGuidance(route: route, input: NavigationGuidanceInput(origin: point(1_000), destination: point(0))))
        for geometry in [[point(0)], [point(0), point(0)], [point(0), point(0, .nan)]] {
            XCTAssertNil(NavigationGuidanceRoute(input: route.input, geometry: geometry, distanceMeters: 1_200,
                                                 expectedTravelTime: 120, steps: []))
        }
        XCTAssertNil(NavigationGuidanceRoute(input: route.input, geometry: route.geometry, distanceMeters: .nan,
                                             expectedTravelTime: 120, steps: []))
        XCTAssertNil(NavigationGuidanceRoute(input: route.input, geometry: route.geometry, distanceMeters: 1_200,
                                             expectedTravelTime: 0, steps: []))
        XCTAssertEqual(NavigationGuidancePolicy.nativeLocaleFor("pt"), "pt-BR")
        XCTAssertEqual(NavigationGuidancePolicy.nativeLocaleFor("zh_CN"), "zh-Hans")
        XCTAssertEqual(NavigationGuidancePolicy.nativeLocaleFor("en-CA"), "en")
        XCTAssertNil(NavigationGuidancePolicy.nativeLocaleFor("zh-TW"))
        XCTAssertNil(NavigationGuidancePolicy.nativeLocaleFor("xx"))
    }

    func testProviderDistanceAndTurnProgressNeverAdvanceForPoorOrRepeatedFix() throws {
        var run = try makeGuidanceRun()
        let start = run.ingest(fix(0, seconds: 20), nowNanos: tick(20))
        XCTAssertEqual(start.state, .following)
        XCTAssertEqual(start.progress?.remainingMeters, 1_200)
        XCTAssertEqual(start.progress?.remainingSeconds, 120)
        XCTAssertEqual(start.progress?.nextManeuver?.instruction, "First turn")
        XCTAssertNil(start.speech)
        let next = run.ingest(fix(120, seconds: 22), nowNanos: tick(22))
        XCTAssertEqual(next.speech?.instruction, "First turn")
        XCTAssertEqual(try XCTUnwrap(next.progress?.remainingMeters), 1_056, accuracy: 2)
        let duplicate = run.ingest(fix(250, seconds: 22), nowNanos: tick(22))
        XCTAssertEqual(duplicate.progress, next.progress)
        XCTAssertNil(duplicate.speech)
        let reordered = run.ingest(fix(290, seconds: 23, age: 2), nowNanos: tick(23))
        XCTAssertEqual(reordered.progress, next.progress)

        let weak = run.ingest(fix(280, seconds: 24, accuracy: 75), nowNanos: tick(24))
        XCTAssertEqual(weak.state, .weakSignal)
        XCTAssertEqual(weak.progress, next.progress)
        XCTAssertNil(weak.speech)
        let recovered = run.ingest(fix(195, seconds: 26), nowNanos: tick(26))
        XCTAssertEqual(recovered.state, .following)
        XCTAssertNil(recovered.speech)
        XCTAssertEqual(try XCTUnwrap(recovered.progress?.remainingMeters), 966, accuracy: 2)
        XCTAssertEqual(run.advance(nowNanos: tick(41)).state, .following)
        let silent = run.advance(nowNanos: tick(41) + 1)
        XCTAssertEqual(silent.state, .weakSignal)
        XCTAssertEqual(silent.progress, recovered.progress)
    }

    func testAccuracyCorridorAndThreeConsecutiveDistinctOffRouteFixes() throws {
        var run = try makeGuidanceRun()
        XCTAssertEqual(run.ingest(fix(0, seconds: 20), nowNanos: tick(20)).state, .following)
        XCTAssertEqual(run.ingest(fix(50, 60, seconds: 21, accuracy: 40), nowNanos: tick(21)).state, .following)
        XCTAssertEqual(run.ingest(fix(70, 60, seconds: 22), nowNanos: tick(22)).state, .offRoute)
        XCTAssertEqual(run.ingest(fix(75, 65, seconds: 22), nowNanos: tick(22)).state, .offRoute)
        XCTAssertEqual(run.ingest(nil, nowNanos: tick(23)).state, .weakSignal)
        let request = try deviation(in: &run, startingAt: 24)
        XCTAssertEqual(request.input.origin, point(100, 120))
        XCTAssertEqual(request.input.destination, point(1_000))
        XCTAssertEqual(request.startedAtNanos, tick(26))
        XCTAssertEqual(run.pendingReroute, request)
        XCTAssertNil(run.ingest(fix(110, 130, seconds: 27), nowNanos: tick(27)).reroute)
    }

    func testRerouteDeadlineAndFailureRecoveryRemainIndependentOfGPSCallbacks() throws {
        var run = try makeGuidanceRun()
        let request = try deviation(in: &run)
        XCTAssertFalse(NavigationGuidancePolicy.isRerouteExpired(startedAtNanos: 100, nowNanos: 50))
        XCTAssertEqual(run.advance(nowNanos: request.startedAtNanos + tick(60)).state, .rerouting)
        let late = request.startedAtNanos + tick(60) + 1
        XCTAssertEqual(run.advance(nowNanos: late).state, .rerouteFailed)
        let replacement = try route(input: request.input)
        XCTAssertEqual(run.completeReroute(request, route: replacement, nowNanos: late).state, .rerouteFailed)
        XCTAssertNil(run.retryReroute(nowNanos: late).reroute)
        XCTAssertEqual(run.ingest(fix(100, 120, seconds: 83), nowNanos: tick(83)).state, .rerouteFailed)
        let retry = try XCTUnwrap(run.retryReroute(nowNanos: tick(83)).reroute)
        XCTAssertNotEqual(retry.id, request.id)
        XCTAssertEqual(retry.input, request.input)
        XCTAssertEqual(run.completeReroute(request, route: replacement, nowNanos: tick(83)).state, .rerouting)
        XCTAssertEqual(run.completeReroute(retry, route: nil, nowNanos: tick(84)).state, .rerouteFailed)
        let latest = try XCTUnwrap(run.retryReroute(nowNanos: tick(84)).reroute)
        XCTAssertEqual(run.completeReroute(latest, route: replacement, nowNanos: tick(85)).state, .following)
        XCTAssertEqual(run.route.input, latest.input)
        XCTAssertNil(run.pendingReroute)
    }

    func testSameRouteRecoveryCancelsRequestAndWrongRouteCannotReplaceCurrentGeometry() throws {
        var run = try makeGuidanceRun()
        let original = run.route
        let request = try deviation(in: &run)
        let regained = run.ingest(fix(100, seconds: 23), nowNanos: tick(23))
        XCTAssertEqual(regained.state, .following)
        XCTAssertNil(run.pendingReroute)
        let replacement = try route(input: request.input)
        XCTAssertEqual(run.completeReroute(request, route: replacement, nowNanos: tick(24)).state, .following)
        XCTAssertEqual(run.route, original)
        // The second automatic reroute waits for the 15 s backoff after the first (started at 22 s).
        let next = try deviation(in: &run, startingAt: 35)
        XCTAssertEqual(next.startedAtNanos, tick(37))
        XCTAssertEqual(run.completeReroute(next, route: original, nowNanos: tick(39)).state, .rerouteFailed)
        XCTAssertEqual(run.route, original)
    }

    func testAutomaticReroutesBackOffWithinTheWindow() throws {
        XCTAssertEqual(NavigationGuidancePolicy.rerouteCooldownNanos(afterConsecutive: 0), 0)
        XCTAssertEqual(NavigationGuidancePolicy.rerouteCooldownNanos(afterConsecutive: 1), tick(15))
        XCTAssertEqual(NavigationGuidancePolicy.rerouteCooldownNanos(afterConsecutive: 2), tick(30))
        XCTAssertEqual(NavigationGuidancePolicy.rerouteCooldownNanos(afterConsecutive: 3), tick(60))
        XCTAssertEqual(NavigationGuidancePolicy.rerouteCooldownNanos(afterConsecutive: 4), tick(120))
        XCTAssertEqual(NavigationGuidancePolicy.rerouteCooldownNanos(afterConsecutive: 9), tick(120))

        var run = try makeGuidanceRun()
        let first = try deviation(in: &run)
        XCTAssertEqual(first.startedAtNanos, tick(22))
        XCTAssertEqual(run.ingest(fix(100, seconds: 23), nowNanos: tick(23)).state, .following)
        for second in [UInt64(24), 25, 26, 31, 36] {
            let held = run.ingest(fix(100, 120, seconds: second), nowNanos: tick(second))
            XCTAssertEqual(held.state, .offRoute)
            XCTAssertNil(held.reroute)
        }
        let secondRequest = try XCTUnwrap(run.ingest(fix(100, 120, seconds: 37), nowNanos: tick(37)).reroute)
        XCTAssertEqual(secondRequest.startedAtNanos, tick(37))

        XCTAssertEqual(run.ingest(fix(100, seconds: 38), nowNanos: tick(38)).state, .following)
        for second in [UInt64(39), 40, 41, 52, 63] {
            XCTAssertNil(run.ingest(fix(100, 120, seconds: second), nowNanos: tick(second)).reroute)
        }
        let third = try XCTUnwrap(run.ingest(fix(100, 120, seconds: 67), nowNanos: tick(67)).reroute)
        XCTAssertEqual(third.startedAtNanos, tick(67))
    }

    func testArrivalRequiresConsecutiveAccurateFixesNearProviderEndpoint() throws {
        var run = try makeGuidanceRun()
        XCTAssertEqual(run.ingest(fix(0, seconds: 20), nowNanos: tick(20)).state, .following)
        XCTAssertEqual(run.ingest(fix(985, seconds: 34, accuracy: 30), nowNanos: tick(34)).state, .following)
        XCTAssertEqual(run.ingest(fix(991, seconds: 35), nowNanos: tick(35)).state, .following)
        XCTAssertEqual(run.ingest(fix(990, 25, seconds: 36), nowNanos: tick(36)).state, .following)
        XCTAssertEqual(run.ingest(fix(994, seconds: 37), nowNanos: tick(37)).state, .following)
        let arrived = run.ingest(fix(999, seconds: 38), nowNanos: tick(38))
        XCTAssertEqual(arrived.state, .arrived)
        XCTAssertEqual(arrived.progress?.remainingMeters, 0)
        XCTAssertNil(arrived.speech)
        XCTAssertNil(arrived.reroute)
        XCTAssertEqual(run.ingest(nil, nowNanos: tick(89)).state, .arrived)
    }

    func testMatchingNearPriorProgressAvoidsJumpOntoParallelReturnLeg() throws {
        let input = NavigationGuidanceInput(origin: point(0), destination: point(10, 10))
        let route = try route(input: input, geometry: [point(0), point(400), point(400, 10), point(10, 10)], distance: 800)
        var run = try XCTUnwrap(NavigationGuidance(route: route, input: input))
        XCTAssertEqual(run.ingest(fix(0, seconds: 20), nowNanos: tick(20)).state, .following)
        let projected = run.ingest(fix(95, 9, seconds: 22), nowNanos: tick(22))
        XCTAssertEqual(projected.state, .following)
        XCTAssertGreaterThan(try XCTUnwrap(projected.progress?.remainingMeters), 680)
    }

    func testLiveMarkerUsesOnlyChronologicalFreshGuidanceSamples() throws {
        var run = try makeGuidanceRun()
        XCTAssertNil(run.liveFix)
        let first = try XCTUnwrap(fix(100, seconds: 25))
        _ = run.ingest(first, nowNanos: tick(25))
        _ = run.ingest(fix(30, seconds: 24), nowNanos: tick(26))
        _ = run.ingest(fix(500, seconds: 25), nowNanos: tick(26))
        XCTAssertEqual(run.liveFix, first)
        _ = run.advance(nowNanos: tick(40))
        XCTAssertEqual(run.liveFix, first)
        _ = run.advance(nowNanos: tick(40) + 1)
        XCTAssertNil(run.liveFix)
        _ = run.ingest(fix(110, seconds: 42), nowNanos: tick(42))
        XCTAssertEqual(run.liveFix?.point, point(110))
        _ = run.ingest(nil, nowNanos: tick(43))
        _ = run.ingest(fix(90, seconds: 41), nowNanos: tick(43))
        XCTAssertNil(run.liveFix)
        XCTAssertEqual(run.state, .weakSignal)
    }

    func testLossDuringRerouteDoesNotResurrectMarkerOrRetryFromStaleFix() throws {
        var run = try makeGuidanceRun()
        let request = try deviation(in: &run)
        XCTAssertNotNil(run.liveFix)
        XCTAssertEqual(run.ingest(nil, nowNanos: tick(23)).state, .rerouting)
        XCTAssertNil(run.liveFix)
        _ = run.completeReroute(request, route: nil, nowNanos: tick(24))
        XCTAssertNil(run.retryReroute(nowNanos: tick(25)).reroute)
        _ = run.ingest(fix(125, 120, seconds: 26), nowNanos: tick(26))
        XCTAssertNotNil(run.retryReroute(nowNanos: tick(27)).reroute)
        XCTAssertEqual(run.advance(nowNanos: tick(42)).state, .rerouting)
        XCTAssertNil(run.liveFix)
    }

    func testReplacementWhileSignalIsWeakNeedsANewerFixBeforeMoving() throws {
        var run = try makeGuidanceRun()
        let request = try deviation(in: &run)
        _ = run.ingest(nil, nowNanos: tick(23))
        let alternate = try route(input: request.input)
        _ = run.completeReroute(request, route: alternate, nowNanos: tick(24))
        XCTAssertNil(run.liveFix)
        XCTAssertNil(run.progress)
        _ = run.ingest(fix(200, seconds: 21), nowNanos: tick(25))
        XCTAssertNil(run.liveFix)
        _ = run.ingest(fix(100, 120, seconds: 26), nowNanos: tick(26))
        XCTAssertNotNil(run.liveFix)
    }

    func testArrivalRetiresTheMarkerEvenIfProviderKeepsSendingFixes() throws {
        var run = try makeGuidanceRun()
        for time in 21...23 {
            _ = run.ingest(fix(1_000, seconds: UInt64(time)), nowNanos: tick(UInt64(time)))
        }
        XCTAssertEqual(run.state, .arrived)
        XCTAssertNil(run.liveFix)
    }

    func testNorthUpAndCourseFollowPauseOnPanOrOverviewUntilRecenter() throws {
        var camera = GuidanceCamera()
        let a = try XCTUnwrap(fix(100, seconds: 25))
        let b = try XCTUnwrap(fix(200, seconds: 26))
        XCTAssertNil(camera.target(for: nil))
        XCTAssertEqual(camera.target(for: a)?.point, a.point)
        XCTAssertEqual(camera.target(for: a)?.heading, 0)
        camera.toggleOrientation()
        XCTAssertEqual(camera.target(for: b)?.point, b.point)
        XCTAssertEqual(camera.target(for: b)?.heading, 0)
        camera.overview()
        XCTAssertNil(camera.target(for: a))
        camera.recenter()
        XCTAssertTrue(camera.courseUp)
        XCTAssertEqual(camera.target(for: b)?.point, b.point)
        camera.pan()
        XCTAssertNil(camera.target(for: a))
        camera.toggleOrientation()
        XCTAssertTrue(camera.follows)
        XCTAssertFalse(camera.courseUp)
        XCTAssertEqual(camera.target(for: a)?.point, a.point)
    }

    func testOnlyReliableLocationCourseCanRotateTheMap() throws {
        var camera = GuidanceCamera()
        camera.toggleOrientation()
        func heading(_ degrees: Double, _ accuracy: Double) -> Double? {
            camera.target(for: NavigationGuidanceFix(
                point: point(25), accuracyMeters: 8, timestamp: epoch, receivedAt: epoch,
                receivedUptimeNanos: tick(20), courseDegrees: degrees, courseAccuracy: accuracy
            ))?.heading
        }
        XCTAssertEqual(heading(278, 12), 278)
        for invalid in [-1.0, 360, .infinity, .nan] {
            XCTAssertEqual(heading(invalid, 12), 0)
        }
        XCTAssertEqual(heading(90, -1), 0)
        XCTAssertEqual(heading(90, .nan), 0)
        camera.toggleOrientation()
        XCTAssertEqual(heading(278, 12), 0)
    }

    func testZoomPreservesFollowScaleAndDoesNotStealFocusFromOverview() throws {
        var camera = GuidanceCamera()
        let current = try XCTUnwrap(fix(100, seconds: 20))
        let normal = try XCTUnwrap(camera.target(for: current)).distance
        let close = camera.zoom(inward: true, visibleDistance: 80_000)
        XCTAssertLessThan(close, normal)
        XCTAssertEqual(camera.target(for: current)?.distance, close)
        for _ in 0..<100 { _ = camera.zoom(inward: true, visibleDistance: 0) }
        XCTAssertGreaterThan(try XCTUnwrap(camera.target(for: current)).distance, 0)
        camera.overview()
        XCTAssertEqual(camera.zoom(inward: false, visibleDistance: 3_000), 6_000)
        XCTAssertFalse(camera.follows)
        XCTAssertTrue(camera.zoom(inward: false, visibleDistance: .infinity).isFinite)
        camera.recenter()
        XCTAssertLessThan(try XCTUnwrap(camera.target(for: current)).distance, normal)
    }

    func testTripEstimateRoundsUpAndSplitsHoursLikeAndroid() {
        XCTAssertEqual(GuidanceEstimate.minutes(seconds: 0.1), 1)
        XCTAssertEqual(GuidanceEstimate.minutes(seconds: 60), 1)
        XCTAssertEqual(GuidanceEstimate.minutes(seconds: 3_541), 60)
        XCTAssertEqual(GuidanceEstimate.minutes(seconds: 7_201), 121)
        XCTAssertEqual(GuidanceEstimate.minutes(seconds: 0), 0)
        for invalid in [-1.0, .infinity, .nan, Double.greatestFiniteMagnitude] {
            XCTAssertNil(GuidanceEstimate.minutes(seconds: invalid))
        }
    }
}
