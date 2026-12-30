import XCTest
@testable import AnpFuelCore

final class SolitaireGameTests: XCTestCase {
    func testTheSharedCases() throws {
        for (rule, input, expected) in try gameCases("solitaire-v1") {
            XCTAssertEqual(try answer(rule, input), expected, "\(rule) | \(input)")
        }
    }

    private func answer(_ rule: String, _ input: String) throws -> String {
        let parts = input.components(separatedBy: " @ ")
        let first = parts[0], second = parts.count > 1 ? parts[1] : ""
        let words = second.components(separatedBy: " ")
        func points(_ from: Int) throws -> [(Float, Float)] {
            try stride(from: from, to: words.count - 1, by: 2).map { (try XCTUnwrap(Float(words[$0])), try XCTUnwrap(Float(words[$0 + 1]))) }
        }
        func seed() throws -> UInt32 { try XCTUnwrap(UInt32(first)) }
        func decoded() throws -> SolitaireGame { try XCTUnwrap(SolitaireGame.decode(first)) }
        switch rule {
        case "deal": return SolitaireGame.start(seed: try seed()).text
        case "page":
            let start = SolitaireGame(seed: 1, seconds: 0, actions: [], board: .deal(deck: cards(first)))
            return try XCTUnwrap(solitaireActions(Substring(second))).reduce(start) { try XCTUnwrap($0.play($1)) }.text
        case "play": return SolitaireGame.decode(first)?.text ?? nothing
        case "hints": return try followHints(.start(seed: seed())).encode()
        case "hint": return solitaire(first).hint().text
        case "advice": return try states(first).map { $0.hint().text }.joined(separator: " ")
        case "follow":
            let state = solitaire(first), hint = try XCTUnwrap(state.hint())
            guard case let .move(from, _, _) = hint else { return nothing }
            let touches = state.cards(at: from).indices.map { "\(state.touch(from, index: $0, hint: hint).text)/\(state.touch(from, index: $0).text)" }
            return hint.code + ": " + touches.joined(separator: " ")
        case "news":
            var states = [solitaire(first)]
            for action in try XCTUnwrap(solitaireActions(Substring(second))) { states.append(try XCTUnwrap(states[states.count - 1].play(action))) }
            return zip(states, states.dropFirst()).map { "\($1.news(since: $0).text)/\($0.news(since: $1).text)" }.joined(separator: " ")
        case "legal": return try decoded().everyMove().map(\.code).joined(separator: " ")
        case "touch": return try decoded().everyTouch().map(\.text).joined(separator: " ")
        case "finish":
            var state = solitaire(first), steps = ""
            while let step = state.finishStep() {
                steps += step.code
                state = try XCTUnwrap(state.play(step))
            }
            return steps.isEmpty ? nothing : steps
        case "tops":
            let sizes = try first.split(separator: " ").map { try XCTUnwrap(Int($0)) }
            return SolitaireTable.tops(solitaireColumn(sizes[0], sizes[1])).map { String(Int($0 * 100)) }.joined(separator: " ")
        case "hit":
            let state = solitaire(first)
            return try points(0).map { x, y in SolitaireTable.hit(state, x: x, y: y).text }.joined(separator: " ")
        case "drop":
            let state = solitaire(first), index = try XCTUnwrap(Int(words[1]))
            let from: SolitairePlace = words[0] == "w" ? .waste : .column(try XCTUnwrap(Int(words[0])) - 1)
            return try points(2).map { x, y in SolitaireTable.drop(state, from: from, index: index, left: x, top: y)?.code ?? nothing }.joined(separator: " ")
        default: throw UnknownGameCase(rule: rule)
        }
    }

    func testTheDealHasEveryCardOnce() {
        for seed in UInt32(0)...40 {
            let game = SolitaireGame.start(seed: seed)
            XCTAssertEqual(game.columns.map(\.closed.count), Array(0...6))
            XCTAssertTrue(game.columns.allSatisfy { $0.open.count == 1 })
            XCTAssertEqual(game.everyCard(), Array(0..<52))
            XCTAssertFalse(game.isStarted || game.isOver || game.canFinish)
        }
    }

    func testThePileTurnsOverInTheSameOrder() throws {
        var game = SolitaireGame.start(seed: 5)
        let order = Array(game.stock.reversed())
        for _ in 1...2 {
            for n in 1...24 {
                game = try XCTUnwrap(game.draw())
                XCTAssertEqual(game.waste, Array(order.prefix(n)))
            }
            game = try XCTUnwrap(game.draw())
            XCTAssertEqual(game.stock, order.reversed())
        }
        XCTAssertEqual(game.moves, 50)
        XCTAssertNil(solitaire(";;0 0 0 0;0;/KS").draw())
    }

    func testPointsOfEveryKindOfMove() throws {
        let start = solitaire(";6D;0 0 0 4;40;8H/5C,/7S,/6H,/5D")
        XCTAssertEqual(start.move(from: .waste, count: 1, to: .column(1))?.points, 45)
        XCTAssertEqual(start.move(from: .column(0), count: 1, to: .pile(3))?.points, 55)
        XCTAssertEqual(start.move(from: .column(0), count: 1, to: .column(2))?.points, 45)
        XCTAssertEqual(start.move(from: .column(2), count: 1, to: .column(1))?.points, 40)
        let back = try XCTUnwrap(start.move(from: .pile(3), count: 1, to: .column(3)))
        XCTAssertEqual(back.text, ";6D;0 0 0 3;30;8H/5C,/7S,/6H,/5D4C,,,")
        XCTAssertEqual(back.move(from: .column(3), count: 1, to: .pile(3))?.points, 40)
    }

    func testForbiddenActionsChangeNothing() {
        let start = solitaire("2S;AS;0 0 0 2;20;3D/KH,,/9S")
        let places: [SolitairePlace] = [.stock, .waste, .pile(-1), .pile(0), .pile(4), .pile(.max), .column(-1), .column(1), .column(7), .column(.min)]
        for from in places {
            for to in places {
                for count in [Int.min, -1, 0, 2, 14, .max] { XCTAssertNil(start.move(from: from, count: count, to: to)) }
                if from != .waste { XCTAssertNil(start.move(from: from, count: 1, to: to)) }
            }
            for index in [Int.min, -1, 1, 13, .max] {
                XCTAssertFalse(start.canTake(from: from, index: index))
                XCTAssertTrue(start.targets(from: from, index: index).isEmpty)
                if from != .stock { XCTAssertNil(start.touch(from, index: index)) }
            }
        }
        XCTAssertNil(start.move(from: .waste, count: 1, to: .stock))
        XCTAssertNil(start.move(from: .column(0), count: 1, to: .stock))
        XCTAssertNil(SolitaireGame.start(seed: 3).undo())
        let runs = solitaire(";;0 0 0 0;0;/9H8S7D,/9D,/9C,/TH")
        XCTAssertNil(runs.move(from: .column(0), count: 2, to: .column(2)), "same colour")
        XCTAssertNil(runs.move(from: .column(0), count: 3, to: .column(3)), "red on red")
        XCTAssertNil(runs.move(from: .column(0), count: 2, to: .column(4)), "only a king goes to an empty column")
    }

    func testATouchTakesTheBestPlace() {
        let start = solitaire("2S;3H;0 2 0 0;20;9C/8D7C,/9S,/4S,/4C,/KD")
        XCTAssertEqual(start.touch(.stock, index: 0), .draw)
        XCTAssertEqual(start.touch(.waste, index: 0), .move(from: .waste, count: 1, to: .pile(1)))
        XCTAssertEqual(start.touch(.column(0), index: 0), .move(from: .column(0), count: 2, to: .column(1)))
        XCTAssertNil(start.touch(.column(0), index: 1))
        XCTAssertNil(start.touch(.column(4), index: 0), "a king that already stands alone")
        XCTAssertNil(start.touch(.pile(1), index: 0))
        XCTAssertEqual(start.targets(from: .waste, index: 0), [.pile(1), .column(2), .column(3)])
        XCTAssertEqual(start.targets(from: .column(4), index: 0), [.column(5), .column(6)])
    }

    func testUndoGivesBackEveryStateButNotTheTime() throws {
        for seed in UInt32(1)...4 {
            let states = randomSolitaire(seed: seed, length: 50)
            var game = try XCTUnwrap(states.last).plus(seconds: 77)
            for before in states.dropLast().reversed() {
                game = try XCTUnwrap(game.undo())
                XCTAssertEqual(game, before.plus(seconds: 77))
            }
            XCTAssertNil(game.undo())
        }
    }

    func testRandomGamesKeepTheDeckTheRunsAndThePoints() {
        for seed in UInt32(1)...8 {
            for game in randomSolitaire(seed: seed, length: 150) {
                XCTAssertEqual(game.everyCard(), Array(0..<52))
                XCTAssertGreaterThanOrEqual(game.points, game.piles.reduce(0, +) * 10)
                for column in game.columns {
                    XCTAssertTrue(!column.open.isEmpty || column.closed.isEmpty)
                    XCTAssertTrue(zip(column.open, column.open.dropFirst()).allSatisfy { $1.fits($0) })
                }
            }
        }
    }

    func testTheTimeIsAddedKeptAndLimited() {
        let game = SolitaireGame.start(seed: 9).plus(seconds: 40).plus(seconds: 2)
        XCTAssertEqual(game.plus(seconds: -5).plus(seconds: 0).seconds, 42)
        XCTAssertEqual(game.draw()?.undo()?.seconds, 42)
        XCTAssertEqual(game.plus(seconds: .max).plus(seconds: .max).seconds, 9_999_999)
        XCTAssertEqual(solitaire(";;13 13 13 13;0;").plus(seconds: 5).seconds, 0)
    }

    func testAWholeGameToTheLastCardByHintsAndByFinishing() throws {
        let end = try XCTUnwrap((UInt32(1)...20).lazy.map { followHints(.start(seed: $0)) }.first { $0.isOver })
        XCTAssertGreaterThanOrEqual(end.points, 52 * 10 + 21 * 5)
        XCTAssertNil(end.draw())
        XCTAssertNil(end.hint())
        XCTAssertEqual(SolitaireGame.decode(end.encode()), end)
        var game = try XCTUnwrap(states(end.encode()).first { $0.canFinish })
        while let step = game.finishStep() { game = try XCTUnwrap(game.play(step)) }
        XCTAssertTrue(game.isOver)
        XCTAssertFalse(game.canFinish)
    }

    func testASavedGameComesBackWhole() throws {
        for seed in [0, 1, UInt32.max, 1 << 31] {
            for game in randomSolitaire(seed: seed, length: 40) {
                XCTAssertEqual(SolitaireGame.decode(game.plus(seconds: 9).encode()), game.plus(seconds: 9))
            }
        }
        XCTAssertEqual(SolitaireGame.start(seed: .max).encode(), "1;4294967295;0;")
    }

    func testADamagedSavedTextIsNoGame() throws {
        let good = try XCTUnwrap(randomSolitaire(seed: 8, length: 60).last).encode()
        XCTAssertNotNil(SolitaireGame.decode(good))
        let bad = ["", " 1;8;0;d", "1;8;0;d ", "1;\u{668};0;", "1;8;0;\u{e9}", "1;8;0;d\u{301}", "1;8;0;" + String(repeating: "d", count: 60_001),
                   String(repeating: "d", count: 200_001), "1;8;0;" + String(repeating: "wS1", count: 60_000), String(repeating: ";", count: 200_000),
                   "0" + good.dropFirst(), good + "8"]
        for text in bad { XCTAssertNil(SolitaireGame.decode(text), String(text.prefix(40))) }
        for cut in 0..<good.count {
            let text = String(good.prefix(cut))
            if let game = SolitaireGame.decode(text) { XCTAssertEqual(game.encode(), text) }
        }
    }

    func testTheLongestGameStillHasASavedText() throws {
        let full = try XCTUnwrap(SolitaireGame.decode("1;8;0;" + String(repeating: "d", count: 60_000)))
        XCTAssertEqual(full.moves, 60_000)
        XCTAssertNil(full.draw())
        XCTAssertEqual(full.undo()?.moves, 59_999)
    }
}

private let nothing = "-"
private let ranks = Array("A23456789TJQK"), suits = Array("SHDC")
private let takingPlaces: [SolitairePlace] = [.waste] + (0...3).map { .pile($0) } + (0...6).map { .column($0) }

/// Every state of a game that mixes hints, draws and any legal move, so that it goes far and also back from the suit piles.
func randomSolitaire(seed: UInt32, length: Int) -> [SolitaireGame] {
    var random = GameRandom(seed: seed ^ 0x5EED), states = [SolitaireGame.start(seed: seed)]
    while states.count < length, let game = states.last {
        let moves = game.everyMove()
        let action: SolitaireAction?
        switch random.next(4) {
        case 0: action = nil
        case 1: action = moves.isEmpty ? nil : moves[random.next(moves.count)]
        default: action = game.hint()
        }
        guard let next = game.play(action ?? .draw) else { break }
        states.append(next)
    }
    return states
}

private func followHints(_ start: SolitaireGame) -> SolitaireGame {
    var game = start
    for _ in 0..<2_000 {
        guard let next = game.hint().flatMap(game.play) else {
            XCTAssertNil(game.hint())
            return game
        }
        game = next
    }
    XCTFail("the hints of \(start.seed) never stop")
    return game
}

/// The states of a saved game, from the deal to its last action.
private func states(_ saved: String) throws -> [SolitaireGame] {
    let last = try XCTUnwrap(SolitaireGame.decode(saved))
    var states = [SolitaireGame.start(seed: last.seed)]
    for action in last.actions { states.append(try XCTUnwrap(states[states.count - 1].play(action))) }
    return states
}

extension SolitaireGame {
    fileprivate func everyCard() -> [Int] {
        let cards: [SolitaireCard] = stock + waste + columns.flatMap { $0.closed + $0.open }
        let up: [Int] = piles.enumerated().flatMap { suit, n in (0..<n).map { suit * 13 + $0 } }
        return (cards.map(\.id) + up).sorted()
    }

    fileprivate func everyMove() -> [SolitaireAction] {
        takingPlaces.flatMap { from -> [SolitaireAction] in
            let count = cards(at: from).count
            return (0..<count).flatMap { index in targets(from: from, index: index).map { .move(from: from, count: count - index, to: $0) } }
        }
    }

    fileprivate func everyTouch() -> [SolitaireAction?] {
        ([.stock] + takingPlaces).flatMap { place in
            (0..<max(cards(at: place).count, 1)).map { touch(place, index: $0) }
        }
    }

    /// stock;waste;suit piles;points;columns as closed/open. The last card of each list is on top.
    fileprivate var text: String {
        func text(_ cards: [SolitaireCard]) -> String { cards.map { String([ranks[$0.rank - 1], suits[$0.suit.rawValue]]) }.joined() }
        let columns = columns.map { $0.open.isEmpty ? "" : text($0.closed) + "/" + text($0.open) }.joined(separator: ",")
        return "\(text(stock));\(text(waste));\(piles.map(String.init).joined(separator: " "));\(points);\(columns)"
    }
}

extension Optional where Wrapped == SolitaireAction {
    fileprivate var text: String { self?.code ?? nothing }
}

extension Optional where Wrapped == SolitaireSpot {
    fileprivate var text: String { map { "\($0.place.code)\($0.index)" } ?? nothing }
}

private func cards<T: StringProtocol>(_ text: T) -> [SolitaireCard] {
    let signs = Array(text)
    return stride(from: 0, to: signs.count - 1, by: 2).map {
        SolitaireCard(id: suits.firstIndex(of: signs[$0 + 1])! * 13 + ranks.firstIndex(of: signs[$0])!)
    }
}

func solitaire(_ text: String) -> SolitaireGame {
    let parts = text.components(separatedBy: ";")
    var columns = parts[4].components(separatedBy: ",").map { column in
        let halves = column.components(separatedBy: "/")
        return SolitaireColumn(closed: cards(halves[0]), open: halves.count > 1 ? cards(halves[1]) : [])
    }
    while columns.count < 7 { columns.append(SolitaireColumn(closed: [], open: [])) }
    let board = SolitaireBoard(columns: columns, stock: cards(parts[0]), waste: cards(parts[1]), piles: parts[2].split(separator: " ").map { Int($0)! }, points: Int(parts[3])!)
    return SolitaireGame(seed: 1, seconds: 0, actions: [], board: board)
}

func solitaireColumn(_ closed: Int, _ open: Int) -> SolitaireColumn {
    SolitaireColumn(closed: (0..<closed).map(SolitaireCard.init(id:)), open: (0..<open).map(SolitaireCard.init(id:)))
}
