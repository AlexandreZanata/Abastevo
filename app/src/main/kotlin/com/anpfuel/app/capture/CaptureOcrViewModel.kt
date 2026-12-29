package com.anpfuel.app.capture

import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.app.location.DeviceCityFollowGate
import com.anpfuel.app.location.LocationPermissionHandler
import com.anpfuel.application.port.CaptureFix
import com.anpfuel.domain.rule.GeoDistanceRule
import com.anpfuel.domain.valueobject.GeoCoordinates
import com.anpfuel.application.port.CaptureOcrFlagProvider
import com.anpfuel.application.port.CaptureLocationSource
import com.anpfuel.application.port.PhotoCaptureGate
import com.anpfuel.application.port.PhotoCapturePermission
import com.anpfuel.application.port.ImagePriceOcr
import com.anpfuel.application.port.isEligibleForPhotoCapture
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeout
import kotlinx.coroutines.Job
import com.anpfuel.application.portable.PhotoFlow
import com.anpfuel.application.usecase.capture.ConfirmPriceCaptureUseCase
import com.anpfuel.application.usecase.contribution.EnqueueContributionOutcome
import com.anpfuel.application.usecase.contribution.EnqueueContributionUseCase
import com.anpfuel.application.usecase.contribution.EnqueueReviewOutcome
import com.anpfuel.application.usecase.contribution.GetOwnedContributionsUseCase
import com.anpfuel.application.usecase.contribution.OwnedContributionStatus
import com.anpfuel.domain.model.ContributionScope
import com.anpfuel.domain.model.PhotoContributionContext
import com.anpfuel.application.usecase.directory.GetNearbyServerStationsUseCase
import com.anpfuel.application.usecase.directory.NearbyServerStationsOutcome
import com.anpfuel.application.usecase.location.FollowDeviceCityUseCase
import com.anpfuel.application.usecase.privacy.TrainingConsentCaller
import com.anpfuel.application.usecase.privacy.TrainingConsentOutcome
import com.anpfuel.application.usecase.privacy.TrainingConsentUseCase
import com.anpfuel.data.local.preferences.TrainingTermsSource
import com.anpfuel.data.mapper.WireFuelMapper
import com.anpfuel.data.remote.PhotoCaptureHttpClient
import com.anpfuel.domain.contribution.ContributionTarget
import com.anpfuel.domain.discovery.DeviceProximityRule
import com.anpfuel.domain.discovery.NearbyServerStation
import com.anpfuel.domain.valueobject.DeviceLocation
import com.anpfuel.domain.portable.PortablePriceOcr
import com.anpfuel.domain.valueobject.FuelProduct
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

/**
 * P10-T04 capture/OCR screen state (UC-CAPTURE-01).
 *
 * Flag-gated: [UiState.Disabled] keeps existing ANP browsing unchanged.
 * [UiState.PermissionDenied] and [UiState.Cancelled] perform no OCR and
 * cache nothing. [UiState.NeedsConfirmation] presents every OCR
 * candidate in order (never an auto-picked minimum) plus a manual-entry
 * path when the set is empty or low-confidence. [UiState.Confirmed]
 * exists only after explicit human confirmation with a picked product;
 * it still uploads nothing (P10-T05 owns the outbox).
 */
sealed interface CaptureOcrUiState {
    data object Disabled : CaptureOcrUiState
    data object PermissionDenied : CaptureOcrUiState
    data object Cancelled : CaptureOcrUiState
    data class NeedsConfirmation(
        val candidates: List<PortablePriceOcr.OcrCandidate>,
        val lowConfidence: Boolean,
    ) : CaptureOcrUiState

    data class Confirmed(
        val candidate: PortablePriceOcr.OcrCandidate,
        val product: FuelProduct,
        val conditionKind: String,
    ) : CaptureOcrUiState
}

/** B-BR-LOC-01 — state of the location help in the nominal station picker. */
sealed interface StationLocationAssist {
    /** Not started: explicit target, photo under review, or waiting for Android's answer. */
    data object Idle : StationLocationAssist

    /** Permission refused; [canAskAgain] is false once Android stops showing its dialog. */
    data class PermissionDenied(val canAskAgain: Boolean) : StationLocationAssist

    data object Locating : StationLocationAssist

    /** The nearest pinned station was pre-selected; [distanceMeters] is shown next to it. */
    data class Suggested(val stationId: String, val distanceMeters: Double) : StationLocationAssist

    /** Located, but no pinned station close enough to pre-select. */
    data object NoneNearby : StationLocationAssist

    /** Nearby candidates require a manual choice. Explicit GPS comparison can span city borders. */
    data class Choices(val nearby: List<NearbyServerStation>) : StationLocationAssist

    /** No fix (location off, timeout) or the nearby read failed. */
    data object Unavailable : StationLocationAssist

    /** The contributor rejected the suggestion; nothing is suggested again this visit. */
    data object Dismissed : StationLocationAssist
}

internal enum class CameraPhase { IDLE, OPENING, LIVE, FALLBACK, EXTERNAL, READING }

enum class LocationAssistStart { REQUEST_PERMISSION, STARTED, SKIPPED }

@HiltViewModel
class CaptureOcrViewModel @Inject constructor(
    private val useCase: ConfirmPriceCaptureUseCase,
    private val permissionHandler: CameraPermissionHandler,
    private val flagProvider: CaptureOcrFlagProvider,
    private val enqueue: EnqueueContributionUseCase,
    private val locationHandler: LocationPermissionHandler,
    private val nearbyStations: GetNearbyServerStationsUseCase,
    private val photoFlow: PhotoFlow,
    private val captureLocation: CaptureLocationSource,
    private val captureGate: PhotoCaptureGate,
    private val imageOcr: ImagePriceOcr,
    private val savedState: SavedStateHandle,
    private val cityFeed: com.anpfuel.application.usecase.community.GetCityCommunityFeedUseCase,
    private val stationGateway: com.anpfuel.domain.repository.ServerStationGateway,
    private val ownedContributions: GetOwnedContributionsUseCase,
    private val followDeviceCity: FollowDeviceCityUseCase? = null,
    private val cityFollowGate: DeviceCityFollowGate? = null,
    private val trainingConsent: TrainingConsentUseCase? = null,
    private val trainingTerms: TrainingTermsSource? = null,
) : ViewModel() {

    internal data class PhotoEvaluation(
        val photoId: String,
        val captureId: String,
        val revision: Long,
        val selected: Boolean = false,
    )

    private var evaluationGeneration = 0L
    private val _photoEvaluation = MutableStateFlow<PhotoEvaluation?>(null)
    internal val photoEvaluation = _photoEvaluation.asStateFlow()

    internal suspend fun loadPhotoEvaluation() {
        clearPhotoEvaluation()
        if (submitting || restoredReview != null || submittedIds.isNotEmpty()) return
        val request = evaluationGeneration
        val consent = trainingConsent ?: return
        val terms = trainingTerms ?: return
        val permission = receipt ?: return
        val photo = _photoId.value ?: return
        val ticket = generation
        val capturedAt = originalCapturedAtMillis
        val owner = permission.ownerScope
        val accountId = owner.removePrefix("account:").substringBeforeLast(':', "")
        if (!owner.startsWith("account:") || accountId.isBlank() || permission.developmentPreview ||
            captureClock() >= permission.expiresAtMillis || !captureGate.isCurrent(permission)) return
        val scope = runCatching { ContributionScope(owner, permission.origin) }.getOrNull() ?: return
        val revision = withContext(Dispatchers.IO) {
            val document = runCatching { terms.read() }.getOrNull() ?: return@withContext null
            val status = (consent.status(TrainingConsentCaller(accountId, scope)) as? TrainingConsentOutcome.Status)
                ?.takeUnless { it.pendingRevocation }?.status
            status?.photoEvaluationRevision(document, permission.issuedAtMillis, capturedAt)
        } ?: return
        // A late reply cannot authorize a replaced photo, another owner, or a submitted review.
        if (!submitting && request == evaluationGeneration && ticket == generation && receipt === permission && _photoId.value == photo &&
            originalCapturedAtMillis == capturedAt && captureClock() < permission.expiresAtMillis &&
            captureGate.isCurrent(permission)) {
            _photoEvaluation.value = PhotoEvaluation(photo, permission.captureId, revision)
        }
    }

    internal fun setPhotoEvaluation(selected: Boolean) {
        val choice = _photoEvaluation.value ?: return
        val permission = receipt ?: return
        if (submitting || submittedIds.isNotEmpty() || _processing.value || pendingReceipt != null || choice.photoId != _photoId.value ||
            choice.captureId != permission.captureId) return
        if (!captureGate.isCurrent(permission)) {
            clearPhotoEvaluation()
            return
        }
        _photoEvaluation.value = choice.copy(selected = selected)
    }

    private fun clearPhotoEvaluation() {
        evaluationGeneration++
        _photoEvaluation.value = null
    }

    private val _stationCity = MutableStateFlow<com.anpfuel.domain.community.FeedCity?>(null)
    val stationCity = _stationCity.asStateFlow()
    private val _stationQuery = MutableStateFlow("")
    val stationQuery = _stationQuery.asStateFlow()
    private val _stationResults = MutableStateFlow<List<com.anpfuel.domain.discovery.ServerStation>>(emptyList())
    val stationResults = _stationResults.asStateFlow()
    private val _stationSearchBusy = MutableStateFlow(false)
    val stationSearchBusy = _stationSearchBusy.asStateFlow()
    private val _stationSearchFailed = MutableStateFlow(false)
    val stationSearchFailed = _stationSearchFailed.asStateFlow()
    private var stationSearch: Job? = null
    private var searchGeneration = 0L
    private var normalSearchActive = false
    private var entryTargetBound = false
    private var entryHadTarget = false
    fun bindEntryTarget(stationId: String?, fuel: String?) {
        if (entryTargetBound) return
        entryTargetBound = true
        entryHadTarget = stationId != null
        val recovered = pendingReceipt?.takeIf { pendingUri() != null || cameraPhase.value == CameraPhase.OPENING } ?: receipt?.takeIf { _reviewUri.value != null }
        val manualOverride = savedState.get<String>("manualStation") == recovered?.stationId &&
            savedState.get<String>("entryStation") == stationId
        savedState["entryStation"] = stationId
        if (recovered != null && (stationId == null || manualOverride)) {
            entryHadTarget = false
            _pickedStationId.value = recovered.stationId
            _locationAssist.value = StationLocationAssist.Dismissed
            normalSearchActive = true
        } else {
            bindTarget(stationId, fuel)
        }
        if (recovered != null && recovered.stationId == (_target.value?.stationId ?: _pickedStationId.value)) {
            viewModelScope.launch {
                try {
                    val station = stationGateway.detail(recovered.stationId)
                    if (station?.stationId == recovered.stationId &&
                        recovered.stationId == (_target.value?.stationId ?: _pickedStationId.value)) {
                        _selectedNominalStation.value = station
                    }
                } catch (cancelled: CancellationException) { throw cancelled }
                catch (_: Exception) { /* Recovery of the private draft does not depend on a directory read. */ }
            }
        }
    }
    private val _selectedNominalStation = MutableStateFlow<com.anpfuel.domain.discovery.ServerStation?>(null)
    val selectedNominalStation = _selectedNominalStation.asStateFlow()

    /** Starts from the preferred city and canonical Directory; only [locateNearestStation] uses a fix. */
    fun loadStationSearch() {
        if (_reviewUri.value != null || _gateBusy.value || submitting) return
        normalSearchActive = true
        val ticket = ++searchGeneration
        stationSearch?.cancel()
        stationSearch = viewModelScope.launch {
            try {
                val city = cityFeed.city()
                if (ticket != searchGeneration || _pickedStationId.value != null) return@launch
                if (_stationCity.value?.code != city?.code) { pickStation(null); _selectedNominalStation.value = null }
                _stationCity.value = city
                val targetId = _target.value?.stationId
                if (targetId != null) {
                    val detail = withContext(Dispatchers.IO) { stationGateway.detail(targetId) }
                    if (ticket == searchGeneration && _target.value?.stationId == targetId) {
                        if (detail?.stationId == targetId) _selectedNominalStation.value = detail
                        else _stationSearchFailed.value = true
                    }
                } else if (city != null) searchStations(_stationQuery.value)
            } catch (cancelled: CancellationException) { throw cancelled }
            catch (_: Exception) { if (ticket == searchGeneration) _stationSearchFailed.value = true }
        }
    }

    fun changeNominalStation() {
        if (pendingReceipt != null || _reviewUri.value != null || _gateBusy.value || submitting) return
        enterManualMode()
        entryHadTarget = false
        savedState.remove<String>("manualStation")
        bindTarget(null, null); pickStation(null); _selectedNominalStation.value = null
        _state.value = initialState()
        searchStations(_stationQuery.value)
    }
    private var previewPhoto = savedState.get<Boolean>("previewPhoto") ?: false

    /**
     * Nominal station search scoped to the manually selected Home city.
     * A blank query lists every station in the city (first page); typing
     * 2+ characters filters by station name. A single character waits for
     * more input because the server requires 2..100 characters for `q`.
     */
    fun searchStations(query: String) = searchStations(query, keepSelection = false)

    /**
     * Typing in the picker is reversible: a station picked by hand stays picked,
     * a location suggestion is withdrawn because the driver is looking for another one.
     */
    fun browseStations(query: String) = searchStations(query, keepSelection = true)

    private fun searchStations(query: String, keepSelection: Boolean) {
        if (!normalSearchActive || pendingReceipt != null || _reviewUri.value != null || _gateBusy.value || submitting) return
        if (query.isNotBlank()) {
            withdrawSuggestion()
            enterManualMode()
        }
        if (!keepSelection) {
            pickStation(null)
            _selectedNominalStation.value = null
        }
        _stationQuery.value = query.take(100)
        _stationResults.value = emptyList()
        val ticket = ++searchGeneration
        stationSearch?.cancel(); _stationSearchBusy.value = false; _stationSearchFailed.value = false
        val city = _stationCity.value ?: return
        val trimmed = _stationQuery.value.trim()
        if (trimmed.length == 1) return
        _stationResults.value = DeviceProximityRule.photoSearch(_stationsAround.value, city, trimmed)
        stationSearch = viewModelScope.launch {
            _stationSearchBusy.value = true
            try {
                kotlinx.coroutines.delay(300)
                val page = withContext(Dispatchers.IO) { stationGateway.search(city.code, trimmed, 20) }
                if (ticket == searchGeneration && city == _stationCity.value && _reviewUri.value == null) {
                    val scoped = page.items.filter { DeviceProximityRule.belongsTo(it, city) }
                    _stationResults.value = (_stationResults.value + scoped).distinctBy { it.stationId }
                }
            } catch (cancelled: CancellationException) { throw cancelled }
            catch (_: Exception) { if (ticket == searchGeneration) _stationSearchFailed.value = true }
            finally { if (ticket == searchGeneration) _stationSearchBusy.value = false }
        }
    }

    fun selectStation(id: String) {
        if (normalSearchActive && pendingReceipt == null && _reviewUri.value == null && !_gateBusy.value && !submitting) {
            // A plausible station across the city border is offered but is not in the city's list.
            val station = _stationResults.value.firstOrNull { it.stationId == id }
                ?: (_locationAssist.value as? StationLocationAssist.Choices)?.nearby
                    ?.firstOrNull { it.station.stationId == id }?.station
                ?: return
            enterManualMode()
            bindTarget(null, null)
            entryHadTarget = false
            savedState["manualStation"] = id
            pickStation(id); _selectedNominalStation.value = station
        }
    }

    private val _locationAssist = MutableStateFlow<StationLocationAssist>(StationLocationAssist.Idle)

    /** B-BR-LOC-01 — location help shown in the nominal station picker. */
    val locationAssist: StateFlow<StationLocationAssist> = _locationAssist.asStateFlow()

    /**
     * Pinned stations around the last fix, nearest first: they lead the list and carry the
     * straight-line distances. Kept only while the picker is visible, like [lastLookup].
     */
    private val _stationsAround = MutableStateFlow<List<NearbyServerStation>>(emptyList())
    val stationsAround: StateFlow<List<NearbyServerStation>> = _stationsAround.asStateFlow()
    private var locationAssistBegun = savedState.get<Boolean>("locationAssistBegun") ?: false
    private var locateJob: Job? = null

    fun hasLocationPermission(): Boolean = locationHandler.hasLocationPermission()

    /**
     * First entry of the context-free picker: locate right away when location
     * is granted, otherwise ask the screen to request it. Once per visit;
     * an explicit station target or a photo under review skips it.
     */
    fun beginLocationAssist(): LocationAssistStart {
        if (locationAssistBegun || !locationAssistAllowed()) return LocationAssistStart.SKIPPED
        locationAssistBegun = true
        savedState["locationAssistBegun"] = true
        return if (locationHandler.hasLocationPermission()) {
            locateNearestStation()
            LocationAssistStart.STARTED
        } else {
            LocationAssistStart.REQUEST_PERMISSION
        }
    }

    /** Android's answer; [canAskAgain] is false once the system stops showing the dialog. */
    fun onStationLocationPermission(granted: Boolean, canAskAgain: Boolean = true) {
        if (granted) {
            locateNearestStation()
        } else if (_locationAssist.value != StationLocationAssist.Dismissed) {
            withdrawSuggestion()
            _locationAssist.value = StationLocationAssist.PermissionDenied(canAskAgain)
        }
    }

    fun enterManualMode() {
        locateJob?.cancel()
        _locationAssist.value = StationLocationAssist.Dismissed
        lastLookup = null
    }

    fun resumeLocationAssist() {
        if (!locationAssistAllowed()) return
        if (!hasLocationPermission() && _locationAssist.value is StationLocationAssist.PermissionDenied) return
        locationAssistBegun = true
        _locationAssist.value = StationLocationAssist.Idle
        if (_stationQuery.value.isNotEmpty()) searchStations("")
        if (hasLocationPermission()) locateNearestStation()
    }

    /** Keep one transient fix only while the picker is visible. Never persist or submit it. */
    private var lastLookup: CaptureFix? = null

    suspend fun watchStationPicker() {
        try {
            while (true) {
                if (locationAssistBegun && locationAssistAllowed() &&
                    _locationAssist.value != StationLocationAssist.Dismissed && locateJob?.isActive != true) {
                    if (hasLocationPermission()) {
                        locateNearestStation(refresh = true)
                        locateJob?.join()
                    } else if (_locationAssist.value !is StationLocationAssist.PermissionDenied &&
                        _locationAssist.value != StationLocationAssist.Idle) {
                        withdrawSuggestion()
                        _locationAssist.value = StationLocationAssist.PermissionDenied(true)
                    }
                }
                kotlinx.coroutines.delay(5_000)
            }
        } finally {
            locateJob?.cancel()
            lastLookup = null
            _stationsAround.value = emptyList()
        }
    }

    private fun withdrawSuggestion() {
        if (_locationAssist.value is StationLocationAssist.Suggested) {
            pickStation(null)
            _selectedNominalStation.value = null
        }
    }

    /** Puts the stations around the driver on top of the loaded list without asking the server again. */
    private fun listNearestFirst() {
        val city = _stationCity.value ?: return
        val near = DeviceProximityRule.photoSearch(_stationsAround.value, city, _stationQuery.value.trim())
        _stationResults.value = (near + _stationResults.value).distinctBy { it.stationId }
    }

    private fun sameLookup(fix: CaptureFix): Boolean {
        val last = lastLookup ?: return false
        return fix.capturedAtMillis - last.capturedAtMillis in 0L until 30_000L &&
            fix.simulated == last.simulated && fix.sourceInfoPresent == last.sourceInfoPresent &&
            fix.accuracyMeters == last.accuracyMeters &&
            GeoDistanceRule.distanceMeters(
                GeoCoordinates.of(last.latitude, last.longitude),
                GeoCoordinates.of(fix.latitude, fix.longitude),
            ) < 3.0
    }

    fun locateNearestStation(refresh: Boolean = false) {
        val follow = followDeviceCity ?: return
        if (!locationAssistAllowed() || _locationAssist.value == StationLocationAssist.Dismissed) return
        locateJob?.cancel()
        if (_locationAssist.value !is StationLocationAssist.Suggested && (!refresh ||
            _locationAssist.value == StationLocationAssist.Idle)) _locationAssist.value = StationLocationAssist.Locating
        locateJob = viewModelScope.launch {
            try {
                val fix = locationHandler.getFreshStationFix()?.takeIf { it.permissionGranted }
                ensureActive()
                if (!locationAssistAllowed()) return@launch
                if (refresh && fix != null && sameLookup(fix)) return@launch
                val surroundings = fix?.let { follow.surroundings(DeviceLocation.of(it.latitude, it.longitude)) }
                ensureActive()
                if (!locationAssistAllowed()) return@launch
                lastLookup = null
                if (fix == null || surroundings == null) {
                    _stationsAround.value = emptyList()
                    withdrawSuggestion()
                    _locationAssist.value = StationLocationAssist.Unavailable
                    return@launch
                }
                lastLookup = fix
                _stationsAround.value = surroundings.stations
                    .filter { it.station.hasPin && it.distanceMeters.isFinite() && it.distanceMeters >= 0.0 }
                    .sortedBy { it.distanceMeters }.distinctBy { it.station.stationId }
                val deviceCity = surroundings.city
                val accuracy = fix.accuracyMeters.takeIf { fix.sourceInfoPresent && !fix.simulated }
                val choices = DeviceProximityRule.photoChoices(surroundings.stations, accuracy ?: Double.NaN, deviceCity)
                val manualConflict = cityFollowGate?.isSuppressed == true &&
                    (_stationCity.value?.code != deviceCity?.code || _stationCity.value?.state != deviceCity?.state)
                val suggestedBefore = _locationAssist.value is StationLocationAssist.Suggested
                if (manualConflict || choices.suggestion == null || deviceCity != _stationCity.value) {
                    withdrawSuggestion()
                }
                if (choices.plausible.isNotEmpty() && (manualConflict || choices.suggestion == null)) {
                    _locationAssist.value = StationLocationAssist.Choices(choices.plausible)
                    // The preferred city lookup may still be in flight. Let it
                    // finish and start the search if the city is not ready yet.
                    if (_stationCity.value != null) searchStations(_stationQuery.value)
                    return@launch
                }
                deviceCity?.takeIf { it != _stationCity.value }?.let { city ->
                    if (cityFollowGate?.isSuppressed != true) follow.follow(city)
                    ensureActive()
                    if (!locationAssistAllowed()) return@launch
                    moveStationSearchTo(city)
                }
                val suggestion = choices.suggestion
                if (suggestion == null) {
                    _locationAssist.value = StationLocationAssist.NoneNearby
                    // A suggestion stops the city search; losing it brings the whole list back.
                    if (suggestedBefore) searchStations(_stationQuery.value) else listNearestFirst()
                    return@launch
                }
                ++searchGeneration
                stationSearch?.cancel()
                _stationSearchBusy.value = false
                pickStation(suggestion.station.stationId)
                _selectedNominalStation.value = suggestion.station
                listNearestFirst()
                _locationAssist.value = StationLocationAssist.Suggested(suggestion.station.stationId, suggestion.distanceMeters)
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                ensureActive()
                if (!locationAssistAllowed()) return@launch
                lastLookup = null
                _stationsAround.value = emptyList()
                withdrawSuggestion()
                _locationAssist.value = StationLocationAssist.Unavailable
            }
        }
    }

    /** "Not this station": back to the manual list; no new suggestion this visit. */
    fun rejectSuggestedStation() {
        if (_locationAssist.value !is StationLocationAssist.Suggested) return
        changeNominalStation()
    }

    private fun locationAssistAllowed(): Boolean =
        _reviewUri.value == null && !_gateBusy.value && !submitting && pendingReceipt == null &&
            pendingUri() == null && !entryHadTarget && _target.value == null &&
            (_pickedStationId.value == null || _locationAssist.value is StationLocationAssist.Suggested)

    /** Lists the device city's stations; a name typed for the old city rarely fits the new one. */
    private fun moveStationSearchTo(city: com.anpfuel.domain.community.FeedCity) {
        normalSearchActive = true
        _stationCity.value = city
        searchStations("")
    }

    private val _state = MutableStateFlow<CaptureOcrUiState>(initialState())
    val state: StateFlow<CaptureOcrUiState> = _state.asStateFlow()

    /**
     * P37-T01 — contextual capture target (canonical UUID + wire fuel).
     * Null binds no target (context-free FAB flow; manual station pick
     * stays future work). An invalid target blocks capture honestly via
     * [targetInvalid] instead of a silent misattribution.
     */
    private val _target = MutableStateFlow<ContributionTarget?>(null)
    val target: StateFlow<ContributionTarget?> = _target.asStateFlow()

    private val _targetInvalid = MutableStateFlow(false)
    val targetInvalid: StateFlow<Boolean> = _targetInvalid.asStateFlow()

    /**
     * Community contribute entry: camera + geolocation.
     * [nearby] holds server stations around the last-known fix for the
     * contributor to pick as the submit target; [pickedStationId] is the
     * explicit pick (null until the contributor taps one). [photoId] is
     * the transient PhotoFlow entry attached to the submit, if the shot
     * fit the KiB budgets; [photoRefused] carries the stable refusal code
     * when it did not (the contributor can still type the price manually).
     */
    private val _nearby = MutableStateFlow<List<NearbyServerStation>>(emptyList())
    val nearby: StateFlow<List<NearbyServerStation>> = _nearby.asStateFlow()

    private val _nearbyLoading = MutableStateFlow(false)
    val nearbyLoading: StateFlow<Boolean> = _nearbyLoading.asStateFlow()

    private val _nearbyFailed = MutableStateFlow(false)
    val nearbyFailed: StateFlow<Boolean> = _nearbyFailed.asStateFlow()

    private val _locationDenied = MutableStateFlow(false)
    val locationDenied: StateFlow<Boolean> = _locationDenied.asStateFlow()

    private val _pickedStationId = MutableStateFlow<String?>(null)
    val pickedStationId: StateFlow<String?> = _pickedStationId.asStateFlow()

    private val _photoId = MutableStateFlow<String?>(savedState["photoId"])
    val photoId: StateFlow<String?> = _photoId.asStateFlow()

    private val _photoRefused = MutableStateFlow<String?>(null)
    val photoRefused: StateFlow<String?> = _photoRefused.asStateFlow()

    /**
     * Multi-fuel report rows: one typed amount per fuel, blank means
     * that fuel is not sent. [removedFuels] hides rows the contributor
     * crossed out; [fuelErrors] marks rows that failed to parse on the
     * last submit attempt.
     */
    private val _fuelAmounts = MutableStateFlow<Map<FuelProduct, String>>(
        FuelProduct.entries.mapNotNull { product -> savedState.get<String>("amount.${product.name}")?.let { product to it } }.toMap())
    val fuelAmounts: StateFlow<Map<FuelProduct, String>> = _fuelAmounts.asStateFlow()

    private val _removedFuels = MutableStateFlow<Set<FuelProduct>>(
        FuelProduct.entries.filter { savedState.get<Boolean>("removed.${it.name}") == true }.toSet())
    val removedFuels: StateFlow<Set<FuelProduct>> = _removedFuels.asStateFlow()

    private val _fuelErrors = MutableStateFlow<Set<FuelProduct>>(emptySet())
    val fuelErrors: StateFlow<Set<FuelProduct>> = _fuelErrors.asStateFlow()

    /**
     * OCR values with no recognized fuel label (e.g. "Diesel Comum").
     * They are never sent as-is: the contributor assigns each one to a
     * fuel (or dismisses it) before submit.
     */
    private val _unassignedAmounts = MutableStateFlow(
        savedState.get<ArrayList<String>>("unassigned")?.toList() ?: emptyList())
    val unassignedAmounts: StateFlow<List<String>> = _unassignedAmounts.asStateFlow()

    @Volatile private var generation = 0L
    private var recognition: Job? = null
    private var submitting = false
    private val queuedPhotoIds = savedState.get<ArrayList<String>>("queuedPhotoIds")?.toMutableSet() ?: mutableSetOf()
    private val edited = FuelProduct.entries.filter { savedState.get<Boolean>("edited.${it.name}") == true }.toMutableSet()
    private val _processing = MutableStateFlow(false)
    val processing = _processing.asStateFlow()
    /** Where the price board was found in the uncropped capture; the review centres on it. Never persisted. */
    private val _boardFrame = MutableStateFlow<com.anpfuel.application.port.ImagePriceOcr.BoardFrame?>(null)
    val boardFrame = _boardFrame.asStateFlow()
    private val _gateBusy = MutableStateFlow(false)
    val gateBusy = _gateBusy.asStateFlow()
    private val _gateFailure = MutableStateFlow<String?>(null)
    val gateFailure = _gateFailure.asStateFlow()
    private val _conditional = MutableStateFlow(savedState.get<Boolean>("conditional") ?: false)
    val conditional = _conditional.asStateFlow()
    private val _defaultPriceConfirmed = MutableStateFlow(false)
    val defaultPriceConfirmed = _defaultPriceConfirmed.asStateFlow()
    private val _reviewUri = MutableStateFlow<String?>(savedState["reviewUri"])
    val reviewUri = _reviewUri.asStateFlow()
    private var receipt: PhotoCapturePermission? = savedState.get<ArrayList<String>>("receipt")?.let { values ->
        runCatching { PhotoCapturePermission(values[0], values[1], values[2].toLong(), values[3].toLong(), values[4].toLong(), values[5], values[6], values.getOrNull(7) == "true", values.getOrNull(8) == "true") }.getOrNull()
    }
    private var pendingReceipt: PhotoCapturePermission? = savedState.get<ArrayList<String>>("pendingReceipt")?.let { values ->
        runCatching { PhotoCapturePermission(values[0], values[1], values[2].toLong(), values[3].toLong(), values[4].toLong(), values[5], values[6], values.getOrNull(7) == "true", values.getOrNull(8) == "true") }.getOrNull()
    }
    /** Location evidence went with the receipt of the reviewed photo (B-BR-COIN-03). */
    val photoCarriesLocation: Boolean get() = receipt?.locationSent == true

    /** The phone's own camera app took the reviewed photo. */
    val photoFromSystemCamera: Boolean get() = receipt?.forSystemCamera == true
    var pendingCaptureStartedAtMillis: Long = savedState.get<Long>("pendingCapturedAt") ?: 0L
        private set
    var originalCapturedAtMillis: Long = savedState.get<Long>("capturedAt") ?: 0L
        private set

    internal val cameraPhase = savedState.getStateFlow("cameraPhase", CameraPhase.IDLE)

    internal fun startCameraSession() = authorizeCamera {
        if (beginCamera()) savedState["cameraPhase"] = CameraPhase.OPENING
    }

    internal fun cameraOpened(uri: String) {
        rememberPendingUri(uri)
        savedState["cameraPhase"] = CameraPhase.LIVE
    }

    internal fun fallbackRequested() { savedState["cameraPhase"] = CameraPhase.FALLBACK }
    internal fun externalLaunched() { savedState["cameraPhase"] = CameraPhase.EXTERNAL }
    internal fun photoWritten() { savedState["cameraPhase"] = CameraPhase.READING }

    fun rememberPendingUri(uri: String?) { savedState["pendingUri"] = uri }
    fun pendingUri(): String? = savedState["pendingUri"]
    fun rememberReviewUri(uri: String?) { savedState["reviewUri"] = uri; _reviewUri.value = uri }
    fun confirmDefaultPrice(confirmed: Boolean) {
        _defaultPriceConfirmed.value = confirmed && !_processing.value
    }

    /**
     * Server-issued receipt camera window with issuance leeway: phones
     * may trail the server clock by seconds, so a receipt that starts
     * "in the future" is still usable. Same leeway as receipt decode
     * (see [PhotoCaptureHttpClient]); expiry stays strict.
     */
    private fun receiptCameraWindowOpen(now: Long, issuedAtMillis: Long, cameraExpiresAtMillis: Long): Boolean =
        now >= issuedAtMillis - PhotoCaptureHttpClient.ISSUED_AT_LEEWAY_MILLIS && now < cameraExpiresAtMillis

    internal var captureClock: () -> Long = System::currentTimeMillis

    private fun storePending(permission: PhotoCapturePermission) {
        pendingReceipt = permission
        savedState.remove<Long>("shutterTime")
        savedState["pendingReceipt"] = arrayListOf(
            permission.captureId, permission.stationId, permission.issuedAtMillis.toString(),
            permission.cameraExpiresAtMillis.toString(), permission.expiresAtMillis.toString(),
            permission.ownerScope, permission.origin, permission.developmentPreview.toString(),
            permission.locationSent.toString(),
        )
    }

    /** Only the in-app shutter can renew before capture. The external camera needs its own window at launch. */
    suspend fun prepareShutter(): Boolean = admitCamera(system = false)
    suspend fun prepareSystemCamera(): Boolean = admitCamera(system = true)

    private suspend fun admitCamera(system: Boolean): Boolean {
        val previous = pendingReceipt ?: return false
        if (_gateBusy.value || submitting || !flagProvider.isEnabled()) return false
        val ticket = generation
        val station = previous.stationId
        fun stillHere() = ticket == generation && pendingReceipt === previous &&
            station == (_target.value?.stationId ?: _pickedStationId.value)
        fun refused(reason: String): Boolean {
            if (stillHere()) _gateFailure.value = reason
            return false
        }
        _gateBusy.value = true
        _gateFailure.value = null
        savedState.remove<Long>("shutterTime")
        try {
            if (!stillHere() || !captureGate.isCurrent(previous)) return refused("photo.permission-expired")
            val renew = system || previous.cameraExpiresAtMillis - captureClock() <= 10_000
            suspend fun next(): PhotoCapturePermission {
                val key = java.util.UUID.randomUUID().toString()
                return if (system) captureGate.authorizeSystemCamera(station, key) else captureGate.authorizeCommunity(station, key)
            }
            val permission = when {
                renew -> next()
                // The first position came after the camera opened (B-BR-LOC-05). It never costs the photo.
                !previous.locationSent -> try {
                    kotlinx.coroutines.withTimeoutOrNull(LOCATED_RECEIPT_WAIT_MILLIS) {
                        if (captureGate.locationReady()) next() else previous
                    } ?: previous
                } catch (cancelled: CancellationException) {
                    throw cancelled
                } catch (_: Exception) {
                    previous
                }
                else -> previous
            }
            kotlinx.coroutines.currentCoroutineContext().ensureActive()
            // A phone slightly behind the issuer must never submit a pre-issuance timestamp.
            val ahead = permission.issuedAtMillis - captureClock()
            if (ahead in 0..3_000) kotlinx.coroutines.delay(ahead + 1)
            val now = captureClock()
            if (now < permission.issuedAtMillis || !stillHere() || permission.developmentPreview || permission.stationId != station ||
                permission.ownerScope != previous.ownerScope || permission.origin != previous.origin ||
                (renew && permission.captureId == previous.captureId) || !captureGate.isCurrent(permission) ||
                !receiptCameraWindowOpen(now, permission.issuedAtMillis, permission.cameraExpiresAtMillis)) {
                return refused("photo.permission-expired")
            }
            storePending(permission)
            pendingCaptureStartedAtMillis = now
            savedState["pendingCapturedAt"] = now
            if (!system) savedState["shutterTime"] = now
            return true
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: com.anpfuel.data.remote.PhotoCapturePolicyUnavailable) {
            return refused("photo.policy-unavailable")
        } catch (_: Exception) {
            return refused("photo.authorization-unavailable")
        } finally {
            if (ticket == generation) _gateBusy.value = false
        }
    }

    /** No camera callback is delivered on a refused receipt or changed owner/target; GPS is optional. */
    fun authorizeCamera(onAuthorized: () -> Unit) {
        if (submitting || _restoringReview.value || _processing.value || pendingUri() != null || cameraPhase.value != CameraPhase.IDLE ||
            _submit.value is SubmitState.Queued || _submit.value is SubmitState.Partial || _submit.value is SubmitState.Sent) return
        if (_gateBusy.value || !flagProvider.isEnabled() || _targetInvalid.value) return
        val station = _target.value?.stationId ?: _pickedStationId.value
        if (station == null) { _gateFailure.value = "photo.station-required"; return }
        val ticket = ++generation
        _gateBusy.value = true
        _gateFailure.value = null
        viewModelScope.launch {
            try {
                val clientId = java.util.UUID.randomUUID().toString()
                val permission = captureGate.authorizeCommunity(station, clientId)
                if (permission.developmentPreview) { _gateFailure.value = "photo.permission-invalid"; return@launch }
                if (ticket != generation || station != (_target.value?.stationId ?: _pickedStationId.value)) return@launch
                if (permission.stationId != station || !captureGate.isCurrent(permission) ||
                    !receiptCameraWindowOpen(captureClock(), permission.issuedAtMillis, permission.cameraExpiresAtMillis)) {
                    _gateFailure.value = "photo.permission-expired"
                    return@launch
                }
                storePending(permission)
                onAuthorized()
            } catch (cancelled: CancellationException) { throw cancelled }
            catch (_: com.anpfuel.data.remote.PhotoCapturePolicyUnavailable) { if (ticket == generation) _gateFailure.value = "photo.policy-unavailable" }
            catch (_: Exception) { if (ticket == generation) _gateFailure.value = "photo.authorization-unavailable" }
            finally { if (ticket == generation) _gateBusy.value = false }
        }
    }

    /** Recheck after Android's permission dialog; permission delay cannot extend the receipt. */
    fun beginCamera(): Boolean {
        val permission = pendingReceipt ?: return false
        val now = captureClock()
        if (!captureGate.isCurrent(permission) || !receiptCameraWindowOpen(now, permission.issuedAtMillis, permission.cameraExpiresAtMillis) ||
            permission.stationId != (_target.value?.stationId ?: _pickedStationId.value)) {
            _gateFailure.value = "photo.permission-expired"
            return false
        }
        pendingCaptureStartedAtMillis = now
        savedState["pendingCapturedAt"] = now
        return true
    }

    fun acceptCameraPhoto(bytes: ByteArray, mime: String, uri: String, writtenAt: Long? = null): Boolean {
        if (_restoringReview.value || _submit.value is SubmitState.Queued ||
            _submit.value is SubmitState.Sent || _submit.value is SubmitState.Partial) return false
        val permission = pendingReceipt ?: return false
        // Keep the previous review intact if Android revoked camera access during a retake.
        if (!flagProvider.isEnabled() || !permissionHandler.hasCameraPermission()) {
            _gateFailure.value = "photo.permission-expired"
            return false
        }
        val returnedAt = captureClock()
        val now = savedState.remove<Long>("shutterTime") ?: writtenAt ?: returnedAt
        if (permission.stationId != (_target.value?.stationId ?: _pickedStationId.value) ||
            now > returnedAt || now < pendingCaptureStartedAtMillis || returnedAt >= permission.expiresAtMillis ||
            !captureGate.isCurrent(permission) || !receiptCameraWindowOpen(now, permission.issuedAtMillis, permission.cameraExpiresAtMillis)) {
            _gateFailure.value = "photo.permission-expired"
            return false
        }
        if (permission.developmentPreview) return false
        previewPhoto = permission.developmentPreview
        savedState["previewPhoto"] = previewPhoto
        _submit.value = null
        savedState.remove<Int>("queuedCount")
        submittedIds = emptyList()
        savedState.remove<ArrayList<String>>("submittedIds")
        restoredReview = null
        _restoringReview.value = false
        receipt = permission
        savedState["receipt"] = savedState.get<ArrayList<String>>("pendingReceipt")
        pendingReceipt = null
        savedState.remove<ArrayList<String>>("pendingReceipt")
        originalCapturedAtMillis = now
        savedState["capturedAt"] = now
        resetReviewFields()
        rememberReviewUri(uri)
        rememberPendingUri(null)
        savedState["cameraPhase"] = CameraPhase.IDLE
        preparePhoto(bytes, mime)
        return true
    }

    private fun resetReviewFields() {
        _defaultPriceConfirmed.value = false
        _fuelErrors.value = emptySet()
        _photoRefused.value = null
        edited.clear()
        _removedFuels.value = emptySet()
        _fuelAmounts.value = emptyMap()
        _unassignedAmounts.value = emptyList()
        savedState.remove<ArrayList<String>>("unassigned")
        _conditional.value = false
        FuelProduct.entries.forEach { product ->
            savedState.remove<String>("amount.${product.name}")
            savedState.remove<Boolean>("edited.${product.name}")
            savedState.remove<Boolean>("removed.${product.name}")
        }
        savedState["conditional"] = false
        _boardFrame.value = null
    }

    /** A new station requires a new receipt and a new photo. Never retarget a draft. */
    fun discardReviewForStationChange(): Boolean {
        if (_reviewUri.value == null || submitting || _restoringReview.value || _processing.value || _gateBusy.value ||
            _submit.value is SubmitState.Queued || _submit.value is SubmitState.Sent ||
            _submit.value is SubmitState.Partial || pendingReceipt != null) return false
        generation++
        receipt = null
        savedState.remove<ArrayList<String>>("receipt")
        clearPhotoEvaluation()
        val old = _photoId.value
        _photoId.value = null
        savedState.remove<String>("photoId")
        if (old != null && old !in queuedPhotoIds) viewModelScope.launch(Dispatchers.IO) { photoFlow.discard(old) }
        rememberReviewUri(null)
        _submit.value = null
        _state.value = initialState()
        resetReviewFields()
        changeNominalStation()
        loadStationSearch()
        return true
    }

    fun cameraCancelled() {
        ++generation
        recognition?.cancel()
        _processing.value = false
        savedState["cameraPhase"] = CameraPhase.IDLE
        savedState["pendingUri"] = null
        savedState.remove<Long>("shutterTime")
        _gateBusy.value = false
        pendingReceipt = null
        savedState.remove<ArrayList<String>>("pendingReceipt")
        _state.value = if (_reviewUri.value == null) CaptureOcrUiState.Cancelled else CaptureOcrUiState.NeedsConfirmation(emptyList(), true)
    }

    fun addFuel(product: FuelProduct) {
        if (submitting || _submit.value is SubmitState.Queued) return
        _removedFuels.value = _removedFuels.value - product
        savedState["removed.${product.name}"] = false
        setFuelAmount(product, _fuelAmounts.value[product].orEmpty())
    }

    fun setFuelAmount(product: FuelProduct, raw: String) {
        if (submitting || _submit.value is SubmitState.Queued) return
        _defaultPriceConfirmed.value = false
        edited += product
        savedState["edited.${product.name}"] = true
        savedState["amount.${product.name}"] = raw.take(16)

        _fuelAmounts.value = _fuelAmounts.value + (product to raw.take(16))
        if (raw.isNotBlank()) clearFuelError(product)
    }

    /** The warning above the send button goes away with the last marked row. */
    private fun clearFuelError(product: FuelProduct) {
        _fuelErrors.value = _fuelErrors.value - product
        if (_fuelErrors.value.isEmpty() && _submit.value == SubmitState.InvalidAmount) _submit.value = null
    }

    fun removeFuel(product: FuelProduct) {
        if (submitting || _submit.value is SubmitState.Queued) return
        _defaultPriceConfirmed.value = false
        edited += product
        savedState["edited.${product.name}"] = true
        savedState["removed.${product.name}"] = true
        savedState.remove<String>("amount.${product.name}")
        _removedFuels.value = _removedFuels.value + product
        _fuelAmounts.value = _fuelAmounts.value - product
        clearFuelError(product)
    }

    fun restoreFuels() {
        _removedFuels.value.forEach { addFuel(it) }
        _removedFuels.value = emptySet()
    }

    /**
     * Assigns an OCR value with no recognized fuel to the
     * contributor-chosen product: it becomes a normal editable row (kept
     * across reanalysis) and leaves the unassigned list.
     */
    fun assignUnassigned(index: Int, product: FuelProduct) {
        if (submitting || _submit.value is SubmitState.Queued) return
        val amount = _unassignedAmounts.value.getOrNull(index) ?: return
        if (product in _fuelAmounts.value && product !in _removedFuels.value) return
        _removedFuels.value = _removedFuels.value - product
        savedState["removed.${product.name}"] = false
        setFuelAmount(product, amount)
        _unassignedAmounts.value = _unassignedAmounts.value.filterIndexed { i, _ -> i != index }
        savedState["unassigned"] = ArrayList(_unassignedAmounts.value)
    }

    /** Dismisses an unrecognized OCR value without assigning it. */
    fun dismissUnassigned(index: Int) {
        if (submitting || _submit.value is SubmitState.Queued) return
        if (index !in _unassignedAmounts.value.indices) return
        _unassignedAmounts.value = _unassignedAmounts.value.filterIndexed { i, _ -> i != index }
        savedState["unassigned"] = ArrayList(_unassignedAmounts.value)
    }

    /** Distance of the relevant station, or null when unverifiable. */
    fun stationDistance(stationId: String?): Double? =
        stationId?.let { id -> _nearby.value.firstOrNull { it.station.stationId == id }?.distanceMeters }

    /**
     * Entry permissions for the camera module: without camera the
     * contributor stays on the honest PermissionDenied path; without
     * location the station picker stays unavailable but manual review
     * still works. Nearby lookup starts only with a location grant.
     */
    fun onLocationPermission(granted: Boolean) {
        _locationDenied.value = !granted
        if (granted) loadNearby()
    }

    fun onEntryPermissions(cameraGranted: Boolean, locationGranted: Boolean) {
        _locationDenied.value = !locationGranted
        if (!cameraGranted) {
            _state.value = CaptureOcrUiState.PermissionDenied
            return
        }
        if (locationGranted) loadNearby()
    }

    fun loadNearby() {
        if (!flagProvider.isEnabled() || normalSearchActive) return
        viewModelScope.launch {
            _nearbyLoading.value = true
            _nearbyFailed.value = false
            try {
                val fix = locationHandler.getLastKnownLocation()
                if (fix == null) {
                    _locationDenied.value = true
                    return@launch
                }
                val outcome = nearbyStations(fix.latitude, fix.longitude)
                if (normalSearchActive) return@launch
                when (outcome) {
                    is NearbyServerStationsOutcome.Fresh -> {
                        _nearby.value = outcome.stations
                        if (outcome.stations.none { it.station.stationId == _pickedStationId.value }) {
                            _pickedStationId.value = null
                        }
                    }
                    is NearbyServerStationsOutcome.Disabled,
                    is NearbyServerStationsOutcome.Unavailable,
                    -> _nearbyFailed.value = true
                }
            } catch (error: Exception) {
                _nearbyFailed.value = true
            } finally {
                _nearbyLoading.value = false
            }
        }
    }

    fun pickStation(stationId: String?) {
        if (_pickedStationId.value != stationId) { generation++; pendingReceipt = null; receipt = null; _gateBusy.value = false }
        _pickedStationId.value = stationId
    }

    /** Pixels and encoding run outside the UI thread; edited/removed rows survive reanalysis. */
    fun preparePhoto(bytes: ByteArray, mime: String) {
        if (!flagProvider.isEnabled()) { _state.value = CaptureOcrUiState.Disabled; return }
        if (!permissionHandler.hasCameraPermission()) { _state.value = CaptureOcrUiState.PermissionDenied; return }
        if (originalCapturedAtMillis == 0L) {
            originalCapturedAtMillis = System.currentTimeMillis()
            savedState["capturedAt"] = originalCapturedAtMillis
        }
        processPhoto(mime) { bytes }
    }

    /** A contributor crop: recognition and the prepared photo follow it; the shown frame stays on the original. */
    fun replacePhoto(bytes: ByteArray, mime: String) = processPhoto(mime, original = false) { bytes }

    /** Reads the uncropped capture again and re-centres the review on the board found in it. */
    fun reanalyzeOriginal(bytes: ByteArray, mime: String) = processPhoto(mime) { bytes }

    /** Lock the review before opening the private file, including when the file has expired. */
    internal fun rereadOriginal(uri: String, read: suspend (Long) -> ByteArray?) {
        if (_reviewUri.value != uri || _processing.value) return
        val capturedAt = originalCapturedAtMillis
        processPhoto("image/jpeg") { withContext(Dispatchers.IO) { read(capturedAt) } }
    }

    private fun clearAutomaticPrices() {
        _defaultPriceConfirmed.value = false
        _fuelAmounts.value = _fuelAmounts.value.filterKeys { it in edited }
        _unassignedAmounts.value = emptyList()
        savedState.remove<ArrayList<String>>("unassigned")
        FuelProduct.entries.filterNot { it in edited }.forEach { product ->
            savedState.remove<String>("amount.${product.name}")
            if (product in _fuelErrors.value) clearFuelError(product)
        }
    }

    private fun processPhoto(mime: String, original: Boolean = true, load: suspend () -> ByteArray?) {
        if (_restoringReview.value || _gateBusy.value || pendingReceipt != null || pendingUri() != null) return
        if (submitting || _submit.value is SubmitState.Queued || _submit.value is SubmitState.Sent ||
            _submit.value is SubmitState.Partial) return
        recognition?.cancel()
        val ticket = ++generation
        val uri = _reviewUri.value
        _processing.value = true
        clearAutomaticPrices()
        // A new crop or shot must never be queued with a previous attachment, even if
        // the device recreates the draft or decoding throws before a replacement exists.
        clearPhotoEvaluation()
        val previousPhoto = _photoId.value
        _photoId.value = null
        savedState.remove<String>("photoId")
        if (previousPhoto != null && previousPhoto !in queuedPhotoIds) {
            viewModelScope.launch(Dispatchers.IO) { photoFlow.discard(previousPhoto) }
        }
        _photoRefused.value = null
        _state.value = CaptureOcrUiState.NeedsConfirmation(emptyList(), true)
        recognition = viewModelScope.launch {
            try {
                val bytes = load()
                if (ticket != generation || uri != _reviewUri.value) return@launch
                if (bytes == null) {
                    _photoRefused.value = "ocr.unavailable"
                    return@launch
                }
                val prepared = withContext(Dispatchers.Default) {
                    photoFlow.prepareAt(bytes, mime, originalCapturedAtMillis).also { result ->
                        if (ticket != generation && result is PhotoFlow.PhotoResult.Ready) photoFlow.discard(result.id)
                    }
                }
                if (ticket != generation || uri != _reviewUri.value) {
                    if (prepared is PhotoFlow.PhotoResult.Ready) withContext(Dispatchers.IO) { photoFlow.discard(prepared.id) }
                    return@launch
                }
                when (prepared) {
                    is PhotoFlow.PhotoResult.Ready -> {
                        _photoId.value = prepared.id
                        savedState["photoId"] = prepared.id
                    }
                    is PhotoFlow.PhotoResult.Refused -> {
                        _photoRefused.value = prepared.code
                    }
                }
                val recognition = withTimeout(15_000) { imageOcr.recognizeFramed(bytes) }
                if (ticket != generation || uri != _reviewUri.value) return@launch
                val result = recognition.result
                // The frame is relative to the analysed pixels, so only the uncropped capture may move the review.
                if (original) _boardFrame.value = recognition.frame
                _conditional.value = _conditional.value || result.conditional
                savedState["conditional"] = _conditional.value
                _defaultPriceConfirmed.value = false
                val detected = result.rows.filter { it.product !in edited && it.product !in _removedFuels.value }
                    .associate { row -> row.product to formatMilli(row.amountMilli) }
                // Untouched OCR values reflect this crop; no stale guesses remain.
                _fuelAmounts.value = _fuelAmounts.value.filterKeys { it in edited } + detected
                val assigned = _fuelAmounts.value.values.toSet()
                val fresh = result.orphans.map(::formatMilli).filter { it !in assigned }.distinct()
                _unassignedAmounts.value = fresh
                savedState["unassigned"] = ArrayList(fresh)
                FuelProduct.entries.forEach { product ->
                    _fuelAmounts.value[product]?.let { savedState["amount.${product.name}"] = it }
                        ?: savedState.remove<String>("amount.${product.name}")
                }
            } catch (_: kotlinx.coroutines.TimeoutCancellationException) { if (ticket == generation && uri == _reviewUri.value) _photoRefused.value = "ocr.unavailable" }
            catch (cancelled: CancellationException) { throw cancelled }
            catch (_: Exception) { if (ticket == generation && uri == _reviewUri.value) _photoRefused.value = _photoRefused.value ?: "ocr.unavailable" }
            finally { if (ticket == generation) _processing.value = false }
        }
    }

    private fun formatMilli(amount: Long): String =
        "${amount / 1000},${(amount % 1000).toString().padStart(3, '0')}"

    /**
     * Sends one contribution per filled fuel row (blank rows are not
     * sent, crossed-out rows are hidden). Every row carries the default
     * STANDARD condition; payment conditions are intentionally not
     * collected. The target resolves per row from the deep-link binding
     * or the picked nearby station combined with that row's fuel.
     */
    fun submitContributions() {
        if (previewPhoto || receipt?.developmentPreview == true) {
            _submit.value = SubmitState.Failed("photo.development-disabled"); return
        }
        if (submitting) return
        if (restoredReview != null) {
            recoverSavedReview()
            return
        }
        if (_gateBusy.value || pendingReceipt != null || pendingUri() != null ||
            _submit.value is SubmitState.Queued || _submit.value is SubmitState.Sent ||
            _submit.value is SubmitState.Partial || _processing.value ||
            (_conditional.value && !_defaultPriceConfirmed.value)) return
        val invalid = mutableSetOf<FuelProduct>()
        var wrongAmount = false
        val selected = FuelProduct.entries.filter { it !in _removedFuels.value }.mapNotNull { product ->
            val raw = _fuelAmounts.value[product].orEmpty()
            if (raw.isBlank()) return@mapNotNull null
            val confirmed = useCase.confirmManual(raw, product, DEFAULT_CONDITION, true)
                as? ConfirmPriceCaptureUseCase.ConfirmOutcome.Confirmed
            val target = resolveRowTarget(product)
            if (confirmed == null) wrongAmount = true
            if (confirmed == null || target == null) { invalid += product; null }
            else Triple(confirmed, target, product)
        }
        _fuelErrors.value = invalid
        if (invalid.isNotEmpty() || selected.isEmpty()) {
            _submit.value = if (wrongAmount) SubmitState.InvalidAmount else SubmitState.NoTarget
            return
        }
        val permission = receipt
        val photo = _photoId.value
        val now = System.currentTimeMillis()
        if (permission == null || photo == null || !captureGate.isCurrent(permission) ||
            now >= permission.expiresAtMillis ||
            !receiptCameraWindowOpen(originalCapturedAtMillis, permission.issuedAtMillis, permission.cameraExpiresAtMillis) ||
            selected.any { it.second.stationId != permission.stationId }) {
            _submit.value = SubmitState.Failed("photo.review-unavailable")
            return
        }
        val capturedAt = originalCapturedAtMillis
        val evaluationRevision = _photoEvaluation.value?.takeIf {
            it.captureId == permission.captureId && it.photoId == photo && it.selected
        }?.revision
        submitting = true
        _submit.value = SubmitState.Submitting
        viewModelScope.launch {
            try {
                val scope = ContributionScope(permission.ownerScope, permission.origin)
                val currentRevision = evaluationRevision?.takeIf { revision ->
                    withContext(Dispatchers.IO) { trainingConsent?.canQueuePhotoEvaluation(scope, revision) == true }
                }
                val context = PhotoContributionContext(
                    permission.captureId, permission.expiresAtMillis, permission.ownerScope, permission.origin, currentRevision,
                )
                val requests = selected.map { (confirmed, target, product) ->
                    EnqueueContributionUseCase.Request(
                        clientSubmissionId = reviewCommandId(permission.captureId, product),
                        stationId = target.stationId, fuelProduct = confirmed.product,
                        amountMilliBrl = confirmed.candidate.priceMilli, conditionKind = confirmed.conditionKind,
                        capturedAtMillis = capturedAt, photoId = photo, photoContext = context,
                        unit = when (product) { FuelProduct.CNG -> "M3"; FuelProduct.LPG_P13 -> "KG_13"; else -> "L" },
                    )
                }
                when (val result = enqueue.invokeReview(requests)) {
                    EnqueueReviewOutcome.Disabled -> _submit.value = SubmitState.Disabled
                    is EnqueueReviewOutcome.Queued -> {
                        rememberConfirmedReview(photo, result.commands.map { it.commandId }, result.historical)
                        watchSubmitted(submittedIds)
                    }
                }
            } catch (cancelled: CancellationException) { throw cancelled }
            catch (_: Exception) { _submit.value = SubmitState.Failed("photo.review-unavailable") }
            finally { submitting = false }
        }
    }

    private fun resolveRowTarget(product: FuelProduct): ContributionTarget? {
        val bound = _target.value
        val stationId = bound?.stationId ?: _pickedStationId.value ?: return null
        return runCatching {
            ContributionTarget.create(stationId, WireFuelMapper.toWire(product))
        }.getOrNull()
    }

    /**
     * P37-T02 — submit result for the confirmed capture. `null` until
     * the first submit attempt. A transient network failure stays
     * `Failed` (outbox retry owns recovery); it never becomes accepted.
     */
    sealed interface SubmitState {
        data object NoTarget : SubmitState

        /** At least one row holds something that is not a plausible price; [fuelErrors] names the rows. */
        data object InvalidAmount : SubmitState
        data object FuelMismatch : SubmitState
        data object Disabled : SubmitState
        data object Submitting : SubmitState
        data class Queued(val historical: Boolean, val count: Int = 1, val retrying: Boolean = false) : SubmitState
        data class Partial(val sent: Int, val reason: String) : SubmitState
        data class Failed(val reason: String) : SubmitState
        data class Sent(val count: Int, val pendingValidation: Boolean = false) : SubmitState
    }

    /** Legacy nearby diagnostic; never authorizes ordinary camera capture. */
    companion object {
        const val MIN_STATION_AREA_METERS: Double = 150.0
        const val DEFAULT_CONDITION: String = "STANDARD"
        private const val LOCATED_RECEIPT_WAIT_MILLIS = 3_000L

        fun isInsideStationArea(distanceMeters: Double?): Boolean =
            distanceMeters != null && distanceMeters.isFinite() && distanceMeters in 0.0..MIN_STATION_AREA_METERS
    }

    private val _submit = MutableStateFlow<SubmitState?>(savedState.get<Int>("queuedCount")?.let { SubmitState.Queued(false, it) })
    val submit: StateFlow<SubmitState?> = _submit.asStateFlow()

    /**
     * Command ids of the last submitted review, watched until every row
     * has a server receipt or rejection. Receipt is distinct from validation.
     * Survives process death without resubmitting the review.
     */
    internal var submittedIds: List<String> =
        savedState.get<ArrayList<String>>("submittedIds")?.toList() ?: emptyList()
        private set
    private var statusPoller: kotlinx.coroutines.Job? = null
    private var restoredReview = receipt?.takeIf { _reviewUri.value != null && _photoId.value != null }
    private val _restoringReview = MutableStateFlow(false)
    internal val restoringReview = _restoringReview.asStateFlow()

    init {
        if (_submit.value is SubmitState.Queued && submittedIds.isNotEmpty() && _reviewUri.value != null) {
            restoredReview = null
            watchSubmitted(submittedIds)
        } else {
            recoverSavedReview()
        }
    }

    private fun reviewCommandId(captureId: String, product: FuelProduct): String =
        "$captureId:${WireFuelMapper.toWire(product)}"

    private fun rememberConfirmedReview(photo: String, ids: List<String>, historical: Boolean = false) {
        clearPhotoEvaluation()
        queuedPhotoIds += photo
        savedState["queuedPhotoIds"] = ArrayList(queuedPhotoIds)
        submittedIds = ids
        savedState["submittedIds"] = ArrayList(ids)
        savedState["queuedCount"] = ids.size
        _submit.value = SubmitState.Queued(historical, ids.size)
    }

    /** Room may have committed while the last SavedState snapshot still held an editable draft. */
    private fun recoverSavedReview() {
        val original = restoredReview ?: return
        val photo = _photoId.value ?: return
        if (receipt !== original || _reviewUri.value == null) {
            restoredReview = null
            _restoringReview.value = false
            return
        }
        submitting = true
        _restoringReview.value = true
        _submit.value = null
        viewModelScope.launch {
            try {
                val scope = ContributionScope(original.ownerScope, original.origin)
                val ids = FuelProduct.entries.map { reviewCommandId(original.captureId, it) }
                val recovered = ownedContributions.byCommands(ids, scope)
                if (receipt !== original || _photoId.value != photo || _reviewUri.value == null) {
                    restoredReview = null
                    return@launch
                }
                if (!captureGate.isCurrent(original)) {
                    _submit.value = SubmitState.Failed("photo.review-unavailable")
                    return@launch
                }
                restoredReview = null
                if (recovered.isNotEmpty()) {
                    val confirmedIds = recovered.map { it.commandId }
                    rememberConfirmedReview(photo, confirmedIds)
                    if (!showSubmittedStatus(confirmedIds, recovered)) watchSubmitted(confirmedIds)
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                _submit.value = SubmitState.Failed("photo.review-unavailable")
            } finally {
                submitting = false
                _restoringReview.value = restoredReview != null
            }
        }
    }

    /**
     * Watches local durable receipts immediately, then on a bounded schedule.
     * Returning to the community never cancels the durable upload worker.
     */
    private fun watchSubmitted(ids: List<String>) {
        if (ids.isEmpty()) return
        statusPoller?.cancel()
        val uri = _reviewUri.value
        val scope = receipt?.let { runCatching { ContributionScope(it.ownerScope, it.origin) }.getOrNull() }
        statusPoller = viewModelScope.launch {
            repeat(300) {
                if (_submit.value !is SubmitState.Queued || _reviewUri.value != uri) return@launch
                val statuses = try {
                    ownedContributions.byCommands(ids, scope)
                } catch (cancelled: CancellationException) {
                    throw cancelled
                } catch (_: Exception) {
                    emptyList()
                }
                if (_submit.value !is SubmitState.Queued || _reviewUri.value != uri) return@launch
                if (showSubmittedStatus(ids, statuses)) return@launch
                kotlinx.coroutines.delay(2_000)
            }
        }
    }

    /** Returns true once a terminal feedback state was published. */
    private fun showSubmittedStatus(ids: List<String>, statuses: List<OwnedContributionStatus>): Boolean {
        val mine = statuses.filter { it.commandId in ids }
        if (mine.size < ids.size) return false
        val received = mine.count { it.state == com.anpfuel.domain.contribution.ContributionState.Accepted ||
            it.state == com.anpfuel.domain.contribution.ContributionState.Pending }
        val rejected = mine.filter { it.state == com.anpfuel.domain.contribution.ContributionState.Rejected }
        _submit.value = when {
            received == ids.size -> SubmitState.Sent(ids.size,
                mine.any { it.state == com.anpfuel.domain.contribution.ContributionState.Pending })
            rejected.isNotEmpty() && received + rejected.size == ids.size ->
                SubmitState.Partial(received, rejected.firstNotNullOfOrNull { it.reason } ?: "contribution.rejected")
            else -> {
                val queued = _submit.value as? SubmitState.Queued ?: return false
                _submit.value = queued.copy(retrying = mine.any {
                    (it.state as? com.anpfuel.domain.contribution.ContributionState.Queued)?.retryable == true })
                return false
            }
        }
        return true
    }

    fun bindTarget(stationId: String?, fuelProductWire: String?) {
        if ((_target.value?.stationId ?: pendingReceipt?.stationId ?: receipt?.stationId) != stationId) {
            generation++
            pendingReceipt = null
            receipt = null
            _gateBusy.value = false
            restoredReview = null
            _restoringReview.value = false
            clearPhotoEvaluation()
        }
        if (stationId == null) {
            _target.value = null
            _targetInvalid.value = false
            return
        }
        val resolved = runCatching {
            ContributionTarget.create(stationId, fuelProductWire ?: "GASOLINE_REGULAR")
        }.getOrNull()
        _target.value = resolved
        _targetInvalid.value = resolved == null
    }

    /**
     * P37-T02 — enqueues the confirmed capture to the durable outbox
     * with the bound canonical target. Requires the bound target and a
     * fuel match between target wire and confirmed product (prevents
     * cross-fuel misattribution); metadata-only when no photo is
     * attached, honestly labelled by the use case. Identity proof
     * travels at worker submit time through the contribution gateway.
     *
     * Community camera entry: when no station deep-link target is bound,
     * the contributor-picked nearby station combines with the confirmed
     * product wire by construction (no mismatch possible); the prepared
     * PhotoFlow entry travels as photo_id when a shot fit the budgets.
     */
    fun submitConfirmed() {
        if (previewPhoto || _reviewUri.value != null) { _submit.value = SubmitState.Failed("photo.review-required"); return }
        val confirmed = _state.value as? CaptureOcrUiState.Confirmed
        val target = _target.value ?: _pickedStationId.value?.let { stationId ->
            runCatching {
                ContributionTarget.create(stationId, WireFuelMapper.toWire(confirmed?.product ?: return@let null))
            }.getOrNull()
        }
        if (confirmed == null || target == null) {
            _submit.value = SubmitState.NoTarget
            return
        }
        val targetProduct = WireFuelMapper.fromWire(target.fuelProductWire).getOrNull()
        if (targetProduct != confirmed.product) {
            _submit.value = SubmitState.FuelMismatch
            return
        }
        viewModelScope.launch {
            val outcome = try {
                enqueue.invoke(
                    EnqueueContributionUseCase.Request(
                        clientSubmissionId = java.util.UUID.randomUUID().toString(),
                        stationId = target.stationId,
                        fuelProduct = confirmed.product,
                        amountMilliBrl = confirmed.candidate.priceMilli,
                        conditionKind = confirmed.conditionKind,
                        capturedAtMillis = System.currentTimeMillis(),
                        photoId = _photoId.value,
                    ),
                )
            } catch (error: Exception) {
                _submit.value = SubmitState.Failed(error.message ?: error.javaClass.simpleName)
                return@launch
            }
            _submit.value = when (outcome) {
                is EnqueueContributionOutcome.Disabled -> SubmitState.Disabled
                is EnqueueContributionOutcome.Queued -> SubmitState.Queued(outcome.historical)
            }
        }
    }

    /** Reviews one capture result: system-camera bytes already compressed via PhotoFlow. */
    fun onCaptureResult(cancelled: Boolean, ocrText: String?) {
        val outcome = useCase.start(
            ConfirmPriceCaptureUseCase.CaptureRequest(
                hasPermission = permissionHandler.hasCameraPermission(),
                cancelled = cancelled,
                ocrText = ocrText,
            ),
        )
        _state.value = outcome.toUiState()
    }

    /**
     * P21-T02 — confirms one OCR candidate with explicit approval plus
     * contributor-picked product and condition.
     */
    fun onConfirm(
        candidate: PortablePriceOcr.OcrCandidate?,
        product: FuelProduct?,
        conditionKind: String?,
        humanConfirmed: Boolean,
    ) {
        when (val outcome = useCase.confirm(candidate, product, conditionKind, humanConfirmed)) {
            is ConfirmPriceCaptureUseCase.ConfirmOutcome.Confirmed ->
                _state.value = CaptureOcrUiState.Confirmed(
                    outcome.candidate,
                    outcome.product,
                    outcome.conditionKind,
                )
            is ConfirmPriceCaptureUseCase.ConfirmOutcome.StillNeedsChoice ->
                _state.value = CaptureOcrUiState.NeedsConfirmation(
                    candidates = outcome.candidates,
                    lowConfidence = outcome.candidates.isEmpty() ||
                        outcome.candidates.any { useCase.isLowConfidence(it) },
                )
        }
    }

    /**
     * P21-T02 — confirms a human-typed price for empty/low-confidence OCR
     * sets. A failed parse keeps the current candidate list instead of
     * replacing it with an empty choice.
     */
    fun onConfirmManual(
        rawPrice: String?,
        product: FuelProduct?,
        conditionKind: String?,
        humanConfirmed: Boolean,
    ) {
        when (val outcome = useCase.confirmManual(rawPrice, product, conditionKind, humanConfirmed)) {
            is ConfirmPriceCaptureUseCase.ConfirmOutcome.Confirmed ->
                _state.value = CaptureOcrUiState.Confirmed(
                    outcome.candidate,
                    outcome.product,
                    outcome.conditionKind,
                )
            is ConfirmPriceCaptureUseCase.ConfirmOutcome.StillNeedsChoice -> {
                val current = _state.value
                if (current !is CaptureOcrUiState.NeedsConfirmation) {
                    _state.value = CaptureOcrUiState.NeedsConfirmation(
                        candidates = emptyList(),
                        lowConfidence = true,
                    )
                }
            }
        }
    }

    private fun initialState(): CaptureOcrUiState =
        if (!flagProvider.isEnabled()) CaptureOcrUiState.Disabled
        else CaptureOcrUiState.NeedsConfirmation(emptyList(), lowConfidence = true)

    private fun ConfirmPriceCaptureUseCase.StartOutcome.toUiState(): CaptureOcrUiState =
        when (this) {
            ConfirmPriceCaptureUseCase.StartOutcome.Disabled -> CaptureOcrUiState.Disabled
            ConfirmPriceCaptureUseCase.StartOutcome.PermissionDenied ->
                CaptureOcrUiState.PermissionDenied
            ConfirmPriceCaptureUseCase.StartOutcome.Cancelled -> CaptureOcrUiState.Cancelled
            is ConfirmPriceCaptureUseCase.StartOutcome.NeedsHumanChoice ->
                CaptureOcrUiState.NeedsConfirmation(
                    candidates = candidates,
                    lowConfidence = candidates.isEmpty() ||
                        candidates.any { useCase.isLowConfidence(it) },
                )
        }
}
