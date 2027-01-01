import XCTest
@testable import AnpFuelCore

final class GameCoreTests: XCTestCase {
    func testTheSharedCases() throws {
        for (rule, input, expected) in try gameCases("core-v1") {
            let parts = input.components(separatedBy: ";")
            let actual: String
            switch rule {
            case "random":
                var random = GameRandom(seed: try XCTUnwrap(UInt32(parts[0])))
                actual = parts[1].split(separator: " ").map { String(random.next(Int($0)!)) }.joined(separator: " ")
            case "shuffle":
                var random = GameRandom(seed: try XCTUnwrap(UInt32(parts[0])))
                actual = random.shuffled(Array(0..<Int(parts[1])!)).map(String.init).joined(separator: " ")
            case "record":
                let game = try XCTUnwrap(GameId(rawValue: parts[0]))
                actual = String(GameRecordRule.next(game, previous: Int(parts[1])!, result: Int(parts[2])!))
            case "fit":
                let sizes = try parts.map { try XCTUnwrap(Float($0)) }
                let fit = GameTableFit(width: sizes[0], height: sizes[1], title: sizes[2], board: sizes[3])
                actual = "\(Int(fit.scale * 1000));\(fit.showsTitle)"
            default: throw UnknownGameCase(rule: rule)
            }
            XCTAssertEqual(actual, expected, "\(rule) | \(input)")
        }
    }
}

struct UnknownGameCase: Error { let rule: String }

/// The cases of `contracts/testdata/games` that the Kotlin tests read too: rule, input, expected.
func gameCases(_ name: String) throws -> [(String, String, String)] {
    let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
        .deletingLastPathComponent().deletingLastPathComponent()
    let text = try String(contentsOf: root.appendingPathComponent("contracts/testdata/games/\(name).psv"), encoding: .utf8)
    let rows = text.split(separator: "\n").map(String.init).filter { !$0.hasPrefix("#") && !$0.trimmingCharacters(in: .whitespaces).isEmpty }
    XCTAssertFalse(rows.isEmpty, name)
    return try rows.map { row in
        let cells = row.split(separator: "|", maxSplits: 2, omittingEmptySubsequences: false).map { $0.trimmingCharacters(in: .whitespaces) }
        XCTAssertEqual(cells.count, 3, row)
        guard cells.count == 3 else { throw UnknownGameCase(rule: row) }
        return (cells[0], cells[1], cells[2])
    }
}
