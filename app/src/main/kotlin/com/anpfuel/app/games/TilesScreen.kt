package com.anpfuel.app.games

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.focusable
import androidx.compose.foundation.systemGestureExclusion
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.Undo
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.outlined.Lightbulb
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.input.pointer.PointerId
import androidx.compose.ui.input.pointer.changedToDownIgnoreConsumed
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.positionInRoot
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import com.anpfuel.app.R
import com.anpfuel.domain.games.GameId
import com.anpfuel.domain.games.GameTableFit
import com.anpfuel.domain.games.TilesGame
import com.anpfuel.domain.games.TilesMove
import com.anpfuel.domain.games.TilesTable

/** B-BR-GAME-10 and 11: the page of 2048. */
@Composable
internal fun TilesScreen(
    store: GamesStore,
    options: GameOptions,
    onOptions: (GameOptions) -> Unit,
    onBack: () -> Unit,
    modifier: Modifier = Modifier,
) {
    var game by rememberGame(store, GameId.TILES, TilesGame::decode) { TilesGame.start(newSeed()) }
    var hint by remember(game) { mutableStateOf<TilesMove?>(null) }
    // Stays true after an undo, so the same game does not celebrate 2048 twice.
    var told by rememberSaveable { mutableStateOf(game.reached) }
    var motion by remember { mutableStateOf(Animatable(1f)) }
    var asksNew by rememberSaveable { mutableStateOf(false) }
    val view = LocalView.current

    fun act(next: TilesGame, moves: Boolean = true) {
        if (next.score > game.score) store.finish(GameId.TILES, next.score)
        view.gameBuzz(options, strong = next.reached && !told)
        told = next.isStarted && (told || next.reached)
        motion = Animatable(if (moves && !options.lessMotion) 0f else 1f)
        game = next
        store.save(GameId.TILES, next)
    }
    fun play(move: TilesMove): Boolean = game.play(move)?.let { act(it) } != null
    fun startNew() = act(TilesGame.start(newSeed()))

    LaunchedEffect(motion) { if (motion.value < 1f) motion.animateTo(1f, tween(MOTION_MILLIS, easing = LinearEasing)) }
    // The last plates get to their places before the result covers them.
    val settled by remember { derivedStateOf { motion.value == 1f } }

    GamePage(
        title = stringResource(R.string.game_tiles_title),
        onBack = onBack,
        help = listOf(R.string.game_tiles_help_1, R.string.game_tiles_help_2, R.string.game_tiles_help_3, R.string.game_tiles_help_4),
        options = options,
        onOptions = onOptions,
        score = listOf(
            ScoreCell(stringResource(R.string.games_points)) { formatNumber(game.score) },
            ScoreCell(stringResource(R.string.games_record)) { formatNumber(maxOf(store.record(GameId.TILES), game.score)) },
            ScoreCell(stringResource(R.string.games_moves)) { formatNumber(game.moves) },
        ),
        actions = listOf(
            GameActionItem(stringResource(R.string.games_undo), icon(Icons.AutoMirrored.Filled.Undo), enabled = game.isStarted, tag = "game_undo") {
                game.undo()?.let { act(it, moves = false) }
            },
            GameActionItem(stringResource(R.string.games_hint), icon(Icons.Outlined.Lightbulb), enabled = !game.isOver, tag = "game_hint") {
                hint = game.hint()
            },
            GameActionItem(stringResource(R.string.games_new), icon(Icons.Filled.Refresh), tag = "game_new") {
                if (game.isStarted && !game.isOver) asksNew = true else startNew()
            },
        ),
        modifier = modifier,
        panel = if (!game.isOver) null else ({
            if (settled) GameResult(
                stringResource(R.string.games_over), stringResource(R.string.game_tiles_result, formatNumber(game.score)),
                record = game.score == store.record(GameId.TILES), onAgain = { startNew() }, onBack = onBack,
            )
        }),
    ) { TilesTray(game, hint, { motion.value }) { play(it) } }
    if (asksNew) NewGameSheet(onConfirm = { startNew() }) { asksNew = false }
}

/** The approved table. [onMove] returns whether the move changed the board. */
@Composable
internal fun TilesTray(game: TilesGame, hint: TilesMove?, motion: () -> Float, onMove: (TilesMove) -> Boolean) {
    val move by rememberUpdatedState(onMove)
    GameTable(
        TilesTable.TITLE, TilesTable.BOARD, Modifier.testTag("game_table").background(GROUND).swipes { move(it) }, AIR_BELOW,
    ) { TilesTableContent(game, hint, motion, onMove) }
}

@Composable
private fun GameTableScope.TilesTableContent(game: TilesGame, hint: TilesMove?, motion: () -> Float, onMove: (TilesMove) -> Boolean) {
    val focus = remember { FocusRequester() }
    LaunchedEffect(game.isOver) { if (!game.isOver) focus.requestFocus() }
    val empty = stringResource(R.string.game_tiles_empty)
    val rows = game.board.chunked(4).mapIndexed { index, row ->
        stringResource(R.string.game_tiles_row, index + 1, row.joinToString { if (it == 0) empty else "$it" })
    }
    val description = stringResource(R.string.game_tiles_board, rows.joinToString(". "))
    val ways = TilesMove.entries.map { move -> CustomAccessibilityAction(stringResource(move.text)) { onMove(move) } }

    Sprite(R.drawable.game_2048_tray, 0f, TilesTable.TRAY_PICTURE_Y, GameTableFit.WIDTH, TilesTable.TRAY_PICTURE_HEIGHT)
    GameHeading(stringResource(R.string.game_tiles_heading), TilesTable.LETTERING_Y, TilesTable.LETTERING_HEIGHT, TilesTable.LETTERING_SIZE, HEADING_EDGE)
    GameStatus(
        stringResource(hint?.text ?: game.status), TilesTable.LINE_Y, height = LINE_HEIGHT, size = TilesTable.LINE_SIZE,
        modifier = Modifier.semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite },
    )
    TilesPlates(
        game, hint, motion,
        Modifier.at(TilesTable.TRAY_X, TilesTable.TRAY_Y, TilesTable.TRAY_SIZE, TilesTable.TRAY_SIZE)
            // A swipe that starts at the side of the phone is a move, not "back". Android grants this only to the lowest
            // 200 dp of what it is asked for, so it is asked for the rows of the tray and not for the air under them.
            .systemGestureExclusion { tray ->
                val side = tray.positionInRoot().x
                Rect(-side, 0f, tray.size.width + side, tray.size.height.toFloat())
            }
            .semantics {
                contentDescription = description
                customActions = ways
                liveRegion = LiveRegionMode.Polite
            }
            .onKeyEvent { event ->
                val move = ARROWS[event.key]
                if (move == null || game.isOver) return@onKeyEvent false
                if (event.type == KeyEventType.KeyDown && event.nativeKeyEvent.repeatCount == 0) onMove(move)
                true
            }
            .focusRequester(focus).focusable(),
    )
}

/**
 * One move for one movement of a finger, however far it goes. A finger that only rests, like the thumb that holds the
 * phone, does not stop another one. A move uses up every finger that is down, so two that go together play once.
 */
private fun Modifier.swipes(onMove: (TilesMove) -> Unit): Modifier = pointerInput(Unit) {
    awaitPointerEventScope {
        val starts = mutableMapOf<PointerId, Offset>()
        while (true) {
            var move: TilesMove? = null
            for (finger in awaitPointerEvent().changes) {
                if (finger.changedToDownIgnoreConsumed()) starts[finger.id] = finger.position
                val way = finger.position - (starts[finger.id] ?: continue)
                move = move ?: TilesTable.swipe(way.x.toDp().value, way.y.toDp().value)
                if (!finger.pressed) starts -= finger.id
            }
            move?.let { starts.clear(); onMove(it) }
        }
    }
}

private val TilesGame.status: Int
    get() = when {
        isOver -> R.string.game_tiles_status_over
        reached -> R.string.game_tiles_status_reached
        largest == TilesGame.GOAL / 2 -> R.string.game_tiles_status_near
        isStarted -> R.string.game_tiles_status_middle
        else -> R.string.game_tiles_status_start
    }

private val TilesMove.text: Int
    get() = when (this) {
        TilesMove.LEFT -> R.string.game_tiles_left
        TilesMove.RIGHT -> R.string.game_tiles_right
        TilesMove.UP -> R.string.game_tiles_up
        TilesMove.DOWN -> R.string.game_tiles_down
    }

private val ARROWS = mapOf(
    Key.DirectionLeft to TilesMove.LEFT, Key.DirectionRight to TilesMove.RIGHT,
    Key.DirectionUp to TilesMove.UP, Key.DirectionDown to TilesMove.DOWN,
)
private val GROUND = tableLight(0f to Color(0xFFD2422F), 0.45f to Color(0xFFB52A1B), 1f to Color(0xFF8D1C10))
private val HEADING_EDGE = Color(0xFF5D0D05)
private const val LINE_HEIGHT = 22f

/** Under the tray, on the page that the owner approved. */
private const val AIR_BELOW = 59f
private const val MOTION_MILLIS = 200
