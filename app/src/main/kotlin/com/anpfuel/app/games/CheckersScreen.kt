package com.anpfuel.app.games

import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.Undo
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.outlined.Lightbulb
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import com.anpfuel.app.R
import com.anpfuel.domain.games.CheckersEntry
import com.anpfuel.domain.games.CheckersGame
import com.anpfuel.domain.games.CheckersLevel
import com.anpfuel.domain.games.CheckersMove
import com.anpfuel.domain.games.CheckersResult
import com.anpfuel.domain.games.CheckersSide
import com.anpfuel.domain.games.GameId
import com.anpfuel.domain.games.best
import com.anpfuel.domain.games.hint
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

private val Help = listOf(R.string.game_checkers_help_1, R.string.game_checkers_help_2, R.string.game_checkers_help_3, R.string.game_checkers_help_4)

/** Damas, B-BR-GAME-40 to 42. */
@Composable
internal fun CheckersScreen(store: GamesStore, options: GameOptions, onOptions: (GameOptions) -> Unit, onBack: () -> Unit, modifier: Modifier = Modifier) {
    fun fresh() = CheckersGame.start(CheckersGame.nextOpener(CheckersSide.entries.find { it.name == store.lastOpener }), newSeed())
    var game by rememberGame(store, GameId.CHECKERS, CheckersGame::decode, ::fresh)
    var choice by remember(game) { mutableStateOf<CheckersChoice?>(null) }
    // The piece that the player touched and that cannot move.
    var refused by remember(game) { mutableStateOf<Int?>(null) }
    var slide by remember { mutableStateOf<CheckersSlide?>(null) }
    var asksNew by rememberSaveable { mutableStateOf(false) }
    val view = LocalView.current
    val scope = rememberCoroutineScope()

    // The only piece that can move shows by itself where it goes.
    val only = remember(game) { if (game.isPlayerTurn) game.movable.singleOrNull()?.let(game::choose)?.let { CheckersChoice.of(game, it) } else null }
    val shown = choice ?: only

    fun show(next: CheckersGame, motion: CheckersSlide? = null) {
        view.gameBuzz(options, strong = next.isOver || motion != null && motion.became != motion.piece)
        slide = motion.takeUnless { options.lessMotion }
        game = next
        store.save(GameId.CHECKERS, next)
        // A game that the player left untouched does not use up the turn to open.
        if (next.isStarted) store.lastOpener = next.opener.name
    }

    /** [done] squares of the way are behind the piece already. */
    fun play(move: CheckersMove, done: Int = 0) {
        val old = game.board
        val next = game.play(move) ?: return
        val piece = old[move.from] ?: return
        show(next, CheckersSlide((listOf(move.from) + move.path).drop(done), piece, next.board[move.to] ?: piece, move.taken.associateWith { old[it] ?: piece }))
        if (next.result == CheckersResult.PLAYER_WINS) store.finish(GameId.CHECKERS, 1)
    }

    /** The steps of a half-entered capture go back at once, also while the piece still walks. */
    fun choose(next: CheckersChoice?, blocked: Int? = null) {
        if (choice?.isHalfway == true) slide = null
        choice = next
        refused = blocked
    }

    /** The piece goes as far as the player decided; the rest of the capture needs another touch. */
    fun go(from: CheckersChoice, entry: CheckersEntry) {
        entry.move?.let { return play(it, from.entry.path.size) }
        val piece = game.board[entry.from] ?: return
        choose(CheckersChoice.of(game, entry))
        slide = CheckersSlide(listOf(from.at) + entry.path.drop(from.entry.path.size), piece).takeUnless { options.lessMotion }
    }

    fun touch(square: Int) {
        if (!game.isPlayerTurn) return
        // Not [shown]: two quick touches may come before the page is drawn again.
        val from = choice ?: only
        val entry = from?.touch(square)
        // A touch on a piece that waits in its capture starts that capture again.
        val own = game.choose(choice?.takeIf { it.isHalfway && it.at == square }?.entry?.from ?: square)
        when {
            entry != null -> go(from, entry)
            own != null -> choose(CheckersChoice.of(game, own))
            game.board[square]?.side == CheckersSide.PLAYER -> choose(null, blocked = square)
        }
    }

    fun startNew() = show(fresh())

    val answer by rememberUpdatedState<(CheckersMove) -> Unit> { play(it) }
    LaunchedEffect(game) {
        val asked = game
        if (asked.turn != CheckersSide.PHONE || asked.isOver) return@LaunchedEffect
        val level = options.level
        val move = async(Dispatchers.Default) { asked.best(level) }
        delay(ANSWER_MILLIS)
        // An undo or a new game in this very moment comes first.
        move.await()?.let { if (game === asked) answer(it) }
    }
    LaunchedEffect(slide) {
        val motion = slide
        motion?.run()
        if (slide === motion) slide = null
    }

    val isHalfway = choice?.isHalfway == true
    GamePage(
        title = stringResource(R.string.game_checkers_title), onBack = onBack, help = Help, options = options, onOptions = onOptions, modifier = modifier,
        score = listOf(
            pieces(game, CheckersSide.PLAYER, R.string.games_you, R.drawable.game_checkers_red),
            pieces(game, CheckersSide.PHONE, R.string.games_phone, R.drawable.game_checkers_cream),
            stringResource(options.level.label).let { ScoreCell(stringResource(R.string.games_level), weight = 0.7f) { it } },
        ),
        actions = listOf(
            GameActionItem(stringResource(R.string.games_undo), icon(Icons.AutoMirrored.Filled.Undo), enabled = isHalfway || game.canUndo && !game.isOver, tag = "game_undo") {
                if (isHalfway) choose(null) else game.undo()?.let { show(it) }
            },
            GameActionItem(stringResource(R.string.games_hint), icon(Icons.Outlined.Lightbulb), enabled = game.isPlayerTurn, tag = "game_hint") {
                scope.launch {
                    val asked = game
                    val move = withContext(Dispatchers.Default) { asked.hint() } ?: return@launch
                    if (game === asked) choose(CheckersChoice.hint(asked, move))
                }
            },
            GameActionItem(stringResource(R.string.games_new), icon(Icons.Filled.Refresh), tag = "game_new") {
                if (game.isStarted && !game.isOver) asksNew = true else startNew()
            },
        ),
        choices = {
            OptionChoice(stringResource(R.string.games_level), CheckersLevel.entries, options.level, { stringResource(it.label) }) { onOptions(options.copy(level = it)) }
        },
        panel = if (!game.isOver) null else ({
            // The last piece arrives first.
            if (slide == null) game.result?.let { GameResult(stringResource(it.title), stringResource(it.reason), onAgain = { startNew() }, onBack = onBack) }
        }),
    ) {
        val news = if (choice == null) checkersNews(game, refused) else null
        CheckersBoard(game, shown, stringResource(game.line(choice, refused != null)), news, slide) { touch(it) }
    }
    if (asksNew) NewGameSheet(onConfirm = { startNew() }) { asksNew = false }
}

@Composable
private fun pieces(game: CheckersGame, side: CheckersSide, name: Int, picture: Int): ScoreCell {
    val count = game.count(side)
    return ScoreCell(
        stringResource(name), counted(R.plurals.game_checkers_pieces, count), painterResource(picture),
        active = game.turn == side && !game.isOver,
    ) { formatNumber(count) }
}

/** What to do now, after the player touched a piece or asked for a hint, or before it. */
private fun CheckersGame.line(choice: CheckersChoice?, isRefused: Boolean): Int = when {
    isOver -> R.string.games_over
    turn == CheckersSide.PHONE -> R.string.game_checkers_thinking
    isRefused -> if (mustTake) R.string.game_checkers_most else R.string.game_checkers_blocked
    choice == null -> if (mustTake) R.string.game_checkers_must_take else R.string.game_checkers_turn
    choice.isHint -> R.string.game_checkers_hint
    choice.isHalfway -> R.string.game_checkers_go_on
    else -> R.string.game_checkers_choose
}

private val CheckersResult.title: Int
    get() = when (this) {
        CheckersResult.PLAYER_WINS -> R.string.games_you_won
        CheckersResult.PHONE_WINS -> R.string.games_phone_won
        CheckersResult.DRAW_KINGS, CheckersResult.DRAW_REPETITION -> R.string.games_draw
    }

private val CheckersResult.reason: Int
    get() = when (this) {
        CheckersResult.PLAYER_WINS -> R.string.game_checkers_won_text
        CheckersResult.PHONE_WINS -> R.string.game_checkers_lost_text
        CheckersResult.DRAW_KINGS -> R.string.game_checkers_draw_kings
        CheckersResult.DRAW_REPETITION -> R.string.game_checkers_draw_repeat
    }

private val CheckersLevel.label: Int
    get() = when (this) {
        CheckersLevel.EASY -> R.string.games_level_easy
        CheckersLevel.MEDIUM -> R.string.games_level_medium
        CheckersLevel.HARD -> R.string.games_level_hard
    }

/** So that the player can follow the answer of the phone. */
private const val ANSWER_MILLIS = 600L
