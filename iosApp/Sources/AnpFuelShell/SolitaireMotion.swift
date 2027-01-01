import AnpFuelCore
import Foundation
import Observation
import SwiftUI

extension SolitaireTable {
    /// The upper row of the table.
    static let heaps: [SolitairePlace] = [.stock, .waste] + SolitaireSuit.allCases.map { .pile($0.rawValue) }
    static let cardSize = CGSize(width: CGFloat(cardWidth), height: CGFloat(cardHeight))
    static let tray = CGRect(x: CGFloat(trayLeft), y: CGFloat(trayTop), width: CGFloat(trayWidth), height: CGFloat(trayHeight))

    /// Where the first card of a place lies.
    static func corner(_ place: SolitairePlace) -> CGPoint {
        var top = rowTop
        if case .column = place { top = columnTop }
        return CGPoint(x: CGFloat(left(place)), y: CGFloat(top))
    }
}

/// Where a card lies, in units of the table, and which side shows.
struct SolitaireSeat: Equatable {
    let place: SolitairePlace
    var at: CGPoint
    var isOpen: Bool
}

/// The seats of all the cards of a game.
struct SolitaireSeats {
    /// The cards of each of `SolitaireTable.heaps`, the deepest first.
    let heaps: [[SolitaireCard]]
    let columns: [[SolitaireCard]]
    /// By the id of the card.
    private var seats: [SolitaireSeat]

    init(_ game: SolitaireGame) {
        heaps = [game.stock, game.waste] + SolitaireSuit.allCases.map { suit in
            (0..<game.piles[suit.rawValue]).map { SolitaireCard(rank: $0 + 1, suit: suit) }
        }
        columns = game.columns.map { $0.closed + $0.open }
        seats = Array(repeating: SolitaireSeat(place: .stock, at: SolitaireTable.corner(.stock), isOpen: false), count: 52)
        for (place, cards) in zip(SolitaireTable.heaps, heaps) {
            let seat = SolitaireSeat(place: place, at: SolitaireTable.corner(place), isOpen: place != .stock)
            for card in cards { seats[card.id] = seat }
        }
        for (index, column) in game.columns.enumerated() {
            let place = SolitairePlace.column(index)
            let tops = SolitaireTable.tops(column)
            for (i, card) in columns[index].enumerated() {
                let at = CGPoint(x: SolitaireTable.corner(place).x, y: CGFloat(tops[i]))
                seats[card.id] = SolitaireSeat(place: place, at: at, isOpen: i >= column.closed.count)
            }
        }
    }

    /// In the order of drawing.
    var cards: [SolitaireCard] { Array((heaps + columns).joined()) }

    subscript(card: SolitaireCard) -> SolitaireSeat { seats[card.id] }

    /// A card inside a heap cannot be seen.
    func shows(_ card: SolitaireCard) -> Bool {
        if case .column = self[card].place { return true }
        return heaps.contains { $0.last == card }
    }

    /// The outline of the last `count` cards of a place, or of the place itself when it is empty.
    func outline(_ place: SolitairePlace, count: Int = 1) -> CGRect {
        var first = SolitaireTable.corner(place)
        var last = first
        if case let .column(index) = place {
            let cards = columns[index].suffix(count)
            if let card = cards.first { first = self[card].at }
            if let card = cards.last { last = self[card].at }
        }
        let size = SolitaireTable.cardSize
        return CGRect(x: first.x, y: first.y, width: size.width, height: last.y + size.height - first.y)
    }
}

/// A card on its way.
struct SolitaireSlide: Identifiable {
    private static let seconds = 0.2
    /// Android's "fast out, slow in".
    private static let pace = UnitCurve.bezier(startControlPoint: UnitPoint(x: 0.4, y: 0), endControlPoint: UnitPoint(x: 0.2, y: 1))

    let card: SolitaireCard
    let from, to: SolitaireSeat
    let start: Date
    let shakes: Bool

    var id: Int { card.id }
    var end: Date { start + Self.seconds }
    var travels: Bool { from.place != to.place }

    /// What shows at `time`. `width` is the part that shows while the card turns over.
    func state(at time: Date) -> (at: CGPoint, isOpen: Bool, width: CGFloat) {
        let part = min(max(time.timeIntervalSince(start) / Self.seconds, 0), 1)
        let way = CGFloat(Self.pace.value(at: part))
        let shake = shakes ? CGFloat(4 * (1 - part) * sin(6 * Double.pi * part)) : 0
        let at = CGPoint(x: from.at.x + (to.at.x - from.at.x) * way + shake, y: from.at.y + (to.at.y - from.at.y) * way)
        guard from.isOpen != to.isOpen else { return (at, to.isOpen, 1) }
        return (at, way < 0.5 ? from.isOpen : to.isOpen, abs(1 - 2 * way))
    }
}

/// The cards under the finger and the outlines of the places that take them.
struct SolitaireHeld {
    let cards: [SolitaireCard]
    let targets: [CGRect]
}

/// The cards that are not at their seats: on their way after an action, or under the finger. The game is always ahead of
/// the picture, so a new action only gives the cards another destination from where they are.
@Observable
final class SolitaireMotion {
    /// The last one is on top.
    private(set) var slides: [SolitaireSlide] = []
    private(set) var held: SolitaireHeld?
    /// How far the finger took them, in units of the table.
    var heldBy = CGSize.zero

    var isMoving: Bool { !slides.isEmpty }
    var nextEnd: Date? { slides.map(\.end).min() }
    var away: Set<SolitaireCard> { Set(slides.map(\.card) + (held?.cards ?? [])) }

    /// Sends every card that changed its seat there; without motion they are there at once.
    func follow(_ old: SolitaireGame, _ new: SolitaireGame, still: Bool) {
        held = nil
        guard !still else {
            slides = []
            return
        }
        let before = SolitaireSeats(old)
        let after = SolitaireSeats(new)
        let moved = after.cards.filter { before[$0] != after[$0] && (before.shows($0) || after.shows($0)) }
        start(moved, from: { before[$0] }, to: after)
    }

    func shake(_ game: SolitaireGame, _ place: SolitairePlace, _ index: Int) {
        let seats = SolitaireSeats(game)
        start(Array(game.cards(at: place).dropFirst(index)), from: { seats[$0] }, to: seats, shakes: true)
    }

    func take(_ cards: SolitaireHeld) {
        slides.removeAll { cards.cards.contains($0.card) }
        heldBy = .zero
        held = cards
    }

    /// The cards go back, unless an action sends them to another place now.
    func letGo(_ game: SolitaireGame, still: Bool) {
        guard let cards = held?.cards else { return }
        held = nil
        guard !still else { return }
        let seats = SolitaireSeats(game)
        start(cards, from: { card in
            var seat = seats[card]
            seat.at.x += heldBy.width
            seat.at.y += heldBy.height
            return seat
        }, to: seats)
    }

    /// Forgets the slides that are over at `end`.
    func land(_ end: Date) { slides.removeAll { $0.end <= end } }

    /// A card that is on its way starts from where it is now. Cards that only close up in their column go under the ones
    /// that travel.
    private func start(_ cards: [SolitaireCard], from: (SolitaireCard) -> SolitaireSeat, to seats: SolitaireSeats, shakes: Bool = false) {
        let now = Date.now
        let more = cards.map { card in
            var seat = from(card)
            if let shown = slides.first(where: { $0.card == card })?.state(at: now) { (seat.at, seat.isOpen) = (shown.at, shown.isOpen) }
            return SolitaireSlide(card: card, from: seat, to: seats[card], start: now, shakes: shakes)
        }
        let all = slides.filter { !cards.contains($0.card) } + more
        slides = all.filter { !$0.travels } + all.filter(\.travels)
    }
}
