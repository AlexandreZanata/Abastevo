package com.anpfuel.app.ui.home

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.accessibility.headingSemantics
import com.anpfuel.app.ui.model.TankFillCostEstimateUiModel
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.domain.vehicleeconomy.OfficialModel
import com.anpfuel.domain.vehicleeconomy.OwnCarParity
import com.anpfuel.domain.vehicleeconomy.OwnCarParityRule
import com.anpfuel.domain.vehicleeconomy.OwnCarVerdict
import com.anpfuel.domain.vehicleeconomy.ParityPrices
import java.math.BigDecimal
import java.text.NumberFormat
import java.util.Locale

internal data class OwnCarParityUiModel(
    val vehicleName: String,
    val parity: OwnCarParity,
    /** The Inmetro version behind the numbers; null when the person typed them. */
    val official: OfficialModel?,
) {
    companion object {
        /**
         * The selected car answers, or no car does. Only when none runs on the
         * displayed fuel does the first garage car with both consumptions stand
         * in: a flex car may be registered with the other fuel.
         */
        fun from(
            prices: ParityPrices?,
            active: TankFillCostEstimateUiModel?,
            garage: List<TankFillCostEstimateUiModel>,
        ): OwnCarParityUiModel? {
            prices ?: return null
            val vehicle = active ?: garage.firstOrNull { it.consumption?.comparesEthanol == true } ?: return null
            val parity = OwnCarParityRule.evaluate(prices, vehicle.consumption) ?: return null
            return OwnCarParityUiModel(vehicle.displayName, parity, vehicle.consumption?.official)
        }
    }
}

internal fun formatParityPercent(tenths: Int, locale: Locale): String = NumberFormat.getPercentInstance(locale).apply {
    minimumFractionDigits = 1
    maximumFractionDigits = 1
}.format(BigDecimal.valueOf(tenths.toLong(), 3))

/** B-BR-ROAD-07: the answer for this car, the limits it comes from and whose numbers they are. */
@Composable
internal fun OwnCarParityCard(model: OwnCarParityUiModel) {
    val locale = LocalConfiguration.current.locales[0]
    val scheme = MaterialTheme.colorScheme
    Surface(
        modifier = Modifier.fillMaxWidth().testTag("own_car_parity"),
        color = scheme.surfaceContainerLow,
        border = AnpContainerDefaults.borderStroke(scheme.surfaceContainerLow),
        shape = AnpContainerDefaults.containerShape(),
    ) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Text(
                stringResource(R.string.own_parity_title, model.vehicleName),
                modifier = Modifier.headingSemantics(),
                style = MaterialTheme.typography.titleSmall,
            )
            Text(
                stringResource(
                    when (model.parity.verdict) {
                        OwnCarVerdict.ETHANOL -> R.string.own_parity_ethanol
                        OwnCarVerdict.GASOLINE -> R.string.own_parity_gasoline
                        OwnCarVerdict.EVEN -> R.string.own_parity_even
                        null -> R.string.own_parity_split
                    },
                ),
                style = MaterialTheme.typography.titleMedium,
                fontWeight = FontWeight.Bold,
            )
            Text(
                stringResource(R.string.own_parity_ratio, formatParityPercent(model.parity.ratioTenths, locale)),
                style = MaterialTheme.typography.bodyMedium,
            )
            model.parity.city?.let {
                Text(
                    stringResource(R.string.own_parity_city, formatParityPercent(it.thresholdTenths, locale)),
                    style = MaterialTheme.typography.bodyMedium,
                )
            }
            model.parity.highway?.let {
                Text(
                    stringResource(R.string.own_parity_highway, formatParityPercent(it.thresholdTenths, locale)),
                    style = MaterialTheme.typography.bodyMedium,
                )
            }
            Text(
                model.official?.let { stringResource(R.string.own_parity_basis_official, it.label, it.edition) }
                    ?: stringResource(R.string.own_parity_basis_typed),
                style = MaterialTheme.typography.bodySmall,
                color = scheme.onSurfaceVariant,
            )
        }
    }
}
