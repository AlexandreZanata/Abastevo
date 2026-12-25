package com.anpfuel.app.ui.premium

import com.anpfuel.app.R
import com.anpfuel.domain.premium.PremiumState
import com.anpfuel.domain.premium.StoreBillingPeriod
import com.anpfuel.domain.premium.StorePlan
import java.time.DateTimeException
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.util.Locale

/** Preserve catalog order. A free introductory period only describes the adjacent eligible plans. */
internal fun premiumOfferGroups(plans: List<StorePlan>): List<List<StorePlan>> {
    val groups = mutableListOf<MutableList<StorePlan>>()
    for (plan in plans) {
        val previous = groups.lastOrNull()
        if (previous == null || previous.first().hasOneMonthFreeTrial != plan.hasOneMonthFreeTrial) {
            groups.add(mutableListOf(plan))
        } else {
            previous.add(plan)
        }
    }
    return groups
}

/**
 * Presentation-only mapping for the verified Premium status, in the order of
 * every list of paid benefits. One capability can open more than one benefit.
 *
 * The bundle also grants capabilities that Android does not use yet (cloud,
 * professional records). The plan lists a benefit only when
 * this app delivers it (B-BR-STORE-13); other identifiers never reach the UI.
 */
private val capabilityLabelPairs = listOf(
    "vehicles.multiple" to R.string.premium_vehicle_benefit,
    "alerts.advanced" to R.string.premium_benefit_radar_title,
    "alerts.advanced" to R.string.watch_title,
    "professional.report" to R.string.garage_name,
    "professional.report" to R.string.road_open_calculator,
)

/** The names of the paid benefits, for a person who has none of them yet. */
internal val premiumBenefitLabels: List<Int> = capabilityLabelPairs.map { it.second }

fun premiumStateLabelRes(state: PremiumState?): Int = when (state) {
    PremiumState.NONE -> R.string.premium_status_none
    PremiumState.PENDING -> R.string.premium_status_pending
    PremiumState.ACTIVE -> R.string.premium_status_active
    PremiumState.CANCELED -> R.string.premium_status_canceled
    PremiumState.GRACE -> R.string.premium_status_grace
    PremiumState.HOLD -> R.string.premium_status_hold
    PremiumState.PAUSED -> R.string.premium_status_paused
    PremiumState.EXPIRED -> R.string.premium_status_expired
    PremiumState.REVOKED -> R.string.premium_status_revoked
    PremiumState.UNKNOWN, null -> R.string.premium_status_unknown
}

/**
 * The paid-through date is only labelled as access while the verified state
 * actually keeps paid access. HOLD, PAUSED, PENDING, EXPIRED, REVOKED and
 * UNKNOWN must not imply a currently usable date.
 */
fun premiumShowsAccessUntil(state: PremiumState?, validUntil: String?): Boolean =
    !validUntil.isNullOrBlank() && state in setOf(
        PremiumState.ACTIVE,
        PremiumState.CANCELED,
        PremiumState.GRACE,
    )

/** A UTC timestamp can refer to a different calendar day on the device. */
internal fun premiumAccessDate(validUntil: String?, locale: Locale, zone: ZoneId = ZoneId.systemDefault()): String? {
    if (validUntil.isNullOrBlank()) return null
    return try {
        Instant.parse(validUntil).atZone(zone).format(DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM).withLocale(locale))
    } catch (_: DateTimeException) {
        null
    }
}

fun premiumCapabilityLabels(capabilities: Set<String>): List<Int> =
    capabilityLabelPairs.filter { it.first in capabilities }.map { it.second }

fun premiumNoticeMessageRes(notice: PremiumNotice): Int = when (notice) {
    PremiumNotice.OFFLINE -> R.string.premium_offline
    PremiumNotice.DENIED -> R.string.premium_denied
    PremiumNotice.ERROR -> R.string.premium_error
    PremiumNotice.RESTORE_UNAVAILABLE -> R.string.premium_restore_unavailable
    PremiumNotice.STORE_FAILED -> R.string.premium_store_failed
    PremiumNotice.PURCHASE_PENDING -> R.string.premium_purchase_pending
    PremiumNotice.PURCHASE_CANCELLED -> R.string.premium_purchase_cancelled
    PremiumNotice.PURCHASE_VERIFIED -> R.string.premium_purchase_verified
    PremiumNotice.PURCHASE_DENIED -> R.string.premium_purchase_denied
    PremiumNotice.PURCHASE_RETRY -> R.string.premium_purchase_retry
    PremiumNotice.PURCHASE_STORE_ERROR -> R.string.premium_purchase_store_error
    PremiumNotice.PURCHASE_ALREADY_OWNED -> R.string.premium_purchase_already_owned
    PremiumNotice.PURCHASE_OWNER_CHANGED -> R.string.premium_purchase_owner_changed
    PremiumNotice.RESTORE_DONE -> R.string.premium_restore_done
    PremiumNotice.RESTORE_NONE -> R.string.premium_restore_none
    PremiumNotice.RESTORE_RETRY -> R.string.premium_restore_retry
    PremiumNotice.RESTORE_OTHER_ACCOUNT -> R.string.premium_restore_other_account
}

/** Notices that report a failure and use the error color. */
fun premiumNoticeIsError(notice: PremiumNotice): Boolean =
    notice == PremiumNotice.ERROR || notice == PremiumNotice.PURCHASE_DENIED

fun premiumPurchasePhaseRes(phase: PremiumPurchasePhase): Int? = when (phase) {
    PremiumPurchasePhase.IDLE -> null
    PremiumPurchasePhase.LAUNCHING -> R.string.premium_purchase_launching
    PremiumPurchasePhase.VERIFYING -> R.string.premium_purchase_verifying
    PremiumPurchasePhase.RESTORING -> R.string.premium_purchase_restoring
}

/** A string resource with an optional count argument after the price. */
data class PremiumPlanLabel(val res: Int, val count: Int? = null)

/** Plan name from the store billing period; the server's base plan ID is never shown. */
fun premiumPlanTitle(period: StoreBillingPeriod?): PremiumPlanLabel = when {
    period == null -> PremiumPlanLabel(R.string.premium_plan_title_other)
    period.count == 1 && period.unit == StoreBillingPeriod.PeriodUnit.WEEK -> PremiumPlanLabel(R.string.premium_plan_title_week)
    period.count == 1 && period.unit == StoreBillingPeriod.PeriodUnit.MONTH -> PremiumPlanLabel(R.string.premium_plan_title_month)
    period.count == 1 && period.unit == StoreBillingPeriod.PeriodUnit.YEAR -> PremiumPlanLabel(R.string.premium_plan_title_year)
    period.unit == StoreBillingPeriod.PeriodUnit.MONTH -> PremiumPlanLabel(R.string.premium_plan_title_months, period.count)
    else -> PremiumPlanLabel(R.string.premium_plan_title_other)
}

/** Price line: the store-formatted price plus its billing period. */
fun premiumPlanPrice(period: StoreBillingPeriod?): PremiumPlanLabel = when {
    period == null -> PremiumPlanLabel(R.string.premium_plan_price_other)
    period.count == 1 && period.unit == StoreBillingPeriod.PeriodUnit.WEEK -> PremiumPlanLabel(R.string.premium_plan_price_week)
    period.count == 1 && period.unit == StoreBillingPeriod.PeriodUnit.MONTH -> PremiumPlanLabel(R.string.premium_plan_price_month)
    period.count == 1 && period.unit == StoreBillingPeriod.PeriodUnit.YEAR -> PremiumPlanLabel(R.string.premium_plan_price_year)
    period.unit == StoreBillingPeriod.PeriodUnit.MONTH -> PremiumPlanLabel(R.string.premium_plan_price_every_months, period.count)
    else -> PremiumPlanLabel(R.string.premium_plan_price_other)
}

/** Compact billing suffix shown beside the large hero price (e.g. "/mês", "/mo"). */
fun premiumPlanPriceSuffix(period: StoreBillingPeriod?): PremiumPlanLabel = when {
    period == null -> PremiumPlanLabel(R.string.premium_plan_price_suffix_other)
    period.count == 1 && period.unit == StoreBillingPeriod.PeriodUnit.WEEK -> PremiumPlanLabel(R.string.premium_plan_price_suffix_week)
    period.count == 1 && period.unit == StoreBillingPeriod.PeriodUnit.MONTH -> PremiumPlanLabel(R.string.premium_plan_price_suffix_month)
    period.count == 1 && period.unit == StoreBillingPeriod.PeriodUnit.YEAR -> PremiumPlanLabel(R.string.premium_plan_price_suffix_year)
    period.unit == StoreBillingPeriod.PeriodUnit.MONTH -> PremiumPlanLabel(R.string.premium_plan_price_suffix_months, period.count)
    else -> PremiumPlanLabel(R.string.premium_plan_price_suffix_other)
}
