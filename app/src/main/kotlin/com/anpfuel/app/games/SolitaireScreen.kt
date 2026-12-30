package com.anpfuel.app.games

import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.Undo
import androidx.compose.material.icons.filled.DoneAll
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.outlined.Lightbulb
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.SnapshotMutationPolicy
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.stringResource
import androidx.lifecycle.compose.LifecycleResumeEffect
import com.anpfuel.app.R
import com.anpfuel.domain.games.GameId
import com.anpfuel.domain.games.SolitaireAction
import com.anpfuel.domain.games.SolitaireGame
import com.anpfuel.domain.games.SolitairePlace
import com.anpfuel.domain.games.SolitaireSpot
import kotlinx.coroutines.delay

private val Help = listOf(
    R.string.game_solitaire_help_1, R.string.game_solitaire_help_2, R.string.game_solitaire_help_3,
    R.string.game_solitaire_help_4, R.string.game_solitaire_help_5,
)

/** Paciência, B-BR-GAME-30 to 32. */
@Composable
internal fun SolitaireScreen(store: GamesStore, options: GameOptions, onOptions: (GameOptions) -> Unit, onBack: () -> Unit, modifier: Modifier = Modifier) =
    SolitairePage(
        rememberGame(store, GameId.SOLITAIRE, SolitaireGame::decode) { SolitaireGame.start(newSeed()) },
        store, options, onOptions, onBack, modifier,
    )

/** The same position with another time. */
private object SamePosition : SnapshotMutationPolicy<SolitaireGame> {
    override fun equivalent(a: SolitaireGame, b: SolitaireGame) = a.columns === b.columns && a.moves == b.moves
}

/** The screen of any game, also of one that no deal gives, as the approved page. */
@Composable
internal fun SolitairePage(
    current: MutableState<SolitaireGame>, store: GamesStore, options: GameOptions, onOptions: (GameOptions) -> Unit, onBack: () -> Unit, modifier: Modifier,
) {
    val view = LocalView.current
    val scope = rememberCoroutineScope()
    val motion = remember { SolitaireMotion(scope) }
    // The time changes [current] every second. Only the clock follows it, the page looks at the position.
    val game by remember(current) { derivedStateOf(SamePosition) { current.value } }
    var hint by remember { mutableStateOf<SolitaireAction?>(null) }
    var message by remember { mutableStateOf<Int?>(null) }
    // Only TalkBack says it: the card that shows after an action, or the one that has no place.
    var news by remember { mutableStateOf<SolitaireSpot?>(null) }
    var finishing by rememberSaveable { mutableStateOf(false) }
    var hasSheet by remember { mutableStateOf(false) }
    var asksNew by rememberSaveable { mutableStateOf(false) }
    var record by rememberSaveable { mutableStateOf(false) }

    fun show(next: SolitaireGame) {
        val isNew = next.seed != current.value.seed
        motion.follow(current.value, next, still = options.lessMotion || isNew)
        news = if (isNew || finishing) null else next.news(current.value)
        current.value = next
        hint = null
        message = null
        store.save(GameId.SOLITAIRE, next)
        if (next.isOver) record = store.finish(GameId.SOLITAIRE, next.seconds)
        if (!finishing || next.isOver) view.gameBuzz(options, strong = next.isOver)
    }

    fun play(action: SolitaireAction) {
        if (!finishing) current.value.play(action)?.let(::show)
    }

    /** Returns true when a card left its place. */
    fun touch(spot: SolitaireSpot): Boolean {
        if (finishing) return false
        val action = current.value.touch(spot.place, spot.index, hint)
        when {
            action != null -> play(action)
            // A card on its suit pile is where it belongs.
            spot.place !is SolitairePlace.Pile && current.value.canTake(spot.place, spot.index) -> {
                hint = null
                message = R.string.game_solitaire_no_place
                news = spot
                if (!options.lessMotion) motion.shake(current.value, spot)
            }
        }
        return action is SolitaireAction.Move
    }

    fun finish() {
        news = null
        if (options.lessMotion) show(generateSequence(current.value) { game -> game.finishStep()?.let(game::play) }.last()) else finishing = true
    }

    fun startNew() = show(SolitaireGame.start(newSeed()))

    SolitaireClock(current, runs = game.isStarted && !game.isOver && !hasSheet && !asksNew, save = { store.save(GameId.SOLITAIRE, current.value) })
    val showStep by rememberUpdatedState<(SolitaireGame) -> Unit> { show(it) }
    LaunchedEffect(finishing) {
        while (finishing) {
            val next = current.value.let { game -> game.finishStep()?.let(game::play) } ?: break
            showStep(next)
            delay(70)
        }
        finishing = false
    }

    GamePage(
        title = stringResource(R.string.game_solitaire_title), onBack = onBack, help = Help, options = options, onOptions = onOptions, modifier = modifier,
        score = listOf(
            ScoreCell(stringResource(R.string.games_points)) { formatNumber(game.points) },
            ScoreCell(stringResource(R.string.games_time)) { formatTime(current.value.seconds) },
            ScoreCell(stringResource(R.string.games_moves)) { formatNumber(game.moves) },
        ),
        actions = listOf(
            GameActionItem(stringResource(R.string.games_undo), icon(Icons.AutoMirrored.Filled.Undo), enabled = game.isStarted && !game.isOver, tag = "game_undo") {
                finishing = false
                current.value.undo()?.let(::show)
            },
            if (game.canFinish) {
                GameActionItem(stringResource(R.string.game_solitaire_finish), icon(Icons.Filled.DoneAll), enabled = !finishing, main = true, tag = "game_finish") { finish() }
            } else {
                GameActionItem(stringResource(R.string.games_hint), icon(Icons.Outlined.Lightbulb), enabled = !game.isOver, tag = "game_hint") {
                    hint = current.value.hint()
                    message = R.string.game_solitaire_hint_none.takeIf { hint == null }
                    news = null
                }
            },
            GameActionItem(stringResource(R.string.games_new), icon(Icons.Filled.Refresh), tag = "game_new") {
                finishing = false
                if (game.isStarted && !game.isOver) asksNew = true else startNew()
            },
        ),
        onSheet = { hasSheet = it },
        panel = if (!game.isOver) null else ({
            // The last card arrives first.
            if (!motion.isMoving) GameResult(
                stringResource(R.string.games_you_won),
                listOf(R.string.games_points to formatNumber(game.points), R.string.games_time to formatTime(game.seconds), R.string.games_moves to formatNumber(game.moves))
                    .map { (label, value) -> stringResource(label) + " " + value }.joinToString("\n"),
                record = record, onAgain = { startNew() }, onBack = onBack,
            )
        }),
    ) {
        val told = message ?: when {
            game.isOver -> R.string.games_you_won
            game.canFinish -> R.string.game_solitaire_ready
            else -> R.string.game_solitaire_status
        }
        val status = if (finishing) "" else hint?.let { solitaireActionText(game, it) } ?: stringResource(told)
        // The advice of every moment is not repeated after each card.
        val spoken = listOfNotNull(
            news?.let { solitaireSpotText(game, it) }, status.takeUnless { news != null && told == R.string.game_solitaire_status },
        ).joinToString(". ")
        SolitaireTray(game, motion, hint, status, spoken, options.lessMotion, { touch(it) }, { play(it) })
    }
    if (asksNew) NewGameSheet(onConfirm = { startNew() }) { asksNew = false }
}

/** B-BR-GAME-31: one second at a time while the page is open and nothing covers it. */
@Composable
private fun SolitaireClock(game: MutableState<SolitaireGame>, runs: Boolean, save: () -> Unit) {
    var resumed by remember { mutableStateOf(false) }
    LifecycleResumeEffect(game) {
        resumed = true
        onPauseOrDispose {
            resumed = false
            save()
        }
    }
    val counts = runs && resumed
    LaunchedEffect(counts) {
        while (counts) {
            delay(1_000)
            game.value = game.value.plus(1)
            if (game.value.seconds % 15 == 0) save()
        }
    }
}
