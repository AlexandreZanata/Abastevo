package com.anpfuel.app.games

import android.content.res.Resources
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.ColorMatrix
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.ImageShader
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.ShaderBrush
import androidx.compose.ui.graphics.TileMode
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.scale
import androidx.compose.ui.graphics.drawscope.withTransform
import androidx.compose.ui.res.imageResource
import com.anpfuel.app.R
import com.anpfuel.domain.games.DominoTable
import com.anpfuel.domain.games.GameTableFit
import kotlin.math.PI
import kotlin.math.roundToInt

/** The pictures of the table, read once. */
internal class DominoArt(resources: Resources) {
    val wood = ShaderBrush(ImageShader(resources.image(R.drawable.game_domino_wood), TileMode.Repeated, TileMode.Mirror))
    val rack = resources.image(R.drawable.game_domino_rack)
    val lip = resources.image(R.drawable.game_domino_lip)
    val upright = resources.image(R.drawable.game_domino_tile_v)
    val lying = resources.image(R.drawable.game_domino_tile_h)
    val back = resources.image(R.drawable.game_domino_back)
    val uprightShadow = resources.image(R.drawable.game_domino_shadow_v)
    val lyingShadow = resources.image(R.drawable.game_domino_shadow_h)
    val pip = resources.image(R.drawable.game_domino_pip)
}

private fun Resources.image(id: Int) = ImageBitmap.imageResource(this, id)

/** The room around a tile in its pictures, the size of a pip and its distance from the middle, for a half tile of 1. */
private const val ROOM = 0.42f
private const val PIP = 0.3f
private const val SPREAD = 0.262f

/** One unit of the table for a half tile of 1: the green edge was drawn for the hand of six tiles. */
private const val UNIT = 1 / 54f

/** Where the pips of the numbers 0 to 6 stand on an upright half. */
private val PIPS: List<List<Offset>> = run {
    val middle = listOf(Offset.Zero)
    val slope = listOf(Offset(-SPREAD, -SPREAD), Offset(SPREAD, SPREAD))
    val corners = slope + listOf(Offset(SPREAD, -SPREAD), Offset(-SPREAD, SPREAD))
    listOf(emptyList(), middle, slope, slope + middle, corners, corners + middle, corners + listOf(Offset(-SPREAD, 0f), Offset(SPREAD, 0f)))
}

/** Real ivory never has one tone: five of them, as on the approved page. */
private val TONES = List(5) { ColorFilter.colorMatrix(ColorMatrix().apply { val tone = 1 + (it - 2) * 0.012f; setToScale(tone, tone, tone, 1f) }) }

/** The wood of the table, as large as the table itself, also where the screen is wider. */
internal fun DrawScope.dominoWood(art: DominoArt) {
    val fit = GameTableFit.of(size.width / density, size.height / density, DominoTable.TITLE, DominoTable.BOARD)
    val pixel = (fit.scale * density / 2).coerceAtLeast(0.01f)
    scale(pixel, Offset.Zero) { drawRect(art.wood, size = size / pixel) }
}

/** Everything inside [draw] counts in units of the table. */
internal inline fun DrawScope.inUnits(draw: DrawScope.() -> Unit) = scale(density, Offset.Zero, draw)

internal fun DrawScope.picture(image: ImageBitmap, topLeft: Offset, size: Size, alpha: Float = 1f, tone: ColorFilter? = null) = withTransform({
    translate(topLeft.x, topLeft.y)
    scale(size.width / image.width, size.height / image.height, Offset.Zero)
}) { drawImage(image, alpha = alpha, colorFilter = tone) }

/** Draws around the middle of the tile, where half a tile is 1, turned as far as the tile still is on its way. */
private inline fun DrawScope.around(figure: DominoFigure, pose: DominoPose, draw: DrawScope.(Size) -> Unit) = withTransform({
    translate(pose.x, pose.y)
    scale(pose.half, pose.half, Offset.Zero)
    rotate(pose.angle - figure.rest.angle, Offset.Zero)
}) { draw(if (figure.isUpright) Size(1f, 2f) else Size(2f, 1f)) }

private fun DrawScope.whole(image: ImageBitmap, tile: Size, shift: Offset = Offset.Zero, alpha: Float = 1f, tone: ColorFilter? = null) =
    picture(image, Offset(-tile.width / 2 - ROOM, -tile.height / 2 - ROOM) + shift, Size(tile.width + 2 * ROOM, tile.height + 2 * ROOM), alpha, tone)

/** Twice, because dark wood swallows a single shadow. */
internal fun DrawScope.dominoShadow(art: DominoArt, figure: DominoFigure, pose: DominoPose) = around(figure, pose) { tile ->
    val image = if (figure.isUpright) art.uprightShadow else art.lyingShadow
    whole(image, tile)
    whole(image, tile, Offset(0.05f, 0.07f), alpha = 0.75f)
}

internal fun DrawScope.dominoTile(art: DominoArt, figure: DominoFigure, pose: DominoPose) = around(figure, pose) { tile ->
    if (figure.isClosed) return@around whole(art.back, tile)
    whole(if (figure.isUpright) art.upright else art.lying, tile, tone = TONES[(figure.first * 7 + figure.second * 13) % 5])
    for (half in 0..1) for (pip in PIPS[if (half == 0) figure.first else figure.second]) {
        val along = half - 0.5f
        val middle = if (figure.isUpright) Offset(pip.x, along + pip.y) else Offset(along - pip.y, pip.x)
        picture(art.pip, middle - Offset(PIP / 2, PIP / 2), Size(PIP, PIP))
    }
}

/** The green edge of a tile that can be played now. */
internal fun DrawScope.dominoEdge(figure: DominoFigure, pose: DominoPose) =
    around(figure, pose) { tile -> glowingEdge(tile, radius = 10 * UNIT, line = 3.5f * UNIT, unit = UNIT) }

/** The softer mark of the tile that the phone put last. */
internal fun DrawScope.dominoLastMark(figure: DominoFigure, pose: DominoPose) = around(figure, pose) { tile ->
    val line = 0.055f
    drawRoundRect(
        GameColors.Mark, Offset(-tile.width / 2 + line / 2, -tile.height / 2 + line / 2), Size(tile.width - line, tile.height - line),
        CornerRadius(0.15f), Stroke(line),
    )
}

/** A line around [box], which has its middle at zero, and a glow that is gone [GLOW] units farther. */
private fun DrawScope.glowingEdge(box: Size, radius: Float, line: Float, unit: Float) {
    fun edge(distance: Float, width: Float, alpha: Float) = drawRoundRect(
        GameColors.Mark, Offset(-box.width / 2 - distance, -box.height / 2 - distance),
        Size(box.width + 2 * distance, box.height + 2 * distance), CornerRadius(radius + distance), Stroke(width), alpha,
    )
    for (ring in 0 until GLOW) {
        val left = 1 - ring / GLOW.toFloat()
        edge(line + (ring + 0.5f) * unit, unit, 0.17f * left * left)
    }
    edge(line / 2, line, 1f)
}

private const val GLOW = 16

/** A free place at an open end; [isLit] when the chosen tile goes there. */
internal fun DrawScope.dominoPlace(isLit: Boolean) = inUnits {
    val box = size / density
    val radius = 8f
    withTransform({ translate(box.width / 2, box.height / 2) }) {
        val corner = Offset(-box.width / 2, -box.height / 2)
        drawRoundRect(if (isLit) PLACE_LIT else PLACE, corner, box, CornerRadius(radius))
        if (isLit) return@withTransform glowingEdge(box, radius, line = 3.5f, unit = 1f)
        val line = 2.5f
        val round = radius - line / 2
        val length = 2 * (box.width + box.height - 2 * line) - (8 - 2 * PI.toFloat()) * round
        val dash = length / (length / 10.2f).roundToInt()
        drawRoundRect(
            GameColors.Mark, corner + Offset(line / 2, line / 2), Size(box.width - line, box.height - line), CornerRadius(round),
            Stroke(line, pathEffect = PathEffect.dashPathEffect(floatArrayOf(dash * 0.6f, dash * 0.4f))),
        )
    }
}

private val PLACE = Color(0xCC0C2A18)
private val PLACE_LIT = Color(0xF0146C3A)
