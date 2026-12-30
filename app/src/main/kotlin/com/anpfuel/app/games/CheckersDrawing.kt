package com.anpfuel.app.games

import androidx.compose.runtime.Composable
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.translate
import androidx.compose.ui.res.imageResource
import androidx.compose.ui.unit.IntSize
import com.anpfuel.app.R
import com.anpfuel.domain.games.CheckersPiece
import com.anpfuel.domain.games.CheckersTable
import kotlin.math.sign

/** The picture of each [CheckersPiece], in its order. */
@Composable
internal fun checkersPictures(): List<ImageBitmap> =
    listOf(R.drawable.game_checkers_red, R.drawable.game_checkers_red_king, R.drawable.game_checkers_cream, R.drawable.game_checkers_cream_king)
        .map { ImageBitmap.imageResource(it) }

// Everything here is in units of the table.

internal fun DrawScope.cap(picture: ImageBitmap, middle: Offset, size: Float = CheckersTable.CAP, alpha: Float = 1f) =
    translate(middle.x - size / 2, middle.y - size / 2) { drawImage(picture, dstSize = IntSize(size.toInt(), size.toInt()), alpha = alpha) }

/** A light veil on a square of the last move of the phone. */
internal fun DrawScope.veil(square: Int) =
    drawRect(Veil, center(square) - Offset(CheckersTable.CELL / 2, CheckersTable.CELL / 2), Size(CheckersTable.CELL, CheckersTable.CELL))

/** Lines under the pieces, to the edge of the last one or of its ring. Only a line that starts at [piece] has something to go around there. */
internal fun DrawScope.lines(lines: List<List<Int>>, piece: Int) {
    val path = Path()
    for (squares in lines) {
        val points = squares.map(::center)
        val from = points.first() + if (squares.first() == piece) toward(points[0], points[1]) else Offset.Zero
        val to = points.last() + toward(points.last(), points[points.size - 2])
        path.moveTo(from.x, from.y)
        points.subList(1, points.size - 1).forEach { path.lineTo(it.x, it.y) }
        path.lineTo(to.x, to.y)
    }
    drawPath(path, GameColors.MarkEdge, alpha = 0.6f, style = Stroke(5.4f, join = StrokeJoin.Round))
    drawPath(path, GameColors.Mark, style = Stroke(3f, join = StrokeJoin.Round))
}

private fun toward(from: Offset, to: Offset) = Offset(sign(to.x - from.x), sign(to.y - from.y)) * LINE_GAP

/** Around the chosen piece. */
internal fun DrawScope.chosen(square: Int) = ring(center(square), CheckersTable.PIECE_RING, 2.2f)

/** Around a piece that may capture now. */
internal fun DrawScope.able(square: Int) = ring(center(square), CheckersTable.PIECE_RING, 1.6f)

/** A square where the chosen piece can go. */
internal fun DrawScope.target(square: Int) {
    val middle = center(square)
    drawCircle(GameColors.MarkEdge, CheckersTable.LANDING_DOT + 1.2f, middle + Offset(0f, 1.2f), alpha = 0.7f)
    drawCircle(GameColors.Mark, CheckersTable.LANDING_DOT, middle)
    ring(middle, CheckersTable.LANDING_RING, 2.4f)
}

private fun DrawScope.ring(middle: Offset, radius: Float, width: Float) {
    drawCircle(GameColors.MarkEdge, radius, middle, alpha = 0.75f, style = Stroke(width + 1.8f))
    drawCircle(GameColors.Mark, radius, middle, style = Stroke(width))
}

/** A piece that leaves the board: a broken ring and a cross, so that it never looks like the ring of the own piece. */
internal fun DrawScope.leaving(square: Int) {
    val middle = center(square)
    drawCircle(GameColors.MarkEdge, CheckersTable.PIECE_RING, middle, alpha = 0.75f, style = Stroke(4f))
    drawCircle(Sign, CheckersTable.PIECE_RING, middle, style = Broken)
    val badge = middle + Offset(13.6f, -13.6f)
    drawCircle(GameColors.Ink, 8.5f, badge)
    drawCircle(Sign, 8.5f, badge, style = Stroke(1.6f))
    for (side in listOf(-1, 1)) {
        val arm = Offset(3.4f * side, 3.4f)
        drawLine(Sign, badge - arm, badge + arm, 2.4f, StrokeCap.Round)
    }
}

private val Sign = Color(0xFFFFF3D6)
private val Veil = Color(0x38FFF3D6)
private val Broken = Stroke(2.2f, pathEffect = PathEffect.dashPathEffect(floatArrayOf(6.6f, 4.4f)))

/** From the middle of a square to the start of a line, on each axis. */
private const val LINE_GAP = 12f
