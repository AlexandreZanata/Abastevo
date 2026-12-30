import XCTest
@testable import AnpFuelCore

final class CargoGameTests: XCTestCase {
    func testTheSharedCases() throws {
        var game = CargoGame.start(seed: 1, pace: .calm)
        for (rule, input, expected) in try gameCases("cargo-v1") {
            let parts = input.components(separatedBy: ";")
            let actual: String
            switch rule {
            case "shape": actual = try piece(parts[0]).cells(number(parts[1])).map { "\($0.row),\($0.column)" }.joined(separator: " ")
            case "interval":
                let pace = try XCTUnwrap(CargoPace(rawValue: parts[0]))
                actual = try parts[1].split(separator: " ").map { String(pace.interval(try number(String($0)))) }.joined(separator: " ")
            case "start":
                game = CargoGame.start(seed: try XCTUnwrap(UInt32(parts[0])), pace: try XCTUnwrap(CargoPace(rawValue: parts[1])))
                actual = game.encode()
            case "play":
                let accepted = try play(&game, input)
                let closed = game.lastClosed.map(String.init).joined(separator: ",")
                actual = "\(accepted) \(game.landingRow) \(closed.isEmpty ? "-" : closed) \(game.encode())"
            case "saved":
                let saved = CargoGame.decode(input)
                actual = saved == nil ? "dropped" : "kept"
                game = saved ?? game
            case "outline":
                let (row, column) = (try number(parts[2]), try number(parts[3]))
                let cells = try piece(parts[0]).cells(number(parts[1])).map { CargoCell(row: row + $0.row, column: column + $0.column) }
                actual = CargoTable.outline(cells).map { c in [c.from, c.corner, c.to].map { "\(Int($0.x)),\(Int($0.y))" }.joined(separator: ",") }.joined(separator: " ")
            default: throw UnknownGameCase(rule: rule)
            }
            XCTAssertEqual(actual, expected, "\(rule) | \(input)")
        }
    }

    // B-BR-GAME-20

    func testANewGameHasAnEmptyTruckAndAPieceInTheMiddleOfTheFirstRow() {
        for seed in UInt32(0)...100 {
            let game = CargoGame.start(seed: seed, pace: .normal)
            XCTAssertEqual(game.grid, Array(repeating: nil, count: 126))
            XCTAssertEqual([game.turn, game.row, game.score, game.rows, game.placed], [0, 0, 0, 0, 0])
            XCTAssertEqual(game.column, game.piece == .i4 ? 2 : 3)
            XCTAssertEqual(game.ticksToFall, 42)
            XCTAssertFalse(game.isStarted || game.isOver)
        }
    }

    func testNineDifferentPiecesOfThreeOrFourCrates() {
        XCTAssertEqual(Set(CargoPiece.allCases.map { piece in Set((0...3).map { piece.cells($0) }) }).count, 9)
        for piece in CargoPiece.allCases {
            for turn in 0...3 {
                XCTAssertEqual(Set(piece.cells(turn)).count, piece == .i3 || piece == .l3 ? 3 : 4)
                XCTAssertEqual(piece.cells(turn).map(\.row).min(), 0)
                XCTAssertEqual(piece.cells(turn).map(\.column).min(), 0)
                XCTAssertEqual(piece.width(turn), piece.height((turn + 1) % 4))
            }
        }
    }

    // B-BR-GAME-21

    func testOneRowFallsAtTheLastTickOfTheInterval() {
        for (pace, interval) in [(CargoPace.calm, 60), (.normal, 42), (.fast, 27)] {
            let game = CargoGame.start(seed: 7, pace: pace)
            XCTAssertEqual(game.ticks(interval - 1).row, 0)
            XCTAssertEqual(game.ticks(interval - 1).ticksToFall, 1)
            let fallen = game.ticks(interval - 1).tick()
            XCTAssertEqual([fallen.row, fallen.ticksToFall], [1, interval])
            XCTAssertEqual(game.ticks(3 * interval).row, 3)
        }
    }

    func testTicksOneByOneAndTogetherAreTheSame() {
        let start = CargoGame.start(seed: 5, pace: .fast)
        XCTAssertEqual((0..<1_000).reduce(start) { game, _ in game.tick() }, start.ticks(1_000))
        XCTAssertEqual(start.ticks(0), start)
        XCTAssertEqual(start.ticks(-5), start)
    }

    func testAPieceThatCannotFallAtItsTurnStaysAndTheNextOneEnters() {
        let start = position(.o4, row: 12, column: 0, next: .i4)
        XCTAssertEqual(load(start.ticks(59)), "")
        let game = start.ticks(60)
        XCTAssertEqual(load(game), "OO......./OO.......")
        XCTAssertEqual([game.turn, game.row, game.column, game.placed, game.score], [0, 0, 2, 1, 0])
        XCTAssertEqual(game.piece, .i4)
        XCTAssertEqual(game.lastClosed, [])
    }

    func testOneToFourRowsLeaveTogetherAndGiveTheirPoints() {
        for (count, points) in [(1, 100), (2, 250), (3, 450), (4, 700)] {
            let lines = Array(repeating: "1111111..", count: 4 - count) + Array(repeating: "11111111.", count: count)
            let game = position(.i4, turn: 1, row: 10, column: 8, lines: lines, rows: 3, score: 300).ticks(60)
            XCTAssertEqual([game.score, game.rows], [points + 300, count + 3])
            XCTAssertEqual(game.lastClosed, Array(14 - count..<14))
            XCTAssertEqual(load(game), Array(repeating: "iiiiiii.I", count: 4 - count).joined(separator: "/"))
        }
    }

    func testRowsApartLeaveTogetherAndTheRestComesDownAsWholeRows() throws {
        let game = try XCTUnwrap(position(.i3, turn: 1, row: 11, column: 8, lines: ["1........", "11111111.", "1.111111.", "11111111."]).act(.drop))
        XCTAssertEqual(game.score, 250)
        XCTAssertEqual(game.lastClosed, [11, 13])
        XCTAssertEqual(load(game), "i......../i.iiiiiii")
        // The effect keeps the last rows until rows leave again.
        XCTAssertEqual(game.ticks(2_000).lastClosed, [11, 13])
        XCTAssertEqual(game.ticks(2_000).rows, 2)
    }

    // B-BR-GAME-22

    func testLeftAndRightActWhenThereIsRoomAndNeverTouchTheCounter() throws {
        let left = try XCTUnwrap(position(.o4, row: 5, column: 1).ticks(20).act(.left))
        XCTAssertEqual([left.column, left.ticksToFall], [0, 40])
        XCTAssertNil(left.act(.left))
        let right = try XCTUnwrap(position(.o4, row: 5, column: 6).act(.right))
        XCTAssertEqual(right.column, 7)
        XCTAssertNil(right.act(.right))
        let between = position(.o4, row: 12, column: 3, lines: ["111..1111"])
        XCTAssertNil(between.act(.left))
        XCTAssertNil(between.act(.right))
    }

    func testATurnTriesItsPlaceThenTheLeftThenTheRight() throws {
        let game = try XCTUnwrap(position(.t4, row: 5, column: 4).act(.turn))
        XCTAssertEqual([game.turn, game.row, game.column, game.ticksToFall], [1, 5, 4, 60])
        XCTAssertEqual(position(.t4, turn: 1, row: 5, column: 7).act(.turn)?.column, 6)
        func among(_ lines: String...) -> Int? { position(.s4, row: 11, lines: lines).act(.turn)?.column }
        XCTAssertEqual(among(".........", ".........", "........."), 3)
        XCTAssertEqual(among("...1.....", ".........", "........."), 2)
        XCTAssertEqual(among("...1.....", ".........", "...1....."), 4)
        XCTAssertNil(among("...1.....", ".........", "...1.1..."))
        XCTAssertNil(position(.i4, turn: 1, row: 5, column: 8).act(.turn))
        XCTAssertNil(position(.i4, row: 13).act(.turn))
    }

    func testDropGoesToTheLandingPlaceAndGivesAWholeIntervalToSlide() throws {
        let game = position(.o4, row: 2, column: 3, lines: ["...1....."]).ticks(50)
        let down = try XCTUnwrap(game.act(.drop))
        XCTAssertEqual([game.landingRow, down.row, down.landingRow, down.ticksToFall, down.placed], [11, 11, 11, 60, 0])
        let aside = try XCTUnwrap(down.ticks(59).act(.left)?.act(.left))
        XCTAssertEqual([aside.row, aside.landingRow, aside.ticksToFall], [11, 12, 1])
        XCTAssertEqual(aside.tick().row, 12)
        XCTAssertEqual(aside.ticks(61).placed, 1)
        XCTAssertEqual(load(down.ticks(60)), "...OO..../...OO..../...i.....")
        // A second drop locks at once.
        XCTAssertEqual(down.act(.drop)?.placed, 1)
        XCTAssertEqual(position(.o4, row: 12, column: 3).act(.drop)?.placed, 1)
    }

    func testTheHeightOfAColumnGoesUpToItsHighestCrateOverTheHoles() {
        let game = position(.o4, lines: [".11......", "111...11.", "1........", "..1.11111"])
        XCTAssertEqual(game.heights, [3, 4, 4, 0, 1, 1, 3, 3, 1])
        XCTAssertEqual(CargoGame.start(seed: 1, pace: .calm).heights, Array(repeating: 0, count: 9))
        XCTAssertEqual(position(.o4, lines: Array(repeating: "1........", count: 14)).heights.first, 14)
    }

    func testAPieceLocksInBoundedTimeWhateverThePlayerDoes() throws {
        for seed in UInt32(1)...12 {
            var random = GameRandom(seed: seed)
            var game = CargoGame.start(seed: seed, pace: .fast)
            var ticks = 0
            while game.placed == 0 {
                for _ in 0..<random.next(4) { game = game.act(CargoAction.allCases[random.next(3)]) ?? game }
                if game.landingRow > game.row && random.next(20) == 0 { game = try XCTUnwrap(game.act(.drop)) }
                game = game.tick()
                ticks += 1
            }
            XCTAssertLessThanOrEqual(ticks, 14 * 27)
        }
    }

    func testTheGameEndsWhenANewPieceDoesNotFit() throws {
        var game = CargoGame.start(seed: 3, pace: .calm)
        while !game.isOver { game = try XCTUnwrap(game.act(.drop)) }
        XCTAssertTrue((5...14).contains(game.placed))
        for action in CargoAction.allCases { XCTAssertNil(game.act(action)) }
        XCTAssertEqual(game.ticks(10_000), game)
        XCTAssertEqual(game.landingRow, game.row)
        XCTAssertEqual(CargoGame.decode(game.encode()), game)
    }

    func testAnActionStartsTheGameTimeAndAForbiddenActionDoNot() {
        let game = CargoGame.start(seed: 9, pace: .calm)
        XCTAssertFalse(game.ticks(2_000).isStarted)
        XCTAssertFalse(game.withPace(.fast).isStarted)
        for action in CargoAction.allCases { XCTAssertEqual(game.act(action)?.isStarted, true) }
    }

    func testAnotherPaceKeepsTheGameAndNeverWaitsLongerThanItsInterval() {
        let game = CargoGame.start(seed: 4, pace: .calm).ticks(10)
        var same = game.withPace(.fast)
        XCTAssertEqual(same.ticksToFall, 27)
        XCTAssertEqual(same.withPace(.calm).ticksToFall, 27)
        XCTAssertEqual(same.withPace(.calm).ticks(27).ticksToFall, 60)
        XCTAssertEqual(game.ticks(30).withPace(.fast).ticksToFall, 20)
        XCTAssertEqual(position(.o4, rows: 5, score: 500).withPace(.fast).ticksToFall, 26)
        same.pace = .calm
        same.ticksToFall = 50
        XCTAssertEqual(same, game)
    }

    // B-BR-GAME-02, whole games

    func testRandomPlayKeepsEveryCrateEndsAndDealsEachPieceOnceInARound() {
        for seed in UInt32(1)...12 {
            var random = GameRandom(seed: seed &* 7_919)
            var game = CargoGame.start(seed: seed, pace: CargoPace.allCases[Int(seed % 3)])
            var dealt = [game.piece]
            var steps = 0
            while !game.isOver && steps < 20_000 {
                steps += 1
                let before = game
                let choice = random.next(6)
                game = choice < 4 ? game.act(CargoAction.allCases[choice]) ?? game : game.ticks(random.next(12))
                XCTAssertTrue((1...game.pace.interval(game.rows)).contains(game.ticksToFall))
                if game.placed == before.placed {
                    XCTAssertGreaterThanOrEqual(game.row, before.row)
                    XCTAssertEqual(game.grid, before.grid)
                } else {
                    XCTAssertEqual(game.piece, before.next)
                    XCTAssertEqual(game.grid.filter { $0 != nil }.count + 9 * game.rows, dealt.map { $0.cells().count }.reduce(0, +))
                    XCTAssertFalse(stride(from: 0, to: 126, by: 9).contains { !game.grid[$0..<$0 + 9].contains(nil) })
                    var saved = game
                    saved.lastClosed = []
                    XCTAssertEqual(CargoGame.decode(game.encode()), saved)
                    dealt.append(game.piece)
                }
            }
            XCTAssertTrue(game.isOver, "seed \(seed) never ends")
            for start in stride(from: 0, to: dealt.count, by: 9) {
                let round = dealt[start..<min(start + 9, dealt.count)]
                XCTAssertEqual(Set(round).count, round.count)
            }
        }
    }

    // B-BR-GAME-03

    func testADamagedTextIsDropped() {
        let good = "1;5;162259680;NORMAL;1;950;9;31;35;0;0;2;IiJZl;........T.JS....TT.JSSOOLLTOOIT.ZZLiOOLlllZ.L.ZZTTTJJJ"
        XCTAssertNotNil(CargoGame.decode(good))
        for end in 0..<good.count { XCTAssertNil(CargoGame.decode(String(good.prefix(end)))) }
        // The Greek question mark is another way to write a semicolon in Unicode: equal text, other bytes.
        let greek = good.replacingOccurrences(of: ";", with: "\u{37e}")
        for text in ["", ";", "1", good + good, good + " ", " " + good, good + ";", good + "\n", good + "\r\n", greek, String(repeating: "x", count: 200_001), String(repeating: ";", count: 200_000)] {
            XCTAssertNil(CargoGame.decode(text))
        }
        let letters = Array(good)
        for i in letters.indices {
            for letter in ["0", ";", ".", "I", "x", "-", "\u{661}", "\u{37e}", "\u{301}", "\u{0}"] {
                let text = String(letters[..<i]) + letter + String(letters[(i + 1)...])
                if let game = CargoGame.decode(text) { XCTAssertEqual(Array(game.encode().utf8), Array(text.utf8)) }
            }
        }
        for i in 0...13 {
            for value in ["", "-1", "-0", "+1", "01", "2147483647", "2147483648", "4294967296", "9223372036854775807", String(repeating: "9", count: 4_000)] {
                var parts = good.components(separatedBy: ";")
                parts[i] = value
                let text = parts.joined(separator: ";")
                if let game = CargoGame.decode(text) { XCTAssertEqual(game.encode(), text) }
            }
        }
    }

    func testAnImpossibleTextIsDropped() {
        func text(
            random: String = "5", pace: String = "CALM", score: Int = 0, rows: Int = 0, placed: Int = 1, ticks: Int = 60,
            turn: Int = 0, row: Int = 0, column: Int = 3, order: String = "OLJTSZil", load: String = "IIII....."
        ) -> String { "1;7;\(random);\(pace);1;\(score);\(rows);\(placed);\(ticks);\(turn);\(row);\(column);\(order);\(load)" }
        XCTAssertNotNil(CargoGame.decode(text()))
        for wrong in [
            text(random: "0"), text(pace: "SLOW"), text(score: 100), text(load: "IIII....I"), text(load: "III......"), text(ticks: 0), text(ticks: 61),
            text(pace: "FAST", ticks: 28), text(turn: 4), text(column: 8), text(row: 13), text(row: 12, column: 0), text(order: "OLJTSZii"),
            text(order: "ILJTSZil"), text(order: "OLJTSZi"), text(order: "OLJTSZilI"), text(order: "OLJTSZix"), text(order: "OLJTSZi."),
            text(load: "IIIx....."), text(load: "IIII.............."), text(placed: 3, order: "JTSZil", load: "....OO..LIIIIOOLLL"),
            text(load: ".........IIII....."), text(load: "IIII...."), text(load: String(repeating: ".", count: 126) + "IIII....."),
        ] { XCTAssertNil(CargoGame.decode(wrong), wrong) }
        let scores = stride(from: 0, through: 1_000, by: 10).filter { CargoGame.decode(text(score: $0, rows: 3, placed: 9, order: "OLJTSZilI", load: "IIIIOOO..")) != nil }
        XCTAssertEqual(scores, [300, 350, 450])
    }

    // B-BR-GAME-07

    func testTheTableHasThePlacesOfTheApprovedPage() throws {
        XCTAssertEqual(CargoTable.field, CargoBox(x: 48, y: 72, width: 315, height: 490))
        XCTAssertEqual(CargoTable.center, CargoTable.field.x + CargoTable.field.width / 2)
        XCTAssertEqual(CargoTable.place(CargoCell(row: 13, column: 8)), CargoPoint(x: 328, y: 527))
        XCTAssertTrue(GameTableFit(width: 412, height: 634, title: CargoTable.title, board: CargoTable.board).showsTitle)
        XCTAssertEqual(CargoTable.next(.o4), [CargoPoint(x: 46, y: 0), CargoPoint(x: 69, y: 0), CargoPoint(x: 46, y: 23), CargoPoint(x: 69, y: 23)])
        XCTAssertEqual(CargoTable.next(.i4), [0, 23, 46, 69].map { CargoPoint(x: $0, y: 11.5) })
        XCTAssertTrue(CargoTable.touchesSign(x: 205.5, y: 609) && CargoTable.touchesSign(x: 110, y: 585) && CargoTable.touchesSign(x: 300, y: 633))
        XCTAssertFalse(CargoTable.touchesSign(x: 205.5, y: 561) || CargoTable.touchesSign(x: 60, y: 609) || CargoTable.touchesSign(x: 205.5, y: 640))
    }

    func testLanesGoFromThePieceToItsLandingPlace() throws {
        let page = position(.l4, turn: 2, row: 4, column: 3, lines: ["....1....", "........."])
        XCTAssertEqual(CargoTable.lanes(page), [
            CargoBox(x: 153, y: 282, width: 35, height: 175), CargoBox(x: 188, y: 247, width: 35, height: 210), CargoBox(x: 223, y: 247, width: 35, height: 210),
        ])
        XCTAssertEqual(CargoTable.lanes(try XCTUnwrap(page.act(.drop))), [])
        XCTAssertEqual(CargoTable.lanes(position(.i4, turn: 1, row: 9)), [])
        XCTAssertEqual(CargoTable.outline([]), [])
    }

    private func piece(_ name: String) throws -> CargoPiece { try XCTUnwrap(CargoPiece.allCases.first { "\($0)".uppercased() == name }) }
    private func number(_ text: String) throws -> Int { try XCTUnwrap(Int(text)) }

    /// Rows of the bottom of the truck: 1 is a crate.
    private func position(
        _ piece: CargoPiece, turn: Int = 0, row: Int = 0, column: Int = 3, lines: [String] = [], rows: Int = 0, score: Int = 0, next: CargoPiece = .o4
    ) -> CargoGame {
        var game = CargoGame.start(seed: 1, pace: .calm)
        game.grid = Array(repeating: nil, count: 126 - 9 * lines.count) + lines.joined().map { $0 == "1" ? .i3 : nil }
        (game.piece, game.turn, game.row, game.column, game.next) = (piece, turn, row, column, next)
        (game.rows, game.score) = (rows, score)
        XCTAssertFalse(game.isOver)
        return game
    }

    /// The rows with crates, from the top.
    private func load(_ game: CargoGame) -> String {
        stride(from: 0, to: 126, by: 9).map { start in String(game.grid[start..<start + 9].map { $0?.letter ?? "." }) }
            .drop { $0 == "........." }.joined(separator: "/")
    }

    /// Plays "L R T D 12 F": actions, ticks and paces (C, N, F). Gives 1 or 0 for each action that the rules took or not.
    private func play(_ game: inout CargoGame, _ program: String) throws -> String {
        let actions: [Substring: CargoAction] = ["L": .left, "R": .right, "T": .turn, "D": .drop]
        let paces: [Substring: CargoPace] = ["C": .calm, "N": .normal, "F": .fast]
        var accepted = ""
        for word in program.split(separator: " ") {
            if let action = actions[word] {
                let after = game.act(action)
                accepted += after == nil ? "0" : "1"
                game = after ?? game
            } else if let pace = paces[word] {
                game = game.withPace(pace)
            } else {
                game = game.ticks(try number(String(word)))
            }
        }
        return accepted.isEmpty ? "-" : accepted
    }
}
