package com.anpfuel.app.games

import androidx.compose.animation.core.animate
import androidx.compose.animation.core.tween
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.anpfuel.domain.games.DominoBox
import com.anpfuel.domain.games.DominoEnd
import com.anpfuel.domain.games.DominoGame
import com.anpfuel.domain.games.DominoLayout
import com.anpfuel.domain.games.DominoMove
import com.anpfuel.domain.games.DominoSide
import com.anpfuel.domain.games.DominoTable
import com.anpfuel.domain.games.DominoTile
import kotlin.math.floor
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

/** The tile that the player touched or that the hint names, and the [ends] where it may go; none when it does not fit. */
internal data class DominoPick(val tile: DominoTile, val ends: List<DominoEnd>, val isHint: Boolean = false)

internal enum class DominoZone { PHONE, CHAIN, HAND }

/** The middle of a tile, the side of half of it and where its smaller number points, in degrees from the top. */
internal data class DominoPose(val x: Float, val y: Float, val half: Float, val angle: Float = 0f)

/** A tile of the picture. The [key] follows it from one picture to the next; a closed one has only its place in the row. */
internal data class DominoFigure(
    val key: Any,
    val zone: DominoZone,
    val box: DominoBox,
    val first: Int,
    val second: Int,
    val isClosed: Boolean = false,
    val isMarked: Boolean = false,
) {
    val isUpright = box.height > box.width

    /** Where it lies when nothing moves. */
    val rest = DominoPose(box.centerX, box.centerY, minOf(box.width, box.height), (if (isUpright) 0f else -90f) + (if (first > second) 180f else 0f))
}

/** All the tiles of the picture. The tray stands [lift] higher when the lettering left. */
internal fun dominoFigures(game: DominoGame, layout: DominoLayout, pick: DominoPick?, lift: Float): List<DominoFigure> {
    val phone = DominoTable.phoneHand(game.phone.hand.size).zip(game.phone.hand).mapIndexed { place, (box, tile) ->
        DominoFigure(place, DominoZone.PHONE, box, tile.a, tile.b, isClosed = game.roundResult == null)
    }
    val last = game.lastAction?.takeIf { it.side == DominoSide.PHONE }?.move as? DominoMove.Play
    val chain = layout.pieces.zip(game.chain) { piece, link ->
        DominoFigure(link.tile, DominoZone.CHAIN, piece.box, piece.first, piece.second, isMarked = link.tile == last?.tile)
    }
    val rise = DominoTable.handRise(game.player.hand.size)
    val hand = DominoTable.hand(game.player.hand.size).zip(game.player.hand) { box, tile ->
        val fits = game.fits(tile)
        // The number that counts now is on top.
        val isTurned = tile.b in game.ends && tile.a !in game.ends
        DominoFigure(
            tile, DominoZone.HAND, box.copy(y = box.y - lift - if (fits) rise else 0f),
            if (isTurned) tile.b else tile.a, if (isTurned) tile.a else tile.b,
            isMarked = if (pick == null || pick.ends.isEmpty()) fits else tile == pick.tile,
        )
    }
    return phone + chain + hand
}

internal val DominoGame.isPlayerTurn: Boolean get() = turn == DominoSide.PLAYER && roundResult == null

/** The player may play this tile now, at this end when one is given. */
internal fun DominoGame.fits(tile: DominoTile, end: DominoEnd? = null): Boolean =
    isPlayerTurn && playableEnds(tile).let { if (end == null) it.isNotEmpty() else end in it }

/** Brings the picture to the game in a short slide. The game never waits for it. */
@Stable
internal class DominoMotion(start: List<DominoFigure>, private val scope: CoroutineScope) {
    var figures by mutableStateOf(start)
        private set
    var progress by mutableFloatStateOf(1f)
        private set
    private var from = emptyMap<Any, DominoPose>()
    private var travellers = emptySet<Any>()
    private var slide: Job? = null

    /** The tile under the finger. */
    var held by mutableStateOf<Pair<DominoTile, DominoPose>?>(null)
        private set

    fun pose(figure: DominoFigure): DominoPose {
        held?.let { (tile, pose) -> if (tile == figure.key) return pose }
        val old = from[figure.key]
        if (progress == 1f || old == null) return figure.rest
        val left = 1 - progress
        val rest = figure.rest
        return DominoPose(
            rest.x + (old.x - rest.x) * left, rest.y + (old.y - rest.y) * left, rest.half + (old.half - rest.half) * left,
            rest.angle + shortWay(old.angle - rest.angle, if (figure.first == figure.second) 180f else 360f) * left,
        )
    }

    /** On its way between two parts of the table or under the finger, so it is over everything else. */
    fun isFlying(figure: DominoFigure): Boolean = figure.key == held?.first || progress < 1f && figure.key in travellers

    fun show(next: List<DominoFigure>, isInstant: Boolean) {
        if (next == figures) return
        val poses = figures.associate { it.key to pose(it) }
        val zones = figures.associate { it.key to it.zone }
        val phoneRow = figures.lastOrNull { it.zone == DominoZone.PHONE }?.let(::pose) ?: PILE
        travellers = next.filter { zones[it.key] != it.zone }.map { it.key }.toSet()
        figures = next
        go(next.associate { it.key to (poses[it.key] ?: if (it.zone == DominoZone.CHAIN) phoneRow else PILE) }, isInstant)
    }

    fun hold(tile: DominoTile, pose: DominoPose) { held = tile to pose }

    /** The finger left: the tile goes back to its place, or on from here when the game takes it. */
    fun release(isInstant: Boolean) {
        val poses = figures.associate { it.key to pose(it) }
        travellers = setOfNotNull(held?.first)
        held = null
        go(poses, isInstant)
    }

    private fun go(poses: Map<Any, DominoPose>, isInstant: Boolean) {
        slide?.cancel()
        from = poses
        progress = 1f
        if (isInstant || figures.all { poses[it.key] == it.rest }) return
        progress = 0f
        slide = scope.launch { animate(0f, 1f, animationSpec = tween(MILLIS)) { value, _ -> progress = value } }
    }

    private companion object {
        const val MILLIS = 220

        /** Tiles from the pile come from its number, over the table. */
        val PILE = DominoPose(340f, -60f, 36f)

        /** The same turn within half a [circle]; a double looks the same after half a turn. */
        fun shortWay(turn: Float, circle: Float): Float = turn - circle * floor(turn / circle + 0.5f)
    }
}
