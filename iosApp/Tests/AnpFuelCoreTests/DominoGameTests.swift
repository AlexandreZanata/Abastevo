import XCTest
@testable import AnpFuelCore

final class DominoGameTests: XCTestCase {
    // B-BR-GAME-50

    func testADealGivesSevenTilesToEachSideAndFourteenToThePile() {
        for seed in UInt32(0)...100 {
            let game = DominoGame.start(seed: seed)
            XCTAssertEqual([game.player.hand.count, game.phone.hand.count, game.pile.count], [7, 7, 14])
            XCTAssertEqual(Set(allTiles(game)), Set(DominoTile.all))
            XCTAssertFalse(game.isStarted || game.isOver)
        }
        XCTAssertEqual(Set(DominoTile.all).count, 28)
    }

    func testTheHighestDoubleOpensTheFirstRoundOrElseTheHeaviestTile() throws {
        var withoutDouble = 0
        for seed in UInt32(0)...1500 {
            let game = DominoGame.start(seed: seed)
            let hands = game.player.hand + game.phone.hand
            var best = hands.filter(\.isDouble).max { $0.a < $1.a }
            if best == nil {
                withoutDouble += 1
                best = hands.max { ($0.pips, $0.b) < ($1.pips, $1.b) }
            }
            let opening = try XCTUnwrap(best)
            XCTAssertEqual(game.openingTile, opening)
            XCTAssertEqual(game.turn, game.opener)
            XCTAssertEqual(game.seat(game.turn).hand.filter { !game.playableEnds($0).isEmpty }, [opening])
            XCTAssertEqual(game.playableEnds(opening), [.right])
            XCTAssertNil(game.play(opening, .left))
            XCTAssertNil(game.draw())
            XCTAssertNil(game.pass())
            let opened = try XCTUnwrap(game.play(opening, .right))
            XCTAssertEqual(opened.chain, [DominoLink(opening.a, opening.b)])
            XCTAssertEqual(opened.turn, game.turn.other)
            XCTAssertNil(opened.openingTile)
        }
        XCTAssertGreaterThan(withoutDouble, 0)
    }

    func testATileGoesToAnEndWithItsNumberAndTurnsToIt() throws {
        let game = position("13 25 56 00", "44 12", chain: "36 61")
        XCTAssertEqual(game.ends, [3, 1])
        XCTAssertEqual(game.playableEnds(tile("13")), [.left, .right])
        XCTAssertEqual(game.playableEnds(tile("25")), [])
        let left = try XCTUnwrap(game.play(tile("13"), .left))
        XCTAssertEqual(text(left.chain), "13 36 61")
        XCTAssertEqual(left.start, 1)
        let right = try XCTUnwrap(game.play(tile("13"), .right))
        XCTAssertEqual(text(right.chain), "36 61 13")
        XCTAssertEqual(right.start, 0)
        XCTAssertEqual(right.turn, .phone)
        XCTAssertEqual(names(right.player.hand), "25 56 00")
        XCTAssertEqual(right.lastAction, DominoAction(side: .player, move: .play(tile("13"), .right), drawn: nil))
        XCTAssertEqual(right.playableEnds(tile("25")), [], "not the turn of the player")
        XCTAssertNil(game.play(tile("25"), .left))
        XCTAssertNil(game.play(tile("12"), .right), "a tile of the phone")
        XCTAssertNil(game.play(tile("36"), .left), "a tile of the table")
        XCTAssertNil(game.play(DominoTile(3, 1), .left), "not a tile")
    }

    func testWhoCannotPlayDrawsOneByOneUntilATileFits() throws {
        let game = position("25 56", "44 12", pile: "00 13 22", chain: "36 61")
        XCTAssertTrue(game.canDraw)
        XCTAssertNil(game.pass())
        let once = try XCTUnwrap(game.draw())
        XCTAssertEqual(names(once.player.hand), "25 56 00")
        XCTAssertEqual(once.turn, .player)
        XCTAssertEqual(once.lastAction, DominoAction(side: .player, move: .draw, drawn: tile("00")))
        let twice = try XCTUnwrap(once.draw())
        XCTAssertEqual(names(twice.pile), "22")
        XCTAssertFalse(twice.canDraw || twice.canPass)
        XCTAssertNil(twice.draw())
        XCTAssertNotNil(twice.play(tile("13"), .left))
        let phone = try XCTUnwrap(position("33 14", "25 56", pile: "00 13", chain: "36 61", turn: .phone).draw())
        XCTAssertEqual(phone.lastAction, DominoAction(side: .phone, move: .draw, drawn: nil))
    }

    func testWithAnEmptyPileTheTurnPasses() throws {
        let game = position("25 56", "14 12", chain: "36 61")
        XCTAssertNil(game.draw())
        let next = try XCTUnwrap(game.pass())
        XCTAssertEqual(next.turn, .phone)
        XCTAssertEqual(next.player.hand, game.player.hand)
        XCTAssertNil(next.pass())
        XCTAssertNil(position("13", "44", chain: "36 61").pass(), "a tile fits")
    }

    // B-BR-GAME-51

    func testAnEmptyHandWinsThePointsLeftInTheOtherHand() throws {
        let end = try XCTUnwrap(position("13", "44 12", pile: "55 66", chain: "36 61").play(tile("13"), .left))
        XCTAssertEqual(end.roundResult, DominoRound(winner: .player, points: 11, isBlocked: false, playerPips: 0, phonePips: 11))
        XCTAssertEqual([end.player.points, end.phone.points, end.roundsPlayed], [11, 0, 1])
        for move in everyMove { XCTAssertNil(end.act(move)) }
        XCTAssertNil(end.phoneAction())
        XCTAssertNil(end.hint())
    }

    func testTheRoundIsBlockedWhenBothOpenNumbersAreUsedUp() throws {
        let chain = "16 65 51 11 14 42 21 13 30"
        func result(_ player: String, _ phone: String, _ pile: String = "") -> DominoRound? {
            position(player, phone, pile: pile, chain: chain).play(tile("01"), .right)?.roundResult
        }
        XCTAssertEqual(result("01 25 66", "33 02", "55"), DominoRound(winner: .phone, points: 11, isBlocked: true, playerPips: 19, phonePips: 8))
        XCTAssertEqual(result("01 02", "33 22"), DominoRound(winner: .player, points: 8, isBlocked: true, playerPips: 2, phonePips: 10))
        XCTAssertEqual(result("01 35", "33 02"), DominoRound(winner: nil, points: 0, isBlocked: true, playerPips: 8, phonePips: 8))
        let open = try XCTUnwrap(position("01 35 66", "33 04", pile: "25", chain: "26 65 51 11 14 42 21 13 30").play(tile("01"), .right))
        XCTAssertNil(open.roundResult)
    }

    func testTheWinnerOpensTheNextRoundAndAfterATieTheSameSideAgain() throws {
        let won = try XCTUnwrap(position("13", "44 12", chain: "36 61", opener: .phone).play(tile("13"), .left)?.nextRound())
        XCTAssertEqual(won.turn, .player)
        XCTAssertEqual(won.player.points, 11)
        XCTAssertTrue(won.player.hand.allSatisfy { won.playableEnds($0) == [.right] })
        XCTAssertNil(won.lastAction)
        for side in DominoSide.allCases {
            let tie = position("01 35", "33 02", chain: "16 65 51 11 14 42 21 13 30", opener: side).play(tile("01"), .right)
            XCTAssertEqual(tie?.nextRound()?.turn, side)
        }
        XCTAssertNil(position("13", "44", chain: "36 61").nextRound(), "the round is not over")
    }

    func testTheFirstSideWith100PointsWinsTheMatch() throws {
        let end = try XCTUnwrap(position("13", "44 12", chain: "36 61", points: (89, 99)).play(tile("13"), .left))
        XCTAssertTrue(end.isOver && end.isMatchOver)
        XCTAssertEqual(end.matchWinner, .player)
        XCTAssertNil(end.nextRound())
        let near = try XCTUnwrap(position("13", "44 12", chain: "36 61", points: (88, 99)).play(tile("13"), .left))
        XCTAssertFalse(near.isOver)
        XCTAssertNotNil(near.nextRound())
    }

    func testMatchesKeepTheRulesAndComeBackFromTheirText() throws {
        for seed in UInt32(1)...6 {
            var random = GameRandom(seed: seed)
            let end = try match(seed, &random) { game in
                XCTAssertEqual(allTiles(game).count, 28)
                XCTAssertEqual(Set(allTiles(game)), Set(DominoTile.all))
                for (left, right) in zip(game.chain, game.chain.dropFirst()) { XCTAssertEqual(left.right, right.left) }
                for side in DominoSide.allCases {
                    let seat = game.seat(side)
                    for number in 0...6 { XCTAssertLessThanOrEqual(seat.hand.filter { $0.has(number) }.count, seat.could[number]) }
                }
                XCTAssertEqual(Set(everyMove.filter { game.act($0) != nil }), Set(options(game)))
                XCTAssertEqual(DominoGame.decode(game.encode()), game)
            }
            XCTAssertEqual(DominoGame.decode(end.encode()), end)
        }
    }

    // B-BR-GAME-03

    func testADamagedTextIsNoGame() throws {
        var game = DominoGame.start(seed: 20_261_229)
        while game.roundResult == nil { game = try XCTUnwrap((game.phoneAction() ?? game.hint()).flatMap(game.act)) }
        let text = try XCTUnwrap(game.nextRound()).encode()
        XCTAssertNotNil(DominoGame.decode(text))
        let log = text.dropFirst("1;20261229;".count)
        let bad = [
            "", "1", "1;", "1;5", ";;", "2;20261229;\(log)", "01;20261229;\(log)", "1;20261229;\(log);", "1;20261229;\(log) ", " \(text)", "\(text)\n",
            "1;;\(log)", "1;-1;", "1;+5;", "1;05;", "1;4294967296;", "1;99999999999999999999;", "1;1e3;", "1;x;", "1;\u{665};", "1;5\u{301};", "1;\u{301}5;",
            "1;20261228;\(log)", "1;20261229;N", "1;20261229;D", "1;20261229;P", "1;20261229;R", "1;20261229;0", "1;20261229;66", "1;20261229;66X",
            "1;20261229;\(log)N", "1;20261229;\(log.lowercased())", "1;20261229;\(log.dropFirst())", "1;20261229;\(log.dropLast(2))",
            "1;20261229;" + String(repeating: "N", count: 150_000), "1;20261229;\(log)" + String(repeating: "9", count: 200_000),
            String(repeating: "\u{e9}", count: 300_000), "1;5;\u{0}", "nil",
        ]
        for item in bad { XCTAssertNil(DominoGame.decode(item), String(item.prefix(60))) }
        for length in 0..<text.count {
            let part = String(text.prefix(length))
            if let game = DominoGame.decode(part) { XCTAssertEqual(game.encode(), part) }
        }
    }

    // The phone and the hint

    func testThePhoneBeatsAPlayerWithoutAPlan() throws {
        var won = 0
        for seed in UInt32(1)...15 {
            var random = GameRandom(seed: seed + 70_000)
            if try match(seed, &random).matchWinner == .phone { won += 1 }
        }
        XCTAssertGreaterThan(won, 10)
    }

    func testThePhoneDecidesTheSameWhenTheHiddenTilesChangePlaces() throws {
        var shuffle = GameRandom(seed: 77)
        var swaps = 0
        for seed in UInt32(1)...6 {
            var random = GameRandom(seed: seed + 500)
            try match(seed, &random) { game in
                let side = game.turn
                let other = game.seat(side.other)
                let hidden = shuffle.shuffled(other.hand + game.pile)
                let hand = Array(hidden.prefix(other.hand.count))
                guard (0...6).allSatisfy({ number in hand.filter { $0.has(number) }.count <= other.could[number] }) else { return }
                var changed = game
                let seat = DominoSeat(hand: hand, points: other.points, could: other.could)
                if side == .phone { changed.player = seat } else { changed.phone = seat }
                changed.pile = Array(hidden.dropFirst(hand.count))
                XCTAssertEqual(changed.phoneAction(), game.phoneAction())
                XCTAssertEqual(changed.hint(), game.hint())
                if Set(hand) != Set(other.hand) { swaps += 1 }
            }
        }
        XCTAssertGreaterThan(swaps, 200)
    }

    func testThePhoneDrawsAndPassesWhenItMust() {
        XCTAssertEqual(position("44", "25 56", pile: "00", chain: "36 61", turn: .phone).phoneAction(), .draw)
        XCTAssertEqual(position("14", "25 56", chain: "36 61", turn: .phone).phoneAction(), .pass)
        XCTAssertNil(position("14", "25 56", chain: "36 61").phoneAction())
    }

    // The table

    func testTheChainOfTheApprovedPageLiesAsOnThePage() {
        let layout = DominoTable.layout(links("53 30 05 55 56 66 63 34 42 20 04 44"), start: 5)
        XCTAssertEqual(layout.half, 36)
        XCTAssertEqual(layout.pieces[5], DominoPiece(box: DominoBox(x: 188, y: 221, width: 36, height: 72), first: 6, second: 6))
        XCTAssertEqual(layout.pieces[8], DominoPiece(box: DominoBox(x: 332, y: 167, width: 36, height: 72), first: 2, second: 4))
        XCTAssertEqual(layout.places, [
            .left: DominoBox(x: 192, y: 305, width: 64, height: 48), .right: DominoBox(x: 120, y: 125, width: 64, height: 48),
        ])
    }

    func testChainsAndTouchesOfPlayedMatches() throws {
        for seed in UInt32(1)...10 {
            var random = GameRandom(seed: seed)
            var last = DominoTable.layout([], start: 0)
            try match(seed, &random) { game in
                let layout = DominoTable.layout(game.chain, start: game.start)
                let boxes = layout.pieces.map(\.box)
                for box in boxes + Array(layout.places.values) {
                    XCTAssertTrue(box.x >= 8 && box.right <= 404 && box.y >= DominoTable.top && box.bottom <= DominoTable.bottom)
                }
                for (i, box) in boxes.enumerated() {
                    for (j, other) in boxes.enumerated().dropFirst(i + 1) {
                        if j == i + 1 { XCTAssertEqual(air(box, other), 0) } else { XCTAssertGreaterThanOrEqual(air(box, other), layout.half / 2) }
                    }
                    for place in layout.places.values { XCTAssertGreaterThanOrEqual(air(box, place), 0) }
                }
                for (end, box) in layout.places {
                    XCTAssertGreaterThanOrEqual(max(box.width, box.height), 48)
                    XCTAssertEqual(DominoTable.placeAt(layout, x: box.centerX, y: box.centerY), end)
                }
                XCTAssertTrue(game.chain.isEmpty || layout.half <= last.half)
                last = layout
            }
        }
        XCTAssertNil(DominoTable.placeAt(DominoTable.layout([], start: 0), x: 206, y: 500))
    }

    func testEveryTileOfTheHandHasItsTouchPlace() {
        for count in 1...21 {
            let boxes = DominoTable.hand(count)
            XCTAssertEqual(boxes.count, count)
            for (i, box) in boxes.enumerated() {
                XCTAssertTrue(box.x >= 10 && box.right <= 402 && box.y - DominoTable.handRise(count) >= DominoTable.bed.y)
                XCTAssertGreaterThanOrEqual((0...412).filter { DominoTable.handAt(count, x: Float($0), y: box.centerY) == i }.count, 36)
            }
            XCTAssertEqual(DominoTable.phoneHand(count).count, count)
        }
        XCTAssertNil(DominoTable.handAt(0, x: 206, y: 520))
        XCTAssertNil(DominoTable.handAt(6, x: 206, y: 420))
        XCTAssertEqual(DominoTable.phoneHand(0), [])
    }

    func testTheSharedCases() throws {
        for (rule, input, expected) in try gameCases("domino-v1") { XCTAssertEqual(try dominoCase(rule, input), expected, "\(rule) | \(input)") }
    }

    // Helpers

    private let everyMove: [DominoMove] = DominoTile.all.flatMap { [.play($0, .left), .play($0, .right)] } + [.draw, .pass]

    private func options(_ game: DominoGame) -> [DominoMove] {
        let plays = game.seat(game.turn).hand.flatMap { tile in game.playableEnds(tile).map { DominoMove.play(tile, $0) } }
        return plays + (game.canDraw ? [.draw] : []) + (game.canPass ? [.pass] : [])
    }

    /// A whole match: the player plays random tiles or takes every hint, the phone plays its own. `look` sees every position of a running round.
    @discardableResult
    private func match(
        _ seed: UInt32, _ random: inout GameRandom, isRandom: Bool = true, look: (DominoGame) throws -> Void = { _ in }
    ) throws -> DominoGame {
        var game = DominoGame.start(seed: seed)
        while !game.isOver {
            if game.roundResult != nil {
                game = try XCTUnwrap(game.nextRound())
                continue
            }
            try look(game)
            let moves = options(game)
            let hint = isRandom ? nil : game.hint()
            game = try XCTUnwrap(game.act(game.phoneAction() ?? hint ?? moves[random.next(moves.count)]))
        }
        return game
    }

    private func air(_ a: DominoBox, _ b: DominoBox) -> Float { max(a.x - b.right, b.x - a.right, a.y - b.bottom, b.y - a.bottom) }
    private func tile(_ name: String) -> DominoTile { tiles(name)[0] }
    private func tiles(_ names: String) -> [DominoTile] { links(names).map { DominoTile($0.left, $0.right) } }

    private func links(_ names: String) -> [DominoLink] {
        names.split(separator: " ").map { name in
            let digits = name.compactMap(\.wholeNumberValue)
            return DominoLink(digits[0], digits[1])
        }
    }

    private func names(_ tiles: [DominoTile]) -> String { tiles.map { "\($0.a)\($0.b)" }.joined(separator: " ") }
    private func text(_ chain: [DominoLink]) -> String { chain.map { "\($0.left)\($0.right)" }.joined(separator: " ") }
    private func allTiles(_ game: DominoGame) -> [DominoTile] { game.player.hand + game.phone.hand + game.pile + game.chain.map(\.tile) }

    private func position(
        _ player: String, _ phone: String, pile: String = "", chain: String = "", turn: DominoSide = .player, opener: DominoSide? = nil,
        points: (Int, Int) = (0, 0)
    ) -> DominoGame {
        func seat(_ hand: String, _ points: Int) -> DominoSeat {
            let hand = tiles(hand)
            return DominoSeat(hand: hand, points: points, could: [Int](repeating: hand.count, count: 7))
        }
        return DominoGame(
            seed: 1, player: seat(player, points.0), phone: seat(phone, points.1), pile: tiles(pile), turn: turn, opener: opener ?? turn,
            openingTile: nil, roundsPlayed: 0, random: 1, chain: links(chain)
        )
    }

    /// The answers of the shared cases, written as text. `DominoGameTest.kt` has the same function.
    private func dominoCase(_ rule: String, _ input: String) throws -> String {
        switch rule {
        case "start": return state(DominoGame.start(seed: try XCTUnwrap(UInt32(input))))
        case "game": return DominoGame.decode(input).map(state) ?? "null"
        case "match", "random": return try trace(try XCTUnwrap(UInt32(input)), isRandom: rule == "random")
        case "layout":
            let parts = input.components(separatedBy: ";")
            return text(DominoTable.layout(links(parts[0]), start: try XCTUnwrap(Int(parts[1]))))
        case "hand": return text(DominoTable.hand(try XCTUnwrap(Int(input))))
        case "phone": return text(DominoTable.phoneHand(try XCTUnwrap(Int(input))))
        default: throw UnknownGameCase(rule: rule)
        }
    }

    private func name(_ move: DominoMove?) -> String {
        switch move {
        case nil: return "-"
        case let .play(tile, end): return names([tile]) + (end == .left ? "L" : "R")
        case .draw: return "D"
        case .pass: return "P"
        }
    }

    private func state(_ game: DominoGame) -> String {
        let table = [names(game.player.hand), names(game.phone.hand), names(game.pile), text(game.chain)]
        let numbers = "\(game.start) \(game.player.points) \(game.phone.points) \(game.roundsPlayed)"
        let sides = "\(game.turn.rawValue) \(game.opener.rawValue)"
        let could = [game.player.could, game.phone.could].map { $0.map(String.init).joined() }
        let action = game.lastAction.map { "\($0.side.rawValue) \(name($0.move)) \(names($0.drawn.map { [$0] } ?? []))" } ?? "-"
        let result = game.roundResult.map { "\($0.winner?.rawValue ?? "TIE") \($0.points) \($0.isBlocked) \($0.playerPips) \($0.phonePips)" } ?? "-"
        let next = name(game.phoneAction() ?? game.hint())
        return (table + [numbers, sides] + could + [action, result, next, "\(game.canDraw) \(game.canPass) \(game.isOver)"]).joined(separator: ";")
    }

    /// The phone against the hint or against random moves: the actions of the match and, at its end, the points.
    private func trace(_ seed: UInt32, isRandom: Bool) throws -> String {
        var random = GameRandom(seed: seed)
        let end = try match(seed, &random, isRandom: isRandom)
        return "\(end.encode().components(separatedBy: ";")[2]);\(end.player.points) \(end.phone.points) \(end.roundsPlayed)"
    }

    private func tenth(_ value: Float) -> String { String(Int(value * 10)) }
    private func text(_ box: DominoBox) -> String { [box.x, box.y, box.width, box.height].map(tenth).joined(separator: " ") }
    private func text(_ boxes: [DominoBox]) -> String { boxes.map(text).joined(separator: ",") }

    private func text(_ layout: DominoLayout) -> String {
        let pieces = layout.pieces.map { "\(text($0.box)) \($0.first)\($0.second)" }.joined(separator: ",")
        return "\(tenth(layout.half));\(pieces);\(text(DominoEnd.allCases.compactMap { layout.places[$0] }))"
    }
}
