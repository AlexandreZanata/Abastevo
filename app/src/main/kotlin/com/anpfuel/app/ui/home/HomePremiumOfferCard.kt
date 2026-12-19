package com.anpfuel.app.ui.home

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.outlined.DirectionsCar
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.accessibility.headingSemantics
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.premium.PremiumTeaser
import com.anpfuel.app.ui.premium.premiumTeaserActionRes
import com.anpfuel.app.ui.premium.premiumTeaserLine
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.premium.StoreBillingPeriod

/** B-BR-STORE-15: the Premium benefit, Play's price and one way in. */
@Composable
internal fun HomePremiumOfferCard(offer: PremiumTeaser, onOpen: () -> Unit, onDismiss: () -> Unit) {
    val scheme = MaterialTheme.colorScheme
    Surface(
        modifier = Modifier.fillMaxWidth().testTag("home_premium_offer"),
        color = scheme.surfaceContainerLow,
        border = AnpContainerDefaults.borderStroke(scheme.surfaceContainerLow),
        shape = AnpContainerDefaults.containerShape(),
    ) {
        Column(
            modifier = Modifier.padding(start = 16.dp, top = 8.dp, end = 4.dp, bottom = 16.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Surface(shape = CircleShape, color = scheme.primary, modifier = Modifier.size(40.dp)) {
                    Box(contentAlignment = Alignment.Center) {
                        Icon(Icons.Outlined.DirectionsCar, contentDescription = null)
                    }
                }
                Text(
                    stringResource(R.string.home_premium_offer_title),
                    modifier = Modifier.weight(1f).headingSemantics(),
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.Bold,
                )
                IconButton(onClick = onDismiss, modifier = Modifier.testTag("home_premium_offer_dismiss")) {
                    Icon(
                        Icons.Default.Close,
                        contentDescription = stringResource(R.string.home_premium_offer_close),
                        tint = scheme.onSurfaceVariant,
                        modifier = Modifier.size(20.dp),
                    )
                }
            }
            Column(modifier = Modifier.padding(end = 12.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Text(
                    stringResource(R.string.home_premium_offer_body),
                    style = MaterialTheme.typography.bodyMedium,
                    color = scheme.onSurfaceVariant,
                )
                Text(
                    premiumTeaserLine(offer),
                    modifier = Modifier.testTag("home_premium_offer_price"),
                    style = MaterialTheme.typography.bodyMedium,
                    fontWeight = FontWeight.SemiBold,
                )
                Button(onClick = onOpen, modifier = Modifier.fillMaxWidth().testTag("home_premium_offer_open")) {
                    Text(
                        stringResource(premiumTeaserActionRes(offer)),
                        modifier = Modifier.fillMaxWidth(),
                        textAlign = TextAlign.Center,
                    )
                }
            }
        }
    }
}

@Preview(showBackground = true)
@Composable
private fun HomePremiumOfferPreview() {
    AnpFuelTheme(darkTheme = false, dynamicColor = false) {
        HomePremiumOfferCard(
            PremiumTeaser("R$ 9,90", StoreBillingPeriod(StoreBillingPeriod.PeriodUnit.MONTH, 1), freeMonth = true),
            onOpen = {},
            onDismiss = {},
        )
    }
}
