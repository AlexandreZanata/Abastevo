package com.anpfuel.app.games

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.systemGestureExclusion
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Loop
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.withTransform
import androidx.compose.ui.graphics.painter.Painter
import androidx.compose.ui.input.pointer.AwaitPointerEventScope
import androidx.compose.ui.input.pointer.PointerId
import androidx.compose.ui.input.pointer.PointerInputChange
import androidx.compose.ui.input.pointer.PointerInputScope
import androidx.compose.ui.input.pointer.changedToDown
import androidx.compose.ui.input.pointer.changedToUp
import androidx.compose.ui.input.pointer.isOutOfBounds
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.sp
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.ManropeFontFamily
import com.anpfuel.domain.games.GameTableFit
import com.anpfuel.domain.games.SolitaireAction
import com.anpfuel.domain.games.SolitaireGame
import com.anpfuel.domain.games.SolitairePlace
import com.anpfuel.domain.games.SolitaireSpot
import com.anpfuel.domain.games.SolitaireTable

private val TableGround = tableLight(0f to Color(0xFF1A7A55), 0.48f to Color(0xFF0E5B3E), 1f to Color(0xFF083A28))
private val LabelStyle = TextStyle(fontFamily = ManropeFontFamily, fontWeight = FontWeight.Bold, color = Color(0xFFFBEFD0), textAlign = TextAlign.Center)
private val CountStyle = TextStyle(fontFamily = ManropeFontFamily, fontWeight = FontWeight.ExtraBold, color = GameColors.Ink, fontSize = 17.sp, letterSpacing = (-0.5).sp)

/**
 * The cards on their cloth. [spoken] is the [status] for TalkBack. [onTouch] is a touch of a place and tells if a card left
 * it; [onMove] is a card that was taken to another place.
 */
@Composable
internal fun SolitaireTray(
    game: SolitaireGame,
    motion: SolitaireMotion,
    hint: SolitaireAction?,
    status: String,
    spoken: String,
    still: Boolean,
    onTouch: (SolitaireSpot) -> Boolean,
    onMove: (SolitaireAction) -> Unit,
) = GameTable(SolitaireTable.TITLE, SolitaireTable.BOARD, Modifier.background(TableGround)) {
    GameHeading(stringResource(R.string.game_solitaire_heading), SolitaireTable.LETTERING_TOP, 44f, 42f, Color(0xFF03261A), width = 372f)
    GameStatus(
        status, SolitaireTable.INSTRUCTION_TOP, height = 22f, color = Color(0xFFFFF1CC),
        modifier = Modifier.semantics(mergeDescendants = true) { contentDescription = spoken; liveRegion = LiveRegionMode.Polite },
    )
    Sprite(R.drawable.game_solitaire_tray, 0f, SolitaireTable.PICTURE_TOP, 412f, SolitaireTable.PICTURE_HEIGHT)
    Label(R.string.game_solitaire_stock, SolitaireTable.left(SolitairePlace.Stock) + SolitaireTable.CARD_WIDTH / 2, 55f)
    Label(R.string.game_solitaire_waste, SolitaireTable.left(SolitairePlace.Waste) + SolitaireTable.CARD_WIDTH / 2, 55f)
    Label(R.string.game_solitaire_piles, SolitaireTable.PILES_CENTER, 220f)

    val resources = LocalContext.current.resources
    val pictures = remember(resources) { SolitairePictures(resources) }
    val seats = remember(game) { SolitaireSeats(game) }
    val marks = remember(game, hint) { hint?.let { solitaireMarks(game, it) } }
    val measurer = rememberTextMeasurer()
    val number = remember(game.stock.size, LocalDensity.current) { measurer.measure("${game.stock.size}", CountStyle) }
    val again = icon(Icons.Filled.Loop).takeIf { game.stock.isEmpty() }
    val table = top
    val now by rememberUpdatedState(game)
    val touch by rememberUpdatedState(onTouch)
    val move by rememberUpdatedState(onMove)
    val hands = LocalGameHands.current
    Canvas(
        Modifier.fillMaxSize().testTag("game_table").systemGestureExclusion { backExclusion(it, table) }
            .pointerInput(motion, table, still) { solitaireTouches(motion, table, still, hands, { now }, { touch(it) }, { move(it) }) },
    ) {
        motion.frame
        val unit = density
        withTransform({ scale(unit, unit, Offset.Zero); translate(0f, -table) }) { cards(game, seats, motion, marks, pictures, number, again) }
    }
    SolitaireNodes(game, hint, { onTouch(it) }, onMove)
}

@Composable
private fun GameTableScope.Label(text: Int, center: Float, width: Float) =
    FittedText(stringResource(text), LabelStyle, 14f, Modifier.at(center - width / 2, SolitaireTable.LABEL_TOP, width, 18f).clearAndSetSemantics {})

private fun DrawScope.cards(
    game: SolitaireGame, seats: SolitaireSeats, motion: SolitaireMotion, marks: SolitaireMarks?,
    pictures: SolitairePictures, number: TextLayoutResult, again: Painter?,
) {
    val held = motion.held
    val lit = held?.targets ?: marks?.places.orEmpty()
    lit.forEach { solitaireGlow(it) }
    SolitaireHeaps.forEachIndexed { i, place ->
        val x = SolitaireTable.left(place)
        val top = seats.heaps[i].lastOrNull { !motion.isAway(it) }
        if (top == null) {
            solitaireEmptyPlace(pictures, place, x, SolitaireTable.ROW_TOP)
        } else {
            solitaireEdges(SolitaireTable.edges(game, place), x, SolitaireTable.ROW_TOP)
            solitaireCard(pictures, top, place != SolitairePlace.Stock, x, SolitaireTable.ROW_TOP)
        }
        if (place == SolitairePlace.Stock && (top != null || game.waste.isNotEmpty())) solitaireDisc(number, again, x, SolitaireTable.ROW_TOP)
    }
    seats.columns.forEachIndexed { i, cards ->
        val place = SolitairePlace.Column(i)
        if (cards.all(motion::isAway)) solitaireEmptyPlace(pictures, place, SolitaireTable.left(place), SolitaireTable.COLUMN_TOP)
        cards.forEach { card -> if (!motion.isAway(card)) seats[card].let { solitaireCard(pictures, card, it.open, it.x, it.y) } }
    }
    lit.forEach { solitaireRing(it) }
    if (held == null) marks?.arrow?.let { solitaireArrow(it) }
    motion.slides.forEach { solitaireCard(pictures, it.card, it.open, it.x, it.y, it.width) }
    held?.cards?.forEach { card -> seats[card].let { solitaireCard(pictures, card, true, it.x + motion.heldBy.x, it.y + motion.heldBy.y) } }
}

/** Drags of the first and the last column start where the phone listens for "back". It gives a page 200 dp of each side for this. */
private fun backExclusion(table: LayoutCoordinates, top: Float): Rect {
    val unit = table.size.width / GameTableFit.WIDTH
    val y = (SolitaireTable.COLUMN_TOP - top) * unit
    return Rect(0f, y, table.size.width.toFloat(), y + 200 * unit)
}

/** A finger on the table since [start], in units, that did nothing yet. */
private class RestingFinger(val start: Offset, val spot: SolitaireSpot)

/**
 * A tap at any speed is a touch; a finger that goes on takes the card and all that lie on it. The first finger that does one
 * of these plays. The others on the table then, like the thumb of the hand that holds the phone, do nothing any more. A button
 * does the same to them.
 */
private suspend fun PointerInputScope.solitaireTouches(
    motion: SolitaireMotion, top: Float, still: Boolean, hands: GameHands,
    game: () -> SolitaireGame, onTouch: (SolitaireSpot) -> Boolean, onMove: (SolitaireAction) -> Unit,
) = awaitPointerEventScope {
    val resting = mutableMapOf<PointerId, RestingFinger>()
    hands.rest = resting::clear
    // The second tap of a double touch would play the card that comes to light under the first one.
    var left: SolitairePlace? = null
    var again = 0L
    while (true) for (change in awaitPointerEvent().changes) {
        val at = change.position / density
        if (change.changedToDown()) {
            val spot = SolitaireTable.hit(game(), at.x, at.y + top)
            if (spot != null && (spot.place != left || change.uptimeMillis >= again)) resting[change.id] = RestingFinger(at, spot)
        }
        val finger = resting[change.id] ?: continue
        val takes = game().canTake(finger.spot.place, finger.spot.index)
        when {
            // The system took the finger away, or it left the table.
            change.isConsumed || !takes && change.isOutOfBounds(size, Size.Zero) -> resting -= change.id
            change.changedToUp() -> {
                resting.clear()
                left = finger.spot.place.takeIf { onTouch(finger.spot) }
                again = change.uptimeMillis + viewConfiguration.doubleTapTimeoutMillis
            }
            takes && (at - finger.start).getDistance() > SolitaireTable.SLIP -> {
                resting.clear()
                solitaireDrag(change, finger, motion, still, game)?.let(onMove)
            }
        }
    }
}

/** Takes the cards along with their finger until it leaves. Returns what it did with them. */
private suspend fun AwaitPointerEventScope.solitaireDrag(
    first: PointerInputChange, finger: RestingFinger, motion: SolitaireMotion, still: Boolean, game: () -> SolitaireGame,
): SolitaireAction? {
    val (place, index) = finger.spot
    val seats = SolitaireSeats(game())
    val held = SolitaireHeld(game().cardsAt(place).drop(index), game().targets(place, index).map { seats.outline(it) })
    motion.take(held)
    try {
        var change = first
        while (!change.isConsumed) {
            motion.heldBy = change.position / density - finger.start
            if (change.changedToUp()) {
                // An action from elsewhere, such as "Desfazer" with another finger, takes the cards out of the hand.
                if (motion.held !== held) return null
                val seat = seats[held.cards.first()]
                val to = SolitaireTable.drop(game(), place, index, seat.x + motion.heldBy.x, seat.y + motion.heldBy.y)
                return to?.let { SolitaireAction.Move(place, held.cards.size, it) }
            }
            change.consume()
            change = awaitPointerEvent().changes.firstOrNull { it.id == first.id } ?: return null
        }
        return null
    } finally {
        motion.letGo(game(), still)
    }
}
