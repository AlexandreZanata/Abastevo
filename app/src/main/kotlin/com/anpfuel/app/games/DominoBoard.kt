package com.anpfuel.app.games

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.offset
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shadow
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.AwaitPointerEventScope
import androidx.compose.ui.input.pointer.PointerId
import androidx.compose.ui.input.pointer.PointerInputChange
import androidx.compose.ui.input.pointer.changedToDown
import androidx.compose.ui.input.pointer.changedToUp
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.SourceSans3FontFamily
import com.anpfuel.domain.games.DominoEnd
import com.anpfuel.domain.games.DominoGame
import com.anpfuel.domain.games.DominoLayout
import com.anpfuel.domain.games.DominoTable
import com.anpfuel.domain.games.DominoTile
import com.anpfuel.domain.games.GameTableFit

/** The words on the table: about the phone, whose turn it is and what to do now. Only TalkBack needs the [news], what happened last. */
internal class DominoWords(val phone: String, val heading: String, val line: String, val news: String?)

/** What a finger does on the table: a tap on a tile, the start of a drag, a tile that goes to an open end. */
internal class DominoTouches(val onTouch: (DominoTile) -> Unit, val onHold: (DominoTile) -> Unit, val onPlay: (DominoTile, DominoEnd) -> Unit)

/** The approved table. All its places come from [DominoTable]. */
@Composable
internal fun DominoBoard(game: DominoGame, pick: DominoPick?, words: DominoWords, lessMotion: Boolean, touches: DominoTouches) {
    val resources = LocalContext.current.resources
    val art = remember(resources) { DominoArt(resources) }
    GameTable(DominoTable.TITLE, DominoTable.BOARD, Modifier.drawBehind { dominoWood(art) }) {
        val places = remember(game, pick, top) { DominoPlaces(game, pick, DominoTable.layout(game.chain, game.start), top) }
        val scope = rememberCoroutineScope()
        val motion = remember { DominoMotion(places.figures, scope) }
        // Before this frame is drawn: an effect that is launched comes one frame later, and the new free places would flash.
        SideEffect { motion.show(places.figures, lessMotion) }

        Canvas(Modifier.fillMaxSize()) {
            inUnits {
                tiles(art, motion, DominoZone.PHONE)
                tiles(art, motion, DominoZone.CHAIN)
            }
        }
        ChainNode(game)
        places.open.forEach { FreePlace(it, places, motion, touches.onPlay) }
        TableWords(words, isOver = game.roundResult != null)
        Canvas(Modifier.fillMaxSize()) {
            inUnits {
                picture(art.rack, RACK.copy(y = RACK.y - top), RACK_SIZE)
                tiles(art, motion, DominoZone.HAND)
                picture(art.lip, RACK.copy(y = RACK.y - top), RACK_SIZE)
                for (figure in motion.figures) if (motion.isFlying(figure)) {
                    dominoShadow(art, figure, motion.pose(figure))
                    dominoTile(art, figure, motion.pose(figure))
                }
            }
        }
        places.figures.forEach { if (it.zone == DominoZone.HAND) HandNode(it, game, touches.onTouch) }
        Fingers(places, motion, lessMotion, touches)
    }
}

/** What lies where, for the picture and for the finger. The tray stands [lift] higher when the lettering left. */
private class DominoPlaces(val game: DominoGame, pick: DominoPick?, val layout: DominoLayout, private val lift: Float) {
    val figures = dominoFigures(game, layout, pick, lift)
    private val chosen = pick?.takeIf { it.ends.isNotEmpty() }
    val isChosen = chosen != null

    /** The ends that count now. */
    val open = chosen?.ends ?: DominoEnd.entries.filter { end -> game.player.hand.any { game.fits(it, end) } }

    /** The one tile that a touch on this end can mean. */
    fun tileFor(end: DominoEnd): DominoTile? =
        if (end !in open) null else if (chosen != null) chosen.tile else game.player.hand.singleOrNull { game.fits(it, end) }

    fun tileAt(at: Offset): DominoTile? = DominoTable.handAt(game.player.hand.size, at.x, at.y + lift)?.let(game.player.hand::get)
    fun endAt(at: Offset): DominoEnd? = DominoTable.placeAt(layout, at.x, at.y)
    fun takes(at: Offset): Boolean = tileAt(at) != null || endAt(at) != null
}

private fun DrawScope.tiles(art: DominoArt, motion: DominoMotion, zone: DominoZone) {
    val figures = motion.figures.filter { it.zone == zone && !motion.isFlying(it) }
    for (figure in figures) dominoShadow(art, figure, motion.pose(figure))
    for (figure in figures) {
        val pose = motion.pose(figure)
        if (figure.isMarked && zone == DominoZone.HAND) dominoEdge(figure, pose)
        dominoTile(art, figure, pose)
        if (figure.isMarked && zone == DominoZone.CHAIN) dominoLastMark(figure, pose)
    }
}

@Composable
private fun GameTableScope.TableWords(words: DominoWords, isOver: Boolean) {
    // The panel speaks the end of a round.
    val spoken = if (isOver) words.news else listOfNotNull(words.news, words.line.ifEmpty { words.heading }).joinToString(". ")
    val style = TextStyle(fontFamily = SourceSans3FontFamily, fontWeight = FontWeight.SemiBold)
    FittedText(
        words.phone, style.copy(color = GameColors.Cream, shadow = Shadow(Color.Black, Offset(0f, px(1f)), px(2f))), 16f,
        Modifier.at(12f, DominoTable.PHONE_TEXT_TOP + top, GameTableFit.WIDTH - 24, 20f),
    )
    GameHeading(words.heading, DominoTable.TITLE_TOP, DominoTable.TITLE, 40f, Color(0xFF8D1C10))
    FittedText(
        if (showsTitle) words.line else words.line.ifEmpty { words.heading },
        style.copy(color = GameColors.Text, shadow = Shadow(Color.Black, Offset(0f, px(1f)), px(3f))), 18f,
        Modifier.at(12f, DominoTable.LINE_TOP, GameTableFit.WIDTH - 24, DominoTable.LINE_HEIGHT).semantics(mergeDescendants = true) {
            if (spoken == null) return@semantics
            contentDescription = spoken
            liveRegion = LiveRegionMode.Polite
        }.testTag("domino_line"),
    )
}

/** The whole line of play is one node: what counts are its two ends. */
@Composable
private fun GameTableScope.ChainNode(game: DominoGame) {
    val text = if (game.ends.isEmpty()) stringResource(R.string.game_dominoes_line_empty)
    else stringResource(R.string.game_dominoes_line, game.ends[0], game.ends[1])
    Box(
        Modifier.at(10f, DominoTable.TOP + top, GameTableFit.WIDTH - 20, DominoTable.BOTTOM - DominoTable.TOP).semantics {
            contentDescription = text
            liveRegion = LiveRegionMode.Polite
        },
    )
}

@Composable
private fun GameTableScope.FreePlace(end: DominoEnd, places: DominoPlaces, motion: DominoMotion, onPlay: (DominoTile, DominoEnd) -> Unit) {
    val box = places.layout.places.getValue(end)
    val number = places.game.ends.getOrNull(end.ordinal)
    val tile = places.tileFor(end)
    val text = number?.let { stringResource(R.string.game_dominoes_end, it) }
    Box(
        Modifier.at(box.x, box.y + top, box.width, box.height).graphicsLayer { alpha = motion.progress }
            .drawBehind { dominoPlace(places.isChosen) }.testTag("domino_place_$end").clearAndSetSemantics {
                if (text == null || tile == null) return@clearAndSetSemantics
                contentDescription = text
                role = Role.Button
                onClick { onPlay(tile, end); true }
            },
        contentAlignment = Alignment.Center,
    ) {
        if (number != null) {
            Text(
                "$number", Modifier.offset(y = (-4).dp), color = if (places.isChosen) GameColors.Cream else GameColors.Mark,
                style = TextStyle(fontFamily = SignFontFamily, fontWeight = FontWeight.Bold, fontSize = 28.sp, lineHeight = 28.sp),
            )
        }
    }
}

/** A tile of the hand for TalkBack. The finger goes through [Fingers]. */
@Composable
private fun GameTableScope.HandNode(figure: DominoFigure, game: DominoGame, onTouch: (DominoTile) -> Unit) {
    val tile = figure.key as DominoTile
    val name = dominoName(tile)
    val text = if (game.fits(tile)) stringResource(R.string.game_dominoes_tile_fits, name) else name
    Box(
        Modifier.at(figure.box.x, figure.box.y + top, figure.box.width, figure.box.height).semantics {
            contentDescription = text
            if (game.isPlayerTurn) {
                role = Role.Button
                onClick { onTouch(tile); true }
            }
        },
    )
}

/** A finger on the table since [start], in units, that did nothing yet. */
private class DominoFinger(val start: Offset, val tile: DominoTile?, val place: DominoEnd?)

/**
 * A tap on a tile or on a free place, or a tile that is dragged to its place. The first finger that does one of these plays.
 * The others on the table then, like the thumb of the hand that holds the phone, do nothing any more. A button does the
 * same to them.
 */
@Composable
private fun Fingers(places: DominoPlaces, motion: DominoMotion, lessMotion: Boolean, touches: DominoTouches) {
    val now by rememberUpdatedState(places)
    val isInstant by rememberUpdatedState(lessMotion)
    val on by rememberUpdatedState(touches)
    val hands = LocalGameHands.current
    Box(
        Modifier.fillMaxSize().pointerInput(motion) {
            awaitPointerEventScope {
                val resting = mutableMapOf<PointerId, DominoFinger>()
                hands.rest = resting::clear
                while (true) for (change in awaitPointerEvent().changes) {
                    val at = change.position / density
                    if (change.changedToDown() && now.takes(at)) resting[change.id] = DominoFinger(at, now.tileAt(at), now.endAt(at))
                    val finger = resting[change.id] ?: continue
                    when {
                        // The system took the finger away.
                        change.isConsumed -> resting -= change.id
                        change.changedToUp() -> {
                            resting.clear()
                            // Also a tile that does not fit and was dragged to a place: no other tile goes there instead.
                            if (finger.tile != null) on.onTouch(finger.tile)
                            else if (finger.place == now.endAt(at)) finger.place?.let { end -> now.tileFor(end)?.let { on.onPlay(it, end) } }
                        }
                        finger.tile != null && now.game.fits(finger.tile) && (at - finger.start).getDistance() > SLOP -> {
                            resting.clear()
                            drag(change, finger.start, finger.tile, motion, { now }, { on }) { isInstant }
                            break
                        }
                    }
                }
            }
        },
    )
}

/** Takes the [tile] along with its finger until it leaves, and tells where it goes. */
private suspend fun AwaitPointerEventScope.drag(
    first: PointerInputChange, start: Offset, tile: DominoTile, motion: DominoMotion,
    places: () -> DominoPlaces, touches: () -> DominoTouches, isInstant: () -> Boolean,
) {
    val pose = places().figures.firstOrNull { it.key == tile }?.let(motion::pose) ?: return
    var at = first.position / density
    fun middle() = Offset(pose.x, pose.y) + at - start
    fun hold() = middle().let { motion.hold(tile, pose.copy(x = it.x, y = it.y)) }
    touches().onHold(tile)
    hold()
    val isUp = follow(first.id) {
        at = it / density
        hold()
    }
    motion.release(isInstant())
    if (!isUp) return
    // The finger or the middle of the tile: who holds a tile at its lower half aims with the tile.
    val end = places().endAt(at) ?: places().endAt(middle())
    if (end != null && places().game.fits(tile, end)) touches().onPlay(tile, end)
    else if (places().tileAt(at) == tile) touches().onTouch(tile) // a hand that shakes
}

/** Tells where the [finger] is until it leaves, whatever the other fingers do. False when the system took the touch away. */
private suspend fun AwaitPointerEventScope.follow(finger: PointerId, onMove: (Offset) -> Unit): Boolean {
    while (true) {
        val change = awaitPointerEvent().changes.firstOrNull { it.id == finger }
        if (change == null || change.isConsumed) return false
        if (change.changedToUp()) return true
        change.consume()
        onMove(change.position)
    }
}

/** A finger that moves less than this only touches. */
private const val SLOP = 12f

/** Both pictures of the tray, the back and the front board. */
private val RACK = Offset(0f, 430f)
private val RACK_SIZE = Size(412f, 196f)
