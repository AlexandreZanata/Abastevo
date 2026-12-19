package com.anpfuel.app.ui.premium

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.CreditCard
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.filled.Restore
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.components.AnpTopAppBar
import com.anpfuel.app.ui.components.ProfileActionRow
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.app.ui.theme.PremiumColors
import com.anpfuel.application.port.RewardedAdHost
import com.anpfuel.application.port.StorePurchaseHost
import com.anpfuel.domain.premium.PremiumState
import com.anpfuel.domain.premium.PremiumStatus
import com.anpfuel.domain.premium.StoreBillingPeriod
import com.anpfuel.domain.premium.StoreOffer
import com.anpfuel.domain.premium.StorePlan
import com.anpfuel.domain.premium.StoreProduct
import com.anpfuel.domain.premium.StoreProvider

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PremiumScreen(
    onBack: () -> Unit,
    onSignIn: () -> Unit,
    onManageSubscription: () -> Unit,
    modifier: Modifier = Modifier,
    viewModel: PremiumViewModel = hiltViewModel(),
    adViewModel: AdRewardViewModel = hiltViewModel(),
) {
    val state by viewModel.uiState.collectAsStateWithLifecycle()
    val adState by adViewModel.uiState.collectAsStateWithLifecycle()
    val context = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current
    LaunchedEffect(viewModel, lifecycleOwner) {
        lifecycleOwner.lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            viewModel.refresh()
        }
    }
    // B-BR-ADS-01: the ad offer follows the verified status shown here.
    LaunchedEffect(adViewModel, state.status, state.signedOut) {
        adViewModel.onStatus(state.status.takeUnless { state.signedOut })
    }
    // A watched ad may have added Premium time: read the status again, once per ad.
    var handledCredit by rememberSaveable { mutableIntStateOf(0) }
    LaunchedEffect(viewModel, adState.creditVersion) {
        if (adState.creditVersion > handledCredit) {
            handledCredit = adState.creditVersion
            viewModel.forceRefresh()
        }
    }
    PremiumContent(
        state = state,
        onBack = onBack,
        onSignIn = onSignIn,
        onManageSubscription = onManageSubscription,
        onRefresh = viewModel::forceRefresh,
        onRestoreUnavailable = viewModel::restoreUnavailable,
        onClearNotice = viewModel::clearNotice,
        onSubscribe = { plan ->
            val activity = context.findActivity()
            if (activity == null) {
                viewModel.storeOpenFailed()
            } else {
                viewModel.subscribe(StorePurchaseHost(activity), plan)
            }
        },
        onRetryPlans = viewModel::retryPlans,
        onRestore = viewModel::restore,
        onRetryVerification = viewModel::retryVerification,
        modifier = modifier,
        adState = adState,
        onWatchAd = {
            context.findActivity()?.let { adViewModel.watch(RewardedAdHost(it)) }
        },
        onAdPrivacyOptions = {
            context.findActivity()?.let { adViewModel.privacyOptions(RewardedAdHost(it)) }
        },
    )
}

private fun Context.findActivity(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.findActivity()
    else -> null
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun PremiumContent(
    state: PremiumUiState,
    onBack: () -> Unit,
    onSignIn: () -> Unit,
    onManageSubscription: () -> Unit,
    onRefresh: () -> Unit,
    onRestoreUnavailable: () -> Unit,
    onClearNotice: () -> Unit,
    modifier: Modifier = Modifier,
    onSubscribe: (StorePlan) -> Unit = {},
    onRetryPlans: () -> Unit = {},
    onRestore: () -> Unit = onRestoreUnavailable,
    onRetryVerification: () -> Unit = {},
    adState: AdRewardUiState = AdRewardUiState(),
    onWatchAd: () -> Unit = {},
    onAdPrivacyOptions: () -> Unit = {},
) {
    AnpScaffold(
        modifier = modifier.fillMaxSize(),
        topBar = {
            AnpTopAppBar(
                title = { Text(stringResource(R.string.premium_section_title)) },
                onNavigateUp = onBack,
            )
        },
    ) { innerPadding ->
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(innerPadding)
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 16.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            when {
                state.loading && state.status == null -> {
                    PremiumSkeletonSections(
                        state = state,
                        onRefresh = onRefresh,
                        onManageSubscription = onManageSubscription,
                        onRestore = onRestore,
                        onRestoreUnavailable = onRestoreUnavailable,
                    )
                }
                state.signedOut && state.plans.isEmpty() -> {
                    PremiumSignedOutCard(onSignIn = onSignIn)
                }
                state.signedOut -> {
                    // B-BR-STORE-14: the price before the account step; every action opens sign-in.
                    PremiumPlanGroups(state.plans, enabled = true, onSelect = { onSignIn() }, guest = true)
                    Text(
                        text = stringResource(R.string.premium_guest_note),
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                else -> {
                    if (state.loading && !state.purchaseBusy) {
                        LinearProgressIndicator(Modifier.fillMaxWidth())
                    }
                    PremiumPurchaseProgress(state.purchasePhase)
                    PremiumSectionTitle(stringResource(R.string.premium_status_section_title))
                    PremiumStatusCard(status = state.status)
                    state.notice?.let { notice ->
                        PremiumNoticeCard(
                            notice = notice,
                            onRetry = onRefresh,
                            onSignIn = onSignIn,
                            onDismiss = onClearNotice,
                            onRetryVerification = onRetryVerification,
                            onRestore = onRestore,
                        )
                    }
                    PremiumStoreSection(state = state, onSubscribe = onSubscribe, onRetryPlans = onRetryPlans)
                    AdRewardSection(state = adState, onWatch = onWatchAd, onPrivacyOptions = onAdPrivacyOptions)
                    val capabilities = state.status?.takeIf { it.canUsePaidCapabilities }
                        ?.let { premiumCapabilityLabels(it.capabilities) }.orEmpty()
                    if (capabilities.isNotEmpty()) {
                        PremiumSectionTitle(stringResource(R.string.premium_capabilities_title))
                        PremiumCapabilitiesCard(capabilities)
                    }
                    PremiumSectionTitle(stringResource(R.string.premium_actions_section_title))
                    PremiumActionsCard(
                        state = state,
                        onRefresh = onRefresh,
                        onManageSubscription = onManageSubscription,
                        onRestore = onRestore,
                        onRestoreUnavailable = onRestoreUnavailable,
                    )
                }
            }
        }
    }
}

@Composable
private fun PremiumSkeletonSections(
    state: PremiumUiState,
    onRefresh: () -> Unit,
    onManageSubscription: () -> Unit,
    onRestore: () -> Unit,
    onRestoreUnavailable: () -> Unit,
) {
    Text(
        text = stringResource(R.string.premium_loading),
        style = MaterialTheme.typography.bodySmall,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
    )
    PremiumSectionTitle(stringResource(R.string.premium_status_section_title))
    PremiumStatusSkeletonCard()
    PremiumSectionTitle(stringResource(R.string.premium_capabilities_title))
    PremiumCapabilitiesSkeletonCard()
    PremiumSectionTitle(stringResource(R.string.premium_actions_section_title))
    PremiumActionsCard(
        state = state,
        onRefresh = onRefresh,
        onManageSubscription = onManageSubscription,
        onRestore = onRestore,
        onRestoreUnavailable = onRestoreUnavailable,
    )
}

@Composable
private fun PremiumCapabilitiesCard(capabilities: List<Int>, modifier: Modifier = Modifier) {
    val palette = PremiumColors.current()
    val containerColor = MaterialTheme.colorScheme.surfaceContainerLow
    Card(
        modifier = modifier.fillMaxWidth(),
        shape = AnpContainerDefaults.containerShape(),
        colors = CardDefaults.cardColors(containerColor = containerColor),
        border = AnpContainerDefaults.borderStroke(containerColor),
    ) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            capabilities.forEach { labelRes ->
                Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    Icon(
                        imageVector = Icons.Default.Check,
                        contentDescription = null,
                        tint = palette.accent,
                    )
                    Text(
                        text = stringResource(labelRes),
                        style = MaterialTheme.typography.bodyMedium,
                    )
                }
            }
        }
    }
}

@Composable
private fun PremiumActionsCard(
    state: PremiumUiState,
    onRefresh: () -> Unit,
    onManageSubscription: () -> Unit,
    onRestore: () -> Unit,
    onRestoreUnavailable: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val palette = PremiumColors.current()
    val containerColor = MaterialTheme.colorScheme.surfaceContainerLow
    Card(
        modifier = modifier.fillMaxWidth(),
        shape = AnpContainerDefaults.containerShape(),
        colors = CardDefaults.cardColors(containerColor = containerColor),
        border = AnpContainerDefaults.borderStroke(containerColor),
    ) {
        Column {
            ProfileActionRow(
                icon = Icons.Default.Refresh,
                title = stringResource(R.string.premium_refresh_status),
                onClick = onRefresh,
                enabled = !state.loading,
                iconTint = palette.accent,
            )
            HorizontalDivider()
            ProfileActionRow(
                icon = Icons.Default.CreditCard,
                title = stringResource(R.string.premium_manage),
                onClick = onManageSubscription,
                iconTint = palette.accent,
            )
            HorizontalDivider()
            ProfileActionRow(
                icon = Icons.Default.Restore,
                title = stringResource(R.string.premium_restore),
                subtitle = stringResource(R.string.premium_restore_note),
                onClick = if (state.canRestore) onRestore else onRestoreUnavailable,
                enabled = !state.purchaseBusy,
                iconTint = palette.accent,
            )
        }
    }
}

private val previewStatus = PremiumStatus(
    policyVersion = 1,
    state = PremiumState.ACTIVE,
    reason = "verified",
    capabilities = setOf("vehicles.multiple", "cloud.sync"),
    validUntil = "2026-11-30T23:59:59Z",
    retainedDataAccess = true,
    paymentsConfigured = false,
    managementUrl = PremiumStatus.MANAGEMENT_URL,
)

private val previewOffer = StoreOffer(
    provider = StoreProvider.PLAY,
    products = listOf(StoreProduct("abastevo_premium", listOf("monthly", "yearly"))),
    accountBinding = "0".repeat(64),
    managementUrl = PremiumStatus.MANAGEMENT_URL,
)

private val previewPlans = listOf(
    StorePlan(
        "abastevo_premium", "monthly", "preview-monthly", "R$ 10,00",
        StoreBillingPeriod(StoreBillingPeriod.PeriodUnit.MONTH, 1),
        hasOneMonthFreeTrial = true,
    ),
    StorePlan(
        "abastevo_premium", "yearly", "preview-yearly", "R$ 100,00",
        StoreBillingPeriod(StoreBillingPeriod.PeriodUnit.YEAR, 1),
    ),
)

@Preview(showBackground = true, name = "Premium plans")
@Composable
private fun PremiumPlansPreview() {
    AnpFuelTheme(darkTheme = false, dynamicColor = false) {
        PremiumContent(
            state = PremiumUiState(
                signedOut = false,
                status = previewStatus.copy(
                    state = PremiumState.NONE,
                    capabilities = emptySet(),
                    validUntil = null,
                    storeOffers = listOf(previewOffer),
                ),
                plans = previewPlans,
            ),
            onBack = {},
            onSignIn = {},
            onManageSubscription = {},
            onRefresh = {},
            onRestoreUnavailable = {},
            onClearNotice = {},
        )
    }
}

@Preview(showBackground = true, name = "Premium light")
@Composable
private fun PremiumLightPreview() {
    AnpFuelTheme(darkTheme = false, dynamicColor = false) {
        PremiumContent(
            state = PremiumUiState(signedOut = false, status = previewStatus),
            onBack = {},
            onSignIn = {},
            onManageSubscription = {},
            onRefresh = {},
            onRestoreUnavailable = {},
            onClearNotice = {},
        )
    }
}

@Preview(showBackground = true, name = "Premium dark")
@Composable
private fun PremiumDarkPreview() {
    AnpFuelTheme(darkTheme = true, dynamicColor = false) {
        PremiumContent(
            state = PremiumUiState(signedOut = false, status = previewStatus),
            onBack = {},
            onSignIn = {},
            onManageSubscription = {},
            onRefresh = {},
            onRestoreUnavailable = {},
            onClearNotice = {},
        )
    }
}
