package com.anpfuel.app.ui.community

import com.anpfuel.app.ui.components.EmptyState
import androidx.compose.material.icons.outlined.LocationOn
import androidx.compose.material.icons.outlined.CloudOff
import com.anpfuel.app.ui.theme.LocalAbastevoChromeColors
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material.icons.filled.ChevronRight
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.clickable
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.*
import androidx.compose.material.icons.automirrored.filled.ArrowForward
import androidx.compose.material.icons.automirrored.filled.TrendingDown
import androidx.compose.material.icons.outlined.Forum
import androidx.compose.material.icons.outlined.Sell
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.mapper.FuelProductI18n
import com.anpfuel.app.navigation.Routes
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.components.BouncyToggleIcon
import com.anpfuel.app.ui.components.CommunityConfirmationBadge
import com.anpfuel.app.ui.components.FuelProductIcon
import com.anpfuel.app.ui.components.FuelProductSelectorButton
import com.anpfuel.app.ui.components.FuelProductSelectorDialog
import com.anpfuel.app.ui.components.SkeletonCard
import com.anpfuel.app.ui.components.SkeletonGroup
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.header.AbastevoHeader
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.app.ui.theme.FuelProductTint
import com.anpfuel.domain.community.CommunityFeedItem
import com.anpfuel.domain.community.FeedSort
import com.anpfuel.domain.valueobject.FuelProduct
import java.math.BigDecimal
import java.text.NumberFormat
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale

@Composable
fun CommunityScreen(darkTheme: Boolean, onNavigate: (String) -> Unit,
    modifier: Modifier = Modifier, viewModel: CommunityFeedViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    DisposableEffect(lifecycle, viewModel) {
        val observer = LifecycleEventObserver { _, _ -> viewModel.setForeground(lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED)) }
        lifecycle.addObserver(observer)
        viewModel.setForeground(lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED))
        onDispose { lifecycle.removeObserver(observer); viewModel.setForeground(false) }
    }
    CommunityFeedContent(state, darkTheme, onNavigate, viewModel::selectFuel,
        viewModel::selectSort, viewModel::refresh, viewModel::loadMore, modifier)
}

/** Home's native surfaces/icons with bounded, source-labelled price activity. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun CommunityFeedContent(state: CommunityFeedUiState, darkTheme: Boolean,
    onNavigate: (String) -> Unit, onFuel: (FuelProduct) -> Unit, onSort: (FeedSort) -> Unit,
    onRefresh: () -> Unit, onMore: () -> Unit, modifier: Modifier = Modifier) {
    var showRules by remember { mutableStateOf(false) }
    var showDrivers by rememberSaveable { mutableStateOf(false) }
    if (showDrivers) {
        CommunityDriversDialog(
            city = state.city,
            onClose = { showDrivers = false },
            onNavigate = { route ->
                showDrivers = false
                onNavigate(route)
            },
        )
    }
    AnpScaffold(modifier = modifier.fillMaxSize(), topBar = {
        AbastevoHeader(
            onNotificationsClick = { onNavigate(Routes.NOTIFICATIONS) },
            onProfileClick = { onNavigate(Routes.PROFILE) },
            locationLabel = state.city?.let { "${it.name}, ${it.state.abbreviation}" }
                ?: stringResource(R.string.feed_choose_city),
            onLocationClick = { onNavigate(Routes.LOCATION) },
            onWeekChanged = {},
        )
    }) { padding ->
        LazyColumn(Modifier.fillMaxSize().padding(padding), contentPadding = PaddingValues(16.dp, 12.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp)) {
            // B-BR-FOR-01: contributing a price always comes first, the forum second.
            item {
                ContributePriceCard(onContribute = { onNavigate(Routes.CAPTURE) })
            }
            if (state.forumEnabled) item {
                ForumCommunityCard(onExplore = { onNavigate(Routes.FORUM_FEED) })
            }
            item {
                OutlinedButton(onClick = { showDrivers = true }, modifier = Modifier.fillMaxWidth()) {
                    Icon(Icons.Default.EmojiEvents, null, Modifier.size(20.dp))
                    Spacer(Modifier.width(8.dp))
                    Text(stringResource(R.string.drivers_ranking))
                }
            }
            item {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Text(stringResource(R.string.feed_prices_title), style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold, modifier = Modifier.semantics { heading() })
                        Text(stringResource(R.string.feed_standard_prices), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                    IconButton(onClick = onRefresh, enabled = state.city != null && !state.loading) {
                        Icon(Icons.Default.Refresh, stringResource(R.string.feed_refresh))
                    }
                }
            }
            item {
                var sortOpen by rememberSaveable { mutableStateOf(false) }
                var fuelOpen by rememberSaveable { mutableStateOf(false) }
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    FeedSortSelectorButton(selected = state.sort, onClick = { sortOpen = true }, modifier = Modifier.fillMaxWidth())
                    FuelProductSelectorButton(selected = state.fuel, onClick = { fuelOpen = true }, modifier = Modifier.fillMaxWidth())
                }
                if (sortOpen) FeedSortSelectorDialog(selected = state.sort,
                    onSelect = { sortOpen = false; onSort(it) }, onDismiss = { sortOpen = false })
                if (fuelOpen) FuelProductSelectorDialog(selected = state.fuel,
                    onSelect = { fuelOpen = false; onFuel(it) }, onDismiss = { fuelOpen = false })
            }
            if ((state.items.size > 20 || state.stale) && !state.failed) item {
                Text(stringResource(R.string.feed_cached_hint), style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            if (state.earlierItemsTrimmed) item {
                OutlinedButton(onClick = onRefresh, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.feed_restart_list)) }
            }
            if (state.newUpdates) item {
                OutlinedButton(onClick = onRefresh, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.feed_new_updates)) }
            }
            if (state.failed) item {
                EmptyState(
                    message = stringResource(R.string.feed_unavailable),
                    hint = stringResource(if (state.items.isEmpty()) R.string.feed_unavailable_hint else R.string.feed_cached_hint),
                    icon = Icons.Outlined.CloudOff,
                    actionLabel = stringResource(R.string.feed_retry),
                    onAction = onRefresh,
                )
            }
            when {
                state.loading -> item {
                    SkeletonGroup(modifier = Modifier.fillMaxWidth()) {
                        repeat(3) { SkeletonCard(height = 190.dp) }
                    }
                }
                state.noCity -> item {
                    EmptyState(
                        message = stringResource(R.string.feed_choose_city),
                        hint = stringResource(R.string.feed_no_city_hint),
                        icon = Icons.Outlined.LocationOn,
                        actionLabel = stringResource(R.string.feed_choose_city),
                        onAction = { onNavigate(Routes.LOCATION) },
                    )
                }
                state.items.isEmpty() && !state.failed -> item {
                    EmptyState(
                        message = stringResource(R.string.feed_empty_title),
                        hint = stringResource(R.string.feed_empty_hint),
                        icon = Icons.Outlined.Sell,
                        actionLabel = stringResource(R.string.community_action_contribute),
                        onAction = { onNavigate(Routes.CAPTURE) },
                    )
                }
            }
            items(state.items, key = { it.stationId }) { item ->
                FeedPriceCard(item, darkTheme, onOpen = { onNavigate(Routes.stationPage(item.stationId, state.fuel)) }, onSignIn={onNavigate(Routes.PROFILE)})
            }
            if (state.nextCursor != null && !state.loading) item {
                OutlinedButton(onClick = onMore, enabled = !state.loadingMore, modifier = Modifier.fillMaxWidth()) {
                    if (state.loadingMore) CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
                    else Text(stringResource(R.string.feed_load_more))
                }
            }
            item {
                TextButton(onClick = { showRules = true }, modifier = Modifier.fillMaxWidth()) {
                    Icon(Icons.Default.Info, null, Modifier.size(18.dp)); Spacer(Modifier.width(8.dp))
                    Text(stringResource(R.string.community_rules_title))
                }
            }
        }
    }
    if (showRules) AlertDialog(onDismissRequest = { showRules = false }, title = { Text(stringResource(R.string.community_rules_title)) },
        text = { Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text(stringResource(R.string.community_rules_body)); Text(stringResource(R.string.community_moderation_body)); Text(stringResource(R.string.community_moderation_appeal))
        } }, confirmButton = { TextButton(onClick = { showRules = false }) { Text(stringResource(R.string.feed_close)) } })
}

/** Full-width sort selector entry mirroring the fuel selector styling. */
@Composable
private fun FeedSortSelectorButton(selected: FeedSort, onClick: () -> Unit, modifier: Modifier = Modifier) {
    OutlinedCard(onClick = onClick, modifier = modifier.fillMaxWidth()) {
        Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            Icon(feedSortIcon(selected), null, Modifier.size(20.dp))
            Text(stringResource(feedSortLabel(selected)), style = MaterialTheme.typography.bodyLarge, modifier = Modifier.weight(1f))
            Icon(Icons.Default.ChevronRight, null, tint = MaterialTheme.colorScheme.outline)
        }
    }
}

@Composable
private fun FeedSortSelectorDialog(selected: FeedSort, onSelect: (FeedSort) -> Unit, onDismiss: () -> Unit) {
    Dialog(onDismissRequest = onDismiss, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        Surface(Modifier.fillMaxWidth().padding(horizontal = 24.dp), shape = MaterialTheme.shapes.extraLarge, tonalElevation = 6.dp) {
            Column(Modifier.padding(horizontal = 8.dp, vertical = 16.dp).verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(4.dp)) {
                FeedSort.entries.forEach { sort ->
                    Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp))
                        .clickable(role = Role.RadioButton, onClick = { onSelect(sort) })
                        .padding(horizontal = 16.dp, vertical = 12.dp),
                        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        RadioButton(selected = sort == selected, onClick = null)
                        Icon(feedSortIcon(sort), null, Modifier.size(20.dp))
                        Text(stringResource(feedSortLabel(sort)), style = MaterialTheme.typography.bodyLarge)
                    }
                }
            }
        }
    }
}

private fun feedSortLabel(sort: FeedSort) = when (sort) {
    FeedSort.RECENT -> R.string.feed_recent
    FeedSort.CHEAPEST -> R.string.feed_cheapest
    FeedSort.BEST -> R.string.feed_best
    FeedSort.WORST -> R.string.feed_worst
}

private fun feedSortIcon(sort: FeedSort) = when (sort) {
    FeedSort.RECENT -> Icons.Default.Schedule
    FeedSort.CHEAPEST -> Icons.AutoMirrored.Filled.TrendingDown
    FeedSort.BEST -> Icons.Default.Star
    FeedSort.WORST -> Icons.Default.StarOutline
}

@Composable
private fun FeedPriceCard(item: CommunityFeedItem, darkTheme: Boolean, onOpen: () -> Unit, onSignIn: () -> Unit) {
    val locale = LocalConfiguration.current.locales[0]
    val timestamp = DateTimeFormatter.ofPattern("d MMM · HH:mm", locale).withZone(ZoneId.systemDefault()).format(item.updatedAt)
    val price = remember(item.amountMilliBrl) {
        NumberFormat.getCurrencyInstance(Locale.forLanguageTag("pt-BR")).apply {
            minimumFractionDigits = 2; maximumFractionDigits = 3
        }.format(BigDecimal.valueOf(item.amountMilliBrl, 3))
    }
    val containerColor = MaterialTheme.colorScheme.surfaceContainerLow
    Card(onClick = onOpen, modifier = Modifier.fillMaxWidth(), shape = AnpContainerDefaults.containerShape(),
        colors = CardDefaults.cardColors(containerColor = containerColor),
        border = AnpContainerDefaults.borderStroke(containerColor)) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                Column(Modifier.weight(1f)) {
                    Text(item.stationName, style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.Bold)
                    item.secondaryLegalName?.let { name ->
                        Text(name, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                    if (item.stationAddressLine.isNotBlank()) {
                        Text(item.stationAddressLine, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                    Text("${stringResource(R.string.feed_community_source)} · $timestamp", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                Icon(Icons.Default.ChevronRight, stringResource(R.string.feed_station_detail), Modifier.size(20.dp))
            }
            HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.5f))
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                FuelProductIcon(item.fuel, size = 44.dp, contentDescription = null)
                Column(Modifier.weight(1f)) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        Text(stringResource(FuelProductI18n.toStringRes(item.fuel)), style = MaterialTheme.typography.bodyMedium)
                        CommunityConfirmationBadge(item.confirmations.toLong())
                    }
                    Text(price, style = MaterialTheme.typography.headlineSmall, fontWeight = FontWeight.Bold, color = FuelProductTint.colorFor(item.fuel, darkTheme))
                    Text(stringResource(when (item.unit) { "M3" -> R.string.feed_unit_m3; "KG_13" -> R.string.feed_unit_cylinder; else -> R.string.feed_unit_litre }),
                        style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
            val avg = item.ratingsAvg
            if (avg != null) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    Icon(Icons.Default.Star, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(16.dp))
                    Text(stringResource(R.string.feed_rating_value, avg, item.ratingsCount),
                        style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
            com.anpfuel.app.community.CommunityContributionActions(item,onSignIn)
        }
    }
}

/**
 * Main action of Comunidade: share a price. The screen's brand hero, on the
 * chrome hero fill with white text and a light action, like the Explorar
 * tank-cost card.
 */
@Composable
fun ContributePriceCard(
    onContribute: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val chrome = LocalAbastevoChromeColors.current
    Card(
        shape = MaterialTheme.shapes.large,
        colors = CardDefaults.cardColors(containerColor = chrome.hero, contentColor = chrome.content),
        modifier = modifier.fillMaxWidth(),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(AbastevoSpacing.lg),
            verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.lg),
        ) {
            Row(
                verticalAlignment = Alignment.Top,
                horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
            ) {
                Column(
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.xs),
                ) {
                    Text(
                        text = stringResource(R.string.community_card_contribute_label)
                            .uppercase(LocalConfiguration.current.locales[0]),
                        style = MaterialTheme.typography.labelSmall,
                        color = chrome.contentMuted,
                    )
                    Text(
                        text = stringResource(R.string.feed_contribute_title),
                        style = MaterialTheme.typography.titleLarge,
                        fontWeight = FontWeight.Bold,
                        modifier = Modifier.semantics { heading() },
                    )
                    Text(
                        text = stringResource(R.string.feed_contribute_hint),
                        style = MaterialTheme.typography.bodyMedium,
                        color = chrome.contentMuted,
                    )
                }
                Surface(
                    shape = CircleShape,
                    color = chrome.control,
                    contentColor = chrome.content,
                    modifier = Modifier.size(48.dp),
                ) {
                    Box(contentAlignment = Alignment.Center) {
                        Icon(Icons.Outlined.Sell, contentDescription = null, modifier = Modifier.size(24.dp))
                    }
                }
            }
            Button(
                onClick = onContribute,
                modifier = Modifier.fillMaxWidth(),
                colors = ButtonDefaults.buttonColors(
                    containerColor = chrome.selected,
                    contentColor = chrome.onSelected,
                ),
            ) {
                Icon(Icons.Default.Add, contentDescription = null, modifier = Modifier.size(20.dp))
                Spacer(Modifier.width(8.dp))
                Text(stringResource(R.string.community_action_contribute))
            }
        }
    }
}

/**
 * Secondary entry of Comunidade: the forum. One white tappable row card with
 * a black icon badge, title, one line of explanation and a chevron.
 */
@Composable
fun ForumCommunityCard(
    onExplore: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val scheme = MaterialTheme.colorScheme
    val containerColor = scheme.surfaceContainerLow
    val actionLabel = stringResource(R.string.forum_card_cta)
    Card(
        shape = AnpContainerDefaults.containerShape(),
        colors = CardDefaults.cardColors(containerColor = containerColor),
        border = AnpContainerDefaults.borderStroke(containerColor),
        modifier = modifier.fillMaxWidth(),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .clickable(onClickLabel = actionLabel, role = Role.Button, onClick = onExplore)
                .padding(AbastevoSpacing.lg),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
        ) {
            Surface(
                shape = CircleShape,
                color = scheme.primary,
                contentColor = scheme.onPrimary,
                modifier = Modifier.size(44.dp),
            ) {
                Box(contentAlignment = Alignment.Center) {
                    Icon(Icons.Outlined.Forum, contentDescription = null, modifier = Modifier.size(22.dp))
                }
            }
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = stringResource(R.string.forum_card_title),
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.Bold,
                )
                Text(
                    text = stringResource(R.string.forum_card_description),
                    style = MaterialTheme.typography.bodySmall,
                    color = scheme.onSurfaceVariant,
                )
            }
            Icon(
                imageVector = Icons.Default.ChevronRight,
                contentDescription = null,
                tint = scheme.onSurface,
            )
        }
    }
}
