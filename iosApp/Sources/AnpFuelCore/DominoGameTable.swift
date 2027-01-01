import Foundation

public struct DominoBox: Equatable, Sendable {
    public let x: Float
    public let y: Float
    public let width: Float
    public let height: Float

    public var right: Float { x + width }
    public var bottom: Float { y + height }
    public var centerX: Float { x + width / 2 }
    public var centerY: Float { y + height / 2 }
}

/// A tile as it lies on the table: `first` is the number of its left or upper half.
public struct DominoPiece: Equatable, Sendable {
    public let box: DominoBox
    public let first: Int
    public let second: Int
}

/// `half` is the side of half a tile. `pieces` has the order of the chain; `places` are the free places of the open ends.
public struct DominoLayout: Equatable, Sendable {
    public let half: Float
    public let pieces: [DominoPiece]
    public let places: [DominoEnd: DominoBox]
}

/// Where things are on the table of 412 units (B-BR-GAME-07), as on the approved page. y counts from the top of the table.
public enum DominoTable {
    /// The lettering stands between the chain and the line; without it all that is below `titleTop` stands `title` higher.
    public static let title: Float = 44
    public static let board: Float = 582
    public static let titleTop: Float = 356
    public static let lineTop: Float = 400
    public static let lineHeight: Float = 22
    public static let phoneTextTop: Float = 78

    /// The room of the chain, between the words about the phone and the lettering.
    public static let top: Float = 104
    public static let bottom: Float = 353
    public static let place: Float = 48

    /// The pictures of the tray and of its front board, with their shadows, and the bed with the gold line.
    public static let tray = DominoBox(x: -3.52, y: 431.5, width: 419.04, height: 201.96)
    public static let lip = DominoBox(x: -3.52, y: 576.22, width: 419.04, height: 57.24)
    public static let bed = DominoBox(x: 18.08, y: 454.18, width: 375.84, height: 140.4)

    private static let center: Float = 206
    private static let reach: Float = 196
    private static let gap: Float = 4
    private static let handWidth: Float = 366
    private static let handBottom: Float = 592.72
    private static let handTop: Float = 445
    private static let phoneWidth: Float = 384
    private static let oneRow = 10
    private static let rowGap: Float = 8
    private static let leastPitch: Float = 36

    /// One size of the chain. `y` is the middle of the row of the first tile. `corner` is where a tile that turns beside a
    /// double starts, in half units of a tile from the middle of the row: level with the row, as on the approved page, or
    /// with the lower half of the double, which leaves more air for the doubles of the next row.
    private struct Plan {
        let half: Float
        let y: Float
        let corner: Int

        var limit: Int { Int(2 * reach / half) }

        func box(_ x: Int, _ y: Int, _ width: Int, _ height: Int) -> DominoBox {
            DominoBox(
                x: center + Float(x) * half / 2, y: self.y + Float(y) * half / 2,
                width: Float(width) * half / 2, height: Float(height) * half / 2
            )
        }
    }

    /// From large to small. The last one takes every chain of 28 tiles. Two sizes give the upper arm and then the lower arm
    /// a row more than the other.
    private static let plans = [
        Plan(half: 36, y: 257, corner: -1), Plan(half: 31, y: 228, corner: 0), Plan(half: 26, y: 228, corner: 0),
        Plan(half: 22, y: 260, corner: 0), Plan(half: 21, y: 197, corner: 0), Plan(half: 17, y: 228.5, corner: 0),
    ]

    /// The first size with room for the chain and both free places. A tile keeps its place while the size stays the same,
    /// because its place depends only on the tiles between it and the start.
    public static func layout(_ chain: [DominoLink], start: Int) -> DominoLayout {
        guard chain.indices.contains(start) else {
            return DominoLayout(half: plans[0].half, pieces: [], places: [.right: inset(plans[0].box(-2, -2, 4, 4))])
        }
        var (layout, fits) = layout(plans[0], chain, start)
        for plan in plans.dropFirst() where !fits { (layout, fits) = self.layout(plan, chain, start) }
        return layout
    }

    private static func layout(_ plan: Plan, _ chain: [DominoLink], _ start: Int) -> (DominoLayout, Bool) {
        let first = chain[start]
        let edge = first.isDouble ? 1 : 2
        var left = Arm(plan: plan, side: -1, edge: edge)
        for link in chain[..<start].reversed() { left.add(near: link.right, far: link.left) }
        var right = Arm(plan: plan, side: 1, edge: edge)
        for link in chain[(start + 1)...] { right.add(near: link.left, far: link.right) }
        let places = [DominoEnd.left: left.place(), DominoEnd.right: right.place()]
        let opening = first.isDouble ? plan.box(-1, -2, 2, 4) : plan.box(-2, -1, 4, 2)
        let pieces = left.pieces.reversed() + [DominoPiece(box: opening, first: first.left, second: first.right)] + right.pieces
        return (DominoLayout(half: plan.half, pieces: pieces, places: places), left.fits && right.fits && isAiry(pieces, plan.half / 2))
    }

    /// Tiles that are not neighbours keep `air` between them, so the line of play is clear.
    private static func isAiry(_ pieces: [DominoPiece], _ air: Float) -> Bool {
        for (i, piece) in pieces.enumerated() {
            let a = piece.box
            for other in pieces.dropFirst(i + 2) {
                let b = other.box
                if a.x - b.right < air && b.x - a.right < air && a.y - b.bottom < air && b.y - a.bottom < air { return false }
            }
        }
        return true
    }

    /// The tiles on one side of the start, counted in half units of a tile from its middle. A row goes on while two halves
    /// are free. A double lies across and takes one of them, so the next tile can still turn beside it. The tile that does
    /// not fit turns: the right arm goes up, the left arm goes down, and the next row runs back. A tile in a corner lies
    /// like any other, also a double.
    private struct Arm {
        let plan: Plan
        let side: Int
        private(set) var pieces: [DominoPiece] = []
        private(set) var fits = true
        private var x: Int
        private var y = 0
        private var way: Int
        private var isAfterDouble = false
        private var isAfterTurn = false

        init(plan: Plan, side: Int, edge: Int) {
            self.plan = plan
            self.side = side
            x = edge * side
            way = side
        }

        private var isUp: Bool { side > 0 }
        private var hasRoom: Bool { way * x + 4 <= plan.limit }

        mutating func add(near: Int, far: Int) {
            if hasRoom {
                let isAcross = near == far && !isAfterTurn
                let length = isAcross ? 2 : 4
                let box = row(length, isAcross ? 4 : 2)
                put(box, room: box, near, far, isNearFirst: way > 0)
                x += way * length
                isAfterDouble = isAcross
                isAfterTurn = false
            } else {
                put(turn, room: turnRoom, near, far, isNearFirst: !isUp)
                y += -side * (turnStart + 5)
                x = column + way
                way = -way
                isAfterDouble = false
                isAfterTurn = true
            }
        }

        private mutating func put(_ box: DominoBox, room: DominoBox, _ near: Int, _ far: Int, isNearFirst: Bool) {
            need(room)
            pieces.append(DominoPiece(box: box, first: isNearFirst ? near : far, second: isNearFirst ? far : near))
        }

        /// The free place where the next tile goes, a little inside that room and never less than `DominoTable.place` long.
        mutating func place() -> DominoBox {
            if !hasRoom {
                need(turnRoom)
                return inset(turnRoom)
            }
            let box = row(4, 2)
            need(box)
            let width = max(box.width - 2 * gap, DominoTable.place)
            if isAfterTurn {
                // The tile that turned touches this place from the side where the row came from.
                let height = min(DominoTable.place, (isUp ? box.bottom - top : bottom - box.y) - gap)
                return DominoBox(
                    x: way > 0 ? box.x + gap : box.right - gap - width, y: isUp ? box.bottom - gap - height : box.y + gap,
                    width: width, height: height
                )
            }
            let y = min(max(box.centerY - DominoTable.place / 2, top), bottom - DominoTable.place)
            return DominoBox(x: box.x + gap, y: y, width: box.width - 2 * gap, height: DominoTable.place)
        }

        private mutating func need(_ room: DominoBox) {
            if room.y < top || room.bottom > bottom { fits = false }
        }

        private func row(_ length: Int, _ thickness: Int) -> DominoBox {
            plan.box(min(x, x + way * length), y - thickness / 2, length, thickness)
        }

        private var turnStart: Int { isAfterDouble ? plan.corner : 1 }
        private var column: Int { isAfterDouble ? x + way : x - way }
        private var turn: DominoBox { plan.box(column - 1, isUp ? y - turnStart - 4 : y + turnStart, 2, 4) }

        /// Long enough for a free place, so a small size does not leave and come back.
        private var turnRoom: DominoBox {
            let box = turn
            let length = max(box.height, DominoTable.place)
            return DominoBox(x: box.x, y: isUp ? box.bottom - length : box.y, width: box.width, height: length)
        }
    }

    private static func inset(_ box: DominoBox) -> DominoBox {
        let long = max(box.height - 2 * gap, place)
        return DominoBox(x: box.x, y: box.centerY - long / 2, width: box.width, height: long)
    }

    /// The end whose free place was touched. Up to 32 units from its middle count too; the nearer one wins.
    public static func placeAt(_ layout: DominoLayout, x: Float, y: Float) -> DominoEnd? {
        func away(_ end: DominoEnd) -> Float? {
            guard let box = layout.places[end] else { return nil }
            let dx = x - box.centerX
            let dy = y - box.centerY
            return abs(dx) <= max(box.width / 2, 32) && abs(dy) <= max(box.height / 2, 32) ? dx * dx + dy * dy : nil
        }
        return DominoEnd.allCases.compactMap { end in away(end).map { (end, $0) } }.min { $0.1 < $1.1 }?.0
    }

    /// The tiles of the player in the tray, before those that fit rise by `handRise`. Up to ten stand in one row, because
    /// they are still larger than in two; from eleven to 21 the upper row comes first.
    public static func hand(_ count: Int) -> [DominoBox] {
        let half: Float
        switch count {
        case ...6: half = 54
        case 7: half = 49
        case 8: half = 43
        case 9: half = 38
        case ...oneRow: half = 34
        default: half = 30
        }
        let lower = count > oneRow ? count / 2 : count
        let pitch = max(min((handWidth - half) / Float(max(count - lower - 1, lower - 1)), half + 12), leastPitch)
        return handRow(count - lower, half, pitch, handBottom - 2 * half - rowGap) + handRow(lower, half, pitch, handBottom)
    }

    private static func handRow(_ count: Int, _ half: Float, _ pitch: Float, _ bottom: Float) -> [DominoBox] {
        let left = center - (pitch * Float(count - 1) + half) / 2
        return (0..<max(count, 0)).map { DominoBox(x: left + pitch * Float($0), y: bottom - 2 * half, width: half, height: 2 * half) }
    }

    public static func handRise(_ count: Int) -> Float { count > oneRow ? rowGap : 22 }

    /// The nearest tile of the hand. Every one takes at least 36 units across, and the row has the whole height of the tray.
    public static func handAt(_ count: Int, x: Float, y: Float) -> Int? {
        let boxes = hand(count)
        guard let last = boxes.last, y >= handTop, y <= lip.bottom else { return nil }
        let isUpper = y < last.y - rowGap / 2
        let row = boxes.indices.filter { count <= oneRow || (boxes[$0].y < last.y) == isUpper }
        let nearest = row.min { abs(x - boxes[$0].centerX) < abs(x - boxes[$1].centerX) }
        return nearest.flatMap { abs(x - boxes[$0].centerX) <= leastPitch ? $0 : nil }
    }

    /// The closed tiles of the phone, 1 to 21 in one row; they get smaller from the eleventh on.
    public static func phoneHand(_ count: Int) -> [DominoBox] {
        let pitch = min(38, phoneWidth / Float(count))
        let half = min(28, pitch - 2)
        let left = center - (pitch * Float(count - 1) + half) / 2
        return (0..<max(count, 0)).map { DominoBox(x: left + pitch * Float($0), y: 48 - half, width: half, height: 2 * half) }
    }
}
