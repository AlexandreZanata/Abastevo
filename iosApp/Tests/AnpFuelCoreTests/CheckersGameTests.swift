import XCTest
@testable import AnpFuelCore

final class CheckersGameTests: XCTestCase {
    func testTheOpeningHasTheRedCapsNearAndSevenMoves() {
        let game = CheckersGame.start(opener: .player, seed: 1)
        XCTAssertEqual(checkersText(game.position), "cccccccccccc........rrrrrrrrrrrr:P")
        XCTAssertEqual(game.texts, "a3b4 c3b4 c3d4 e3d4 e3f4 g3f4 g3h4")
        XCTAssertEqual(CheckersGame.start(opener: .phone, seed: 1).texts, "b6a5 b6c5 d6c5 d6e5 f6e5 f6g5 h6g5")
        XCTAssertEqual(CheckersSide.allCases.map(game.count), [12, 12])
        XCTAssertEqual(game.board[1], .phoneMan)
        XCTAssertEqual(game.board[56], .playerMan)
        XCTAssertNil(game.board[0])
        XCTAssertNil(game.lastMove)
        XCTAssertFalse(game.isStarted || game.isOver)
        XCTAssertEqual([nil, .player, .phone].map(CheckersGame.nextOpener), [.player, .phone, .player])
    }

    /// Where the numbers come from: see `CheckersGameTest.kt`, which goes deeper.
    func testTheNumberOfPositionsAfterEachDepthIsRight() {
        for (i, count) in [7, 49, 302, 1469, 7473].enumerated() {
            XCTAssertEqual(checkersLeaves(.opening(.player), i + 1), count)
        }
        XCTAssertEqual(checkersLeaves(.opening(.phone), 5), 7473)
    }

    func testAManWalksOneSquareForward() throws {
        XCTAssertEqual(try checkers(.player, "d4", "h8").texts, "d4c5 d4e5")
        XCTAssertEqual(try checkers(.phone, "a1", "d4").texts, "d4c3 d4e3")
    }

    func testACaptureIsAnObligationAndAManAlsoCapturesBackward() throws {
        XCTAssertEqual(try checkers(.player, "d4 a1", "c5").texts, "d4b6")
        let back = try checkers(.player, "d4 g1", "c3")
        XCTAssertEqual(back.texts, "d4b2")
        XCTAssertNil(back.play(CheckersMove(from: 62, path: [53], taken: [])))
        let after = try XCTUnwrap(back.play(back.moves[0]))
        XCTAssertEqual(CheckersSide.allCases.map(after.count), [2, 0])
        XCTAssertEqual(after.result, .playerWins)
        XCTAssertEqual(try checkers(.phone, "e3 a1", "d4 h8").texts, "d4f2")
    }

    func testOnlyTheWaysThatTakeTheMostPiecesCount() throws {
        XCTAssertEqual(try checkers(.player, "c3 e3", "d4 b6").texts, "e3c5a7")
        XCTAssertEqual(try checkers(.player, "e3 h8K", "d4 b6").texts, "e3c5a7", "a king has no preference")
        XCTAssertEqual(try checkers(.player, "c3", "b4K d4 f6").texts, "c3e5g7", "a taken king counts as one piece")
    }

    func testAKingFliesAndStopsWhereItWantsBehindThePiece() throws {
        XCTAssertEqual(try checkers(.player, "b2K", "h2").texts, "b2a3 b2c3 b2d4 b2e5 b2f6 b2g7 b2h8 b2a1 b2c1")
        XCTAssertEqual(try checkers(.player, "b2K", "e5").texts, "b2f6 b2g7 b2h8")
        XCTAssertEqual(try checkers(.player, "a1K", "c3 d4").texts, "a1b2", "two pieces without a gap are a wall")
    }

    func testAKingHasToStopWhereItCanGoOn() throws {
        XCTAssertEqual(try checkers(.player, "a1K", "c3 b6").texts, "a1d4a7")
        XCTAssertEqual(try checkers(.player, "a1K", "c3 e5").texts, "a1d4f6 a1d4g7 a1d4h8")
    }

    func testAPassedPieceStaysUntilTheEndAndStopsASecondPassage() throws {
        // Without b6 the king could come back from a7 and take f2 too.
        let game = try checkers(.player, "e3K", "b6 f2")
        XCTAssertEqual(game.texts, "e3a7 e3g1")
        XCTAssertEqual(game.play(game.moves[0])?.count(.phone), 1)
    }

    func testAManIsCrownedOnlyWhereItsMoveEnds() throws {
        func first(_ game: CheckersGame) throws -> CheckersGame { try XCTUnwrap(game.play(game.moves[0])) }
        let passes = try first(checkers(.player, "b6", "c7 e7 h2"))
        XCTAssertEqual(passes.lastMove?.text, "b6d8f6")
        XCTAssertEqual(passes.board[21], .playerMan)
        XCTAssertEqual(try first(checkers(.player, "b6", "c7 h2")).board[3], .playerKing)
        XCTAssertEqual(try first(checkers(.phone, "h4", "b2")).board[56], .phoneKing)
        XCTAssertEqual(try first(checkers(.phone, "d2 f2 h4", "c3")).board[46], .phoneMan)
    }

    func testWaysThatEndTheSameAreOneMoveAndEachCanBeEntered() throws {
        let game = try checkers(.player, "c3", "b4 b6 d4 d6 h8")
        XCTAssertEqual(game.texts, "c3a5c7e5c3")
        XCTAssertNil(game.enter(try XCTUnwrap(game.choose(square("c3"))), square("c3")), "a second touch on the piece is no move")
        for names in ["a5 c7 e5 c3", "e5 c7 a5 c3"] {
            var entry = try XCTUnwrap(game.choose(square("c3")))
            for name in names.split(separator: " ") { entry = try XCTUnwrap(game.enter(entry, square(name))) }
            let after = try XCTUnwrap(game.play(XCTUnwrap(entry.move)))
            XCTAssertEqual(CheckersSide.allCases.map(after.count), [1, 1])
            XCTAssertEqual(after.board[square("c3")], .playerMan)
        }
    }

    func testASideWithoutAMoveOrWithoutPiecesLoses() throws {
        let shut = try checkers(.player, "a3", "b4 c5")
        XCTAssertEqual(shut.result, .phoneWins)
        XCTAssertTrue(shut.isOver && shut.moves.isEmpty && shut.movable.isEmpty)
        XCTAssertNil(shut.choose(square("a3")))
        XCTAssertNil(shut.play(CheckersMove(from: square("a3"), path: [square("b4")], taken: [])))
        XCTAssertEqual(try checkers(.phone, "g5 f4", "h6").result, .playerWins)
        let last = try checkers(.player, "d4", "c5")
        XCTAssertEqual(last.play(last.moves[0])?.result, .playerWins)
    }

    func testTwentyMovesOfEachSideWithKingsOnlyAreADraw() throws {
        var game = try checkers(.player, "c1K a1", "f8K h8K")
        for _ in 0..<38 {
            game = try quietKingMove(game)
            XCTAssertNil(game.result)
        }
        XCTAssertEqual(try play(game, "a1b2").recent.count, 1, "a man starts the count again")
        game = try quietKingMove(game)
        XCTAssertNil(game.result)
        game = try quietKingMove(game)
        XCTAssertEqual(game.result, .drawKings)
        XCTAssertTrue(game.moves.isEmpty)
    }

    func testACaptureStartsTheCountOfQuietMovesAgain() throws {
        let game = try play(play(checkers(.player, "a1K c1K", "f8K h8K"), "c1d2"), "h8g7")
        XCTAssertEqual(game.recent.count, 3)
        XCTAssertEqual(try play(game, "a1h8").recent.count, 1)
    }

    func testTheThirdTimeOfAPositionIsADraw() throws {
        var game = try checkers(.player, "c1K", "f8K")
        for move in "c1d2 f8e7 d2c1 e7f8 c1d2 f8e7 d2c1 e7f8".split(separator: " ") {
            XCTAssertNil(game.result, String(move))
            game = try play(game, String(move))
        }
        XCTAssertEqual(game.result, .drawRepetition)
    }

    /// One king comes back in three moves and the other in two, so the same board also comes with the other side to move.
    func testTheSameBoardWithTheOtherSideToMoveIsAnotherPosition() throws {
        var game = try checkers(.player, "c1K", "f8K")
        let board = game.board
        let round = "c1d2 f8e7 d2e3 e7f8 e3c1 f8e7 c1d2 e7d6 d2c1 d6f8".split(separator: " ")
        for move in round + round {
            XCTAssertNil(game.result, String(game.log.count))
            game = try play(game, String(move))
            if game.log.count % 5 == 0 { XCTAssertEqual(game.board, board) }
        }
        XCTAssertEqual(game.result, .drawRepetition)
    }

    func testACaptureIsEnteredSquareBySquare() throws {
        let game = try checkers(.player, "a1K", "c3 b6")
        let start = try XCTUnwrap(game.choose(square("a1")))
        XCTAssertEqual(start, CheckersEntry(from: square("a1"), path: [], taken: [], next: [square("d4")], move: nil))
        let step = try XCTUnwrap(game.enter(start, square("d4")))
        XCTAssertEqual(step, CheckersEntry(from: square("a1"), path: [square("d4")], taken: [square("c3")], next: [square("a7")], move: nil))
        XCTAssertEqual(game.enter(step, square("a7"))?.move, game.moves[0])
        XCTAssertEqual(game.enter(start, square("a7"))?.move, game.moves[0], "the last square is enough")
        for wrong in [square("b2"), square("c3"), square("e5"), square("a1"), -1, 64] { XCTAssertNil(game.enter(start, wrong)) }
        XCTAssertNil(CheckersGame.start(opener: .player, seed: 1).enter(step, square("a7")))
    }

    func testALastSquareThatFitsTwoMovesNeedsTheSquaresOnTheWay() throws {
        let game = try checkers(.player, "a5K", "b6 d6 f6 e3")
        XCTAssertEqual(game.texts, "a5c7e5g7 a5c7e5h8 a5c7f4d2 a5c7f4c1 a5d8g5d2 a5d8g5c1")
        let start = try XCTUnwrap(game.choose(square("a5")))
        XCTAssertEqual(start.next, [square("c7"), square("d8")])
        XCTAssertNil(game.enter(start, square("d2")))
        XCTAssertEqual(game.enter(try XCTUnwrap(game.enter(start, square("c7"))), square("d2"))?.move?.text, "a5c7f4d2")
        XCTAssertEqual(game.enter(start, square("g7"))?.move?.text, "a5c7e5g7")
        // b6 is the first stop of three ways and the last of another: the step comes first.
        let both = try checkers(.player, "g1K", "c7 f6 f4 f2")
        let first = both.enter(try XCTUnwrap(both.choose(square("g1"))), square("b6"))
        XCTAssertEqual(first, CheckersEntry(from: square("g1"), path: [square("b6")], taken: [square("f2")], next: [square("d8")], move: nil))
    }

    func testASecondTouchOnAPieceThatWaitsInItsCaptureIsNotTheWayAround() throws {
        let game = try checkers(.player, "a3 h2", "b4 d6 f6 f4 d4")
        let step = try XCTUnwrap(game.enter(try XCTUnwrap(game.choose(square("a3"))), square("c5")))
        XCTAssertEqual(step.next, ["e7", "e3"].map(square))
        XCTAssertNil(game.enter(step, square("c5")))
        let end = try ["e7", "g5", "e3", "c5"].reduce(step) { try XCTUnwrap(game.enter($0, square($1))) }
        XCTAssertEqual(end.move?.text, "a3c5e7g5e3c5")
    }

    func testOnlyPiecesWithAMoveCanBeChosen() {
        let game = CheckersGame.start(opener: .player, seed: 1)
        XCTAssertEqual(game.movable, ["a3", "c3", "e3", "g3"].map(square))
        for wrong in [-1, 64, 1000, square("b2"), square("b6"), square("d4")] { XCTAssertNil(game.choose(wrong)) }
        for (from, path) in [(41, [32]), (-5, [900]), (40, []), (40, [33, 24])] {
            XCTAssertNil(game.play(CheckersMove(from: from, path: path, taken: [])))
        }
    }

    func testUndoTakesBackTheAnswerOfThePhoneAndTheMoveOfThePlayer() throws {
        var game = CheckersGame.start(opener: .player, seed: 1)
        XCTAssertNil(game.undo())
        game = try play(game, "c3d4")
        XCTAssertTrue(game.isStarted)
        XCTAssertEqual(game.undo()?.encode(), "1;0;1;", "before the answer")
        game = try play(game, "b6a5")
        XCTAssertEqual(game.undo()?.encode(), "1;0;1;")
        game = try play(play(game, "g3f4"), "a5b4")
        XCTAssertEqual(game.undo()?.encode(), "1;0;1;c3d4 b6a5")
        XCTAssertEqual(game.undo()?.undo()?.encode(), "1;0;1;")
    }

    func testUndoNeverTakesBackOnlyTheOpeningOfThePhone() throws {
        let opening = try play(.start(opener: .phone, seed: 1), "b6a5")
        XCTAssertFalse(opening.isStarted || opening.canUndo)
        XCTAssertNil(opening.undo())
        let game = try play(play(opening, "c3d4"), "d6e5")
        XCTAssertEqual(game.undo(), opening)
        XCTAssertNil(game.undo()?.undo())
    }

    /// Kings that move at random walk into a capture long before a draw: one game in 4000 ends in one. So in two of three
    /// games they first make the moves that offer nothing, and in one of the two only choose between the first two of them.
    func testWholeGamesKeepTheRules() throws {
        var results = Set<CheckersResult>()
        let buffers = CheckersMoves()
        for seed in 1...180 {
            var random = GameRandom(seed: UInt32(seed))
            var game = CheckersGame.start(opener: CheckersSide.allCases[seed % 2], seed: UInt32(seed))
            while !game.isOver {
                let position = game.position
                buffers.fill(own: position.own, foe: position.foe, kings: position.kings, up: game.turn == .player)
                let ends = (0..<buffers.size).map { i in [buffers.from[i], buffers.to[i]] + (0..<64).filter { buffers.taken[i] >> $0 & 1 == 1 } }
                XCTAssertEqual(game.moves.map(\.end), ends)
                XCTAssertEqual(Set(game.moves.map(\.from)), Set(game.movable))
                let calm = calmKingMoves(game).prefix([0, 2, 99][seed % 3])
                let choices = calm.isEmpty ? game.moves : Array(calm)
                let move = choices[random.next(choices.count)]
                var entry = game.choose(move.from)
                for square in move.path { entry = game.enter(try XCTUnwrap(entry), square) }
                XCTAssertEqual(entry?.move, move)
                let next = try XCTUnwrap(game.play(move))
                XCTAssertEqual(next.position.player & next.position.phone, 0)
                XCTAssertEqual(next.position.kings & ~(next.position.player | next.position.phone), 0)
                XCTAssertEqual(next.count(game.turn.other), game.count(game.turn.other) - move.taken.count)
                XCTAssertEqual(next.count(game.turn), game.count(game.turn))
                XCTAssertFalse(next.board.prefix(8).contains(.playerMan) || next.board.suffix(8).contains(.phoneMan))
                XCTAssertLessThanOrEqual(next.recent.count, CheckersGame.quietLimit + 1)
                game = next
            }
            if let result = game.result { results.insert(result) }
            XCTAssertEqual(CheckersGame.decode(game.encode()), game)
            guard game.result != .playerWins else { XCTAssertNil(game.undo()); continue }
            let back = try XCTUnwrap(game.undo())
            XCTAssertEqual(back.turn, .player)
            XCTAssertTrue((1...2).contains(game.log.count - back.log.count))
        }
        XCTAssertEqual(results, Set(CheckersResult.allCases))
    }

    func testADamagedTextIsNoGame() {
        let good = "1;0;4294967295;c3d4 b6a5 g3f4"
        XCTAssertEqual(CheckersGame.decode(good)?.encode(), good)
        XCTAssertEqual(CheckersGame.decode("1;1;0;")?.encode(), "1;1;0;")
        let wrong = [
            "", ";", "1", "1;0;5", "2;0;5;", "1;2;5;", "1;-1;5;", "1;+0;5;", "1;00;5;", "1;0;-5;", "1;0;05;", "1;0;+5;", "1;0;4294967296;", "1;0;5;;",
            "1;0;5; ", "1;0;5;c3d4 ", "1;0;5;c3d4  b6a5", "1;0;5;c3", "1;0;5;c3d", "1;0;5;c3d4b6a5", "1;0;5;C3d4", "1;0;5;c3e5", "1;0;5;c3d9", "1;0;5;i3d4",
            "1;0;5;b6a5", "1;0;5;c3d4 c3b4", "1;1;5;c3d4", "1;0;\u{0665};", " 1;0;5;", "1;0;5;c3d4\n", "1;0;99999999999999999999;",
            "1\u{037E}0;5;",
        ]
        for text in wrong { XCTAssertNil(CheckersGame.decode(text), text) }
        for length in 0..<good.count - 1 {
            let part = String(good.prefix(length))
            if let game = CheckersGame.decode(part) { XCTAssertEqual(game.encode(), part) }
        }
        XCTAssertNil(CheckersGame.decode("1;0;5;" + String(repeating: "c3d4 ", count: 39_999)))
        XCTAssertNil(CheckersGame.decode("1;0;5;" + String(repeating: "a1", count: 90_000)))
        XCTAssertNil(CheckersGame.decode(String(repeating: ";", count: 300_000)))
    }

    func testATouch22UnitsBesideTheMiddleOfADarkSquareStillHitsIt() {
        for square in 0..<64 where (square / 8 + square % 8) % 2 == 1 {
            for (dx, dy) in [(0, 0), (-22, 0), (22, 0), (0, -22), (0, 22), (-22, -22), (22, 22), (-22, 22), (22, -22)] as [(Float, Float)] {
                XCTAssertEqual(CheckersTable.squareAt(x: CheckersTable.centerX(square) + dx, y: CheckersTable.centerY(square) + dy), square)
            }
        }
        XCTAssertLessThanOrEqual(CheckersTable.wonCapsTop + CheckersTable.wonCap, CheckersTable.title + CheckersTable.board)
    }

    func testTheSharedCasesOfTheRules() throws { try checkSharedCases { !checkersPhoneRules.contains($0) } }

    func testTheSharedCasesOfThePhone() throws { try checkSharedCases(checkersPhoneRules.contains) }

    private func checkSharedCases(_ isMine: (String) -> Bool) throws {
        for (rule, input, expected) in try gameCases("checkers-v1") where isMine(rule) {
            XCTAssertEqual(try checkersCase(rule, input), expected, "\(rule) | \(input)")
        }
    }

    private func play(_ game: CheckersGame, _ text: String) throws -> CheckersGame {
        try XCTUnwrap(game.play(XCTUnwrap(game.moves.first { $0.text == text })))
    }

    /// Moves of kings that neither take nor offer a capture.
    private func calmKingMoves(_ game: CheckersGame) -> [CheckersMove] {
        game.moves.filter { $0.taken.isEmpty && game.board[$0.from]?.isKing == true && game.position.after($0).ways().allSatisfy(\.taken.isEmpty) }
    }

    /// One of them that leads to a new position.
    private func quietKingMove(_ game: CheckersGame) throws -> CheckersGame {
        try XCTUnwrap(calmKingMoves(game).lazy.compactMap(game.play).first { !game.recent.contains($0.position) })
    }
}

let checkersPhoneRules: Set<String> = ["best", "end", "match"]

func square(_ name: any StringProtocol) -> Int {
    let bytes = name.utf8.map(Int.init)
    return (56 - bytes[1]) * 8 + bytes[0] - 97
}

extension CheckersGame {
    var texts: String { moves.map(\.text).joined(separator: " ") }
}

/// A game from a position made by hand: "a1K c3" is a king and a man.
func checkers(_ turn: CheckersSide, _ player: String, _ phone: String, seed: UInt32 = 1) throws -> CheckersGame {
    func bits(_ names: [Substring]) -> UInt64 { names.reduce(0) { $0 | 1 << square($1) } }
    let own = player.split(separator: " "), foe = phone.split(separator: " ")
    let kings = (own + foe).filter { $0.hasSuffix("K") }
    return CheckersGame(opener: turn, seed: seed, position: CheckersPosition(player: bits(own), phone: bits(foe), kings: bits(kings), turn: turn))
}

/// The 32 dark squares, far row first, and the side to move. r and R are the caps of the player, c and C of the phone.
func checkersText(_ position: CheckersPosition) -> String {
    (0..<64).filter { ($0 / 8 + $0 % 8) % 2 == 1 }.map { square -> String in
        switch position.pieceAt(square) {
        case nil: return "."
        case .playerMan: return "r"
        case .playerKing: return "R"
        case .phoneMan: return "c"
        case .phoneKing: return "C"
        }
    }.joined() + (position.turn == .player ? ":P" : ":F")
}

func checkersGame(_ text: String) -> CheckersGame {
    let letters = Array(text)
    func bits(_ kinds: String) -> UInt64 { (0..<32).filter { kinds.contains(letters[$0]) }.reduce(0) { $0 | 1 << ($1 * 2 + ($1 / 4 % 2 == 0 ? 1 : 0)) } }
    let turn: CheckersSide = text.hasSuffix(":P") ? .player : .phone
    return CheckersGame(opener: turn, seed: 1, position: CheckersPosition(player: bits("rR"), phone: bits("cC"), kings: bits("RC"), turn: turn))
}

func checkersLeaves(_ position: CheckersPosition, _ depth: Int) -> Int {
    let moves = CheckersMoves()
    let up = position.turn == .player
    moves.fill(own: position.own, foe: position.foe, kings: position.kings, up: up)
    if depth == 1 { return moves.size }
    return (0..<moves.size).reduce(0) { leaves, i in
        let from: UInt64 = 1 << moves.from[i], to: UInt64 = 1 << moves.to[i]
        let mine = CheckersMoves.moved(position.own, from: from, to: to)
        let left = position.foe & ~moves.taken[i]
        let kings = CheckersMoves.crowned(position.kings, from: from, to: to, taken: moves.taken[i], up: up)
        return leaves + checkersLeaves(CheckersPosition(player: up ? mine : left, phone: up ? left : mine, kings: kings, turn: position.turn.other), depth - 1)
    }
}

/// The answer of this app to one row of `checkers-v1.psv`.
func checkersCase(_ rule: String, _ input: String) throws -> String {
    let parts = input.split(separator: ";", maxSplits: 1, omittingEmptySubsequences: false).map(String.init)
    func decoded(_ text: String) throws -> CheckersGame { try XCTUnwrap(CheckersGame.decode(text)) }
    func level(_ name: String) throws -> CheckersLevel { try XCTUnwrap(CheckersLevel(rawValue: name)) }
    switch rule {
    case "leaves": return String(checkersLeaves(checkersGame(parts[0]).position, try XCTUnwrap(Int(parts[1]))))
    case "ways":
        let game = checkersGame(input)
        return game.position.ways().map(\.text).joined(separator: " ") + ";\(game.moves.count)"
    case "enter":
        let game = checkersGame(parts[0]), squares = parts[1].split(separator: " ").map(square)
        func text(_ entry: CheckersEntry?) -> String {
            guard let entry else { return "no" }
            func join(_ squares: [Int]) -> String { squares.map(String.init).joined(separator: "-") }
            return "\(entry.from)>\(join(entry.path)) x\(join(entry.taken)) ?\(join(entry.next))" + (entry.move.map { " " + $0.text } ?? "")
        }
        var entry = game.choose(squares[0])
        var texts = [text(entry)]
        for square in squares.dropFirst() {
            entry = entry.flatMap { game.enter($0, square) }
            texts.append(text(entry))
        }
        return texts.joined(separator: ", ")
    case "game": return try checkersTrace(input)
    case "undo": return try decoded(input).undo()?.encode() ?? "no"
    case "damaged": return CheckersGame.decode(input)?.encode() ?? "no"
    case "best": return try decoded(parts[1]).best(level(parts[0]))?.text ?? "no"
    case "end": return checkersGame(parts[1]).best(try level(parts[0]))?.text ?? "no"
    case "match": // level of the player, level of the phone, opener, seed, most moves
        let words = input.components(separatedBy: ";")
        let player = try level(words[0]), phone = try level(words[1]), most = try XCTUnwrap(Int(words[4]))
        var game = CheckersGame.start(opener: words[2] == "P" ? .player : .phone, seed: try XCTUnwrap(UInt32(words[3])))
        while !game.isOver, game.log.count < most {
            let move = try XCTUnwrap(game.best(game.turn == .player ? player : phone))
            game = try XCTUnwrap(game.play(move))
        }
        return game.encode()
    case "touch": return CheckersTable.squareAt(x: try XCTUnwrap(Float(parts[0])), y: try XCTUnwrap(Float(parts[1]))).map(String.init) ?? "no"
    case "cap": return String(Int(CheckersTable.wonCapLeft(try XCTUnwrap(Int(parts[0])), count: try XCTUnwrap(Int(parts[1]))) * 100))
    default: throw UnknownGameCase(rule: rule)
    }
}

/// The end of a game and a sum over every position on the way with all its ways.
func checkersTrace(_ text: String) throws -> String {
    let game = try XCTUnwrap(CheckersGame.decode(text))
    var sum: UInt32 = 0
    var step = CheckersGame.start(opener: game.opener, seed: game.seed)
    for move in game.log {
        let ways = step.position.ways().map(\.text).joined(separator: " ")
        for byte in "\(checkersText(step.position))\(ways)\(step.moves.count)\(step.movable)\(step.recent.count)".utf8 { sum = sum &* 31 &+ UInt32(byte) }
        step = try XCTUnwrap(step.play(move))
    }
    XCTAssertEqual(step, game)
    let counts = CheckersSide.allCases.map { String(game.count($0)) }.joined(separator: " ")
    return "\(checkersText(game.position));\(game.result?.rawValue ?? "-");\(counts);\(game.recent.count);\(sum)"
}
