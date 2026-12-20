package com.anpfuel.app.ui.premium

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.CloudOff
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.accessibility.liveRegionSemantics
import com.anpfuel.app.ui.components.EmptyState
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.domain.premium.PurchaseEligibility
import com.anpfuel.domain.premium.StorePlan

/**
 * Google Play purchase section (B-BR-STORE-01/10). It renders only for a
 * server-listed Play offer: plans with store-formatted prices, a pending
 * payment, or Premium already active through another channel. No web price,
 * checkout or link is ever shown.
 */
@Composable
internal fun PremiumStoreSection(
    state: PremiumUiState,
    onSubscribe: (StorePlan) -> Unit,
    onRetryPlans: () -> Unit,
) {
    when {
        state.eligibility == PurchaseEligibility.ACTIVE_FROM_OTHER_SOURCE -> {
            PremiumSectionTitle(stringResource(R.string.premium_store_section_title))
            PremiumMessageCard(stringResource(R.string.premium_active_other_source))
        }
        state.eligibility == PurchaseEligibility.PENDING ||
            (state.eligibility == PurchaseEligibility.AVAILABLE && state.storePending) -> {
            if (state.notice != PremiumNotice.PURCHASE_PENDING) {
                PremiumMessageCard(stringResource(R.string.premium_purchase_pending))
            }
        }
        state.eligibility == PurchaseEligibility.AVAILABLE -> {
            if (state.plansLoading || state.plans.firstOrNull()?.hasOneMonthFreeTrial != true) {
                PremiumSectionTitle(stringResource(R.string.premium_store_section_title))
            }
            PremiumPlans(state = state, onSubscribe = onSubscribe, onRetryPlans = onRetryPlans)
        }
        else -> Unit
    }
}

/** Store or server step in progress, shown above the status. */
@Composable
internal fun PremiumPurchaseProgress(phase: PremiumPurchasePhase) {
    val label = premiumPurchasePhaseRes(phase) ?: return
    Column(modifier = Modifier.liveRegionSemantics(), verticalArrangement = Arrangement.spacedBy(4.dp)) {
        LinearProgressIndicator(Modifier.fillMaxWidth())
        Text(
            text = stringResource(label),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

@Composable
private fun PremiumMessageCard(message: String, modifier: Modifier = Modifier) {
    val containerColor = MaterialTheme.colorScheme.surfaceContainerLow
    Card(
        modifier = modifier.fillMaxWidth(),
        shape = AnpContainerDefaults.containerShape(),
        colors = CardDefaults.cardColors(containerColor = containerColor),
        border = AnpContainerDefaults.borderStroke(containerColor),
    ) {
        Text(
            text = message,
            modifier = Modifier.padding(16.dp),
            style = MaterialTheme.typography.bodyMedium,
        )
    }
}

@Composable
private fun PremiumPlans(
    state: PremiumUiState,
    onSubscribe: (StorePlan) -> Unit,
    onRetryPlans: () -> Unit,
    modifier: Modifier = Modifier,
) {
    if (state.plansLoading) {
        PremiumPlansCard {
            LinearProgressIndicator(Modifier.fillMaxWidth())
            Text(
                text = stringResource(R.string.premium_store_plans_loading),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        return
    }
    if (state.plans.isEmpty()) {
        EmptyState(
            message = stringResource(R.string.premium_store_plans_unavailable),
            hint = stringResource(R.string.premium_store_plans_retry_hint),
            icon = Icons.Outlined.CloudOff,
            actionLabel = stringResource(R.string.action_retry),
            onAction = onRetryPlans,
            modifier = modifier.liveRegionSemantics(),
        )
        return
    }

    PremiumPlanGroups(state.plans, enabled = !state.purchaseBusy && !state.loading, onSelect = onSubscribe)
}

/** The plan cards; [guest] cards only lead to sign-in (B-BR-STORE-14). */
@Composable
internal fun PremiumPlanGroups(
    plans: List<StorePlan>,
    enabled: Boolean,
    onSelect: (StorePlan) -> Unit,
    guest: Boolean = false,
) {
    val groups = premiumOfferGroups(plans)
    groups.forEach { plans ->
        if (plans.first().hasOneMonthFreeTrial) {
            PremiumTrialCard(plans = plans, enabled = enabled, onSubscribe = onSelect, guest = guest)
        } else {
            PremiumPlansCard {
                if (groups.size == 1) {
                    PremiumVehicleBenefit()
                    HorizontalDivider()
                }
                plans.forEachIndexed { index, plan ->
                    if (index > 0) HorizontalDivider()
                    PremiumPlanOption(plan, enabled, guest, onSubscribe = { onSelect(plan) })
                }
                Text(
                    text = stringResource(R.string.premium_store_billing_note),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}

@Composable
private fun PremiumPlansCard(content: @Composable () -> Unit) {
    val containerColor = MaterialTheme.colorScheme.surfaceContainerLow
    Card(
        modifier = Modifier.fillMaxWidth(),
        shape = AnpContainerDefaults.containerShape(),
        colors = CardDefaults.cardColors(containerColor = containerColor),
        border = AnpContainerDefaults.borderStroke(containerColor),
    ) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            content()
        }
    }
}

@Composable
internal fun PremiumVehicleBenefit() {
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text(
            text = stringResource(R.string.premium_vehicle_benefit),
            style = MaterialTheme.typography.titleMedium,
            modifier = Modifier.semantics { heading() },
        )
        Text(
            text = stringResource(R.string.premium_vehicle_benefit_detail),
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        Text(stringResource(R.string.watch_title), style = MaterialTheme.typography.titleSmall)
        Text(stringResource(R.string.garage_name), style = MaterialTheme.typography.titleSmall)
    }
}

@Composable
internal fun planName(plan: StorePlan): String {
    val title = premiumPlanTitle(plan.billingPeriod)
    return if (title.count == null) stringResource(title.res) else stringResource(title.res, title.count)
}

@Composable
internal fun planPrice(plan: StorePlan): String {
    val price = premiumPlanPrice(plan.billingPeriod)
    return if (price.count == null) {
        stringResource(price.res, plan.formattedPrice)
    } else {
        stringResource(price.res, plan.formattedPrice, price.count)
    }
}

@Composable
private fun PremiumPlanOption(plan: StorePlan, enabled: Boolean, guest: Boolean, onSubscribe: () -> Unit) {
    Column(modifier = Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(
            text = planName(plan),
            style = MaterialTheme.typography.titleSmall,
            modifier = Modifier.semantics { heading() },
        )
        Text(
            text = planPrice(plan),
            style = MaterialTheme.typography.bodyLarge,
        )
        Button(onClick = onSubscribe, enabled = enabled, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(if (guest) R.string.premium_guest_subscribe else R.string.premium_store_subscribe))
        }
    }
}
