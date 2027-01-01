import AnpFuelCore
import SwiftUI
import UIKit

/// The deck, cut out of its sheet once for each page. A cell of 64 x 96 units has the card at (6, 4) and its shadow around
/// it; see kit/export.py.
final class SolitairePictures: ObservableObject {
    /// In pixels of the sheet, three for each unit.
    private static let cell = CGSize(width: 192, height: 288)
    private let faces: [Image]
    private let back: Image
    let slots = ["s", "h", "d", "c"].map { GameArt.image("solitaire_slot_" + $0) }

    init() {
        let back = GameArt.image("solitaire_back").interpolation(.high)
        let sheet = Self.sheet()
        // A row for each suit.
        faces = (0..<52).map { id in
            let corner = CGPoint(x: CGFloat(id % 13) * Self.cell.width, y: CGFloat(id / 13) * Self.cell.height)
            guard let face = sheet?.cropping(to: CGRect(origin: corner, size: Self.cell)) else { return back }
            return Image(decorative: face, scale: 3).interpolation(.high)
        }
        self.back = back
    }

    /// Unpacked, or each card would unpack the whole sheet again.
    private static func sheet() -> CGImage? {
        guard let packed = GameArt.picture("solitaire_cards") else { return nil }
        let format = UIGraphicsImageRendererFormat()
        format.scale = 1
        format.preferredRange = .standard
        return UIGraphicsImageRenderer(size: packed.size, format: format).image { _ in packed.draw(at: .zero) }.cgImage
    }

    func card(_ card: SolitaireCard, isOpen: Bool) -> Image { isOpen ? faces[card.id] : back }

    /// The place of the picture of a card that lies at `corner`. `width` is the part that shows while the card turns over.
    static func frame(_ corner: CGPoint, width: CGFloat = 1) -> CGRect {
        CGRect(x: corner.x - 6 + 32 * (1 - width), y: corner.y - 4, width: 64 * width, height: 96)
    }
}

/// What a hint marks on the table.
struct SolitaireMarks {
    let places: [CGRect]
    let arrow: Path?

    init(_ action: SolitaireAction, _ seats: SolitaireSeats) {
        guard case let .move(from, count, to) = action else {
            (places, arrow) = ([seats.outline(.stock)], nil)
            return
        }
        places = [seats.outline(from, count: count), seats.outline(to)]
        arrow = Self.arrow(from, to, places[0], places[1], seats)
    }

    /// From one column to another over free cloth. Where cards or the end of the tray are in the way, the two rings say enough.
    private static func arrow(
        _ from: SolitairePlace, _ to: SolitairePlace, _ start: CGRect, _ end: CGRect, _ seats: SolitaireSeats
    ) -> Path? {
        guard case let .column(first) = from, case let .column(last) = to else { return nil }
        let low = max(start.maxY, end.maxY)
        let isBlocked = seats.columns.indices.contains { index in
            index > min(first, last) && index < max(first, last) && seats.outline(.column(index)).maxY > low + 9
        }
        guard low + 45 <= SolitaireTable.tray.maxY, !isBlocked else { return nil }
        return Path { path in
            path.move(to: CGPoint(x: start.midX, y: start.maxY + 9))
            path.addCurve(
                to: CGPoint(x: end.midX, y: end.maxY + 20),
                control1: CGPoint(x: start.midX, y: low + 40), control2: CGPoint(x: end.midX, y: low + 40)
            )
            path.move(to: CGPoint(x: end.midX - 9, y: end.maxY + 21))
            path.addLine(to: CGPoint(x: end.midX, y: end.maxY + 9))
            path.addLine(to: CGPoint(x: end.midX + 9, y: end.maxY + 21))
        }
    }
}

/// Draws what lies on the table, in units of the table.
struct SolitairePen {
    private static let corner: CGFloat = 4.94
    private let u: CGFloat
    private let toScreen: CGAffineTransform
    /// In points of the screen, for letters, the icon and soft light.
    private let screen: GraphicsContext
    private let table: GraphicsContext
    private let pictures: SolitairePictures

    init(_ context: GraphicsContext, _ space: GameSpace, _ pictures: SolitairePictures) {
        u = space.u
        toScreen = CGAffineTransform(scaleX: space.u, y: space.u).translatedBy(x: 0, y: -space.top)
        screen = context
        var table = context
        table.concatenate(toScreen)
        self.table = table
        self.pictures = pictures
    }

    private func shape(_ place: CGRect, wider by: CGFloat = 0) -> Path {
        Path(roundedRect: place.insetBy(dx: -by, dy: -by), cornerRadius: Self.corner + by, style: .circular)
    }

    func card(_ card: SolitaireCard, _ seat: SolitaireSeat) {
        table.draw(pictures.card(card, isOpen: seat.isOpen), in: SolitairePictures.frame(seat.at))
    }

    /// The edges of the cards below the top one of a heap.
    func edges(_ count: Int, _ place: CGRect) {
        for i in stride(from: CGFloat(count), to: 0, by: -1) {
            let edge = place.offsetBy(dx: i * CGFloat(SolitaireTable.edgeX), dy: i * CGFloat(SolitaireTable.edgeY))
            table.fill(shape(edge, wider: 0.6), with: .color(Color(hex: 0x8A7443)))
            table.fill(shape(edge), with: .color(Color(hex: 0xEBDDB9)))
        }
    }

    /// A place without a card: an empty suit pile has its picture, the others are only a dent in the cloth.
    func emptyPlace(_ place: SolitairePlace) {
        let corner = SolitaireTable.corner(place)
        if case let .pile(index) = place {
            let side = CGFloat(SolitaireTable.slotSize)
            let x = corner.x + CGFloat(SolitaireTable.slotLeft), y = corner.y + CGFloat(SolitaireTable.slotTop)
            table.draw(pictures.slots[index], in: CGRect(x: x, y: y, width: side, height: side))
        } else {
            table.fill(shape(CGRect(origin: corner, size: SolitaireTable.cardSize)), with: .color(.black.opacity(0.24)))
        }
    }

    /// The disc on the stock with the number of its cards. At zero the turned cards wait to go back.
    func disc(_ count: Int, _ place: CGRect) {
        let radius = CGFloat(SolitaireTable.countSize) / 2
        let middle = CGPoint(
            x: place.minX + CGFloat(SolitaireTable.countLeft) + radius, y: place.minY + CGFloat(SolitaireTable.countTop) + radius
        )
        drawDisc(middle, radius)
        let point = middle.applying(toScreen)
        if count > 0 {
            let number = Text(verbatim: "\(count)").font(.custom("ManropeExtraLight-ExtraBold", fixedSize: 17 * u)).kerning(-0.5 * u)
            screen.draw(number.foregroundStyle(GameColors.ink), at: point)
        } else {
            var again = screen.resolve(Image(decorative: "ic_sync").renderingMode(.template))
            again.shading = .color(GameColors.ink)
            screen.draw(again, in: CGRect(x: point.x - 12 * u, y: point.y - 12 * u, width: 24 * u, height: 24 * u))
        }
    }

    private func drawDisc(_ middle: CGPoint, _ radius: CGFloat) {
        var context = table
        context.translateBy(x: middle.x, y: middle.y)
        let circle = { (radius: CGFloat, y: CGFloat) in
            Path(ellipseIn: CGRect(x: -radius, y: y - radius, width: 2 * radius, height: 2 * radius))
        }
        let shade = Gradient(stops: [
            Gradient.Stop(color: .black.opacity(0.53), location: 0.68), Gradient.Stop(color: .black.opacity(0), location: 1),
        ])
        let light = Gradient(colors: [Color(hex: 0xFFFBF0), Color(hex: 0xEAD9AE)])
        context.fill(
            circle(radius + 6, 2), with: .radialGradient(shade, center: CGPoint(x: 0, y: 2), startRadius: 0, endRadius: radius + 6)
        )
        context.fill(circle(radius + 1.1, 0), with: .color(Color(hex: 0x5D0D05)))
        context.fill(circle(radius, 0), with: .color(GameColors.yellow))
        context.fill(
            circle(radius - 2.5, 0),
            with: .linearGradient(light, startPoint: CGPoint(x: -6, y: -radius), endPoint: CGPoint(x: 6, y: radius))
        )
    }

    /// Soft light around a marked place; it goes under the cards.
    func glow(_ place: CGRect) {
        var context = screen
        context.clip(to: Path(SolitaireTable.tray).applying(toScreen))
        context.clip(to: shape(place).applying(toScreen), options: .inverse)
        context.drawLayer { layer in
            layer.addFilter(.blur(radius: 6 * u))
            layer.fill(shape(place, wider: 4).applying(toScreen), with: .color(GameColors.mark))
        }
    }

    func ring(_ place: CGRect) {
        table.stroke(shape(place, wider: 0.25), with: .color(GameColors.markEdge), lineWidth: 2.9)
        table.stroke(shape(place), with: .color(GameColors.mark), lineWidth: 2.4)
    }

    func arrow(_ line: Path) {
        let round = { (width: CGFloat) in StrokeStyle(lineWidth: width, lineCap: .round, lineJoin: .round) }
        screen.drawLayer { layer in
            layer.addFilter(.blur(radius: 5 * u))
            layer.stroke(line.applying(toScreen), with: .color(GameColors.mark.opacity(0.6)), style: round(9 * u))
        }
        table.stroke(line, with: .color(GameColors.markEdge), style: round(9))
        table.stroke(line, with: .color(GameColors.mark), style: round(5))
    }
}
