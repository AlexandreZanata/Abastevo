import XCTest
@testable import AnpFuelCore

final class DriverShiftClockTests: XCTestCase {
    private func clock(_ millis: Int64, wall: Int64? = nil) -> DriverClock {
        DriverClock(elapsedMillis: millis, utcMillis: 100_000 + (wall ?? millis))
    }

    func testPauseIsNotWork() throws {
        let running = DriverShiftClock(startedAt: clock(0))
        let paused = try running.applying(.pause, at: clock(1_500), gapId: "a")
        let resumed = try paused.applying(.resume, at: clock(10_000), gapId: "b")
        let closed = try resumed.applying(.end, at: clock(11_500), gapId: "c")
        XCTAssertEqual(closed.activeMillis, 3_000)
        XCTAssertEqual(closed.state, .closed)
        XCTAssertThrowsError(try closed.applying(.end, at: clock(12_000), gapId: "d"))
        XCTAssertThrowsError(try running.applying(.resume, at: clock(10), gapId: "e"))
    }

    func testLostTimeWaitsForReviewAndIsNeverInvented() throws {
        let running = DriverShiftClock(startedAt: clock(5_000))
        let cases: [(DriverShiftClock.Action, DriverClock, DriverShiftClock.Gap.Reason)] = [
            (.checkpoint, clock(1_000, wall: 9_000), .clockDiscontinuity),
            (.checkpoint, clock(6_000, wall: 4_999), .clockDiscontinuity),
            (.checkpoint, clock(6_000, wall: 8_000), .clockDiscontinuity),
            (.checkpoint, clock(65_001), .checkpointGap),
            (.pause, clock(65_001), .checkpointGap),
            (.recover, clock(6_000), .processRecovery),
        ]
        for (action, now, reason) in cases {
            let lost = try running.applying(action, at: now, gapId: "gap")
            XCTAssertEqual(lost.state, .recoveryRequired)
            XCTAssertEqual(lost.activeMillis, 0)
            XCTAssertEqual(lost.gaps.map(\.reason), [reason])
            XCTAssertThrowsError(try lost.applying(.end, at: now, gapId: "end")) {
                XCTAssertEqual($0 as? DriverWorkError, .gapsPending)
            }
            let none = try lost.reviewing(gapId: "gap", workedMinutes: 0, at: now)
            XCTAssertEqual(none.state, .paused)
            XCTAssertEqual(none.activeMillis, 0)
            XCTAssertTrue(none.gaps.isEmpty)
        }
    }

    func testOneMinuteWithoutACheckpointIsStillWork() throws {
        let next = try DriverShiftClock(startedAt: clock(0)).applying(.checkpoint, at: clock(60_000), gapId: "a")
        XCTAssertEqual(next.state, .running)
        XCTAssertEqual(next.activeMinutes, 1)
    }

    func testReviewNeverExceedsTheGap() throws {
        let lost = try DriverShiftClock(startedAt: clock(0)).applying(.checkpoint, at: clock(600_000), gapId: "gap")
        XCTAssertThrowsError(try lost.reviewing(gapId: "gap", workedMinutes: 11, at: clock(600_000))) {
            XCTAssertEqual($0 as? DriverWorkError, .gapTooLong)
        }
        XCTAssertThrowsError(try lost.reviewing(gapId: "gap", workedMinutes: -1, at: clock(600_000)))
        XCTAssertThrowsError(try lost.reviewing(gapId: "other", workedMinutes: 1, at: clock(600_000)))
        let reviewed = try lost.reviewing(gapId: "gap", workedMinutes: 10, at: clock(700_000))
        XCTAssertEqual(reviewed.activeMinutes, 10)
        // The time until the review is a pause.
        let resumed = try reviewed.applying(.resume, at: clock(800_000), gapId: "b")
        XCTAssertEqual(try resumed.applying(.end, at: clock(830_000), gapId: "c").activeMillis, 630_000)
    }

    func testBackwardsClockAcceptsOnlyZero() throws {
        let lost = try DriverShiftClock(startedAt: clock(5_000)).applying(.pause, at: clock(6_000, wall: 1_000), gapId: "gap")
        XCTAssertNil(lost.gaps[0].wallMillis)
        XCTAssertThrowsError(try lost.reviewing(gapId: "gap", workedMinutes: 1, at: clock(7_000)))
        XCTAssertNoThrow(try lost.reviewing(gapId: "gap", workedMinutes: 0, at: clock(7_000)))
    }

    func testShiftFromBeforeTheClockAwaitsReview() throws {
        let old = DriverShiftClock.recovering(startedAtMillis: 100_000, now: clock(3_600_000), gapId: "gap")
        XCTAssertEqual(old.state, .recoveryRequired)
        XCTAssertEqual(old.gaps[0].wallMillis, 3_600_000)
        XCTAssertEqual(try old.reviewing(gapId: "gap", workedMinutes: 45, at: clock(3_600_000)).activeMinutes, 45)
    }

    func testRecoveringAPausedShiftKeepsItPaused() throws {
        let paused = try DriverShiftClock(startedAt: clock(0)).applying(.pause, at: clock(1_000), gapId: "a")
        let back = try paused.applying(.recover, at: clock(900_000), gapId: "b")
        XCTAssertEqual(back.state, .paused)
        XCTAssertEqual(back.activeMillis, 1_000)
        XCTAssertTrue(back.gaps.isEmpty)
    }

    func testTheReadingMovesForward() {
        let first = DriverClock.now()
        XCTAssertGreaterThanOrEqual(DriverClock.now().elapsedMillis, first.elapsedMillis)
        XCTAssertGreaterThan(first.utcMillis, 1_700_000_000_000)
    }
}
