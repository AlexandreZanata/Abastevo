import AnpFuelCore
import SwiftUI
#if canImport(UIKit)
import UIKit
#endif

/// B-BR-GAME-10 and 11: the page of 2048. The twin of Android's `TilesScreen`.
struct TilesGameView: View {
    @Environment(\.accessibilityReduceMotion) private var reducesMotion
    let store: GameStore
    @Binding var options: GameOptions
    let onBack: () -> Void
    @State private var game: TilesGame
    @State private var hint: TilesMove?
    /// Stays true after an undo, so the same game does not celebrate 2048 twice.
    @State private var told: Bool
    /// When the last move started to be shown. Nil as soon as every plate is in its place.
    @State private var motion: Date?
    @State private var asksNew = false

    init(store: GameStore, options: Binding<GameOptions>, onBack: @escaping () -> Void) {
        self.store = store
        _options = options
        self.onBack = onBack
        let game = store.restore(.tiles, decode: TilesGame.decode) ?? Self.newGame()
        _game = State(initialValue: game)
        _told = State(initialValue: game.reached)
    }

    private static func newGame() -> TilesGame { .start(seed: .random(in: .min ... .max)) }

    var body: some View {
        GamePage(
            title: GameText.plain("android.game_tiles_title"), help: help, options: $options, score: score, actions: actions, onBack: onBack
        ) {
            EmptyView()
        } choices: {
            EmptyView()
        } table: {
            TilesTableView(game: game, hint: hint, motion: motion, onMove: play)
        } panel: {
            // The last plates get to their places before the result covers them.
            if game.isOver, motion == nil { result }
        }
        .sheet(isPresented: $asksNew) { NewGameSheet(onConfirm: startNew) }
        .task(id: motion) {
            guard let shown = motion, (try? await Task.sleep(for: .seconds(TilesPlates.seconds))) != nil, shown == motion else { return }
            motion = nil
        }
    }

    // MARK: - What happens

    private func act(_ next: TilesGame, moves: Bool = true) {
        if next.score > game.score { store.finish(.tiles, next.score) }
        GameBuzz.play(options, strong: next.reached && !told)
        told = next.isStarted && (told || next.reached)
        motion = moves && !options.lessMotion && !reducesMotion ? .now : nil
        game = next
        hint = nil
        store.save(.tiles, next)
    }

    private func play(_ move: TilesMove) {
        if let next = game.play(move) { act(next) }
    }

    private func startNew() { act(Self.newGame()) }

    // MARK: - The page

    private var help: [String] {
        [
            GameText.plain("android.game_tiles_help_1"), GameText.plain("android.game_tiles_help_2"),
            GameText.plain("android.game_tiles_help_3"), GameText.plain("android.game_tiles_help_4"),
        ]
    }

    private var score: [ScoreCell] {
        [
            ScoreCell(label: GameText.plain("android.games_points"), value: { GameText.number(game.score) }),
            ScoreCell(label: GameText.plain("android.games_record"), value: { GameText.number(max(store.record(.tiles), game.score)) }),
            ScoreCell(label: GameText.plain("android.games_moves"), value: { GameText.number(game.moves) }),
        ]
    }

    private var actions: [GameActionItem] {
        [
            GameActionItem(label: GameText.plain("android.games_undo"), icon: "undo", enabled: game.isStarted, tag: "game_undo") {
                if let before = game.undo() { act(before, moves: false) }
            },
            GameActionItem(label: GameText.plain("android.games_hint"), icon: "lightbulb", enabled: !game.isOver, tag: "game_hint") {
                hint = game.hint()
            },
            GameActionItem(label: GameText.plain("android.games_new"), icon: "refresh", tag: "game_new") {
                if game.isStarted, !game.isOver { asksNew = true } else { startNew() }
            },
        ]
    }

    private var result: some View {
        GameResult(
            title: GameText.plain("android.games_over"), text: GameText.format("android.game_tiles_result", GameText.number(game.score)),
            record: game.score == store.record(.tiles), onAgain: startNew, onBack: onBack
        )
    }
}

/// The whole table. A swipe on it is a move, also beside the tray.
private struct TilesTableView: View {
    let game: TilesGame
    let hint: TilesMove?
    let motion: Date?
    let onMove: (TilesMove) -> Void
    @FocusState private var hasKeys: Bool

    /// The approved page starts at the top and has this much air under its tray.
    private static let below: Float = 59
    private static let keys: [KeyEquivalent: TilesMove] = [.leftArrow: .left, .rightArrow: .right, .upArrow: .up, .downArrow: .down]

    var body: some View {
        GameTable(title: TilesTable.title, board: TilesTable.board, below: Self.below) { space in
            GameSprite(
                space, "2048_tray", 0, CGFloat(TilesTable.trayPictureY),
                CGFloat(GameTableFit.width), CGFloat(TilesTable.trayPictureHeight)
            )
            lettering(space)
            plates(space)
        }
        .background(GameLight((0, 0xD2422F), (0.45, 0xB52A1B), (1, 0x8D1C10)))
        #if canImport(UIKit)
        .overlay { TilesTouches(onMove: onMove).accessibilityHidden(true) }
        #endif
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("game_table")
        .focusable()
        .focused($hasKeys)
        .focusEffectDisabled()
        .onKeyPress(keys: Set(Self.keys.keys), phases: [.down, .repeat], action: press)
        .task(id: game.isOver) {
            if !game.isOver { hasKeys = true }
        }
        // One announcement for both, because a second one would cut the first. The end is told by its panel.
        .onChange(of: [line, words]) { before, now in
            guard !game.isOver else { return }
            let news = zip(before, now).filter { $0 != $1 }.map { $1 }
            AccessibilityNotification.Announcement(news.joined(separator: ". ")).post()
        }
    }

    @ViewBuilder private func lettering(_ space: GameSpace) -> some View {
        GameHeading(
            space: space, text: GameText.plain("android.game_tiles_heading"), y: CGFloat(TilesTable.letteringY),
            height: CGFloat(TilesTable.letteringHeight), size: CGFloat(TilesTable.letteringSize), edge: Color(hex: 0x5D0D05)
        )
        GameStatus(space: space, text: line, y: CGFloat(TilesTable.lineY), height: 22, size: CGFloat(TilesTable.lineSize))
    }

    private func plates(_ space: GameSpace) -> some View {
        let side = CGFloat(TilesTable.traySize)
        return TimelineView(.animation(paused: motion == nil)) { frame in
            TilesPlates(game: game, hint: hint, time: motion.map { frame.date.timeIntervalSince($0) / TilesPlates.seconds } ?? 1)
        }
        .accessibilityElement()
        .accessibilityLabel(words)
        .accessibilityActions {
            ForEach(TilesMove.allCases, id: \.self) { move in Button(move.text) { onMove(move) } }
        }
        .at(space, CGFloat(TilesTable.trayX), CGFloat(TilesTable.trayY), side, side)
    }

    private var line: String { hint?.text ?? game.status }

    private var words: String {
        let empty = GameText.plain("android.game_tiles_empty")
        let rows = (0..<4).map { row in
            let values = game.board[(4 * row)..<(4 * row + 4)].map { $0 == 0 ? empty : String($0) }
            return GameText.format("android.game_tiles_row", row + 1, values.joined(separator: ", "))
        }
        return GameText.format("android.game_tiles_board", rows.joined(separator: ". "))
    }

    private func press(_ press: KeyPress) -> KeyPress.Result {
        guard !game.isOver, let move = Self.keys[press.key] else { return .ignored }
        // A key that stays down plays once.
        if press.phase == .down { onMove(move) }
        return .handled
    }
}

#if canImport(UIKit)
/// One move for one movement of a finger, however far it goes. The way counts in points of the screen, not in units. A finger
/// that only rests, like the thumb that holds the phone, does not stop another one, as it would with a `DragGesture`. A move
/// uses up every finger that is down, so two that go together play once.
private struct TilesTouches: UIViewRepresentable {
    let onMove: (TilesMove) -> Void

    func makeUIView(context: Context) -> Pad {
        let pad = Pad()
        pad.isMultipleTouchEnabled = true
        return pad
    }

    func updateUIView(_ pad: Pad, context: Context) { pad.onMove = onMove }

    final class Pad: UIView {
        var onMove: (TilesMove) -> Void = { _ in }
        private var starts: [ObjectIdentifier: CGPoint] = [:]

        override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent?) {
            for touch in touches { starts[ObjectIdentifier(touch)] = touch.location(in: self) }
        }

        override func touchesMoved(_ touches: Set<UITouch>, with event: UIEvent?) { follow(touches) }

        override func touchesEnded(_ touches: Set<UITouch>, with event: UIEvent?) {
            follow(touches)
            forget(touches)
        }

        override func touchesCancelled(_ touches: Set<UITouch>, with event: UIEvent?) { forget(touches) }

        private func follow(_ touches: Set<UITouch>) {
            for touch in touches {
                guard let start = starts[ObjectIdentifier(touch)] else { continue }
                let now = touch.location(in: self)
                guard let move = TilesTable.swipe(Float(now.x - start.x), Float(now.y - start.y)) else { continue }
                starts = [:]
                onMove(move)
            }
        }

        private func forget(_ touches: Set<UITouch>) {
            for touch in touches { starts[ObjectIdentifier(touch)] = nil }
        }
    }
}
#endif

/// The plates and the arrow of the hint, on the place of the tray. `time` goes from 0 to 1 while the last move is shown:
/// the plates slide, then the joined ones pop and the new one grows.
private struct TilesPlates: View {
    static let seconds = 0.2
    /// The part of the motion in which the plates slide.
    private static let slide = 0.6
    /// How much a joined plate grows for a moment.
    private static let pop: CGFloat = 0.1
    /// Android's "fast out, slow in".
    private static let pace = UnitCurve.bezier(startControlPoint: UnitPoint(x: 0.4, y: 0), endControlPoint: UnitPoint(x: 0.2, y: 1))

    let game: TilesGame
    let hint: TilesMove?
    let time: Double

    var body: some View {
        Canvas { context, size in
            let u = size.width / CGFloat(TilesTable.traySize)
            let plates = shown
            var faces: [Int: TilesFace] = [:]
            for value in Set(plates.map(\.value)) { faces[value] = TilesFace(value, u, context) }
            for plate in plates { faces[plate.value]?.draw(plate, in: context) }
            if let hint { drawArrow(hint, u, context) }
        }
    }

    private var shown: [TilesPlate] {
        if time <= Self.slide {
            let way = CGFloat(Self.pace.value(at: max(time, 0) / Self.slide))
            return game.slides.map { slide in
                let from = place(slide.from)
                let to = place(slide.to)
                return TilesPlate(value: slide.value, x: from.x + (to.x - from.x) * way, y: from.y + (to.y - from.y) * way)
            }
        }
        let rest = CGFloat(min((time - Self.slide) / (1 - Self.slide), 1))
        let joined = Set(game.slides.filter(\.joined).map(\.to))
        return game.board.indices.filter { game.board[$0] != 0 }.map { cell in
            let middle = place(cell)
            var size: CGFloat = 1
            if game.entered.contains(cell) { size = rest } else if joined.contains(cell) { size += Self.pop * sin(.pi * rest) }
            return TilesPlate(value: game.board[cell], x: middle.x, y: middle.y, size: size)
        }
    }

    /// The middle of a plate in the tray.
    private func place(_ cell: Int) -> CGPoint {
        let half = TilesTable.plateSize / 2
        return CGPoint(
            x: CGFloat(TilesTable.plateX(cell) - TilesTable.trayX + half), y: CGFloat(TilesTable.plateY(cell) - TilesTable.trayY + half)
        )
    }

    /// Its head and its shaft stay in the bands between the numbers, whatever the direction.
    private func drawArrow(_ move: TilesMove, _ u: CGFloat, _ table: GraphicsContext) {
        var context = table
        let middle = CGFloat(TilesTable.traySize) / 2 * u
        context.translateBy(x: middle, y: middle)
        context.rotate(by: move.turn)
        context.scaleBy(x: u, y: u)
        context.stroke(Self.arrow, with: .color(GameColors.markEdge), style: StrokeStyle(lineWidth: 8, lineJoin: .round))
        context.stroke(Self.arrow, with: .color(GameColors.mark), style: StrokeStyle(lineWidth: 2, lineJoin: .round))
        context.fill(Self.arrow, with: .color(GameColors.mark))
    }

    /// To the right, in units around the middle of the tray.
    private static let arrow = Path { path in
        path.addLines([
            CGPoint(x: -108, y: -5), CGPoint(x: 72, y: -5), CGPoint(x: 72, y: -22), CGPoint(x: 112, y: 0),
            CGPoint(x: 72, y: 22), CGPoint(x: 72, y: 5), CGPoint(x: -108, y: 5),
        ])
        path.closeSubpath()
    }
}

/// One plate of a frame, in units of the tray.
private struct TilesPlate {
    let value: Int
    let x, y: CGFloat
    var size: CGFloat = 1
}

/// What a frame draws for every plate of one value.
private struct TilesFace {
    let value: Int
    let u: CGFloat
    let picture: GraphicsContext.ResolvedImage
    let number: GraphicsContext.ResolvedText

    init(_ value: Int, _ u: CGFloat, _ context: GraphicsContext) {
        self.value = value
        self.u = u
        // Above 2048 every plate has the black and gold of 2048, with a smaller number.
        picture = context.resolve(GameArt.image("2048_\(min(value, TilesGame.goal))"))
        let size = CGFloat(TilesTable.numberSize(value)) * u
        let text = Text(verbatim: "\(value)").font(.sign(size, italic: false)).kerning(-u)
        number = context.resolve(text.foregroundStyle(Self.ink(value)))
    }

    private static func ink(_ value: Int) -> Color {
        switch value {
        case 2, 4: return Color(hex: 0x7A2417)
        case 8, 16: return Color(hex: 0x3A1406)
        case 32: return Color(hex: 0x240B03)
        default: return Color(hex: 0xFFF4DA)
        }
    }

    func draw(_ plate: TilesPlate, in table: GraphicsContext) {
        var context = table
        context.translateBy(x: plate.x * u, y: plate.y * u)
        context.scaleBy(x: plate.size, y: plate.size)
        let side = CGFloat(TilesTable.plateSize) * u
        context.draw(picture, in: CGRect(x: -side / 2, y: -side / 2, width: side, height: side))
        // A light edge under the dark numbers, a soft shadow under the light ones.
        if value <= 32 {
            context.addFilter(.shadow(color: .white.opacity(0.53), radius: 0, y: u))
        } else {
            context.addFilter(.shadow(color: .black.opacity(0.4), radius: u, y: 2 * u))
        }
        context.draw(number, at: CGPoint(x: CGFloat(TilesTable.numberShift(value)) * u, y: -CGFloat(TilesTable.numberRise) * u))
    }
}

extension TilesGame {
    fileprivate var status: String {
        if isOver { return GameText.plain("android.game_tiles_status_over") }
        if reached { return GameText.plain("android.game_tiles_status_reached") }
        if largest == Self.goal / 2 { return GameText.plain("android.game_tiles_status_near") }
        if isStarted { return GameText.plain("android.game_tiles_status_middle") }
        return GameText.plain("android.game_tiles_status_start")
    }
}

extension TilesMove {
    fileprivate var text: String {
        switch self {
        case .left: return GameText.plain("android.game_tiles_left")
        case .right: return GameText.plain("android.game_tiles_right")
        case .up: return GameText.plain("android.game_tiles_up")
        case .down: return GameText.plain("android.game_tiles_down")
        }
    }

    /// From an arrow that points to the right.
    fileprivate var turn: Angle {
        switch self {
        case .left: return .degrees(180)
        case .right: return .zero
        case .up: return .degrees(270)
        case .down: return .degrees(90)
        }
    }
}
