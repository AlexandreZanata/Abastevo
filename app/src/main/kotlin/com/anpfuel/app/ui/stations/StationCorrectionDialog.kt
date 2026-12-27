package com.anpfuel.app.ui.stations

import androidx.annotation.StringRes
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.LocalGasStation
import androidx.compose.material.icons.outlined.LocationOn
import androidx.compose.material.icons.outlined.Storefront
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CheckboxDefaults
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.RadioButton
import androidx.compose.material3.RadioButtonDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import com.anpfuel.app.R
import com.anpfuel.app.ui.accessibility.liveRegionSemantics
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.FormSheet
import com.anpfuel.app.ui.designsystem.SheetRow
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.application.portable.AuthApiResult
import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.data.remote.StationIntakeHttpClient
import com.anpfuel.domain.discovery.ServerStation
import dagger.hilt.android.lifecycle.HiltViewModel
import java.io.IOException
import java.util.UUID
import javax.inject.Inject
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONException
import org.json.JSONObject

private const val MAX_VALUE = 160

private enum class CorrectionField(
    val wire: String,
    @StringRes val label: Int,
    val icon: ImageVector,
    @StringRes val input: Int?,
) {
    Name("display_name", R.string.suggest_display, Icons.Outlined.LocalGasStation, R.string.station_correction_name_field),
    Address("address", R.string.station_correction_address, Icons.Outlined.LocationOn, R.string.station_correction_address_field),
    Closed("operating_status", R.string.station_correction_closed, Icons.Outlined.Storefront, null),
}

internal enum class CorrectionSubmission { Sent, SignIn, Failed }

@HiltViewModel
internal class StationCorrectionViewModel @Inject constructor(
    private val auth: AuthFlow,
    private val client: StationIntakeHttpClient,
) : ViewModel() {
    suspend fun submit(stationId: String, key: String, field: String, value: JSONObject): CorrectionSubmission =
        withContext(Dispatchers.IO) {
            try {
                val session = when (val result = auth.refreshSession()) {
                    is AuthApiResult.Ok -> result.value ?: return@withContext CorrectionSubmission.SignIn
                    is AuthApiResult.Err -> return@withContext CorrectionSubmission.Failed
                }
                client.submitCorrection(session.familyId, session.accessToken, stationId, key, field, value)
                CorrectionSubmission.Sent
            } catch (_: IOException) {
                CorrectionSubmission.Failed
            } catch (_: JSONException) {
                CorrectionSubmission.Failed
            }
        }
}

@Composable
internal fun StationCorrectionDialog(
    station: ServerStation,
    onDismiss: () -> Unit,
    onSignIn: () -> Unit,
    viewModel: StationCorrectionViewModel = hiltViewModel(),
) {
    StationCorrectionSheet(station, onDismiss, onSignIn, viewModel::submit)
}

/** "Suggest a correction": one thing to fix, the right value, one send at a time. */
@Composable
internal fun StationCorrectionSheet(
    station: ServerStation,
    onDismiss: () -> Unit,
    onSignIn: () -> Unit,
    submit: suspend (stationId: String, key: String, field: String, value: JSONObject) -> CorrectionSubmission,
) {
    var field by rememberSaveable(station.stationId) { mutableStateOf(CorrectionField.Name) }
    var value by rememberSaveable(station.stationId) { mutableStateOf("") }
    var closedConfirmed by rememberSaveable(station.stationId) { mutableStateOf(false) }
    var key by rememberSaveable(station.stationId) { mutableStateOf(UUID.randomUUID().toString()) }
    var submitting by remember(station.stationId) { mutableStateOf(false) }
    var result by rememberSaveable(station.stationId) { mutableStateOf<CorrectionSubmission?>(null) }
    val scope = rememberCoroutineScope()
    val fields = if (station.municipalityCode != null && station.state != null) CorrectionField.entries
        else CorrectionField.entries.filterNot { it == CorrectionField.Address }
    val sent = result == CorrectionSubmission.Sent
    val ready = if (field == CorrectionField.Closed) closedConfirmed else value.trim().length in 1..MAX_VALUE

    fun send() {
        if (submitting || !ready) return
        val payload = when (field) {
            CorrectionField.Name -> JSONObject().put("value", value.trim())
            CorrectionField.Address -> JSONObject().put("street", value.trim())
                .put("municipality_code", station.municipalityCode).put("state", station.state)
            CorrectionField.Closed -> JSONObject().put("status", "permanently_closed")
        }
        submitting = true
        scope.launch {
            try {
                result = submit(station.stationId, key, field.wire, payload)
                if (result == CorrectionSubmission.SignIn) onSignIn()
            } finally {
                submitting = false
            }
        }
    }

    FormSheet(
        title = stringResource(R.string.station_correction_title),
        onDismiss = onDismiss,
        dismissible = !submitting,
        footer = {
            if (sent) {
                Button(onClick = onDismiss, modifier = Modifier.fillMaxWidth()) {
                    Text(stringResource(R.string.feed_close))
                }
            } else {
                if (submitting) LinearProgressIndicator(Modifier.fillMaxWidth())
                Button(
                    onClick = ::send,
                    enabled = !submitting && ready,
                    modifier = Modifier.fillMaxWidth().testTag("correction-send"),
                ) { Text(stringResource(R.string.suggest_submit)) }
            }
        },
    ) {
        if (sent) {
            Text(
                stringResource(R.string.station_correction_sent),
                modifier = Modifier.padding(vertical = AbastevoSpacing.lg).liveRegionSemantics(),
                style = MaterialTheme.typography.bodyLarge,
            )
            return@FormSheet
        }
        Text(
            stringResource(R.string.station_correction_review),
            modifier = Modifier.padding(bottom = AbastevoSpacing.sm),
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        Column(Modifier.selectableGroup()) {
            fields.forEach { option ->
                val chosen = field == option
                val colors = MaterialTheme.colorScheme
                SheetRow(
                    icon = option.icon,
                    label = stringResource(option.label),
                    tint = if (chosen) colors.secondary else colors.onSurface,
                    modifier = Modifier.selectable(selected = chosen, enabled = !submitting, role = Role.RadioButton) {
                        if (field != option) {
                            field = option
                            value = ""
                            closedConfirmed = false
                            key = UUID.randomUUID().toString()
                            result = null
                        }
                    },
                ) {
                    RadioButton(
                        selected = chosen,
                        onClick = null,
                        enabled = !submitting,
                        colors = RadioButtonDefaults.colors(selectedColor = colors.secondary),
                    )
                }
            }
        }
        val input = field.input
        if (input != null) {
            Text(
                stringResource(input),
                modifier = Modifier.padding(top = AbastevoSpacing.lg, bottom = AbastevoSpacing.sm),
                style = MaterialTheme.typography.titleSmall,
                fontWeight = FontWeight.Bold,
            )
            val tooLong = value.trim().length > MAX_VALUE
            OutlinedTextField(
                value = value,
                onValueChange = {
                    value = it
                    key = UUID.randomUUID().toString()
                    result = null
                },
                enabled = !submitting,
                singleLine = true,
                isError = tooLong,
                supportingText = if (tooLong) {
                    { Text("${value.trim().length}/$MAX_VALUE") }
                } else {
                    null
                },
                shape = MaterialTheme.shapes.small,
                keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Words, imeAction = ImeAction.Done),
                modifier = Modifier.fillMaxWidth().testTag("correction-value"),
            )
        } else {
            ClosedConfirmation(closedConfirmed, !submitting) { closedConfirmed = it }
        }
        if (result == CorrectionSubmission.Failed) {
            Text(
                stringResource(R.string.station_correction_failed),
                modifier = Modifier.padding(top = AbastevoSpacing.sm).liveRegionSemantics(),
                color = MaterialTheme.colorScheme.error,
            )
        }
    }
}

/** A closure removes a station from the map once reviewed, so it takes a second, explicit mark. */
@Composable
private fun ClosedConfirmation(checked: Boolean, enabled: Boolean, onChange: (Boolean) -> Unit) {
    Surface(
        color = MaterialTheme.colorScheme.secondaryContainer,
        shape = MaterialTheme.shapes.medium,
        modifier = Modifier.fillMaxWidth().padding(top = AbastevoSpacing.lg),
    ) {
        Row(
            Modifier
                .toggleable(value = checked, enabled = enabled, role = Role.Checkbox, onValueChange = onChange)
                .testTag("correction-closed-confirm")
                .heightIn(min = 56.dp)
                .padding(AbastevoSpacing.md),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
        ) {
            Checkbox(
                checked = checked,
                onCheckedChange = null,
                enabled = enabled,
                colors = CheckboxDefaults.colors(checkedColor = MaterialTheme.colorScheme.secondary),
            )
            Text(
                stringResource(R.string.station_correction_closed_confirm),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSecondaryContainer,
            )
        }
    }
}
