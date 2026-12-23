package com.anpfuel.app.ui.community

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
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
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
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
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.anpfuel.app.R
import com.anpfuel.app.ui.coins.CoinsCard
import com.anpfuel.app.ui.coins.CoinsDivider
import com.anpfuel.app.ui.coins.CoinsType
import com.anpfuel.app.ui.coins.RoundBadge
import com.anpfuel.app.ui.coins.appLocale
import com.anpfuel.app.ui.coins.capitalized
import com.anpfuel.app.ui.coins.isLargeText
import com.anpfuel.app.ui.components.AnpTopAppBar
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.AbastevoSelectionDefaults
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.header.WholeText
import com.anpfuel.app.ui.theme.AbastevoSpacing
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
            Modifier.fillMaxSize().navigationBarsPadding(),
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
                    rankingRows(board, actions, avatar)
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
    actions: MonthlyRankingActions,
    avatar: @Composable (DriverProfile, Dp, Boolean) -> Unit,
) {
    val mine = board.rows.indexOfFirst { it.own }
    val before = if (mine < 0) board.rows else board.rows.take(mine)
    val after = if (mine < 0) emptyList() else board.rows.drop(mine + 1)
    if (before.isNotEmpty()) item(key = "rows") { RankingCard(before, actions.onDriver, avatar) }
    val own = board.rows.getOrNull(mine)?.entry
    val place = own?.place ?: board.ownBelow?.place
    val visits = own?.visits ?: board.ownBelow?.visits
    if (own != null || board.ownBelow != null) item(key = "own") {
        CoinsCard(onClick = actions.onMine, border = BorderStroke(2.dp, MaterialTheme.colorScheme.primary)) {
            PlaceRow(place, stringResource(R.string.coins_you), visits) { RoundBadge(Icons.Default.Person, size = ROW_AVATAR) }
        }
    }
    if (after.isNotEmpty()) item(key = "rows-after") { RankingCard(after, actions.onDriver, avatar) }
}

@Composable
private fun RankingCard(rows: List<RankingRow>, onDriver: (DriverProfile) -> Unit, avatar: @Composable (DriverProfile, Dp, Boolean) -> Unit) {
    CoinsCard {
        rows.forEachIndexed { index, row ->
            if (index > 0) CoinsDivider()
            val driver = row.entry.driver
            PlaceRow(row.entry.place, driver.shownName, row.entry.visits, Modifier.clickable(role = Role.Button) { onDriver(driver) }) {
                avatar(driver, ROW_AVATAR, false)
            }
        }
    }
}

private val ROW_AVATAR = 36.dp

@Composable
private fun PlaceRow(place: Int?, name: String, visits: Int?, modifier: Modifier = Modifier, avatar: @Composable () -> Unit) {
    Row(
        modifier.fillMaxWidth().heightIn(min = AbastevoSpacing.controlMinHeight).padding(horizontal = 14.dp, vertical = 9.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
    ) {
        // Without a place there is nothing to say before the name.
        if (place != null) Text(place.toString(), style = CoinsType.rowTitle, fontWeight = FontWeight.Bold, modifier = Modifier.widthIn(min = if (place > 9) 22.dp else 14.dp))
        avatar()
        if (isLargeText) {
            Column(Modifier.weight(1f)) {
                Text(name, style = CoinsType.rowTitle)
                if (visits != null) VisitCount(visits)
            }
        } else {
            Text(name, style = CoinsType.rowTitle, modifier = Modifier.weight(1f))
            if (visits != null) VisitCount(visits)
        }
    }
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

/** Second, first and third side by side. A place without a driver keeps its block, only pale. */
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
            avatar(driver, if (first) 60.dp else 50.dp, true)
            Text(
                name.orEmpty(),
                style = CoinsType.rowTitle.copy(fontSize = 14.sp),
                textAlign = TextAlign.Center,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.padding(top = 6.dp),
            )
            Text(visits.orEmpty(), style = CoinsType.support.copy(fontSize = 13.sp, lineHeight = 17.sp), color = colors.onSurfaceVariant, textAlign = TextAlign.Center)
        }
        Surface(
            color = if (driver != null) colors.primary else colors.surfaceVariant,
            contentColor = if (driver != null) colors.onPrimary else colors.onSurfaceVariant,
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

private val PODIUM_HEIGHTS = mapOf(1 to 84.dp, 2 to 58.dp, 3 to 42.dp)

/** "Ana L." becomes AL. A public code has no initials. */
internal fun initialsOf(driver: DriverProfile): String? = driver.publicName?.trim()?.split(Regex("\\s+"))
    ?.mapNotNull { word -> word.firstOrNull(Char::isLetterOrDigit) }
    ?.let { letters -> listOfNotNull(letters.firstOrNull(), letters.drop(1).lastOrNull()) }
    ?.takeIf { it.isNotEmpty() }?.joinToString("")?.uppercase(Locale.ROOT)
