package com.anpfuel.app.ui.coins

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.EmojiEvents
import androidx.compose.material.icons.filled.LocalGasStation
import androidx.compose.material.icons.filled.Navigation
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.anpfuel.app.R
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.components.AnpTopAppBar
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.map.stationDisplayText
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.domain.coins.CityGoal
import com.anpfuel.domain.coins.NoCoinsYet
import com.anpfuel.domain.coins.SentCoins
import com.anpfuel.domain.coins.SentGoal
import com.anpfuel.domain.coins.SentVisits

/** The celebration after a price arrived: the city goal, the coins and the visits of the month. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun PriceSentScreen(sent: PriceSent, onNextMission: () -> Unit, onDone: () -> Unit, onJoin: () -> Unit) {
    BackHandler(onBack = onDone)
    val summary = sent.summary
    AnpScaffold(
        topBar = {
            AnpTopAppBar(
                title = { Text(stringResource(R.string.coins_sent_title)) },
                navigationIcon = {
                    IconButton(onClick = onDone) { Icon(Icons.Default.Close, contentDescription = stringResource(R.string.feed_close)) }
                },
            )
        },
    ) { padding ->
        val scroll = rememberScrollState()
        val pinned = LocalConfiguration.current.screenHeightDp.dp >= PINNED_FROM
        Column(Modifier.fillMaxSize().padding(padding).padding(horizontal = AbastevoSpacing.screenGutter)) {
            Column(
                Modifier.weight(1f).verticalScroll(scroll).padding(top = 22.dp, bottom = AbastevoSpacing.md),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                val goal = summary.goal
                when {
                    goal != null -> GoalRing(goal.goal)
                    summary.coins is SentCoins.None -> RoundBadge(Icons.Default.Check, size = 132.dp)
                    else -> Coin(132.dp)
                }
                Text(
                    sentHeading(goal),
                    style = MaterialTheme.typography.headlineSmall.copy(fontSize = 25.sp, lineHeight = 33.sp, fontWeight = FontWeight.ExtraBold),
                    textAlign = TextAlign.Center,
                    modifier = Modifier.padding(top = 18.dp).semantics { heading(); liveRegion = LiveRegionMode.Polite },
                )
                stationLine(sent)?.let {
                    Text(
                        it,
                        style = CoinsType.support.copy(fontSize = 15.sp, lineHeight = 21.sp),
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        textAlign = TextAlign.Center,
                        modifier = Modifier.padding(top = 6.dp),
                    )
                }
                CoinsCard(Modifier.padding(top = AbastevoSpacing.lg)) {
                    summary.coins?.let { coins ->
                        val (title, detail) = sentCoinsText(coins)
                        val join = (coins as? SentCoins.None)?.why == NoCoinsYet.NOT_JOINED
                        SentRow(title, detail, if (join) onJoin else null) { SentCoinsBadge(coins, SENT_BADGE) }
                    }
                    summary.visits?.let { visits ->
                        CoinsDivider()
                        SentRow(visitsInMonth(visits.visits, visits.month), visitsDetail(visits)) { RoundBadge(Icons.Default.EmojiEvents, size = SENT_BADGE) }
                    }
                }
                if (!pinned) {
                    Column(Modifier.padding(top = AbastevoSpacing.lg), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        SentActions(summary.next != null, onNextMission, onDone)
                    }
                }
            }
            if (pinned) PinnedActions(scroll) { SentActions(summary.next != null, onNextMission, onDone) }
        }
    }
}

/** On a phone lying on its side pinned buttons would leave no room for the text. */
private val PINNED_FROM = 480.dp

@Composable
private fun SentActions(hasNext: Boolean, onNextMission: () -> Unit, onDone: () -> Unit) {
    if (hasNext) {
        val go = if (isLargeText) R.string.coins_next_go else R.string.coins_next_mission_go
        IconButtonLabel(Icons.Default.Navigation, stringResource(go), onNextMission)
        OutlinedButton(onClick = onDone, modifier = Modifier.fillMaxWidth()) { ButtonLabel(stringResource(R.string.coins_done)) }
    } else {
        Button(onClick = onDone, modifier = Modifier.fillMaxWidth()) { ButtonLabel(stringResource(R.string.coins_done)) }
    }
}

private val SENT_BADGE = 46.dp

/** The coin only where coins may still come. */
@Composable
internal fun SentCoinsBadge(coins: SentCoins, size: Dp) =
    if (coins is SentCoins.None) RoundBadge(Icons.Default.LocalGasStation, size = size) else Coin(size)

/** The black main action with a leading icon; a second line starts beside the icon too. */
@Composable
internal fun IconButtonLabel(icon: ImageVector, text: String, onClick: () -> Unit, modifier: Modifier = Modifier.fillMaxWidth()) {
    Button(onClick = onClick, modifier = modifier) {
        Icon(icon, contentDescription = null, modifier = Modifier.size(20.dp))
        Spacer(Modifier.width(AbastevoSpacing.sm))
        Text(text)
    }
}

@Composable
private fun SentRow(title: String, detail: String?, onClick: (() -> Unit)? = null, badge: @Composable () -> Unit) {
    Row(
        Modifier
            .fillMaxWidth()
            .then(if (onClick != null) Modifier.clickable(role = Role.Button, onClick = onClick) else Modifier.semantics(mergeDescendants = true) {})
            .padding(14.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
    ) {
        badge()
        RowTexts(title, detail, Modifier.weight(1f), titleStyle = CoinsType.amount)
        if (onClick != null) RowChevron()
    }
}

/** Says a mark was reached only when the domain could prove it. */
@Composable
private fun sentHeading(goal: SentGoal?): String {
    val city = goal?.let { stationDisplayText(it.goal.city.name) }.orEmpty()
    return when {
        // A goal that was already over is neither news nor progress; the ring still shows it.
        goal == null || goal is SentGoal.Progress && goal.goal.reached -> stringResource(R.string.coins_sent_thanks)
        goal is SentGoal.HalfReached -> stringResource(R.string.coins_goal_half, city)
        goal is SentGoal.Completed -> stringResource(R.string.coins_goal_complete, city)
        else -> stringResource(R.string.coins_goal_progress, city, goal.goal.stationsWithPrice, goal.goal.goal)
    }
}

@Composable
private fun stationLine(sent: PriceSent): String? {
    if (sent.summary.mission == null) return null
    val name = stationDisplayText(sent.stationName ?: return null)
    val days = sent.summary.daysWithoutPrice ?: return stringResource(R.string.coins_sent_was_new, name)
    return pluralStringResource(R.plurals.coins_sent_was_stale, days, name, days)
}

/** What may still happen to the coins of this visit, never more than the phone can know. */
@Composable
internal fun sentCoinsText(coins: SentCoins, long: Boolean = false): Pair<String, String> = when (coins) {
    // The plus stands at the number, wherever the language puts it.
    is SentCoins.Pending -> pluralStringResource(R.plurals.coins_a11y_pending, coins.coins, coins.coins)
        .replaceFirst("${coins.coins}", "+${coins.coins}") to
        stringResource(if (long) R.string.coins_sent_release_long else R.string.coins_sent_release)
    SentCoins.Checking -> stringResource(R.string.coins_sent_checking) to stringResource(R.string.coins_sent_checking_hint)
    is SentCoins.None -> stringResource(R.string.coins_sent_none) to stringResource(
        when (coins.why) {
            NoCoinsYet.NOT_JOINED -> R.string.coins_room_join
            NoCoinsYet.NO_LOCATION -> R.string.coins_sent_no_location
            NoCoinsYet.OWN_STATION -> R.string.coins_reason_own_station
            NoCoinsYet.DAY_FULL -> R.string.coins_room_day_full
            NoCoinsYet.WEEK_FULL -> R.string.coins_room_week_full
            NoCoinsYet.SUSPENDED -> R.string.coins_room_suspended
        },
    ).capitalized(appLocale)
}

@Composable
private fun visitsDetail(visits: SentVisits): String? {
    val missing = visits.missing
    val next = visits.nextPlace
    return when {
        missing != null && next != null -> pluralStringResource(R.plurals.coins_sent_missing, missing, missing, next)
        else -> visits.place?.let { stringResource(R.string.coins_place, it) }
    }
}

/** Stations with a price over the weekly goal. Read as one phrase; the drawing adds nothing. */
@Composable
private fun GoalRing(goal: CityGoal, size: Dp = 186.dp, thickness: Dp = 17.dp) {
    val colors = MaterialTheme.colorScheme
    Box(Modifier.size(size).semantics(mergeDescendants = true) {}, contentAlignment = Alignment.Center) {
        val track = colors.outlineVariant
        val fill = colors.secondary
        Canvas(Modifier.fillMaxSize()) {
            val width = thickness.toPx()
            val stroke = Stroke(width, cap = StrokeCap.Round)
            val box = Size(this.size.width - width, this.size.height - width)
            drawArc(track, 0f, 360f, useCenter = false, topLeft = Offset(width / 2, width / 2), size = box, style = stroke)
            val sweep = 360f * goal.fraction.toFloat().coerceIn(0f, 1f)
            if (sweep > 0f) drawArc(fill, -90f, sweep, useCenter = false, topLeft = Offset(width / 2, width / 2), size = box, style = stroke)
        }
        Column(horizontalAlignment = Alignment.CenterHorizontally) {
            // The letters live inside a fixed drawing, so they stop growing with it.
            Text(
                goal.stationsWithPrice.toString(),
                style = MaterialTheme.typography.displayMedium.copy(fontSize = 58.sp, lineHeight = 62.sp, fontWeight = FontWeight.ExtraBold).growingUpTo(LARGE_TEXT),
            )
            Text(
                if (goal.stationsWithPrice > goal.goal) {
                    pluralStringResource(R.plurals.coins_ring_over, goal.stationsWithPrice, goal.goal)
                } else {
                    pluralStringResource(R.plurals.coins_ring_of, goal.goal, goal.goal)
                },
                style = CoinsType.support.copy(fontSize = 16.sp, lineHeight = 20.sp).growingUpTo(LARGE_TEXT),
                color = colors.onSurfaceVariant,
                textAlign = TextAlign.Center,
                modifier = Modifier.padding(horizontal = 34.dp),
            )
        }
    }
}
