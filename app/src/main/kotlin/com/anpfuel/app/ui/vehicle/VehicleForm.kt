package com.anpfuel.app.ui.vehicle

import android.graphics.Bitmap
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Close
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedCard
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.FilterChip
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.data.local.media.BoundedPhotoBitmap
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import com.anpfuel.app.ui.components.ActionCardButton
import com.anpfuel.app.ui.components.ActionCardStyle
import com.anpfuel.app.ui.components.FuelProductSelectorButton
import com.anpfuel.app.ui.components.FuelProductSelectorDialog
import com.anpfuel.app.ui.components.SkeletonLine
import com.anpfuel.app.mapper.PropulsionI18n
import com.anpfuel.domain.charging.ChargingConnector
import com.anpfuel.domain.valueobject.Cnpj
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.Propulsion
import com.anpfuel.domain.valueobject.VehiclePriceSourceMode
import java.util.Locale

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun VehicleForm(
    form: VehicleFormState,
    stationOptions: List<VehicleStationOptionUiModel>,
    isLoadingStations: Boolean,
    isSaving: Boolean,
    showNotificationPermissionHint: Boolean = false,
    locale: Locale,
    onDisplayNameChanged: (String) -> Unit,
    onTankCapacityChanged: (String) -> Unit,
    onFuelProductSelected: (FuelProduct) -> Unit,
    onPropulsionSelected: (Propulsion) -> Unit,
    onBatteryCapacityChanged: (String) -> Unit,
    onChargeConnectorSelected: (ChargingConnector?) -> Unit,
    onPriceSourceModeSelected: (VehiclePriceSourceMode) -> Unit,
    onStationSelected: (Cnpj) -> Unit,
    onPriceDropAlertChanged: (Boolean) -> Unit,
    existingPhotoPath: String?,
    onPickPhoto: () -> Unit,
    onRemovePhoto: () -> Unit,
    onSave: () -> Unit,
    onCancel: () -> Unit,
    modifier: Modifier = Modifier,
    consumptionActions: ConsumptionActions = ConsumptionActions(),
) {
    val isBev = form.propulsion == Propulsion.BEV
    val isElectric = isBev || form.propulsion == Propulsion.PHEV
    Column(
        modifier = modifier
            .fillMaxWidth()
            .verticalScroll(rememberScrollState())
            .padding(vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        OutlinedTextField(
            value = form.displayName,
            onValueChange = onDisplayNameChanged,
            modifier = Modifier.fillMaxWidth(),
            label = { Text(text = stringResource(R.string.vehicle_name_hint)) },
            singleLine = true,
            isError = form.validationErrorKey == VehicleFormValidationError.NAME_REQUIRED,
            supportingText = if (form.validationErrorKey == VehicleFormValidationError.NAME_REQUIRED) {
                { Text(text = stringResource(R.string.vehicle_validation_name_required)) }
            } else {
                null
            },
        )

        Text(
            text = stringResource(R.string.vehicle_propulsion_label),
            style = MaterialTheme.typography.titleSmall,
            color = MaterialTheme.colorScheme.onSurface,
        )
        FlowRow(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Propulsion.entries.forEach { propulsion ->
                FilterChip(
                    selected = form.propulsion == propulsion,
                    onClick = { onPropulsionSelected(propulsion) },
                    label = { Text(text = stringResource(PropulsionI18n.toStringRes(propulsion))) },
                )
            }
        }

        if (!isBev) {
            OutlinedTextField(
                value = form.tankCapacityInput,
                onValueChange = onTankCapacityChanged,
                modifier = Modifier.fillMaxWidth(),
                label = { Text(text = stringResource(R.string.vehicle_tank_capacity_hint)) },
                singleLine = true,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
                isError = form.validationErrorKey == VehicleFormValidationError.TANK_CAPACITY_INVALID,
                supportingText = if (form.validationErrorKey == VehicleFormValidationError.TANK_CAPACITY_INVALID) {
                    { Text(text = stringResource(R.string.vehicle_validation_tank_capacity)) }
                } else {
                    null
                },
            )
        }

        if (isElectric) {
            OutlinedTextField(
                value = form.batteryCapacityInput,
                onValueChange = onBatteryCapacityChanged,
                modifier = Modifier.fillMaxWidth(),
                label = { Text(text = stringResource(R.string.vehicle_battery_capacity_hint)) },
                singleLine = true,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
                isError = form.validationErrorKey == VehicleFormValidationError.BATTERY_CAPACITY_INVALID,
                supportingText = if (form.validationErrorKey == VehicleFormValidationError.BATTERY_CAPACITY_INVALID) {
                    { Text(text = stringResource(R.string.vehicle_validation_battery_capacity)) }
                } else {
                    null
                },
            )
            Text(
                text = stringResource(R.string.vehicle_charge_connector_label),
                style = MaterialTheme.typography.titleSmall,
                color = MaterialTheme.colorScheme.onSurface,
            )
            FlowRow(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                ChargingConnector.entries.forEach { connector ->
                    FilterChip(
                        selected = form.chargeConnector == connector,
                        onClick = {
                            onChargeConnectorSelected(if (form.chargeConnector == connector) null else connector)
                        },
                        label = { Text(text = connector.name) },
                    )
                }
            }
        }

        VehicleFormPhotoSection(
            existingPhotoPath = existingPhotoPath,
            pendingPhotoBytes = form.pendingPhotoBytes,
            onPickPhoto = onPickPhoto,
            onRemovePhoto = onRemovePhoto,
        )

        var fuelPickerOpen by rememberSaveable { mutableStateOf(false) }
        if (!isBev) {
            Text(
                text = stringResource(R.string.vehicle_fuel_product_label),
                style = MaterialTheme.typography.titleSmall,
                color = MaterialTheme.colorScheme.onSurface,
            )
            FuelProductSelectorButton(
                selected = form.fuelProduct,
                onClick = { fuelPickerOpen = true },
                modifier = Modifier.fillMaxWidth(),
            )
        }
        if (!isBev && fuelPickerOpen) {
            FuelProductSelectorDialog(
                selected = form.fuelProduct,
                onSelect = { product ->
                    fuelPickerOpen = false
                    onFuelProductSelected(product)
                },
                onDismiss = { fuelPickerOpen = false },
            )
        }

        ConsumptionSection(form = form, locale = locale, actions = consumptionActions)

        if (!isBev) {
            Text(
                text = stringResource(R.string.vehicle_price_source_label),
                style = MaterialTheme.typography.titleSmall,
                color = MaterialTheme.colorScheme.onSurface,
            )
            FlowRow(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                FilterChip(
                    selected = form.priceSourceMode == VehiclePriceSourceMode.CHEAPEST_STATION,
                    onClick = { onPriceSourceModeSelected(VehiclePriceSourceMode.CHEAPEST_STATION) },
                    label = { Text(text = stringResource(R.string.vehicle_price_source_cheapest)) },
                )
                FilterChip(
                    selected = form.priceSourceMode == VehiclePriceSourceMode.SPECIFIC_STATION,
                    onClick = { onPriceSourceModeSelected(VehiclePriceSourceMode.SPECIFIC_STATION) },
                    label = { Text(text = stringResource(R.string.vehicle_price_source_specific)) },
                )
            }
        }

        if (!isBev && form.priceSourceMode == VehiclePriceSourceMode.SPECIFIC_STATION) {
            Text(
                text = stringResource(R.string.vehicle_select_station),
                style = MaterialTheme.typography.titleSmall,
                color = MaterialTheme.colorScheme.onSurface,
            )
            when {
                isLoadingStations -> {
                    SkeletonLine()
                }
                stationOptions.isEmpty() -> {
                    Text(
                        text = stringResource(R.string.stations_empty),
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                else -> {
                    Column(
                        modifier = Modifier.fillMaxWidth(),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        stationOptions.forEach { station ->
                            VehicleStationOptionRow(
                                label = stringResource(
                                    R.string.vehicle_station_option_format,
                                    station.displayName,
                                    station.priceFormatted,
                                ),
                                selected = form.selectedStationCnpj == station.cnpj,
                                onClick = { onStationSelected(station.cnpj) },
                            )
                        }
                    }
                }
            }
            if (form.validationErrorKey == VehicleFormValidationError.STATION_REQUIRED) {
                Text(
                    text = stringResource(R.string.vehicle_validation_station_required),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.error,
                )
            }
        }

        if (!isBev) {
            OutlinedCard(
                modifier = Modifier.fillMaxWidth(),
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 16.dp, vertical = 12.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Column(
                        modifier = Modifier.weight(1f),
                        verticalArrangement = Arrangement.spacedBy(2.dp),
                    ) {
                        Text(
                            text = stringResource(R.string.vehicle_price_drop_alert_label),
                            style = MaterialTheme.typography.bodyLarge,
                            color = MaterialTheme.colorScheme.onSurface,
                        )
                        Text(
                            text = stringResource(R.string.vehicle_price_drop_alert_description),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    Switch(
                        checked = form.priceDropAlertEnabled,
                        onCheckedChange = onPriceDropAlertChanged,
                    )
                }
            }
        }
        if (showNotificationPermissionHint) {
            Text(
                text = stringResource(R.string.notification_permission_denied_hint),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.error,
            )
        }

        ActionCardButton(
            label = stringResource(R.string.vehicle_save),
            icon = Icons.Default.Check,
            onClick = onSave,
            style = ActionCardStyle.Primary,
            enabled = !isSaving,
        )

        ActionCardButton(
            label = stringResource(R.string.action_cancel),
            icon = Icons.Default.Close,
            onClick = onCancel,
            style = ActionCardStyle.Destructive,
            enabled = !isSaving,
        )
    }
}

@Composable
private fun VehicleFormPhotoSection(
    existingPhotoPath: String?,
    pendingPhotoBytes: ByteArray?,
    onPickPhoto: () -> Unit,
    onRemovePhoto: () -> Unit,
) {
    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text(
            text = stringResource(R.string.vehicle_photo_label),
            style = MaterialTheme.typography.titleSmall,
            color = MaterialTheme.colorScheme.onSurface,
        )
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (pendingPhotoBytes != null) {
                VehiclePendingPhotoPreview(
                    bytes = pendingPhotoBytes,
                    size = 96.dp,
                )
            } else {
                VehiclePhotoThumbnail(
                    photoPath = existingPhotoPath,
                    size = 96.dp,
                )
            }
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                OutlinedButton(onClick = onPickPhoto) {
                    Text(
                        text = stringResource(
                            if (pendingPhotoBytes != null || existingPhotoPath != null) {
                                R.string.vehicle_change_photo
                            } else {
                                R.string.vehicle_add_photo
                            },
                        ),
                    )
                }
                if (pendingPhotoBytes != null || existingPhotoPath != null) {
                    TextButton(onClick = onRemovePhoto) {
                        Text(text = stringResource(R.string.vehicle_remove_photo))
                    }
                }
            }
        }
    }
}

@Composable
private fun VehiclePendingPhotoPreview(
    bytes: ByteArray,
    size: Dp,
    modifier: Modifier = Modifier,
) {
    var bitmap by remember(bytes) {
        mutableStateOf<Bitmap?>(null)
    }
    LaunchedEffect(bytes) {
        bitmap = withContext(Dispatchers.IO) {
            runCatching {
                BoundedPhotoBitmap.decode(bytes, 512)
            }.getOrNull()
        }
    }
    val current = bitmap
    if (current != null) {
        Image(
            bitmap = current.asImageBitmap(),
            contentDescription = stringResource(R.string.vehicle_photo_content),
            contentScale = ContentScale.Crop,
            modifier = modifier
                .size(size)
                .clip(RoundedCornerShape(12.dp)),
        )
    } else {
        VehiclePhotoThumbnail(
            photoPath = null,
            size = size,
            modifier = modifier,
        )
    }
}

@Composable
private fun VehicleStationOptionRow(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Surface(
        onClick = onClick,
        modifier = modifier.fillMaxWidth(),
        shape = MaterialTheme.shapes.medium,
        color = if (selected) {
            MaterialTheme.colorScheme.primaryContainer
        } else {
            MaterialTheme.colorScheme.surface
        },
        border = BorderStroke(
            width = if (selected) 2.dp else 1.dp,
            color = if (selected) {
                MaterialTheme.colorScheme.primary
            } else {
                MaterialTheme.colorScheme.outlineVariant
            },
        ),
    ) {
        Text(
            text = label,
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 12.dp),
            style = MaterialTheme.typography.bodyMedium,
            color = if (selected) {
                MaterialTheme.colorScheme.onPrimaryContainer
            } else {
                MaterialTheme.colorScheme.onSurface
            },
            textAlign = TextAlign.Start,
        )
    }
}
