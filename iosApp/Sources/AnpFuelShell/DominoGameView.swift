import AnpFuelCore
import SwiftUI

/// B-BR-GAME-50 and 51: a match of dominoes against the phone. The twin of Android's `DominoScreen`.
struct DominoGameView: View {
    @Environment(\.scenePhase) private var scene
    @Environment(\.accessibilityReduceMotion) private var reducesMotion
    let store: GameStore
    @Binding var options: GameOptions
    let onBack: () -> Void
    @State private var game: DominoGame
    @State private var pick: DominoPick?
    /// Tiles that the phone drew since the last action of the player.
    @State private var phoneDrew = 0
    @State private var asksNew = false
    @State private var showsSheet = false
    @State private var showsResult = false

    /// Between two actions of the phone, so that the player can follow it. In milliseconds.
    private static let phonePause = 700
    /// Time to see the last tile and the two open hands.
    private static let resultPause = 1_400

    init(store: GameStore, options: Binding<GameOptions>, onBack: @escaping () -> Void) {
        self.store = store
        _options = options
        self.onBack = onBack
        _game = State(initialValue: store.restore(.dominoes, decode: DominoGame.decode) ?? Self.newGame())
    }

    private static func newGame() -> DominoGame { .start(seed: .random(in: .min ... .max)) }

    var body: some View {
        GamePage(
            title: GameText.plain("android.game_dominoes_title"), help: help, options: $options,
            score: score, actions: actions, onSheet: { showsSheet = $0 }, onBack: onBack
        ) {
            EmptyView()
        } choices: {
            EmptyView()
        } table: {
            DominoBoard(
                game: game, pick: pick, words: DominoWords(game: game, pick: pick, phoneDrew: phoneDrew),
                still: options.lessMotion || reducesMotion,
                touches: DominoTouches(onTouch: touch, onHold: hold, onPlay: play)
            )
        } panel: {
            if showsResult { result }
        }
        .sheet(isPresented: $asksNew) { NewGameSheet(onConfirm: startNew) }
        .task(id: phoneTurn) { await playPhone() }
        .task(id: game.roundResult) { await revealResult() }
    }

    // MARK: - What happens

    private func show(_ next: DominoGame?) {
        guard let next else { return }
        let action = next.lastAction
        if action?.side != .phone {
            phoneDrew = 0
        } else if action?.move == .draw {
            phoneDrew += 1
        }
        if next.roundResult != game.roundResult { showsResult = false }
        game = next
        pick = nil
        store.save(.dominoes, next)
        if next.matchWinner == .player { store.finish(.dominoes, 1) }
        if action?.side == .player || next.roundResult != nil { GameBuzz.play(options, strong: next.roundResult != nil) }
    }

    private func startNew() { show(Self.newGame()) }

    private func askNew() {
        if game.isStarted, !game.isOver { asksNew = true } else { startNew() }
    }

    private func touch(_ tile: DominoTile) {
        guard game.isPlayerTurn else { return }
        let ends = game.playableEnds(tile)
        if ends.isEmpty {
            // The line already says what to do when no tile fits.
            pick = game.canDraw || game.canPass ? nil : DominoPick(tile: tile, ends: ends)
        } else if let pick, pick.isHint, pick.tile == tile {
            play(tile, pick.ends[0])
        } else if ends.count == 1 || game.ends[0] == game.ends[1] {
            play(tile, ends[0])
        } else {
            pick = DominoPick(tile: tile, ends: ends)
        }
    }

    private func hold(_ tile: DominoTile) {
        if pick?.tile != tile { pick = DominoPick(tile: tile, ends: game.playableEnds(tile)) }
    }

    private func play(_ tile: DominoTile, _ end: DominoEnd) { show(game.play(tile, end)) }

    private func giveHint() {
        if case let .play(tile, end) = game.hint() { pick = DominoPick(tile: tile, ends: [end], isHint: true) }
    }

    /// The game that waits for the phone while somebody looks at it.
    private var phoneTurn: DominoGame? {
        let isWatched = scene == .active && !showsSheet && !asksNew
        return isWatched && game.turn == .phone && game.roundResult == nil ? game : nil
    }

    /// One action. Under a sheet the phone waits, and the pause starts again when the sheet is gone.
    private func playPhone() async {
        guard phoneTurn != nil, (try? await Task.sleep(for: .milliseconds(Self.phonePause))) != nil else { return }
        show(game.phoneAction().flatMap(game.act))
    }

    private func revealResult() async {
        guard game.roundResult != nil, (try? await Task.sleep(for: .milliseconds(Self.resultPause))) != nil else { return }
        showsResult = true
    }

    // MARK: - The page

    private var help: [String] {
        [
            GameText.plain("android.game_dominoes_help_1"), GameText.plain("android.game_dominoes_help_2"),
            GameText.plain("android.game_dominoes_help_3"), GameText.plain("android.game_dominoes_help_4"),
            GameText.plain("android.game_dominoes_help_5"),
        ]
    }

    private var score: [ScoreCell] {
        let points = game.player.points, phonePoints = game.phone.points, pile = game.pile.count
        return [
            ScoreCell(label: GameText.plain("android.games_you"), value: { GameText.number(points) }, unit: DominoWords.points(points)),
            ScoreCell(label: GameText.plain("android.games_phone"), value: { GameText.number(phonePoints) }, unit: DominoWords.points(phonePoints)),
            ScoreCell(label: GameText.plain("android.game_dominoes_pile"), value: { GameText.number(pile) }, unit: DominoWords.tiles(pile)),
        ]
    }

    private var actions: [GameActionItem] {
        let hasTile = game.player.hand.contains { game.fits($0) }
        return [
            game.isPlayerTurn && game.canPass ? passing : drawing(hasTile: hasTile),
            GameActionItem(
                label: GameText.plain("android.games_hint"), icon: "lightbulb", enabled: hasTile, tag: "game_hint", action: giveHint
            ),
            GameActionItem(label: GameText.plain("android.games_new"), icon: "refresh", tag: "game_new", action: askNew),
        ]
    }

    /// The note tells about the hand as it is now, also while the phone plays. A blank one keeps its line after a round, or the
    /// table would change its size.
    private func drawing(hasTile: Bool) -> GameActionItem {
        let isStuck = game.isPlayerTurn && !hasTile
        let hand = hasTile ? GameText.plain("android.game_dominoes_can_play") : GameText.plain("android.game_dominoes_none_fits")
        let note = game.roundResult == nil ? hand : " "
        return GameActionItem(
            label: GameText.plain("android.game_dominoes_draw"), icon: "game_draw", enabled: isStuck, main: isStuck, note: note,
            tag: "domino_draw"
        ) { show(game.draw()) }
    }

    private var passing: GameActionItem {
        GameActionItem(
            label: GameText.plain("android.game_dominoes_pass"), icon: "skip_next", main: true,
            note: GameText.plain("android.game_dominoes_none_fits"), tag: "domino_pass"
        ) { show(game.pass()) }
    }

    @ViewBuilder private var result: some View {
        if let round = game.roundResult {
            if let winner = game.matchWinner {
                GameResult(
                    title: winner == .player
                        ? GameText.plain("android.game_dominoes_match_won") : GameText.plain("android.game_dominoes_match_lost"),
                    text: DominoWords.result(game, round), onAgain: startNew, onBack: onBack
                )
            } else {
                GameResult(
                    title: DominoWords.title(round.winner), text: DominoWords.result(game, round),
                    again: GameText.plain("android.game_dominoes_next_round"), onAgain: { show(game.nextRound()) }
                )
            }
        }
    }
}
