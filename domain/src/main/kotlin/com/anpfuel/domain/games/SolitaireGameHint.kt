package com.anpfuel.domain.games

/**
 * The first useful action in the order below, or null.
 *
 * Following only hints always stops. Each action opens a closed card, takes a card out of the stock and waste, puts a card
 * on a suit pile or empties a column, and none of them undoes a gain that stands before it in this list. There are three
 * exceptions, and each one only prepares an action that comes next: a draw is given only for a card that finds a place
 * within one turn, [uncover] only when the uncovered card goes up at once, and [bringBack] only when a closed card opens at once.
 */
internal fun SolitaireBoard.hint(): SolitaireAction? {
    val wholeTurn = stock + waste
    return clearColumn()
        ?: sendUp { isSafe(it) }
        ?: waste.lastOrNull()?.let(::columnsFor)?.firstOrNull()?.let { SolitaireAction.Move(SolitairePlace.Waste, 1, it) }
        ?: SolitaireAction.Draw.takeIf { wholeTurn.any { goesUp(it) && isSafe(it) || columnsFor(it).isNotEmpty() } }
        ?: sendUp { true }
        ?: SolitaireAction.Draw.takeIf { wholeTurn.any(::goesUp) }
        ?: uncover()
        ?: bringBack()
}

/** With no closed card, the lowest card that is not on a suit pile is always free or in the stock, so this always ends the game. */
internal fun SolitaireBoard.finishStep(): SolitaireAction = sendUp { true } ?: SolitaireAction.Draw

/** The lowest card that goes to its suit pile. */
private fun SolitaireBoard.sendUp(allowed: (SolitaireCard) -> Boolean): SolitaireAction? =
    (columns.indices.map { SolitairePlace.Column(it) } + SolitairePlace.Waste)
        .mapNotNull { place -> cardsAt(place).lastOrNull()?.takeIf { goesUp(it) && allowed(it) }?.let { place to it } }
        .minByOrNull { (_, card) -> card.rank }
        ?.let { (place, card) -> SolitaireAction.Move(place, 1, SolitairePlace.Pile(card.suit.ordinal)) }

/** No card that is still on the table can need this one as its place. */
private fun SolitaireBoard.isSafe(card: SolitaireCard): Boolean =
    card.rank <= 2 || SolitaireSuit.entries.all { it.isRed == card.suit.isRed || piles[it.ordinal] >= card.rank - 1 }

/** Opens a closed card, the highest heap first, or empties a column for a king that waits. */
private fun SolitaireBoard.clearColumn(): SolitaireAction? {
    val (closed, open) = columns.indices.filter { columns[it].open.isNotEmpty() }.partition { columns[it].closed.isNotEmpty() }
    val kingWaits = columns.none { it.open.isEmpty() } &&
        ((stock + waste).any { it.rank == SolitaireGame.KING } || closed.any { columns[it].open[0].rank == SolitaireGame.KING })
    val wanted = closed.sortedByDescending { columns[it].closed.size } + if (kingWaits) open else emptyList()
    return wanted.firstNotNullOfOrNull { best(SolitairePlace.Column(it), columns[it].open.size) }
        ?: wanted.filter { goesUp(columns[it].open[0]) }.firstNotNullOfOrNull { best(SolitairePlace.Column(it), columns[it].open.size - 1) }
}

/** Moves the cards that lie on a card that goes up. */
private fun SolitaireBoard.uncover(): SolitaireAction? = columns.indices.firstNotNullOfOrNull { i ->
    val open = columns[i].open
    (1 until open.size).filter { goesUp(open[it - 1]) }.firstNotNullOfOrNull { best(SolitairePlace.Column(i), open.size - it) }
}

/** Brings a card back from its suit pile when that opens a closed card. */
private fun SolitaireBoard.bringBack(): SolitaireAction? = piles.indices.map { SolitairePlace.Pile(it) }.firstNotNullOfOrNull { pile ->
    cardsAt(pile).lastOrNull()?.takeIf { card -> columns.any { it.closed.isNotEmpty() && it.open[0].fits(card) } }
        ?.let(::columnsFor)?.firstOrNull()?.let { SolitaireAction.Move(pile, 1, it) }
}
