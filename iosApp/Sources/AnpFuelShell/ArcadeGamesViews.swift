import AnpFuelCore
import SwiftUI

private extension ArcadeGame {
    var title: String {
        switch self {
        case .flight: return String(localized: "android.games_flight_title")
        case .run: return String(localized: "android.games_run_title")
        }
    }

    var summary: String {
        switch self {
        case .flight: return String(localized: "android.games_flight_summary")
        case .run: return String(localized: "android.games_run_summary")
        }
    }

    var tutorial: String {
        switch self {
        case .flight: return String(localized: "android.games_flight_tutorial")
        case .run: return String(localized: "android.games_run_tutorial")
        }
    }

    var playfieldLabel: String {
        switch self {
        case .flight: return String(localized: "android.games_flight_accessibility")
        case .run: return String(localized: "android.games_run_accessibility")
        }
    }
}

private extension ButtonStyle where Self == AbastevoButtonStyle {
    /// The games' buttons are a little rounder than those of the pages.
    static func arcade(_ kind: AbastevoButtonStyle.Kind, minHeight: CGFloat = 48) -> AbastevoButtonStyle {
        AbastevoButtonStyle(kind: kind, wide: true, radius: 14, minHeight: minHeight)
    }
}

private func localBest(_ score: Int) -> String {
    String(format: String(localized: "android.games_local_best"), locale: Locale.current, score)
}

/// BUC-GME-M01: choose a game, read how to play, play, and see the score beside the record of this device.
public struct ArcadeGamesSheetView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var scenePhase
    @ObservedObject var viewModel: AppStateViewModel
    @State private var play: ArcadePlay?

    public var body: some View {
        NavigationStack {
            Group {
                if let play {
                    ArcadePlayPage(play: play, viewModel: viewModel) { self.play = nil }
                        .id(ObjectIdentifier(play))
                } else {
                    ArcadeGameList(viewModel: viewModel) { play = ArcadePlay(game: $0) }
                }
            }
            .rootPageTitle(play?.session.game.title ?? String(localized: "android.games_title"))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { PageBackButton { back() } }
            }
        }
        .onChange(of: scenePhase) { _, phase in
            if phase != .active { play?.pause() }
        }
        .onDisappear { play?.pause() }
    }

    /// Android's order: pause a running game, then the list, then the previous page.
    private func back() {
        guard let play else { return dismiss() }
        if play.phase == .running {
            play.pause()
        } else {
            self.play = nil
        }
    }
}

// MARK: - List

private struct ArcadeGameList: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.horizontalSizeClass) private var width
    @ObservedObject var viewModel: AppStateViewModel
    let onChoose: (ArcadeGame) -> Void

    var body: some View {
        CardPage(spacing: 20) {
            HStack(spacing: 12) {
                VStack(alignment: .leading, spacing: 8) {
                    Text(String(localized: "android.games_heading")).font(.headlineMedium).accessibilityAddTraits(.isHeader)
                    Text(String(localized: "android.games_subtitle")).font(.bodyMedium).foregroundStyle(.secondary)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                ArcadeBadge(icon: "sports_esports", size: 28, corner: 16)
            }
            Text(String(localized: "android.games_no_rank")).font(.labelMedium).foregroundStyle(AbastevoTheme.primary(scheme))
            let columns = width == .regular
                ? AnyLayout(HStackLayout(alignment: .top, spacing: 16))
                : AnyLayout(VStackLayout(spacing: 16))
            columns {
                ForEach(ArcadeGame.allCases) { card($0) }
            }
            FormCard(spacing: 4) {
                Text(String(localized: "android.games_settings")).font(.titleMediumBold).accessibilityAddTraits(.isHeader)
                option(String(localized: "android.games_muted"), \.muted)
                option(String(localized: "android.games_reduced_motion"), \.reducedMotion)
                option(String(localized: "android.games_low_power"), \.lowPower)
            }
        }
    }

    private func card(_ game: ArcadeGame) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            Color.clear
                .aspectRatio(2.65, contentMode: .fit)
                .overlay { ArcadeArtwork(game: game) }
                .overlay { LinearGradient(colors: [.clear, ArcadeScene.navy.opacity(0.8)], startPoint: .top, endPoint: .bottom) }
                .overlay(alignment: .bottomLeading) {
                    Text(game.title).font(.titleLarge).foregroundStyle(.white).padding(16)
                }
            VStack(alignment: .leading, spacing: 10) {
                Text(game.summary).font(.bodyMedium)
                HStack(spacing: 6) {
                    AbIcon("emoji_events", size: 18)
                    Text(localBest(viewModel.games.best(game))).font(.labelMedium).foregroundStyle(.secondary)
                }
                Button { onChoose(game) } label: {
                    ArcadeButtonLabel(
                        icon: "play_arrow",
                        title: String(format: String(localized: "android.games_choose"), locale: Locale.current, game.title)
                    )
                }
                .buttonStyle(.arcade(.filled))
                .accessibilityIdentifier("games_choose_" + game.rawValue)
            }
            .padding(16)
        }
        .background(AbastevoTheme.cardBackground(scheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(scheme))
    }

    private func option(_ title: String, _ path: WritableKeyPath<ArcadeRecords, Bool>) -> some View {
        Toggle(title, isOn: Binding(
            get: { viewModel.games[keyPath: path] },
            set: { value in
                var games = viewModel.games
                games[keyPath: path] = value
                viewModel.saveGames(games)
            }
        ))
        .frame(minHeight: 56)
        .padding(.horizontal, 8)
    }
}

private struct ArcadeBadge: View {
    @Environment(\.colorScheme) private var scheme
    let icon: String
    let size: CGFloat
    let corner: CGFloat

    var body: some View {
        AbIcon(icon, size: size)
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .padding(corner - 4)
            .background(AbastevoTheme.primaryContainer(scheme), in: RoundedRectangle(cornerRadius: corner, style: .continuous))
            .accessibilityHidden(true)
    }
}

private struct ArcadeButtonLabel: View {
    let icon: String
    let title: String

    var body: some View {
        HStack(spacing: 6) {
            AbIcon(icon, size: 20)
            Text(title).multilineTextAlignment(.center)
        }
    }
}

// MARK: - Game

private struct ArcadePlayPage: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.accessibilityReduceMotion) private var systemReducesMotion
    @ObservedObject var play: ArcadePlay
    @ObservedObject var viewModel: AppStateViewModel
    let onLeave: () -> Void
    @State private var saveFailed = false
    @FocusState private var focused: Bool

    private var running: Bool { play.phase == .running }
    private var game: ArcadeGame { play.session.game }

    var body: some View {
        GeometryReader { area in
            let wide = area.size.width > area.size.height
            // One layout that changes keeps the same playfield when the controls appear or the device turns.
            let layout = wide ? AnyLayout(HStackLayout(spacing: 8)) : AnyLayout(VStackLayout(spacing: 8))
            layout {
                playfield
                if running {
                    ViewThatFits(in: .vertical) {
                        controls(stacked: wide)
                        ScrollView { controls(stacked: wide) }
                    }
                    .frame(width: wide ? 200 : nil)
                }
            }
            .frame(width: area.size.width, height: area.size.height)
        }
        .padding(8)
        .onChange(of: play.phase) { _, phase in
            focused = phase == .running
            if phase == .finished { save() }
        }
        .onAppear {
            play.muted = viewModel.games.muted
            play.lowPower = viewModel.games.lowPower
        }
    }

    private var playfield: some View {
        ZStack {
            ArcadeStage(screen: play.screen, reducedMotion: systemReducesMotion || viewModel.games.reducedMotion)
                .contentShape(Rectangle())
                .gesture(DragGesture(minimumDistance: 0).onEnded { touch in
                    let move = touch.translation
                    switch game {
                    case .flight: play.act(.impulse)
                    case .run: play.act(ArcadeInput.swipe(dx: Double(move.width), dy: Double(move.height), threshold: 24))
                    }
                })
                .allowsHitTesting(running)
                .focusable(running)
                .focused($focused)
                .focusEffectDisabled()
                .onKeyPress(keys: [.leftArrow, .rightArrow, .upArrow, .downArrow, .space, .return], phases: .down) { key in
                    press(key.key)
                }
                .accessibilityElement()
                .accessibilityLabel(game.playfieldLabel)
                .accessibilityAddTraits(.allowsDirectInteraction)
                .accessibilityHidden(!running)
                .accessibilityIdentifier("games_playfield")
            if !running {
                ArcadeScene.navy.opacity(0.6)
                ViewThatFits(in: .vertical) {
                    overlay
                    ScrollView { overlay }
                }
                .frame(maxWidth: 480)
                .background(AbastevoTheme.screenBackground(scheme), in: RoundedRectangle(cornerRadius: 16, style: .continuous))
                .clipShape(RoundedRectangle(cornerRadius: 16, style: .continuous))
                .padding(16)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .clipShape(RoundedRectangle(cornerRadius: 20, style: .continuous))
    }

    private func press(_ key: KeyEquivalent) -> KeyPress.Result {
        switch key {
        case .leftArrow: play.act(.left)
        case .rightArrow: play.act(.right)
        case .downArrow: play.act(.slide)
        default: play.act(game == .flight ? .impulse : .jump)
        }
        return .handled
    }

    // MARK: Overlay

    private var overlay: some View {
        VStack(alignment: .leading, spacing: 14) {
            switch play.phase {
            case .ready, .running:
                heading("sports_esports", String(localized: "android.games_how_to"))
                Text(game.tutorial).font(.bodyLarge)
                Text(String(localized: "android.games_limit_notice")).font(.bodySmall).foregroundStyle(.secondary)
                Button(action: play.start) {
                    ArcadeButtonLabel(icon: "play_arrow", title: String(localized: "android.games_start"))
                }
                .buttonStyle(.arcade(.filled, minHeight: 52))
                .accessibilityIdentifier("games_start")
            case .paused:
                heading("pause", String(localized: "android.games_paused"))
                Text(String(localized: "android.games_pause_notice")).font(.bodyLarge)
                Button(action: play.resume) {
                    ArcadeButtonLabel(icon: "play_arrow", title: String(localized: "android.games_continue"))
                }
                .buttonStyle(.arcade(.filled, minHeight: 52))
                .accessibilityIdentifier("games_resume")
                Button(action: restart) {
                    ArcadeButtonLabel(icon: "refresh", title: String(localized: "android.games_restart"))
                }
                .buttonStyle(.arcade(.outlined))
            case .finished:
                heading("emoji_events", String(localized: "android.games_finish"))
                finished
            }
            Button(String(localized: "android.games_select_other"), action: onLeave).buttonStyle(.abastevoWideText)
        }
        .foregroundStyle(AbastevoTheme.primary(scheme), AbastevoTheme.muted(scheme))
        .padding(20)
    }

    private func heading(_ icon: String, _ title: String) -> some View {
        HStack(spacing: 12) {
            ArcadeBadge(icon: icon, size: 24, corner: 14)
            Text(title).font(.headlineSmall).frame(maxWidth: .infinity, alignment: .leading).accessibilityAddTraits(.isHeader)
        }
    }

    @ViewBuilder private var finished: some View {
        let simulation = play.session.simulation
        if simulation.end == .timeLimit {
            Text(String(localized: "android.games_time_limit")).font(.bodyLarge)
        } else {
            Text(String(localized: "android.games_collision")).font(.bodyLarge)
        }
        Text(String(format: String(localized: "android.games_score"), locale: Locale.current, simulation.score))
            .font(.headlineSmall)
            .accessibilityIdentifier("games_final_score")
        Text(localBest(viewModel.games.best(game))).font(.titleMedium)
        if saveFailed {
            Text(String(localized: "android.games_save_failed")).font(.bodyLarge)
            Button(String(localized: "android.games_retry_save"), action: save).buttonStyle(.arcade(.outlined))
        }
        Button(action: restart) {
            ArcadeButtonLabel(icon: "refresh", title: String(localized: "android.games_restart"))
        }
        .buttonStyle(.arcade(.filled, minHeight: 52))
        .accessibilityIdentifier("games_restart")
    }

    private func restart() {
        saveFailed = false
        play.restart()
    }

    private func save() {
        var games = viewModel.games
        games.record(game, phase: play.phase, score: play.session.simulation.score)
        saveFailed = !viewModel.saveGames(games)
    }

    // MARK: Controls

    private func controls(stacked: Bool) -> some View {
        let pair = stacked ? AnyLayout(VStackLayout(spacing: 8)) : AnyLayout(HStackLayout(spacing: 8))
        return VStack(spacing: 8) {
            switch game {
            case .flight:
                control("arrow_upward", String(localized: "android.games_fly"), .impulse)
            case .run:
                pair {
                    control("arrow_back", String(localized: "android.games_left"), .left)
                    control("arrow_forward", String(localized: "android.games_right"), .right)
                }
                pair {
                    control("arrow_upward", String(localized: "android.games_jump"), .jump)
                    control("arrow_downward", String(localized: "android.games_slide"), .slide)
                }
            }
            Button(action: play.pause) {
                ArcadeButtonLabel(icon: "pause", title: String(localized: "android.games_pause"))
            }
            .buttonStyle(.arcade(.outlined))
            .accessibilityIdentifier("games_pause")
        }
    }

    private func control(_ icon: String, _ title: String, _ action: ArcadeAction) -> some View {
        let shape = RoundedRectangle(cornerRadius: 14, style: .continuous)
        return Button { play.act(action) } label: {
            HStack(spacing: 6) {
                AbIcon(icon, size: 22)
                Text(title).font(.labelLarge).multilineTextAlignment(.center).frame(maxWidth: .infinity)
            }
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .padding(.horizontal, 16)
            .frame(maxWidth: .infinity, minHeight: 52)
            .background(AbastevoTheme.primaryContainer(scheme), in: shape)
            .contentShape(shape)
        }
        .buttonStyle(.plain)
    }
}

private struct ArcadeStage: View {
    @ObservedObject var screen: ArcadeScreen
    let reducedMotion: Bool

    var body: some View {
        let picture = screen.picture
        let status = String(
            format: String(localized: "android.games_hud"), locale: Locale.current,
            picture.simulation.score, picture.simulation.tick / ArcadeRules.ticksPerSecond
        )
        Canvas { context, size in
            let scale = min(size.width / 1_000, size.height / 1_600)
            context.fill(Path(CGRect(origin: .zero, size: size)), with: .color(ArcadeScene.navy))
            context.translateBy(x: (size.width - 1_000 * scale) / 2, y: (size.height - 1_600 * scale) / 2)
            context.scaleBy(x: scale, y: scale)
            context.clip(to: Path(CGRect(x: 0, y: 0, width: 1_000, height: 1_600)))
            let scene = ArcadeScene(context: context)
            scene.draw(picture, reducedMotion: reducedMotion)
            scene.hud(status, tick: picture.simulation.tick)
        }
    }
}
