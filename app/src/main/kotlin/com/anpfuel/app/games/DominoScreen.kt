package com.anpfuel.app.games

import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.filled.SkipNext
import androidx.compose.material.icons.outlined.Lightbulb
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.currentStateAsState
import com.anpfuel.app.R
import com.anpfuel.domain.games.DominoGame
import com.anpfuel.domain.games.DominoMove
import com.anpfuel.domain.games.DominoSide
import com.anpfuel.domain.games.DominoTile
import com.anpfuel.domain.games.GameId
import kotlinx.coroutines.delay

/** B-BR-GAME-50 and 51: a match of dominoes against the phone. */
@Composable
internal fun DominoScreen(
    store: GamesStore,
    options: GameOptions,
    onOptions: (GameOptions) -> Unit,
    onBack: () -> Unit,
    modifier: Modifier = Modifier,
    match: MutableState<DominoGame> = rememberGame(store, GameId.DOMINOES, DominoGame.Companion::decode) { DominoGame.start(newSeed()) },
) {
    var game by match
    var pick by remember(game) { mutableStateOf<DominoPick?>(null) }
    var phoneDrew by rememberSaveable { mutableIntStateOf(0) }
    var asksNew by rememberSaveable { mutableStateOf(false) }
    var hasSheet by remember { mutableStateOf(false) }
    var showsResult by remember(game.roundResult) { mutableStateOf(false) }
    val view = LocalView.current

    fun show(next: DominoGame?) {
        if (next == null) return
        val action = next.lastAction
        phoneDrew = if (action?.side != DominoSide.PHONE) 0 else if (action.move == DominoMove.Draw) phoneDrew + 1 else phoneDrew
        game = next
        store.save(GameId.DOMINOES, next)
        if (next.matchWinner == DominoSide.PLAYER) store.finish(GameId.DOMINOES, 1)
        if (action?.side == DominoSide.PLAYER || next.roundResult != null) view.gameBuzz(options, strong = next.roundResult != null)
    }
    fun begin() = show(DominoGame.start(newSeed()))

    val isOnScreen = LocalLifecycleOwner.current.lifecycle.currentStateAsState().value == Lifecycle.State.RESUMED
    val isWatched = isOnScreen && !hasSheet && !asksNew
    LaunchedEffect(game, isWatched) {
        if (!isWatched || game.turn != DominoSide.PHONE || game.roundResult != null) return@LaunchedEffect
        delay(PHONE_PAUSE)
        show(game.phoneAction()?.let(game::act))
    }
    LaunchedEffect(game.roundResult) {
        if (game.roundResult == null) return@LaunchedEffect
        delay(RESULT_PAUSE)
        showsResult = true
    }

    val touches = DominoTouches(
        onTouch = { tile ->
            val ends = game.playableEnds(tile)
            when {
                !game.isPlayerTurn -> Unit
                // The line already says what to do when no tile fits.
                ends.isEmpty() -> pick = if (game.canDraw || game.canPass) null else DominoPick(tile, ends)
                pick?.isHint == true && pick?.tile == tile -> show(game.play(tile, pick!!.ends.first()))
                ends.size == 1 || game.ends[0] == game.ends[1] -> show(game.play(tile, ends.first()))
                else -> pick = DominoPick(tile, ends)
            }
        },
        onHold = { tile -> if (pick?.tile != tile) pick = DominoPick(tile, game.playableEnds(tile)) },
        onPlay = { tile, end -> show(game.play(tile, end)) },
    )
    val hasTile = game.player.hand.any { game.fits(it) }
    val isStuck = game.isPlayerTurn && !hasTile
    GamePage(
        title = stringResource(R.string.game_dominoes_title),
        onBack = onBack,
        help = listOf(
            R.string.game_dominoes_help_1, R.string.game_dominoes_help_2, R.string.game_dominoes_help_3,
            R.string.game_dominoes_help_4, R.string.game_dominoes_help_5,
        ),
        options = options,
        onOptions = onOptions,
        score = listOf(
            score(R.string.games_you, game.player.points, R.plurals.game_dominoes_points),
            score(R.string.games_phone, game.phone.points, R.plurals.game_dominoes_points),
            score(R.string.game_dominoes_pile, game.pile.size, R.plurals.game_dominoes_tiles),
        ),
        actions = listOf(
            if (isStuck && game.canPass) GameActionItem(
                stringResource(R.string.game_dominoes_pass), icon(Icons.Filled.SkipNext), main = true, note = stringResource(R.string.game_dominoes_none_fits), tag = "domino_pass",
            ) { show(game.pass()) }
            else GameActionItem(
                stringResource(R.string.game_dominoes_draw), painterResource(R.drawable.ic_game_draw), enabled = isStuck, main = isStuck,
                note = when {
                    isStuck -> stringResource(R.string.game_dominoes_none_fits)
                    // Nobody has a turn now.
                    game.roundResult != null -> ""
                    else -> stringResource(R.string.game_dominoes_can_play)
                },
                tag = "domino_draw",
            ) { show(game.draw()) },
            GameActionItem(stringResource(R.string.games_hint), icon(Icons.Outlined.Lightbulb), enabled = hasTile, tag = "game_hint") {
                (game.hint() as? DominoMove.Play)?.let { pick = DominoPick(it.tile, listOf(it.end), isHint = true) }
            },
            GameActionItem(stringResource(R.string.games_new), icon(Icons.Filled.Refresh), tag = "game_new") {
                if (game.isStarted && !game.isOver) asksNew = true else begin()
            },
        ),
        modifier = modifier,
        onSheet = { hasSheet = it },
        panel = if (!showsResult) null else ({ DominoResult(game, onNext = { show(game.nextRound()) }, onAgain = { begin() }, onBack = onBack) }),
    ) { DominoBoard(game, pick, dominoWords(game, pick, phoneDrew), options.lessMotion, touches) }
    if (asksNew) NewGameSheet(onConfirm = { begin() }) { asksNew = false }
}

/** Between two actions of the phone, so that the player can follow it. */
private const val PHONE_PAUSE = 700L

/** Time to see the last tile and the two open hands. */
private const val RESULT_PAUSE = 1_400L

@Composable
private fun dominoWords(game: DominoGame, pick: DominoPick?, phoneDrew: Int): DominoWords {
    val round = game.roundResult
    val phoneMove = game.lastAction?.takeIf { it.side == DominoSide.PHONE }?.move
    return DominoWords(
        phone = when {
            phoneMove == DominoMove.Pass -> stringResource(R.string.game_dominoes_phone_passed)
            phoneDrew > 0 -> counted(R.plurals.game_dominoes_phone_drew, phoneDrew)
            else -> counted(R.plurals.game_dominoes_phone_tiles, game.phone.hand.size)
        },
        heading = when {
            round != null -> roundTitle(round.winner)
            game.turn == DominoSide.PHONE -> stringResource(R.string.game_dominoes_phone_turn)
            else -> stringResource(R.string.game_dominoes_turn)
        },
        line = when {
            round != null -> if (round.isBlocked) stringResource(R.string.game_dominoes_blocked) else ""
            game.turn == DominoSide.PHONE -> ""
            pick != null -> when {
                pick.ends.isEmpty() -> stringResource(R.string.game_dominoes_no_fit)
                pick.isHint -> stringResource(R.string.game_dominoes_hint, dominoName(pick.tile))
                else -> stringResource(R.string.game_dominoes_choose)
            }
            game.canDraw -> stringResource(R.string.game_dominoes_must_draw)
            game.canPass -> stringResource(R.string.game_dominoes_must_pass)
            else -> game.openingTile?.let { stringResource(R.string.game_dominoes_open_with, dominoName(it)) }
                ?: if (game.chain.isEmpty()) stringResource(R.string.game_dominoes_open_any)
                else counted(R.plurals.game_dominoes_fits, game.player.hand.count { game.fits(it) })
        },
        // Who has touched a tile since then has heard it.
        news = if (pick == null) dominoNews(game, phoneDrew) else null,
    )
}

/** The tile that the player drew, or all that the phone did in its turn. */
@Composable
private fun dominoNews(game: DominoGame, phoneDrew: Int): String? {
    val action = game.lastAction ?: return null
    if (action.side == DominoSide.PLAYER) return action.drawn?.let { dominoName(it) }
    val end = when (val move = action.move) {
        // It goes on, and tells it at the end.
        DominoMove.Draw -> return null
        DominoMove.Pass -> stringResource(R.string.game_dominoes_phone_passed)
        is DominoMove.Play -> stringResource(R.string.game_dominoes_phone_played, dominoName(move.tile))
    }
    return if (phoneDrew > 0) counted(R.plurals.game_dominoes_phone_drew, phoneDrew) + ". " + end else end
}

@Composable
private fun score(label: Int, count: Int, unit: Int) = ScoreCell(stringResource(label), counted(unit, count)) { formatNumber(count) }

@Composable
internal fun dominoName(tile: DominoTile): String = stringResource(R.string.game_dominoes_tile, tile.a, tile.b)

@Composable
private fun roundTitle(winner: DominoSide?): String = stringResource(
    when (winner) {
        DominoSide.PLAYER -> R.string.game_dominoes_round_won
        DominoSide.PHONE -> R.string.game_dominoes_round_lost
        null -> R.string.game_dominoes_round_tie
    },
)

@Composable
private fun DominoResult(game: DominoGame, onNext: () -> Unit, onAgain: () -> Unit, onBack: () -> Unit) {
    val round = game.roundResult ?: return
    val text = listOfNotNull(
        if (round.isBlocked) stringResource(R.string.game_dominoes_blocked) else null,
        if (round.winner != null) counted(R.plurals.game_dominoes_round_points, round.points) else null,
        stringResource(R.string.game_dominoes_score, game.player.points, game.phone.points),
    ).joinToString("\n")
    when (game.matchWinner) {
        null -> GamePanel(roundTitle(round.winner), text) { PanelButton(R.string.game_dominoes_next_round, "game_result_main", onNext) }
        else -> GameResult(
            stringResource(if (game.matchWinner == DominoSide.PLAYER) R.string.game_dominoes_match_won else R.string.game_dominoes_match_lost),
            text, onAgain = onAgain, onBack = onBack,
        )
    }
}
