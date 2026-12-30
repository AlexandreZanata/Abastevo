import AnpFuelCore
import SwiftUI

extension CheckersTable {
    static func center(_ square: Int) -> CGPoint { CGPoint(x: CGFloat(centerX(square)), y: CGFloat(centerY(square))) }
}

/// A piece on its way over `squares`, two or more. When it is there, the `taken` pieces fade and a man that `became` a king
/// gets its crown. The game is already the new one; only the drawing reads the time.
struct CheckersSlide: Equatable {
    private static let hop = 0.2
    /// The whole motion ends before the phone answers.
    private static let longest = 0.44
    private static let fade = 0.14
    /// Android's "fast out, slow in".
    private static let pace = UnitCurve.bezier(startControlPoint: UnitPoint(x: 0.4, y: 0), endControlPoint: UnitPoint(x: 0.2, y: 1))

    let squares: [Int]
    let piece: CheckersPiece
    var became: CheckersPiece?
    var taken: [Int: CheckersPiece] = [:]
    private let start = Date.now

    private var hops: Int { squares.count - 1 }
    private var walk: Double { min(Double(hops) * Self.hop, Self.longest) }
    var end: Date { start + walk + (taken.isEmpty && became == nil ? 0 : Self.fade) }

    /// The middle of the piece, in units of the table.
    func place(at time: Date) -> CGPoint {
        let way = min(max(time.timeIntervalSince(start) / walk, 0), 1) * Double(hops)
        let hop = min(Int(way), hops - 1)
        let part = CGFloat(Self.pace.value(at: way - Double(hop)))
        let from = CheckersTable.center(squares[hop]), to = CheckersTable.center(squares[hop + 1])
        return CGPoint(x: from.x + (to.x - from.x) * part, y: from.y + (to.y - from.y) * part)
    }

    /// 0 while the piece walks, then up to 1.
    func faded(at time: Date) -> Double { min(max((time.timeIntervalSince(start) - walk) / Self.fade, 0), 1) }
}
