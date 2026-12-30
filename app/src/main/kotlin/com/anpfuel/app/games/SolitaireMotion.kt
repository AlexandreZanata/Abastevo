package com.anpfuel.app.games

import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.MotionDurationScale
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.util.lerp
import com.anpfuel.domain.games.SolitaireCard
import com.anpfuel.domain.games.SolitaireGame
import com.anpfuel.domain.games.SolitairePlace
import com.anpfuel.domain.games.SolitaireSpot
import com.anpfuel.domain.games.SolitaireSuit
import com.anpfuel.domain.games.SolitaireTable
import kotlin.math.PI
import kotlin.math.abs
import kotlin.math.sin
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch

/** The upper row of the table. */
internal val SolitaireHeaps: List<SolitairePlace> =
    listOf(SolitairePlace.Stock, SolitairePlace.Waste) + SolitaireSuit.entries.map { SolitairePlace.Pile(it.ordinal) }

/** Where a card lies, in units of the table, and which side shows. */
internal data class SolitaireSeat(val place: SolitairePlace, val x: Float, val y: Float, val open: Boolean)

/** The seats of all the cards of a game. */
internal class SolitaireSeats(game: SolitaireGame) {
    /** The cards of each of [SolitaireHeaps], the deepest first. */
    val heaps: List<List<SolitaireCard>> =
        listOf(game.stock, game.waste) + SolitaireSuit.entries.map { suit -> List(game.piles[suit.ordinal]) { SolitaireCard.of(it + 1, suit) } }
    val columns: List<List<SolitaireCard>> = game.columns.map { it.closed + it.open }
    private val seats = HashMap<SolitaireCard, SolitaireSeat>()

    init {
        SolitaireHeaps.forEachIndexed { i, place ->
            val seat = SolitaireSeat(place, SolitaireTable.left(place), SolitaireTable.ROW_TOP, place != SolitairePlace.Stock)
            heaps[i].forEach { seats[it] = seat }
        }
        columns.forEachIndexed { i, cards ->
            val place = SolitairePlace.Column(i)
            val tops = SolitaireTable.tops(game.columns[i])
            cards.forEachIndexed { k, card -> seats[card] = SolitaireSeat(place, SolitaireTable.left(place), tops[k], k >= game.columns[i].closed.size) }
        }
    }

    /** In the order of drawing. */
    val cards: List<SolitaireCard> = heaps.flatten() + columns.flatten()

    operator fun get(card: SolitaireCard): SolitaireSeat = seats.getValue(card)

    /** A card inside a heap cannot be seen. */
    fun shows(card: SolitaireCard): Boolean = this[card].place is SolitairePlace.Column || heaps.any { it.lastOrNull() == card }

    /** The outline of the last [count] cards of a place, or of the place itself when it is empty. */
    fun outline(place: SolitairePlace, count: Int = 1): Rect {
        val cards = if (place is SolitairePlace.Column) columns[place.index].takeLast(count) else emptyList()
        val row = if (place is SolitairePlace.Column) SolitaireTable.COLUMN_TOP else SolitaireTable.ROW_TOP
        val left = SolitaireTable.left(place)
        return Rect(
            left, cards.firstOrNull()?.let { this[it].y } ?: row,
            left + SolitaireTable.CARD_WIDTH, (cards.lastOrNull()?.let { this[it].y } ?: row) + SolitaireTable.CARD_HEIGHT,
        )
    }
}

/** A card on its way. [x], [y], [open] and [width] are what the last frame showed. */
internal class SolitaireSlide(val card: SolitaireCard, private val from: SolitaireSeat, private val to: SolitaireSeat, private val shakes: Boolean = false) {
    private var start = -1L
    val travels: Boolean get() = from.place != to.place
    var x = from.x
        private set
    var y = from.y
        private set
    var open = from.open
        private set

    /** Part of the width that shows while the card turns over. */
    var width = 1f
        private set

    /** Returns false at the end. */
    fun step(time: Long, duration: Float): Boolean {
        if (start < 0) start = time
        val part = if (duration > 0) (time - start) / duration else 1f
        if (part >= 1) return false
        val way = FastOutSlowInEasing.transform(part)
        x = lerp(from.x, to.x, way) + if (shakes) 4 * (1 - part) * sin(6 * PI.toFloat() * part) else 0f
        y = lerp(from.y, to.y, way)
        if (from.open != to.open) {
            open = if (way < 0.5f) from.open else to.open
            width = abs(1 - 2 * way)
        }
        return true
    }
}

/** The cards under the finger and the outlines of the places that take them. */
internal class SolitaireHeld(val cards: List<SolitaireCard>, val targets: List<Rect>)

/**
 * The cards that are not at their seats: on their way after an action, or under the finger. The game is always ahead of
 * the picture, so a new action only gives the cards another destination from where they are.
 */
internal class SolitaireMotion(private val scope: CoroutineScope) {
    /** The last one is on top. */
    var slides = emptyList<SolitaireSlide>()
        private set

    /** Changes with every frame of a movement; whoever draws the cards reads it. */
    var frame by mutableLongStateOf(0L)
        private set
    var isMoving by mutableStateOf(false)
        private set
    var held by mutableStateOf<SolitaireHeld?>(null)
        private set
    var heldBy by mutableStateOf(Offset.Zero)

    fun isAway(card: SolitaireCard): Boolean = slides.any { it.card == card } || held?.let { card in it.cards } == true

    /** Sends every card that changed its seat there; without motion they are there at once. */
    fun follow(old: SolitaireGame, new: SolitaireGame, still: Boolean) {
        held = null
        if (still) {
            slides = emptyList()
            return
        }
        val before = SolitaireSeats(old)
        val after = SolitaireSeats(new)
        start(
            after.cards.filter { before[it] != after[it] && (before.shows(it) || after.shows(it)) }
                .map { SolitaireSlide(it, now(it, before[it]), after[it]) },
        )
    }

    fun shake(game: SolitaireGame, spot: SolitaireSpot) {
        val seats = SolitaireSeats(game)
        start(game.cardsAt(spot.place).drop(spot.index).map { SolitaireSlide(it, now(it, seats[it]), seats[it], shakes = true) })
    }

    fun take(cards: SolitaireHeld) {
        slides = slides.filter { it.card !in cards.cards }
        heldBy = Offset.Zero
        held = cards
    }

    /** The cards go back, unless an action sends them to another place now. */
    fun letGo(game: SolitaireGame, still: Boolean) {
        val cards = held?.cards ?: return
        held = null
        if (still) return
        val seats = SolitaireSeats(game)
        start(cards.map { card -> seats[card].let { SolitaireSlide(card, it.copy(x = it.x + heldBy.x, y = it.y + heldBy.y), it) } })
    }

    private fun now(card: SolitaireCard, seat: SolitaireSeat): SolitaireSeat =
        slides.find { it.card == card }?.let { seat.copy(x = it.x, y = it.y, open = it.open) } ?: seat

    /** Cards that only close up in their column go under the ones that travel. */
    private fun start(more: List<SolitaireSlide>) {
        val again = more.map { it.card }
        slides = (slides.filter { it.card !in again } + more).sortedBy { it.travels }
        if (isMoving || slides.isEmpty()) return
        isMoving = true
        val duration = NANOS * (scope.coroutineContext[MotionDurationScale]?.scaleFactor ?: 1f)
        scope.launch {
            while (slides.isNotEmpty()) withFrameNanos { time ->
                slides = slides.filter { it.step(time, duration) }
                frame = time
            }
            isMoving = false
        }
    }

    private companion object {
        const val NANOS = 200_000_000f
    }
}
