package com.anpfuel.domain.games

/** All that one side may know (B-BR-GAME-51): its own hand, the table, the two counts and what the other side showed. */
internal data class DominoView(
    val hand: List<DominoTile>,
    val chain: List<DominoLink>,
    val openingTile: DominoTile?,
    val pileCount: Int,
    val otherCount: Int,
    /** See [DominoSeat.could]. */
    val otherCould: List<Int>,
)

/** The reasoning of the phone, also used for the hint. It gets a [DominoView], so it cannot look at a hidden tile. */
internal object DominoPhone {
    private const val PIPS = 2
    private const val DOUBLE = 4
    private const val FOLLOW = 2
    private const val VARIETY = 2
    private const val RISK = 40
    private const val BLOCK = 10

    /** The best tile that fits; of equal ones the first in the hand, at the left end. */
    fun choose(view: DominoView): DominoMove {
        var best: DominoMove? = null
        var most = Int.MIN_VALUE
        for (tile in view.hand) for (end in dominoEnds(tile, view.chain, view.openingTile)) {
            val score = score(view, tile, end)
            if (best == null || score > most) {
                best = DominoMove.Play(tile, end)
                most = score
            }
        }
        return best ?: if (view.pileCount > 0) DominoMove.Draw else DominoMove.Pass
    }

    private fun score(view: DominoView, tile: DominoTile, end: DominoEnd): Int {
        val rest = view.hand - tile
        if (rest.isEmpty()) return Int.MAX_VALUE
        val left = view.chain.firstOrNull()?.left ?: tile.a
        val right = view.chain.lastOrNull()?.right ?: tile.b
        val open = when {
            view.chain.isEmpty() -> setOf(left, right)
            end == DominoEnd.LEFT -> setOf(tile.other(left), right)
            else -> setOf(left, tile.other(right))
        }
        val unseen = DominoTile.ALL.filter { it !in view.hand && view.chain.none { link -> link.tile == it } }
        val follow = rest.count { mine -> open.any(mine::has) }
        val hidden = open.map { number -> unseen.count { it.has(number) } }
        if (follow == 0 && hidden.all { it == 0 }) {
            // This closes the round: good when the other hand should have more points.
            val theirs = unseen.sumOf { it.pips } * view.otherCount
            return BLOCK * (theirs - rest.sumOf { it.pips } * unseen.size) / unseen.size
        }
        // Thousandths of a tile that the other side should have for the open ends.
        val risk = open.zip(hidden).sumOf { (number, count) -> 1000 * count * view.otherCould[number] / unseen.size }
        val variety = rest.flatMap { listOf(it.a, it.b) }.toSet().size
        return PIPS * tile.pips + (if (tile.isDouble) DOUBLE else 0) + FOLLOW * follow + VARIETY * variety - RISK * risk / 1000
    }
}
