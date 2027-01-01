import AnpFuelCore
import SwiftUI

/// One number over the table. `unit` is a small word after it; `picture` stands at its left. Only the cell asks for its
/// `value`, so a clock does not make the whole page again every second. `weight` is its share of the row.
struct ScoreCell {
    let label: String
    let value: () -> String
    var unit: String?
    var picture: String?
    var active = false
    var weight: CGFloat = 1
    var content: AnyView?
}

/// One button under the table: an icon over a word. `note` says why it is off or on.
struct GameActionItem {
    let label: String
    let icon: String
    var enabled = true
    var main = false
    var note: String?
    let tag: String
    /// Goes on by itself while the finger stays on it.
    var repeats = false
    let action: () -> Void
}

/// Texts of the games. The names are Android's.
enum GameText {
    static func plain(_ key: String.LocalizationValue) -> String { String(localized: key) }

    static func format(_ key: String.LocalizationValue, _ values: CVarArg...) -> String {
        String(format: String(localized: key), locale: Locale.current, arguments: values)
    }

    /// iOS counts zero like one in Portuguese and in French. French says "0 point", but in Portuguese people say "0 pontos",
    /// so zero takes the words of a hundred there.
    static func counted(_ count: Int, _ words: (Int) -> String) -> String {
        let isPortuguese = Bundle.main.preferredLocalizations.first?.hasPrefix("pt") == true
        return count == 0 && isPortuguese ? words(100).replacingOccurrences(of: "100", with: "0") : words(count)
    }

    static func number(_ value: Int) -> String { value.formatted(.number) }

    static func time(_ seconds: Int) -> String {
        let hours = seconds / 3600, minutes = seconds % 3600 / 60, rest = seconds % 60
        return hours > 0 ? String(format: "%d:%02d:%02d", hours, minutes, rest) : String(format: "%d:%02d", minutes, rest)
    }
}

/// A short buzz for a move that counts, unless the player turned it off.
enum GameBuzz {
    static func play(_ options: GameOptions, strong: Bool = false) {
        guard options.vibration else { return }
        if strong { IosHaptics.success() } else { IosHaptics.lightTap() }
    }
}

/// The hands on the page. A button that acts calls `rest`, and the fingers that rest on the table then add no move when
/// they lift.
final class GameHands {
    var rest: () -> Void = {}
}

private struct GameHandsKey: EnvironmentKey {
    static let defaultValue = GameHands()
}

extension EnvironmentValues {
    var gameHands: GameHands {
        get { self[GameHandsKey.self] }
        set { self[GameHandsKey.self] = newValue }
    }
}

/// The page of one game: black bar with help and options, numbers, table and buttons. On a phone lying down the
/// numbers and the buttons go to the side, so that the table keeps the whole height. A game that opens the options from
/// its own table gives `optionsOpen`, and the bar keeps the room for `barAction`. `onSheet` tells when help or options
/// open and when they are gone. A `GamePanel` goes to `panel`, over the table. The twin of Android's `GamePage`.
struct GamePage<Table: View, Panel: View, BarAction: View, Choices: View>: View {
    let title: String
    let help: [String]
    @Binding var options: GameOptions
    let score: [ScoreCell]
    let actions: [GameActionItem]
    var largeActions = false
    var onSheet: (Bool) -> Void = { _ in }
    var optionsOpen: Binding<Bool>?
    let onBack: () -> Void
    @ViewBuilder let barAction: () -> BarAction
    @ViewBuilder let choices: () -> Choices
    @ViewBuilder let table: () -> Table
    @ViewBuilder let panel: () -> Panel
    @State private var hands = GameHands()
    /// How much larger the letters of the phone are.
    @ScaledMetric(relativeTo: .body) private var letters: CGFloat = 1
    @State private var showsHelp = false
    @State private var showsOptions = false
    /// VoiceOver stays away from the page under a panel. The bar with "back" stays.
    @State private var isCovered = false

    var body: some View {
        GeometryReader { room in
            // On short phones leave both rows of large controls in view, and 240 points of the width to the table and its panel.
            let wideScores = largeActions && room.size.height < 330 * min(max(letters, 1), 1.3) && room.size.width >= 520
            if room.size.width > room.size.height * 1.15 {
                HStack(spacing: 0) {
                    middle
                    ScrollView {
                        VStack(spacing: wideScores ? 6 : 8) {
                            ForEach(rows(score.count, size: wideScores ? 3 : 2), id: \.lowerBound) { scoreRow(Array(score[$0])) }
                            ForEach(rows(actions.count, size: 2), id: \.lowerBound) { actionRow(Array(actions[$0])) }
                        }
                        .padding(.horizontal, 12).padding(.vertical, wideScores ? 2 : 4)
                    }
                    .frame(width: wideScores ? min(330, room.size.width - 240) : 232)
                    .accessibilityHidden(isCovered)
                }
            } else {
                VStack(spacing: 0) {
                    scoreRow(score).padding(.horizontal, 14).padding(.top, 2).padding(.bottom, 12).accessibilityHidden(isCovered)
                    middle
                    actionRow(actions).padding(.horizontal, 14).padding(.top, 12).padding(.bottom, 10).accessibilityHidden(isCovered)
                }
            }
        }
        .onPreferenceChange(CoversGamePage.self) { [$isCovered] in $isCovered.wrappedValue = $0 }
        // The numbers and words of the bars are large already; more than this would push the table off the screen.
        .dynamicTypeSize(...DynamicTypeSize.xxLarge)
        .environment(\.gameHands, hands)
        .background(Color.black.ignoresSafeArea())
        .rootPageTitle(title)
        .toolbar {
            ToolbarItem(placement: .cancellationAction) { PageBackButton(action: onBack) }
            ToolbarItemGroup(placement: .primaryAction) {
                barAction()
                GameBarButton(icon: "help_outline", label: GameText.plain("android.games_how_to"), tag: "game_help") {
                    hands.rest()
                    showsHelp = true
                }
                if optionsOpen == nil {
                    GameBarButton(icon: "tune", label: GameText.plain("android.games_options"), tag: "game_options") {
                        hands.rest()
                        showsOptions = true
                    }
                }
            }
        }
        .sheet(isPresented: $showsHelp) { GameHelpSheet(lines: help) }
        .sheet(isPresented: optionsOpen ?? $showsOptions) { GameOptionsSheet(options: $options, choices: choices) }
        .onChange(of: showsHelp || (optionsOpen ?? $showsOptions).wrappedValue) { _, isOpen in onSheet(isOpen) }
    }

    private var middle: some View {
        ZStack {
            table().accessibilityHidden(isCovered)
            panel()
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private func rows(_ count: Int, size: Int) -> [Range<Int>] {
        stride(from: 0, to: count, by: size).map { $0..<min($0 + size, count) }
    }

    private func scoreRow(_ cells: [ScoreCell]) -> some View {
        WeightedRow(weights: cells.map(\.weight), spacing: 8) {
            ForEach(cells.indices, id: \.self) { GameScoreCell(cell: cells[$0]) }
        }
    }

    private func actionRow(_ items: [GameActionItem]) -> some View {
        HStack(spacing: 8) {
            ForEach(items.indices, id: \.self) { GameActionButton(item: items[$0], isLarge: largeActions) }
        }
        .fixedSize(horizontal: false, vertical: true)
    }
}

private struct GameScoreCell: View {
    let cell: ScoreCell

    var body: some View {
        let value = cell.value()
        let shape = RoundedRectangle(cornerRadius: 14, style: .continuous)
        HStack(spacing: 6) {
            if let picture = cell.picture { GameArt.image(picture).resizable().frame(width: 40, height: 40) }
            VStack(alignment: .leading, spacing: 0) {
                small(cell.label).minimumScaleFactor(0.6)
                // The unit shows whole or not at all, but it is always spoken.
                ViewThatFits(in: .horizontal) {
                    if let unit = cell.unit {
                        HStack(alignment: .firstTextBaseline, spacing: 4) { number(value); small(unit) }
                    }
                    number(value).minimumScaleFactor(0.6)
                }
                .accessibilityElement()
                .accessibilityLabel([value, cell.unit].compactMap { $0 }.joined(separator: " "))
            }
            if let content = cell.content {
                Spacer(minLength: 0)
                content
            }
        }
        .padding(.horizontal, cell.picture == nil ? 12 : 6).padding(.vertical, 8)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .leading)
        .background(AbastevoTheme.chromeControl, in: shape)
        .overlay { if cell.active { shape.strokeBorder(GameColors.mark, lineWidth: 2) } }
        .accessibilityElement(children: .combine)
    }

    private func small(_ text: String) -> some View {
        Text(text).font(.display(13, .semiBold)).foregroundStyle(AbastevoTheme.chromeMuted).lineLimit(1)
    }

    private func number(_ text: String) -> some View { Text(text).font(.display(23)).tracking(-0.4).foregroundStyle(.white).lineLimit(1) }
}

private struct GameActionButton: View {
    @Environment(\.gameHands) private var hands
    let item: GameActionItem
    let isLarge: Bool

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 16, style: .continuous)
        let ink = item.enabled ? (item.main ? Color.black : .white) : Color(hex: 0xA3A4A6)
        // Closer together with a note, so that the row does not get higher.
        let isClose = item.note != nil
        Button {
            hands.rest()
            item.action()
        } label: {
            VStack(spacing: isClose ? 0 : 3) {
                AbIcon(item.icon, size: isLarge ? 34 : isClose ? 24 : 26)
                label
                if let note = item.note {
                    Text(note).font(.display(13, .semiBold)).lineLimit(1).minimumScaleFactor(0.6).padding(.horizontal, 4)
                }
            }
            .foregroundStyle(ink)
            .padding(.horizontal, isClose ? 1 : 4).padding(.vertical, isClose ? 3 : isLarge ? 6 : 8)
            .frame(maxWidth: .infinity, minHeight: isLarge ? 72 : 68, maxHeight: .infinity)
            .background(item.enabled ? (item.main ? AbastevoTheme.mist : AbastevoTheme.chromeControl) : Color(hex: 0x121212), in: shape)
            .overlay { if !item.enabled { shape.strokeBorder(Color(hex: 0x2C2C2C), lineWidth: 1.5) } }
            .contentShape(shape)
        }
        .buttonStyle(.plain)
        .buttonRepeatBehavior(item.repeats ? .enabled : .automatic)
        .disabled(!item.enabled)
        .accessibilityIdentifier(item.tag)
    }

    /// Words that do not fit side by side stand one under the other, and get smaller before one of them breaks.
    private var label: some View {
        let words = item.label.split(separator: " ")
        return ViewThatFits(in: .horizontal) {
            Text(item.label).lineLimit(1)
            Text(words.joined(separator: "\n")).lineLimit(words.count).minimumScaleFactor(0.7).multilineTextAlignment(.center)
        }
        .font(.display(isLarge ? 16 : 15, .bold))
    }
}

struct GameBarButton: View {
    let icon: String
    let label: String
    let tag: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            AbIcon(icon)
                .frame(width: 40, height: 40)
                .background(AbastevoTheme.chromeControl, in: Circle())
                .frame(width: 48, height: 48)
                .contentShape(Rectangle())
        }
        .tint(.white)
        .accessibilityLabel(label)
        .accessibilityIdentifier(tag)
    }
}

// MARK: - Sheets

/// A short sheet: title, content that scrolls and its buttons at the bottom.
struct GameSheet<Content: View, Footer: View>: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    @ViewBuilder let content: () -> Content
    @ViewBuilder let footer: () -> Footer

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(title).font(.titleLarge).accessibilityAddTraits(.isHeader)
                .padding(.horizontal, 20).padding(.top, 24).padding(.bottom, 8)
            ScrollView {
                VStack(alignment: .leading, spacing: 0, content: content)
                    .frame(maxWidth: .infinity, alignment: .leading).padding(.horizontal, 20)
            }
            VStack(spacing: 8, content: footer).padding(.horizontal, 20).padding(.vertical, 16)
        }
        .foregroundStyle(AbastevoTheme.primary(scheme), AbastevoTheme.muted(scheme))
        .background(AbastevoTheme.cardBackground(scheme).ignoresSafeArea())
        .presentationDetents([.medium, .large])
        .presentationDragIndicator(.visible)
    }
}

private struct GameHelpSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    let lines: [String]

    var body: some View {
        GameSheet(title: GameText.plain("android.games_how_to")) {
            ForEach(lines.indices, id: \.self) { index in
                HStack(alignment: .top, spacing: 14) {
                    Text("\(index + 1)").font(.titleMedium).foregroundStyle(AbastevoTheme.onPrimary(scheme))
                        .frame(width: 32, height: 32).background(AbastevoTheme.primary(scheme), in: Circle())
                    Text(lines[index]).font(.bodyLarge).padding(.top, 3).frame(maxWidth: .infinity, alignment: .leading)
                }
                .padding(.vertical, 10)
                .accessibilityElement(children: .combine)
            }
        } footer: {
            Button(GameText.plain("android.games_ok")) { dismiss() }.buttonStyle(.abastevoWideFilled)
        }
    }
}

/// Options of every game, after the choices of the open one.
struct GameOptionsSheet<Choices: View>: View {
    @Environment(\.dismiss) private var dismiss
    @Binding var options: GameOptions
    @ViewBuilder let choices: () -> Choices

    var body: some View {
        GameSheet(title: GameText.plain("android.games_options")) {
            choices()
            option(GameText.plain("android.games_vibration"), GameText.plain("android.games_vibration_text"), $options.vibration)
            option(GameText.plain("android.games_less_motion"), GameText.plain("android.games_less_motion_text"), $options.lessMotion)
        } footer: {
            Button(GameText.plain("android.games_ok")) { dismiss() }.buttonStyle(.abastevoWideFilled)
        }
    }

    private func option(_ title: String, _ text: String, _ value: Binding<Bool>) -> some View {
        Toggle(isOn: value) {
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(.titleMedium)
                Text(text).font(.bodyMedium).foregroundStyle(.secondary)
            }
        }
        .frame(minHeight: 64)
    }
}

/// One choice out of a few, each with its own line: the level of Damas and the pace of Carga Certa.
struct GameOptionChoice<Value: Hashable>: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    let values: [Value]
    @Binding var selected: Value
    let label: (Value) -> String
    var text: (Value) -> String? = { _ in nil }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(title).font(.titleMedium).accessibilityAddTraits(.isHeader)
            ForEach(values, id: \.self) { value in
                let chosen = value == selected
                let shape = RoundedRectangle(cornerRadius: 14, style: .continuous)
                Button { selected = value } label: {
                    HStack {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(label(value)).font(.titleMedium)
                            if let text = text(value) { Text(text).font(.bodyMedium).foregroundStyle(.secondary) }
                        }
                        Spacer(minLength: 8)
                        if chosen { AbIcon("check") }
                    }
                    .padding(.horizontal, 16).padding(.vertical, 8).frame(maxWidth: .infinity, minHeight: 56)
                    .overlay { shape.strokeBorder(chosen ? AbastevoTheme.primary(scheme) : AbastevoTheme.outline(scheme), lineWidth: chosen ? 2 : 1) }
                    .contentShape(shape)
                }
                .buttonStyle(.plain)
                .accessibilityAddTraits(chosen ? .isSelected : [])
            }
        }
        .padding(.top, 8).padding(.bottom, 12)
    }
}

/// B-BR-GAME-04.
struct NewGameSheet: View {
    @State private var ready = false
    @Environment(\.dismiss) private var dismiss
    let onConfirm: () -> Void

    var body: some View {
        GameSheet(title: GameText.plain("android.games_new_title")) {
            Text(GameText.plain("android.games_new_text")).font(.bodyLarge)
        } footer: {
            Button(GameText.plain("android.games_new_confirm")) {
                guard ready else { return }
                ready = false
                dismiss()
                onConfirm()
            }
                .buttonStyle(.abastevoWideFilled).accessibilityIdentifier("game_new_confirm")
            Button(GameText.plain("android.games_new_cancel")) { if ready { dismiss() } }.buttonStyle(.abastevoWideOutlined)
        }
        .task {
            ready = false
            guard (try? await Task.sleep(for: .milliseconds(700))) != nil else { return }
            ready = true
        }
    }
}
