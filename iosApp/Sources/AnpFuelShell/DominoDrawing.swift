import AnpFuelCore
import SwiftUI

/// Draws the pieces of the table, in units of the table.
struct DominoPen {
    /// The room around a tile in its pictures, the size of a pip and its distance from the middle, for a half tile of 1.
    private static let room: CGFloat = 0.42
    private static let pip: CGFloat = 0.3
    private static let spread: CGFloat = 0.262
    /// One unit of the table for a half tile of 1: the green edge was drawn for the hand of six tiles.
    private static let unit: CGFloat = 1 / 54

    /// In points of the screen, for the numbers.
    private let screen: GraphicsContext
    private let table: GraphicsContext
    private let u: CGFloat
    private let upright, lying, back, uprightShadow, lyingShadow, dot: GraphicsContext.ResolvedImage

    /// `corner` is the unit of the table at the top left of the drawing.
    init(_ context: GraphicsContext, _ u: CGFloat, corner: CGPoint = .zero) {
        self.u = u
        var screen = context
        screen.translateBy(x: -corner.x * u, y: -corner.y * u)
        self.screen = screen
        var table = screen
        table.scaleBy(x: u, y: u)
        self.table = table
        let picture = { (name: String) in context.resolve(GameArt.image("domino_" + name).interpolation(.high)) }
        upright = picture("tile_v")
        lying = picture("tile_h")
        back = picture("back")
        uprightShadow = picture("shadow_v")
        lyingShadow = picture("shadow_h")
        dot = picture("pip")
    }

    // MARK: - Tiles

    /// Where the pips of the numbers 0 to 6 stand on an upright half.
    private static let pips: [[CGPoint]] = {
        let middle = [CGPoint.zero]
        let slope = [CGPoint(x: -spread, y: -spread), CGPoint(x: spread, y: spread)]
        let corners = slope + [CGPoint(x: spread, y: -spread), CGPoint(x: -spread, y: spread)]
        let sides = [CGPoint(x: -spread, y: 0), CGPoint(x: spread, y: 0)]
        return [[], middle, slope, slope + middle, corners, corners + middle, corners + sides]
    }()

    /// Real ivory never has one tone: five of them, as on the approved page.
    private static let tones: [ColorMatrix] = (-2...2).map { step in
        var matrix = ColorMatrix()
        let tone = 1 + Float(step) * 0.012
        (matrix.r1, matrix.g2, matrix.b3) = (tone, tone, tone)
        return matrix
    }

    /// Around the middle of the tile, where half a tile is 1, turned as far as the tile still is on its way.
    private func around(_ figure: DominoFigure, _ pose: DominoPose) -> GraphicsContext {
        var context = table
        context.translateBy(x: pose.x, y: pose.y)
        context.scaleBy(x: pose.half, y: pose.half)
        context.rotate(by: .degrees(pose.angle - figure.rest.angle))
        return context
    }

    private static func shape(_ figure: DominoFigure) -> CGRect {
        figure.isUpright ? CGRect(x: -0.5, y: -1, width: 1, height: 2) : CGRect(x: -1, y: -0.5, width: 2, height: 1)
    }

    private static func frame(_ figure: DominoFigure) -> CGRect { shape(figure).insetBy(dx: -room, dy: -room) }

    /// Twice, because dark wood swallows a single shadow.
    func shadow(_ figure: DominoFigure, _ pose: DominoPose) {
        var context = around(figure, pose)
        let picture = figure.isUpright ? uprightShadow : lyingShadow
        let frame = Self.frame(figure)
        context.draw(picture, in: frame)
        context.opacity = 0.75
        context.draw(picture, in: frame.offsetBy(dx: 0.05, dy: 0.07))
    }

    func tile(_ figure: DominoFigure, _ pose: DominoPose) {
        let context = around(figure, pose)
        let frame = Self.frame(figure)
        guard !figure.isClosed else { return context.draw(back, in: frame) }
        var ivory = context
        ivory.addFilter(.colorMatrix(Self.tones[(figure.first * 7 + figure.second * 13) % 5]))
        ivory.draw(figure.isUpright ? upright : lying, in: frame)
        for (number, along) in [(figure.first, CGFloat(-0.5)), (figure.second, CGFloat(0.5))] {
            for pip in Self.pips[number] {
                let middle = figure.isUpright ? CGPoint(x: pip.x, y: along + pip.y) : CGPoint(x: along - pip.y, y: pip.x)
                let corner = CGPoint(x: middle.x - Self.pip / 2, y: middle.y - Self.pip / 2)
                context.draw(dot, in: CGRect(origin: corner, size: CGSize(width: Self.pip, height: Self.pip)))
            }
        }
    }

    /// The green edge of a tile that can be played now.
    func edge(_ figure: DominoFigure, _ pose: DominoPose) {
        Self.glow(Self.shape(figure), radius: 10 * Self.unit, line: 3.5 * Self.unit, unit: Self.unit, in: around(figure, pose))
    }

    /// The softer mark of the tile that the phone put last.
    func lastMark(_ figure: DominoFigure, _ pose: DominoPose) {
        let line: CGFloat = 0.055
        let shape = Self.shape(figure).insetBy(dx: line / 2, dy: line / 2)
        around(figure, pose).stroke(Self.rounded(shape, 0.15), with: .color(GameColors.mark), lineWidth: line)
    }

    private static func rounded(_ box: CGRect, _ radius: CGFloat) -> Path {
        Path(roundedRect: box, cornerRadius: radius, style: .circular)
    }

    /// A line around a box and a light that is gone 16 units farther.
    private static func glow(_ box: CGRect, radius: CGFloat, line: CGFloat, unit: CGFloat, in context: GraphicsContext) {
        let edge = { (distance: CGFloat, width: CGFloat, alpha: Double) in
            let path = rounded(box.insetBy(dx: -distance, dy: -distance), radius + distance)
            context.stroke(path, with: .color(GameColors.mark.opacity(alpha)), lineWidth: width)
        }
        for ring in 0..<16 {
            let left = 1 - Double(ring) / 16
            edge(line + (CGFloat(ring) + 0.5) * unit, unit, 0.17 * left * left)
        }
        edge(line / 2, line, 1)
    }

    // MARK: - Free places

    /// A free place at an open end; `isLit` when the chosen tile goes there.
    func place(_ box: CGRect, number: Int?, isLit: Bool, opacity: CGFloat) {
        var context = table
        context.opacity = Double(opacity)
        let ground = isLit ? Color(hex: 0x146C3A).opacity(0.94) : Color(hex: 0x0C2A18).opacity(0.8)
        context.fill(Self.rounded(box, 8), with: .color(ground))
        if isLit { Self.glow(box, radius: 8, line: 3.5, unit: 1, in: context) } else { Self.dashes(box, in: context) }
        guard let number else { return }
        let text = Text(verbatim: "\(number)").font(.sign(28 * u, italic: false))
        var words = screen
        words.opacity = Double(opacity)
        // The numbers of this font stand below the middle of their line.
        let middle = CGPoint(x: box.midX * u, y: (box.midY - 3.5) * u)
        words.draw(text.foregroundStyle(isLit ? GameColors.cream : GameColors.mark), at: middle)
    }

    /// Whole dashes only, all around.
    private static func dashes(_ box: CGRect, in context: GraphicsContext) {
        let line: CGFloat = 2.5
        let radius = 8 - line / 2
        let inner = box.insetBy(dx: line / 2, dy: line / 2)
        let length = 2 * (inner.width + inner.height) - (8 - 2 * CGFloat.pi) * radius
        let dash = length / (length / 10.2).rounded()
        let style = StrokeStyle(lineWidth: line, dash: [dash * 0.6, dash * 0.4])
        context.stroke(rounded(inner, radius), with: .color(GameColors.mark), style: style)
    }
}

/// The wood of the table, as large as the table itself, also where the screen is wider.
struct DominoWood: View {
    /// Of the picture, in units of the table.
    private static let size = CGSize(width: 412, height: 626)

    var body: some View {
        Canvas(opaque: true) { context, room in
            let fit = GameTableFit(
                width: Float(room.width), height: Float(room.height), title: DominoTable.title, board: DominoTable.board
            )
            let u = max(CGFloat(fit.scale), 0.01)
            let board = CGSize(width: Self.size.width * u, height: Self.size.height * u)
            let wood = context.resolve(GameArt.image("domino_wood"))
            for row in 0...Int(room.height / board.height) {
                for column in 0...Int(room.width / board.width) {
                    var place = context
                    // Every other row stands on its head, so that the lines of the wood meet.
                    place.translateBy(x: CGFloat(column) * board.width, y: CGFloat(row + row % 2) * board.height)
                    if row % 2 == 1 { place.scaleBy(x: 1, y: -1) }
                    // A little larger, or a thin gap would show between two boards.
                    place.draw(wood, in: CGRect(x: 0, y: 0, width: board.width + 0.5, height: board.height + 0.5))
                }
            }
        }
        .accessibilityHidden(true)
    }
}
