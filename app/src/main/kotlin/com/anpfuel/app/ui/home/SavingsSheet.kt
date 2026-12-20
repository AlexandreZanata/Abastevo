package com.anpfuel.app.ui.home

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.mapper.FuelProductI18n
import com.anpfuel.app.mapper.PriceFormatter
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.model.TankFillCostEstimateUiModel
import com.anpfuel.domain.rule.DetourSavings
import com.anpfuel.domain.rule.EthanolParityPosition
import com.anpfuel.domain.valueobject.PriceAmount
import java.math.BigDecimal
import java.util.Locale

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun SavingsSheet(
    savings: HomeSavingsUiModel,
    vehicles: List<TankFillCostEstimateUiModel>,
    dismiss: () -> Unit,
) {
    ModalBottomSheet(onDismissRequest = dismiss, sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)) {
        Column(
            Modifier.fillMaxWidth().imePadding().verticalScroll(rememberScrollState()).padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text(stringResource(R.string.detour_title), style = MaterialTheme.typography.titleLarge)
            Text(stringResource(FuelProductI18n.toStringRes(savings.fuelProduct)), style = MaterialTheme.typography.titleMedium)
            Text(stringResource(R.string.home_savings_detail, savings.lowestFormatted, savings.averageFormatted))
            Text(stringResource(R.string.home_savings_source, savings.weekLabel), style = MaterialTheme.typography.bodySmall)
            val percent = savings.ethanolPercent
            val position = savings.ethanolPosition
            if (percent != null && position != null) {
                Text(stringResource(R.string.home_savings_ethanol_ratio, percent), style = MaterialTheme.typography.titleSmall)
                Text(
                    stringResource(
                        when (position) {
                            EthanolParityPosition.BELOW -> R.string.home_savings_ethanol_below
                            EthanolParityPosition.EVEN -> R.string.home_savings_ethanol_even
                            EthanolParityPosition.ABOVE -> R.string.home_savings_ethanol_above
                        },
                    ),
                    style = MaterialTheme.typography.bodySmall,
                )
            }
            Text(stringResource(R.string.detour_hint))
            var near by rememberSaveable { mutableStateOf(savings.averageInput) }
            var other by rememberSaveable { mutableStateOf(savings.lowestInput) }
            var litres by rememberSaveable { mutableStateOf(savings.litres.toString()) }
            var kmPerLitre by rememberSaveable { mutableStateOf("") }
            var extra by rememberSaveable { mutableStateOf("") }
            DetourField(R.string.detour_near, near) { near = it }
            DetourField(R.string.detour_other, other) { other = it }
            vehicles.filter { it.fuelProduct == savings.fuelProduct }.forEach { vehicle ->
                OutlinedButton(onClick = { litres = vehicle.tankCapacityLiters.toString() }, modifier = Modifier.fillMaxWidth()) {
                    Text(stringResource(R.string.home_savings_overline, vehicle.displayName, vehicle.tankCapacityLiters))
                }
            }
            DetourField(R.string.detour_volume, litres) { litres = it }
            DetourField(R.string.detour_consumption, kmPerLitre) { kmPerLitre = it }
            DetourField(R.string.detour_distance, extra) { extra = it }
            val result = DetourSavings.compare(near, other, litres, kmPerLitre, extra)
            if (result != null) {
                Text(
                    when {
                        result.net > 0 -> stringResource(R.string.detour_save, money(result.net))
                        result.net < 0 -> stringResource(R.string.detour_loss, money(-result.net))
                        else -> stringResource(R.string.detour_tie)
                    },
                    style = MaterialTheme.typography.titleMedium,
                    modifier = Modifier.testTag("detour_result"),
                )
                Text(stringResource(R.string.detour_cost, money(result.fuel)))
            } else {
                Text(stringResource(R.string.detour_missing), style = MaterialTheme.typography.bodySmall)
            }
            Button(onClick = dismiss, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.feed_close)) }
        }
    }
}

private fun money(cents: Long) =
    PriceFormatter.formatAmount(PriceAmount.of(BigDecimal.valueOf(cents, 2)), Locale.ROOT).orEmpty()

@Composable
private fun DetourField(label: Int, value: String, change: (String) -> Unit) {
    OutlinedTextField(
        value = value,
        onValueChange = change,
        modifier = Modifier.fillMaxWidth().testTag("detour_" + stringResource(label)),
        label = { Text(stringResource(label)) },
        singleLine = true,
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
    )
}
