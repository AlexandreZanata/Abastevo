package com.anpfuel.app.ui.onboarding

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.app.location.DeviceCityFollowGate
import com.anpfuel.app.location.LocationPermissionHandler
import com.anpfuel.app.ui.weekpicker.WeekPickerSelectionPolicy
import com.anpfuel.application.usecase.location.ResolveDeviceLocationOutcome
import com.anpfuel.application.usecase.location.ResolveDeviceLocationUseCase
import com.anpfuel.application.usecase.onboarding.CompleteLocationPromptUseCase
import com.anpfuel.application.usecase.onboarding.CompleteOnboardingUseCase
import com.anpfuel.application.usecase.onboarding.FirstSurveyDownload
import com.anpfuel.application.usecase.onboarding.FirstSurveyPhase
import com.anpfuel.application.usecase.onboarding.FirstSurveyState
import com.anpfuel.domain.model.SurveyWeekCatalogEntry
import com.anpfuel.domain.repository.UserPreferencesRepository
import com.anpfuel.domain.valueobject.DeviceLocation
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
import kotlinx.coroutines.launch

enum class OnboardingStep {
    INTRO,
    SETUP,
}

/** Intro pages in display order; the last one leads to the city question. */
enum class OnboardingPage {
    PRICES,
    OFFLINE,
    CONTRIBUTE,
    PREMIUM,
    CITY,
}

data class OnboardingUiState(
    val step: OnboardingStep = OnboardingStep.INTRO,
    val pageIndex: Int = 0,
    val pageCount: Int = OnboardingViewModel.PAGE_COUNT,
    /** B-BR-FIRST-01: downloads beside the city question. */
    val survey: FirstSurveyState = FirstSurveyState(),
    val pendingConfirmation: SurveyWeekCatalogEntry? = null,
    val isResolvingLocation: Boolean = false,
    /** The device position is known and only the survey is missing. */
    val isWaitingForSurvey: Boolean = false,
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
    private val firstSurvey: FirstSurveyDownload,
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

    private var surveyStarted = false
    private var leaving = false
    private var locationJob: Job? = null

    /** Kept in memory while a failed survey is retried, so the driver never answers twice. */
    private var heldLocation: DeviceLocation? = null

    fun onNextPage() {
        _uiState.update { state ->
            if (state.pageIndex < state.pageCount - 1) {
                state.copy(pageIndex = state.pageIndex + 1)
            } else {
                state
            }
        }
    }

    fun onPreviousPage() {
        _uiState.update { state ->
            if (state.pageIndex > 0) {
                state.copy(pageIndex = state.pageIndex - 1)
            } else {
                state
            }
        }
    }

    fun onPageSelected(index: Int) {
        _uiState.update { it.copy(pageIndex = index.coerceIn(0, it.pageCount - 1)) }
    }

    /** Skips the remaining explanation pages; the last page still offers to start or to skip. */
    fun onSkipIntro() {
        _uiState.update { it.copy(pageIndex = it.pageCount - 1) }
    }

    /** Opens the city question and, once per first run, starts the newest survey beside it. */
    fun proceedToSetup() {
        if (leaving || _uiState.value.step == OnboardingStep.SETUP) return
        val firstVisit = !surveyStarted
        surveyStarted = true
        if (firstVisit) firstSurvey.start()
        _uiState.update { it.copy(step = OnboardingStep.SETUP, survey = firstSurvey.state.value) }
        viewModelScope.launch {
            if (firstVisit) {
                firstSurvey.state.collect { survey ->
                    _uiState.update { it.copy(survey = survey) }
                    leaveWhenTheCityIsKnown()
                }
            } else {
                leaveWhenTheCityIsKnown()
            }
        }
    }

    fun selectWeek(entry: SurveyWeekCatalogEntry) {
        val state = _uiState.value
        val catalog = state.survey.catalog
        if (leaving || state.step != OnboardingStep.SETUP || entry !in catalog) return
        if (WeekPickerSelectionPolicy.requiresConfirmation(catalog, entry) && entry != state.survey.selected) {
            _uiState.update { it.copy(pendingConfirmation = entry) }
        } else {
            useWeek(entry)
        }
    }

    fun confirmPendingWeek() {
        val entry = _uiState.value.pendingConfirmation ?: return
        _uiState.update { it.copy(pendingConfirmation = null) }
        useWeek(entry)
    }

    fun dismissPendingConfirmation() {
        _uiState.update { it.copy(pendingConfirmation = null) }
    }

    private fun useWeek(entry: SurveyWeekCatalogEntry) {
        firstSurvey.select(entry)
        resumeHeldLocation()
    }

    fun retrySurvey() {
        if (leaving) return
        firstSurvey.retry()
        resumeHeldLocation()
    }

    fun skipSync() {
        if (leaving) return
        leaving = true
        locationJob?.cancel()
        firstSurvey.cancel()
        cityFollowGate?.claimPermissionPrompt()
        viewModelScope.launch {
            completeOnboardingUseCase.skipSync()
            navigationChannel.send(OnboardingNavigation.ToHome)
        }
    }

    /** The week and its download stay as they are; only an unanswered question is dropped. */
    fun backToIntro() {
        if (leaving || _uiState.value.step != OnboardingStep.SETUP) return
        locationJob?.cancel()
        heldLocation = null
        _uiState.update {
            it.copy(
                step = OnboardingStep.INTRO,
                pendingConfirmation = null,
                isResolvingLocation = false,
                isWaitingForSurvey = false,
            )
        }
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
        locationJob = viewModelScope.launch {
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
        heldLocation = null
        _uiState.update {
            it.copy(isResolvingLocation = true, isWaitingForSurvey = firstSurvey.state.value.isRunning)
        }
        locationJob = viewModelScope.launch {
            // BR-006: a city is only saved against an imported survey.
            val survey = firstSurvey.awaitSettled()
            if (survey.phase == FirstSurveyPhase.FAILED || survey.phase == FirstSurveyPhase.NEEDS_CHOICE) {
                heldLocation = location
                _uiState.update { it.copy(isResolvingLocation = false, isWaitingForSurvey = false) }
                return@launch
            }
            _uiState.update { it.copy(isWaitingForSurvey = false) }
            val destination = when (resolveDeviceLocationUseCase(location)) {
                is ResolveDeviceLocationOutcome.Success -> OnboardingNavigation.ToHome

                ResolveDeviceLocationOutcome.MunicipalityNotInCatalog,
                ResolveDeviceLocationOutcome.SelectionRejected,
                ResolveDeviceLocationOutcome.RateLimited,
                ResolveDeviceLocationOutcome.NetworkError,
                ResolveDeviceLocationOutcome.InvalidGeocodeResponse,
                -> OnboardingNavigation.ToLocation
            }
            if (leaving) return@launch
            leaving = true
            completeLocationPromptUseCase()
            _uiState.update { it.copy(isResolvingLocation = false) }
            navigationChannel.send(destination)
        }
    }

    private fun resumeHeldLocation() {
        heldLocation?.let(::onResolveDeviceLocation)
    }

    /** A city restored before the first survey needs no question; the city in progress wins. */
    private suspend fun leaveWhenTheCityIsKnown() {
        if (firstSurvey.state.value.phase != FirstSurveyPhase.READY) return
        val known = !userPreferencesRepository.getPreferences().preferredMunicipality.isNullOrBlank()
        val state = _uiState.value
        if (!known || leaving || state.isResolvingLocation || state.step != OnboardingStep.SETUP) return
        leaving = true
        navigationChannel.send(OnboardingNavigation.ToHome)
    }

    companion object {
        val PAGE_COUNT = OnboardingPage.entries.size
    }
}
