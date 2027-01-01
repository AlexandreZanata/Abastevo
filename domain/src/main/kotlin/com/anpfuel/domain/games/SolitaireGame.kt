package com.anpfuel.domain.games

/** The order of the suit piles on the table and of the rows of the picture sheet. */
enum class SolitaireSuit(val isRed: Boolean) { SPADES(false), HEARTS(true), DIAMONDS(true), CLUBS(false) }

/** [id] is 0..51: ace to king of each suit, in the order of [SolitaireSuit]. */
@JvmInline
value class SolitaireCard(val id: Int) {
    val suit: SolitaireSuit get() = SolitaireSuit.entries[id / SolitaireGame.KING]

    /** 1 for the ace, 13 for the king. */
    val rank: Int get() = id % SolitaireGame.KING + 1

    internal fun fits(onto: SolitaireCard): Boolean = rank == onto.rank - 1 && suit.isRed != onto.suit.isRed

    companion object {
        fun of(rank: Int, suit: SolitaireSuit): SolitaireCard = SolitaireCard(suit.ordinal * SolitaireGame.KING + rank - 1)
    }
}

sealed interface SolitairePlace {
    data object Stock : SolitairePlace
    data object Waste : SolitairePlace

    /** [index] is the ordinal of its [SolitaireSuit]. */
    data class Pile(val index: Int) : SolitairePlace
    data class Column(val index: Int) : SolitairePlace
}

sealed interface SolitaireAction {
    /** Turns one card, or turns the waste over when the stock is empty. */
    data object Draw : SolitaireAction
    data class Move(val from: SolitairePlace, val count: Int, val to: SolitairePlace) : SolitaireAction
}

/** Both lists start with the card that lies deepest. The open cards always form one run. */
data class SolitaireColumn(val closed: List<SolitaireCard>, val open: List<SolitaireCard>)

/** B-BR-GAME-30 to 32: Klondike, one card at a time. A forbidden action returns null. */
@ConsistentCopyVisibility
data class SolitaireGame internal constructor(
    val seed: Int,
    val seconds: Int,
    internal val actions: List<SolitaireAction>,
    internal val board: SolitaireBoard,
) : SavedGame {
    val columns: List<SolitaireColumn> get() = board.columns

    /** The last card is the next one to turn. */
    val stock: List<SolitaireCard> get() = board.stock

    /** The last card is the one that shows. */
    val waste: List<SolitaireCard> get() = board.waste

    /** How many cards each suit pile has, which is also the rank of its top card. */
    val piles: List<Int> get() = board.piles
    val points: Int get() = board.points
    val moves: Int get() = actions.size
    override val isStarted: Boolean get() = actions.isNotEmpty()
    override val isOver: Boolean get() = piles.all { it == KING }

    /** "Terminar" can be offered: see [finishStep]. */
    val canFinish: Boolean get() = !isOver && columns.all { it.closed.isEmpty() }

    fun play(action: SolitaireAction): SolitaireGame? {
        if (actions.size == MAX_ACTIONS) return null
        return board.play(action)?.let { copy(actions = actions + action, board = it) }
    }

    fun draw(): SolitaireGame? = play(SolitaireAction.Draw)

    fun move(from: SolitairePlace, count: Int, to: SolitairePlace): SolitaireGame? = play(SolitaireAction.Move(from, count, to))

    /** The points and the moves go back, the seconds do not. */
    fun undo(): SolitaireGame? {
        if (actions.isEmpty()) return null
        val left = actions.dropLast(1)
        return replay(seed, left)?.let { copy(actions = left, board = it) }
    }

    /** More time played. The clock stops with the last card. */
    fun plus(seconds: Int): SolitaireGame =
        if (isOver || seconds <= 0) this else copy(seconds = minOf(this.seconds + minOf(seconds, MAX_SECONDS), MAX_SECONDS))

    /** The cards of a place that a player can take: the open ones of a column, the top one of the waste or of a suit pile. */
    fun cardsAt(place: SolitairePlace): List<SolitaireCard> = board.cardsAt(place)

    /** [index] is a position in [cardsAt]: that card and all that lie on it go together. */
    fun canTake(from: SolitairePlace, index: Int): Boolean = index in cardsAt(from).indices

    private fun count(from: SolitairePlace, index: Int): Int = if (canTake(from, index)) cardsAt(from).size - index else 0

    /** Every place where the rules let this card or run go, suit pile first. */
    fun targets(from: SolitairePlace, index: Int): List<SolitairePlace> = board.targets(from, count(from, index))

    /**
     * What one touch does: draws at the stock, else sends the card or run to its best place. A card on a suit pile is
     * already at its best place, so only dragging or a [hint] brings it back. Any card that the hint on the table marks
     * does what the hint says.
     */
    fun touch(place: SolitairePlace, index: Int, hint: SolitaireAction? = null): SolitaireAction? = when {
        hint is SolitaireAction.Move && hint.from == place && count(place, index) in 1..hint.count -> hint
        place == SolitairePlace.Stock -> SolitaireAction.Draw.takeIf { stock.isNotEmpty() || waste.isNotEmpty() }
        place is SolitairePlace.Pile -> null
        else -> board.best(place, count(place, index))
    }

    /**
     * The card to name to a player who does not see the table: the top one now, where the last action or its undo since
     * [before] turned a card, took cards away or, when it did neither, brought one back.
     */
    fun news(before: SolitaireGame): SolitaireSpot? {
        fun grown(i: Int) = columns[i].run { closed.size + open.size } - before.columns[i].run { closed.size + open.size }
        if (waste != before.waste) return SolitaireSpot(SolitairePlace.Waste, 0)
        val column = columns.indices.firstOrNull { grown(it) < 0 } ?: columns.indices.firstOrNull { grown(it) > 0 } ?: return null
        return SolitaireSpot(SolitairePlace.Column(column), maxOf(columns[column].open.size - 1, 0))
    }

    /** A useful action, or null when none is left in the columns and in a whole turn of the stock. */
    fun hint(): SolitaireAction? = board.hint()

    /** The next action of "Terminar", or null when it cannot be offered. */
    fun finishStep(): SolitaireAction? = if (canFinish) board.finishStep() else null

    override fun encode(): String = actions.joinToString("", "$VERSION;${seed.toUInt()};$seconds;") { it.code }

    companion object {
        internal const val KING = 13
        private const val VERSION = "1"
        private const val MAX_TEXT = 200_000
        private const val MAX_SECONDS = 9_999_999

        /** Keeps the longest saved text under [MAX_TEXT]. */
        private const val MAX_ACTIONS = 60_000

        fun start(seed: Int): SolitaireGame = SolitaireGame(seed, 0, emptyList(), SolitaireBoard.deal(seed))

        fun decode(text: String): SolitaireGame? {
            if (text.length > MAX_TEXT) return null
            val parts = text.split(";", limit = 4)
            if (parts.size != 4 || parts[0] != VERSION) return null
            val seed = parts[1].toUIntOrNull()?.toInt() ?: return null
            val seconds = parts[2].toIntOrNull()?.takeIf { it in 0..MAX_SECONDS } ?: return null
            val actions = solitaireActions(parts[3])?.takeIf { it.size <= MAX_ACTIONS } ?: return null
            val game = SolitaireGame(seed, seconds, actions, replay(seed, actions) ?: return null)
            return game.takeIf { it.encode() == text }
        }

        private fun replay(seed: Int, actions: List<SolitaireAction>): SolitaireBoard? =
            actions.fold(SolitaireBoard.deal(seed) as SolitaireBoard?) { board, action -> board?.play(action) }
    }
}

/** The cards on the table, without the history. */
internal data class SolitaireBoard(
    val columns: List<SolitaireColumn>,
    val stock: List<SolitaireCard>,
    val waste: List<SolitaireCard>,
    val piles: List<Int>,
    val points: Int,
) {
    fun play(action: SolitaireAction): SolitaireBoard? = when (action) {
        SolitaireAction.Draw -> when {
            stock.isNotEmpty() -> copy(stock = stock.dropLast(1), waste = waste + stock.last())
            waste.isNotEmpty() -> copy(stock = waste.reversed(), waste = emptyList())
            else -> null
        }
        is SolitaireAction.Move -> move(action.from, action.count, action.to)
    }

    fun cardsAt(place: SolitairePlace): List<SolitaireCard> = when (place) {
        SolitairePlace.Stock -> emptyList()
        SolitairePlace.Waste -> waste.takeLast(1)
        is SolitairePlace.Pile -> piles.getOrNull(place.index)?.takeIf { it > 0 }
            ?.let { listOf(SolitaireCard.of(it, SolitaireSuit.entries[place.index])) }.orEmpty()
        is SolitairePlace.Column -> columns.getOrNull(place.index)?.open.orEmpty()
    }

    fun targets(from: SolitairePlace, count: Int): List<SolitairePlace> {
        val cards = cardsAt(from)
        if (count !in 1..cards.size) return emptyList()
        val card = cards[cards.size - count]
        val pile = SolitairePlace.Pile(card.suit.ordinal).takeIf { count == 1 && goesUp(card) }
        return listOfNotNull(pile) + columnsFor(card)
    }

    /** The next card of its suit pile. */
    fun goesUp(card: SolitaireCard): Boolean = card.rank == piles[card.suit.ordinal] + 1

    fun columnsFor(card: SolitaireCard): List<SolitairePlace> = columns.indices.filter { i ->
        val last = columns[i].open.lastOrNull()
        if (last == null) card.rank == SolitaireGame.KING else card.fits(last)
    }.map { SolitairePlace.Column(it) }

    /**
     * B-BR-GAME-32. Whether a closed card opens depends on what leaves, never on the column that receives, so the
     * columns count from the left. One empty column for another is no progress and is left to dragging.
     */
    fun best(from: SolitairePlace, count: Int): SolitaireAction.Move? {
        val leavesEmpty = from is SolitairePlace.Column && columns.getOrNull(from.index)?.let { it.closed.isEmpty() && it.open.size == count } == true
        return targets(from, count)
            .firstOrNull { !leavesEmpty || it !is SolitairePlace.Column || columns[it.index].open.isNotEmpty() }
            ?.let { SolitaireAction.Move(from, count, it) }
    }

    /** B-BR-GAME-31. The points never go below zero: a card that leaves a suit pile brought its 10 before. */
    private fun move(from: SolitairePlace, count: Int, to: SolitairePlace): SolitaireBoard? {
        if (to !in targets(from, count)) return null
        val run = cardsAt(from).takeLast(count)
        val columns = columns.toMutableList()
        val piles = piles.toMutableList()
        var points = points
        if (from is SolitairePlace.Column) {
            val (closed, open) = columns[from.index]
            val opens = open.size == count && closed.isNotEmpty()
            columns[from.index] = if (opens) SolitaireColumn(closed.dropLast(1), closed.takeLast(1)) else SolitaireColumn(closed, open.dropLast(count))
            if (opens) points += 5
        }
        if (from is SolitairePlace.Pile) {
            piles[from.index]--
            points -= 10
        }
        if (to is SolitairePlace.Column) {
            columns[to.index] = columns[to.index].let { it.copy(open = it.open + run) }
            if (from == SolitairePlace.Waste) points += 5
        }
        if (to is SolitairePlace.Pile) {
            piles[to.index]++
            points += 10
        }
        return SolitaireBoard(columns, stock, if (from == SolitairePlace.Waste) waste.dropLast(1) else waste, piles, points)
    }

    companion object {
        private const val COLUMNS = 7

        fun deal(seed: Int): SolitaireBoard = deal(GameRandom(seed).shuffled((0 until 52).map(::SolitaireCard)))

        /** Row by row from the left, the last card of each column open. The rest is the stock. */
        fun deal(deck: List<SolitaireCard>): SolitaireBoard {
            val columns = List(COLUMNS) { mutableListOf<SolitaireCard>() }
            var next = 0
            for (row in 0 until COLUMNS) for (column in row until COLUMNS) columns[column] += deck[next++]
            return SolitaireBoard(columns.map { SolitaireColumn(it.dropLast(1), it.takeLast(1)) }, deck.drop(next), emptyList(), listOf(0, 0, 0, 0), 0)
        }
    }
}

/** Waste, suit piles, columns. The stock never takes part in a move. */
private const val PLACES = "wSHDC1234567"
private const val COUNTS = "123456789abcd"

/** "d", or three signs: from, to and how many cards. */
internal val SolitaireAction.code: String
    get() = when (this) {
        SolitaireAction.Draw -> "d"
        is SolitaireAction.Move -> "${from.code}${to.code}${COUNTS[count - 1]}"
    }

internal val SolitairePlace.code: String
    get() = when (this) {
        SolitairePlace.Stock -> "d"
        SolitairePlace.Waste -> "w"
        is SolitairePlace.Pile -> "${PLACES[index + 1]}"
        is SolitairePlace.Column -> "${PLACES[index + 5]}"
    }

internal fun solitaireActions(text: String): List<SolitaireAction>? {
    val actions = mutableListOf<SolitaireAction>()
    var at = 0
    while (at < text.length) {
        if (text[at] == 'd') {
            actions += SolitaireAction.Draw
            at++
            continue
        }
        if (at + 3 > text.length) return null
        val from = solitairePlace(text[at]) ?: return null
        val to = solitairePlace(text[at + 1]) ?: return null
        val count = COUNTS.indexOf(text[at + 2]) + 1
        if (count == 0) return null
        actions += SolitaireAction.Move(from, count, to)
        at += 3
    }
    return actions
}

private fun solitairePlace(code: Char): SolitairePlace? = when (val i = PLACES.indexOf(code)) {
    -1 -> null
    0 -> SolitairePlace.Waste
    in 1..4 -> SolitairePlace.Pile(i - 1)
    else -> SolitairePlace.Column(i - 5)
}
