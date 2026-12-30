import AnpFuelCore
import SwiftUI

/// The field with its full rows, while a light passes over them. The game itself is already ahead.
struct CargoClosing {
    let grid: [CargoPiece?]
    let rows: [Int]
    /// Pieces in the truck after it, so that each closing has its own number.
    let placed: Int

    init(from before: CargoGame, to after: CargoGame) {
        var full = before.grid
        for cell in before.cells { full[cell.row * CargoGame.columnCount + cell.column] = before.piece }
        (grid, rows, placed) = (full, after.lastClosed, after.placed)
    }
}

extension CargoPoint {
    var point: CGPoint { CGPoint(x: CGFloat(x), y: CGFloat(y)) }
}

extension CargoBox {
    var rect: CGRect { CGRect(x: CGFloat(x), y: CGFloat(y), width: CGFloat(width), height: CGFloat(height)) }
}

extension CargoPiece {
    private static let pictures = ["i3", "l3", "i4", "o4", "l4", "j4", "t4", "s4", "z4"]

    fileprivate var crate: Image { GameArt.image("cargo_" + Self.pictures[rawValue]) }

    var label: String {
        switch self {
        case .i3: return GameText.plain("android.game_cargo_i3")
        case .l3: return GameText.plain("android.game_cargo_l3")
        case .i4: return GameText.plain("android.game_cargo_i4")
        case .o4: return GameText.plain("android.game_cargo_o4")
        case .l4: return GameText.plain("android.game_cargo_l4")
        case .j4: return GameText.plain("android.game_cargo_j4")
        case .t4: return GameText.plain("android.game_cargo_t4")
        case .s4: return GameText.plain("android.game_cargo_s4")
        case .z4: return GameText.plain("android.game_cargo_z4")
        }
    }
}

/// Everything that moves on the truck, clipped to the field down to the board behind the cab.
struct CargoLoad: View {
    @Environment(\.pixelLength) private var pixel
    let space: GameSpace
    let game: CargoGame
    let closing: CargoClosing?
    let moves: Bool

    var body: some View {
        let pen = CargoPen(u: space.u, pixel: pixel)
        ZStack(alignment: .topLeading) {
            // While the light passes, the landing place belongs to a field that is not on the screen yet.
            CargoCrates(pen: pen, grid: closing?.grid ?? game.grid, falling: closing == nil && !game.isOver ? game : nil)
            if let closing { CargoLight(space: space, rows: closing.rows).id(closing.placed) }
            // A new piece is a new view: it stands at its place at once, and only its own way glides.
            if !game.isOver { CargoFalling(pen: pen, game: game, moves: moves).id("\(game.seed) \(game.placed)") }
        }
        .clipShape(room)
    }

    private var room: Path {
        let field = CargoTable.field.rect
        let shown = CGRect(x: field.minX, y: field.minY, width: field.width, height: CargoTable.head.rect.minY - field.minY)
        return Path(shown).applying(CGAffineTransform(scaleX: space.u, y: space.u))
    }
}

/// The light of the lanes, the load and the landing place. They change only with the game.
private struct CargoCrates: View {
    let pen: CargoPen
    let grid: [CargoPiece?]
    /// The game whose lanes and landing place are shown.
    let falling: CargoGame?

    var body: some View {
        Canvas { context, _ in
            if let falling { drawLanes(CargoTable.lanes(falling), context) }
            let load = grid.indices.filter { grid[$0] != nil }.map { CargoCell(row: $0 / CargoGame.columnCount, column: $0 % CargoGame.columnCount) }
            pen.shadow(of: load, .load, in: context)
            let crates = CargoPiece.allCases.map { context.resolve($0.crate) }
            for cell in load {
                guard let piece = grid[cell.row * CargoGame.columnCount + cell.column] else { continue }
                context.draw(crates[piece.rawValue], in: pen.box(cell))
            }
            if let falling { drawOutline(CargoTable.outline(falling.landingCells), context) }
        }
    }

    private func drawLanes(_ lanes: [CargoBox], _ table: GraphicsContext) {
        var context = table
        context.scaleBy(x: pen.u, y: pen.u)
        let amber = Color(hex: 0xFFA63A)
        let light = Gradient(colors: [amber.opacity(0), amber.opacity(0.21)])
        for lane in lanes.map(\.rect) {
            let end = CGPoint(x: lane.minX, y: lane.maxY)
            context.fill(Path(lane), with: .linearGradient(light, startPoint: lane.origin, endPoint: end))
        }
    }

    private func drawOutline(_ corners: [CargoCorner], _ table: GraphicsContext) {
        var context = table
        context.scaleBy(x: pen.u, y: pen.u)
        var line = Path()
        for (index, corner) in corners.enumerated() {
            if index == 0 { line.move(to: corner.from.point) } else { line.addLine(to: corner.from.point) }
            line.addQuadCurve(to: corner.to.point, control: corner.corner.point)
        }
        line.closeSubpath()
        context.fill(line, with: .color(Color(hex: 0xFFA63A).opacity(0.32)))
        context.stroke(line, with: .color(Color(hex: 0x1A0E06).opacity(0.75)), lineWidth: 6)
        context.stroke(line, with: .color(Color(hex: 0xFFF1C9)), lineWidth: 3)
    }
}

/// Passes from left to right over the rows that leave.
struct CargoLight: View {
    static let seconds = 0.22
    let space: GameSpace
    let rows: [Int]
    @State private var hasPassed = false

    var body: some View {
        let field = CargoTable.field.rect
        let color = Color(hex: 0xFFF6DF)
        ZStack(alignment: .topLeading) {
            ForEach(rows, id: \.self) { row in
                LinearGradient(colors: [color.opacity(0), color.opacity(0.9), color.opacity(0)], startPoint: .leading, endPoint: .trailing)
                    .at(space, field.minX, CGFloat(CargoTable.place(CargoCell(row: row, column: 0)).y), field.width, CGFloat(CargoTable.cell))
            }
        }
        .offset(x: (hasPassed ? 1 : -1) * field.width * space.u)
        .onAppear {
            withAnimation(.timingCurve(0.4, 0, 0.2, 1, duration: Self.seconds)) { hasPassed = true }
        }
    }
}

/// The piece in the air. Its picture stays the same while it glides to its true place.
private struct CargoFalling: View {
    let pen: CargoPen
    let game: CargoGame
    let moves: Bool

    /// Room around the crates for the soft edge of the shadow.
    private static let margin: CGFloat = 36

    var body: some View {
        let place = CargoCell(row: game.row, column: game.column)
        let margin = pen.edge(Self.margin)
        let corner = pen.box(place).offsetBy(dx: -margin, dy: -margin).origin
        let side = pen.edge(4 * CGFloat(CargoTable.cell) + 2 * Self.margin)
        Canvas { context, _ in
            context.translateBy(x: -corner.x, y: -corner.y)
            pen.shadow(of: game.cells, .far, in: context)
            pen.shadow(of: game.cells, .near, in: context)
            let crate = context.resolve(game.piece.crate)
            for cell in game.cells { context.draw(crate, in: pen.box(cell)) }
        }
        .frame(width: side, height: side)
        .offset(x: corner.x, y: corner.y)
        .animation(moves ? .timingCurve(0.4, 0, 0.2, 1, duration: 0.13) : nil, value: place)
    }
}

private struct CargoCast {
    let right, down, blur: CGFloat
    let strength: Double

    static let load = CargoCast(right: 3, down: 5, blur: 4, strength: 0.75)
    static let far = CargoCast(right: 9, down: 15, blur: 7, strength: 0.7)
    static let near = CargoCast(right: 2, down: 3, blur: 2, strength: 0.5)
}

/// From units of the table to points. The edges stand on whole pixels, so that neighbours never show a line between them.
private struct CargoPen {
    let u: CGFloat
    let pixel: CGFloat

    func edge(_ units: CGFloat) -> CGFloat { (units * u / pixel).rounded() * pixel }

    func box(_ place: CGPoint, side: CGFloat) -> CGRect {
        let left = edge(place.x), top = edge(place.y)
        return CGRect(x: left, y: top, width: edge(place.x + side) - left, height: edge(place.y + side) - top)
    }

    func box(_ cell: CargoCell) -> CGRect { box(CargoTable.place(cell).point, side: CGFloat(CargoTable.cell)) }

    /// The soft shadow of all the `cells` together.
    func shadow(of cells: [CargoCell], _ cast: CargoCast, in table: GraphicsContext) {
        var context = table
        context.addFilter(.blur(radius: cast.blur * u))
        let side = CGFloat(CargoTable.cell) - 1
        var shape = Path()
        for place in cells.map({ CargoTable.place($0).point }) {
            let crate = CGRect(x: place.x + cast.right, y: place.y + cast.down, width: side, height: side)
            shape.addRoundedRect(in: crate, cornerSize: CGSize(width: 4, height: 4), style: .circular)
        }
        context.fill(shape.applying(CGAffineTransform(scaleX: u, y: u)), with: .color(.black.opacity(cast.strength)))
    }
}

/// The next piece at the right of its number cell, over the room of the `label`. Its crates get smaller only when they
/// would cover that word: they stand beside it or below it, wherever they stay larger.
struct CargoNext: View {
    @Environment(\.pixelLength) private var pixel
    let piece: CargoPiece
    let label: String

    /// What the number cell leaves between its word and this view.
    private static let gap: CGFloat = 12

    var body: some View {
        let widest = CGFloat(CargoTable.nextWidth)
        GeometryReader { room in
            Canvas { context, size in draw(context, size, beside: room.size.width) }
                .frame(width: widest).offset(x: room.size.width - widest)
        }
        .accessibilityElement()
        .accessibilityLabel(piece.label)
        // It takes only what the word leaves.
        .layoutPriority(-1)
    }

    private func draw(_ context: GraphicsContext, _ size: CGSize, beside room: CGFloat) {
        let word = context.resolve(Text(label).font(.display(13, .semiBold))).measure(in: CGSize(width: 1_000, height: 1_000))
        let columns = CGFloat(piece.width()), rows = CGFloat(piece.height())
        let firstCrate = CGFloat(piece.cells().first?.column ?? 0)
        let beside = (room + Self.gap - 4) / (columns - firstCrate)
        let below = min((word.width + Self.gap + room) / columns, (size.height - word.height) / rows)
        let side = min(CGFloat(CargoTable.nextCell), max(beside, below))
        let down = side <= beside ? 0 : (size.height - rows * side) / 2
        let scale = side / CGFloat(CargoTable.nextCell)
        let crate = context.resolve(piece.crate)
        let pen = CargoPen(u: 1, pixel: pixel)
        for place in CargoTable.next(piece).map(\.point) {
            let x = size.width - (CGFloat(CargoTable.nextWidth) - place.x) * scale
            let y = size.height / 2 + down + (place.y - CGFloat(CargoTable.nextHeight) / 2) * scale
            context.draw(crate, in: pen.box(CGPoint(x: x, y: y), side: side))
        }
    }
}
