package com.anpfuel.app.games

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.requiredSize
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.wrapContentWidth
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.PlayArrow
import androidx.compose.material.icons.filled.Tune
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shadow
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.anpfuel.app.R
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.components.AnpTopAppBar
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.app.ui.theme.LocalAbastevoChromeColors
import com.anpfuel.domain.games.GameId

internal val GameId.title: Int
    get() = when (this) {
        GameId.TILES -> R.string.game_tiles_title
        GameId.CARGO -> R.string.game_cargo_title
        GameId.SOLITAIRE -> R.string.game_solitaire_title
        GameId.CHECKERS -> R.string.game_checkers_title
        GameId.DOMINOES -> R.string.game_dominoes_title
    }

private val GameId.cover: Int
    get() = when (this) {
        GameId.TILES -> R.drawable.game_cover_2048
        GameId.CARGO -> R.drawable.game_cover_cargo
        GameId.SOLITAIRE -> R.drawable.game_cover_solitaire
        GameId.CHECKERS -> R.drawable.game_cover_checkers
        GameId.DOMINOES -> R.drawable.game_cover_domino
    }

/** The ground of the table of each game, as light, body and shade. */
private val GameId.ground: Brush
    get() = when (this) {
        GameId.TILES -> tableLight(0f to Color(0xFFD2422F), 0.7f to Color(0xFFA92617), 1f to Color(0xFF8D1C10))
        GameId.CARGO -> tableLight(0f to Color(0xFF2A6596), 0.65f to Color(0xFF17456F), 1f to Color(0xFF0E3050))
        GameId.SOLITAIRE -> tableLight(0f to Color(0xFF1C7A56), 0.65f to Color(0xFF0E5B3E), 1f to Color(0xFF083A27))
        GameId.CHECKERS -> tableLight(0f to Color(0xFFFFC845), 0.65f to Color(0xFFEDA616), 1f to Color(0xFFCF860A))
        GameId.DOMINOES -> tableLight(0f to Color(0xFF3A2A1E), 0.7f to Color(0xFF1D1510), 1f to Color(0xFF120D0A))
    }

/**
 * The games page and, over it, the open game. Every game keeps itself in [store], so nothing is lost on the way.
 * [onPlaying] tells the host when a game is open, which has its own buttons at the bottom.
 */
@Composable
fun GamesScreen(onNavigateBack: () -> Unit, modifier: Modifier = Modifier, onPlaying: (Boolean) -> Unit = {}, store: GamesStore? = null) {
    val context = LocalContext.current
    val games = remember(context.applicationContext, store) { store ?: GamesStore(context) }
    var open by rememberSaveable { mutableStateOf<GameId?>(null) }
    var options by remember(games) { mutableStateOf(games.options) }
    val onOptions: (GameOptions) -> Unit = { options = it; games.options = it }
    val close = { open = null }
    BackHandler(enabled = open != null, onBack = close)
    val isPlaying = open != null
    val reportPlaying by rememberUpdatedState(onPlaying)
    DisposableEffect(isPlaying) {
        reportPlaying(isPlaying)
        onDispose { reportPlaying(false) }
    }
    when (open) {
        null -> GamesPage(games, options, onOptions, onOpen = { open = it }, onNavigateBack, modifier)
        GameId.TILES -> TilesScreen(games, options, onOptions, close, modifier)
        GameId.CARGO -> CargoScreen(games, options, onOptions, close, modifier)
        GameId.SOLITAIRE -> SolitaireScreen(games, options, onOptions, close, modifier)
        GameId.CHECKERS -> CheckersScreen(games, options, onOptions, close, modifier)
        GameId.DOMINOES -> DominoScreen(games, options, onOptions, close, modifier)
    }
}

@OptIn(ExperimentalLayoutApi::class, ExperimentalMaterial3Api::class)
@Composable
private fun GamesPage(
    store: GamesStore,
    options: GameOptions,
    onOptions: (GameOptions) -> Unit,
    onOpen: (GameId) -> Unit,
    onNavigateBack: () -> Unit,
    modifier: Modifier,
) {
    var showsOptions by rememberSaveable { mutableStateOf(false) }
    val last = remember(store) { store.resumable() }
    val records = remember(store) { GameId.entries.associateWith(store::record) }
    AnpScaffold(
        modifier = modifier.fillMaxSize(),
        topBar = {
            AnpTopAppBar(
                title = { Text(stringResource(R.string.games_title)) },
                onNavigateUp = onNavigateBack,
                actions = { BarButton(Icons.Filled.Tune, stringResource(R.string.games_options), "games_options") { showsOptions = true } },
            )
        },
    ) { padding ->
        BoxWithConstraints(Modifier.fillMaxSize().padding(padding), contentAlignment = Alignment.TopCenter) {
            val rows = when {
                maxWidth >= 600.dp -> listOf(GameId.entries.take(3), GameId.entries.drop(3))
                maxWidth < 330.dp || LocalDensity.current.fontScale > 1.4f -> GameId.entries.map(::listOf)
                else -> GameId.entries.chunked(2)
            }
            Column(
                Modifier.verticalScroll(rememberScrollState()).widthIn(max = 760.dp).fillMaxWidth().padding(14.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Hero(last ?: GameId.TILES, waiting = last != null) { onOpen(last ?: GameId.TILES) }
                FlowRow(Modifier.fillMaxWidth().padding(horizontal = 2.dp), horizontalArrangement = Arrangement.SpaceBetween) {
                    Text(stringResource(R.string.games_heading), Modifier.semantics { heading() }, style = MaterialTheme.typography.titleLarge)
                    Text(stringResource(R.string.games_offline), Modifier.align(Alignment.Bottom), style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                val widest = rows.maxOf { it.size }
                rows.forEach { row ->
                    Row(Modifier.fillMaxWidth().height(IntrinsicSize.Min), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        row.forEachIndexed { index, game ->
                            // The last game takes the room that is left in its row.
                            val share = if (index == row.lastIndex) widest - index else 1
                            GameCard(game, record(game, records.getValue(game)), if (row.size == 1) 94.dp else 123.dp, atEnd = row.size == 1 || share > 1, Modifier.weight(share.toFloat()).fillMaxHeight()) { onOpen(game) }
                        }
                    }
                }
            }
        }
    }
    if (showsOptions) OptionsSheet(options, onOptions, null) { showsOptions = false }
}

@Composable
private fun record(game: GameId, best: Int): String = when {
    best == 0 -> stringResource(R.string.games_first)
    game == GameId.TILES -> stringResource(R.string.games_best, formatNumber(best))
    game == GameId.CARGO -> pluralStringResource(R.plurals.games_best_rows, best, best)
    game == GameId.SOLITAIRE -> stringResource(R.string.games_best_time, formatTime(best))
    else -> pluralStringResource(R.plurals.games_wins, best, best)
}

/** The game that waits for the player, or the first one of the page. */
@Composable
private fun Hero(game: GameId, waiting: Boolean, onOpen: () -> Unit) {
    val chrome = LocalAbastevoChromeColors.current
    Surface(onClick = onOpen, modifier = Modifier.fillMaxWidth().testTag("games_hero"), shape = RoundedCornerShape(20.dp), color = Color.Black, contentColor = Color.White) {
        Box(Modifier.heightIn(min = 148.dp)) {
            Box(
                Modifier.matchParentSize().wrapContentWidth(Alignment.End).width(HERO_ART).fillMaxHeight()
                    .background(game.ground, RoundedCornerShape(topStart = 74.dp, bottomStart = 74.dp)).clipToBounds(),
                contentAlignment = Alignment.Center,
            ) {
                if (game == GameId.TILES) {
                    Image(painterResource(R.drawable.game_hero_2048), null, Modifier.requiredSize(HERO_ART, 148.dp))
                } else {
                    Cover(game, Modifier.requiredSize(212.dp, 140.dp).offset(y = 12.dp), Alignment.Center)
                }
            }
            Column(Modifier.padding(16.dp)) {
                Text(stringResource(if (waiting) R.string.games_resume_from else R.string.games_begin_with), Modifier.padding(end = HERO_ART - 8.dp), color = chrome.contentMuted, style = MaterialTheme.typography.labelLarge)
                Text(stringResource(game.title), Modifier.padding(end = HERO_ART - 16.dp), color = GameColors.Cream, style = TitleStyle.copy(fontSize = 30.sp, lineHeight = 36.sp))
                Spacer(Modifier.height(12.dp))
                Row(
                    Modifier.background(chrome.selected, RoundedCornerShape(14.dp)).heightIn(min = 48.dp).padding(start = 12.dp, end = 18.dp),
                    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Icon(Icons.Filled.PlayArrow, null, tint = chrome.onSelected)
                    Text(stringResource(if (waiting) R.string.games_continue else R.string.games_play), color = chrome.onSelected, style = MaterialTheme.typography.titleMedium)
                }
            }
        }
    }
}

private val HERO_ART = 176.dp
private val TitleStyle = SignStyle.copy(letterSpacing = (-0.3).sp, textAlign = TextAlign.Start)

@Composable
private fun Cover(game: GameId, modifier: Modifier, alignment: Alignment) {
    Image(painterResource(game.cover), null, modifier, alignment = alignment, contentScale = ContentScale.FillHeight)
}

@Composable
private fun GameCard(game: GameId, record: String, artHeight: Dp, atEnd: Boolean, modifier: Modifier, onOpen: () -> Unit) {
    val scheme = MaterialTheme.colorScheme
    Surface(
        onClick = onOpen,
        modifier = modifier.testTag("games_open_" + game.name),
        shape = RoundedCornerShape(18.dp), color = scheme.surface,
        border = AnpContainerDefaults.borderStroke(scheme.surface),
    ) {
        Column {
            Box(Modifier.fillMaxWidth().height(artHeight).background(game.ground).clipToBounds()) {
                Cover(game, Modifier.fillMaxSize(), if (atEnd) Alignment.CenterEnd else Alignment.Center)
                val dark = game == GameId.CHECKERS
                val density = LocalDensity.current
                CompositionLocalProvider(LocalDensity provides Density(density.density, 1f)) {
                    FittedText(
                        stringResource(game.title),
                        TitleStyle.copy(
                            color = if (dark) Color(0xFF7A1A0E) else GameColors.Cream,
                            shadow = Shadow(if (dark) Color(0xFFFFE7A6) else Color(0xCC000000), Offset(0f, with(density) { (if (dark) 1 else 2).dp.toPx() }), if (dark) 0.1f else with(density) { 5.dp.toPx() }),
                        ),
                        25f, Modifier.align(Alignment.BottomStart).padding(start = 12.dp, end = 8.dp, bottom = 5.dp).fillMaxWidth().height(30.dp), Alignment.CenterStart,
                    )
                }
            }
            Row(
                Modifier.fillMaxWidth().heightIn(min = 48.dp).padding(start = 12.dp, end = 10.dp, top = 6.dp, bottom = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(record, Modifier.weight(1f).padding(end = 6.dp), style = MaterialTheme.typography.labelLarge, maxLines = 2)
                Box(Modifier.size(32.dp).background(scheme.primary, CircleShape), contentAlignment = Alignment.Center) {
                    Icon(Icons.Filled.PlayArrow, null, Modifier.size(20.dp), tint = scheme.onPrimary)
                }
            }
        }
    }
}
