package com.anpfuel.app.games

import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.foundation.Canvas
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.lerp
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.Shadow
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.withTransform
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.imageResource
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.TextMeasurer
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.drawText
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.sp
import com.anpfuel.app.R
import com.anpfuel.domain.games.TilesGame
import com.anpfuel.domain.games.TilesMove
import com.anpfuel.domain.games.TilesTable
import kotlin.math.PI
import kotlin.math.roundToInt
import kotlin.math.sin

/**
 * The plates and the arrow of the hint, on the place of the tray. [motion] goes from 0 to 1 while the last move is
 * shown: the plates slide, then the joined ones pop and the new one grows. Only the drawing reads it.
 */
@Composable
internal fun TilesPlates(game: TilesGame, hint: TilesMove?, motion: () -> Float, modifier: Modifier) {
    val pictures = PICTURES.map { ImageBitmap.imageResource(it) }
    val measurer = rememberTextMeasurer(cacheSize = 0)
    val unit = LocalDensity.current.density
    val faces = remember(measurer) { mutableMapOf<Int, Face>() }
    val joined = remember(game) { game.slides.filter { it.joined }.mapTo(mutableSetOf()) { it.to } }

    fun place(cell: Int) = Offset(TilesTable.plateX(cell) - TilesTable.TRAY_X, TilesTable.plateY(cell) - TilesTable.TRAY_Y) * unit

    fun DrawScope.plate(value: Int, at: Offset, size: Float = 1f) {
        val face = faces.getOrPut(value) { Face(value, pictures, measurer, unit) }
        withTransform({
            translate(at.x, at.y)
            scale(size, size, pivot = Offset(face.side / 2f, face.side / 2f))
        }) {
            drawImage(face.picture, dstSize = IntSize(face.side, face.side))
            drawText(face.number, topLeft = face.place)
        }
    }

    Canvas(modifier) {
        val time = motion()
        if (time < SLIDE) {
            val way = FastOutSlowInEasing.transform(time / SLIDE)
            game.slides.forEach { plate(it.value, lerp(place(it.from), place(it.to), way)) }
        } else {
            val rest = (time - SLIDE) / (1 - SLIDE)
            game.board.forEachIndexed { cell, value ->
                val size = when (cell) {
                    in game.entered -> rest
                    in joined -> 1 + POP * sin(PI * rest).toFloat()
                    else -> 1f
                }
                if (value != 0) plate(value, place(cell), size)
            }
        }
        hint?.let { arrow(it, unit) }
    }
}

/** A plate with its number, laid out once for each value and size of the table. */
private class Face(value: Int, pictures: List<ImageBitmap>, measurer: TextMeasurer, unit: Float) {
    /** Above 2048 every plate has the black and gold of 2048, with a smaller number. */
    val picture = pictures[(value.countTrailingZeroBits() - 1).coerceAtMost(pictures.lastIndex)]
    val side = (TilesTable.PLATE_SIZE * unit).roundToInt()
    val number: TextLayoutResult = measurer.measure(
        "$value",
        TextStyle(
            color = when (value) {
                2, 4 -> Color(0xFF7A2417)
                8, 16 -> Color(0xFF3A1406)
                32 -> Color(0xFF240B03)
                else -> Color(0xFFFFF4DA)
            },
            fontFamily = SignFontFamily, fontWeight = FontWeight.Bold,
            fontSize = TilesTable.numberSize(value).sp, letterSpacing = (-1).sp,
            shadow = if (value <= 32) Shadow(Color(0x88FFFFFF), Offset(0f, unit)) else Shadow(Color(0x66000000), Offset(0f, 2 * unit), 1.5f * unit),
        ),
        softWrap = false, maxLines = 1,
    )
    val place = Offset(
        side / 2f + TilesTable.numberShift(value) * unit - number.size.width / 2f,
        side / 2f - TilesTable.NUMBER_RISE * unit - number.size.height / 2f,
    )
}

/** Its head and its shaft stay in the bands between the numbers, whatever the direction. */
private fun DrawScope.arrow(move: TilesMove, unit: Float) = withTransform({
    translate(center.x, center.y)
    rotate(
        when (move) {
            TilesMove.RIGHT -> 0f
            TilesMove.DOWN -> 90f
            TilesMove.LEFT -> 180f
            TilesMove.UP -> 270f
        },
        pivot = Offset.Zero,
    )
    scale(unit, unit, pivot = Offset.Zero)
}) {
    drawPath(ARROW, GameColors.MarkEdge, style = Stroke(8f, join = StrokeJoin.Round))
    drawPath(ARROW, GameColors.Mark, style = Stroke(2f, join = StrokeJoin.Round))
    drawPath(ARROW, GameColors.Mark)
}

/** To the right, in units around the middle of the tray. */
private val ARROW = Path().apply {
    moveTo(-108f, -5f)
    lineTo(72f, -5f)
    lineTo(72f, -22f)
    lineTo(112f, 0f)
    lineTo(72f, 22f)
    lineTo(72f, 5f)
    lineTo(-108f, 5f)
    close()
}

private val PICTURES = listOf(
    R.drawable.game_2048_2, R.drawable.game_2048_4, R.drawable.game_2048_8, R.drawable.game_2048_16, R.drawable.game_2048_32,
    R.drawable.game_2048_64, R.drawable.game_2048_128, R.drawable.game_2048_256, R.drawable.game_2048_512,
    R.drawable.game_2048_1024, R.drawable.game_2048_2048,
)

/** The part of the motion in which the plates slide. */
private const val SLIDE = 0.6f

/** How much a joined plate grows for a moment. */
private const val POP = 0.1f
