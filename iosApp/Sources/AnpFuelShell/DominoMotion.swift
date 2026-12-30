import AnpFuelCore
import Foundation
import Observation
import SwiftUI

/// The tile that the player touched or that the hint names, and the `ends` where it may go; none when it does not fit.
struct DominoPick {
    let tile: DominoTile
    let ends: [DominoEnd]
    var isHint = false
}

extension DominoGame {
    var isPlayerTurn: Bool { turn == .player && roundResult == nil }

    /// The player may play this tile now.
    func fits(_ tile: DominoTile) -> Bool { isPlayerTurn && !playableEnds(tile).isEmpty }

    func fits(_ tile: DominoTile, at end: DominoEnd) -> Bool { isPlayerTurn && playableEnds(tile).contains(end) }
}

extension DominoBox {
    var rect: CGRect { CGRect(x: CGFloat(x), y: CGFloat(y), width: CGFloat(width), height: CGFloat(height)) }
}

enum DominoZone { case phone, chain, hand }

/// Follows a tile from one picture to the next. A tile of the phone has only its place in the row, so nothing tells it.
enum DominoKey: Hashable {
    case place(Int)
    case tile(DominoTile)
}

/// The middle of a tile, the side of half of it and where its smaller number points, in degrees from the top.
struct DominoPose: Equatable {
    var x, y: CGFloat
    let half: CGFloat
    var angle = 0.0
}

/// A tile of the picture, in units of the table from the first row that is on the screen.
struct DominoFigure: Equatable, Identifiable {
    let key: DominoKey
    let zone: DominoZone
    let box: CGRect
    let first: Int
    let second: Int
    var isClosed = false
    var isMarked = false

    var id: DominoKey { key }
    var isUpright: Bool { box.height > box.width }

    /// Where it lies when nothing moves.
    var rest: DominoPose {
        let angle = (isUpright ? 0.0 : -90) + (first > second ? 180 : 0)
        return DominoPose(x: box.midX, y: box.midY, half: min(box.width, box.height), angle: angle)
    }

    /// All the tiles of the picture. The tray stands `lift` higher when the lettering left.
    static func all(_ game: DominoGame, _ layout: DominoLayout, _ pick: DominoPick?, lift: CGFloat) -> [DominoFigure] {
        phoneRow(game) + chain(game, layout) + hand(game, pick, lift)
    }

    private static func phoneRow(_ game: DominoGame) -> [DominoFigure] {
        let tiles = game.phone.hand
        return zip(DominoTable.phoneHand(tiles.count), tiles).enumerated().map { place, item in
            let (box, tile) = item
            return DominoFigure(
                key: .place(place), zone: .phone, box: box.rect, first: tile.a, second: tile.b, isClosed: game.roundResult == nil
            )
        }
    }

    private static func chain(_ game: DominoGame, _ layout: DominoLayout) -> [DominoFigure] {
        var last: DominoTile?
        if let action = game.lastAction, action.side == .phone, case let .play(tile, _) = action.move { last = tile }
        return zip(layout.pieces, game.chain).map { piece, link in
            DominoFigure(
                key: .tile(link.tile), zone: .chain, box: piece.box.rect, first: piece.first, second: piece.second,
                isMarked: link.tile == last
            )
        }
    }

    private static func hand(_ game: DominoGame, _ pick: DominoPick?, _ lift: CGFloat) -> [DominoFigure] {
        let tiles = game.player.hand
        let rise = CGFloat(DominoTable.handRise(tiles.count))
        let only = pick.flatMap { $0.ends.isEmpty ? nil : $0.tile }
        return zip(DominoTable.hand(tiles.count), tiles).map { box, tile in
            let fits = game.fits(tile)
            // The number that counts now is on top.
            let isTurned = game.ends.contains(tile.b) && !game.ends.contains(tile.a)
            return DominoFigure(
                key: .tile(tile), zone: .hand, box: box.rect.offsetBy(dx: 0, dy: -lift - (fits ? rise : 0)),
                first: isTurned ? tile.b : tile.a, second: isTurned ? tile.a : tile.b, isMarked: only.map { $0 == tile } ?? fits
            )
        }
    }
}

/// One short slide of all that changed, from where the tiles were to where the game has them.
struct DominoSlide {
    private static let seconds = 0.22
    /// Android's "fast out, slow in".
    private static let pace = UnitCurve.bezier(startControlPoint: UnitPoint(x: 0.4, y: 0), endControlPoint: UnitPoint(x: 0.2, y: 1))

    var figures: [DominoFigure] = []
    var from: [DominoKey: DominoPose] = [:]
    /// On their way between two parts of the table, so they are over everything else.
    var travellers: Set<DominoKey> = []
    /// Nil when nothing moves.
    var start: Date?

    var end: Date? { start.map { $0 + Self.seconds } }

    /// From 0 to 1.
    func progress(at time: Date) -> CGFloat {
        guard let start else { return 1 }
        let part = min(max(time.timeIntervalSince(start) / Self.seconds, 0), 1)
        return part < 1 ? CGFloat(Self.pace.value(at: part)) : 1
    }

    func isTravelling(_ figure: DominoFigure, _ progress: CGFloat) -> Bool { progress < 1 && travellers.contains(figure.key) }

    func pose(_ figure: DominoFigure, _ progress: CGFloat) -> DominoPose {
        let rest = figure.rest
        guard progress < 1, let old = from[figure.key] else { return rest }
        let left = 1 - progress
        // A double looks the same after half a turn.
        let turn = Self.shortWay(old.angle - rest.angle, circle: figure.first == figure.second ? 180 : 360)
        return DominoPose(
            x: rest.x + (old.x - rest.x) * left, y: rest.y + (old.y - rest.y) * left,
            half: rest.half + (old.half - rest.half) * left, angle: rest.angle + turn * Double(left)
        )
    }

    /// The same turn within half a `circle`.
    private static func shortWay(_ turn: Double, circle: Double) -> Double { turn - circle * (turn / circle + 0.5).rounded(.down) }
}

/// Brings the picture to the game. The game never waits for it.
@Observable
final class DominoMotion {
    /// Tiles from the pile come from its number, over the table.
    private static let pile = DominoPose(x: 340, y: -60, half: 36)

    private(set) var slide = DominoSlide()
    /// The tile under the finger. Its pose stands apart, so that a finger that moves draws only this tile again.
    private(set) var held: DominoKey?
    private(set) var heldPose: DominoPose?

    /// Where a tile is at this moment.
    func pose(_ figure: DominoFigure) -> DominoPose {
        if figure.key == held, let heldPose { return heldPose }
        return slide.pose(figure, slide.progress(at: .now))
    }

    func show(_ next: [DominoFigure], still: Bool) {
        let old = slide.figures
        guard next != old else { return }
        let poses = self.poses
        let zones = Dictionary(uniqueKeysWithValues: old.map { ($0.key, $0.zone) })
        let phoneRow = old.last { $0.zone == .phone }.flatMap { poses[$0.key] } ?? Self.pile
        let from = next.map { ($0.key, poses[$0.key] ?? ($0.zone == .chain ? phoneRow : Self.pile)) }
        let travellers = next.filter { zones[$0.key] != $0.zone }.map(\.key)
        go(next, from: Dictionary(uniqueKeysWithValues: from), travellers: Set(travellers), still: still || old.isEmpty)
    }

    func hold(_ tile: DominoTile, _ pose: DominoPose) {
        if held != .tile(tile) { held = .tile(tile) }
        heldPose = pose
    }

    /// The finger left: the tile goes back to its place, or on from here when the game takes it.
    func release(still: Bool) {
        guard let tile = held else { return }
        let poses = self.poses
        held = nil
        heldPose = nil
        go(slide.figures, from: poses, travellers: [tile], still: still)
    }

    /// The slide that began at `start` is over.
    func land(_ start: Date) {
        if slide.start == start { slide.start = nil }
    }

    private var poses: [DominoKey: DominoPose] { Dictionary(uniqueKeysWithValues: slide.figures.map { ($0.key, pose($0)) }) }

    private func go(_ figures: [DominoFigure], from: [DominoKey: DominoPose], travellers: Set<DominoKey>, still: Bool) {
        let isThere = figures.allSatisfy { from[$0.key] == $0.rest }
        slide = DominoSlide(figures: figures, from: from, travellers: travellers, start: still || isThere ? nil : .now)
    }
}
