package com.anpfuel.app.games

import android.content.res.Resources
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.clipRect
import androidx.compose.ui.graphics.drawscope.withTransform
import androidx.compose.ui.graphics.painter.Painter
import androidx.compose.ui.res.imageResource
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.drawText
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import com.anpfuel.app.R
import com.anpfuel.domain.games.SolitaireAction
import com.anpfuel.domain.games.SolitaireCard
import com.anpfuel.domain.games.SolitaireGame
import com.anpfuel.domain.games.SolitairePlace
import com.anpfuel.domain.games.SolitaireTable
import kotlin.math.sqrt

// Everything here is drawn in units of the table, inside a scaled canvas.

/** The deck. A cell of 64 x 96 units has the card at [CARD] and its shadow around it; see kit/export.py. */
internal class SolitairePictures(resources: Resources) {
    private val load = { id: Int -> ImageBitmap.imageResource(resources, id).apply { asAndroidBitmap().setHasMipMap(true) } }
    val faces = load(R.drawable.game_solitaire_cards)
    val back = load(R.drawable.game_solitaire_back)
    val slots = listOf(R.drawable.game_solitaire_slot_s, R.drawable.game_solitaire_slot_h, R.drawable.game_solitaire_slot_d, R.drawable.game_solitaire_slot_c).map(load)
}

private val CARD = Offset(6f, 4f)
private val CELL = IntSize(64, 96)
private const val PIXELS = 3
private val CardSize = Size(SolitaireTable.CARD_WIDTH, SolitaireTable.CARD_HEIGHT)
private val CardCorner = CornerRadius(4.94f)

/** [width] is the part that shows while the card turns over. */
internal fun DrawScope.solitaireCard(pictures: SolitairePictures, card: SolitaireCard, open: Boolean, x: Float, y: Float, width: Float = 1f) = withTransform({
    translate(x - CARD.x, y - CARD.y)
    scale(width, 1f, Offset(CARD.x + SolitaireTable.CARD_WIDTH / 2, 0f))
}) {
    val from = if (open) IntOffset((card.rank - 1) * CELL.width * PIXELS, card.suit.ordinal * CELL.height * PIXELS) else IntOffset.Zero
    drawImage(if (open) pictures.faces else pictures.back, from, CELL * PIXELS, IntOffset.Zero, CELL)
}

/** The edges of the cards below the top one of a heap. */
internal fun DrawScope.solitaireEdges(count: Int, x: Float, y: Float) {
    for (i in count downTo 1) {
        val at = Offset(x + i * SolitaireTable.EDGE_X, y + i * SolitaireTable.EDGE_Y)
        drawRoundRect(Color(0xFF8A7443), at - Offset(0.6f, 0.6f), Size(CardSize.width + 1.2f, CardSize.height + 1.2f), CornerRadius(5.5f))
        drawRoundRect(Color(0xFFEBDDB9), at, CardSize, CardCorner)
    }
}

/** A place without a card: an empty suit pile has its picture, the others are only a dent in the cloth. */
internal fun DrawScope.solitaireEmptyPlace(pictures: SolitairePictures, place: SolitairePlace, x: Float, y: Float) {
    if (place is SolitairePlace.Pile) {
        val size = SolitaireTable.SLOT_SIZE.toInt()
        withTransform({ translate(x + SolitaireTable.SLOT_LEFT, y + SolitaireTable.SLOT_TOP) }) {
            drawImage(pictures.slots[place.index], dstSize = IntSize(size, size))
        }
    } else {
        drawRoundRect(Color(0x3D000000), Offset(x, y), CardSize, CardCorner)
    }
}

private const val DISC = SolitaireTable.COUNT_SIZE / 2
private val DiscShade = Brush.radialGradient(0.68f to Color(0x88000000), 1f to Color.Transparent, center = Offset(0f, 2f), radius = DISC + 6)
private val DiscLight = Brush.linearGradient(listOf(Color(0xFFFFFBF0), Color(0xFFEAD9AE)), Offset(-6f, -DISC), Offset(6f, DISC))

/** The disc on the stock with the number of its cards, or with [again] when the turned cards wait to go back. */
internal fun DrawScope.solitaireDisc(number: TextLayoutResult, again: Painter?, x: Float, y: Float) = withTransform({
    translate(x + SolitaireTable.COUNT_LEFT + DISC, y + SolitaireTable.COUNT_TOP + DISC)
}) {
    drawCircle(DiscShade, DISC + 6, Offset(0f, 2f))
    drawCircle(Color(0xFF5D0D05), DISC + 1.1f, Offset.Zero)
    drawCircle(GameColors.Yellow, DISC, Offset.Zero)
    drawCircle(DiscLight, DISC - 2.5f, Offset.Zero)
    // Letters and icons are sharp only in pixels.
    val pixel = 1 / density
    withTransform({ scale(pixel, pixel, Offset.Zero) }) {
        if (again == null) {
            drawText(number, topLeft = Offset(-number.size.width / 2f, -number.size.height / 2f))
        } else {
            val size = 24 / pixel
            withTransform({ translate(-size / 2, -size / 2) }) { with(again) { draw(Size(size, size), colorFilter = ColorFilter.tint(GameColors.Ink)) } }
        }
    }
}

/** Soft light around a marked place; it goes under the cards. */
internal fun DrawScope.solitaireGlow(place: Rect) = clipRect(
    SolitaireTable.TRAY_LEFT, SolitaireTable.TRAY_TOP, SolitaireTable.TRAY_LEFT + SolitaireTable.TRAY_WIDTH, SolitaireTable.TRAY_TOP + SolitaireTable.TRAY_HEIGHT,
) {
    Glow.forEachIndexed { i, strength ->
        val around = place.inflate(i / 2f)
        drawRoundRect(GameColors.Mark.copy(alpha = strength), around.topLeft, around.size, CornerRadius(CardCorner.x + i / 2f), Stroke(1f))
    }
}

/** A blur of 12 units, as lines of one unit that cover each other by half. The filter of Android for this needs version 9. */
private val Glow = FloatArray(36) { i ->
    val part = (i / 2f + 10) / 28
    1 - sqrt(part * part * (3 - 2 * part))
}

internal fun DrawScope.solitaireRing(place: Rect) {
    val edge = place.inflate(0.25f)
    drawRoundRect(GameColors.MarkEdge, edge.topLeft, edge.size, CornerRadius(CardCorner.x + 0.25f), Stroke(2.9f))
    drawRoundRect(GameColors.Mark, place.topLeft, place.size, CardCorner, Stroke(2.4f))
}

/** What a hint marks on the table. */
internal class SolitaireMarks(val places: List<Rect>, val arrow: Path?)

internal fun solitaireMarks(game: SolitaireGame, action: SolitaireAction): SolitaireMarks {
    val seats = SolitaireSeats(game)
    if (action !is SolitaireAction.Move) return SolitaireMarks(listOf(seats.outline(SolitairePlace.Stock)), null)
    val from = seats.outline(action.from, action.count)
    val to = seats.outline(action.to)
    return SolitaireMarks(listOf(from, to), arrow(seats, action, from, to))
}

/** From one column to another over free cloth. Where cards or the end of the tray are in the way, the two rings say enough. */
private fun arrow(seats: SolitaireSeats, move: SolitaireAction.Move, from: Rect, to: Rect): Path? {
    val start = (move.from as? SolitairePlace.Column)?.index ?: return null
    val end = (move.to as? SolitairePlace.Column)?.index ?: return null
    val low = maxOf(from.bottom, to.bottom)
    val between = minOf(start, end) + 1 until maxOf(start, end)
    if (low + 45 > SolitaireTable.TRAY_TOP + SolitaireTable.TRAY_HEIGHT || between.any { seats.outline(SolitairePlace.Column(it)).bottom > low + 9 }) return null
    val x = to.center.x
    return Path().apply {
        moveTo(from.center.x, from.bottom + 9)
        cubicTo(from.center.x, low + 40, x, low + 40, x, to.bottom + 20)
        moveTo(x - 9, to.bottom + 21)
        lineTo(x, to.bottom + 9)
        lineTo(x + 9, to.bottom + 21)
    }
}

internal fun DrawScope.solitaireArrow(arrow: Path) {
    fun line(color: Color, width: Float) = drawPath(arrow, color, style = Stroke(width, cap = StrokeCap.Round, join = StrokeJoin.Round))
    for (width in 21 downTo 11 step 2) line(GameColors.Mark.copy(alpha = 0.09f), width.toFloat())
    line(GameColors.MarkEdge, 9f)
    line(GameColors.Mark, 5f)
}
