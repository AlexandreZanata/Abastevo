package com.anpfuel.app.ui.coins

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.EmojiEvents
import androidx.compose.material.icons.filled.PhotoCamera
import androidx.compose.material.icons.filled.Shield
import androidx.compose.material.icons.outlined.Forum
import androidx.compose.material.icons.outlined.Map
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.navigation.Routes
import com.anpfuel.app.ui.community.CommunityHeroAccent
import com.anpfuel.app.ui.community.CommunityHeroBgStart
import com.anpfuel.app.ui.community.CommunityHeroBorder
import com.anpfuel.app.ui.community.CommunityHeroOnAccent
import com.anpfuel.app.ui.community.CommunityHeroSubtitle
import com.anpfuel.app.ui.community.ContributePriceCard
import com.anpfuel.app.ui.community.communityHeroBackground
import com.anpfuel.app.ui.components.SkeletonCard
import com.anpfuel.app.ui.components.SkeletonGroup
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.header.HeaderCoins
import com.anpfuel.app.ui.map.stationDisplayText
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.domain.coins.CoinsPolicyV1
import com.anpfuel.domain.coins.CoinsProgram
import com.anpfuel.domain.coins.CommunityMission
import com.anpfuel.domain.coins.CommunityTab
import com.anpfuel.domain.coins.OwnGuardianship
import com.anpfuel.domain.coins.OwnStanding
import com.anpfuel.domain.valueobject.FuelProduct
import java.time.LocalDate

private fun coinsRoute(program: CoinsProgram) = if (program.hasWallet) Routes.COINS_WALLET else Routes.COINS_JOIN

internal fun headerCoins(program: CoinsProgram, onNavigate: (String) -> Unit) =
    HeaderCoins(balance = balanceOf(program), onClick = { onNavigate(coinsRoute(program)) })

/** The balance to show; null invites to join. */
private fun balanceOf(program: CoinsProgram): Int? = when (program) {
    is CoinsProgram.Joined -> program.balance
    is CoinsProgram.NotJoined -> program.balance.takeIf { program.hasWallet }
    is CoinsProgram.Paused -> program.balance
    CoinsProgram.Unavailable -> null
}

/** The way to the wallet while the program is off (B-BR-COIN-19), only for who has one. */
@Composable
internal fun PausedCoinsRow(program: CoinsProgram.Paused, onClick: () -> Unit) = CoinsCard(onClick = onClick) {
    Row(
        Modifier.fillMaxWidth().heightIn(min = AbastevoSpacing.controlMinHeight).padding(horizontal = 14.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
    ) {
        RowTexts(stringResource(R.string.coins_title), countText(R.plurals.coins_balance, program.balance), Modifier.weight(1f))
        RowChevron(muted = true)
    }
}

/** Comunidade from the hero down to the guardian row while the program is on. */
internal fun LazyListScope.communityCoins(
    tab: CommunityTab.WithCoins,
    missionsLoading: Boolean,
    today: LocalDate,
    cityName: String?,
    onNavigate: (String) -> Unit,
    onRanking: () -> Unit,
) {
    val hero = tab.board.hero
    val coins = tab.board.coins
    item(key = "coins-hero") {
        when {
            hero != null -> MissionHeroCard(hero, coins, tab.board.heroIsNearest, cityName, today, onContribute = { onNavigate(Routes.capture(hero.stationId)) })
            missionsLoading -> SkeletonGroup(Modifier.fillMaxWidth()) { SkeletonCard(height = 188.dp) }
            else -> ContributePriceCard(onContribute = { onNavigate(Routes.CAPTURE) })
        }
    }
    if (tab.board.rows.isNotEmpty()) {
        item(key = "coins-missions") {
            Column(Modifier.padding(top = 2.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                MissionsHeading(onMap = { onNavigate(Routes.missionsMap()) })
                CoinsCard {
                    tab.board.rows.forEachIndexed { index, mission ->
                        if (index > 0) CoinsDivider()
                        MissionRow(mission, coins, today, onClick = { onNavigate(Routes.missionsMap(mission.stationId)) })
                    }
                }
            }
        }
    }
    val room = tab.room
    if (hero != null && (room != null || tab.program is CoinsProgram.NotJoined)) {
        item(key = "coins-room") {
            Text(
                text = if (room != null) earningRoomText(room) else stringResource(R.string.coins_room_join),
                style = CoinsType.support,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                textAlign = TextAlign.Center,
                modifier = Modifier.fillMaxWidth(),
            )
        }
    }
    item(key = "coins-tiles") {
        Tiles(tab, onCoins = { onNavigate(coinsRoute(tab.program)) }, onRanking = onRanking)
    }
    tab.guardian?.let { guardian ->
        item(key = "coins-guardian") {
            GuardianRow(guardian, onClick = { onNavigate(Routes.stationPage(guardian.stationId, FuelProduct.GASOLINE_REGULAR)) })
        }
    }
}

/** The nearest station that pays, with the main action of the tab. [coins] is null when this person earns no more now. */
@Composable
internal fun MissionHeroCard(
    mission: CommunityMission,
    coins: Int?,
    nearest: Boolean,
    cityName: String?,
    today: LocalDate,
    onContribute: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val worth = coins?.let { pluralStringResource(R.plurals.coins_worth, it, it) }
    val distance = missionDistance(mission)?.takeIf { nearest }
    Card(
        shape = MaterialTheme.shapes.large,
        border = BorderStroke(1.dp, CommunityHeroBorder),
        colors = CardDefaults.cardColors(containerColor = CommunityHeroBgStart, contentColor = Color.White),
        modifier = modifier.fillMaxWidth(),
    ) {
        Column(
            Modifier
                .fillMaxWidth()
                .communityHeroBackground(relief = false)
                .padding(14.dp),
            verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
        ) {
            val large = isLargeText
            Row(horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md)) {
                Column(Modifier.weight(1f).padding(start = 2.dp, top = 2.dp)) {
                    Text(
                        text = when {
                            nearest -> stringResource(R.string.coins_mission_nearest)
                            cityName != null -> stringResource(R.string.coins_mission_in_city, stationDisplayText(cityName))
                            else -> stringResource(R.string.coins_missions_title)
                        },
                        style = MaterialTheme.typography.titleSmall,
                        fontWeight = FontWeight.Bold,
                        color = CommunityHeroAccent,
                    )
                    Text(
                        text = stationDisplayText(mission.stationName),
                        style = MaterialTheme.typography.headlineSmall.growingUpTo(HEADING_TEXT),
                        maxLines = NAME_LINES,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.padding(vertical = 2.dp).semantics { heading() },
                    )
                    distance?.let {
                        Text(stringResource(R.string.coins_distance_from_here, it).capitalized(appLocale), style = CoinsType.support, color = CommunityHeroSubtitle)
                    }
                    Text(missionAge(mission, today).capitalized(appLocale), style = CoinsType.support, color = CommunityHeroSubtitle)
                }
                if (worth != null && !large) Column(
                    Modifier.clearAndSetSemantics { contentDescription = worth },
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Coin(78.dp)
                    Text(
                        "+$coins",
                        style = CoinsType.number,
                        modifier = Modifier.padding(top = 2.dp),
                        maxLines = 1,
                    )
                }
            }
            if (coins != null && worth != null && large) WorthBelow(coins, worth)
            Button(
                onClick = onContribute,
                modifier = Modifier.fillMaxWidth(),
                colors = ButtonDefaults.buttonColors(containerColor = CommunityHeroAccent, contentColor = CommunityHeroOnAccent),
            ) {
                Icon(Icons.Default.PhotoCamera, contentDescription = null, modifier = Modifier.size(20.dp))
                Spacer(Modifier.width(AbastevoSpacing.sm))
                Text(stringResource(R.string.community_hero_cta))
            }
        }
    }
}

/** The most lines of a station name; the longest official names would push the actions away. */
internal const val NAME_LINES = 4

/** Large text: the coin goes below, so that the name keeps the whole width. */
@Composable
internal fun WorthBelow(coins: Int, worth: String) {
    Row(
        Modifier.clearAndSetSemantics { contentDescription = worth },
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
    ) {
        Coin(48.dp)
        Text("+$coins", style = CoinsType.number.growingUpTo(HEADING_TEXT), maxLines = 1, softWrap = false)
    }
}

private val MAP_BUTTON_HEIGHT = 36.dp

@Composable
private fun MissionsHeading(onMap: () -> Unit) {
    val description = stringResource(R.string.coins_missions_map)
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm)) {
        SectionTitle(stringResource(R.string.coins_missions_title), Modifier.weight(1f))
        TextButton(
            onClick = onMap,
            // Smaller to see beside a title; Compose keeps the 48dp touch area.
            modifier = Modifier
                .height(MAP_BUTTON_HEIGHT * LocalDensity.current.fontScale.coerceAtLeast(1f))
                .semantics { contentDescription = description },
            colors = ButtonDefaults.textButtonColors(
                containerColor = MaterialTheme.colorScheme.surfaceContainerLow,
                contentColor = MaterialTheme.colorScheme.secondary,
            ),
            contentPadding = PaddingValues(horizontal = AbastevoSpacing.md, vertical = AbastevoSpacing.xs),
        ) {
            Icon(Icons.Outlined.Map, contentDescription = null, modifier = Modifier.size(16.dp))
            Spacer(Modifier.width(6.dp))
            Text(stringResource(R.string.nav_map), style = MaterialTheme.typography.titleSmall)
        }
    }
}

@Composable
internal fun SectionTitle(text: String, modifier: Modifier = Modifier) = Text(
    text = text,
    style = MaterialTheme.typography.titleMedium,
    fontWeight = FontWeight.Bold,
    modifier = modifier.semantics { heading() },
)

/** One station that needs a price, with its [coins] while the person can earn them; opens it on the missions map. */
@Composable
internal fun MissionRow(mission: CommunityMission, coins: Int?, today: LocalDate, onClick: () -> Unit, modifier: Modifier = Modifier) {
    Row(
        modifier
            .fillMaxWidth()
            .heightIn(min = AbastevoSpacing.controlMinHeight)
            .clickable(onClickLabel = stringResource(R.string.coins_missions_map), role = Role.Button, onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
    ) {
        RowTexts(
            stationDisplayText(mission.stationName),
            listOfNotNull(missionDistance(mission), missionAge(mission, today)).joinToString(" · ").capitalized(appLocale),
            Modifier.weight(1f),
        )
        if (coins != null) CoinAmount("+$coins", pluralStringResource(R.plurals.coins_worth, coins, coins))
        RowChevron(muted = true)
    }
}

/** Coins and the place in the city, side by side; one below the other with large text. */
@Composable
private fun Tiles(tab: CommunityTab.WithCoins, onCoins: () -> Unit, onRanking: () -> Unit) {
    if (isLargeText) {
        Column(verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.md)) {
            CoinsTile(tab, onCoins, Modifier)
            RankingTile(tab.standing, onRanking, Modifier)
        }
    } else {
        Row(Modifier.height(IntrinsicSize.Min), horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md)) {
            CoinsTile(tab, onCoins, Modifier.weight(1f).fillMaxHeight())
            RankingTile(tab.standing, onRanking, Modifier.weight(1f).fillMaxHeight())
        }
    }
}

private val TilePadding = PaddingValues(horizontal = 14.dp, vertical = 12.dp)

@Composable
private fun CoinsTile(tab: CommunityTab.WithCoins, onClick: () -> Unit, modifier: Modifier) {
    val balance = balanceOf(tab.program)
    val exchange = tab.exchange
    val price = exchange?.offer?.coins ?: CoinsPolicyV1.EXCHANGE_COINS
    CoinsCard(modifier, onClick, contentPadding = TilePadding) {
        Coin(40.dp)
        TileTexts(
            title = balance?.let { countText(R.plurals.coins_balance, it) } ?: stringResource(R.string.coins_tile_join),
            detail = when {
                balance == null -> stringResource(R.string.coins_tile_join_hint, price)
                exchange?.possible == true -> stringResource(R.string.coins_can_exchange)
                else -> stringResource(R.string.coins_premium_with, price)
            },
        )
        if (balance != null) {
            CoinsProgressBar(exchange?.fraction ?: (balance.toFloat() / price), Modifier.padding(top = AbastevoSpacing.sm))
        }
    }
}

@Composable
private fun RankingTile(standing: OwnStanding?, onClick: () -> Unit, modifier: Modifier) {
    CoinsCard(modifier, onClick, contentPadding = TilePadding) {
        RoundBadge(Icons.Default.EmojiEvents)
        val place = standing?.inCity?.place
        val visits = standing?.inCity?.visits ?: 0
        TileTexts(
            title = if (place != null) stringResource(R.string.coins_place, place) else stringResource(R.string.coins_ranking_tile),
            detail = if (standing != null && visits > 0) visitsInMonth(visits, standing.month) else stringResource(R.string.coins_ranking_tile_hint),
        )
    }
}

@Composable
private fun TileTexts(title: String, detail: String) {
    Text(title, style = CoinsType.number, modifier = Modifier.padding(top = 7.dp))
    Text(detail, style = CoinsType.support, color = MaterialTheme.colorScheme.onSurfaceVariant)
}

@Composable
private fun GuardianRow(guardian: OwnGuardianship, onClick: () -> Unit) {
    EntryRowCard(
        icon = Icons.Default.Shield,
        title = stringResource(R.string.coins_guardian_of, stationDisplayText(guardian.stationName)),
        detail = pluralStringResource(R.plurals.coins_guardian_days, guardian.days, guardian.days),
        onClick = onClick,
        onClickLabel = stringResource(R.string.coins_open_station),
        badgeContainer = MaterialTheme.colorScheme.secondaryContainer,
        badgeContent = MaterialTheme.colorScheme.secondary,
    )
}

/** The forum entry with the measures of the rows around it. */
@Composable
internal fun ForumEntryRow(onClick: () -> Unit) {
    EntryRowCard(
        icon = Icons.Outlined.Forum,
        title = stringResource(R.string.forum_card_title),
        detail = stringResource(R.string.forum_card_description),
        onClick = onClick,
        onClickLabel = stringResource(R.string.forum_card_cta),
    )
}
