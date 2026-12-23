package com.anpfuel.app.ui.community

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Person
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.LocalTextStyle
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.isTraversalGroup
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.traversalIndex
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.anpfuel.app.R
import com.anpfuel.app.navigation.AbastevoBottomBar
import com.anpfuel.app.navigation.Routes
import com.anpfuel.app.ui.coins.CoinsCard
import com.anpfuel.app.ui.coins.CoinsDivider
import com.anpfuel.app.ui.coins.CoinsType
import com.anpfuel.app.ui.coins.LARGE_TEXT
import com.anpfuel.app.ui.coins.RoundBadge
import com.anpfuel.app.ui.coins.appLocale
import com.anpfuel.app.ui.coins.capitalized
import com.anpfuel.app.ui.coins.growingUpTo
import com.anpfuel.app.ui.coins.isLargeText
import com.anpfuel.app.ui.components.AnpTopAppBar
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.AbastevoSelectionDefaults
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.header.WholeText
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.domain.coins.RankingBoard
import com.anpfuel.domain.coins.RankingRow
import com.anpfuel.domain.community.DriverArea
import com.anpfuel.domain.community.DriverProfile
import com.anpfuel.domain.community.FeedCity
import java.time.YearMonth
import java.time.format.TextStyle
import java.util.Locale

internal class MonthlyRankingActions(
    val onBack: () -> Unit = {},
    val onArea: (DriverArea) -> Unit = {},
    val onChooseCity: () -> Unit = {},
    val onDriver: (DriverProfile) -> Unit = {},
    val onMine: () -> Unit = {},
    val onRetry: () -> Unit = {},
    /** The bottom bar of the app, which stays as on every other screen. */
    val onTab: (String) -> Unit = {},
)

/**
 * B-BR-COIN-23: the drivers of the month by visits, with a podium. [avatar]
 * draws the photo of a driver at a size, or initials on the podium.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun MonthlyRankingContent(
    state: DriversState,
    month: YearMonth,
    city: FeedCity?,
    actions: MonthlyRankingActions,
    avatar: @Composable (driver: DriverProfile, size: Dp, initials: Boolean) -> Unit,
) {
    var rules by rememberSaveable { mutableStateOf(false) }
    val title = stringResource(R.string.coins_month_ranking, month.month.getDisplayName(TextStyle.FULL_STANDALONE, appLocale)).capitalized(appLocale)
    val placeWidth = placeColumn(state.board)
    Column(Modifier.fillMaxSize()) {
        AnpTopAppBar(
            title = { WholeText(title, LocalTextStyle.current, LocalContentColor.current) },
            onNavigateUp = actions.onBack,
            actions = {
                IconButton(onClick = { rules = true }) {
                    Icon(Icons.Outlined.Info, contentDescription = stringResource(R.string.coins_see_rules))
                }
            },
        )
        LazyColumn(
            Modifier.fillMaxWidth().weight(1f),
            contentPadding = PaddingValues(AbastevoSpacing.screenGutter),
            verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            item(key = "area") { DriverAreaChips(city, state.area, actions.onArea, actions.onChooseCity, AbastevoSelectionDefaults.filterChipColors()) }
            val board = state.board
            when {
                state.busy -> item(key = "busy") { CircularProgressIndicator(Modifier.padding(AbastevoSpacing.xl)) }
                board == null -> item(key = "error") {
                    Column(verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.md)) {
                        Text(stringResource(R.string.drivers_error))
                        OutlinedButton(onClick = actions.onRetry, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.feed_retry)) }
                    }
                }
                else -> {
                    item(key = "podium") { Podium(board.podium, actions.onDriver, avatar) }
                    if (board.empty) item(key = "empty") {
                        Text(stringResource(R.string.coins_ranking_empty), style = CoinsType.rowTitle, textAlign = TextAlign.Center)
                    }
                    rankingRows(board, placeWidth, actions, avatar)
                }
            }
            item(key = "note") {
                Row(Modifier.padding(horizontal = AbastevoSpacing.xs, vertical = 2.dp), horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm)) {
                    Icon(Icons.Outlined.Info, contentDescription = null, Modifier.size(18.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
                    Text(stringResource(R.string.coins_ranking_note), style = CoinsType.support, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
            item(key = "mine") {
                OutlinedButton(onClick = actions.onMine, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.drivers_mine)) }
            }
        }
        AbastevoBottomBar(currentRoute = Routes.COMMUNITY, onNavigateToTab = actions.onTab)
    }
    if (rules) AlertDialog(
        onDismissRequest = { rules = false },
        title = { Text(title) },
        text = { Text(stringResource(R.string.coins_ranking_note)) },
        confirmButton = { TextButton(onClick = { rules = false }) { Text(stringResource(R.string.coins_rules_close)) } },
    )
}

/** One card for the rows above the person, the outlined own row, and one card for the rest. */
private fun androidx.compose.foundation.lazy.LazyListScope.rankingRows(
    board: RankingBoard,
    placeWidth: Dp,
    actions: MonthlyRankingActions,
    avatar: @Composable (DriverProfile, Dp, Boolean) -> Unit,
) {
    val mine = board.rows.indexOfFirst { it.own }
    val before = if (mine < 0) board.rows else board.rows.take(mine)
    val after = if (mine < 0) emptyList() else board.rows.drop(mine + 1)
    if (before.isNotEmpty()) item(key = "rows") { RankingCard(before, placeWidth, actions.onDriver, avatar) }
    val own = board.rows.getOrNull(mine)?.entry
    val place = own?.place ?: board.ownBelow?.place
    val visits = own?.visits ?: board.ownBelow?.visits
    if (own != null || board.ownBelow != null) item(key = "own") {
        CoinsCard(onClick = actions.onMine, border = BorderStroke(2.dp, MaterialTheme.colorScheme.primary)) {
            PlaceRow(place, placeWidth, stringResource(R.string.coins_you), visits) { RoundBadge(Icons.Default.Person, size = ROW_AVATAR) }
        }
    }
    if (after.isNotEmpty()) item(key = "rows-after") { RankingCard(after, placeWidth, actions.onDriver, avatar) }
}

@Composable
private fun RankingCard(
    rows: List<RankingRow>,
    placeWidth: Dp,
    onDriver: (DriverProfile) -> Unit,
    avatar: @Composable (DriverProfile, Dp, Boolean) -> Unit,
) {
    CoinsCard {
        rows.forEachIndexed { index, row ->
            if (index > 0) CoinsDivider()
            val driver = row.entry.driver
            PlaceRow(row.entry.place, placeWidth, driver.shownName, row.entry.visits, Modifier.clickable(role = Role.Button) { onDriver(driver) }) {
                avatar(driver, ROW_AVATAR, false)
            }
        }
    }
}

private val ROW_AVATAR = 36.dp

private val placeStyle
    @Composable get() = CoinsType.rowTitle.copy(fontWeight = FontWeight.Bold)

/** The widest place of the list, so that the photos of 9 and 10 stand in one column. */
@Composable
private fun placeColumn(board: RankingBoard?): Dp {
    val measurer = rememberTextMeasurer()
    val style = placeStyle
    val density = LocalDensity.current
    return remember(board, style, density) {
        val places = board?.let { it.rows.map { row -> row.entry.place } + listOfNotNull(it.ownBelow?.place) }.orEmpty()
        with(density) { (places.maxOfOrNull { measurer.measure(it.toString(), style, density = density).size.width } ?: 0).toDp() }
    }
}

@Composable
private fun PlaceRow(place: Int?, placeWidth: Dp, name: String, visits: Int?, modifier: Modifier = Modifier, avatar: @Composable () -> Unit) {
    Row(
        modifier.fillMaxWidth().heightIn(min = AbastevoSpacing.controlMinHeight).padding(horizontal = 14.dp, vertical = 9.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
    ) {
        // Without a place there is nothing to say before the name.
        if (place != null) Text(place.toString(), style = placeStyle, textAlign = TextAlign.Center, modifier = Modifier.widthIn(min = placeWidth))
        avatar()
        if (isLargeText) {
            Column(Modifier.weight(1f)) {
                DriverRowName(name)
                if (visits != null) VisitCount(visits)
            }
        } else {
            DriverRowName(name, Modifier.weight(1f))
            if (visits != null) VisitCount(visits)
        }
    }
}

/** A single word, as a public code, gets smaller instead of breaking in the middle. */
@Composable
internal fun DriverRowName(name: String, modifier: Modifier = Modifier) {
    if (' ' in name.trim()) Text(name, style = CoinsType.rowTitle, modifier = modifier)
    else WholeText(name, CoinsType.rowTitle, MaterialTheme.colorScheme.onSurface, modifier)
}

/** "9 visitas" with the number standing out, wherever the language puts it. */
@Composable
private fun VisitCount(visits: Int) {
    val text = pluralStringResource(R.plurals.coins_visits, visits, visits)
    val number = visits.toString()
    val at = text.indexOf(number)
    val strong = CoinsType.rowTitle
    val color = MaterialTheme.colorScheme.onSurface
    Text(
        buildAnnotatedString {
            append(text)
            if (at >= 0) addStyle(SpanStyle(color, strong.fontSize, FontWeight.Bold, fontFamily = strong.fontFamily), at, at + number.length)
        },
        style = CoinsType.support,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
    )
}

/** Second, first and third side by side. A place without a driver keeps its block, white with an outline. */
@Composable
private fun Podium(drivers: List<RankingRow>, onDriver: (DriverProfile) -> Unit, avatar: @Composable (DriverProfile, Dp, Boolean) -> Unit) {
    CoinsCard(contentPadding = PaddingValues(start = 14.dp, end = 14.dp, top = AbastevoSpacing.lg)) {
        Row(
            Modifier.fillMaxWidth().semantics { isTraversalGroup = true },
            horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
            verticalAlignment = Alignment.Bottom,
        ) {
            listOf(2, 1, 3).forEach { place -> PodiumPlace(place, drivers.firstOrNull { it.entry.place == place }, onDriver, avatar, Modifier.weight(1f)) }
        }
    }
}

@Composable
private fun PodiumPlace(
    place: Int,
    row: RankingRow?,
    onDriver: (DriverProfile) -> Unit,
    avatar: @Composable (DriverProfile, Dp, Boolean) -> Unit,
    modifier: Modifier,
) {
    val first = place == 1
    val colors = MaterialTheme.colorScheme
    val driver = row?.entry?.driver
    val visits = row?.entry?.visits?.let { pluralStringResource(R.plurals.coins_visits, it, it) }
    // The person on the podium keeps the name that others see, and "Você" says who it is.
    val name = if (row?.own == true) stringResource(R.string.coins_you) else driver?.shownName
    val description = listOfNotNull(stringResource(R.string.coins_place, place), name, visits).joinToString(", ")
    Column(
        modifier
            .then(if (driver != null) Modifier.clickable { onDriver(driver) } else Modifier)
            .clearAndSetSemantics {
                traversalIndex = place.toFloat()
                if (driver != null) {
                    contentDescription = description
                    role = Role.Button
                    onClick { onDriver(driver); true }
                }
            },
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        if (driver != null) {
            val size = if (first) 60.dp else 50.dp
            if (row.own) {
                Box(Modifier.border(3.dp, colors.primary, CircleShape).padding(5.dp)) { avatar(driver, size - 10.dp, true) }
            } else {
                avatar(driver, size, true)
            }
            // Three narrow columns: the letters stop growing early and get smaller before a name is cut.
            WholeText(
                name.orEmpty(), CoinsType.rowTitle.copy(fontSize = 14.sp).growingUpTo(LARGE_TEXT), colors.onSurface,
                Modifier.padding(top = 6.dp), smallestSize = SMALLEST_ON_PODIUM,
            )
            WholeText(
                visits.orEmpty(), CoinsType.support.copy(fontSize = 13.sp, lineHeight = 17.sp).growingUpTo(LARGE_TEXT), colors.onSurfaceVariant,
                smallestSize = SMALLEST_ON_PODIUM,
            )
        }
        val white = colors.surfaceContainerLow
        Surface(
            color = if (driver != null) colors.primary else white,
            contentColor = if (driver != null) colors.onPrimary else colors.onSurfaceVariant,
            border = if (driver != null) null else AnpContainerDefaults.borderStroke(white),
            shape = RoundedCornerShape(topStart = 12.dp, topEnd = 12.dp),
            modifier = Modifier.padding(top = 7.dp).fillMaxWidth(),
        ) {
            Box(Modifier.heightIn(min = PODIUM_HEIGHTS.getValue(place)), contentAlignment = Alignment.Center) {
                Text(
                    place.toString(),
                    style = CoinsType.number.copy(fontSize = if (first) 24.sp else 19.sp),
                )
            }
        }
    }
}

private val SMALLEST_ON_PODIUM = 11.dp
private val PODIUM_HEIGHTS = mapOf(1 to 84.dp, 2 to 58.dp, 3 to 42.dp)

/** "Ana L." becomes AL. A public code has no initials. */
internal fun initialsOf(driver: DriverProfile): String? = driver.publicName?.trim()?.split(Regex("\\s+"))
    ?.mapNotNull { word -> word.firstOrNull(Char::isLetterOrDigit) }
    ?.let { letters -> listOfNotNull(letters.firstOrNull(), letters.drop(1).lastOrNull()) }
    ?.takeIf { it.isNotEmpty() }?.joinToString("")?.uppercase(Locale.ROOT)
