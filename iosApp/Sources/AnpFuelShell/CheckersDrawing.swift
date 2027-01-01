import AnpFuelCore
import SwiftUI

/// The pieces and their marks at one moment. Everything here is in units of the table.
struct CheckersDrawing: View {
    let space: GameSpace
    let game: CheckersGame
    /// Where the pieces stand, also in the middle of a capture.
    let board: [CheckersPiece?]
    let choice: CheckersChoice?
    let slide: CheckersSlide?
    let time: Date

    var body: some View {
        Canvas { context, _ in
            context.scaleBy(x: space.u, y: space.u)
            context.translateBy(x: 0, y: -space.top)
            let pen = CheckersPen(context)
            drawBoard(pen)
            drawMarks(pen)
            drawWonCaps(pen)
        }
    }

    private var isPlayer: Bool { game.turn == .player }

    /// While a piece walks the board shows only that.
    private var marks: CheckersChoice? { slide == nil ? choice : nil }

    private func drawBoard(_ pen: CheckersPen) {
        if isPlayer, let last = game.lastMove { [last.from, last.to].forEach(pen.veil) }
        if let marks { pen.lines(lines(marks), from: marks.at) }
        for (square, piece) in board.enumerated() where square != slide?.squares.last {
            if let piece { pen.cap(piece, CheckersTable.center(square)) }
        }
        guard let slide else { return }
        let faded = slide.faded(at: time), place = slide.place(at: time)
        for (square, piece) in slide.taken { pen.cap(piece, CheckersTable.center(square), opacity: 1 - faded) }
        pen.cap(slide.piece, place)
        if let king = slide.became { pen.cap(king, place, opacity: faded) }
    }

    /// What the piece did and can do. The steps of a chosen piece have no line, only captures and the hint.
    private func lines(_ choice: CheckersChoice) -> [[Int]] {
        let done = choice.isHalfway ? [[choice.entry.from] + choice.entry.path] : []
        return done + choice.ways.filter { choice.isHint || !$0.taken.isEmpty }.map { [choice.at] + $0.line }
    }

    private func drawMarks(_ pen: CheckersPen) {
        // The hint speaks of the only green ring.
        if slide == nil, isPlayer, choice?.isHint != true, game.mustTake {
            for square in game.movable where square != choice?.entry.from { pen.ring(square, width: 1.6) }
        }
        guard let marks else { return }
        marks.ways.forEach { pen.target($0.target) }
        pen.ring(marks.at, width: 2.2)
        Set(marks.entry.taken + marks.ways.flatMap(\.taken)).forEach(pen.leaving)
    }

    /// The caps that the player won. New ones come when they left the board.
    private func drawWonCaps(_ pen: CheckersPen) {
        let won = game.won
        let new = slide?.taken.values.filter { $0.side == .phone }.count ?? 0
        let faded = slide?.faded(at: time) ?? 1
        let count = faded == 0 ? won - new : won
        let half = CGFloat(CheckersTable.wonCap) / 2
        for index in 0..<count {
            let left = CGFloat(CheckersTable.wonCapLeft(index, count: count))
            let middle = CGPoint(x: left + half, y: CGFloat(CheckersTable.wonCapsTop) + half)
            pen.cap(.phoneMan, middle, size: 2 * half, opacity: index < won - new ? 1 : faded)
        }
    }
}

extension CheckersGame {
    /// The caps of the phone that left the board, out of twelve.
    var won: Int { 12 - count(.phone) }
}

private struct CheckersPen {
    private static let light = Color(hex: 0xFFF3D6)
    /// From the middle of a square to the start of a line, on each axis.
    private static let gap: CGFloat = 12
    private static let radius = CGFloat(CheckersTable.pieceRing)

    private let context: GraphicsContext
    private let pictures: [CheckersPiece: GraphicsContext.ResolvedImage]

    init(_ context: GraphicsContext) {
        self.context = context
        let names: [CheckersPiece: String] = [.playerMan: "red", .playerKing: "red_king", .phoneMan: "cream", .phoneKing: "cream_king"]
        pictures = names.mapValues { context.resolve(GameArt.image("checkers_" + $0).interpolation(.high)) }
    }

    func cap(_ piece: CheckersPiece, _ middle: CGPoint, size: CGFloat = CGFloat(CheckersTable.cap), opacity: Double = 1) {
        guard let picture = pictures[piece] else { return }
        var context = context
        context.opacity = opacity
        context.draw(picture, in: CGRect(x: middle.x - size / 2, y: middle.y - size / 2, width: size, height: size))
    }

    /// A light veil on a square of the last move of the phone.
    func veil(_ square: Int) {
        let middle = CheckersTable.center(square), side = CGFloat(CheckersTable.cell)
        let place = CGRect(x: middle.x - side / 2, y: middle.y - side / 2, width: side, height: side)
        context.fill(Path(place), with: .color(Self.light.opacity(0.22)))
    }

    /// Lines under the pieces, to the edge of the last one or of its ring. Only a line that starts at `piece` has something
    /// to go around there.
    func lines(_ lines: [[Int]], from piece: Int) {
        let path = Path { path in
            for squares in lines {
                var points = squares.map(CheckersTable.center)
                let last = points.count - 1
                let end = near(points[last], points[last - 1])
                if squares[0] == piece { points[0] = near(points[0], points[1]) }
                points[last] = end
                path.addLines(points)
            }
        }
        context.stroke(path, with: .color(GameColors.markEdge.opacity(0.6)), style: StrokeStyle(lineWidth: 5.4, lineJoin: .round))
        context.stroke(path, with: .color(GameColors.mark), style: StrokeStyle(lineWidth: 3, lineJoin: .round))
    }

    private func near(_ point: CGPoint, _ next: CGPoint) -> CGPoint {
        CGPoint(x: point.x + (next.x > point.x ? Self.gap : -Self.gap), y: point.y + (next.y > point.y ? Self.gap : -Self.gap))
    }

    /// Around a piece: thick for the chosen one, thin for those that may capture now.
    func ring(_ square: Int, width: CGFloat) { ring(CheckersTable.center(square), Self.radius, width) }

    /// A square where the chosen piece can go.
    func target(_ square: Int) {
        let middle = CheckersTable.center(square), dot = CGFloat(CheckersTable.landingDot)
        let shade = circle(CGPoint(x: middle.x, y: middle.y + 1.2), dot + 1.2)
        context.fill(shade, with: .color(GameColors.markEdge.opacity(0.7)))
        context.fill(circle(middle, dot), with: .color(GameColors.mark))
        ring(middle, CGFloat(CheckersTable.landingRing), 2.4)
    }

    private func ring(_ middle: CGPoint, _ radius: CGFloat, _ width: CGFloat) {
        context.stroke(circle(middle, radius), with: .color(GameColors.markEdge.opacity(0.75)), lineWidth: width + 1.8)
        context.stroke(circle(middle, radius), with: .color(GameColors.mark), lineWidth: width)
    }

    /// A piece that leaves the board: a broken ring and a cross, so that it never looks like the ring of the own piece.
    func leaving(_ square: Int) {
        let middle = CheckersTable.center(square)
        let outline = circle(middle, Self.radius)
        context.stroke(outline, with: .color(GameColors.markEdge.opacity(0.75)), lineWidth: 4)
        context.stroke(outline, with: .color(Self.light), style: StrokeStyle(lineWidth: 2.2, dash: [6.6, 4.4]))
        let badge = CGPoint(x: middle.x + 13.6, y: middle.y - 13.6)
        context.fill(circle(badge, 8.5), with: .color(GameColors.ink))
        context.stroke(circle(badge, 8.5), with: .color(Self.light), lineWidth: 1.6)
        let cross = Path { path in
            for side: CGFloat in [-3.4, 3.4] {
                path.move(to: CGPoint(x: badge.x - side, y: badge.y - 3.4))
                path.addLine(to: CGPoint(x: badge.x + side, y: badge.y + 3.4))
            }
        }
        context.stroke(cross, with: .color(Self.light), style: StrokeStyle(lineWidth: 2.4, lineCap: .round))
    }

    private func circle(_ middle: CGPoint, _ radius: CGFloat) -> Path {
        Path(ellipseIn: CGRect(x: middle.x - radius, y: middle.y - radius, width: 2 * radius, height: 2 * radius))
    }
}
