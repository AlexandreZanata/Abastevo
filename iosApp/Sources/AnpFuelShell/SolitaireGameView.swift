import AnpFuelCore
import Observation
import SwiftUI

/// Seconds that the game does not know yet. Only the cell of the time reads them, so the page is not made again every second.
@Observable
private final class SolitaireClock {
    var waited = 0
}

/// Paciência, B-BR-GAME-30 to 32. The twin of Android's `SolitaireScreen`.
struct SolitaireGameView: View {
    @Environment(\.scenePhase) private var scene
    @Environment(\.accessibilityReduceMotion) private var reducesMotion
    let store: GameStore
    @Binding var options: GameOptions
    let onBack: () -> Void
    @State private var game: SolitaireGame
    @State private var hint: SolitaireAction?
    @State private var message: String?
    /// Only VoiceOver says it: the card that shows after an action, or the one that has no place.
    @State private var news: SolitaireSpot?
    @State private var finishing = false
    @State private var record = false
    @State private var asksNew = false
    @State private var showsSheet = false
    @State private var clock = SolitaireClock()
    @State private var motion = SolitaireMotion()
    @StateObject private var pictures = SolitairePictures()

    init(store: GameStore, options: Binding<GameOptions>, onBack: @escaping () -> Void) {
        self.store = store
        _options = options
        self.onBack = onBack
        _game = State(initialValue: store.restore(.solitaire, decode: SolitaireGame.decode) ?? Self.newGame())
    }

    private static func newGame() -> SolitaireGame { .start(seed: .random(in: .min ... .max)) }

    private var still: Bool { options.lessMotion || reducesMotion }
    private var timed: SolitaireGame { game.plus(seconds: clock.waited) }

    var body: some View {
        GamePage(
            title: GameText.plain("android.game_solitaire_title"), help: help, options: $options, score: score, actions: actions,
            onSheet: { showsSheet = $0 }, onBack: leave
        ) {
            EmptyView()
        } choices: {
            EmptyView()
        } table: {
            SolitaireTray(
                game: game, motion: motion, pictures: pictures, hint: hint, status: status, spoken: spoken, still: still,
                onTouch: touch, onMove: play
            )
            .allowsHitTesting(!finishing)
        } panel: {
            // The last card arrives first.
            if game.isOver, !motion.isMoving { result }
        }
        .sheet(isPresented: $asksNew) { NewGameSheet(onConfirm: startNew) }
        .onChange(of: scene) { _, scene in
            if scene != .active { save() }
        }
        .onDisappear(perform: save)
        .task(id: counts) { await countTime() }
        .task(id: finishing) { await finishCards() }
    }

    // MARK: - What happens

    private func show(_ next: SolitaireGame) {
        let isNew = next.seed != game.seed
        motion.follow(game, next, still: still || isNew)
        news = isNew || finishing ? nil : next.news(since: game)
        game = next
        clock.waited = 0
        hint = nil
        message = nil
        save()
        if next.isOver { record = store.finish(.solitaire, next.seconds) }
        if !finishing || next.isOver { GameBuzz.play(options, strong: next.isOver) }
    }

    private func play(_ action: SolitaireAction) {
        if !finishing, let next = timed.play(action) { show(next) }
    }

    /// Returns true when a card left its place.
    private func touch(_ place: SolitairePlace, _ index: Int) -> Bool {
        guard !finishing else { return false }
        if let action = game.touch(place, index: index, hint: hint) {
            play(action)
            return action != .draw
        }
        // A card on its suit pile is where it belongs.
        if case .pile = place { return false }
        guard game.canTake(from: place, index: index) else { return false }
        hint = nil
        message = GameText.plain("android.game_solitaire_no_place")
        news = SolitaireSpot(place: place, index: index)
        if !still { motion.shake(game, place, index) }
        return false
    }

    private func undo() {
        finishing = false
        if let before = timed.undo() { show(before) }
    }

    private func giveHint() {
        hint = game.hint()
        message = hint == nil ? GameText.plain("android.game_solitaire_hint_none") : nil
        news = nil
    }

    private func finish() {
        news = nil
        guard still else {
            finishing = true
            return
        }
        var last = timed
        while let next = last.finishStep().flatMap(last.play) { last = next }
        show(last)
    }

    private func finishCards() async {
        while finishing, let next = game.finishStep().flatMap(timed.play) {
            show(next)
            guard (try? await Task.sleep(for: .milliseconds(70))) != nil else { return }
        }
        finishing = false
    }

    private func askNew() {
        finishing = false
        if game.isStarted, !game.isOver { asksNew = true } else { startNew() }
    }

    private func startNew() { show(Self.newGame()) }

    private func save() { store.save(.solitaire, timed) }

    /// The list of games is made before this page is gone, so the game must be in the store first.
    private func leave() {
        save()
        onBack()
    }

    private var counts: Bool { game.isStarted && !game.isOver && scene == .active && !showsSheet && !asksNew }

    /// B-BR-GAME-31: one second at a time while the page is open. A change of `counts` or the end of the page cancels the sleep.
    private func countTime() async {
        while counts, (try? await Task.sleep(for: .seconds(1))) != nil {
            clock.waited += 1
            if timed.seconds % 15 == 0 { save() }
        }
    }

    // MARK: - The page

    private var help: [String] {
        [
            GameText.plain("android.game_solitaire_help_1"), GameText.plain("android.game_solitaire_help_2"),
            GameText.plain("android.game_solitaire_help_3"), GameText.plain("android.game_solitaire_help_4"),
            GameText.plain("android.game_solitaire_help_5"),
        ]
    }

    private var score: [ScoreCell] {
        [
            ScoreCell(label: GameText.plain("android.games_points"), value: { GameText.number(game.points) }),
            ScoreCell(label: GameText.plain("android.games_time"), value: { GameText.time(timed.seconds) }),
            ScoreCell(label: GameText.plain("android.games_moves"), value: { GameText.number(game.moves) }),
        ]
    }

    private var actions: [GameActionItem] {
        [
            GameActionItem(
                label: GameText.plain("android.games_undo"), icon: "undo", enabled: game.isStarted && !game.isOver,
                tag: "game_undo", action: undo
            ),
            game.canFinish
                ? GameActionItem(
                    label: GameText.plain("android.game_solitaire_finish"), icon: "done_all", enabled: !finishing, main: true,
                    tag: "game_finish", action: finish
                )
                : GameActionItem(
                    label: GameText.plain("android.games_hint"), icon: "lightbulb", enabled: !game.isOver,
                    tag: "game_hint", action: giveHint
                ),
            GameActionItem(label: GameText.plain("android.games_new"), icon: "refresh", tag: "game_new", action: askNew),
        ]
    }

    private var status: String {
        if finishing { return "" }
        if let hint { return SolitaireWords.action(hint, in: game) }
        if let message { return message }
        if game.isOver { return GameText.plain("android.games_you_won") }
        return game.canFinish ? GameText.plain("android.game_solitaire_ready") : GameText.plain("android.game_solitaire_status")
    }

    /// The status for VoiceOver. The advice of every moment is not repeated after each card.
    private var spoken: String {
        guard let news else { return status }
        let words = SolitaireWords.spot(news, in: game)
        return message == nil && !game.canFinish ? words : words + ". " + status
    }

    private var result: some View {
        let lines = [
            GameText.plain("android.games_points") + " " + GameText.number(game.points),
            GameText.plain("android.games_time") + " " + GameText.time(game.seconds),
            GameText.plain("android.games_moves") + " " + GameText.number(game.moves),
        ]
        return GameResult(
            title: GameText.plain("android.games_you_won"), text: lines.joined(separator: "\n"),
            record: record, onAgain: startNew, onBack: leave
        )
    }
}
