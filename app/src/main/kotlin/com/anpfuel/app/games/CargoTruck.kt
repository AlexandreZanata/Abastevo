package com.anpfuel.app.games

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.Shadow
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.rotate
import androidx.compose.ui.graphics.drawscope.scale
import androidx.compose.ui.input.pointer.PointerId
import androidx.compose.ui.input.pointer.PointerInputScope
import androidx.compose.ui.input.pointer.changedToDown
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.ManropeFontFamily
import com.anpfuel.domain.games.CargoAction
import com.anpfuel.domain.games.CargoGame
import com.anpfuel.domain.games.CargoPace
import com.anpfuel.domain.games.CargoPiece
import com.anpfuel.domain.games.CargoTable
import com.anpfuel.domain.games.GameTableFit
import kotlin.math.abs
import kotlin.math.sign

private val Ground = tableLight(0f to Color(0xFF2A6BA2), 0.48f to Color(0xFF17456F), 1f to Color(0xFF0C2B49))

/** Less than this is a tap, however long it takes: tired hands shake. */
private const val TAP = CargoTable.CELL / 2

/** Down this far in this time is a drop. A slower finger does nothing. */
private const val SWIPE = CargoTable.CELL * 2

/** A finger is quick up to this time. */
private const val QUICK_MILLIS = 400

/** The whole table of Carga Certa. The truck is one picture, the load is one drawing and the sign opens the options. */
@Composable
internal fun CargoTruck(game: CargoGame, motion: CargoMotion, crates: Map<CargoPiece, ImageBitmap>, playing: Boolean, onAction: (CargoAction) -> Unit, onPace: () -> Unit) {
    val act by rememberUpdatedState(onAction)
    val hands = LocalGameHands.current
    val focus = remember { FocusRequester() }
    LaunchedEffect(playing) { if (playing) focus.requestFocus() }
    val piece = game.pieceWords()
    val field = game.fieldWords(piece)
    GameTable(CargoTable.TITLE, CargoTable.BOARD, Modifier.background(Ground)) {
        Sprite(R.drawable.game_cargo_truck, 0f, 0f, GameTableFit.WIDTH, CargoTable.BOARD)
        CargoLoad(
            game, motion, crates,
            Modifier.fillMaxSize().testTag("cargo_field").focusRequester(focus).focusable().semantics { contentDescription = field },
        )
        // Only the truck: a thumb that holds the phone at its edge is not the finger that plays.
        Box(Modifier.at(CargoTable.TAIL.x, 0f, CargoTable.TAIL.width, CargoTable.BOARD).pointerInput(playing) { if (playing) cargoTouches(hands) { act(it) } })
        // Says the piece when it enters, moves or turns, and not at each fall: the words stay the same. The end is told by its panel.
        if (!game.isOver) {
            val corner = CargoTable.place(game.cells.first())
            Box(Modifier.at(corner.x, corner.y, CargoTable.CELL, CargoTable.CELL).semantics { contentDescription = piece; liveRegion = LiveRegionMode.Polite })
        }
        Lettering(stringResource(R.string.game_cargo_heading))
        PaceSign(game.pace, onPace)
    }
}

@Composable
private fun CargoGame.pieceWords(): String {
    val columns = cells.map { it.column + 1 }
    return stringResource(R.string.game_cargo_piece, stringResource(piece.label), columns.min(), columns.max(), turn + 1)
}

@Composable
internal fun CargoGame.fieldWords(pieceText: String = pieceWords()): String =
    stringResource(R.string.game_cargo_field, pieceText, heights.joinToString())

private class CargoTouch(val start: Offset, val time: Long) {
    var across = 0f
    var taps = true

    /** A button was used since it came. */
    var rests = false
}

/**
 * The first tap, step or drop wins. A thumb resting on the truck cannot block it or turn the piece when lifted. After a
 * button only a quick tap still turns the piece, because both hands may play at the same time.
 */
private suspend fun PointerInputScope.cargoTouches(hands: GameHands, act: (CargoAction) -> Unit) = awaitPointerEventScope {
    val touches = mutableMapOf<PointerId, CargoTouch>()
    hands.rest = { touches.values.forEach { it.rests = true } }
    var dragging: PointerId? = null
    while (true) for (finger in awaitPointerEvent().changes) {
        if (dragging != null && dragging != finger.id) continue
        if (finger.changedToDown()) touches[finger.id] = CargoTouch(finger.position, finger.uptimeMillis)
        val touch = touches[finger.id] ?: continue
        if (finger.isConsumed) {
            touches.remove(finger.id)
            dragging = null
            continue
        }
        val way = (finger.position - touch.start) / density
        if (way.getDistance() > TAP) touch.taps = false
        while (abs(way.x - touch.across) >= CargoTable.CELL) {
            if (dragging == null) {
                dragging = finger.id
                touches.keys.removeAll { it != finger.id }
            }
            val side = sign(way.x - touch.across)
            act(if (side < 0) CargoAction.LEFT else CargoAction.RIGHT)
            touch.across += side * CargoTable.CELL
        }
        val quick = finger.uptimeMillis - touch.time <= QUICK_MILLIS
        val drop = quick && touch.across == 0f && way.y >= SWIPE && way.y > 2 * abs(way.x)
        if (drop || !finger.pressed) {
            touches.clear()
            dragging = null
            if (drop) act(CargoAction.DROP) else if (touch.taps && (quick || !touch.rests)) act(CargoAction.TURN)
        }
        finger.consume()
    }
}

/** It stays on a short screen too, because the whole truck does. */
@Composable
private fun GameTableScope.Lettering(text: String) {
    val style = SignStyle.copy(letterSpacing = (-0.4).sp)
    val (x, y, width, height) = CargoTable.LETTERING
    FittedText(
        text, style.copy(color = Color(0xFF061F36), shadow = Shadow(Color(0x88000000), Offset(0f, px(1f)), px(6f))), 32f,
        Modifier.at(x, y + 2, width, height).clearAndSetSemantics {},
    )
    FittedText(text, style.copy(color = GameColors.Cream), 32f, Modifier.at(x, y, width, height).semantics { heading() })
}

@Composable
private fun GameTableScope.PaceSign(pace: CargoPace, onClick: () -> Unit) {
    val (x, y, width, height) = CargoTable.SIGN_TOUCH
    Box(
        Modifier.at(x, y, width, height)
            .clickable(null, null, onClickLabel = stringResource(R.string.games_options), role = Role.Button, onClick = onClick).testTag("cargo_pace"),
        contentAlignment = Alignment.Center,
    ) {
        Row(
            Modifier.height(CargoTable.SIGN_HEIGHT.dp).drawBehind { signEdge() }
                .background(Brush.verticalGradient(listOf(Color(0xFFFFF6DF), Color(0xFFECD9AB))), RoundedCornerShape(9.dp))
                .padding(start = 10.dp, end = 14.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(7.dp),
        ) {
            Canvas(Modifier.size(22.dp)) { gauge(pace) }
            val style = TextStyle(fontFamily = ManropeFontFamily, fontWeight = FontWeight.ExtraBold, color = GameColors.Ink)
            FittedText(stringResource(pace.sign), style, 17f, Modifier.widthIn(max = 150.dp))
        }
    }
}

/** A soft shadow, a yellow ring and a black one. */
private fun DrawScope.signEdge() {
    fun ring(color: Color, out: Float, down: Float = 0f) = drawRoundRect(
        color, Offset(-out.dp.toPx(), (down - out).dp.toPx()), Size(size.width + 2 * out.dp.toPx(), size.height + 2 * out.dp.toPx()), CornerRadius((9 + out).dp.toPx()),
    )
    for (out in 1..7) ring(Color(0x12000000), out.toFloat(), down = 4f)
    ring(GameColors.Yellow, 4f)
    ring(GameColors.Ink, 2f)
}

/** The needle stands at the left for the calm pace, at the top for the normal one and at the right for the fast one. */
private fun DrawScope.gauge(pace: CargoPace) = scale(size.width / 24, Offset.Zero) {
    val center = Offset(12f, 15.5f)
    drawArc(GameColors.Ink, 153.5f, 233f, false, Offset(2.5f, 3.75f), Size(19f, 19f), style = Stroke(2.6f, cap = StrokeCap.Round))
    rotate(48f * pace.ordinal, center) { drawLine(Color(0xFFC7301E), center, Offset(6.6f, 10.6f), 2.8f, StrokeCap.Round) }
    drawCircle(GameColors.Ink, 2.5f, center)
}

private val CargoPace.sign: Int
    get() = when (this) {
        CargoPace.CALM -> R.string.game_cargo_sign_calm
        CargoPace.NORMAL -> R.string.game_cargo_sign_normal
        CargoPace.FAST -> R.string.game_cargo_sign_fast
    }

internal val CargoPiece.label: Int
    get() = when (this) {
        CargoPiece.I3 -> R.string.game_cargo_i3
        CargoPiece.L3 -> R.string.game_cargo_l3
        CargoPiece.I4 -> R.string.game_cargo_i4
        CargoPiece.O4 -> R.string.game_cargo_o4
        CargoPiece.L4 -> R.string.game_cargo_l4
        CargoPiece.J4 -> R.string.game_cargo_j4
        CargoPiece.T4 -> R.string.game_cargo_t4
        CargoPiece.S4 -> R.string.game_cargo_s4
        CargoPiece.Z4 -> R.string.game_cargo_z4
    }
