package com.anpfuel.app.games

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.withTransform
import androidx.compose.ui.input.pointer.PointerId
import androidx.compose.ui.input.pointer.PointerInputScope
import androidx.compose.ui.input.pointer.changedToDown
import androidx.compose.ui.input.pointer.changedToUp
import androidx.compose.ui.input.pointer.isOutOfBounds
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.LineBreak
import androidx.compose.ui.text.style.LineHeightStyle
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.sp
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.SourceSans3FontFamily
import com.anpfuel.domain.games.CheckersGame
import com.anpfuel.domain.games.CheckersPiece
import com.anpfuel.domain.games.CheckersSide
import com.anpfuel.domain.games.CheckersTable
import com.anpfuel.domain.games.GameTableFit

/**
 * The approved table of Damas. [choice] is what the board shows, [line] what to do now, [news] what TalkBack says before it
 * and [onTouch] a touch of a dark square.
 */
@Composable
internal fun CheckersBoard(game: CheckersGame, choice: CheckersChoice?, line: String, news: String?, slide: CheckersSlide?, onTouch: (Int) -> Unit) {
    // The piece of a capture that waits for a choice stands where it got to.
    val board = game.board.toMutableList()
    if (choice != null) board[choice.at] = board[choice.entry.from].also { board[choice.entry.from] = null }
    val won = CAPS - game.count(CheckersSide.PHONE)
    GameTable(CheckersTable.TITLE, CheckersTable.BOARD, Modifier.background(Ground)) {
        Lettering(stringResource(R.string.game_checkers_heading))
        val spoken = checkersSpoken(game, choice, board, line, news)
        Text(
            line,
            Modifier.at(12f, CheckersTable.LINE_TOP - LINE_PAD, GameTableFit.WIDTH - 24, 2 * CheckersTable.LINE_HEIGHT + 3 * LINE_PAD)
                .semantics { contentDescription = spoken; liveRegion = LiveRegionMode.Polite },
            style = LineStyle, maxLines = 2, overflow = TextOverflow.Ellipsis,
        )
        Sprite(R.drawable.game_checkers_board, 0f, CheckersTable.PICTURE_TOP, GameTableFit.WIDTH, CheckersTable.PICTURE_HEIGHT)
        val pictures = checkersPictures()
        val touch by rememberUpdatedState(onTouch)
        val first = top
        val hands = LocalGameHands.current
        Canvas(
            Modifier.fillMaxSize().testTag("game_table").pointerInput(first) {
                eachFinger(hands) { CheckersTable.squareAt(it.x / density, it.y / density + first)?.let { square -> touch(square) } }
            },
        ) {
            val unit = density
            withTransform({ scale(unit, unit, Offset.Zero); translate(0f, -first) }) {
                position(game, board, choice, slide, pictures)
                wonCaps(won, slide, pictures[CheckersPiece.PHONE_MAN.ordinal])
            }
        }
        CheckersSquares(game, board, choice, onTouch)
        FittedText(
            if (won == 0) stringResource(R.string.game_checkers_taken_none) else pluralStringResource(R.plurals.game_checkers_taken, won, won),
            LineStyle.copy(fontWeight = FontWeight.SemiBold), 16f, Modifier.at(12f, CheckersTable.WON_TOP, GameTableFit.WIDTH - 24, 20f),
        )
    }
}

/**
 * The place where a finger came down counts, also when it trembles before it leaves. The hand that holds the phone may
 * rest on the table: it does not stop the other fingers, and it does nothing itself once one of them has touched the table
 * or a button.
 */
private suspend fun PointerInputScope.eachFinger(hands: GameHands, onTouch: (Offset) -> Unit) = awaitPointerEventScope {
    val places = mutableMapOf<PointerId, Offset>()
    hands.rest = places::clear
    while (true) for (finger in awaitPointerEvent().changes) {
        if (finger.changedToDown()) places[finger.id] = finger.position
        if (finger.isConsumed || finger.isOutOfBounds(size, Size.Zero)) places -= finger.id
        if (finger.changedToUp()) places[finger.id]?.let { place ->
            places.keys.removeAll { it.value <= finger.id.value }
            onTouch(place)
        }
    }
}

private fun DrawScope.position(game: CheckersGame, board: List<CheckersPiece?>, choice: CheckersChoice?, slide: CheckersSlide?, pictures: List<ImageBitmap>) {
    val isPlayer = game.turn == CheckersSide.PLAYER
    if (isPlayer) game.lastMove?.let { veil(it.from); veil(it.to) }
    // While a piece walks the board shows only that.
    val marks = choice.takeIf { slide == null }
    marks?.let { lines(it.lines(), it.at) }
    board.forEachIndexed { square, piece -> if (piece != null && square != slide?.squares?.last()) cap(pictures[piece.ordinal], center(square)) }
    slide?.let {
        it.taken.forEach { (square, piece) -> cap(pictures[piece.ordinal], center(square), alpha = 1 - it.end) }
        cap(pictures[it.piece.ordinal], it.place)
        if (it.became != it.piece) cap(pictures[it.became.ordinal], it.place, alpha = it.end)
    }
    // The hint speaks of the only green ring.
    if (slide == null && isPlayer && choice?.isHint != true && game.mustTake) game.movable.forEach { if (it != choice?.entry?.from) able(it) }
    marks?.run {
        ways.forEach { target(it.target) }
        chosen(at)
        (entry.taken + ways.flatMap { it.taken }).distinct().forEach { leaving(it) }
    }
}

/** What the piece did and can do. The steps of a chosen piece have no line, only captures and the hint. */
private fun CheckersChoice.lines(): List<List<Int>> {
    val done = listOf(listOf(entry.from) + entry.path).filter { it.size > 1 }
    return done + ways.filter { isHint || it.taken.isNotEmpty() }.map { listOf(at) + it.line }
}

/** The caps that the player won. New ones come when they left the board. */
private fun DrawScope.wonCaps(won: Int, slide: CheckersSlide?, picture: ImageBitmap) {
    val new = slide?.taken?.values?.count { it.side == CheckersSide.PHONE } ?: 0
    val count = if (slide?.end == 0f) won - new else won
    repeat(count) { i ->
        val middle = Offset(CheckersTable.wonCapLeft(i, count), CheckersTable.WON_CAPS_TOP) + Offset(CheckersTable.WON_CAP / 2, CheckersTable.WON_CAP / 2)
        cap(picture, middle, CheckersTable.WON_CAP, alpha = if (slide != null && i >= won - new) slide.end else 1f)
    }
}

/** Red letters with a cream edge and a dark side below, as on the approved page. */
@Composable
private fun GameTableScope.Lettering(text: String) {
    if (!showsTitle) return
    val style = SignStyle.copy(letterSpacing = (-0.2).sp)
    @Composable
    fun Layer(color: Color, edge: Float?, down: Float, modifier: Modifier) = FittedText(
        text, style.copy(color = color, drawStyle = edge?.let { Stroke(it, join = StrokeJoin.Round) }), 33f,
        modifier.at(LETTERING_EDGE, CheckersTable.TITLE_BASELINE - LETTERING_RISE + down, GameTableFit.WIDTH - 2 * LETTERING_EDGE, LETTERING_HEIGHT),
    )
    Layer(Color(0xFF5D0D05), px(4.6f), 2f, Modifier.clearAndSetSemantics {})
    Layer(Color(0xFFFFF3D6), px(3.6f), 0f, Modifier.clearAndSetSemantics {})
    Layer(Color(0xFFB3261A), null, 0f, Modifier.semantics { heading() })
}

private val Ground = tableLight(0f to Color(0xFFFFC83D), 0.42f to Color(0xFFF4B223), 1f to Color(0xFFE0940F))
private val LineStyle = TextStyle(
    fontFamily = SourceSans3FontFamily, fontWeight = FontWeight.Bold, fontSize = 20.sp, lineHeight = 24.sp,
    color = Color(0xFF2A1204), textAlign = TextAlign.Center, lineBreak = LineBreak.Heading,
    lineHeightStyle = LineHeightStyle(LineHeightStyle.Alignment.Center, LineHeightStyle.Trim.None),
)

/** The caps of each side at the start. */
private const val CAPS = 12

/** Compose adds this over the first and under the last line, because the letters are taller than the line. */
private const val LINE_PAD = 2.3f

/** The box of the lettering: as wide as the board, its baseline [LETTERING_RISE] under its top. */
private const val LETTERING_EDGE = 12f
private const val LETTERING_HEIGHT = 48f
private const val LETTERING_RISE = 37.7f
