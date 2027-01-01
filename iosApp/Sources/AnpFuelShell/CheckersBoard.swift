import AnpFuelCore
import SwiftUI
#if canImport(UIKit)
import UIKit
#endif

/// The approved table of Damas. `choice` is what the board shows, `line` what to do now, `news` what VoiceOver says before it
/// and `onTouch` a touch of a dark square.
struct CheckersBoard: View {
    private static let width = CGFloat(GameTableFit.width)

    let game: CheckersGame
    let choice: CheckersChoice?
    let line: String
    let news: String?
    let slide: CheckersSlide?
    let onTouch: (Int) -> Void

    var body: some View {
        let board = shownBoard
        let spoken = CheckersWords.spoken(game, board, choice, line: line, news: news)
        GameTable(title: CheckersTable.title, board: CheckersTable.board) { space in
            if space.showsTitle { CheckersLettering(space: space) }
            CheckersLine(space: space, text: line, spoken: spoken)
            GameSprite(space, "checkers_board", 0, CGFloat(CheckersTable.pictureTop), Self.width, CGFloat(CheckersTable.pictureHeight))
            TimelineView(.animation(paused: slide == nil)) { frame in
                CheckersDrawing(space: space, game: game, board: board, choice: choice, slide: slide, time: frame.date)
            }
            #if canImport(UIKit)
            .overlay { CheckersTouches { touch(space.units($0)) } }
            #endif
            .accessibilityHidden(true)
            CheckersSquares(space: space, game: game, board: board, choice: choice, onTouch: onTouch)
            GameStatus(space: space, text: wonText, y: CGFloat(CheckersTable.wonTop), height: 20, size: 16, color: CheckersLine.ink)
        }
        .background(GameLight((0, 0xFFC83D), (0.42, 0xF4B223), (1, 0xE0940F)))
        // The end is told by its panel.
        .onChange(of: spoken) { _, spoken in
            if !game.isOver { AccessibilityNotification.Announcement(spoken).post() }
        }
    }

    /// The piece of a capture that waits for a choice stands where it got to.
    private var shownBoard: [CheckersPiece?] {
        var board = game.board
        if let choice { board.swapAt(choice.entry.from, choice.at) }
        return board
    }

    private var wonText: String {
        let won = game.won
        if won == 0 { return GameText.plain("android.game_checkers_taken_none") }
        return String(localized: "android.game_checkers_taken", defaultValue: "You have won \(won) caps")
    }

    private func touch(_ place: CGPoint) {
        if let square = CheckersTable.squareAt(x: Float(place.x), y: Float(place.y)) { onTouch(square) }
    }
}

#if canImport(UIKit)
/// The place where a finger came down counts, also when it trembles before it leaves; one that goes off the table takes its
/// touch back. The hand that holds the phone may rest on the table: it does not stop the other fingers, as it would with a
/// `DragGesture`, and it does nothing itself once one of them has touched the table or a button.
private struct CheckersTouches: UIViewRepresentable {
    let onTouch: (CGPoint) -> Void

    func makeUIView(context: Context) -> Pad {
        let pad = Pad()
        pad.isMultipleTouchEnabled = true
        return pad
    }

    func updateUIView(_ pad: Pad, context: Context) {
        pad.onTouch = onTouch
        context.environment.gameHands.rest = { [weak pad] in pad?.rest() }
    }

    final class Pad: UIView {
        var onTouch: (CGPoint) -> Void = { _ in }
        /// In the order in which they came.
        private var fingers: [(id: ObjectIdentifier, place: CGPoint)] = []

        override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent?) {
            for touch in touches { fingers.append((ObjectIdentifier(touch), touch.location(in: self))) }
        }

        override func touchesMoved(_ touches: Set<UITouch>, with event: UIEvent?) {
            forget(touches.filter { !bounds.contains($0.location(in: self)) })
        }

        override func touchesEnded(_ touches: Set<UITouch>, with event: UIEvent?) {
            touchesMoved(touches, with: event)
            for touch in touches {
                guard let index = fingers.firstIndex(where: { $0.id == ObjectIdentifier(touch) }) else { continue }
                let place = fingers[index].place
                fingers.removeFirst(index + 1)
                onTouch(place)
            }
        }

        override func touchesCancelled(_ touches: Set<UITouch>, with event: UIEvent?) { forget(touches) }

        func rest() { fingers = [] }

        private func forget(_ touches: Set<UITouch>) {
            fingers.removeAll { finger in touches.contains { ObjectIdentifier($0) == finger.id } }
        }
    }
}
#endif

/// What to do now: one line, or two of about the same length.
private struct CheckersLine: View {
    static let ink = Color(hex: 0x2A1204)
    /// SwiftUI sets the lines of this font 28.5 units apart, not the 24 of the approved page, and cannot bring them closer.
    /// From this top the letters of the first line stand where they should.
    private static let top = CGFloat(CheckersTable.lineTop) - 2.2
    private static let widths = Array(stride(from: CGFloat(220), to: 388, by: 12))

    let space: GameSpace
    let text: String
    let spoken: String

    var body: some View {
        ViewThatFits(in: .horizontal) {
            words.lineLimit(1)
            ViewThatFits(in: .vertical) {
                ForEach(Self.widths, id: \.self) { words.frame(width: $0 * space.u) }
                words.lineLimit(2).minimumScaleFactor(0.5)
            }
        }
        .frame(maxHeight: .infinity, alignment: .top)
        .accessibilityElement()
        .accessibilityLabel(spoken)
        // High enough for two lines and too low for three.
        .at(space, 12, Self.top, CGFloat(GameTableFit.width) - 24, 60)
        .allowsHitTesting(false)
    }

    private var words: some View {
        Text(text).font(.custom("SourceSans3ExtraLight-Bold", fixedSize: 20 * space.u))
            .foregroundStyle(Self.ink).multilineTextAlignment(.center)
    }
}

/// Red letters with a cream edge and a dark side below, as on the approved page.
private struct CheckersLettering: View {
    private static let height: CGFloat = 72
    private static let endless = CGSize(width: CGFloat.infinity, height: .infinity)

    let space: GameSpace

    var body: some View {
        let text = GameText.plain("android.game_checkers_heading")
        let bottom = CGFloat(CheckersTable.titleBaseline) + 16
        Canvas { context, size in
            let u = space.u
            let baseline = CGPoint(x: size.width / 2, y: size.height - 16 * u)
            let letters = fitted(text, size.width - 24 * u, context)
            draw(letters, Color(hex: 0x5D0D05), at: CGPoint(x: baseline.x, y: baseline.y + 2 * u), edge: 2.3 * u, context)
            draw(letters, Color(hex: 0xFFF3D6), at: baseline, edge: 1.8 * u, context)
            draw(letters, Color(hex: 0xB3261A), at: baseline, edge: 0, context)
        }
        .accessibilityElement()
        .accessibilityLabel(text)
        .accessibilityAddTraits(.isHeader)
        .at(space, 0, bottom - Self.height, CGFloat(GameTableFit.width), Self.height)
        .allowsHitTesting(false)
    }

    private func fitted(_ text: String, _ room: CGFloat, _ context: GraphicsContext) -> Text {
        let size = 33 * space.u
        let letters = Text(text).tracking(-0.2 * space.u)
        let whole = context.resolve(letters.font(.sign(size))).measure(in: Self.endless).width
        return letters.font(.sign(size * min(1, room / max(whole, 1))))
    }

    /// SwiftUI has no edge around letters. Copies all around them, `edge` away, make the same one.
    private func draw(_ text: Text, _ color: Color, at baseline: CGPoint, edge: CGFloat, _ context: GraphicsContext) {
        let letters = context.resolve(text.foregroundStyle(color))
        let top = baseline.y - letters.firstBaseline(in: Self.endless)
        for step in 0..<(edge > 0 ? 16 : 1) {
            let angle = CGFloat(step) * .pi / 8
            context.draw(letters, at: CGPoint(x: baseline.x + edge * cos(angle), y: top + edge * sin(angle)), anchor: .top)
        }
    }
}
