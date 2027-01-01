import Foundation

/// What the player chose for all the games.
public struct GameOptions: Equatable, Sendable {
    public var vibration = true
    public var lessMotion = false
    public var level = CheckersLevel.medium
    public var pace = CargoPace.calm

    public init() {}
}

/// B-BR-GAME-03 and 05: the unfinished games, the records and the options, only on this device. The twin of Android's `GamesStore`.
public final class GameStore {
    private let defaults: UserDefaults

    public init(defaults: UserDefaults = .standard) { self.defaults = defaults }

    public var options: GameOptions {
        get {
            var options = GameOptions()
            options.vibration = defaults.object(forKey: Key.vibration) as? Bool ?? true
            options.lessMotion = defaults.object(forKey: Key.lessMotion) as? Bool ?? false
            options.level = text(Key.level).flatMap(CheckersLevel.init) ?? .medium
            options.pace = text(Key.pace).flatMap(CargoPace.init) ?? .calm
            return options
        }
        set {
            defaults.set(newValue.vibration, forKey: Key.vibration)
            defaults.set(newValue.lessMotion, forKey: Key.lessMotion)
            defaults.set(newValue.level.rawValue, forKey: Key.level)
            defaults.set(newValue.pace.rawValue, forKey: Key.pace)
        }
    }

    /// The text of the unfinished game. Each game reads its own; one that it cannot read is as good as none.
    public func saved(_ game: GameId) -> String? { text(Key.saved(game)) }

    /// Only a started, unfinished game can wait for the player. A later save must survive a rejected read.
    public func restore<G: SavedGame>(_ game: GameId, decode: (String) -> G?) -> G? {
        guard let text = saved(game) else { return nil }
        if let state = decode(text), state.isStarted, !state.isOver { return state }
        if let current = saved(game), current.utf8.elementsEqual(text.utf8) {
            defaults.removeObject(forKey: Key.saved(game))
        }
        return nil
    }

    /// Keeps a game that has something to lose, forgets a finished one.
    public func save(_ game: GameId, _ state: SavedGame) {
        if state.isStarted, !state.isOver {
            defaults.set(state.encode(), forKey: Key.saved(game))
            defaults.set(game.rawValue, forKey: Key.last)
        } else {
            defaults.removeObject(forKey: Key.saved(game))
        }
    }

    /// The unfinished game that the page of the games offers. One that no longer opens is dropped here and not offered.
    public func resumable() -> GameId? {
        _ = restore(.tiles, decode: TilesGame.decode)
        _ = restore(.cargo, decode: CargoGame.decode)
        _ = restore(.solitaire, decode: SolitaireGame.decode)
        _ = restore(.checkers, decode: CheckersGame.decode)
        _ = restore(.dominoes, decode: DominoGame.decode)
        return last()
    }

    /// The unfinished game played last.
    public func last() -> GameId? {
        let waiting = GameId.allCases.filter { saved($0) != nil }
        return waiting.first { $0.rawValue == text(Key.last) } ?? waiting.first
    }

    public func record(_ game: GameId) -> Int { GameRecordRule.sanitize(defaults.object(forKey: Key.best(game)) as? Int ?? 0) }

    /// Returns true when `result` is a new record.
    @discardableResult
    public func finish(_ game: GameId, _ result: Int) -> Bool {
        let old = record(game)
        let next = GameRecordRule.next(game, previous: old, result: result)
        if next != old { defaults.set(next, forKey: Key.best(game)) }
        return next != old
    }

    /// Who opened the last game of Damas, so that the next one starts with the other side.
    public var lastOpener: String? {
        get { text(Key.opener) }
        set { defaults.set(newValue, forKey: Key.opener) }
    }

    private func text(_ key: String) -> String? { defaults.object(forKey: key) as? String }

    private enum Key {
        static let vibration = "offline_games.vibration"
        static let lessMotion = "offline_games.reduced_motion"
        static let level = "offline_games.checkers_level"
        static let pace = "offline_games.cargo_pace"
        static let last = "offline_games.last_game"
        static let opener = "offline_games.checkers_opener"
        static func saved(_ game: GameId) -> String { "offline_games.\(game.rawValue)_saved" }
        static func best(_ game: GameId) -> String { "offline_games.\(game.rawValue)_best" }
    }
}
