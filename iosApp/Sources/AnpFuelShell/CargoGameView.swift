import AnpFuelCore
import SwiftUI

private enum CargoPhase { case ready, playing, paused }

/// Carga Certa, B-BR-GAME-20 to 22. A saved game opens paused, and nothing falls unless the player asked to play.
/// The twin of Android's `CargoScreen`.
struct CargoGameView: View {
    @Environment(\.scenePhase) private var scene
    @Environment(\.accessibilityReduceMotion) private var reducesMotion
    let store: GameStore
    @Binding var options: GameOptions
    let onBack: () -> Void
    @State private var game: CargoGame
    @State private var phase: CargoPhase
    /// Ticks that the game does not know yet. It hears of them with a fall or an action, and no body reads this, so the
    /// page is not made again in each frame.
    @State private var waited = 0
    @State private var closing: CargoClosing?
    @State private var showsOptions = false
    @State private var asksNew = false
    @State private var showsEnd = false

    private static let ticks = 60.0
    /// A frame that comes later than this counts as this much, so that a slow phone never makes a piece jump.
    private static let longestFrame = 0.25
    /// The result waits this long for a finger that still turns the last piece, so that it does not start a new game.
    private static let endPause = 1.0

    init(store: GameStore, options: Binding<GameOptions>, onBack: @escaping () -> Void) {
        self.store = store
        _options = options
        self.onBack = onBack
        let game = store.restore(.cargo, decode: CargoGame.decode) ?? Self.newGame(options.wrappedValue.pace)
        _game = State(initialValue: game)
        _phase = State(initialValue: game.isStarted ? .paused : .ready)
    }

    private static func newGame(_ pace: CargoPace) -> CargoGame { .start(seed: .random(in: .min ... .max), pace: pace) }

    private var playing: Bool { phase == .playing && !game.isOver }
    private var moves: Bool { !options.lessMotion && !reducesMotion }

    var body: some View {
        GamePage(
            title: GameText.plain("android.game_cargo_title"), help: help, options: $options, score: score, actions: actions,
            largeActions: true, onSheet: { if $0 { pause() } }, optionsOpen: $showsOptions, onBack: leave
        ) {
            CargoPauseButton(isOn: playing, action: pause)
        } choices: {
            paceChoice
        } table: {
            CargoTruck(game: game, closing: closing, moves: moves, playing: playing, onAction: act) { showsOptions = true }
                // The truck goes with the page, and also when the phone turns, because the page is another one then.
                .onDisappear(perform: pause)
        } panel: {
            panel
        }
        .sheet(isPresented: $asksNew) { NewGameSheet(onConfirm: startNew) }
        .onChange(of: scene) { _, scene in
            if scene != .active { pause() }
        }
        .task(id: playing) { await run() }
        .task(id: closing?.placed) { await endClosing() }
        .task(id: game.isOver) { await showEnd() }
    }

    // MARK: - What happens

    private func settle() {
        game = game.ticks(waited)
        waited = 0
    }

    private func put(_ next: CargoGame, touched: Bool) {
        let before = game
        game = next
        let placed = next.placed > before.placed
        let closed = next.rows > before.rows
        if closed {
            if moves { closing = CargoClosing(from: before, to: next) }
            store.finish(.cargo, next.rows)
        }
        if placed { store.save(.cargo, next) }
        if touched || placed { GameBuzz.play(options, strong: closed || next.isOver) }
    }

    private func act(_ action: CargoAction) {
        guard phase == .playing else { return }
        settle()
        if let next = game.act(action) { put(next, touched: true) }
    }

    private func pause() {
        guard playing else { return }
        settle()
        phase = .paused
        store.save(.cargo, game)
    }

    /// The list of games is made before this page is gone, so the game must be in the store first.
    private func leave() {
        pause()
        onBack()
    }

    private func startNew() {
        game = Self.newGame(options.pace)
        waited = 0
        phase = .playing
        store.save(.cargo, game)
    }

    private func setPace(_ pace: CargoPace) {
        options.pace = pace
        game = game.withPace(pace)
        store.save(.cargo, game)
    }

    private func run() async {
        var last = ProcessInfo.processInfo.systemUptime
        var rest = 0.0
        while playing {
            guard (try? await Task.sleep(for: .milliseconds(16))) != nil, playing else { return }
            let now = ProcessInfo.processInfo.systemUptime
            rest += min(now - last, Self.longestFrame) * Self.ticks
            last = now
            waited += Int(rest)
            rest -= rest.rounded(.down)
            while waited >= game.ticksToFall, !game.isOver {
                waited -= game.ticksToFall
                put(game.ticks(game.ticksToFall), touched: false)
            }
        }
    }

    /// A light that another one replaced is not ended here: its sleep was cancelled.
    private func endClosing() async {
        guard closing != nil, (try? await Task.sleep(for: .seconds(CargoLight.seconds))) != nil else { return }
        closing = nil
    }

    private func showEnd() async {
        showsEnd = false
        guard game.isOver, (try? await Task.sleep(for: .seconds(Self.endPause))) != nil else { return }
        showsEnd = true
    }

    // MARK: - The page

    private var help: [String] {
        [
            GameText.plain("android.game_cargo_help_1"), GameText.plain("android.game_cargo_help_2"),
            GameText.plain("android.game_cargo_help_3"), GameText.plain("android.game_cargo_help_4"),
            GameText.plain("android.game_cargo_help_5"),
        ]
    }

    private var score: [ScoreCell] {
        let next = GameText.plain("android.game_cargo_next")
        return [
            ScoreCell(label: GameText.plain("android.games_points"), value: { GameText.number(game.score) }),
            ScoreCell(label: GameText.plain("android.game_cargo_rows"), value: { GameText.number(game.rows) }),
            // The blank keeps the line of the number, so that the word stands as high as the other two.
            ScoreCell(label: next, value: { " " }, weight: 1.32, content: AnyView(CargoNext(piece: game.next, label: next))),
        ]
    }

    private var actions: [GameActionItem] {
        [
            GameActionItem(
                label: GameText.plain("android.game_cargo_left"), icon: "arrow_back", enabled: playing, tag: "cargo_left", repeats: true
            ) { act(.left) },
            GameActionItem(label: GameText.plain("android.game_cargo_turn"), icon: "game_turn", enabled: playing, tag: "cargo_turn") { act(.turn) },
            GameActionItem(
                label: GameText.plain("android.game_cargo_right"), icon: "arrow_forward", enabled: playing, tag: "cargo_right", repeats: true
            ) { act(.right) },
            GameActionItem(label: GameText.plain("android.game_cargo_drop"), icon: "game_drop", enabled: playing, tag: "cargo_drop") { act(.drop) },
        ]
    }

    private var paceChoice: some View {
        GameOptionChoice(
            title: GameText.plain("android.game_cargo_pace"), values: CargoPace.allCases,
            selected: Binding(get: { options.pace }, set: setPace), label: \.label,
            text: { pace in
                pace == .calm ? GameText.plain("android.game_cargo_pace_calm_text") : GameText.plain("android.game_cargo_pace_faster_text")
            }
        )
    }

    @ViewBuilder private var panel: some View {
        if game.isOver {
            if showsEnd {
                GameResult(
                    title: GameText.plain("android.game_cargo_full"),
                    text: GameText.format("android.game_cargo_result", GameText.number(game.rows), GameText.number(game.score)),
                    // The record went up with the rows, maybe in an earlier visit.
                    record: game.rows > 0 && game.rows == store.record(.cargo), onAgain: startNew, onBack: leave
                )
            }
        } else if phase == .ready {
            GamePanel(title: GameText.plain("android.game_cargo_heading"), text: GameText.plain("android.game_cargo_ready_text")) {
                GamePanelButton(text: GameText.plain("android.games_play"), tag: "cargo_play") { phase = .playing }
            }
        } else if phase == .paused {
            GamePanel(title: GameText.plain("android.game_cargo_paused"), text: GameText.plain("android.game_cargo_paused_text"), spoken: game.fieldWords) {
                GamePanelButton(text: GameText.plain("android.games_continue"), tag: "cargo_play") { phase = .playing }
                HStack(spacing: 8) {
                    choice(GameText.plain("android.games_new"), tag: "game_new") {
                        if game.isStarted { asksNew = true } else { startNew() }
                    }
                    choice(GameText.plain("android.games_options"), tag: "game_options") { showsOptions = true }
                }
            }
        }
    }

    private func choice(_ text: String, tag: String, action: @escaping () -> Void) -> some View {
        Button(action: action) { Text(text).multilineTextAlignment(.center) }
            .buttonStyle(.abastevoWideOutlined).accessibilityIdentifier(tag)
    }
}

extension CargoPace {
    fileprivate var label: String {
        switch self {
        case .calm: return GameText.plain("android.game_cargo_pace_calm")
        case .normal: return GameText.plain("android.game_cargo_pace_normal")
        case .fast: return GameText.plain("android.game_cargo_pace_fast")
        }
    }
}

private struct CargoPauseButton: View {
    let isOn: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 6) {
                AbIcon("pause")
                Text(GameText.plain("android.game_cargo_pause")).font(.display(15, .bold)).lineLimit(1).fixedSize()
            }
            .foregroundStyle(isOn ? Color.white : Color(hex: 0xA3A4A6))
            .padding(.leading, 12).padding(.trailing, 16).frame(height: 40)
            .background(AbastevoTheme.chromeControl, in: Capsule())
            .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .disabled(!isOn)
        // The bar keeps its height, so larger text would be cut.
        .dynamicTypeSize(...DynamicTypeSize.xxLarge)
        .accessibilityIdentifier("game_pause")
    }
}
