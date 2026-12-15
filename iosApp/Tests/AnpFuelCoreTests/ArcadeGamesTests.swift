import XCTest
@testable import AnpFuelCore

/// The cases and reference results of Android's `FuelFlightTest`, `FuelRunTest` and `ArcadeSessionTest`.
final class ArcadeGamesTests: XCTestCase {
    // MARK: Fuel Flight

    func testGravityImpulseAndGroundAreExact() {
        var game = FuelFlight(seed: 7)
        game.step(.none)
        XCTAssertEqual([game.y, game.velocity], [802, 2])
        game.step(.impulse)
        XCTAssertEqual([game.y, game.velocity], [782, -20])
        for _ in 0..<100 { game.step(.none) }
        XCTAssertEqual(game.end, .collision)
        let last = [game.tick, game.score, game.y]
        game.step(.impulse)
        XCTAssertEqual([game.tick, game.score, game.y], last)
    }

    func testConstantImpulsesHitTheCeilingWithoutPoints() {
        var game = FuelFlight(seed: 1)
        for _ in 0..<80 { game.step(.impulse) }
        XCTAssertEqual(game.end, .collision)
        XCTAssertEqual(game.score, 0)
        XCTAssertLessThan(game.tick, 80)
    }

    func testFlightMatchesAndroidReferenceResults() {
        var game = FuelFlight(seed: 1_234)
        for tick in 1...(ArcadeRules.maxTicks + 50) {
            let target = game.gates.first { $0.x + 130 >= FuelFlight.playerX - FuelFlight.radius }?.center ?? 800
            game.step(game.y > target ? .impulse : .none)
            XCTAssertLessThanOrEqual(game.gates.count, ArcadeRules.maxEntities)
            if tick == 500 {
                XCTAssertEqual([game.tick, game.score, game.y, game.velocity], [500, 17, 666, -14])
                XCTAssertNil(game.end)
            }
        }
        XCTAssertEqual(game.end, .timeLimit)
        XCTAssertEqual([game.tick, game.score, game.y, game.velocity], [10_800, 576, 908, -12])
    }

    func testGateEdgesAreInclusiveAndTheGapIsSafe() {
        XCTAssertTrue(FuelFlight.hitsGate(y: 602, x: 262, center: 800))
        XCTAssertTrue(FuelFlight.hitsGate(y: 998, x: 262, center: 800))
        XCTAssertFalse(FuelFlight.hitsGate(y: 603, x: 262, center: 800))
        XCTAssertFalse(FuelFlight.hitsGate(y: 602, x: 263, center: 800))
        XCTAssertFalse(FuelFlight.hitsGate(y: 602, x: 47, center: 800))
    }

    func testOtherActionsDoNotLift() {
        var turned = FuelFlight(seed: 2)
        var still = FuelFlight(seed: 2)
        turned.step(.left)
        still.step(.none)
        XCTAssertEqual(turned.y, still.y)
    }

    func testRandomSequenceIsUnsignedAndZeroStartsAsOne() {
        var random = ArcadeRandom(seed: 1)
        XCTAssertEqual((0..<5).map { _ in random.next(1_000) }, [369, 689, 461, 695, 233])
        var zero = ArcadeRandom(seed: 0)
        var one = ArcadeRandom(seed: 1)
        for _ in 0..<30 { XCTAssertEqual(zero.next(641), one.next(641)) }
    }

    // MARK: Fuel Run

    func testLanesStopAtTheEdges() {
        var game = FuelRun(seed: 1)
        for _ in 0..<4 { game.step(.left) }
        XCTAssertEqual(game.lane, -1)
        for _ in 0..<5 { game.step(.right) }
        XCTAssertEqual(game.lane, 1)
    }

    func testJumpAndSlideExcludeEachOtherAndEndOnTheirTick() {
        var game = FuelRun(seed: 1)
        game.step(.jump)
        XCTAssertEqual(game.jumpTicks, 48)
        game.step(.slide)
        XCTAssertEqual([game.slideTicks, game.jumpTicks], [0, 47])
        for _ in 0..<47 { game.step(.none) }
        XCTAssertEqual(game.jumpTicks, 0)
        game.step(.slide)
        XCTAssertEqual(game.slideTicks, 36)
        game.step(.jump)
        XCTAssertEqual(game.jumpTicks, 0)
        for _ in 0..<35 { game.step(.none) }
        XCTAssertEqual(game.slideTicks, 0)
    }

    func testConeBeamAndTruckCollideAtTick261() {
        for seed in UInt32(1)...3 {
            var game = approach(seed)
            game.step(.none)
            XCTAssertEqual([game.tick, game.score], [261, 4])
            XCTAssertEqual(game.end, .collision)
            game.step(.right)
            XCTAssertEqual([game.tick, game.lane], [261, -1])
        }
    }

    func testEachObstacleHasItsOwnWayOut() {
        var cone = approach(1)
        cone.step(.jump)
        XCTAssertNil(cone.end)
        var beam = approach(2)
        beam.step(.slide)
        XCTAssertNil(beam.end)
        var truck = approach(3)
        truck.step(.jump)
        XCTAssertEqual(truck.end, .collision)
        var escaped = approach(3)
        escaped.step(.right)
        XCTAssertNil(escaped.end)
    }

    func testAnEndedJumpOrSlideDoesNotHelp() {
        for (seed, action, duration) in [(UInt32(1), ArcadeAction.jump, 48), (UInt32(2), ArcadeAction.slide, 36)] {
            var game = FuelRun(seed: seed)
            for tick in 1...261 {
                game.step(tick == 1 ? .left : (tick == 261 - duration ? action : .none))
            }
            XCTAssertEqual(game.end, .collision)
        }
    }

    func testFuelCountsOnce() {
        var game = approach(4)
        game.step(.none)
        XCTAssertNil(game.end)
        XCTAssertEqual(game.score, 9)
        for _ in 0..<4 { game.step(.none) }
        XCTAssertEqual(game.score, 9)
    }

    func testRunMatchesAndroidReferenceResult() {
        var game = FuelRun(seed: 19)
        for _ in 0..<(ArcadeRules.maxTicks + 20) {
            let hazard = game.entities.first { !$0.crossed && $0.depth <= 120 && $0.kind != .fuel }
            let escape: ArcadeAction = game.lane == 1 ? .left : .right
            game.step(hazard?.lane == game.lane ? escape : .none)
            XCTAssertLessThanOrEqual(game.entities.count, ArcadeRules.maxEntities)
        }
        XCTAssertEqual(game.end, .timeLimit)
        XCTAssertEqual([game.tick, game.speed, game.score], [ArcadeRules.maxTicks, 20, 255])
    }

    private func approach(_ seed: UInt32) -> FuelRun {
        var game = FuelRun(seed: seed)
        game.step(.left)
        for _ in 0..<259 { game.step(.none) }
        XCTAssertNil(game.end)
        XCTAssertEqual(game.entities.first?.lane, -1)
        return game
    }

    // MARK: Session

    func testEveryDisplayRateGivesSixtyTicksPerSecond() {
        for rate in [30, 60, 90, 120] {
            var clock = ArcadeClock()
            var count = clock.ticks(at: 0)
            for frame in 1...rate { count += clock.ticks(at: Int64(frame) * 1_000_000_000 / Int64(rate)) }
            XCTAssertEqual(count, 60, "display rate \(rate)")
            XCTAssertEqual(clock.interpolation, 0)
        }
    }

    func testPartOfATickIsDrawnAndNoActionDoesNotBlockTheNext() {
        var clock = ArcadeClock()
        XCTAssertEqual(clock.ticks(at: 0) + clock.ticks(at: 8_333_333), 0)
        XCTAssertEqual(clock.interpolation, 0.5, accuracy: 0.01)
        let session = ArcadeSession(game: .run, seed: 5)
        session.start()
        session.frame(at: 0)
        session.enqueue(.none)
        session.enqueue(.right)
        session.frame(at: 20_000_000)
        XCTAssertEqual((session.simulation as? FuelRun)?.lane, 1)
    }

    func testAStallOwesFiveTicksAndAResetOwesNone() {
        var clock = ArcadeClock()
        XCTAssertEqual(clock.ticks(at: 0), 0)
        XCTAssertEqual(clock.ticks(at: .max), 5)
        clock.reset()
        XCTAssertEqual(clock.ticks(at: 1_000), 0)
        XCTAssertEqual(clock.ticks(at: 0), 0)
        XCTAssertEqual(clock.ticks(at: -1), 0)
    }

    func testPauseDropsTheTimeAndTheActionOfTheBackground() {
        let session = ArcadeSession(game: .flight, seed: 1)
        session.pause()
        session.resume()
        session.enqueue(.impulse)
        session.frame(at: 0)
        XCTAssertEqual(session.phase, .ready)
        XCTAssertEqual(session.simulation.tick, 0)
        session.start()
        session.frame(at: 0)
        session.frame(at: 20_000_000)
        XCTAssertEqual((session.simulation as? FuelFlight)?.y, 802)
        session.enqueue(.impulse)
        session.pause()
        session.frame(at: .max)
        XCTAssertEqual(session.simulation.tick, 1)
        XCTAssertEqual(session.phase, .paused)
        session.resume()
        session.frame(at: 1_000_000_000)
        session.frame(at: 1_020_000_000)
        XCTAssertEqual((session.simulation as? FuelFlight)?.y, 806)
    }

    func testOneActionPerTick() {
        let session = ArcadeSession(game: .run, seed: 1)
        session.start()
        session.frame(at: 0)
        session.enqueue(.left)
        session.enqueue(.right)
        session.frame(at: 20_000_000)
        XCTAssertEqual((session.simulation as? FuelRun)?.lane, -1)
    }

    func testAFinishedGameStaysFinishedUntilRestart() {
        let session = ArcadeSession(game: .flight, seed: 1)
        session.start()
        session.frame(at: 0)
        for frame in 1...100 { session.frame(at: Int64(frame) * 20_000_000) }
        XCTAssertEqual(session.phase, .finished)
        let last = session.simulation.tick
        session.resume()
        session.start()
        session.enqueue(.impulse)
        session.frame(at: .max)
        XCTAssertEqual(session.simulation.tick, last)
        session.restart()
        XCTAssertEqual(session.phase, .running)
        XCTAssertEqual(session.simulation.tick, 0)
        XCTAssertEqual((session.simulation as? FuelFlight)?.y, 800)
    }

    // MARK: Input and records

    func testSwipesNeedDistanceAndFollowTheLongerSide() {
        XCTAssertEqual(ArcadeInput.swipe(dx: 10, dy: 10, threshold: 24), .none)
        XCTAssertEqual(ArcadeInput.swipe(dx: -30, dy: 10, threshold: 24), .left)
        XCTAssertEqual(ArcadeInput.swipe(dx: 30, dy: -30, threshold: 24), .right)
        XCTAssertEqual(ArcadeInput.swipe(dx: 10, dy: -30, threshold: 24), .jump)
        XCTAssertEqual(ArcadeInput.swipe(dx: 10, dy: 30, threshold: 24), .slide)
        XCTAssertEqual(ArcadeInput.swipe(dx: .nan, dy: 30, threshold: 24), .none)
        XCTAssertEqual(ArcadeInput.swipe(dx: 30, dy: 0, threshold: 0), .none)
    }

    func testOnlyAFinishedPossibleScoreRaisesTheRecord() throws {
        var records = ArcadeRecords()
        records.record(.run, phase: .finished, score: 7)
        for phase in [ArcadePhase.ready, .running, .paused] { records.record(.run, phase: phase, score: 100) }
        for score in [-1, Int.max, 3] { records.record(.run, phase: .finished, score: score) }
        XCTAssertEqual(records.best(.run), 7)
        XCTAssertEqual(records.best(.flight), 0)
        records.record(.run, phase: .finished, score: 9)
        let restored = try JSONDecoder().decode(ArcadeRecords.self, from: JSONEncoder().encode(records))
        XCTAssertEqual(restored, records)
        XCTAssertEqual(restored.best(.run), 9)
        XCTAssertEqual(ArcadeRecords.sanitize(-1), 0)
        XCTAssertEqual(ArcadeRecords.sanitize(.max), 0)
        XCTAssertEqual(ArcadeRecords.sanitize(ArcadeRules.maxScore), ArcadeRules.maxScore)
    }
}
