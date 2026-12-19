package com.anpfuel.app.ui.premium

import androidx.annotation.PluralsRes
import androidx.annotation.StringRes
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.accessibility.liveRegionSemantics
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.domain.premium.AdRewardOffer
import com.anpfuel.domain.premium.AdRewardReason
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.util.Locale

/** Ad-earned ends are hours apart, so they show the time as well as the date. */
internal fun adRewardDateTime(instant: Instant, locale: Locale, zone: ZoneId = ZoneId.systemDefault()): String =
    instant.atZone(zone).format(
        DateTimeFormatter.ofLocalizedDateTime(FormatStyle.MEDIUM, FormatStyle.SHORT).withLocale(locale),
    )

/** The time one ad earns, in whole hours when it is a whole number of hours. */
internal data class AdRewardDuration(@PluralsRes val res: Int, val count: Int)

internal fun adRewardDuration(minutesPerAd: Int): AdRewardDuration =
    if (minutesPerAd >= 60 && minutesPerAd % 60 == 0) {
        AdRewardDuration(R.plurals.premium_ads_offer_hours, minutesPerAd / 60)
    } else {
        AdRewardDuration(R.plurals.premium_ads_offer_minutes, minutesPerAd)
    }

/** Why no ad can be requested now, or null when one can (B-BR-ADS-07). */
@StringRes
internal fun adRewardBlockedRes(offer: AdRewardOffer): Int? = when {
    offer.mayRequest -> null
    offer.reason == AdRewardReason.DAILY_LIMIT ->
        if (offer.dayResetsAt == null) R.string.premium_ads_daily_limit_tomorrow else R.string.premium_ads_daily_limit
    offer.reason == AdRewardReason.BANK_FULL -> R.string.premium_ads_bank_full
    offer.reason == AdRewardReason.BUSY -> R.string.premium_ads_busy
    else -> R.string.premium_ads_off
}

@StringRes
internal fun adRewardMessageRes(message: AdRewardMessage): Int = when (message) {
    is AdRewardMessage.Credited ->
        if (message.earnedUntil == null) R.string.premium_ads_credited_no_date else R.string.premium_ads_credited
    AdRewardMessage.ConfirmingLater -> R.string.premium_ads_confirming_later
    AdRewardMessage.ClosedEarly -> R.string.premium_ads_closed_early
    AdRewardMessage.NoAd -> R.string.premium_ads_no_ad
    AdRewardMessage.NotCredited -> R.string.premium_ads_not_credited
    AdRewardMessage.SignInRequired -> R.string.premium_ads_sign_in
    AdRewardMessage.Error -> R.string.premium_ads_error
}

/**
 * B-BR-ADS-01/07: the rewarded-ad offer in the Premium screen. It names the
 * time one ad earns, the ads left today, the earned end and the benefit
 * before any ad starts; the ad itself starts only from the button.
 */
@Composable
internal fun AdRewardSection(
    state: AdRewardUiState,
    onWatch: () -> Unit,
    onPrivacyOptions: () -> Unit,
) {
    val offer = state.offer ?: return
    if (!state.visible) return
    val locale = LocalConfiguration.current.locales[0]
    PremiumSectionTitle(stringResource(R.string.premium_ads_section_title))
    val containerColor = MaterialTheme.colorScheme.surfaceContainerLow
    Card(
        modifier = Modifier.fillMaxWidth(),
        shape = AnpContainerDefaults.containerShape(),
        colors = CardDefaults.cardColors(containerColor = containerColor),
        border = AnpContainerDefaults.borderStroke(containerColor),
    ) {
        Column(
            modifier = Modifier.padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            val duration = adRewardDuration(offer.minutesPerAd)
            Text(
                text = pluralStringResource(duration.res, duration.count, duration.count),
                style = MaterialTheme.typography.titleMedium,
            )
            PremiumVehicleBenefit()
            HorizontalDivider()
            Text(
                text = stringResource(R.string.premium_ads_left_today, offer.remainingToday, offer.dailyLimit),
                style = MaterialTheme.typography.bodyMedium,
            )
            offer.earnedUntil?.let { until ->
                Text(
                    text = stringResource(R.string.premium_ads_earned_until, adRewardDateTime(until, locale)),
                    style = MaterialTheme.typography.bodyMedium,
                )
            }
            AdRewardStatusLine(state, offer, locale)
            Button(
                onClick = onWatch,
                enabled = state.canWatch,
                modifier = Modifier.fillMaxWidth(),
            ) {
                Text(stringResource(R.string.premium_ads_watch))
            }
            if (state.privacyOptionsRequired) {
                OutlinedButton(
                    onClick = onPrivacyOptions,
                    enabled = !state.busy,
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Text(stringResource(R.string.premium_ads_privacy_options))
                }
            }
            Text(
                text = stringResource(R.string.premium_ads_privacy_note),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

@Composable
private fun AdRewardStatusLine(state: AdRewardUiState, offer: AdRewardOffer, locale: Locale) {
    Column(modifier = Modifier.liveRegionSemantics(), verticalArrangement = Arrangement.spacedBy(4.dp)) {
        when (state.phase) {
            AdRewardPhase.LOADING_AD, AdRewardPhase.CONFIRMING -> {
                LinearProgressIndicator(Modifier.fillMaxWidth())
                Text(
                    text = stringResource(
                        if (state.phase == AdRewardPhase.LOADING_AD) R.string.premium_ads_loading else R.string.premium_ads_confirming,
                    ),
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            AdRewardPhase.IDLE -> {
                val message = state.message
                if (message != null) {
                    val until = (message as? AdRewardMessage.Credited)?.earnedUntil
                    Text(
                        text = if (until != null) {
                            stringResource(adRewardMessageRes(message), adRewardDateTime(until, locale))
                        } else {
                            stringResource(adRewardMessageRes(message))
                        },
                        style = MaterialTheme.typography.bodyMedium,
                    )
                }
                adRewardBlockedRes(offer)?.let { blocked ->
                    val resets = offer.dayResetsAt
                    Text(
                        text = if (blocked == R.string.premium_ads_daily_limit && resets != null) {
                            stringResource(blocked, adRewardDateTime(resets, locale))
                        } else {
                            stringResource(blocked)
                        },
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
        }
    }
}
