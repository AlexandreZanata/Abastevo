package com.anpfuel.app.games

import android.view.HapticFeedbackConstants
import android.view.View
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.HelpOutline
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Tune
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.ripple
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.painter.Painter
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.rememberVectorPainter
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.anpfuel.app.R
import com.anpfuel.app.ui.components.AnpTopAppBar
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.FormSheet
import com.anpfuel.app.ui.designsystem.SheetActions
import com.anpfuel.app.ui.theme.LocalAbastevoChromeColors
import com.anpfuel.app.ui.theme.ManropeFontFamily
import com.anpfuel.domain.games.GameId
import com.anpfuel.domain.games.SavedGame
import java.text.NumberFormat
import kotlin.random.Random
import kotlinx.coroutines.delay

/**
 * One number over the table. [unit] is a small word after it, shown only when all of it has room; [picture] stands at
 * its left and [content] at its right. A [value] that changes by itself, like a clock, does not draw the page again.
 */
internal class ScoreCell(
    val label: String,
    val unit: String? = null,
    val picture: Painter? = null,
    val active: Boolean = false,
    val weight: Float = 1f,
    val content: (@Composable () -> Unit)? = null,
    val value: () -> String,
)

/** One button under the table: an icon over a word. [note] says why it is on or off. */
internal class GameActionItem(
    val label: String,
    val icon: Painter,
    val enabled: Boolean = true,
    val main: Boolean = false,
    val note: String? = null,
    val tag: String,
    /** Goes on by itself while the finger stays on it. */
    val repeats: Boolean = false,
    val onClick: () -> Unit,
)

/** Android counts zero like one in Portuguese and in French. French says "0 point", but in Portuguese people say "0 pontos". */
@Composable
internal fun counted(id: Int, count: Int): String {
    val isPortuguese = LocalConfiguration.current.locales[0].language == "pt"
    return pluralStringResource(id, if (count == 0 && isPortuguese) 100 else count, count)
}

internal fun formatNumber(value: Int): String = NumberFormat.getIntegerInstance().format(value)

internal fun formatTime(seconds: Int): String {
    val hours = seconds / 3600
    val rest = "%02d:%02d".format(seconds % 3600 / 60, seconds % 60)
    return if (hours > 0) "$hours:$rest" else rest.removePrefix("0")
}

/** B-BR-GAME-03: the unfinished game of this device or a new one. The state also survives a turn of the phone, with the result on the screen. */
@Composable
internal fun <T : SavedGame> rememberGame(store: GamesStore, game: GameId, decode: (String) -> T?, start: () -> T): MutableState<T> =
    rememberSaveable(stateSaver = Saver(save = { it.encode() }, restore = { decode(it) ?: start() })) {
        mutableStateOf(store.restore(game, decode) ?: start())
    }

internal fun newSeed(): Int = Random.nextInt()

/** The hands on the page. A button that acts calls [rest], and the fingers that rest on the table then add no move when they lift. */
internal class GameHands {
    var rest: () -> Unit = {}
}

internal val LocalGameHands = staticCompositionLocalOf { GameHands() }

/** A short buzz for a move that counts, unless the player turned it off. */
internal fun View.gameBuzz(options: GameOptions, strong: Boolean = false) {
    if (!options.vibration) return
    performHapticFeedback(if (strong) HapticFeedbackConstants.LONG_PRESS else HapticFeedbackConstants.KEYBOARD_TAP)
}

/**
 * The page of one game: black bar with help and options, numbers, table and buttons. On a phone lying down the
 * numbers and the buttons go to the side, so that the table keeps the whole height. A game that opens the options
 * from its own table gives [optionsOpen], and the bar keeps the room for [barAction]. [onSheet] gets true when the
 * help or the options open and false when both are closed. The [panel] stands over the table; while there is one,
 * TalkBack reaches only the panel and the bar.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun GamePage(
    title: String,
    onBack: () -> Unit,
    help: List<Int>,
    options: GameOptions,
    onOptions: (GameOptions) -> Unit,
    score: List<ScoreCell>,
    actions: List<GameActionItem>,
    modifier: Modifier = Modifier,
    largeActions: Boolean = false,
    barAction: (@Composable () -> Unit)? = null,
    optionsOpen: MutableState<Boolean>? = null,
    onSheet: (Boolean) -> Unit = {},
    choices: (@Composable () -> Unit)? = null,
    panel: (@Composable () -> Unit)? = null,
    table: @Composable () -> Unit,
) {
    val chrome = LocalAbastevoChromeColors.current
    var showsHelp by rememberSaveable { mutableStateOf(false) }
    val ownOptions = rememberSaveable { mutableStateOf(false) }
    var showsOptions by optionsOpen ?: ownOptions
    val hasSheet = showsHelp || showsOptions
    val tellSheet by rememberUpdatedState(onSheet)
    LaunchedEffect(hasSheet) { tellSheet(hasSheet) }
    val covered = if (panel == null) Modifier else Modifier.clearAndSetSemantics {}
    val hands = remember { GameHands() }

    @Composable
    fun Stage(place: Modifier) = CompositionLocalProvider(LocalGameHands provides hands) {
        Box(place) {
            Box(covered) { table() }
            panel?.invoke()
        }
    }
    Column(modifier.fillMaxSize().background(chrome.container)) {
        AnpTopAppBar(
            title = { Text(title, Modifier.shrinksToFit(0.5f), maxLines = 1, softWrap = false) },
            onNavigateUp = onBack,
            actions = {
                barAction?.let { CappedFont(it) }
                BarButton(Icons.AutoMirrored.Outlined.HelpOutline, stringResource(R.string.games_how_to), "game_help") { hands.rest(); showsHelp = true }
                if (optionsOpen == null) BarButton(Icons.Filled.Tune, stringResource(R.string.games_options), "game_options") { hands.rest(); showsOptions = true }
            },
        )
        BoxWithConstraints(
            Modifier.weight(1f).windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal)),
        ) {
            val lying = maxWidth > maxHeight * 1.15f
            // On short phones leave both rows of large controls in view, and 240 dp of the width to the table and its panel.
            val letters = LocalDensity.current.fontScale.coerceIn(1f, LARGEST_FONT)
            val wideScores = largeActions && maxHeight < 330.dp * letters && maxWidth >= 520.dp
            val sideWidth = if (wideScores) minOf(330.dp, maxWidth - 240.dp) else 232.dp
            CappedFont {
                if (lying) {
                    Row(Modifier.fillMaxSize()) {
                        Stage(Modifier.weight(1f).fillMaxHeight())
                        Column(
                            covered.width(sideWidth).fillMaxHeight().verticalScroll(rememberScrollState())
                                .windowInsetsPadding(WindowInsets.navigationBars.only(WindowInsetsSides.Bottom))
                                .padding(horizontal = 12.dp, vertical = if (wideScores) 2.dp else 4.dp),
                            verticalArrangement = Arrangement.spacedBy(if (wideScores) 6.dp else 8.dp),
                        ) {
                            score.chunked(if (wideScores) 3 else 2).forEach { ScoreRow(it, Modifier.fillMaxWidth(), isTight = wideScores) }
                            actions.chunked(2).forEach { ActionRow(it, largeActions, hands, isTight = wideScores) }
                        }
                    }
                } else {
                    Column(Modifier.fillMaxSize()) {
                        ScoreRow(score, covered.fillMaxWidth().padding(start = 14.dp, end = 14.dp, top = 2.dp, bottom = 12.dp))
                        Stage(Modifier.weight(1f).fillMaxWidth())
                        Box(
                            covered.fillMaxWidth()
                                .windowInsetsPadding(WindowInsets.navigationBars.only(WindowInsetsSides.Bottom))
                                .padding(start = 14.dp, end = 14.dp, top = 12.dp, bottom = 10.dp),
                        ) { ActionRow(actions, largeActions, hands) }
                    }
                }
            }
        }
    }
    if (showsHelp) HelpSheet(help) { showsHelp = false }
    if (showsOptions) OptionsSheet(options, onOptions, choices) { showsOptions = false }
}

/** The numbers and words of the bars are large already; more than this would push the table off the screen. */
private const val LARGEST_FONT = 1.3f

@Composable
private fun CappedFont(content: @Composable () -> Unit) {
    val density = LocalDensity.current
    CompositionLocalProvider(LocalDensity provides Density(density.density, density.fontScale.coerceAtMost(LARGEST_FONT)), content = content)
}

@Composable
internal fun BarButton(icon: ImageVector, label: String, tag: String, onClick: () -> Unit) {
    Box(
        Modifier.padding(end = 8.dp).size(48.dp).clip(CircleShape).background(LocalAbastevoChromeColors.current.control)
            .clickable(role = Role.Button, onClickLabel = label, onClick = onClick).testTag(tag),
        contentAlignment = Alignment.Center,
    ) { Icon(icon, label, tint = LocalAbastevoChromeColors.current.content) }
}

@Composable
private fun ScoreRow(cells: List<ScoreCell>, modifier: Modifier, isTight: Boolean = false) {
    val chrome = LocalAbastevoChromeColors.current
    Row(modifier.height(IntrinsicSize.Min), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        cells.forEach { cell ->
            Row(
                Modifier.weight(cell.weight).fillMaxHeight().clip(RoundedCornerShape(14.dp)).background(chrome.control)
                    .then(if (cell.active) Modifier.border(2.dp, chrome.accent, RoundedCornerShape(14.dp)) else Modifier)
                    .padding(horizontal = if (cell.picture == null) 12.dp else 6.dp, vertical = if (isTight) 4.dp else 8.dp)
                    // The unit is spoken also when it has no room.
                    .semantics(mergeDescendants = true) { cell.unit?.let { contentDescription = "${cell.label} ${cell.value()} $it" } },
                verticalAlignment = Alignment.CenterVertically,
            ) {
                cell.picture?.let { Image(it, null, Modifier.padding(end = 6.dp).size(40.dp)) }
                Column(Modifier.weight(1f)) {
                    Text(cell.label, Modifier.shrinksToFit(0.6f), color = chrome.contentMuted, style = LabelStyle, maxLines = 1, softWrap = false)
                    Row {
                        Text(cell.value(), Modifier.alignByBaseline().shrinksToFit(0.6f), color = chrome.content, style = ValueStyle, maxLines = 1, softWrap = false)
                        cell.unit?.let {
                            Text(it, Modifier.alignByBaseline().wholeOrNone().padding(start = 4.dp), color = chrome.contentMuted, style = LabelStyle, maxLines = 1, softWrap = false)
                        }
                    }
                }
                cell.content?.invoke()
            }
        }
    }
}

private fun Modifier.wholeOrNone(): Modifier = layout { word, room ->
    val whole = word.measure(Constraints())
    val fits = whole.width <= room.maxWidth
    layout(if (fits) whole.width else 0, whole.height) { if (fits) whole.place(0, 0) }
}

private val LabelStyle = TextStyle(fontFamily = ManropeFontFamily, fontWeight = FontWeight.SemiBold, fontSize = 13.sp, lineHeight = 17.sp)
private val ValueStyle = TextStyle(fontFamily = ManropeFontFamily, fontWeight = FontWeight.ExtraBold, fontSize = 23.sp, lineHeight = 28.sp, letterSpacing = (-0.4).sp)
private val ActionStyle = TextStyle(fontFamily = ManropeFontFamily, fontWeight = FontWeight.Bold, fontSize = 15.sp, lineHeight = 18.sp, textAlign = TextAlign.Center)

/**
 * A button with a note is closer inside, so that its row is not higher than the others. [large] is for buttons that steer,
 * and [isTight] for little height.
 */
@Composable
private fun ActionRow(actions: List<GameActionItem>, large: Boolean, hands: GameHands, isTight: Boolean = false) {
    val chrome = LocalAbastevoChromeColors.current
    val shape = RoundedCornerShape(16.dp)
    Row(Modifier.height(IntrinsicSize.Min), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        actions.forEach { action ->
            val ink = when {
                !action.enabled -> Off
                action.main -> chrome.onSelected
                else -> chrome.content
            }
            val hasNote = action.note != null
            val press = remember { MutableInteractionSource() }
            val act = { hands.rest(); action.onClick() }
            val onClick = if (action.repeats) repeating(press, act) else act
            Column(
                Modifier.weight(1f).fillMaxHeight().heightIn(min = if (large) 72.dp else 68.dp).clip(shape)
                    .background(if (!action.enabled) Color(0xFF121212) else if (action.main) chrome.selected else chrome.control)
                    .then(if (action.enabled) Modifier else Modifier.border(1.5.dp, Color(0xFF2C2C2C), shape))
                    .clickable(press, ripple(), enabled = action.enabled, role = Role.Button, onClick = onClick)
                    .padding(horizontal = if (hasNote) 1.dp else 4.dp, vertical = if (hasNote) 3.dp else if (isTight) 4.dp else 8.dp).testTag(action.tag),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(if (hasNote) 0.dp else 3.dp, Alignment.CenterVertically),
            ) {
                Icon(action.icon, null, Modifier.size(if (large) 34.dp else if (hasNote) 24.dp else 26.dp), tint = ink)
                Text(
                    action.label, Modifier.shrinksToFit(0.7f, byWords = ' ' in action.label), color = ink, maxLines = 2,
                    style = if (large) ActionStyle.copy(fontSize = 16.sp) else ActionStyle,
                )
                action.note?.let { Text(it, Modifier.padding(horizontal = 4.dp).shrinksToFit(0.6f), color = ink, style = LabelStyle, maxLines = 1, softWrap = false) }
            }
        }
    }
}

/** The ink of what cannot be used now. */
internal val Off = Color(0xFFA3A4A6)

/** One step for a tap; steps that go on while the finger stays, and then none when it leaves. */
@Composable
private fun repeating(press: MutableInteractionSource, step: () -> Unit): () -> Unit {
    val current by rememberUpdatedState(step)
    val pressed by press.collectIsPressedAsState()
    var repeated by remember { mutableStateOf(false) }
    LaunchedEffect(pressed) {
        repeated = false
        if (!pressed) return@LaunchedEffect
        delay(350)
        while (true) {
            repeated = true
            current()
            delay(120)
        }
    }
    return { if (!repeated) current(); repeated = false }
}

@Composable
internal fun icon(vector: ImageVector): Painter = rememberVectorPainter(vector)

@Composable
private fun HelpSheet(lines: List<Int>, onDismiss: () -> Unit) {
    FormSheet(
        title = stringResource(R.string.games_how_to),
        onDismiss = onDismiss,
        footer = { Button(onClick = onDismiss, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.games_ok)) } },
    ) {
        lines.forEachIndexed { index, line ->
            Row(Modifier.fillMaxWidth().padding(vertical = 10.dp), horizontalArrangement = Arrangement.spacedBy(14.dp)) {
                Box(Modifier.size(32.dp).clip(CircleShape).background(MaterialTheme.colorScheme.primary), contentAlignment = Alignment.Center) {
                    Text("${index + 1}", color = MaterialTheme.colorScheme.onPrimary, style = MaterialTheme.typography.titleMedium)
                }
                Text(stringResource(line), Modifier.weight(1f).padding(top = 3.dp), style = MaterialTheme.typography.bodyLarge)
            }
        }
    }
}

/** Options of every game, after the [choices] of the open one. */
@Composable
internal fun OptionsSheet(options: GameOptions, onOptions: (GameOptions) -> Unit, choices: (@Composable () -> Unit)?, onDismiss: () -> Unit) {
    FormSheet(
        title = stringResource(R.string.games_options),
        onDismiss = onDismiss,
        footer = { Button(onClick = onDismiss, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.games_ok)) } },
    ) {
        choices?.invoke()
        OptionSwitch(stringResource(R.string.games_vibration), stringResource(R.string.games_vibration_text), options.vibration) {
            onOptions(options.copy(vibration = it))
        }
        OptionSwitch(stringResource(R.string.games_less_motion), stringResource(R.string.games_less_motion_text), options.lessMotion) {
            onOptions(options.copy(lessMotion = it))
        }
    }
}

@Composable
private fun OptionSwitch(title: String, text: String, checked: Boolean, onChange: (Boolean) -> Unit) {
    Row(
        Modifier.fillMaxWidth().heightIn(min = 64.dp).toggleable(checked, role = Role.Switch, onValueChange = onChange).padding(vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        Column(Modifier.weight(1f)) {
            Text(title, style = MaterialTheme.typography.titleMedium)
            Text(text, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        Switch(checked, onCheckedChange = null)
    }
}

/** One choice out of a few, each with its own line: the level of Damas and the pace of Carga Certa. */
@Composable
internal fun <T> OptionChoice(title: String, values: List<T>, selected: T, label: @Composable (T) -> String, text: @Composable (T) -> String? = { null }, onSelect: (T) -> Unit) {
    Text(title, Modifier.padding(top = 8.dp, bottom = 4.dp).semantics { heading() }, style = MaterialTheme.typography.titleMedium)
    Column(Modifier.selectableGroup().padding(bottom = 8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        values.forEach { value ->
            val chosen = value == selected
            val scheme = MaterialTheme.colorScheme
            Row(
                Modifier.fillMaxWidth().heightIn(min = 56.dp).clip(RoundedCornerShape(14.dp))
                    .border(if (chosen) 2.dp else 1.dp, if (chosen) scheme.primary else scheme.outline, RoundedCornerShape(14.dp))
                    .selectable(chosen, role = Role.RadioButton) { onSelect(value) }
                    .padding(horizontal = 16.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(Modifier.weight(1f)) {
                    Text(label(value), style = MaterialTheme.typography.titleMedium)
                    text(value)?.let { Text(it, style = MaterialTheme.typography.bodyMedium, color = scheme.onSurfaceVariant) }
                }
                if (chosen) Icon(Icons.Filled.Check, null, tint = scheme.primary)
            }
        }
    }
}

/** B-BR-GAME-04. */
@Composable
internal fun NewGameSheet(onConfirm: () -> Unit, onDismiss: () -> Unit) {
    // The sheet can put a button under the finger that just asked for it.
    var ready by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) { delay(QUIET_MILLIS); ready = true }
    FormSheet(
        title = stringResource(R.string.games_new_title),
        onDismiss = onDismiss,
        footer = {
            SheetActions(
                primary = stringResource(R.string.games_new_confirm), onPrimary = {
                    if (ready) {
                        ready = false
                        onDismiss()
                        onConfirm()
                    }
                },
                secondary = stringResource(R.string.games_new_cancel), onSecondary = { if (ready) onDismiss() },
                primaryModifier = Modifier.testTag("game_new_confirm"),
            )
        },
    ) { Text(stringResource(R.string.games_new_text), style = MaterialTheme.typography.bodyLarge) }
}
