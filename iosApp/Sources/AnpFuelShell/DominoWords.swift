import AnpFuelCore
import Foundation

/// The words on the table: about the phone, whose turn it is and what to do now.
struct DominoWords {
    let phone: String
    let heading: String
    let line: String
    /// What the line says when the lettering has no room.
    let now: String
    /// Only for VoiceOver: what happened last and what to do now.
    let spoken: String

    init(game: DominoGame, pick: DominoPick?, phoneDrew: Int) {
        phone = Self.phone(game, phoneDrew)
        heading = Self.heading(game)
        line = Self.line(game, pick)
        now = line.isEmpty ? heading : line
        // Who has touched a tile since then has heard the news. The panel speaks the end of a round.
        let news = pick == nil ? Self.news(game, phoneDrew) : ""
        spoken = [news, game.roundResult == nil ? now : ""].filter { !$0.isEmpty }.joined(separator: ". ")
    }

    private static func phone(_ game: DominoGame, _ drew: Int) -> String {
        if game.lastAction?.side == .phone, game.lastAction?.move == .pass { return GameText.plain("android.game_dominoes_phone_passed") }
        if drew > 0 { return phoneDrew(drew) }
        return GameText.counted(game.phone.hand.count) { String(localized: "android.game_dominoes_phone_tiles", defaultValue: "Phone with \($0) tiles") }
    }

    private static func phoneDrew(_ count: Int) -> String {
        String(localized: "android.game_dominoes_phone_drew", defaultValue: "The phone drew \(count) tiles")
    }

    /// The tile that the player drew, or all that the phone did in its turn.
    private static func news(_ game: DominoGame, _ drew: Int) -> String {
        guard let action = game.lastAction else { return "" }
        if action.side == .player { return action.drawn.map(name) ?? "" }
        let end: String
        switch action.move {
        case .draw: return "" // It goes on, and tells it at the end.
        case .pass: end = GameText.plain("android.game_dominoes_phone_passed")
        case let .play(tile, _): end = GameText.format("android.game_dominoes_phone_played", name(tile))
        }
        return drew > 0 ? phoneDrew(drew) + ". " + end : end
    }

    private static func heading(_ game: DominoGame) -> String {
        if let round = game.roundResult { return title(round.winner) }
        return game.turn == .phone ? GameText.plain("android.game_dominoes_phone_turn") : GameText.plain("android.game_dominoes_turn")
    }

    private static func line(_ game: DominoGame, _ pick: DominoPick?) -> String {
        if let round = game.roundResult { return round.isBlocked ? GameText.plain("android.game_dominoes_blocked") : "" }
        if game.turn == .phone { return "" }
        if let pick {
            if pick.ends.isEmpty { return GameText.plain("android.game_dominoes_no_fit") }
            return pick.isHint ? GameText.format("android.game_dominoes_hint", name(pick.tile)) : GameText.plain("android.game_dominoes_choose")
        }
        if game.canDraw { return GameText.plain("android.game_dominoes_must_draw") }
        if game.canPass { return GameText.plain("android.game_dominoes_must_pass") }
        if let tile = game.openingTile { return GameText.format("android.game_dominoes_open_with", name(tile)) }
        if game.chain.isEmpty { return GameText.plain("android.game_dominoes_open_any") }
        let count = game.player.hand.filter { game.fits($0) }.count
        return String(localized: "android.game_dominoes_fits", defaultValue: "\(count) tiles fit")
    }

    static func name(_ tile: DominoTile) -> String { GameText.format("android.game_dominoes_tile", tile.a, tile.b) }

    /// The whole line of play in words: what counts are its two ends.
    static func chain(_ game: DominoGame) -> String {
        guard game.ends.count == 2 else { return GameText.plain("android.game_dominoes_line_empty") }
        return GameText.format("android.game_dominoes_line", game.ends[0], game.ends[1])
    }

    static func title(_ winner: DominoSide?) -> String {
        switch winner {
        case .player: return GameText.plain("android.game_dominoes_round_won")
        case .phone: return GameText.plain("android.game_dominoes_round_lost")
        case nil: return GameText.plain("android.game_dominoes_round_tie")
        }
    }

    static func result(_ game: DominoGame, _ round: DominoRound) -> String {
        var lines: [String] = []
        if round.isBlocked { lines.append(GameText.plain("android.game_dominoes_blocked")) }
        if round.winner != nil {
            lines.append(GameText.counted(round.points) {
                String(localized: "android.game_dominoes_round_points", defaultValue: "\($0) points for the winner")
            })
        }
        lines.append(GameText.format("android.game_dominoes_score", game.player.points, game.phone.points))
        return lines.joined(separator: "\n")
    }

    /// The word after a number of points.
    static func points(_ count: Int) -> String {
        GameText.counted(count) { String(localized: "android.game_dominoes_points", defaultValue: "\($0) points") }
    }

    /// The word after a number of tiles.
    static func tiles(_ count: Int) -> String {
        GameText.counted(count) { String(localized: "android.game_dominoes_tiles", defaultValue: "\($0) tiles") }
    }
}
