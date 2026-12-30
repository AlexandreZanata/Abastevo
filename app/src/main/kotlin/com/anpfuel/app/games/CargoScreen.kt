package com.anpfuel.app.games

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.filled.ArrowForward
import androidx.compose.material.icons.filled.Pause
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.LifecycleResumeEffect
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.theme.LocalAbastevoChromeColors
import com.anpfuel.app.ui.theme.ManropeFontFamily
import com.anpfuel.domain.games.CargoAction
import com.anpfuel.domain.games.CargoGame
import com.anpfuel.domain.games.CargoPace
import com.anpfuel.domain.games.GameId
import kotlinx.coroutines.delay

private enum class CargoPhase { READY, PLAYING, PAUSED }

private const val SECOND = 1_000_000_000L
private const val TICKS = 60

/** A frame that comes later than this counts as this much, so that a slow phone never makes a piece jump. */
private const val LONGEST_FRAME = SECOND / 4

/** The result waits this long for a finger that still turns the last piece, so that it does not start a new game. */
private const val END_PAUSE = 1_000L

private val HELP = listOf(
    R.string.game_cargo_help_1, R.string.game_cargo_help_2, R.string.game_cargo_help_3,
    R.string.game_cargo_help_4, R.string.game_cargo_help_5,
)
private val KEYS = mapOf(
    Key.DirectionLeft to CargoAction.LEFT, Key.DirectionRight to CargoAction.RIGHT,
    Key.DirectionUp to CargoAction.TURN, Key.DirectionDown to CargoAction.DROP,
)

/** Carga Certa, B-BR-GAME-20 to 22. A saved game opens paused, and nothing falls unless the player asked to play. */
@Composable
internal fun CargoScreen(
    store: GamesStore,
    options: GameOptions,
    onOptions: (GameOptions) -> Unit,
    onBack: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val view = LocalView.current
    val scope = rememberCoroutineScope()
    var game by rememberGame(store, GameId.CARGO, CargoGame::decode) { CargoGame.start(newSeed(), options.pace) }
    var phase by remember { mutableStateOf(if (game.isStarted) CargoPhase.PAUSED else CargoPhase.READY) }
    /** Ticks that the game does not know yet. It hears of them with a fall or an action, so the page is not drawn in each frame. */
    var waited by remember { mutableIntStateOf(0) }
    val crates = rememberCrates()
    val motion = remember { CargoMotion(scope) }
    val optionsOpen = rememberSaveable { mutableStateOf(false) }
    var asksNew by rememberSaveable { mutableStateOf(false) }
    var showsEnd by remember(game.isOver) { mutableStateOf(false) }
    val playing = phase == CargoPhase.PLAYING && !game.isOver

    fun settle() {
        game = game.ticks(waited)
        waited = 0
    }

    fun put(next: CargoGame, touched: Boolean) {
        val before = game
        game = next
        if (!options.lessMotion) motion.follow(before, next)
        val placed = next.placed > before.placed
        val closed = next.rows > before.rows
        if (closed) store.finish(GameId.CARGO, next.rows)
        if (placed) store.save(GameId.CARGO, next)
        if (touched || placed) view.gameBuzz(options, strong = closed || next.isOver)
    }

    fun act(action: CargoAction) {
        if (phase != CargoPhase.PLAYING) return
        settle()
        put(game.act(action) ?: return, touched = true)
    }

    fun pause() {
        if (phase != CargoPhase.PLAYING || game.isOver) return
        settle()
        phase = CargoPhase.PAUSED
        store.save(GameId.CARGO, game)
    }

    /** The page of the games reads the store before this one is gone, so the game must be in it first. */
    fun leave() {
        pause()
        onBack()
    }

    fun startNew() {
        game = CargoGame.start(newSeed(), options.pace)
        waited = 0
        phase = CargoPhase.PLAYING
        store.save(GameId.CARGO, game)
    }

    LaunchedEffect(playing) {
        if (!playing) return@LaunchedEffect
        var last = withFrameNanos { it }
        var rest = 0L
        while (true) {
            withFrameNanos { now ->
                rest += (now - last).coerceIn(0, LONGEST_FRAME) * TICKS
                last = now
                waited += (rest / SECOND).toInt()
                rest %= SECOND
                while (waited >= game.ticksToFall && !game.isOver) {
                    waited -= game.ticksToFall
                    put(game.ticks(game.ticksToFall), touched = false)
                }
            }
        }
    }
    LaunchedEffect(game.isOver) {
        if (!game.isOver) return@LaunchedEffect
        delay(END_PAUSE)
        showsEnd = true
    }
    LifecycleResumeEffect(Unit) { onPauseOrDispose { pause() } }
    // The notifications cover the truck without a pause of the app.
    val hasFocus = LocalWindowInfo.current.isWindowFocused
    LaunchedEffect(hasFocus) { if (!hasFocus) pause() }
    BackHandler { leave() }

    GamePage(
        title = stringResource(R.string.game_cargo_title),
        onBack = { leave() },
        help = HELP,
        options = options,
        onOptions = onOptions,
        score = listOf(
            ScoreCell(stringResource(R.string.games_points)) { formatNumber(game.score) },
            ScoreCell(stringResource(R.string.game_cargo_rows)) { formatNumber(game.rows) },
            stringResource(R.string.game_cargo_next).let { ScoreCell(it, weight = 1.32f, content = { CargoNext(game.next, it, crates) }) { "" } },
        ),
        actions = listOf(
            GameActionItem(stringResource(R.string.game_cargo_left), icon(Icons.AutoMirrored.Filled.ArrowBack), playing, tag = "cargo_left", repeats = true) { act(CargoAction.LEFT) },
            GameActionItem(stringResource(R.string.game_cargo_turn), painterResource(R.drawable.ic_game_turn), playing, tag = "cargo_turn") { act(CargoAction.TURN) },
            GameActionItem(stringResource(R.string.game_cargo_right), icon(Icons.AutoMirrored.Filled.ArrowForward), playing, tag = "cargo_right", repeats = true) { act(CargoAction.RIGHT) },
            GameActionItem(stringResource(R.string.game_cargo_drop), painterResource(R.drawable.ic_game_drop), playing, tag = "cargo_drop") { act(CargoAction.DROP) },
        ),
        modifier = modifier.onPreviewKeyEvent { event ->
            val action = if (playing) KEYS[event.key] else null
            // A key that stays down moves the piece on, but turns and drops only once.
            val goesOn = action == CargoAction.LEFT || action == CargoAction.RIGHT
            if (action != null && event.type == KeyEventType.KeyDown && (goesOn || event.nativeKeyEvent.repeatCount == 0)) act(action)
            action != null
        },
        largeActions = true,
        barAction = { PauseButton(playing) { pause() } },
        optionsOpen = optionsOpen,
        onSheet = { if (it) pause() },
        choices = {
            OptionChoice(
                stringResource(R.string.game_cargo_pace), CargoPace.entries, options.pace,
                label = { stringResource(it.label) },
                text = { stringResource(if (it == CargoPace.CALM) R.string.game_cargo_pace_calm_text else R.string.game_cargo_pace_faster_text) },
            ) {
                onOptions(options.copy(pace = it))
                game = game.withPace(it)
                store.save(GameId.CARGO, game)
            }
        },
        panel = if (playing || game.isOver && !showsEnd) null else ({
            when {
                game.isOver -> GameResult(
                    stringResource(R.string.game_cargo_full), stringResource(R.string.game_cargo_result, formatNumber(game.rows), formatNumber(game.score)),
                    // The record went up with the rows, maybe in an earlier visit.
                    record = game.rows > 0 && game.rows == store.record(GameId.CARGO), onAgain = { startNew() }, onBack = { leave() },
                )
                phase == CargoPhase.READY -> GamePanel(stringResource(R.string.game_cargo_heading), stringResource(R.string.game_cargo_ready_text)) {
                    PanelButton(R.string.games_play, "cargo_play") { phase = CargoPhase.PLAYING }
                }
                else -> GamePanel(stringResource(R.string.game_cargo_paused), stringResource(R.string.game_cargo_paused_text), spoken = game.fieldWords()) {
                    PanelButton(R.string.games_continue, "cargo_play") { phase = CargoPhase.PLAYING }
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        OutlinedButton({ if (game.isStarted) asksNew = true else startNew() }, Modifier.weight(1f).testTag("game_new")) {
                            Text(stringResource(R.string.games_new), textAlign = TextAlign.Center)
                        }
                        OutlinedButton({ optionsOpen.value = true }, Modifier.weight(1f).testTag("game_options")) {
                            Text(stringResource(R.string.games_options), textAlign = TextAlign.Center)
                        }
                    }
                }
            }
        }),
    ) {
        CargoTruck(game, motion, crates, playing, { act(it) }, onPace = { optionsOpen.value = true })
    }
    if (asksNew) NewGameSheet({ startNew() }) { asksNew = false }
}

private val CargoPace.label: Int
    get() = when (this) {
        CargoPace.CALM -> R.string.game_cargo_pace_calm
        CargoPace.NORMAL -> R.string.game_cargo_pace_normal
        CargoPace.FAST -> R.string.game_cargo_pace_fast
    }

@Composable
private fun PauseButton(enabled: Boolean, onClick: () -> Unit) {
    val chrome = LocalAbastevoChromeColors.current
    val ink = if (enabled) chrome.content else Off
    Row(
        Modifier.padding(end = 8.dp).height(48.dp).clip(CircleShape).background(chrome.control)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .padding(start = 12.dp, end = 16.dp).testTag("game_pause"),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Icon(Icons.Filled.Pause, null, Modifier.size(24.dp), tint = ink)
        Text(
            stringResource(R.string.game_cargo_pause), color = ink, maxLines = 1,
            style = TextStyle(fontFamily = ManropeFontFamily, fontWeight = FontWeight.Bold, fontSize = 15.sp),
        )
    }
}
