package com.anpfuel.app.ui.onboarding

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.app.location.DeviceCityFollowGate
import com.anpfuel.app.location.LocationPermissionHandler
import com.anpfuel.app.ui.weekpicker.WeekPickerSelectionPolicy
import com.anpfuel.application.error.AppError
import com.anpfuel.application.error.AppErrorResolver
import com.anpfuel.application.usecase.location.ResolveDeviceLocationOutcome
import com.anpfuel.application.usecase.location.ResolveDeviceLocationUseCase
import com.anpfuel.application.usecase.onboarding.CompleteLocationPromptUseCase
import com.anpfuel.application.usecase.onboarding.CompleteOnboardingResult
import com.anpfuel.application.usecase.onboarding.CompleteOnboardingUseCase
import com.anpfuel.application.usecase.onboarding.OnboardingSelectWeekAndSyncResult
import com.anpfuel.application.usecase.onboarding.OnboardingSelectWeekAndSyncUseCase
import com.anpfuel.application.usecase.sync.DiscoverSurveyWeekCatalogOutcome
import com.anpfuel.application.usecase.sync.DiscoverSurveyWeekCatalogUseCase
import com.anpfuel.domain.exception.DomainException
import com.anpfuel.domain.model.SurveyWeekCatalogEntry
import com.anpfuel.domain.repository.UserPreferencesRepository
import com.anpfuel.domain.valueobject.DeviceLocation
import com.anpfuel.domain.valueobject.SurveyWeekSelectionMode
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.Job
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch

enum class OnboardingStep {
    INTRO,
    WEEK_PICKER,
    SYNCING,
    LOCATION_PROMPT,
}

/** Intro pages in display order; the last one leads to the survey week choice. */
enum class OnboardingPage {
    PRICES,
    OFFLINE,
    CONTRIBUTE,
    PREMIUM,
    WEEK_CHOICE,
}

data class OnboardingUiState(
    val step: OnboardingStep = OnboardingStep.INTRO,
    val pageIndex: Int = 0,
    val pageCount: Int = OnboardingViewModel.PAGE_COUNT,
    val catalog: List<SurveyWeekCatalogEntry> = emptyList(),
    val isLoadingCatalog: Boolean = false,
    val catalogError: AppError? = null,
    val error: AppError? = null,
    val pendingWeekSelection: SurveyWeekCatalogEntry? = null,
    val pendingSelectionMode: SurveyWeekSelectionMode? = null,
    val pendingConfirmation: SurveyWeekCatalogEntry? = null,
    val isResolvingLocation: Boolean = false,
) {
    val isOnLastPage: Boolean
        get() = pageIndex == pageCount - 1

    val page: OnboardingPage
        get() = OnboardingPage.entries[pageIndex.coerceIn(0, OnboardingPage.entries.lastIndex)]
}

sealed interface OnboardingNavigation {
    data object ToHome : OnboardingNavigation
    data object ToLocation : OnboardingNavigation
}

@HiltViewModel
class OnboardingViewModel @Inject constructor(
    private val discoverSurveyWeekCatalogUseCase: DiscoverSurveyWeekCatalogUseCase,
    private val onboardingSelectWeekAndSyncUseCase: OnboardingSelectWeekAndSyncUseCase,
    private val completeOnboardingUseCase: CompleteOnboardingUseCase,
    private val completeLocationPromptUseCase: CompleteLocationPromptUseCase,
    private val resolveDeviceLocationUseCase: ResolveDeviceLocationUseCase,
    private val locationPermissionHandler: LocationPermissionHandler,
    private val userPreferencesRepository: UserPreferencesRepository,
    private val cityFollowGate: DeviceCityFollowGate? = null,
) : ViewModel() {

    private val _uiState = MutableStateFlow(OnboardingUiState())
    val uiState: StateFlow<OnboardingUiState> = _uiState.asStateFlow()

    // A save may finish between screen collectors during rotation. Deliver the destination once.
    private val navigationChannel = Channel<OnboardingNavigation>(Channel.BUFFERED)
    val navigation: Flow<OnboardingNavigation> = navigationChannel.receiveAsFlow()

    private val _locationPermissionRequest = MutableSharedFlow<Unit>(extraBufferCapacity = 1)
    val locationPermissionRequest: SharedFlow<Unit> = _locationPermissionRequest.asSharedFlow()

    private var catalogJob: Job? = null
    private var leaving = false

    fun onNextPage() {
        _uiState.update { state ->
            if (state.pageIndex < state.pageCount - 1) {
                state.copy(pageIndex = state.pageIndex + 1, error = null)
            } else {
                state
            }
        }
    }

    fun onPreviousPage() {
        _uiState.update { state ->
            if (state.pageIndex > 0) {
                state.copy(pageIndex = state.pageIndex - 1, error = null)
            } else {
                state
            }
        }
    }

    fun onPageSelected(index: Int) {
        _uiState.update { it.copy(pageIndex = index.coerceIn(0, it.pageCount - 1), error = null) }
    }

    /** Skips the remaining explanation pages; the week choice page still asks what to download. */
    fun onSkipIntro() {
        _uiState.update { it.copy(pageIndex = it.pageCount - 1, error = null) }
    }

    fun proceedToWeekPicker() {
        val current = _uiState.value
        if (leaving || current.isLoadingCatalog || current.step !in setOf(OnboardingStep.INTRO, OnboardingStep.WEEK_PICKER)) {
            return
        }
        // Recommend the newest week, but let the driver confirm a date before the first import.
        _uiState.value = OnboardingUiState(
            step = OnboardingStep.WEEK_PICKER,
            pageIndex = current.pageIndex,
            isLoadingCatalog = true,
        )
        catalogJob = viewModelScope.launch {
            val discovery = try {
                discoverSurveyWeekCatalogUseCase()
            } catch (error: DomainException) {
                DiscoverSurveyWeekCatalogOutcome.Failure(AppErrorResolver.fromThrowable(error))
            }
            if (!isActive) return@launch
            when (val outcome = discovery) {
                is DiscoverSurveyWeekCatalogOutcome.Success -> {
                    _uiState.update {
                        it.copy(
                            catalog = outcome.catalog,
                            isLoadingCatalog = false,
                            catalogError = null,
                        )
                    }
                }

                is DiscoverSurveyWeekCatalogOutcome.Failure -> {
                    _uiState.update {
                        it.copy(
                            isLoadingCatalog = false,
                            catalogError = outcome.error,
                        )
                    }
                }
            }
        }
    }

    fun retryCatalogDiscovery() {
        proceedToWeekPicker()
    }

    fun useLatestWeekAndSync() {
        val latestEntry = _uiState.value.catalog.firstOrNull() ?: return
        selectWeekAndSync(latestEntry, SurveyWeekSelectionMode.LATEST)
    }

    fun selectWeekAndSync(entry: SurveyWeekCatalogEntry) {
        if (!canSelect(entry)) return
        val catalog = _uiState.value.catalog
        if (WeekPickerSelectionPolicy.requiresConfirmation(catalog, entry)) {
            _uiState.update { it.copy(pendingConfirmation = entry) }
            return
        }

        val mode = if (WeekPickerSelectionPolicy.isLatestCatalogEntry(catalog, entry)) {
            SurveyWeekSelectionMode.LATEST
        } else {
            SurveyWeekSelectionMode.SPECIFIC
        }
        selectWeekAndSync(entry, mode)
    }

    fun confirmPendingWeek() {
        val entry = _uiState.value.pendingConfirmation ?: return
        _uiState.update { it.copy(pendingConfirmation = null) }
        selectWeekAndSync(entry, SurveyWeekSelectionMode.SPECIFIC)
    }

    fun dismissPendingConfirmation() {
        _uiState.update { it.copy(pendingConfirmation = null) }
    }

    fun retrySync() {
        val entry = _uiState.value.pendingWeekSelection ?: return
        val mode = _uiState.value.pendingSelectionMode ?: SurveyWeekSelectionMode.SPECIFIC
        selectWeekAndSync(entry, mode)
    }

    fun skipSync() {
        if (leaving || _uiState.value.step == OnboardingStep.SYNCING) return
        leaving = true
        catalogJob?.cancel()
        cityFollowGate?.claimPermissionPrompt()
        viewModelScope.launch {
            completeOnboardingUseCase.skipSync()
            navigationChannel.send(OnboardingNavigation.ToHome)
        }
    }

    fun backToIntro() {
        if (leaving || _uiState.value.step != OnboardingStep.WEEK_PICKER) return
        catalogJob?.cancel()
        _uiState.update { OnboardingUiState(pageIndex = it.pageIndex) }
    }

    fun onChooseManualLocation() {
        if (leaving || _uiState.value.isResolvingLocation) return
        leaving = true
        // Respect the manual path even when Home resumes behind the picker.
        cityFollowGate?.claimPermissionPrompt()
        viewModelScope.launch {
            completeLocationPromptUseCase()
            navigationChannel.send(OnboardingNavigation.ToLocation)
        }
    }

    fun onUseDeviceLocationClick() {
        if (leaving || _uiState.value.isResolvingLocation) {
            return
        }

        if (locationPermissionHandler.hasLocationPermission()) {
            locateDevice()
        } else {
            // B-BR-LOC-03: this is the session's location prompt; Explorar does not ask again.
            cityFollowGate?.claimPermissionPrompt()
            viewModelScope.launch {
                _locationPermissionRequest.emit(Unit)
            }
        }
    }

    fun onLocationPermissionGranted() = locateDevice()

    /** A phone without a cached position still gets one bounded fix before the manual list. */
    private fun locateDevice() {
        if (leaving || _uiState.value.isResolvingLocation) return
        _uiState.update { it.copy(isResolvingLocation = true) }
        viewModelScope.launch {
            val location = locationPermissionHandler.getLastKnownLocation()
                ?: locationPermissionHandler.getCurrentLocation()
            _uiState.update { it.copy(isResolvingLocation = false) }
            onResolveDeviceLocation(location)
        }
    }

    fun onLocationPermissionDenied() = onChooseManualLocation()

    fun onResolveDeviceLocation(location: DeviceLocation?) {
        if (leaving || _uiState.value.isResolvingLocation) return
        if (location == null) {
            onChooseManualLocation()
            return
        }
        _uiState.update { it.copy(isResolvingLocation = true) }
        viewModelScope.launch {
            when (resolveDeviceLocationUseCase(location)) {
                is ResolveDeviceLocationOutcome.Success -> {
                    completeLocationPromptUseCase()
                    _uiState.update { it.copy(isResolvingLocation = false) }
                    navigationChannel.send(OnboardingNavigation.ToHome)
                }

                ResolveDeviceLocationOutcome.MunicipalityNotInCatalog,
                ResolveDeviceLocationOutcome.SelectionRejected,
                ResolveDeviceLocationOutcome.RateLimited,
                ResolveDeviceLocationOutcome.NetworkError,
                ResolveDeviceLocationOutcome.InvalidGeocodeResponse,
                -> {
                    completeLocationPromptUseCase()
                    _uiState.update { it.copy(isResolvingLocation = false) }
                    navigationChannel.send(OnboardingNavigation.ToLocation)
                }
            }
        }
    }

    private fun canSelect(entry: SurveyWeekCatalogEntry): Boolean {
        val state = _uiState.value
        return !leaving && state.step == OnboardingStep.WEEK_PICKER &&
            !state.isLoadingCatalog && state.pendingConfirmation == null && entry in state.catalog
    }

    private fun selectWeekAndSync(
        entry: SurveyWeekCatalogEntry,
        selectionMode: SurveyWeekSelectionMode,
    ) {
        if (!canSelect(entry)) return
        // Close the tap window before launch, including on a retry.
        _uiState.update {
            it.copy(
                step = OnboardingStep.SYNCING,
                error = null,
                pendingConfirmation = null,
                pendingWeekSelection = entry,
                pendingSelectionMode = selectionMode,
            )
        }
        viewModelScope.launch {
            when (
                val result = onboardingSelectWeekAndSyncUseCase(
                    catalogEntry = entry,
                    selectionMode = selectionMode,
                )
            ) {
                is OnboardingSelectWeekAndSyncResult.SyncFailed -> {
                    _uiState.update {
                        it.copy(
                            step = OnboardingStep.WEEK_PICKER,
                            error = result.error,
                        )
                    }
                }

                is OnboardingSelectWeekAndSyncResult.Completed -> {
                    handleOnboardingCompletion(result.onboardingResult)
                }
            }
        }
    }

    private suspend fun handleOnboardingCompletion(onboardingResult: CompleteOnboardingResult) {
        when (onboardingResult) {
            CompleteOnboardingResult.Completed,
            CompleteOnboardingResult.AlreadyCompleted,
            -> navigateAfterCompletion()

            CompleteOnboardingResult.NotReady -> {
                _uiState.update {
                    it.copy(
                        step = OnboardingStep.WEEK_PICKER,
                        error = AppError.SyncNetworkError,
                    )
                }
            }

            CompleteOnboardingResult.Skipped -> {
                _uiState.update { it.copy(step = OnboardingStep.WEEK_PICKER) }
            }
        }
    }

    private suspend fun navigateAfterCompletion() {
        val preferences = userPreferencesRepository.getPreferences()
        when {
            !preferences.preferredMunicipality.isNullOrBlank() -> {
                _uiState.update { it.copy(step = OnboardingStep.SYNCING, error = null) }
                navigationChannel.send(OnboardingNavigation.ToHome)
            }

            preferences.locationPromptCompleted -> {
                _uiState.update { it.copy(step = OnboardingStep.SYNCING, error = null) }
                navigationChannel.send(OnboardingNavigation.ToLocation)
            }

            else -> {
                _uiState.update {
                    it.copy(
                        step = OnboardingStep.LOCATION_PROMPT,
                        error = null,
                        isResolvingLocation = false,
                    )
                }
            }
        }
    }

    companion object {
        val PAGE_COUNT = OnboardingPage.entries.size
    }
}
