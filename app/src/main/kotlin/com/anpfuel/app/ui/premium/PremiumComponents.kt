package com.anpfuel.app.ui.premium

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.outlined.Person
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.accessibility.liveRegionSemantics
import com.anpfuel.app.ui.components.SkeletonLine
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.app.ui.theme.LocalAnpDarkTheme
import com.anpfuel.app.ui.theme.PremiumColors
import androidx.compose.ui.graphics.Color
import com.anpfuel.domain.premium.PremiumState
import com.anpfuel.domain.premium.PremiumStatus
import com.anpfuel.domain.premium.adEarnedUntil
import com.anpfuel.domain.premium.onlyAdEarned

@Composable
internal fun PremiumSignedOutCard(onSignIn: () -> Unit, modifier: Modifier = Modifier) {
    val palette = PremiumColors.current()
    val containerColor = MaterialTheme.colorScheme.surfaceContainerLow
    Card(
        modifier = modifier.fillMaxWidth(),
        shape = AnpContainerDefaults.containerShape(),
        colors = CardDefaults.cardColors(containerColor = containerColor),
        border = AnpContainerDefaults.borderStroke(containerColor),
    ) {
        Column(
            modifier = Modifier.padding(24.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Icon(
                painter = painterResource(R.drawable.ic_premium_crown),
                contentDescription = null,
                tint = palette.accent,
                modifier = Modifier.size(32.dp),
            )
            Text(
                text = stringResource(R.string.premium_signed_out_title),
                style = MaterialTheme.typography.titleLarge,
                modifier = Modifier.semantics { heading() },
            )
            PremiumVehicleBenefit()
            Text(
                text = stringResource(R.string.premium_signed_out_message),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Button(onClick = onSignIn, modifier = Modifier.fillMaxWidth()) {
                Text(stringResource(R.string.profile_action_sign_in))
            }
        }
    }
}

@Composable
internal fun PremiumStatusSkeletonCard(modifier: Modifier = Modifier) {
    val palette = PremiumColors.current()
    val containerColor = MaterialTheme.colorScheme.surfaceContainerLow
    Card(
        modifier = modifier.fillMaxWidth(),
        shape = AnpContainerDefaults.containerShape(),
        colors = CardDefaults.cardColors(containerColor = containerColor),
        border = AnpContainerDefaults.borderStroke(containerColor),
    ) {
        Row(
            modifier = Modifier.padding(16.dp),
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Icon(
                painter = painterResource(R.drawable.ic_premium_crown),
                contentDescription = null,
                tint = palette.accent,
                modifier = Modifier.size(24.dp),
            )
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                SkeletonLine(width = 150.dp, height = 20.dp)
                Text(
                    text = stringResource(R.string.premium_valid_until, "—"),
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Text(
                    text = stringResource(R.string.premium_retained),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}

@Composable
internal fun PremiumCapabilitiesSkeletonCard(modifier: Modifier = Modifier) {
    val containerColor = MaterialTheme.colorScheme.surfaceContainerLow
    Card(
        modifier = modifier.fillMaxWidth(),
        shape = AnpContainerDefaults.containerShape(),
        colors = CardDefaults.cardColors(containerColor = containerColor),
        border = AnpContainerDefaults.borderStroke(containerColor),
    ) {
        Column(
            modifier = Modifier.padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            repeat(premiumBenefitLabels.size) { index ->
                Row(
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Icon(
                        imageVector = Icons.Default.Check,
                        contentDescription = null,
                        tint = MaterialTheme.colorScheme.outlineVariant,
                    )
                    SkeletonLine(
                        width = if (index % 2 == 0) 190.dp else 150.dp,
                        height = 16.dp,
                    )
                }
            }
        }
    }
}

@Composable
internal fun PremiumNoticeCard(
    notice: PremiumNotice,
    onRetry: (() -> Unit)?,
    onSignIn: () -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
    onRetryVerification: (() -> Unit)? = null,
    onRestore: (() -> Unit)? = null,
) {
    val containerColor = MaterialTheme.colorScheme.surfaceContainerLow
    val (action, actionLabel) = when (notice) {
        PremiumNotice.DENIED -> onSignIn to R.string.profile_action_sign_in
        PremiumNotice.OFFLINE,
        PremiumNotice.ERROR,
        PremiumNotice.STORE_FAILED,
        -> onRetry to R.string.action_retry
        PremiumNotice.PURCHASE_RETRY -> onRetryVerification to R.string.action_retry
        PremiumNotice.PURCHASE_ALREADY_OWNED -> onRestore to R.string.premium_restore
        PremiumNotice.RESTORE_RETRY -> onRestore to R.string.action_retry
        else -> null to R.string.action_retry
    }
    Card(
        modifier = modifier.fillMaxWidth(),
        shape = AnpContainerDefaults.containerShape(),
        colors = CardDefaults.cardColors(containerColor = containerColor),
        border = AnpContainerDefaults.borderStroke(containerColor),
    ) {
        Column(
            modifier = Modifier.padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text(
                text = stringResource(premiumNoticeMessageRes(notice)),
                modifier = Modifier.liveRegionSemantics(),
                style = MaterialTheme.typography.bodyMedium,
                color = if (premiumNoticeIsError(notice)) {
                    MaterialTheme.colorScheme.error
                } else {
                    MaterialTheme.colorScheme.onSurface
                },
            )
            if (action != null) {
                Button(onClick = action, modifier = Modifier.fillMaxWidth()) {
                    Text(stringResource(actionLabel))
                }
            }
            OutlinedButton(onClick = onDismiss, modifier = Modifier.fillMaxWidth()) {
                Text(stringResource(R.string.action_dismiss))
            }
        }
    }
}


@Composable
internal fun PremiumSectionTitle(title: String) {
    Text(
        text = title,
        style = MaterialTheme.typography.titleSmall,
        color = MaterialTheme.colorScheme.primary,
        modifier = Modifier.semantics { heading() },
    )
}

@Composable
internal fun PremiumStatusCard(status: PremiumStatus?, modifier: Modifier = Modifier) {
    val isDark = LocalAnpDarkTheme.current
    val isInactive = status == null || status.state == PremiumState.NONE
    val containerColor = MaterialTheme.colorScheme.surfaceContainerLow
    val avatarBg = if (isDark) Color(0xFF2B2E30) else Color(0xFFE7E5E6)
    val avatarIconTint = if (isDark) Color(0xFFD4D7D5) else Color(0xFF434544)
    Card(
        modifier = modifier.fillMaxWidth(),
        shape = AnpContainerDefaults.containerShape(),
        colors = CardDefaults.cardColors(containerColor = containerColor),
        border = AnpContainerDefaults.borderStroke(containerColor),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 16.dp, vertical = 12.dp),
            horizontalArrangement = Arrangement.spacedBy(12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(
                modifier = Modifier
                    .size(40.dp)
                    .background(avatarBg, CircleShape),
                contentAlignment = Alignment.Center,
            ) {
                if (isInactive) {
                    Icon(
                        imageVector = Icons.Outlined.Person,
                        contentDescription = null,
                        tint = avatarIconTint,
                        modifier = Modifier.size(22.dp),
                    )
                } else {
                    Image(
                        painter = painterResource(R.drawable.ic_premium_crown_3d),
                        contentDescription = null,
                        modifier = Modifier.size(26.dp),
                    )
                }
            }
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = stringResource(premiumStateLabelRes(status?.state)),
                    style = MaterialTheme.typography.titleMedium,
                )
                val locale = LocalConfiguration.current.locales[0]
                // Ad-only access shows its own line with the time, not a second date.
                val date = if (
                    status != null && !status.onlyAdEarned && premiumShowsAccessUntil(status.state, status.validUntil)
                ) {
                    premiumAccessDate(status.validUntil, locale)
                } else null
                if (date != null) {
                    Text(
                        text = stringResource(R.string.premium_valid_until, date),
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                status?.adEarnedUntil?.let { until ->
                    Text(
                        text = stringResource(R.string.premium_ads_earned_until, adRewardDateTime(until, locale)),
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                if (status != null && status.state != PremiumState.ACTIVE && status.retainedDataAccess) {
                    Text(
                        text = stringResource(R.string.premium_retained),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
        }
    }
}
