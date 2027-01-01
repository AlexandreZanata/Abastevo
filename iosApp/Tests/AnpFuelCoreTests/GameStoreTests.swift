import XCTest
@testable import AnpFuelCore

/// The twin of Android's `GamesStoreTest`.
final class GameStoreTests: XCTestCase {
    private struct Game: SavedGame {
        let text: String
        var isStarted = true
        var isOver = false
        func encode() -> String { text }
    }

    private let suite = "games-" + UUID().uuidString
    private lazy var disk = UserDefaults(suiteName: suite) ?? .standard
    private lazy var store = GameStore(defaults: disk)

    override func tearDown() { disk.removePersistentDomain(forName: suite) }

    func testAStartedGameWaitsInItsOwnPlace() {
        store.save(.tiles, Game(text: "1;tiles"))
        store.save(.dominoes, Game(text: "1;dominoes"))
        let later = GameStore(defaults: disk)
        XCTAssertEqual(later.saved(.tiles), "1;tiles")
        XCTAssertEqual(later.saved(.dominoes), "1;dominoes")
        XCTAssertNil(later.saved(.cargo))
        XCTAssertEqual(later.last(), .dominoes)
    }

    func testAGameWithoutAMoveAndAFinishedOneAreNotKept() {
        store.save(.cargo, Game(text: "1;new", isStarted: false))
        XCTAssertNil(store.saved(.cargo))
        store.save(.cargo, Game(text: "1;on"))
        store.save(.cargo, Game(text: "1;end", isOver: true))
        XCTAssertNil(store.saved(.cargo))
        XCTAssertNil(store.last())
    }

    func testWhenTheLastGameEndsAnotherUnfinishedOneIsOffered() {
        store.save(.checkers, Game(text: "1;a"))
        store.save(.tiles, Game(text: "1;b"))
        store.save(.tiles, Game(text: "1;b", isOver: true))
        XCTAssertEqual(store.last(), .checkers)
    }

    func testRejectedTextStopsBeingOfferedEvenWhenThePlayerLeavesWithoutMoving() throws {
        let previous = try XCTUnwrap(CargoGame.start(seed: 3, pace: .calm).act(.drop))
        store.save(.cargo, previous)
        for text in ["1;3;2;LL", "2;3;2;LU", "1;3;0;"] {
            store.save(.tiles, Game(text: text))
            XCTAssertNil(store.restore(.tiles, decode: TilesGame.decode))
            let later = GameStore(defaults: disk)
            XCTAssertNil(later.saved(.tiles))
            XCTAssertEqual(later.last(), .cargo)
            XCTAssertEqual(later.restore(.cargo, decode: CargoGame.decode), previous)
        }
    }

    func testAnOldFinishedGameIsNotResumed() throws {
        var game = CargoGame.start(seed: 3, pace: .calm)
        while !game.isOver { game = try XCTUnwrap(game.act(.drop)) }
        store.save(.cargo, Game(text: game.encode()))
        XCTAssertNotNil(CargoGame.decode(game.encode()))
        XCTAssertNil(store.restore(.cargo, decode: CargoGame.decode))
        XCTAssertNil(store.last())
    }

    func testRejectingAnOldTextNeverErasesANewerSave() throws {
        let next = try XCTUnwrap(TilesGame.decode("1;3;2;LU"))
        store.save(.tiles, Game(text: "1;3;2;LL"))
        let rejected = store.restore(.tiles) { text in
            self.store.save(.tiles, next)
            return TilesGame.decode(text)
        }
        XCTAssertNil(rejected)
        XCTAssertEqual(store.restore(.tiles, decode: TilesGame.decode), next)
        XCTAssertEqual(store.last(), .tiles)
    }

    func testThePageOfTheGamesOffersOnlyAGameThatStillOpens() throws {
        let first = TilesGame.start(seed: 3)
        let waits = try XCTUnwrap(first.play(XCTUnwrap(first.hint())))
        store.save(.tiles, waits)
        let damaged: KeyValuePairs<GameId, String> = [
            .cargo: "1;3;2", .solitaire: "1;3;0;zz", .checkers: "1;0;3;a1b2", .dominoes: "2;3;66R",
        ]
        for (game, text) in damaged { store.save(game, Game(text: text)) }
        XCTAssertEqual(store.last(), .dominoes)
        XCTAssertEqual(store.resumable(), .tiles)
        for (game, _) in damaged { XCTAssertNil(store.saved(game)) }
        XCTAssertEqual(store.saved(.tiles), waits.encode())
    }

    func testTheBestScoreStaysTheShortestTimeStaysWinsAreCounted() {
        XCTAssertTrue(store.finish(.tiles, 900))
        XCTAssertFalse(store.finish(.tiles, 400))
        XCTAssertEqual(store.record(.tiles), 900)
        XCTAssertTrue(store.finish(.solitaire, 300))
        XCTAssertFalse(store.finish(.solitaire, 301))
        XCTAssertTrue(store.finish(.solitaire, 252))
        XCTAssertEqual(store.record(.solitaire), 252)
        for _ in 0..<3 { store.finish(.dominoes, 1) }
        XCTAssertEqual(store.record(.dominoes), 3)
        XCTAssertEqual(store.record(.checkers), 0)
    }

    func testOptionsComeBackAndAValueOfAnotherVersionIsTheUsualOne() {
        var chosen = GameOptions()
        XCTAssertEqual(store.options, chosen)
        chosen.vibration = false
        chosen.lessMotion = true
        chosen.level = .hard
        chosen.pace = .fast
        store.options = chosen
        store.lastOpener = "PHONE"
        XCTAssertEqual(GameStore(defaults: disk).options, chosen)
        XCTAssertEqual(GameStore(defaults: disk).lastOpener, "PHONE")
        disk.set("UNKNOWN", forKey: "offline_games.checkers_level")
        disk.set(7, forKey: "offline_games.cargo_pace")
        disk.set("later", forKey: "offline_games.vibration")
        disk.set(-5, forKey: "offline_games.\(GameId.tiles.rawValue)_best")
        disk.set("many", forKey: "offline_games.\(GameId.cargo.rawValue)_best")
        disk.set(12, forKey: "offline_games.\(GameId.cargo.rawValue)_saved")
        var usual = GameOptions()
        usual.lessMotion = true
        XCTAssertEqual(store.options, usual)
        XCTAssertEqual(store.record(.tiles), 0)
        XCTAssertEqual(store.record(.cargo), 0)
        XCTAssertNil(store.saved(.cargo))
    }
}
