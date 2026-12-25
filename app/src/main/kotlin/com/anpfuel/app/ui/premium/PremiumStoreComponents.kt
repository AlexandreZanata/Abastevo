package com.anpfuel.app.ui.premium

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.TrendingDown
import androidx.compose.material.icons.outlined.Assessment
import androidx.compose.material.icons.outlined.Calculate
import androidx.compose.material.icons.outlined.CloudOff
import androidx.compose.material.icons.outlined.DirectionsCar
import androidx.compose.material.icons.outlined.Notifications
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.anpfuel.app.R
import com.anpfuel.app.ui.accessibility.liveRegionSemantics
import com.anpfuel.app.ui.components.EmptyState
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.domain.premium.PurchaseEligibility
import com.anpfuel.domain.premium.StorePlan

private val PremiumHeroBgStart = Color(0xFF050808)
private val PremiumHeroBgMid = Color(0xFF061510)
private val PremiumHeroBgEnd = Color(0xFF032A1B)
private val PremiumHeroBorder = Color(0xFF1A382A)
private val PremiumHeroTitleGreen = Color(0xFF52F4A1)
private val PremiumHeroAccent = Color(0xFF4EF79C)
private val PremiumHeroOnAccent = Color(0xFF061A10)
private val PremiumHeroIconTile = Color(0xFF07321E)
private val PremiumHeroSubtitle = Color(0xFFC2CDC7)
private val PremiumHeroPriceSuffix = Color(0xFFD6E0DA)
private val PremiumHeroNote = Color(0xFFC0CCC6)
private val PremiumHeroContour = PremiumHeroTitleGreen.copy(alpha = 0.09f)
private val PremiumHeroDivider = Color.White.copy(alpha = 0.22f)
private val PremiumHeroDisabledFill = Color(0xFF23382E)
private val PremiumHeroDisabledContent = Color(0xFF8CA095)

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
            if (state.plansLoading) {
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
    groups.forEach { groupPlans ->
        if (groupPlans.first().hasOneMonthFreeTrial) {
            PremiumTrialCard(plans = groupPlans, enabled = enabled, onSubscribe = onSelect, guest = guest)
        } else {
            PremiumHeroPlanCard(
                plans = groupPlans,
                showHeader = groups.size == 1,
                enabled = enabled,
                guest = guest,
                onSelect = onSelect,
            )
        }
    }
}

/** Deep emerald gradient with delicate topographic contours sweeping behind the top-right crown. */
private fun Modifier.premiumHeroBackground(): Modifier = drawWithCache {
    val w = size.width
    val h = size.height
    val gradient = Brush.linearGradient(
        0.0f to PremiumHeroBgStart,
        0.52f to PremiumHeroBgMid,
        1.0f to PremiumHeroBgEnd,
        start = Offset(0f, h * 0.85f),
        end = Offset(w, 0f),
    )
    val contours = listOf(
        Path().apply {
            moveTo(w * 0.65f, -h * 0.04f)
            cubicTo(w * 0.64f, h * 0.11f, w * 0.79f, h * 0.18f, w * 0.88f, h * 0.25f)
            cubicTo(w * 0.96f, h * 0.31f, w * 1.01f, h * 0.32f, w * 1.06f, h * 0.30f)
        },
        Path().apply {
            moveTo(w * 0.72f, -h * 0.04f)
            cubicTo(w * 0.71f, h * 0.09f, w * 0.84f, h * 0.15f, w * 0.92f, h * 0.22f)
            cubicTo(w * 0.98f, h * 0.26f, w * 1.02f, h * 0.27f, w * 1.06f, h * 0.25f)
        },
        Path().apply {
            moveTo(w * 0.80f, -h * 0.04f)
            cubicTo(w * 0.79f, h * 0.07f, w * 0.90f, h * 0.13f, w * 0.97f, h * 0.18f)
            cubicTo(w * 1.01f, h * 0.21f, w * 1.04f, h * 0.22f, w * 1.06f, h * 0.20f)
        },
        Path().apply {
            moveTo(w * 0.88f, -h * 0.04f)
            cubicTo(w * 0.88f, h * 0.05f, w * 0.95f, h * 0.09f, w * 1.06f, h * 0.14f)
        },
        Path().apply {
            moveTo(w * 0.76f, h * 0.04f)
            cubicTo(w * 0.75f, h * 0.14f, w * 0.89f, h * 0.20f, w * 1.06f, h * 0.19f)
        },
    )
    val stroke = Stroke(width = 1.dp.toPx(), cap = StrokeCap.Round)
    onDrawBehind {
        drawRect(gradient)
        contours.forEach { path ->
            drawPath(path = path, color = PremiumHeroContour, style = stroke)
        }
    }
}

@Composable
private fun PremiumHeroPlanCard(
    plans: List<StorePlan>,
    showHeader: Boolean,
    enabled: Boolean,
    guest: Boolean,
    onSelect: (StorePlan) -> Unit,
) {
    val brandPrefix = stringResource(R.string.premium_brand_prefix)
    val premiumWord = stringResource(R.string.premium_section_title)
    Card(
        modifier = Modifier.fillMaxWidth(),
        shape = MaterialTheme.shapes.large,
        border = BorderStroke(1.dp, PremiumHeroBorder),
        colors = CardDefaults.cardColors(containerColor = PremiumHeroBgStart, contentColor = Color.White),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .premiumHeroBackground()
                .padding(horizontal = 16.dp, vertical = 14.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            if (showHeader) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        text = buildAnnotatedString {
                            append(brandPrefix)
                            append(' ')
                            pushStyle(SpanStyle(color = PremiumHeroTitleGreen))
                            append(premiumWord)
                            pop()
                        },
                        modifier = Modifier.weight(1f).semantics { heading() },
                        style = MaterialTheme.typography.headlineMedium.copy(
                            fontSize = 24.sp,
                            lineHeight = 30.sp,
                            fontWeight = FontWeight.ExtraBold,
                        ),
                        color = Color.White,
                    )
                    Image(
                        painter = painterResource(R.drawable.ic_premium_crown_3d),
                        contentDescription = null,
                        modifier = Modifier.size(58.dp),
                    )
                }
                Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    PremiumHeroBenefitRow(
                        icon = Icons.Outlined.DirectionsCar,
                        title = stringResource(R.string.premium_vehicle_benefit),
                        subtitle = stringResource(R.string.premium_vehicle_benefit_short),
                    )
                    PremiumHeroBenefitRow(
                        icon = Icons.AutoMirrored.Outlined.TrendingDown,
                        title = stringResource(R.string.premium_benefit_radar_title),
                        subtitle = stringResource(R.string.premium_benefit_radar_detail),
                    )
                    PremiumHeroBenefitRow(
                        icon = Icons.Outlined.Notifications,
                        title = stringResource(R.string.premium_benefit_alerts_title),
                        subtitle = stringResource(R.string.premium_benefit_alerts_detail),
                    )
                    PremiumHeroBenefitRow(
                        icon = Icons.Outlined.Assessment,
                        title = stringResource(R.string.premium_benefit_report_title),
                        subtitle = stringResource(R.string.premium_benefit_report_detail),
                    )
                    PremiumHeroBenefitRow(
                        icon = Icons.Outlined.Calculate,
                        title = stringResource(R.string.road_open_calculator),
                        subtitle = stringResource(R.string.road_calculator_summary),
                    )
                }
                HorizontalDivider(color = PremiumHeroDivider)
            }
            plans.forEachIndexed { index, plan ->
                if (index > 0) HorizontalDivider(color = PremiumHeroDivider)
                PremiumPlanOption(
                    plan = plan,
                    showPlanTitle = plans.size > 1,
                    enabled = enabled,
                    guest = guest,
                    onSubscribe = { onSelect(plan) },
                )
            }
            Text(
                text = stringResource(R.string.premium_store_billing_note),
                modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp),
                style = MaterialTheme.typography.bodySmall,
                color = PremiumHeroNote,
                textAlign = TextAlign.Center,
            )
        }
    }
}

@Composable
private fun PremiumHeroBenefitRow(
    icon: ImageVector,
    title: String,
    subtitle: String,
) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            modifier = Modifier
                .size(40.dp)
                .background(PremiumHeroIconTile, RoundedCornerShape(12.dp)),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector = icon,
                contentDescription = null,
                tint = PremiumHeroAccent,
                modifier = Modifier.size(22.dp),
            )
        }
        Column(
            modifier = Modifier.weight(1f),
            verticalArrangement = Arrangement.spacedBy(1.dp),
        ) {
            Text(
                text = title,
                style = MaterialTheme.typography.titleMedium.copy(fontWeight = FontWeight.Bold),
                color = Color.White,
            )
            Text(
                text = subtitle,
                style = MaterialTheme.typography.bodySmall.copy(fontSize = 12.5.sp, lineHeight = 16.sp),
                color = PremiumHeroSubtitle,
            )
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
        // The vehicles are the heading above.
        premiumBenefitLabels.drop(1).forEach { Text(stringResource(it), style = MaterialTheme.typography.titleSmall) }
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
private fun planPriceSuffix(plan: StorePlan): String {
    val suffix = premiumPlanPriceSuffix(plan.billingPeriod)
    return if (suffix.count == null) stringResource(suffix.res) else stringResource(suffix.res, suffix.count)
}

@Composable
private fun PremiumPlanOption(
    plan: StorePlan,
    showPlanTitle: Boolean,
    enabled: Boolean,
    guest: Boolean,
    onSubscribe: () -> Unit,
) {
    val fullPriceDescription = planPrice(plan)
    val suffix = planPriceSuffix(plan)
    Column(modifier = Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
            if (showPlanTitle) {
                Text(
                    text = planName(plan),
                    style = MaterialTheme.typography.titleSmall,
                    color = PremiumHeroAccent,
                    modifier = Modifier.semantics { heading() },
                )
            }
            Text(
                text = buildAnnotatedString {
                    append(plan.formattedPrice)
                    append(' ')
                    pushStyle(
                        SpanStyle(
                            color = PremiumHeroPriceSuffix,
                            fontSize = 16.sp,
                            fontWeight = FontWeight.Normal,
                        ),
                    )
                    append(suffix)
                    pop()
                },
                modifier = Modifier.semantics { contentDescription = fullPriceDescription },
                style = MaterialTheme.typography.displaySmall.copy(
                    fontSize = 32.sp,
                    lineHeight = 38.sp,
                    fontWeight = FontWeight.ExtraBold,
                ),
                color = Color.White,
            )
        }
        Button(
            onClick = onSubscribe,
            enabled = enabled,
            modifier = Modifier.fillMaxWidth().heightIn(min = 52.dp),
            shape = RoundedCornerShape(14.dp),
            colors = ButtonDefaults.buttonColors(
                containerColor = PremiumHeroAccent,
                contentColor = PremiumHeroOnAccent,
                disabledContainerColor = PremiumHeroDisabledFill,
                disabledContentColor = PremiumHeroDisabledContent,
            ),
            elevation = ButtonDefaults.buttonElevation(defaultElevation = 0.dp, pressedElevation = 0.dp),
        ) {
            Text(
                text = stringResource(if (guest) R.string.premium_guest_subscribe else R.string.premium_store_subscribe),
                style = MaterialTheme.typography.titleMedium.copy(fontWeight = FontWeight.Bold),
                textAlign = TextAlign.Center,
            )
        }
    }
}
