import XCTest
@testable import AnpFuelCore

/// How the phone plays. The matches between the levels are in `CheckersGameSearchTest.kt`, which is faster.
extension CheckersGameTests {
    func testASingleLegalMoveNeedsNoSearch() throws {
        let search = CheckersSearch(try checkers(.player, "d4 a1", "c5 h8"), .hard)
        XCTAssertEqual(search.best()?.text, "d4b6")
        XCTAssertEqual(search.nodes, 0)
    }

    func testAFinishedGameHasNoMove() throws {
        let game = try checkers(.player, "a3", "b4 c5")
        XCTAssertNil(game.best(.easy))
        XCTAssertNil(game.hint())
    }

    func testEveryLevelGivesAManToTakeThree() throws {
        for level in CheckersLevel.allCases {
            let game = try checkers(.player, "d2 f2 c1 e1 g1", "b8 b6 d6 d4 h4")
            let given = try XCTUnwrap(game.play(XCTUnwrap(game.best(level))))
            XCTAssertEqual(given.lastMove?.text, "f2g3")
            XCTAssertEqual(given.moves.count, 1)
            let answered = try XCTUnwrap(given.play(given.moves[0]))
            XCTAssertEqual(answered.best(level)?.taken.count, 3)
            // The same position seen from the other side.
            XCTAssertEqual(try checkers(.phone, "g1 g3 e3 e5 a5", "e7 c7 f8 d8 b8").best(level)?.text, "c7b6")
        }
    }

    func testNoLevelGivesAManForNothing() throws {
        for level in [CheckersLevel.easy, .medium] {
            for seed in 1...20 as ClosedRange<UInt32> {
                XCTAssertNotEqual(try checkers(.player, "e3 b2 h2", "c5 b8 h8", seed: seed).best(level)?.text, "e3d4")
            }
        }
    }

    func testTheLimitIsANumberOfPositions() {
        for level in CheckersLevel.allCases {
            let search = CheckersSearch(.start(opener: .player, seed: 3), level)
            _ = search.best()
            XCTAssertLessThanOrEqual(search.nodes, level.limits.nodes)
            XCTAssertTrue((2...level.limits.depth).contains(search.depth), "\(level) \(search.depth)")
        }
    }
}
