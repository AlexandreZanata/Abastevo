package com.anpfuel.app.ui.premium

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowForward
import androidx.compose.material.icons.outlined.DirectionsCar
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.app.ui.theme.LocalAbastevoChromeColors
import com.anpfuel.app.ui.theme.PremiumColors
import com.anpfuel.domain.premium.StorePlan

/** Only adjacent plans with the same verified Play trial share a headline. */
@Composable
internal fun PremiumTrialCard(
    plans: List<StorePlan>,
    enabled: Boolean,
    onSubscribe: (StorePlan) -> Unit,
    guest: Boolean = false,
) {
    val chrome = LocalAbastevoChromeColors.current
    val gold = PremiumColors.palette(darkTheme = chrome.hero.luminance() < 0.5f).accent
    val typography = MaterialTheme.typography
    val singlePlan = plans.singleOrNull()
    Card(
        modifier = Modifier.fillMaxWidth(),
        shape = AnpContainerDefaults.containerShape(),
        colors = CardDefaults.cardColors(containerColor = chrome.hero, contentColor = chrome.content),
        border = AnpContainerDefaults.borderStroke(chrome.hero),
    ) {
        Column(
            modifier = Modifier.fillMaxWidth()
                .background(Brush.linearGradient(listOf(chrome.accent.copy(alpha = 0.12f), chrome.hero)))
                .padding(AbastevoSpacing.lg),
            verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
            ) {
                Icon(
                    painterResource(R.drawable.ic_premium_crown),
                    contentDescription = null,
                    tint = gold,
                    modifier = Modifier.size(24.dp),
                )
                Text(
                    text = if (singlePlan != null) planName(singlePlan) else stringResource(R.string.premium_section_title),
                    style = typography.titleMedium,
                    color = gold,
                )
            }
            Text(
                text = stringResource(R.string.premium_trial_title),
                style = typography.displaySmall,
                color = chrome.accent,
                modifier = Modifier.semantics { heading() },
            )
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
            ) {
                Icon(Icons.Outlined.DirectionsCar, contentDescription = null, modifier = Modifier.size(20.dp))
                Text(stringResource(R.string.premium_vehicle_benefit), style = typography.bodyLarge)
            }
            Text(stringResource(R.string.watch_title), style = typography.bodyLarge)
            Text(stringResource(R.string.garage_name), style = typography.bodyLarge)
            plans.forEach { plan ->
                HorizontalDivider(color = chrome.content.copy(alpha = 0.24f))
                Column(verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.xs)) {
                    if (singlePlan == null) {
                        Text(
                            text = planName(plan),
                            style = typography.titleMedium,
                            color = gold,
                            modifier = Modifier.semantics { heading() },
                        )
                    }
                    Text(
                        text = stringResource(R.string.premium_trial_renewal, planPrice(plan)),
                        style = typography.titleLarge,
                    )
                    Text(
                        text = stringResource(R.string.premium_trial_terms),
                        style = typography.bodyMedium,
                        color = chrome.contentMuted,
                    )
                }
                Button(
                    onClick = { onSubscribe(plan) },
                    enabled = enabled,
                    modifier = Modifier.fillMaxWidth(),
                    colors = ButtonDefaults.buttonColors(
                        containerColor = chrome.selected,
                        contentColor = chrome.onSelected,
                        disabledContainerColor = chrome.control,
                        disabledContentColor = chrome.contentMuted,
                    ),
                ) {
                    Text(
                        text = stringResource(if (guest) R.string.premium_guest_trial_start else R.string.premium_trial_start),
                        modifier = Modifier.weight(1f, fill = false).padding(end = AbastevoSpacing.sm),
                        textAlign = TextAlign.Center,
                    )
                    Icon(
                        Icons.AutoMirrored.Filled.ArrowForward,
                        contentDescription = null,
                        modifier = Modifier.size(20.dp),
                    )
                }
            }
        }
    }
}
