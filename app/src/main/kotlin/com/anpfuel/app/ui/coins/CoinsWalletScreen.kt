package com.anpfuel.app.ui.coins

import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.selection.toggleable
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.PhotoCamera
import androidx.compose.material.icons.outlined.AccountCircle
import androidx.compose.material.icons.outlined.CloudOff
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.outlined.PhotoCamera
import androidx.compose.material.icons.outlined.Schedule
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.VerticalDivider
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.location.openAppSettings
import com.anpfuel.app.location.rememberLocationPermissionRequest
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.components.AnpTopAppBar
import com.anpfuel.app.ui.components.EmptyState
import com.anpfuel.app.ui.components.SkeletonCard
import com.anpfuel.app.ui.components.SkeletonGroup
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.map.stationDisplayText
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.app.ui.theme.CoinsColors
import com.anpfuel.app.ui.theme.LocalAbastevoChromeColors
import com.anpfuel.domain.coins.CoinVisitStory
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsLimits
import com.anpfuel.domain.coins.CoinsMovement
import com.anpfuel.domain.coins.ExchangeCard
import com.anpfuel.domain.coins.ExchangeStep
import java.time.Instant
import java.time.LocalDate
import kotlin.math.abs

/** The commands of the wallet screen. */
internal class CoinsWalletActions(
    val back: () -> Unit = {},
    val contribute: () -> Unit = {},
    val signIn: () -> Unit = {},
    val join: () -> Unit = {},
    val retry: () -> Unit = {},
    val more: () -> Unit = {},
    val exchange: () -> Unit = {},
    val leave: () -> Unit = {},
    val showGuardian: (Boolean) -> Unit = {},
    val allowLocation: () -> Unit = {},
    val messageShown: () -> Unit = {},
)

@Composable
fun CoinsWalletScreen(
    onNavigateBack: () -> Unit,
    onContribute: () -> Unit,
    onSignIn: () -> Unit,
    onJoin: () -> Unit,
    modifier: Modifier = Modifier,
    viewModel: CoinsWalletViewModel = hiltViewModel(),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val context = LocalContext.current
    // Android does not ask again. The next tap leads to the settings; the answer itself never leaves the app.
    var locationInSettings by rememberSaveable { mutableStateOf(false) }
    val askLocation = rememberLocationPermissionRequest { _, canAskAgain ->
        locationInSettings = !canAskAgain
        viewModel.load()
    }
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { viewModel.load() }
    LaunchedEffect(state.content) {
        (state.content as? CoinsWalletContent.Invite)?.let { if (it.left) onNavigateBack() else onJoin() }
    }
    CoinsWalletContentScreen(
        state,
        CoinsWalletActions(
            back = onNavigateBack,
            contribute = onContribute,
            signIn = onSignIn,
            join = onJoin,
            retry = viewModel::load,
            more = viewModel::loadMore,
            exchange = viewModel::exchange,
            leave = viewModel::leave,
            showGuardian = viewModel::showGuardian,
            allowLocation = { if (locationInSettings) context.openAppSettings() else askLocation() },
            messageShown = viewModel::onMessageShown,
        ),
        modifier,
        locationInSettings,
    )
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun CoinsWalletContentScreen(
    state: CoinsWalletUiState,
    actions: CoinsWalletActions,
    modifier: Modifier = Modifier,
    locationInSettings: Boolean = false,
) {
    var showRules by rememberSaveable { mutableStateOf(false) }
    if (showRules) CoinsRulesDialog(onDismiss = { showRules = false })
    val snackbar = remember { SnackbarHostState() }
    val message = state.message?.let { messageText(it) }
    LaunchedEffect(message) {
        if (message != null) {
            snackbar.showSnackbar(message, withDismissAction = true)
            actions.messageShown()
        }
    }
    AnpScaffold(
        modifier = modifier.fillMaxSize(),
        snackbarHost = { SnackbarHost(snackbar) },
        topBar = {
            AnpTopAppBar(
                title = { CoinsBarTitle() },
                onNavigateUp = actions.back,
                actions = {
                    IconButton(onClick = { showRules = true }) { Icon(Icons.Outlined.Info, stringResource(R.string.coins_see_rules)) }
                },
            )
        },
    ) { padding ->
        LazyColumn(
            Modifier.fillMaxSize().padding(padding),
            contentPadding = PaddingValues(horizontal = AbastevoSpacing.screenGutter, vertical = AbastevoSpacing.md),
            verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
        ) {
            when (val content = state.content) {
                CoinsWalletContent.Loading, is CoinsWalletContent.Invite -> item { WalletSkeleton() }
                CoinsWalletContent.SignedOut -> item {
                    EmptyState(
                        message = stringResource(R.string.coins_sign_in_needed),
                        icon = Icons.Outlined.AccountCircle,
                        actionLabel = stringResource(R.string.profile_action_sign_in),
                        onAction = actions.signIn,
                    )
                }
                is CoinsWalletContent.Failed -> item {
                    EmptyState(
                        message = stringResource(failureText(content.failure)),
                        icon = Icons.Outlined.CloudOff,
                        actionLabel = stringResource(R.string.action_retry),
                        onAction = actions.retry,
                    )
                }
                is CoinsWalletContent.Wallet -> walletItems(state, content, actions, locationInSettings, onRules = { showRules = true })
            }
        }
    }
}

private fun androidx.compose.foundation.lazy.LazyListScope.walletItems(
    state: CoinsWalletUiState,
    wallet: CoinsWalletContent.Wallet,
    actions: CoinsWalletActions,
    locationInSettings: Boolean,
    onRules: () -> Unit,
) {
    wallet.lastKnownAt?.let { at ->
        item(key = "stale") {
            NoticeCard(
                stringResource(
                    if (wallet.staleBecause == CoinsFailure.OFFLINE) R.string.coins_stale_offline else R.string.coins_stale,
                    readTime(at),
                ),
            ) { NoticeAction(stringResource(R.string.action_retry), actions.retry) }
        }
    }
    item(key = "balance") { BalanceCard(wallet.balance, wallet.pendingCoins) }
    if (wallet.paused) {
        // Without the wallet of today there is no exchange card to say it.
        if (wallet.exchange == null) item(key = "paused") { NoticeCard(stringResource(R.string.coins_error_off)) {} }
    } else if (!wallet.joined) {
        item(key = "left") {
            CoinsCard(contentPadding = PaddingValues(14.dp)) {
                RowTexts(stringResource(R.string.coins_left_title), stringResource(R.string.coins_left_hint))
                val join: @Composable () -> Unit = { ButtonLabel(stringResource(R.string.coins_join_action)) }
                val place = Modifier.fillMaxWidth().padding(top = AbastevoSpacing.md)
                // One main action: the exchange while it is possible, otherwise the way back.
                if (wallet.canExchange) OutlinedButton(onClick = actions.join, modifier = place) { join() }
                else Button(onClick = actions.join, modifier = place) { join() }
            }
        }
    } else if (!state.preciseLocation) {
        item(key = "location") {
            NoticeCard(stringResource(R.string.coins_location_needed)) {
                val action = if (locationInSettings) R.string.capture_open_location_settings else R.string.coins_location_allow
                NoticeAction(stringResource(action), actions.allowLocation)
            }
        }
    }
    wallet.exchange?.let { exchange ->
        item(key = "exchange") {
            ExchangeSection(exchange, wallet, state, actions)
        }
    }
    val limits = wallet.details?.limits
    if (wallet.joined && !wallet.paused && limits != null && wallet.stationsToday != null) {
        item(key = "limits") { LimitsCard(limits, wallet.stationsToday) }
    }
    if (wallet.details != null || wallet.movements.isNotEmpty()) {
        item(key = "movements-title") { SectionTitle(stringResource(R.string.coins_movements), Modifier.padding(top = 3.dp)) }
        item(key = "movements") {
            if (wallet.movements.isEmpty()) {
                EmptyState(
                    message = stringResource(R.string.coins_movements_empty),
                    hint = stringResource(R.string.coins_movements_empty_hint),
                    icon = Icons.Outlined.PhotoCamera,
                )
            } else {
                CoinsCard {
                    wallet.movements.forEachIndexed { index, movement ->
                        if (index > 0) CoinsDivider()
                        MovementRow(movement, state.today, state.readAt)
                    }
                }
            }
        }
    }
    if (state.moreBefore != null) {
        item(key = "more") {
            OutlinedButton(onClick = actions.more, enabled = !state.loadingMore, modifier = Modifier.fillMaxWidth()) {
                ButtonLabel(stringResource(R.string.coins_movements_more))
            }
        }
    }
    val membership = wallet.details?.membership
    if (wallet.joined && !wallet.paused && membership != null) {
        item(key = "guardian") {
            GuardianSwitch(membership.showGuardian, enabled = !state.busy && wallet.lastKnownAt == null, onChange = actions.showGuardian)
        }
    }
    item(key = "choices") { Choices(canLeave = wallet.joined && wallet.lastKnownAt == null && !state.busy, onRules, actions.leave) }
}

@Composable
private fun WalletSkeleton() = SkeletonGroup(Modifier.fillMaxWidth()) {
    SkeletonCard(height = 151.dp)
    SkeletonCard(height = 146.dp)
    SkeletonCard(height = 64.dp)
    SkeletonCard(height = 240.dp)
}

@Composable
private fun NoticeAction(label: String, onClick: () -> Unit) =
    OutlinedButton(onClick = onClick, modifier = Modifier.fillMaxWidth()) { ButtonLabel(label) }

@Composable
private fun BalanceCard(balance: Int, pendingCoins: Int) {
    val chrome = LocalAbastevoChromeColors.current
    BlackCoinCard(
        below = if (pendingCoins == 0) null else {
            {
                val amount = "+${coinsNumber(pendingCoins)}"
                val text = stringResource(R.string.coins_pending, amount)
                Row(
                    Modifier.padding(top = AbastevoSpacing.sm),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
                ) {
                    Icon(Icons.Outlined.Schedule, contentDescription = null, tint = CoinsColors.current().pendingOnBlack, modifier = Modifier.size(18.dp))
                    Text(
                        buildAnnotatedString {
                            append(text)
                            val start = text.indexOf(amount)
                            if (start >= 0) addStyle(SpanStyle(fontWeight = FontWeight.Bold), start, start + amount.length)
                        },
                        style = CoinsType.support,
                    )
                }
            }
        },
    ) {
        Column(Modifier.semantics(mergeDescendants = true) {}) {
            Text(stringResource(R.string.coins_balance_label), style = CoinsType.support, color = chrome.contentMuted)
            Text(coinsNumber(balance), style = MaterialTheme.typography.displayLarge, maxLines = 1, softWrap = false)
        }
    }
}

@Composable
private fun ExchangeSection(
    exchange: ExchangeCard,
    wallet: CoinsWalletContent.Wallet,
    state: CoinsWalletUiState,
    actions: CoinsWalletActions,
) {
    val possible = wallet.canExchange
    val busy = state.busy
    var confirming by rememberSaveable { mutableStateOf(false) }
    val offer = exchange.offer
    if (confirming && possible) {
        ConfirmDialog(
            title = stringResource(R.string.coins_exchange_title, offer.coins),
            body = pluralStringResource(R.plurals.coins_exchange_body, offer.premiumDays, offer.premiumDays, exchange.balance - offer.coins),
            confirm = stringResource(R.string.coins_exchange_confirm),
            onConfirm = { confirming = false; actions.exchange() },
            onDismiss = { confirming = false },
        )
    }
    CoinsCard {
        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.md)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md)) {
                Image(painterResource(R.drawable.ic_premium_crown_3d), contentDescription = null, modifier = Modifier.size(42.dp))
                RowTexts(
                    pluralStringResource(R.plurals.coins_premium_days, offer.premiumDays, offer.premiumDays),
                    when {
                        exchange.missingCoins > 0 ->
                            pluralStringResource(R.plurals.coins_offer_missing, exchange.missingCoins, offer.coins, exchange.missingCoins)
                        exchange.possible -> stringResource(R.string.coins_offer_ready, offer.coins)
                        else -> stringResource(R.string.coins_offer_price, offer.coins)
                    },
                    Modifier.weight(1f),
                    titleStyle = MaterialTheme.typography.titleMedium.copy(fontWeight = FontWeight.Bold),
                )
            }
            CoinsProgressBar(exchange.fraction)
            val steps = exchange.steps.flatMap { stepTexts(it) }
            if (steps.isNotEmpty()) {
                Column(verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.xs)) {
                    steps.forEach { Text(it, style = CoinsType.support, color = MaterialTheme.colorScheme.onSurfaceVariant) }
                }
            }
            wallet.details?.premiumUntil?.let {
                Text(stringResource(R.string.coins_premium_until, coinDate(it)), style = CoinsType.support)
            }
            if (exchange.possible) {
                // Coins are spent only over fresh numbers; the reason stays as long as the button is off.
                wallet.staleBecause?.let { Text(stringResource(failureText(it)), style = CoinsType.support) }
                Button(onClick = { confirming = true }, enabled = possible && !busy, modifier = Modifier.fillMaxWidth()) {
                    if (busy) {
                        CircularProgressIndicator(Modifier.size(20.dp), color = LocalContentColor.current, strokeWidth = 2.dp)
                    } else {
                        ButtonLabel(stringResource(R.string.coins_exchange, offer.coins))
                    }
                }
            } else if (wallet.joined && !wallet.paused) {
                IconButtonLabel(Icons.Default.PhotoCamera, stringResource(R.string.coins_inform_price), actions.contribute)
            }
        }
    }
}

/** What is missing besides coins; the missing coins are already in the line above the bar. */
@Composable
private fun stepTexts(step: ExchangeStep): List<String> = when (step) {
    is ExchangeStep.MissingCoins -> emptyList()
    is ExchangeStep.AccountAge -> listOf(stringResource(R.string.coins_step_account, coinDate(step.readyAt)))
    is ExchangeStep.Visits -> listOf(
        // More than needed is simply done.
        stringResource(R.string.coins_step_visits, step.done.coerceAtMost(step.needed), step.needed),
        stringResource(R.string.coins_step_days, step.days.coerceAtMost(step.daysNeeded), step.daysNeeded),
    )
    ExchangeStep.PremiumActive -> listOf(stringResource(R.string.coins_step_premium_active))
    ExchangeStep.PremiumBankFull -> listOf(stringResource(R.string.coins_step_bank_full))
    is ExchangeStep.Suspended -> listOf(
        step.until?.let { stringResource(R.string.coins_step_suspended_until, coinDate(it)) } ?: stringResource(R.string.coins_step_suspended),
    )
    ExchangeStep.ProgramOff -> listOf(stringResource(R.string.coins_step_off))
    ExchangeStep.Unknown -> listOf(stringResource(R.string.coins_step_unknown))
}

@Composable
private fun LimitsCard(limits: CoinsLimits, stationsToday: Int) {
    val today = stringResource(R.string.coins_today) to stringResource(R.string.coins_day_use, stationsToday, limits.dayLimit)
    val week = stringResource(R.string.coins_this_week) to stringResource(R.string.coins_week_use, limits.weekCoins, limits.weekLimit)
    CoinsCard {
        if (isLargeText) {
            LimitCell(today, Modifier)
            CoinsDivider()
            LimitCell(week, Modifier)
        } else {
            Row(Modifier.height(IntrinsicSize.Min)) {
                LimitCell(today, Modifier.weight(1f))
                VerticalDivider(color = MaterialTheme.colorScheme.outlineVariant)
                LimitCell(week, Modifier.weight(1f))
            }
        }
    }
}

@Composable
private fun LimitCell(cell: Pair<String, String>, modifier: Modifier) {
    Column(modifier.semantics(mergeDescendants = true) {}.padding(horizontal = 14.dp, vertical = 11.dp)) {
        Text(cell.first, style = CoinsType.support, color = MaterialTheme.colorScheme.onSurfaceVariant)
        Text(cell.second, style = CoinsType.rowTitle)
    }
}

@Composable
private fun MovementRow(movement: CoinsMovement, today: LocalDate, now: Instant) {
    val day = coinDayLabel(movement.at, today)
    val title = when (movement) {
        is CoinsMovement.OfVisit -> movement.visit.stationName?.let(::stationDisplayText) ?: stringResource(R.string.coins_station_unnamed)
        is CoinsMovement.EarlierVisit -> stringResource(R.string.coins_station_unnamed)
        is CoinsMovement.Exchanged -> stringResource(R.string.coins_row_exchange)
        is CoinsMovement.TakenBack -> stringResource(R.string.coins_row_taken_back)
        is CoinsMovement.Other -> stringResource(R.string.coins_row_other)
    }
    val detail = when (movement) {
        is CoinsMovement.OfVisit -> "$day · ${stringResource(storyText(movement.story(now)))}"
        else -> day
    }
    Row(
        Modifier
            .fillMaxWidth()
            .heightIn(min = AbastevoSpacing.controlMinHeight)
            .semantics(mergeDescendants = true) {}
            .padding(horizontal = 14.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
    ) {
        RowTexts(title, detail, Modifier.weight(1f))
        when (movement) {
            is CoinsMovement.OfVisit -> StoryAmount(movement.story(now))
            is CoinsMovement.EarlierVisit -> SignedAmount(movement.coins)
            is CoinsMovement.Exchanged -> SignedAmount(movement.coins)
            is CoinsMovement.TakenBack -> SignedAmount(movement.coins)
            is CoinsMovement.Other -> SignedAmount(movement.coins)
        }
    }
}

@Composable
private fun StoryAmount(story: CoinVisitStory) {
    val pending = CoinsColors.current().pending
    when (story) {
        is CoinVisitStory.Earned -> if (story.credited) {
            SignedAmount(story.coins)
        } else {
            CoinAmount(
                "+${story.coins}",
                pluralStringResource(R.plurals.coins_a11y_pending, story.coins, story.coins),
                color = pending,
                icon = { Icon(Icons.Outlined.Schedule, contentDescription = null, tint = pending, modifier = Modifier.size(18.dp)) },
            )
        }
        // The row already says that the prices are being checked.
        CoinVisitStory.Checking -> Icon(Icons.Outlined.Schedule, contentDescription = null, tint = pending, modifier = Modifier.size(18.dp))
        is CoinVisitStory.NoCoins -> CoinAmount(
            "0",
            countText(R.plurals.coins_balance, 0),
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            icon = {},
        )
        CoinVisitStory.Unknown -> Unit
    }
}

@Composable
private fun SignedAmount(coins: Int) {
    val amount = abs(coins)
    val gained = coins >= 0
    CoinAmount(
        // U+2212: the minus sign has the width of the plus.
        (if (gained) "+" else "\u2212") + coinsNumber(amount),
        pluralStringResource(if (gained) R.plurals.coins_a11y_gained else R.plurals.coins_a11y_spent, amount, amount),
        icon = { Coin(20.dp) },
    )
}

@Composable
private fun GuardianSwitch(checked: Boolean, enabled: Boolean, onChange: (Boolean) -> Unit) {
    CoinsCard {
        Row(
            Modifier
                .fillMaxWidth()
                .toggleable(value = checked, enabled = enabled, role = Role.Switch, onValueChange = onChange)
                .padding(14.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
        ) {
            RowTexts(stringResource(R.string.coins_guardian_switch), stringResource(R.string.coins_guardian_switch_hint), Modifier.weight(1f))
            Switch(checked = checked, onCheckedChange = null, enabled = enabled)
        }
    }
}

@Composable
private fun Choices(canLeave: Boolean, onRules: () -> Unit, onLeave: () -> Unit) {
    var leaving by rememberSaveable { mutableStateOf(false) }
    if (leaving) {
        ConfirmDialog(
            title = stringResource(R.string.coins_leave_title),
            body = stringResource(R.string.coins_leave_body),
            confirm = stringResource(R.string.coins_leave_confirm),
            onConfirm = { leaving = false; onLeave() },
            onDismiss = { leaving = false },
        )
    }
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        OutlinedButton(onClick = onRules, modifier = Modifier.fillMaxWidth()) { ButtonLabel(stringResource(R.string.coins_see_rules)) }
        if (canLeave) {
            OutlinedButton(onClick = { leaving = true }, modifier = Modifier.fillMaxWidth()) { ButtonLabel(stringResource(R.string.coins_leave)) }
        }
    }
}

@Composable
private fun ConfirmDialog(title: String, body: String, confirm: String, onConfirm: () -> Unit, onDismiss: () -> Unit) = AlertDialog(
    onDismissRequest = onDismiss,
    title = { Text(title) },
    text = { Text(body) },
    confirmButton = { TextButton(onClick = onConfirm) { Text(confirm) } },
    dismissButton = { TextButton(onClick = onDismiss) { Text(stringResource(R.string.action_cancel)) } },
)

@Composable
private fun messageText(message: CoinsWalletMessage): String = when (message) {
    is CoinsWalletMessage.Exchanged -> stringResource(R.string.coins_exchange_done, coinDate(message.premiumUntil))
    CoinsWalletMessage.ExchangeUncertain -> stringResource(R.string.coins_exchange_uncertain)
    is CoinsWalletMessage.Failed -> stringResource(failureText(message.failure))
}
