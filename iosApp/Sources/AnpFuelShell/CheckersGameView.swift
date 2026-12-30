import AnpFuelCore
import SwiftUI

/// Damas, B-BR-GAME-40 to 42. The twin of Android's `CheckersScreen`.
struct CheckersGameView: View {
    /// So that the player can follow the answer of the phone.
    private static let answerTime = 0.6

    @Environment(\.accessibilityReduceMotion) private var reducesMotion
    let store: GameStore
    @Binding var options: GameOptions
    let onBack: () -> Void
    @State private var game: CheckersGame
    @State private var choice: CheckersChoice?
    /// The piece that the player touched and that cannot move.
    @State private var refused: Int?
    @State private var slide: CheckersSlide?
    /// The game that waits for a hint.
    @State private var asked: CheckersGame?
    @State private var asksNew = false

    init(store: GameStore, options: Binding<GameOptions>, onBack: @escaping () -> Void) {
        self.store = store
        _options = options
        self.onBack = onBack
        _game = State(initialValue: store.restore(.checkers, decode: CheckersGame.decode) ?? Self.newGame(store))
    }

    private static func newGame(_ store: GameStore) -> CheckersGame {
        let last = CheckersSide.allCases.first { $0.name == store.lastOpener }
        return .start(opener: CheckersGame.nextOpener(last), seed: .random(in: .min ... .max))
    }

    private var still: Bool { options.lessMotion || reducesMotion }

    var body: some View {
        GamePage(
            title: GameText.plain("android.game_checkers_title"), help: help, options: $options, score: score, actions: actions,
            onBack: onBack
        ) {
            EmptyView()
        } choices: {
            GameOptionChoice(
                title: GameText.plain("android.games_level"), values: CheckersLevel.allCases, selected: $options.level, label: \.label
            )
        } table: {
            let news = choice == nil ? CheckersWords.news(game, refused: refused) : nil
            CheckersBoard(game: game, choice: shown, line: line, news: news, slide: slide, onTouch: touch)
        } panel: {
            // The last piece arrives first.
            if slide == nil, let result = game.result {
                GameResult(title: result.title, text: result.reason, onAgain: startNew, onBack: onBack)
            }
        }
        .sheet(isPresented: $asksNew) { NewGameSheet(onConfirm: startNew) }
        .task(id: game) { await answer() }
        .task(id: asked) { await giveHint() }
        .task(id: slide) { await endSlide() }
    }

    // MARK: - What happens

    private func show(_ next: CheckersGame, _ motion: CheckersSlide? = nil) {
        GameBuzz.play(options, strong: next.isOver || motion?.became != nil)
        slide = still ? nil : motion
        game = next
        choice = nil
        refused = nil
        store.save(.checkers, next)
        // A game that the player left untouched does not use up the turn to open.
        if next.isStarted { store.lastOpener = next.opener.name }
    }

    /// `done` squares of the way are behind the piece already.
    private func play(_ move: CheckersMove, done: Int = 0) {
        let old = game.board
        guard let next = game.play(move), let piece = old[move.from] else { return }
        let face = next.board[move.to]
        show(next, CheckersSlide(
            squares: Array(([move.from] + move.path).dropFirst(done)), piece: piece, became: face == piece ? nil : face,
            taken: move.taken.reduce(into: [:]) { $0[$1] = old[$1] }
        ))
        if next.result == .playerWins { store.finish(.checkers, 1) }
    }

    /// The piece goes as far as the player decided; the rest of the capture needs another touch.
    private func go(_ from: CheckersChoice, _ entry: CheckersEntry) {
        let done = from.entry.path.count
        if let move = entry.move { return play(move, done: done) }
        guard let piece = game.board[entry.from] else { return }
        slide = still ? nil : CheckersSlide(squares: [from.at] + entry.path.dropFirst(done), piece: piece)
        choice = CheckersChoice(game, entry)
    }

    private func touch(_ square: Int) {
        guard game.isPlayerTurn else { return }
        // A piece that waits in the middle of a capture still belongs to the square where it started.
        let start = choice.flatMap { $0.at == square ? $0.entry.from : nil } ?? square
        if let shown, let entry = shown.touch(square) {
            go(shown, entry)
        } else if let own = game.choose(start) {
            stepBack()
            choice = CheckersChoice(game, own)
        } else if game.board[square]?.side == .player {
            stepBack()
            refused = square
            return
        } else {
            return
        }
        refused = nil
    }

    /// Forgets the chosen piece. One that waits in the middle of a capture is back at once.
    private func stepBack() {
        if isHalfway { slide = nil }
        choice = nil
    }

    private func undo() {
        if isHalfway { stepBack() } else if let before = game.undo() { show(before) }
    }

    private func askNew() {
        if game.isStarted, !game.isOver { asksNew = true } else { startNew() }
    }

    private func startNew() { show(Self.newGame(store)) }

    /// The phone thinks off the main thread. An undo, a new game or a page that closes drops its answer.
    private func answer() async {
        let asked = game
        guard asked.turn == .phone, !asked.isOver else { return }
        let level = options.level
        let search = Task.detached(priority: .userInitiated) { asked.best(level) }
        guard (try? await Task.sleep(for: .seconds(Self.answerTime))) != nil, let move = await search.value,
              !Task.isCancelled, game == asked else { return }
        play(move)
    }

    private func giveHint() async {
        guard let asked else { return }
        let move = await Task.detached(priority: .userInitiated) { asked.hint() }.value
        // Another game waits for its own hint then.
        guard !Task.isCancelled else { return }
        self.asked = nil
        guard let move, game == asked else { return }
        stepBack()
        refused = nil
        choice = CheckersChoice(hint: move, in: asked)
    }

    private func endSlide() async {
        guard let shown = slide, (try? await Task.sleep(for: .seconds(max(shown.end.timeIntervalSinceNow, 0)))) != nil,
              slide == shown else { return }
        slide = nil
    }

    // MARK: - The page

    private var isHalfway: Bool { choice?.isHalfway == true }

    /// The only piece that can move shows by itself where it goes.
    private var shown: CheckersChoice? {
        if let choice { return choice }
        guard game.isPlayerTurn, game.movable.count == 1, let only = game.movable.first.flatMap(game.choose) else { return nil }
        return CheckersChoice(game, only)
    }

    /// What to do now, after the player touched a piece or asked for a hint, or before it.
    private var line: String {
        if game.isOver { return GameText.plain("android.games_over") }
        if game.turn == .phone { return GameText.plain("android.game_checkers_thinking") }
        if refused != nil {
            return game.mustTake ? GameText.plain("android.game_checkers_most") : GameText.plain("android.game_checkers_blocked")
        }
        guard let choice else {
            return game.mustTake ? GameText.plain("android.game_checkers_must_take") : GameText.plain("android.game_checkers_turn")
        }
        if choice.isHint { return GameText.plain("android.game_checkers_hint") }
        return choice.isHalfway ? GameText.plain("android.game_checkers_go_on") : GameText.plain("android.game_checkers_choose")
    }

    private var help: [String] {
        [
            GameText.plain("android.game_checkers_help_1"), GameText.plain("android.game_checkers_help_2"),
            GameText.plain("android.game_checkers_help_3"), GameText.plain("android.game_checkers_help_4"),
        ]
    }

    private var score: [ScoreCell] {
        let level = options.level.label
        return [
            pieces(.player, GameText.plain("android.games_you"), "checkers_red"),
            pieces(.phone, GameText.plain("android.games_phone"), "checkers_cream"),
            ScoreCell(label: GameText.plain("android.games_level"), value: { level }, weight: 0.7),
        ]
    }

    private func pieces(_ side: CheckersSide, _ name: String, _ picture: String) -> ScoreCell {
        let count = game.count(side)
        return ScoreCell(
            label: name, value: { GameText.number(count) },
            unit: GameText.counted(count) { String(localized: "android.game_checkers_pieces", defaultValue: "\($0) pieces") }, picture: picture,
            active: game.turn == side && !game.isOver
        )
    }

    private var actions: [GameActionItem] {
        [
            GameActionItem(
                label: GameText.plain("android.games_undo"), icon: "undo", enabled: isHalfway || game.canUndo && !game.isOver,
                tag: "game_undo", action: undo
            ),
            GameActionItem(label: GameText.plain("android.games_hint"), icon: "lightbulb", enabled: game.isPlayerTurn, tag: "game_hint") {
                asked = game
            },
            GameActionItem(label: GameText.plain("android.games_new"), icon: "refresh", tag: "game_new", action: askNew),
        ]
    }
}

extension CheckersSide {
    /// As Android writes it.
    fileprivate var name: String { self == .player ? "PLAYER" : "PHONE" }
}

extension CheckersLevel {
    fileprivate var label: String {
        switch self {
        case .easy: return GameText.plain("android.games_level_easy")
        case .medium: return GameText.plain("android.games_level_medium")
        case .hard: return GameText.plain("android.games_level_hard")
        }
    }
}

extension CheckersResult {
    fileprivate var title: String {
        switch self {
        case .playerWins: return GameText.plain("android.games_you_won")
        case .phoneWins: return GameText.plain("android.games_phone_won")
        case .drawKings, .drawRepetition: return GameText.plain("android.games_draw")
        }
    }

    fileprivate var reason: String {
        switch self {
        case .playerWins: return GameText.plain("android.game_checkers_won_text")
        case .phoneWins: return GameText.plain("android.game_checkers_lost_text")
        case .drawKings: return GameText.plain("android.game_checkers_draw_kings")
        case .drawRepetition: return GameText.plain("android.game_checkers_draw_repeat")
        }
    }
}
