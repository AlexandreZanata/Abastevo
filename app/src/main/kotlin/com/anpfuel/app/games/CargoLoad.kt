package com.anpfuel.app.games

import android.graphics.Bitmap
import android.graphics.BlurMaskFilter
import android.graphics.Paint
import androidx.compose.animation.core.VectorConverter
import androidx.compose.animation.core.animate
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.clipRect
import androidx.compose.ui.graphics.drawscope.scale
import androidx.compose.ui.graphics.drawscope.translate
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.imageResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.sp
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.ManropeFontFamily
import com.anpfuel.domain.games.CargoCell
import com.anpfuel.domain.games.CargoGame
import com.anpfuel.domain.games.CargoPiece
import com.anpfuel.domain.games.CargoPoint
import com.anpfuel.domain.games.CargoTable
import kotlin.math.roundToInt
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

private const val GLIDE_MILLIS = 130
private const val LIGHT_MILLIS = 220

/** What the picture still owes to the game, which is always ahead: the way of the piece and the rows that leave. */
internal class CargoMotion(private val scope: CoroutineScope) {
    class Closing(val grid: List<CargoPiece?>, val rows: List<Int>)

    /** From the true place of the piece to where it is drawn, in units. */
    var shift by mutableStateOf(Offset.Zero)
        private set

    /** The field with its full rows, while the light passes over them. */
    var closing by mutableStateOf<Closing?>(null)
        private set

    /** The way of the light, 0 to 1. */
    var light by mutableFloatStateOf(0f)
        private set
    private var gliding: Job? = null
    private var lighting: Job? = null

    fun follow(before: CargoGame, after: CargoGame) {
        gliding?.cancel()
        val same = after.placed == before.placed
        shift = if (same) shift + Offset((before.column - after.column) * CargoTable.CELL, (before.row - after.row) * CargoTable.CELL) else Offset.Zero
        if (shift != Offset.Zero) gliding = scope.launch {
            animate(Offset.VectorConverter, shift, Offset.Zero, animationSpec = tween(GLIDE_MILLIS)) { value, _ -> shift = value }
        }
        if (after.rows == before.rows) return
        lighting?.cancel()
        val full = before.grid.toMutableList()
        for (cell in before.cells) full[cell.row * CargoGame.COLUMNS + cell.column] = before.piece
        closing = Closing(full, after.lastClosed)
        light = 0f
        lighting = scope.launch {
            animate(0f, 1f, animationSpec = tween(LIGHT_MILLIS)) { value, _ -> light = value }
            closing = null
        }
    }
}

private val CargoPiece.crate: Int
    get() = when (this) {
        CargoPiece.I3 -> R.drawable.game_cargo_i3
        CargoPiece.L3 -> R.drawable.game_cargo_l3
        CargoPiece.I4 -> R.drawable.game_cargo_i4
        CargoPiece.O4 -> R.drawable.game_cargo_o4
        CargoPiece.L4 -> R.drawable.game_cargo_l4
        CargoPiece.J4 -> R.drawable.game_cargo_j4
        CargoPiece.T4 -> R.drawable.game_cargo_t4
        CargoPiece.S4 -> R.drawable.game_cargo_s4
        CargoPiece.Z4 -> R.drawable.game_cargo_z4
    }

@Composable
internal fun rememberCrates(): Map<CargoPiece, ImageBitmap> {
    val resources = LocalContext.current.resources
    return remember(resources) { CargoPiece.entries.associateWith { ImageBitmap.imageResource(resources, it.crate) } }
}

/** Everything that moves on the truck, in one drawing. */
@Composable
internal fun CargoLoad(game: CargoGame, motion: CargoMotion, crates: Map<CargoPiece, ImageBitmap>, modifier: Modifier) {
    val closing = motion.closing
    val grid = closing?.grid ?: game.grid
    val load = remember(grid) { grid.indices.filter { grid[it] != null }.map { CargoCell(it / CargoGame.COLUMNS, it % CargoGame.COLUMNS) } }
    val loadShadow = remember(load) { shadow(load, Cast(3f, 5f, 4f, 0.75f)) }
    val shape = game.piece.cells(game.turn)
    val pieceShadow = remember(shape) { shadow(shape, Cast(9f, 15f, 7f, 0.7f), Cast(2f, 3f, 2f, 0.5f)) }
    val lanes = remember(game) {
        CargoTable.lanes(game).map { it to Brush.verticalGradient(listOf(Color(0x00FFA63A), Color(0x36FFA63A)), it.y, it.y + it.height) }
    }
    val landing = remember(game.landingCells) { outline(game.landingCells) }
    // While the light passes, the landing place belongs to a field that is not on the screen yet.
    val showsLanding = closing == null && !game.isOver
    Canvas(modifier) {
        val field = CargoTable.FIELD
        clipRect(field.x * density, field.y * density, (field.x + field.width) * density, CargoTable.HEAD.y * density) {
            if (showsLanding) units { for ((lane, light) in lanes) drawRect(light, Offset(lane.x, lane.y), Size(lane.width, lane.height)) }
            drawShadow(loadShadow, CargoPoint(field.x, field.y))
            for (cell in load) drawCrate(crates.getValue(grid[cell.row * CargoGame.COLUMNS + cell.column]!!), CargoTable.place(cell))
            if (showsLanding) units {
                drawPath(landing, Color(0x52FFA63A))
                drawPath(landing, Color(0xBF1A0E06), style = Stroke(6f))
                drawPath(landing, Color(0xFFFFF1C9), style = Stroke(3f))
            }
            if (closing != null) units {
                translate(left = field.x + field.width * (2 * motion.light - 1)) {
                    for (row in closing.rows) drawRect(Light, Offset(0f, CargoTable.place(CargoCell(row, 0)).y), Size(field.width, CargoTable.CELL))
                }
            }
            if (game.isOver) return@clipRect
            translate(motion.shift.x * density, motion.shift.y * density) {
                drawShadow(pieceShadow, CargoTable.place(CargoCell(game.row, game.column)))
                for (cell in game.cells) drawCrate(crates.getValue(game.piece), CargoTable.place(cell))
            }
        }
    }
}

private val Light = Brush.horizontalGradient(listOf(Color(0x00FFF6DF), Color(0xE6FFF6DF), Color(0x00FFF6DF)), 0f, CargoTable.FIELD.width)

/** Inside [draw] one pixel is one unit. */
private fun DrawScope.units(draw: DrawScope.() -> Unit) = scale(density, Offset.Zero, draw)

/** The edges stand on whole pixels, so that neighbours never show a line between them. */
private fun DrawScope.drawCrate(crate: ImageBitmap, place: CargoPoint, side: Float = CargoTable.CELL) {
    val left = (place.x * density).roundToInt()
    val top = (place.y * density).roundToInt()
    val size = IntSize(((place.x + side) * density).roundToInt() - left, ((place.y + side) * density).roundToInt() - top)
    drawImage(crate, dstOffset = IntOffset(left, top), dstSize = size)
}

private fun outline(cells: List<CargoCell>) = Path().apply {
    CargoTable.outline(cells).forEachIndexed { index, (from, corner, to) ->
        if (index == 0) moveTo(from.x, from.y) else lineTo(from.x, from.y)
        quadraticTo(corner.x, corner.y, to.x, to.y)
    }
    close()
}

private class Cast(val right: Float, val down: Float, val blur: Float, val strength: Float)

/** Room around a shadow for its soft edge. */
private const val MARGIN = 36

/**
 * The soft shadow of all the [cells] together, one pixel for one unit. A blur is slow, so it is made once for each
 * load and for each turn of a piece.
 */
private fun shadow(cells: List<CargoCell>, vararg casts: Cast): ImageBitmap {
    val side = CargoTable.CELL
    fun reach(last: Int?) = (((last ?: 0) + 1) * side).toInt() + 2 * MARGIN
    val picture = Bitmap.createBitmap(reach(cells.maxOfOrNull { it.column }), reach(cells.maxOfOrNull { it.row }), Bitmap.Config.ARGB_8888)
    val canvas = android.graphics.Canvas(picture)
    for (cast in casts) {
        val shape = android.graphics.Path()
        for ((row, column) in cells) {
            val x = MARGIN + cast.right + column * side
            val y = MARGIN + cast.down + row * side
            shape.addRoundRect(x, y, x + side - 1, y + side - 1, 4f, 4f, android.graphics.Path.Direction.CW)
        }
        canvas.drawPath(
            shape,
            Paint(Paint.ANTI_ALIAS_FLAG).apply {
                alpha = (cast.strength * 255).roundToInt()
                // Skia makes a blur of 0.577 * radius + 0.5 out of a radius.
                maskFilter = BlurMaskFilter((cast.blur - 0.5f) / 0.57735f, BlurMaskFilter.Blur.NORMAL)
            },
        )
    }
    return picture.asImageBitmap()
}

private fun DrawScope.drawShadow(shadow: ImageBitmap, place: CargoPoint) = drawImage(
    shadow,
    dstOffset = IntOffset(((place.x - MARGIN) * density).roundToInt(), ((place.y - MARGIN) * density).roundToInt()),
    dstSize = IntSize((shadow.width * density).roundToInt(), (shadow.height * density).roundToInt()),
)

/**
 * The next piece at the right of its number cell, over the room of the [label]. Its crates get smaller only when
 * they would cover that word: they stand beside it or below it, wherever they stay larger.
 */
@Composable
internal fun CargoNext(piece: CargoPiece, label: String, crates: Map<CargoPiece, ImageBitmap>) {
    val measurer = rememberTextMeasurer()
    val style = TextStyle(fontFamily = ManropeFontFamily, fontWeight = FontWeight.SemiBold, fontSize = 13.sp, lineHeight = 17.sp)
    val name = stringResource(piece.label)
    Spacer(
        Modifier.fillMaxHeight().layout { drawing, room ->
            val whole = drawing.measure(if (room.hasBoundedWidth) room.copy(minWidth = room.maxWidth) else room)
            layout(0, whole.height) { whole.place(-whole.width, 0) }
        }.semantics { contentDescription = name }.drawBehind {
            val word = measurer.measure(label, style).size
            val wide = size.width / density
            val high = size.height / density
            val firstCrate = piece.cells().first().column
            val beside = (wide - word.width / density - 4) / (piece.width() - firstCrate)
            val below = minOf(wide / piece.width(), (high - word.height / density) / piece.height())
            val side = minOf(CargoTable.NEXT_CELL, maxOf(beside, below))
            val down = if (side <= beside) 0f else (high - piece.height() * side) / 2
            val scale = side / CargoTable.NEXT_CELL
            for ((x, y) in CargoTable.next(piece)) {
                drawCrate(crates.getValue(piece), CargoPoint(wide - (CargoTable.NEXT_WIDTH - x) * scale, high / 2 + down + (y - CargoTable.NEXT_HEIGHT / 2) * scale), side)
            }
        },
    )
}
