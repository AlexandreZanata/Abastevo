import AnpFuelCore
import SwiftUI

/// The board in words, for VoiceOver.
enum CheckersWords {
    private static let columns = Array("abcdefgh")

    /// The usual name of a square, "c3", from the near left corner.
    private static func name(_ square: Int) -> String { "\(columns[square % 8])\(8 - square / 8)" }

    static func square(_ square: Int, _ board: [CheckersPiece?], _ choice: CheckersChoice?) -> String {
        GameText.format("android.game_checkers_square", name(square), content(square, board, choice))
    }

    private static func content(_ square: Int, _ board: [CheckersPiece?], _ choice: CheckersChoice?) -> String {
        switch board[square] {
        case .playerMan: return GameText.plain("android.game_checkers_your_man")
        case .playerKing: return GameText.plain("android.game_checkers_your_king")
        case .phoneMan: return GameText.plain("android.game_checkers_phone_man")
        case .phoneKing: return GameText.plain("android.game_checkers_phone_king")
        case nil:
            let isTarget = choice?.goes(to: square) == true
            return isTarget ? GameText.plain("android.game_checkers_square_go") : GameText.plain("android.game_checkers_square_empty")
        }
    }

    /// Who does not see the board also hears which squares matter now.
    static func spoken(_ game: CheckersGame, _ board: [CheckersPiece?], _ choice: CheckersChoice?, line: String, news: String?) -> String {
        var squares: [Int] = []
        if let choice {
            squares = [choice.at] + choice.ways.map(\.target)
        } else if game.isPlayerTurn, game.mustTake {
            squares = game.movable
        }
        // The line may bring its own full stop.
        let words = [news, line.hasSuffix(".") ? String(line.dropLast()) : line].compactMap { $0 }
        return (words + squares.map { square($0, board, choice) }).joined(separator: ". ")
    }

    /// Which piece is `refused`, or the answer of the phone with the squares that it emptied, "Celular c5 e3. d4, vazia".
    static func news(_ game: CheckersGame, refused: Int?) -> String? {
        if let refused { return square(refused, game.board, nil) }
        guard game.isPlayerTurn, let move = game.lastMove else { return nil }
        let way = ([GameText.plain("android.games_phone")] + ([move.from] + move.path).map(name)).joined(separator: " ")
        return ([way] + move.taken.map { square($0, game.board, nil) }).joined(separator: ". ")
    }
}

/// The dark squares for VoiceOver, over the drawing that has none. The fingers go to the table itself.
struct CheckersSquares: View {
    private static let dark = (0..<64).filter { ($0 / 8 + $0 % 8) % 2 == 1 }

    let space: GameSpace
    let game: CheckersGame
    let board: [CheckersPiece?]
    let choice: CheckersChoice?
    let onTouch: (Int) -> Void

    var body: some View {
        ZStack(alignment: .topLeading) {
            ForEach(Self.dark, id: \.self) { node($0) }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .allowsHitTesting(false)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("game_table")
    }

    private func node(_ square: Int) -> some View {
        let middle = CheckersTable.center(square)
        let side = CGFloat(CheckersTable.cell)
        return Color.clear
            .accessibilityElement()
            .accessibilityLabel(CheckersWords.square(square, board, choice))
            .accessibilityAddTraits(traits(square))
            .accessibilityAction { onTouch(square) }
            .at(space, middle.x - side / 2, middle.y - side / 2, side, side)
    }

    private func traits(_ square: Int) -> AccessibilityTraits {
        let canTouch = game.isPlayerTurn && (board[square]?.side == .player || choice?.goes(to: square) == true)
        var traits: AccessibilityTraits = canTouch ? .isButton : []
        if square == choice?.at { traits.insert(.isSelected) }
        return traits
    }
}
