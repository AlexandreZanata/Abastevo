package com.anpfuel.app.ui.vehicle

import android.Manifest
import android.content.Context
import android.net.Uri
import android.os.Build
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import java.io.ByteArrayOutputStream
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Delete
import androidx.compose.material.icons.filled.DirectionsCar
import androidx.compose.material.icons.filled.EvStation
import androidx.compose.material.icons.filled.List
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FloatingActionButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.components.AnpTopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import com.anpfuel.data.local.media.VehiclePhotoStore
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.mapper.AppErrorMapper
import com.anpfuel.app.mapper.FuelProductI18n
import com.anpfuel.app.mapper.PropulsionI18n
import com.anpfuel.app.ui.components.EmptyState
import com.anpfuel.app.ui.components.ErrorState
import com.anpfuel.app.ui.components.SkeletonCard
import com.anpfuel.app.ui.components.SkeletonGroup
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.charging.ChargingConnector
import com.anpfuel.domain.model.Vehicle
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.Propulsion
import com.anpfuel.domain.valueobject.TankCapacity
import com.anpfuel.domain.valueobject.VehiclePriceSource
import com.anpfuel.domain.valueobject.VehiclePriceSourceMode

@Composable
fun VehicleScreen(
    onNavigateBack: () -> Unit,
    onOpenPremium: () -> Unit,
    onOpenEntries: (DomainId) -> Unit = {},
    onOpenCharging: (DomainId) -> Unit = {},
    onOpenDriverHub: () -> Unit = {},
    modifier: Modifier = Modifier,
    viewModel: VehicleViewModel = hiltViewModel(),
) {
    val uiState by viewModel.uiState.collectAsStateWithLifecycle()
    val locale = LocalConfiguration.current.locales[0]

    LaunchedEffect(Unit) {
        viewModel.load()
    }

    val notificationPermissionLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestPermission(),
    ) { granted ->
        if (granted) {
            viewModel.onNotificationPermissionGranted()
        } else {
            viewModel.onNotificationPermissionDenied()
        }
    }

    LaunchedEffect(viewModel) {
        viewModel.notificationPermissionRequest.collect {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                notificationPermissionLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
            }
        }
    }

    LaunchedEffect(Unit) {
        viewModel.refreshNotificationPermissionState()
    }

    VehicleContent(
        uiState = uiState,
        locale = locale,
        onNavigateBack = onNavigateBack,
        onAddVehicle = viewModel::startAddVehicle,
        onOpenEntries = onOpenEntries,
        onOpenCharging = onOpenCharging,
        onOpenDriverHub = onOpenDriverHub,
        onEditVehicle = { id -> viewModel.startEditVehicle(id, locale) },
        onRequestDeleteVehicle = viewModel::requestDeleteVehicle,
        onConfirmDeleteVehicle = viewModel::confirmDeleteVehicle,
        onDismissDeleteConfirm = viewModel::dismissDeleteConfirm,
        onDismissPremiumRequired = viewModel::dismissPremiumRequired,
        onOpenPremium = {
            viewModel.openPremiumForVehicle()
            onOpenPremium()
        },
        onDismissForm = viewModel::dismissForm,
        onDisplayNameChanged = viewModel::onDisplayNameChanged,
        onTankCapacityChanged = viewModel::onTankCapacityChanged,
        onFuelProductSelected = { product -> viewModel.onFuelProductSelected(product, locale) },
        onPropulsionSelected = viewModel::onPropulsionSelected,
        onBatteryCapacityChanged = viewModel::onBatteryCapacityChanged,
        onChargeConnectorSelected = viewModel::onChargeConnectorSelected,
        onPriceSourceModeSelected = { mode -> viewModel.onPriceSourceModeSelected(mode, locale) },
        onStationSelected = viewModel::onStationSelected,
        onPriceDropAlertChanged = viewModel::onPriceDropAlertChanged,
        onSaveVehicle = { viewModel.saveVehicle(locale) },
        onRetry = viewModel::load,
        onPhotoPicked = viewModel::onPhotoPicked,
        onPhotoPickFailed = viewModel::onPhotoPickFailed,
        onRemovePhoto = viewModel::onPhotoRemoved,
        modifier = modifier,
        consumptionActions = remember(viewModel, locale) {
            ConsumptionActions(
                onTyped = viewModel::onConsumptionTyped,
                onClear = viewModel::onConsumptionCleared,
                onOpenSearch = viewModel::openModelSearch,
                onCloseSearch = viewModel::closeModelSearch,
                onQueryChanged = viewModel::onModelQueryChanged,
                onPick = { viewModel.onModelPicked(it, locale) },
            )
        },
    )
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun VehicleContent(
    uiState: VehicleUiState,
    locale: java.util.Locale,
    onNavigateBack: () -> Unit,
    onOpenPremium: () -> Unit,
    onAddVehicle: () -> Unit,
    onOpenCharging: (DomainId) -> Unit,
    onOpenDriverHub: () -> Unit,
    onEditVehicle: (DomainId) -> Unit,
    onRequestDeleteVehicle: (DomainId) -> Unit,
    onOpenEntries: (DomainId) -> Unit,
    onConfirmDeleteVehicle: () -> Unit,
    onDismissDeleteConfirm: () -> Unit,
    onDismissPremiumRequired: () -> Unit,
    onDismissForm: () -> Unit,
    onDisplayNameChanged: (String) -> Unit,
    onTankCapacityChanged: (String) -> Unit,
    onFuelProductSelected: (FuelProduct) -> Unit,
    onPropulsionSelected: (Propulsion) -> Unit,
    onBatteryCapacityChanged: (String) -> Unit,
    onChargeConnectorSelected: (ChargingConnector?) -> Unit,
    onPriceSourceModeSelected: (VehiclePriceSourceMode) -> Unit,
    onStationSelected: (com.anpfuel.domain.valueobject.Cnpj) -> Unit,
    onPriceDropAlertChanged: (Boolean) -> Unit,
    onSaveVehicle: () -> Unit,
    onRetry: () -> Unit,
    onPhotoPicked: (ByteArray) -> Unit,
    onPhotoPickFailed: (Throwable) -> Unit,
    onRemovePhoto: () -> Unit,
    modifier: Modifier = Modifier,
    consumptionActions: ConsumptionActions = ConsumptionActions(),
) {
    uiState.modelSearch?.let { ModelSearchSheet(it, locale, consumptionActions) }
    val context = LocalContext.current
    val photoScope = rememberCoroutineScope()
    val photoPicker = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.PickVisualMedia(),
    ) { uri ->
        if (uri == null) return@rememberLauncherForActivityResult
        photoScope.launch(Dispatchers.IO) {
            runCatching { readCappedBytes(context, uri) }
                .onSuccess(onPhotoPicked)
                .onFailure { onPhotoPickFailed(it as? Exception ?: Exception(it)) }
        }
    }
    if (uiState.showDeleteConfirm || uiState.deleteBlockedByShift) {
        val blocked = uiState.deleteBlockedByShift
        val deleting = !blocked && uiState.vehicleToDelete == null
        AlertDialog(
            onDismissRequest = { if (!deleting) onDismissDeleteConfirm() },
            title = { Text(stringResource(if (blocked) R.string.vehicle_delete_shift_title else R.string.vehicle_delete)) },
            text = { Text(stringResource(if (blocked) R.string.vehicle_delete_shift_body else R.string.vehicle_delete_confirm)) },
            confirmButton = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    if (blocked) {
                        Button(
                            onClick = {
                                onDismissDeleteConfirm()
                                onOpenDriverHub()
                            },
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Text(stringResource(R.string.driver_hub_title))
                        }
                    } else {
                        Button(onClick = onConfirmDeleteVehicle, enabled = !deleting, modifier = Modifier.fillMaxWidth()) {
                            Text(stringResource(R.string.vehicle_delete))
                        }
                    }
                    OutlinedButton(onClick = onDismissDeleteConfirm, enabled = !deleting, modifier = Modifier.fillMaxWidth()) {
                        Text(stringResource(if (blocked) R.string.action_back else R.string.action_cancel))
                    }
                }
            },
        )
    }
    if (uiState.showPremiumRequired) {
        AlertDialog(
            onDismissRequest = onDismissPremiumRequired,
            title = { Text(text = stringResource(R.string.vehicle_premium_required_title)) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    Text(stringResource(R.string.vehicle_premium_extra_slots))
                    uiState.premiumTeaser?.let { teaser ->
                        Text(
                            com.anpfuel.app.ui.premium.premiumTeaserLine(teaser),
                            modifier = Modifier.testTag("vehicle_premium_price"),
                            fontWeight = androidx.compose.ui.text.font.FontWeight.SemiBold,
                        )
                    }
                }
            },
            confirmButton = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Button(onClick = onOpenPremium, modifier = Modifier.fillMaxWidth()) {
                        Text(stringResource(com.anpfuel.app.ui.premium.premiumTeaserActionRes(uiState.premiumTeaser)))
                    }
                    OutlinedButton(onClick = onDismissPremiumRequired, modifier = Modifier.fillMaxWidth()) {
                        Text(stringResource(R.string.action_cancel))
                    }
                }
            },
        )
    }

    val titleRes = if (uiState.showForm && uiState.editingVehicleId != null) {
        R.string.vehicle_edit
    } else if (uiState.showForm) {
        R.string.vehicle_add
    } else {
        R.string.vehicle_screen_title
    }

    AnpScaffold(
        modifier = modifier.fillMaxSize(),
        containerColor = MaterialTheme.colorScheme.background,
        topBar = {
            AnpTopAppBar(
                title = {
                    Text(
                        text = stringResource(titleRes),
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                },
                onNavigateUp = { if (uiState.showForm) onDismissForm() else onNavigateBack() },
            )
        },
        floatingActionButton = {
            if (uiState.vehicles.isNotEmpty() && !uiState.showForm && uiState.canAddVehicle && !uiState.isLoading) {
                FloatingActionButton(onClick = onAddVehicle) {
                    Icon(
                        imageVector = Icons.Default.Add,
                        contentDescription = stringResource(R.string.vehicle_add),
                    )
                }
            }
        },
    ) { innerPadding ->
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(innerPadding)
                .padding(horizontal = 16.dp, vertical = 8.dp),
        ) {
            androidx.compose.material3.OutlinedButton(
                onClick = onOpenDriverHub,
                modifier = Modifier.fillMaxWidth().padding(bottom = 8.dp),
            ) {
                Text(stringResource(R.string.driver_hub_title))
            }
            when {
                uiState.isLoading -> VehicleLoadingSkeleton()

                uiState.error != null && !uiState.showForm -> {
                    ErrorState(
                        message = stringResource(AppErrorMapper.toStringRes(uiState.error)),
                        modifier = Modifier.fillMaxWidth(),
                        onRetry = onRetry,
                    )
                }

                uiState.showForm -> {
                    VehicleForm(
                        form = uiState.form,
                        stationOptions = uiState.stationOptions,
                        isLoadingStations = uiState.isLoadingStations,
                        isSaving = uiState.isSaving,
                        showNotificationPermissionHint = uiState.showNotificationPermissionHint,
                        locale = locale,
                        existingPhotoPath = if (uiState.form.removeExistingPhoto) {
                            null
                        } else {
                            uiState.vehicles
                                .firstOrNull { it.id == uiState.editingVehicleId }
                                ?.photoPath
                        },
                        onDisplayNameChanged = onDisplayNameChanged,
                        onTankCapacityChanged = onTankCapacityChanged,
                        onFuelProductSelected = onFuelProductSelected,
                        onPropulsionSelected = onPropulsionSelected,
                        onBatteryCapacityChanged = onBatteryCapacityChanged,
                        onChargeConnectorSelected = onChargeConnectorSelected,
                        onPriceSourceModeSelected = onPriceSourceModeSelected,
                        onStationSelected = onStationSelected,
                        onPriceDropAlertChanged = onPriceDropAlertChanged,
                        onPickPhoto = {
                            photoPicker.launch(
                                PickVisualMediaRequest(
                                    ActivityResultContracts.PickVisualMedia.ImageOnly,
                                ),
                            )
                        },
                        onRemovePhoto = onRemovePhoto,
                        onSave = onSaveVehicle,
                        onCancel = onDismissForm,
                        consumptionActions = consumptionActions,
                    )
                }

                uiState.vehicles.isEmpty() -> {
                    EmptyState(
                        message = stringResource(R.string.vehicle_empty_message),
                        hint = stringResource(R.string.vehicle_empty_hint),
                        icon = Icons.Default.DirectionsCar,
                        actionLabel = stringResource(R.string.vehicle_add),
                        onAction = if (uiState.canAddVehicle) onAddVehicle else null,
                        modifier = Modifier.fillMaxWidth().verticalScroll(rememberScrollState()),
                    )
                }

                else -> {
                    Column(
                        modifier = Modifier
                            .fillMaxSize()
                            .verticalScroll(rememberScrollState()),
                        verticalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        uiState.vehicles.forEach { vehicle ->
                            VehicleListItem(
                                vehicle = vehicle,
                                onClick = { onEditVehicle(vehicle.id) },
                                onDelete = { onRequestDeleteVehicle(vehicle.id) },
                                onOpenEntries = { onOpenEntries(vehicle.id) },
                        onOpenCharging = { onOpenCharging(vehicle.id) },
                            )
                        }
                        if (!uiState.canAddVehicle) {
                            Text(
                                text = stringResource(R.string.vehicle_max_reached),
                                style = MaterialTheme.typography.bodyMedium,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun VehicleLoadingSkeleton() {
    SkeletonGroup(modifier = Modifier.fillMaxWidth()) {
        repeat(2) { SkeletonCard(height = 150.dp) }
    }
}

private fun readCappedBytes(context: Context, uri: Uri): ByteArray {
    context.contentResolver.openInputStream(uri)?.use { input ->
        val out = ByteArrayOutputStream()
        val buffer = ByteArray(8192)
        var total = 0
        while (true) {
            val read = input.read(buffer)
            if (read < 0) break
            total += read
            if (total > VehiclePhotoStore.MAX_INPUT_BYTES) {
                error("vehicle-photo.input-size")
            }
            out.write(buffer, 0, read)
        }
        return out.toByteArray()
    } ?: error("vehicle-photo.read")
}

@Composable
private fun VehicleListItem(
    vehicle: Vehicle,
    onClick: () -> Unit,
    onDelete: () -> Unit,
    onOpenEntries: () -> Unit,
    onOpenCharging: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val locale = LocalConfiguration.current.locales[0]
    val priceSourceLabel = when (vehicle.priceSource.mode) {
        VehiclePriceSourceMode.CHEAPEST_STATION ->
            stringResource(R.string.vehicle_price_source_cheapest)
        VehiclePriceSourceMode.SPECIFIC_STATION ->
            stringResource(R.string.vehicle_price_source_specific)
    }
    val containerColor = MaterialTheme.colorScheme.surfaceContainerLow

    Card(
        onClick = onClick,
        modifier = modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 112.dp),
        colors = CardDefaults.cardColors(
            containerColor = containerColor,
        ),
        border = AnpContainerDefaults.borderStroke(containerColor),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(16.dp),
            horizontalArrangement = Arrangement.spacedBy(12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            VehiclePhotoThumbnail(
                photoPath = vehicle.photoPath,
                size = 88.dp,
            )
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(min = 48.dp),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        text = vehicle.displayName,
                        style = MaterialTheme.typography.titleMedium,
                        color = MaterialTheme.colorScheme.onSurface,
                        modifier = Modifier.weight(1f),
                    )
                    IconButton(onClick = onOpenEntries) {
                    Icon(
                        imageVector = Icons.Default.List,
                        contentDescription = stringResource(R.string.ledger_entries_title),
                    )
                }
                if (vehicle.propulsion == Propulsion.BEV || vehicle.propulsion == Propulsion.PHEV) {
                    IconButton(onClick = onOpenCharging) {
                        Icon(
                            imageVector = Icons.Default.EvStation,
                            contentDescription = stringResource(R.string.charging_explore_title),
                        )
                    }
                }
                IconButton(onClick = onDelete) {
                        Icon(
                            imageVector = Icons.Default.Delete,
                            contentDescription = stringResource(R.string.vehicle_delete),
                        )
                    }
                }
                Text(
                    text = if (vehicle.propulsion == Propulsion.BEV) {
                        stringResource(
                            R.string.vehicle_battery_kwh_format,
                            formatBatteryKwh(vehicle.batteryCapacity?.wattHours ?: 0, locale),
                        )
                    } else {
                        stringResource(
                            R.string.home_tank_fill_cost_liters_format,
                            vehicle.fuelProduct?.let { stringResource(FuelProductI18n.toStringRes(it)) }.orEmpty(),
                            vehicle.tankCapacity?.liters?.toInt() ?: 0,
                        )
                    },
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Text(
                    text = if (vehicle.propulsion == Propulsion.BEV) {
                        stringResource(PropulsionI18n.toStringRes(vehicle.propulsion))
                    } else {
                        priceSourceLabel
                    },
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}

@Preview(showBackground = true, name = "Vehicle list")
@Composable
private fun VehicleListPreview() {
    AnpFuelTheme {
        VehicleContent(
            uiState = VehicleUiState(
                isLoading = false,
                vehicles = listOf(
                    Vehicle.create(
                        displayName = "Gol",
                        tankCapacity = TankCapacity.of(50.0),
                        fuelProduct = FuelProduct.GASOLINE_REGULAR,
                        priceSource = VehiclePriceSource.cheapest(),
                    ),
                ),
            ),
            locale = java.util.Locale.US,
            onNavigateBack = {},
            onAddVehicle = {},
            onEditVehicle = {},
            onRequestDeleteVehicle = {},
            onOpenEntries = {},
            onOpenCharging = {},
            onOpenDriverHub = {},
            onConfirmDeleteVehicle = {},
            onDismissDeleteConfirm = {},
            onDismissPremiumRequired = {},
            onOpenPremium = {},
            onDismissForm = {},
            onDisplayNameChanged = {},
            onTankCapacityChanged = {},
            onFuelProductSelected = {},
            onPropulsionSelected = {},
            onBatteryCapacityChanged = {},
            onChargeConnectorSelected = {},
            onPriceSourceModeSelected = {},
            onStationSelected = {},
            onPriceDropAlertChanged = {},
            onSaveVehicle = {},
            onRetry = {},
            onPhotoPicked = {},
            onPhotoPickFailed = {},
            onRemovePhoto = {},
        )
    }
}

@Preview(showBackground = true, name = "Vehicle empty")
@Composable
private fun VehicleEmptyPreview() {
    AnpFuelTheme {
        VehicleContent(
            uiState = VehicleUiState(isLoading = false),
            locale = java.util.Locale.US,
            onNavigateBack = {},
            onAddVehicle = {},
            onEditVehicle = {},
            onRequestDeleteVehicle = {},
            onOpenEntries = {},
            onOpenCharging = {},
            onOpenDriverHub = {},
            onConfirmDeleteVehicle = {},
            onDismissDeleteConfirm = {},
            onDismissPremiumRequired = {},
            onOpenPremium = {},
            onDismissForm = {},
            onDisplayNameChanged = {},
            onTankCapacityChanged = {},
            onFuelProductSelected = {},
            onPropulsionSelected = {},
            onBatteryCapacityChanged = {},
            onChargeConnectorSelected = {},
            onPriceSourceModeSelected = {},
            onStationSelected = {},
            onPriceDropAlertChanged = {},
            onSaveVehicle = {},
            onRetry = {},
            onPhotoPicked = {},
            onPhotoPickFailed = {},
            onRemovePhoto = {},
        )
    }
}
