import AnpFuelCore
import SwiftUI

/// The whole table of Carga Certa. The truck is one picture, the load is drawn over it and the sign opens the options.
struct CargoTruck: View {
    let game: CargoGame
    let closing: CargoClosing?
    let moves: Bool
    let playing: Bool
    let onAction: (CargoAction) -> Void
    let onPace: () -> Void
    @FocusState private var hasKeys: Bool

    private static let keys: [KeyEquivalent: CargoAction] = [.leftArrow: .left, .rightArrow: .right, .upArrow: .turn, .downArrow: .drop]

    var body: some View {
        GameTable(title: CargoTable.title, board: CargoTable.board) { space in
            GameSprite(space, "cargo_truck", 0, 0, CGFloat(GameTableFit.width), CGFloat(CargoTable.board))
            field(space)
            CargoLettering(space: space)
            CargoPaceSign(space: space, pace: game.pace, action: onPace)
        }
        .background(GameLight((0, 0x2A6BA2), (0.48, 0x17456F), (1, 0x0C2B49)))
        .onChange(of: playing, initial: true) { _, playing in
            if playing { hasKeys = true }
        }
        // Says the piece when it enters, moves or turns, and not at each fall: the words stay the same. The end is told by its panel.
        .onChange(of: game.pieceWords) { _, words in
            if !game.isOver { AccessibilityNotification.Announcement(words).post() }
        }
    }

    /// Leave the sides of the truck free for the hand holding the phone.
    private func field(_ space: GameSpace) -> some View {
        CargoLoad(space: space, game: game, closing: closing, moves: moves)
            #if canImport(UIKit)
            .overlay(alignment: .topLeading) {
                if playing {
                    GameTouches<CargoTouch>(
                        unit: space.u, begin: { _, time in CargoTouch(time: time) }, move: follow,
                        lift: { finger, step in if finger.isTap, !finger.rests || finger.isQuick(at: step.time) { onAction(.turn) } },
                        stays: { finger in
                            finger.rests = true
                            return true
                        }
                    )
                    .at(space, CGFloat(CargoTable.tail.x), 0, CGFloat(CargoTable.tail.width), CGFloat(CargoTable.board))
                    .accessibilityHidden(true)
                }
            }
            #endif
            .accessibilityElement()
            .accessibilityLabel(game.fieldWords)
            .accessibilityAction { onAction(.turn) }
            .accessibilityIdentifier("cargo_field")
            .focusable()
            .focused($hasKeys)
            .focusEffectDisabled()
            .onKeyPress(keys: Set(Self.keys.keys), phases: [.down, .repeat], action: press)
    }

    private func press(_ press: KeyPress) -> KeyPress.Result {
        guard playing, let action = Self.keys[press.key] else { return .ignored }
        // A key that stays down moves the piece on, but turns and drops only once.
        if press.phase == .down || action == .left || action == .right { onAction(action) }
        return .handled
    }

    #if canImport(UIKit)
    /// A finger that goes sideways takes the piece along, one that goes down quickly drops it.
    private func follow(_ finger: inout CargoTouch, _ step: GameTouch) -> GameTouchMove {
        let across = step.way.width
        let down = step.way.height
        if hypot(across, down) > CargoTouch.tap { finger.isTap = false }
        while abs(across - finger.way) >= CargoTouch.column {
            let left = across < finger.way
            onAction(left ? .left : .right)
            finger.way += left ? -CargoTouch.column : CargoTouch.column
        }
        if finger.isQuick(at: step.time), finger.way == 0, down >= CargoTouch.swipe, down > 2 * abs(across) {
            onAction(.drop)
            return .played
        }
        return step.dragging || finger.way != 0 ? .dragging : .waiting
    }
    #endif
}

extension CargoGame {
    var pieceWords: String {
        let columns = cells.map { $0.column + 1 }
        return GameText.format("android.game_cargo_piece", piece.label, columns.min() ?? 1, columns.max() ?? 1, turn + 1)
    }

    var fieldWords: String {
        GameText.format("android.game_cargo_field", pieceWords, heights.map(String.init).joined(separator: ", "))
    }
}

/// One finger from its first touch, in units of the table.
private struct CargoTouch {
    static let column = CGFloat(CargoTable.cell)
    /// Less than this is a tap, however long it takes: tired hands shake.
    static let tap = column / 2
    /// Down this far in this time is a drop. A slower finger does nothing.
    static let swipe = column * 2
    /// A finger is quick up to this time.
    static let quick = 0.4

    let time: TimeInterval
    /// The way that already became steps of the piece.
    var way: CGFloat = 0
    var isTap = true
    /// A button was used since it came. Then only a quick tap still turns the piece, because both hands may play at the
    /// same time.
    var rests = false

    func isQuick(at now: TimeInterval) -> Bool { now - time <= Self.quick }
}

/// It stays on a short screen too, because the whole truck does.
private struct CargoLettering: View {
    private static let size: CGFloat = 32
    let space: GameSpace

    var body: some View {
        let box = CargoTable.lettering.rect
        letters.foregroundStyle(Color(hex: 0x061F36)).shadow(color: .black.opacity(0.53), radius: 3 * space.u, y: space.u)
            .line(space, box.minX, box.minY + 2, box.width, box.height, size: Self.size).accessibilityHidden(true)
        letters.foregroundStyle(GameColors.cream)
            .line(space, box.minX, box.minY, box.width, box.height, size: Self.size).accessibilityAddTraits(.isHeader)
    }

    private var letters: some View {
        Text(GameText.plain("android.game_cargo_heading")).font(.sign(Self.size * space.u)).tracking(-0.4 * space.u)
    }
}

private struct CargoPaceSign: View {
    let space: GameSpace
    let pace: CargoPace
    let action: () -> Void

    var body: some View {
        let box = CargoTable.signTouch.rect
        Button(action: action) {
            sign.frame(width: box.width * space.u, height: box.height * space.u).contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityHint(GameText.plain("android.games_options"))
        .accessibilityIdentifier("cargo_pace")
        .at(space, box.minX, box.minY, box.width, box.height)
    }

    private var sign: some View {
        let paper = LinearGradient(colors: [Color(hex: 0xFFF6DF), Color(hex: 0xECD9AB)], startPoint: .top, endPoint: .bottom)
        return HStack(spacing: 7 * space.u) {
            CargoGauge(pace: pace).frame(width: 22 * space.u, height: 22 * space.u)
            Text(pace.sign).font(.custom("ManropeExtraLight-ExtraBold", fixedSize: 17 * space.u))
                .foregroundStyle(GameColors.ink).lineLimit(1).minimumScaleFactor(0.5)
        }
        .padding(.leading, 10 * space.u).padding(.trailing, 14 * space.u)
        .frame(height: CGFloat(CargoTable.signHeight) * space.u)
        .background(paper, in: RoundedRectangle(cornerRadius: 9 * space.u, style: .circular))
        .background { ring(GameColors.ink, 2) }
        .background { ring(GameColors.yellow, 4).shadow(color: .black.opacity(0.4), radius: 3 * space.u, y: 4 * space.u) }
    }

    private func ring(_ color: Color, _ out: CGFloat) -> some View {
        RoundedRectangle(cornerRadius: (9 + out) * space.u, style: .circular).fill(color).padding(-out * space.u)
    }
}

/// The needle stands at the left for the calm pace, at the top for the normal one and at the right for the fast one.
private struct CargoGauge: View {
    let pace: CargoPace

    var body: some View {
        Canvas { context, size in
            context.scaleBy(x: size.width / 24, y: size.height / 24)
            let round = StrokeStyle(lineWidth: 2.6, lineCap: .round)
            let scale = Path { path in
                path.addArc(
                    center: CGPoint(x: 12, y: 13.25), radius: 9.5, startAngle: .degrees(153.5), endAngle: .degrees(386.5), clockwise: false
                )
            }
            context.stroke(scale, with: .color(GameColors.ink), style: round)
            context.translateBy(x: 12, y: 15.5)
            context.rotate(by: pace.needle)
            let needle = Path { path in
                path.move(to: .zero)
                path.addLine(to: CGPoint(x: -5.4, y: -4.9))
            }
            context.stroke(needle, with: .color(Color(hex: 0xC7301E)), style: StrokeStyle(lineWidth: 2.8, lineCap: .round))
            context.fill(Path(ellipseIn: CGRect(x: -2.5, y: -2.5, width: 5, height: 5)), with: .color(GameColors.ink))
        }
        .accessibilityHidden(true)
    }
}

extension CargoPace {
    fileprivate var needle: Angle {
        switch self {
        case .calm: return .zero
        case .normal: return .degrees(48)
        case .fast: return .degrees(96)
        }
    }

    fileprivate var sign: String {
        switch self {
        case .calm: return GameText.plain("android.game_cargo_sign_calm")
        case .normal: return GameText.plain("android.game_cargo_sign_normal")
        case .fast: return GameText.plain("android.game_cargo_sign_fast")
        }
    }
}
