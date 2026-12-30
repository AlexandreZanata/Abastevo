import XCTest
@testable import AnpFuelCore

final class TilesGameTests: XCTestCase {
    func testTheSharedCases() throws {
        for (rule, input, expected) in try gameCases("tiles-v1") {
            let parts = input.components(separatedBy: ";")
            let actual: String
            switch rule {
            case "slide":
                var board = try numbers(parts[0])
                var slides: [TilesSlide]? = []
                let points = TilesRules.slide(&board, try XCTUnwrap(TilesMove(rawValue: parts[1])), &slides)
                actual = "\(points);\(text(board));\(text(slides ?? []))"
            case "can":
                let board = try numbers(input)
                actual = TilesMove.allCases.filter { TilesRules.canMove(board, $0) }.map(\.rawValue).joined(separator: " ")
            case "hint": actual = TilesHint.best(try numbers(input))?.rawValue ?? "-"
            case "decode": actual = "\(TilesGame.decode(input) != nil)"
            case "game": actual = state(try XCTUnwrap(TilesGame.decode(input)))
            case "undo": actual = state(try XCTUnwrap(TilesGame.decode(input)?.undo()))
            case "swipe":
                actual = TilesTable.swipe(try XCTUnwrap(Float(parts[0])), try XCTUnwrap(Float(parts[1])))?.rawValue ?? "-"
            case "plate":
                let cell = try XCTUnwrap(Int(parts[0])), value = try XCTUnwrap(Int(parts[1]))
                actual = [TilesTable.plateX(cell), TilesTable.plateY(cell), TilesTable.numberSize(value), TilesTable.numberShift(value)]
                    .map { String(Int(($0 * 10).rounded())) }.joined(separator: ";")
            default: throw UnknownGameCase(rule: rule)
            }
            XCTAssertEqual(actual, expected, "\(rule) | \(input)")
        }
    }

    func testANewGameHasTwoPlatesAndNothingToLose() {
        for seed: UInt32 in [0, 1, 2, 7, 4_294_967_295, 2_147_483_648] {
            let game = TilesGame.start(seed: seed)
            XCTAssertEqual(game.board.filter { $0 == 0 }.count, 14)
            XCTAssertEqual(Set(game.entered).count, 2)
            XCTAssertFalse(game.isStarted || game.isOver || game.reached)
            XCTAssertTrue(game.slides.isEmpty)
            XCTAssertNil(game.undo())
        }
    }

    func testEveryMoveKeepsThePlatesAndThePointsInOrder() throws {
        for seed: UInt32 in 1...8 {
            var game = TilesGame.start(seed: seed)
            for move in turns(seed, 2_000) {
                let played = game.play(move)
                XCTAssertEqual(played != nil, game.canMove(move))
                guard let next = played else { continue }
                XCTAssertEqual(next.entered.count, 1)
                XCTAssertEqual(next.board.reduce(0, +), game.board.reduce(0, +) + next.board[next.entered[0]])
                XCTAssertEqual(next.slides.map(\.from).sorted(), (0..<16).filter { game.board[$0] != 0 })
                XCTAssertEqual(next.score - game.score, next.slides.filter(\.joined).map(\.value).reduce(0, +))
                XCTAssertEqual(next.moves, game.moves + 1)
                game = next
            }
            XCTAssertTrue(game.isOver)
            XCTAssertTrue(TilesMove.allCases.allSatisfy { game.play($0) == nil })
            XCTAssertNil(game.hint())
            XCTAssertEqual(TilesGame.decode(game.encode()), game)
        }
    }

    func testUndoGoesBackToTheStartAndGivesNoNewLuck() throws {
        for seed: UInt32 in 1...4 {
            var line = [TilesGame.start(seed: seed)]
            for move in turns(seed, 60) { if let next = line[line.count - 1].play(move) { line.append(next) } }
            for (before, after) in zip(line, line.dropFirst()).reversed() {
                XCTAssertEqual(after.undo(), before)
                XCTAssertTrue(TilesMove.allCases.contains { before.play($0) == after })
                XCTAssertEqual(TilesGame.decode(after.encode())?.undo(), before)
            }
        }
    }

    func testADamagedTextIsNoGame() {
        let text = played(7, 50).encode()
        XCTAssertNotNil(TilesGame.decode(text))
        for end in 0..<text.count { XCTAssertNil(TilesGame.decode(String(text.prefix(end)))) }
        for bad in ["\(text) ", "\(text)\n", "\(text);", "\(text)L", "\u{FEFF}\(text)", "1;\u{665};0;", "1;5;1;\u{e9}", "1;5;2;\u{1F600}"] {
            XCTAssertNil(TilesGame.decode(bad))
        }
        for filler in ["L", "LURD", ";", "9", "1;"] {
            let long = String(repeating: filler, count: 199_900 / filler.count)
            for bad in [long, "1;\(long);0;", "1;5;\(long);", "1;5;\(long.count);\(long)", "1;5;\(long.count);\(long)\(long)"] { XCTAssertNil(TilesGame.decode(bad)) }
        }
    }

    private func played(_ seed: UInt32, _ count: Int) -> TilesGame {
        turns(seed, count).reduce(TilesGame.start(seed: seed)) { $0.play($1) ?? $0 }
    }

    private func turns(_ seed: UInt32, _ count: Int) -> [TilesMove] {
        var random = GameRandom(seed: seed ^ 0x5EED)
        return (0..<count).map { _ in TilesMove.allCases[random.next(4)] }
    }

    private func numbers(_ text: String) throws -> [Int] { try text.split(separator: " ").map { try XCTUnwrap(Int($0)) } }

    private func text(_ numbers: [Int]) -> String { numbers.map(String.init).joined(separator: " ") }

    private func text(_ slides: [TilesSlide]) -> String {
        slides.map { "\($0.from)-\($0.to):\($0.value)\($0.joined ? "+" : "")" }.joined(separator: " ")
    }

    private func state(_ game: TilesGame) -> String {
        ["\(game.score)", "\(game.moves)", "\(game.largest)", "\(game.reached)", "\(game.isOver)", text(game.board), text(game.entered), text(game.slides)]
            .joined(separator: ";")
    }
}
