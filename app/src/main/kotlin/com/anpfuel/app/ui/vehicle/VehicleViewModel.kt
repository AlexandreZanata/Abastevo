package com.anpfuel.app.ui.vehicle

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.app.notification.NotificationPermissionHandler
import com.anpfuel.application.error.AppError
import com.anpfuel.application.error.AppErrorResolver
import com.anpfuel.application.usecase.alert.ConfigurePriceDropAlertUseCase
import com.anpfuel.application.usecase.price.GetStationPricesUseCase
import com.anpfuel.application.usecase.price.StationPricesOutcome
import com.anpfuel.application.usecase.vehicle.DeleteVehicleUseCase
import com.anpfuel.application.usecase.vehicle.GetVehicleAdmissionStatusUseCase
import com.anpfuel.application.usecase.vehicle.ListVehiclesUseCase
import com.anpfuel.application.usecase.vehicle.SaveVehicleUseCase
import com.anpfuel.domain.exception.DomainException
import com.anpfuel.domain.premium.AdmissionOutcome
import com.anpfuel.domain.premium.VehicleAdmissionRefused
import com.anpfuel.domain.model.Vehicle
import com.anpfuel.domain.repository.VehicleInUseByShift
import com.anpfuel.domain.rule.MaxRegisteredVehiclesRule
import com.anpfuel.domain.valueobject.Cnpj
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.Propulsion
import com.anpfuel.domain.valueobject.BatteryCapacity
import com.anpfuel.domain.valueobject.TankCapacity
import com.anpfuel.domain.valueobject.VehiclePriceSource
import com.anpfuel.domain.valueobject.VehiclePriceSourceMode
import com.anpfuel.app.mapper.StationPriceUiMapper
import com.anpfuel.data.local.media.VehiclePhotoStore
import com.anpfuel.domain.charging.ChargingConnector
import com.anpfuel.domain.vehicleeconomy.FuelEconomyCatalog
import com.anpfuel.domain.vehicleeconomy.FuelEconomyModel
import com.anpfuel.domain.vehicleeconomy.FuelEconomySearch
import com.anpfuel.domain.vehicleeconomy.ReferenceSource
import dagger.hilt.android.lifecycle.HiltViewModel
import java.math.BigDecimal
import java.text.DecimalFormatSymbols
import java.util.Locale
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

data class VehicleStationOptionUiModel(
    val cnpj: Cnpj,
    val displayName: String,
    val priceFormatted: String,
)

data class VehicleFormState(
    val displayName: String = "",
    val tankCapacityInput: String = "",
    val fuelProduct: FuelProduct = FuelProduct.GASOLINE_REGULAR,
    val propulsion: Propulsion = Propulsion.ICE,
    val batteryCapacityInput: String = "",
    val chargeConnector: ChargingConnector? = null,
    val priceSourceMode: VehiclePriceSourceMode = VehiclePriceSourceMode.CHEAPEST_STATION,
    val selectedStationCnpj: Cnpj? = null,
    val priceDropAlertEnabled: Boolean = false,
    val validationErrorKey: VehicleFormValidationError? = null,
    val pendingPhotoBytes: ByteArray? = null,
    val removeExistingPhoto: Boolean = false,
    val consumption: ConsumptionFormState = ConsumptionFormState(),
) {
    val consumptionFields: List<ConsumptionField> get() = ConsumptionFields.of(propulsion, fuelProduct)
}

enum class VehicleFormValidationError {
    NAME_REQUIRED,
    TANK_CAPACITY_INVALID,
    BATTERY_CAPACITY_INVALID,
    CONSUMPTION_INVALID,
    STATION_REQUIRED,
}

data class VehicleUiState(
    val isLoading: Boolean = true,
    val vehicles: List<Vehicle> = emptyList(),
    val showForm: Boolean = false,
    val editingVehicleId: DomainId? = null,
    val form: VehicleFormState = VehicleFormState(),
    val stationOptions: List<VehicleStationOptionUiModel> = emptyList(),
    val isLoadingStations: Boolean = false,
    val showDeleteConfirm: Boolean = false,
    val deleteBlockedByShift: Boolean = false,
    val vehicleToDelete: DomainId? = null,
    val showPremiumRequired: Boolean = false,
    /** B-BR-STORE-15: Play's price and free month for the second-vehicle notice. */
    val premiumTeaser: com.anpfuel.app.ui.premium.PremiumTeaser? = null,
    val canAddVehicle: Boolean = true,
    val isSaving: Boolean = false,
    val showNotificationPermissionHint: Boolean = false,
    val error: AppError? = null,
    val errorMessage: String? = null,
    val modelSearch: ModelSearchState? = null,
)

@HiltViewModel
class VehicleViewModel @Inject constructor(
    private val listVehiclesUseCase: ListVehiclesUseCase,
    private val saveVehicleUseCase: SaveVehicleUseCase,
    private val deleteVehicleUseCase: DeleteVehicleUseCase,
    private val getStationPricesUseCase: GetStationPricesUseCase,
    private val configurePriceDropAlertUseCase: ConfigurePriceDropAlertUseCase,
    private val getVehicleAdmissionStatusUseCase: GetVehicleAdmissionStatusUseCase,
    private val notificationPermissionHandler: NotificationPermissionHandler,
    private val vehiclePhotoStore: VehiclePhotoStore,
    private val loadPublicStorePlans: com.anpfuel.application.usecase.premium.LoadPublicStorePlansUseCase? = null,
    private val fuelEconomy: ReferenceSource<FuelEconomyCatalog>? = null,
) : ViewModel() {

    private val _uiState = MutableStateFlow(VehicleUiState())
    val uiState: StateFlow<VehicleUiState> = _uiState.asStateFlow()

    /** Test seam for photo file IO (unit tests inject the test dispatcher). */
    internal var photoIoDispatcher: kotlinx.coroutines.CoroutineDispatcher =
        kotlinx.coroutines.Dispatchers.IO

    /** Test seam for the Inmetro table search. */
    internal var searchDispatcher: kotlinx.coroutines.CoroutineDispatcher = Dispatchers.Default

    private var modelIndex: FuelEconomySearch? = null
    private var modelLoadJob: Job? = null
    private var modelQueryJob: Job? = null

    private val _notificationPermissionRequest = MutableSharedFlow<Unit>(extraBufferCapacity = 1)
    val notificationPermissionRequest: SharedFlow<Unit> = _notificationPermissionRequest.asSharedFlow()

    private var resumeAfterPremium = false
    private var admissionJob: Job? = null

    fun load() {
        admissionJob?.cancel()
        admissionJob = viewModelScope.launch {
            _uiState.update { it.copy(isLoading = true, error = null, errorMessage = null) }
            runCatching {
                val vehicles = listVehiclesUseCase()
                ensureActive()
                val hasRoom = vehicles.size < MaxRegisteredVehiclesRule.MAX_VEHICLES
                if (!hasRoom) resumeAfterPremium = false
                _uiState.update {
                    it.copy(
                        isLoading = resumeAfterPremium,
                        vehicles = vehicles,
                        canAddVehicle = hasRoom,
                    )
                }
                if (resumeAfterPremium) checkExtraSlot(returning = true)
            }.onFailure { error ->
                if (error is CancellationException) throw error
                ensureActive()
                val appError = AppErrorResolver.fromThrowable(error)
                _uiState.update {
                    it.copy(
                        isLoading = false,
                        error = appError,
                        errorMessage = error.message,
                    )
                }
            }
        }
    }

    fun startAddVehicle() {
        val state = _uiState.value
        if (!state.canAddVehicle || state.showForm || admissionJob?.isActive == true) return
        resumeAfterPremium = false
        if (state.vehicles.isEmpty()) {
            openNewVehicleForm()
        } else {
            admissionJob = viewModelScope.launch { checkExtraSlot(returning = false) }
        }
    }

    fun openPremiumForVehicle() {
        resumeAfterPremium = true
        dismissPremiumRequired()
    }

    private suspend fun checkExtraSlot(returning: Boolean) {
        _uiState.update { it.copy(isLoading = true, error = null, errorMessage = null) }
        try {
            val outcome = getVehicleAdmissionStatusUseCase().outcomeForNew
            currentCoroutineContext().ensureActive()
            if (returning) {
                // A replacement load must recheck access. Only a decision consumes the request.
                if (!resumeAfterPremium) return
                resumeAfterPremium = false
            }
            when (outcome) {
                AdmissionOutcome.ACCEPT -> if (!_uiState.value.showForm) openNewVehicleForm()
                AdmissionOutcome.CAPACITY_EXCEEDED -> _uiState.update { it.copy(canAddVehicle = false) }
                else -> {
                    _uiState.update { it.copy(showPremiumRequired = !returning) }
                    if (!returning) loadPremiumTeaser()
                }
            }
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (error: Exception) {
            currentCoroutineContext().ensureActive()
            if (returning && !resumeAfterPremium) return
            _uiState.update { it.copy(error = AppErrorResolver.fromThrowable(error), errorMessage = error.message) }
        } finally {
            if (currentCoroutineContext().isActive) _uiState.update { it.copy(isLoading = false) }
        }
    }

    private fun openNewVehicleForm() {
        _uiState.update {
            it.copy(
                showForm = true,
                editingVehicleId = null,
                form = VehicleFormState(),
                stationOptions = emptyList(),
                showNotificationPermissionHint = false,
                error = null,
                errorMessage = null,
            )
        }
    }

    private var premiumTeaserJob: kotlinx.coroutines.Job? = null

    /** Without a Play plan the notice keeps its text; a failure changes nothing. */
    private fun loadPremiumTeaser() {
        val plans = loadPublicStorePlans ?: return
        if (_uiState.value.premiumTeaser != null || premiumTeaserJob?.isActive == true) return
        premiumTeaserJob = viewModelScope.launch {
            val teaser = try {
                (plans() as? com.anpfuel.application.port.StoreQueryResult.Ok)?.value
                    ?.let(com.anpfuel.app.ui.premium.PremiumTeaser::from)
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                null
            }
            if (teaser != null) _uiState.update { it.copy(premiumTeaser = teaser) }
        }
    }

    fun dismissPremiumRequired() {
        _uiState.update { it.copy(showPremiumRequired = false) }
    }

    fun startEditVehicle(vehicleId: DomainId, locale: Locale) {
        val vehicle = _uiState.value.vehicles.firstOrNull { it.id == vehicleId } ?: return
        _uiState.update {
            it.copy(
                showForm = true,
                editingVehicleId = vehicle.id,
                form = VehicleFormState(
                    displayName = vehicle.displayName,
                    tankCapacityInput = vehicle.tankCapacity?.liters?.stripTrailingZeros()?.toPlainString().orEmpty(),
                    fuelProduct = vehicle.fuelProduct ?: FuelProduct.GASOLINE_REGULAR,
                    propulsion = vehicle.propulsion,
                    batteryCapacityInput = vehicle.batteryCapacity?.let { formatBatteryKwh(it.wattHours, locale) }.orEmpty(),
                    chargeConnector = vehicle.chargeConnector,
                    priceSourceMode = vehicle.priceSource.mode,
                    selectedStationCnpj = vehicle.priceSource.specificStationCnpj,
                    priceDropAlertEnabled = vehicle.priceDropAlertEnabled,
                    consumption = ConsumptionFormState.from(vehicle.consumption, locale),
                ),
                showNotificationPermissionHint = vehicle.priceDropAlertEnabled &&
                    !notificationPermissionHandler.hasPostNotificationsPermission(),
                error = null,
                errorMessage = null,
            )
        }
        if (vehicle.priceSource.mode == VehiclePriceSourceMode.SPECIFIC_STATION) {
            loadStationOptions(locale)
        }
    }

    fun dismissForm() {
        resumeAfterPremium = false
        closeModelSearch()
        _uiState.update {
            it.copy(
                showForm = false,
                editingVehicleId = null,
                form = VehicleFormState(),
                stationOptions = emptyList(),
                showNotificationPermissionHint = false,
            )
        }
    }

    fun onPhotoPicked(bytes: ByteArray) {
        _uiState.update {
            it.copy(
                form = it.form.copy(
                    pendingPhotoBytes = bytes,
                    removeExistingPhoto = false,
                    validationErrorKey = null,
                ),
            )
        }
    }

    fun onPhotoRemoved() {
        _uiState.update {
            it.copy(
                form = it.form.copy(
                    pendingPhotoBytes = null,
                    removeExistingPhoto = true,
                    validationErrorKey = null,
                ),
            )
        }
    }

    fun onPhotoPickFailed(error: Throwable) {
        val appError = AppErrorResolver.fromThrowable(error)
        _uiState.update {
            it.copy(error = appError, errorMessage = error.message)
        }
    }

    fun onDisplayNameChanged(value: String) {
        _uiState.update {
            it.copy(form = it.form.copy(displayName = value, validationErrorKey = null))
        }
    }

    fun onTankCapacityChanged(value: String) {
        _uiState.update {
            it.copy(form = it.form.copy(tankCapacityInput = value, validationErrorKey = null))
        }
    }

    fun onFuelProductSelected(fuelProduct: FuelProduct, locale: Locale) {        _uiState.update {
            it.copy(
                form = it.form.copy(
                    fuelProduct = fuelProduct,
                    selectedStationCnpj = null,
                    validationErrorKey = null,
                    consumption = it.form.consumption.only(ConsumptionFields.of(it.form.propulsion, fuelProduct)),
                ),
            )
        }
        if (_uiState.value.form.priceSourceMode == VehiclePriceSourceMode.SPECIFIC_STATION) {
            loadStationOptions(locale)
        }
    }

    fun onPropulsionSelected(propulsion: Propulsion) {
        _uiState.update {
            val cleared = when (propulsion) {
                Propulsion.BEV -> it.form.copy(
                    tankCapacityInput = "",
                    priceSourceMode = VehiclePriceSourceMode.CHEAPEST_STATION,
                    selectedStationCnpj = null,
                    priceDropAlertEnabled = false,
                )
                Propulsion.PHEV -> it.form
                Propulsion.ICE, Propulsion.HEV, Propulsion.MHEV -> it.form.copy(
                    batteryCapacityInput = "",
                    chargeConnector = null,
                )
            }
            it.copy(
                form = cleared.copy(
                    propulsion = propulsion,
                    validationErrorKey = null,
                    consumption = cleared.consumption.only(ConsumptionFields.of(propulsion, cleared.fuelProduct)),
                ),
            )
        }
        if (propulsion != Propulsion.BEV &&
            _uiState.value.form.priceSourceMode == VehiclePriceSourceMode.SPECIFIC_STATION
        ) {
            loadStationOptions(java.util.Locale.getDefault())
        } else {
            _uiState.update { state -> state.copy(stationOptions = emptyList()) }
        }
    }

    fun onBatteryCapacityChanged(value: String) {
        _uiState.update {
            it.copy(form = it.form.copy(batteryCapacityInput = value, validationErrorKey = null))
        }
    }

    fun onChargeConnectorSelected(connector: ChargingConnector?) {
        _uiState.update {
            it.copy(form = it.form.copy(chargeConnector = connector, validationErrorKey = null))
        }
    }

    fun onConsumptionTyped(field: ConsumptionField, value: String) =
        updateConsumption { it.consumption.typed(field, value) }

    fun onConsumptionCleared() = updateConsumption { ConsumptionFormState() }

    private fun updateConsumption(change: (VehicleFormState) -> ConsumptionFormState) {
        _uiState.update { it.copy(form = it.form.copy(consumption = change(it.form), validationErrorKey = null)) }
    }

    /** B-BR-ROAD-07: the copy on the device answers at once; a newer table replaces it while the search is open. */
    fun openModelSearch() {
        val source = fuelEconomy ?: return
        if (_uiState.value.modelSearch != null) return
        _uiState.update { it.copy(modelSearch = ModelSearchState()) }
        modelLoadJob = viewModelScope.launch {
            val local = source.local()
            if (local != null) showCatalog(local.value)
            val fresh = source.refresh()
            if (fresh != null && fresh.value != local?.value) showCatalog(fresh.value)
            _uiState.update { it.copy(modelSearch = it.modelSearch?.copy(loading = false)) }
        }
    }

    fun closeModelSearch() {
        modelLoadJob?.cancel()
        modelQueryJob?.cancel()
        modelIndex = null
        _uiState.update { it.copy(modelSearch = null) }
    }

    fun onModelQueryChanged(query: String) {
        _uiState.update { it.copy(modelSearch = it.modelSearch?.copy(query = query)) }
        findModels()
    }

    fun onModelPicked(model: FuelEconomyModel, locale: Locale) {
        val edition = _uiState.value.modelSearch?.edition ?: return
        updateConsumption { it.consumption.picked(model, edition, it.consumptionFields, locale) }
        closeModelSearch()
    }

    private suspend fun showCatalog(catalog: FuelEconomyCatalog) {
        modelIndex = withContext(searchDispatcher) { FuelEconomySearch(catalog) }
        _uiState.update {
            it.copy(
                modelSearch = it.modelSearch?.copy(loading = false, edition = catalog.edition, sourceUrl = catalog.sourceUrl),
            )
        }
        findModels()
    }

    private fun findModels() {
        val index = modelIndex ?: return
        modelQueryJob?.cancel()
        modelQueryJob = viewModelScope.launch {
            val state = _uiState.value
            val query = state.modelSearch?.query ?: return@launch
            val found = withContext(searchDispatcher) {
                index.find(query, state.form.propulsion, state.form.fuelProduct)
            }
            _uiState.update {
                it.copy(
                    modelSearch = it.modelSearch?.copy(
                        results = found.take(ModelSearchState.MAX_SHOWN),
                        matches = found.size,
                    ),
                )
            }
        }
    }

    fun onPriceSourceModeSelected(mode: VehiclePriceSourceMode, locale: Locale) {
        _uiState.update {
            it.copy(
                form = it.form.copy(
                    priceSourceMode = mode,
                    selectedStationCnpj = if (mode == VehiclePriceSourceMode.CHEAPEST_STATION) {
                        null
                    } else {
                        it.form.selectedStationCnpj
                    },
                    validationErrorKey = null,
                ),
            )
        }
        if (mode == VehiclePriceSourceMode.SPECIFIC_STATION) {
            loadStationOptions(locale)
        } else {
            _uiState.update { state -> state.copy(stationOptions = emptyList()) }
        }
    }

    fun onStationSelected(cnpj: Cnpj) {
        _uiState.update {
            it.copy(
                form = it.form.copy(
                    selectedStationCnpj = cnpj,
                    validationErrorKey = null,
                ),
            )
        }
    }

    fun onPriceDropAlertChanged(enabled: Boolean) {
        if (!enabled) {
            _uiState.update {
                it.copy(
                    form = it.form.copy(priceDropAlertEnabled = false),
                    showNotificationPermissionHint = false,
                )
            }
            return
        }

        if (notificationPermissionHandler.hasPostNotificationsPermission()) {
            _uiState.update {
                it.copy(
                    form = it.form.copy(priceDropAlertEnabled = true),
                    showNotificationPermissionHint = false,
                )
            }
            return
        }

        _uiState.update {
            it.copy(
                form = it.form.copy(priceDropAlertEnabled = true),
                showNotificationPermissionHint = false,
            )
        }
        viewModelScope.launch {
            _notificationPermissionRequest.emit(Unit)
        }
    }

    fun onNotificationPermissionGranted() {
        _uiState.update { it.copy(showNotificationPermissionHint = false) }
    }

    fun onNotificationPermissionDenied() {
        _uiState.update { it.copy(showNotificationPermissionHint = true) }
    }

    fun refreshNotificationPermissionState() {
        val form = _uiState.value.form
        if (form.priceDropAlertEnabled) {
            _uiState.update {
                it.copy(
                    showNotificationPermissionHint =
                        !notificationPermissionHandler.hasPostNotificationsPermission(),
                )
            }
        }
    }

    fun requestDeleteVehicle(vehicleId: DomainId) {
        _uiState.update {
            it.copy(showDeleteConfirm = true, vehicleToDelete = vehicleId, deleteBlockedByShift = false)
        }
    }

    fun dismissDeleteConfirm() {
        _uiState.update {
            it.copy(showDeleteConfirm = false, vehicleToDelete = null, deleteBlockedByShift = false)
        }
    }

    fun confirmDeleteVehicle() {
        val vehicleId = _uiState.value.vehicleToDelete ?: return
        _uiState.update { it.copy(vehicleToDelete = null) }
        viewModelScope.launch {
            runCatching {
                deleteVehicleUseCase(vehicleId)
            }.onSuccess {
                runCatching { vehiclePhotoStore.deletePhoto(vehicleId) }
                dismissDeleteConfirm()
                load()
            }.onFailure { error ->
                if (error is CancellationException) throw error
                if (error is VehicleInUseByShift) {
                    _uiState.update {
                        it.copy(showDeleteConfirm = false, deleteBlockedByShift = true, error = null, errorMessage = null)
                    }
                    return@onFailure
                }
                val appError = AppErrorResolver.fromThrowable(error)
                _uiState.update {
                    it.copy(
                        showDeleteConfirm = false,
                        vehicleToDelete = null,
                        error = appError,
                        errorMessage = error.message,
                    )
                }
            }
        }
    }

    fun saveVehicle(locale: Locale) {
        if (_uiState.value.isSaving) return
        val form = _uiState.value.form
        val validationError = validateForm(form)
        if (validationError != null) {
            _uiState.update { it.copy(form = it.form.copy(validationErrorKey = validationError)) }
            return
        }

        val isBev = form.propulsion == Propulsion.BEV
        val isElectric = isBev || form.propulsion == Propulsion.PHEV
        val tankCapacity = if (isBev) {
            null
        } else {
            parseTankCapacity(form.tankCapacityInput)
                ?: run {
                    _uiState.update {
                        it.copy(form = it.form.copy(validationErrorKey = VehicleFormValidationError.TANK_CAPACITY_INVALID))
                    }
                    return
                }
        }
        val batteryCapacity = if (isElectric) {
            parseBatteryCapacity(form.batteryCapacityInput)
                ?: run {
                    _uiState.update {
                        it.copy(form = it.form.copy(validationErrorKey = VehicleFormValidationError.BATTERY_CAPACITY_INVALID))
                    }
                    return
                }
        } else {
            null
        }

        val consumption = form.consumption.toConsumption()

        val priceSource = when (form.priceSourceMode) {
            VehiclePriceSourceMode.CHEAPEST_STATION -> VehiclePriceSource.cheapest()
            VehiclePriceSourceMode.SPECIFIC_STATION -> VehiclePriceSource.specific(form.selectedStationCnpj!!)
        }

        val editingId = _uiState.value.editingVehicleId
        val previousVehicle = editingId?.let { id ->
            _uiState.value.vehicles.firstOrNull { it.id == id }
        }

        val targetId = editingId ?: DomainId.generate()
        _uiState.update { it.copy(isSaving = true, error = null, errorMessage = null) }
        viewModelScope.launch {
            runCatching {
                var photoPath = previousVehicle?.photoPath
                if (form.removeExistingPhoto && photoPath != null) {
                    vehiclePhotoStore.deletePhoto(targetId)
                    photoPath = null
                }
                form.pendingPhotoBytes?.let { bytes ->
                    photoPath = withContext(photoIoDispatcher) {
                        vehiclePhotoStore.savePhoto(targetId, bytes)
                    }
                }
                val vehicle = if (editingId == null) {
                    Vehicle.create(
                        displayName = form.displayName,
                        tankCapacity = tankCapacity,
                        fuelProduct = if (isBev) null else form.fuelProduct,
                        priceSource = priceSource,
                        // Fuel drop alerts never apply to a BEV (no fuel to track).
                        priceDropAlertEnabled = if (isBev) false else form.priceDropAlertEnabled,
                        sortOrder = _uiState.value.vehicles.size,
                        id = targetId,
                        propulsion = form.propulsion,
                        batteryCapacity = batteryCapacity,
                        chargeConnector = if (isElectric) form.chargeConnector else null,
                        photoPath = photoPath,
                        consumption = consumption,
                    )
                } else {
                    val existing = _uiState.value.vehicles.first { it.id == editingId }
                    existing
                        .withDisplayName(form.displayName)
                        .withEnergyVariant(
                            propulsion = form.propulsion,
                            tankCapacity = tankCapacity,
                            fuelProduct = if (isBev) null else form.fuelProduct,
                            batteryCapacity = batteryCapacity,
                            chargeConnector = if (isElectric) form.chargeConnector else null,
                        )
                        .withPriceSource(priceSource)
                        .withPriceDropAlertEnabled(form.priceDropAlertEnabled)
                        .withPhotoPath(photoPath)
                        .withConsumption(consumption)
                }
                saveVehicleUseCase(vehicle)
                configurePriceDropAlertUseCase(updated = vehicle, previous = previousVehicle)
            }.onSuccess {
                _uiState.update { it.copy(isSaving = false) }
                dismissForm()
                load()
            }.onFailure { error ->
                if (error is VehicleAdmissionRefused && editingId == null && form.pendingPhotoBytes != null) {
                    // The draft still holds the chosen bytes. A retry will use a new vehicle ID.
                    withContext(photoIoDispatcher) { vehiclePhotoStore.deletePhoto(targetId) }
                }
                // MEX-08: an atomic race refusal surfaces honestly without
                // weakening the gate — premium shows the entry, ceiling
                // stays silent, anything else is a normal error.
                if (error is VehicleAdmissionRefused &&
                    error.outcome == AdmissionOutcome.PREMIUM_REQUIRED
                ) {
                    _uiState.update { it.copy(isSaving = false, showPremiumRequired = true) }
                    loadPremiumTeaser()
                    return@onFailure
                }
                val appError = if (error is DomainException &&
                    (error.message?.contains("Cannot register more than") == true ||
                        (error is VehicleAdmissionRefused &&
                            error.outcome == AdmissionOutcome.CAPACITY_EXCEEDED))
                ) {
                    null
                } else {
                    AppErrorResolver.fromThrowable(error)
                }
                _uiState.update {
                    it.copy(
                        isSaving = false,
                        error = appError,
                        errorMessage = error.message,
                        canAddVehicle = it.vehicles.size < MaxRegisteredVehiclesRule.MAX_VEHICLES,
                    )
                }
            }
        }
    }

    private fun loadStationOptions(locale: Locale) {
        val fuelProduct = _uiState.value.form.fuelProduct
        viewModelScope.launch {
            _uiState.update { it.copy(isLoadingStations = true) }
            runCatching {
                when (val outcome = getStationPricesUseCase(fuelProduct = fuelProduct)) {
                    is StationPricesOutcome.Success -> {
                        val options = outcome.stations.map { stationPrice ->
                            val uiModel = StationPriceUiMapper.toUiModel(
                                stationPrice = stationPrice,
                                locale = locale,
                                preferredState = outcome.state,
                                preferredMunicipality = outcome.municipality,
                            )
                            VehicleStationOptionUiModel(
                                cnpj = stationPrice.station.cnpj,
                                displayName = uiModel.displayName,
                                priceFormatted = uiModel.priceFormatted,
                            )
                        }
                        _uiState.update {
                            it.copy(
                                isLoadingStations = false,
                                stationOptions = options,
                            )
                        }
                    }
                    is StationPricesOutcome.StationDetailMissing -> {
                        _uiState.update {
                            it.copy(
                                isLoadingStations = false,
                                stationOptions = emptyList(),
                                error = outcome.error,
                            )
                        }
                    }
                }
            }.onFailure { error ->
                _uiState.update {
                    it.copy(
                        isLoadingStations = false,
                        error = AppErrorResolver.fromThrowable(error),
                        errorMessage = error.message,
                    )
                }
            }
        }
    }

    private fun validateForm(form: VehicleFormState): VehicleFormValidationError? {
        if (form.displayName.isBlank()) {
            return VehicleFormValidationError.NAME_REQUIRED
        }
        val isBev = form.propulsion == Propulsion.BEV
        val isElectric = isBev || form.propulsion == Propulsion.PHEV
        if (isElectric) {
            if (parseBatteryCapacity(form.batteryCapacityInput) == null) {
                return VehicleFormValidationError.BATTERY_CAPACITY_INVALID
            }
        } else if (parseTankCapacity(form.tankCapacityInput) == null) {
            return VehicleFormValidationError.TANK_CAPACITY_INVALID
        }
        if (form.consumption.invalid().isNotEmpty()) {
            return VehicleFormValidationError.CONSUMPTION_INVALID
        }
        if (!isBev && form.priceSourceMode == VehiclePriceSourceMode.SPECIFIC_STATION &&
            form.selectedStationCnpj == null
        ) {
            return VehicleFormValidationError.STATION_REQUIRED
        }
        return null
    }

    private fun parseTankCapacity(input: String): TankCapacity? =
        runCatching {
            TankCapacity.of(input.trim().replace(',', '.').toDouble())
        }.getOrNull()

    /**
     * Localized kWh input (comma or dot decimals) to whole watt-hours.
     * Fractional watt-hours are refused; bounds mirror [BatteryCapacity].
     */
    internal fun parseBatteryCapacity(input: String): BatteryCapacity? =
        runCatching {
            val scaled = BigDecimal(input.trim().replace(',', '.')).movePointRight(3)
            if (scaled.stripTrailingZeros().scale() > 0) return@runCatching null
            if (scaled < BigDecimal.ONE || scaled > BigDecimal.valueOf(BatteryCapacity.MAX_WH)) {
                return@runCatching null
            }
            BatteryCapacity.ofWh(scaled.toLong())
        }.getOrNull()
}

/**
 * Localized kWh rendering for battery inputs and lists (EE-19): the UI
 * locale owns the decimal separator; Wh stay exact integers underneath.
 */
internal fun formatBatteryKwh(wattHours: Long, locale: Locale): String {
    val separator = DecimalFormatSymbols.getInstance(locale).decimalSeparator
    return BigDecimal.valueOf(wattHours, 3).stripTrailingZeros().toPlainString().replace('.', separator)
}
