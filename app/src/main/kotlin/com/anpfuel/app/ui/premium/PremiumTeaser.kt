package com.anpfuel.app.ui.premium

import androidx.compose.runtime.Composable
import androidx.compose.ui.res.stringResource
import com.anpfuel.app.R
import com.anpfuel.domain.premium.StoreBillingPeriod
import com.anpfuel.domain.premium.StorePlan

/** B-BR-STORE-15: the price an offer quotes, straight from Play. */
data class PremiumTeaser(
    val formattedPrice: String,
    val billingPeriod: StoreBillingPeriod?,
    val freeMonth: Boolean,
) {
    companion object {
        /** The first monthly plan of the catalog, or its first plan when none is monthly. */
        fun from(plans: List<StorePlan>): PremiumTeaser? {
            val plan = plans.firstOrNull { it.billingPeriod?.let { p -> p.count == 1 && p.unit == StoreBillingPeriod.PeriodUnit.MONTH } == true }
                ?: plans.firstOrNull()
                ?: return null
            if (plan.formattedPrice.isBlank()) return null
            return PremiumTeaser(plan.formattedPrice, plan.billingPeriod, plan.hasOneMonthFreeTrial)
        }
    }
}

/** "1 month free, then R$ 9,90 per month with automatic renewal", or the price alone. */
@Composable
fun premiumTeaserLine(teaser: PremiumTeaser): String {
    val label = premiumPlanPrice(teaser.billingPeriod)
    val price = if (label.count == null) {
        stringResource(label.res, teaser.formattedPrice)
    } else {
        stringResource(label.res, teaser.formattedPrice, label.count)
    }
    return if (teaser.freeMonth) stringResource(R.string.premium_store_trial_then, price) else price
}

fun premiumTeaserActionRes(teaser: PremiumTeaser?): Int =
    if (teaser?.freeMonth == true) R.string.premium_offer_try_free else R.string.vehicle_view_premium
