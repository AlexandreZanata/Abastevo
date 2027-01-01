import Foundation

extension SolitaireBoard {
    /// The first useful action in the order below, or nil.
    ///
    /// Following only hints always stops. Each action opens a closed card, takes a card out of the stock and waste, puts a card
    /// on a suit pile or empties a column, and none of them undoes a gain that stands before it in this list. There are three
    /// exceptions, and each one only prepares an action that comes next: a draw is given only for a card that finds a place
    /// within one turn, `uncover` only when the uncovered card goes up at once, and `bringBack` only when a closed card opens at once.
    func hint() -> SolitaireAction? {
        let wholeTurn = stock + waste
        if let action = clearColumn() ?? sendUp(isSafe) { return action }
        if let card = waste.last, let to = columns(for: card).first { return .move(from: .waste, count: 1, to: to) }
        if wholeTurn.contains(where: { goesUp($0) && isSafe($0) || !columns(for: $0).isEmpty }) { return .draw }
        if let action = sendUp({ _ in true }) { return action }
        if wholeTurn.contains(where: goesUp) { return .draw }
        return uncover() ?? bringBack()
    }

    /// With no closed card, the lowest card that is not on a suit pile is always free or in the stock, so this always ends the game.
    func finishStep() -> SolitaireAction { sendUp { _ in true } ?? .draw }

    /// The lowest card that goes to its suit pile.
    private func sendUp(_ allowed: (SolitaireCard) -> Bool) -> SolitaireAction? {
        let free = (columns.indices.map { SolitairePlace.column($0) } + [.waste]).compactMap { place in
            cards(at: place).last.flatMap { goesUp($0) && allowed($0) ? (place: place, card: $0) : nil }
        }
        return free.min { $0.card.rank < $1.card.rank }.map { .move(from: $0.place, count: 1, to: .pile($0.card.suit.rawValue)) }
    }

    /// No card that is still on the table can need this one as its place.
    private func isSafe(_ card: SolitaireCard) -> Bool {
        card.rank <= 2 || SolitaireSuit.allCases.allSatisfy { $0.isRed == card.suit.isRed || piles[$0.rawValue] >= card.rank - 1 }
    }

    /// Opens a closed card, the highest heap first, or empties a column for a king that waits.
    private func clearColumn() -> SolitaireAction? {
        let used = columns.indices.filter { !columns[$0].open.isEmpty }
        let closed = used.filter { !columns[$0].closed.isEmpty }, open = used.filter { columns[$0].closed.isEmpty }
        let kingWaits = used.count == columns.count &&
            ((stock + waste).contains { $0.rank == SolitaireGame.king } || closed.contains { columns[$0].open[0].rank == SolitaireGame.king })
        let highestFirst = closed.sorted { (columns[$1].closed.count, $0) < (columns[$0].closed.count, $1) }
        let wanted = highestFirst + (kingWaits ? open : [])
        for i in wanted {
            if let action = best(from: .column(i), count: columns[i].open.count) { return action }
        }
        for i in wanted where goesUp(columns[i].open[0]) {
            if let action = best(from: .column(i), count: columns[i].open.count - 1) { return action }
        }
        return nil
    }

    /// Moves the cards that lie on a card that goes up.
    private func uncover() -> SolitaireAction? {
        for i in columns.indices {
            let open = columns[i].open
            for at in open.indices.dropFirst() where goesUp(open[at - 1]) {
                if let action = best(from: .column(i), count: open.count - at) { return action }
            }
        }
        return nil
    }

    /// Brings a card back from its suit pile when that opens a closed card.
    private func bringBack() -> SolitaireAction? {
        for i in piles.indices {
            guard let card = cards(at: .pile(i)).last,
                  columns.contains(where: { !$0.closed.isEmpty && $0.open[0].fits(card) }),
                  let to = columns(for: card).first else { continue }
            return .move(from: .pile(i), count: 1, to: to)
        }
        return nil
    }
}
