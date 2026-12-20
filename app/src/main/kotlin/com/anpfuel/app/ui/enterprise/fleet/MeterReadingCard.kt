package com.anpfuel.app.ui.enterprise.fleet

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.text.KeyboardOptions
import com.anpfuel.app.ui.designsystem.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import com.anpfuel.app.ui.designsystem.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.enterprise.attachment.canSendRecord
import com.anpfuel.app.ui.enterprise.reasonText
import com.anpfuel.app.ui.enterprise.statusText
import com.anpfuel.application.enterprise.fleet.MeterReadingViewState
import com.anpfuel.domain.enterprise.fleet.ReferenceAsset
import com.anpfuel.domain.enterprise.fleet.ReferenceMeterKind
import com.anpfuel.domain.enterprise.meter.MeterKind
import com.anpfuel.domain.enterprise.meter.MeterReadingHints
import com.anpfuel.domain.enterprise.meter.MeterReadingView
import com.anpfuel.domain.enterprise.sync.EnterpriseSyncStatus
import java.math.BigDecimal
import java.math.RoundingMode

private const val SHOWN_READINGS = 5

/** The reading form of one vehicle and what this device already kept for it (B-BR-EMP-643). */
@Composable
internal fun MeterReadingCard(state: MeterReadingViewState, asset: ReferenceAsset, reviewWarning: Boolean, connected: Boolean,
    onSave: (meterId: String, raw: String) -> Unit, onSend: () -> Unit) {
    val offersNew = state.context?.offersNewWork == true && asset.meters.isNotEmpty()
    val readings = state.readings.filter { it.fact.assetId == asset.id }
    if (!offersNew && readings.isEmpty()) return
    AssetCard(Modifier.testTag("enterprise-reading-card")) {
        Text(stringResource(R.string.enterprise_readings_title), style = MaterialTheme.typography.titleMedium, modifier = Modifier.semantics { heading() })
        if (state.error != null) { Notice(stringResource(R.string.enterprise_readings_unavailable), Modifier.testTag("enterprise-reading-error")); return@AssetCard }
        if (offersNew) {
            var meterId by remember(asset.id) { mutableStateOf(asset.meters.first().id) }
            var raw by remember(asset.id) { mutableStateOf("") }
            // A durable save empties the field; a refusal keeps what was typed.
            LaunchedEffect(state.lastSaved) { if (state.lastSaved != null) raw = "" }
            val meter = asset.meters.firstOrNull { it.id == meterId } ?: asset.meters.first()
            Text(stringResource(R.string.enterprise_readings_copy))
            if (asset.meters.size > 1) asset.meters.forEachIndexed { index, option ->
                Row(Modifier.fillMaxWidth().heightIn(min = 48.dp).selectable(option.id == meter.id, role = Role.RadioButton) { meterId = option.id }
                    .testTag("enterprise-reading-meter-$index"), verticalAlignment = Alignment.CenterVertically) {
                    RadioButton(selected = option.id == meter.id, onClick = null)
                    Text(stringResource(meterText(option.kind)), Modifier.padding(start = 8.dp))
                }
            }
            OutlinedTextField(value = raw, onValueChange = { raw = it }, label = { Text(stringResource(meterText(meter.kind))) }, singleLine = true,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal), modifier = Modifier.fillMaxWidth().testTag("enterprise-reading-value"))
            if (MeterReadingHints.belowLast(readings, meter.id, meter.segmentId, MeterKind.parse(meter.kind.name), raw))
                Notice(stringResource(R.string.enterprise_readings_below), Modifier.testTag("enterprise-reading-below"))
            if (reviewWarning) Text(stringResource(R.string.enterprise_assets_warning_title), style = MaterialTheme.typography.bodySmall)
            // Each result belongs to this vehicle: a refusal keeps its typed value, a save has its own row below.
            val message = when {
                state.saveFailed && raw.isNotBlank() -> R.string.enterprise_expenses_save_failed
                state.invalid && raw.isNotBlank() -> R.string.enterprise_readings_invalid
                state.sendFailed -> R.string.enterprise_expenses_send_failed
                raw.isBlank() && readings.any { it.fact.operationId == state.lastSaved } -> R.string.enterprise_readings_saved
                else -> null
            }
            message?.let { Notice(stringResource(it), Modifier.testTag("enterprise-reading-feedback")) }
            if (state.busy) CircularProgressIndicator()
            Button(onClick = { onSave(meter.id, raw) }, enabled = state.loaded && !state.busy && raw.isNotBlank(),
                modifier = Modifier.fillMaxWidth().heightIn(min = 56.dp).testTag("enterprise-reading-save")) { Text(stringResource(R.string.enterprise_readings_save)) }
        }
        if (readings.isNotEmpty()) {
            Text(stringResource(R.string.enterprise_readings_recent), style = MaterialTheme.typography.titleSmall, modifier = Modifier.semantics { heading() })
            readings.take(SHOWN_READINGS).forEach { ReadingRow(it) }
            if (readings.any { canSendRecord(it.sync, emptyList()) }) OutlinedButton(onClick = onSend, enabled = connected && !state.busy,
                modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag("enterprise-reading-send")) { Text(stringResource(R.string.enterprise_expenses_send_now)) }
        }
    }
}

@Composable
private fun ReadingRow(view: MeterReadingView) {
    val value = view.fact.value
    HorizontalDivider()
    Column(Modifier.fillMaxWidth().semantics(mergeDescendants = true) {}.testTag("enterprise-reading-row-${view.fact.readingId}")) {
        Text(if (value.kind == MeterKind.ODOMETER) stringResource(R.string.enterprise_trips_reading_km, plain(BigDecimal.valueOf(value.units, 3)))
            else stringResource(R.string.enterprise_trips_reading_hours, plain(BigDecimal.valueOf(value.units).divide(BigDecimal.valueOf(3600), 2, RoundingMode.DOWN))),
            style = MaterialTheme.typography.titleMedium)
        Text(formatted(view.fact.declared.occurredAt))
        Text(stringResource(R.string.enterprise_fuelings_record_status, stringResource(statusText(view.sync))))
        view.code?.takeIf { view.sync == EnterpriseSyncStatus.NEEDS_REVIEW || view.sync == EnterpriseSyncStatus.REJECTED }
            ?.let { Text(stringResource(R.string.enterprise_expenses_reason, stringResource(reasonText(it)))) }
    }
}

private fun plain(value: BigDecimal): String = value.stripTrailingZeros().toPlainString().replace('.', ',')
private fun meterText(kind: ReferenceMeterKind): Int =
    if (kind == ReferenceMeterKind.ODOMETER) R.string.enterprise_fuelings_meter_odometer else R.string.enterprise_fuelings_meter_hours
