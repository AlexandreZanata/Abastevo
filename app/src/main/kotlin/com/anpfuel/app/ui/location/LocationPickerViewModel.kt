package com.anpfuel.app.ui.location

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.app.location.DeviceCityFollowGate
import com.anpfuel.app.location.LocationPermissionHandler
import com.anpfuel.application.usecase.location.CatalogMunicipalityItem
import com.anpfuel.application.usecase.location.LocationSurveyWeekRequiredException
import com.anpfuel.application.usecase.location.PreferredLocation
import com.anpfuel.application.usecase.location.ResolveDeviceLocationOutcome
import com.anpfuel.application.usecase.location.ResolveDeviceLocationUseCase
import com.anpfuel.application.usecase.location.SearchMunicipalityOutcome
import com.anpfuel.application.usecase.location.SearchMunicipalityUseCase
import com.anpfuel.application.usecase.location.SelectLocationUseCase
import com.anpfuel.application.usecase.onboarding.FirstSurveyDownload
import com.anpfuel.application.usecase.onboarding.FirstSurveyPhase
import com.anpfuel.application.usecase.onboarding.FirstSurveyState
import com.anpfuel.domain.model.MunicipalitySearchResult
import com.anpfuel.domain.rule.MinimumSearchLengthRule
import com.anpfuel.domain.share.PublicWebLinks
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.DeviceLocation
import com.anpfuel.domain.valueobject.SurveyWeek
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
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

sealed interface LocationPickerStep {
    data object StateList : LocationPickerStep
    data class MunicipalityList(val state: BrazilianState) : LocationPickerStep
}

data class LocationPickerUiState(
    val isLoading: Boolean = true,
    val step: LocationPickerStep = LocationPickerStep.StateList,
    val states: List<BrazilianState> = emptyList(),
    val municipalities: List<CatalogMunicipalityItem> = emptyList(),
    val stateSearchQuery: String = "",
    val municipalitySearchQuery: String = "",
    /** UC-004: cities anywhere in Brazil that match what was typed in the first field. */
    val cityMatches: List<MunicipalitySearchResult> = emptyList(),
    val isSearchingCities: Boolean = false,
    val preferredLocation: PreferredLocation? = null,
    val isSaving: Boolean = false,
    val isResolvingLocation: Boolean = false,
    val locationResolveError: String? = null,
    val errorMessage: String? = null,
    val surveyWeek: SurveyWeek? = null,
    val municipalityAwaitingWeek: String? = null,
    /** B-BR-FIRST-01: the first survey, downloading while the driver looks for the city. */
    val firstSurvey: FirstSurveyState = FirstSurveyState(),
    /** A city or device position already given; it is saved as soon as that survey is ready. */
    val isAwaitingFirstSurvey: Boolean = false,
) {
    val municipalitiesEmpty: Boolean
        get() = step is LocationPickerStep.MunicipalityList && municipalities.isEmpty() && !isLoading
}

sealed interface LocationPickerNavigation {
    data object ToHome : LocationPickerNavigation
}

@HiltViewModel
class LocationPickerViewModel @Inject constructor(
    private val selectLocationUseCase: SelectLocationUseCase,
    private val resolveDeviceLocationUseCase: ResolveDeviceLocationUseCase,
    private val locationPermissionHandler: LocationPermissionHandler,
    private val cityFollowGate: DeviceCityFollowGate? = null,
    private val firstSurvey: FirstSurveyDownload? = null,
    private val searchMunicipality: SearchMunicipalityUseCase? = null,
) : ViewModel() {

    private val _uiState = MutableStateFlow(LocationPickerUiState())
    val uiState: StateFlow<LocationPickerUiState> = _uiState.asStateFlow()

    // A pending city can finish saving while rotation replaces the screen collector.
    private val navigationChannel = Channel<LocationPickerNavigation>(Channel.BUFFERED)
    val navigation: Flow<LocationPickerNavigation> = navigationChannel.receiveAsFlow()

    private val _locationPermissionRequest = MutableSharedFlow<Unit>(extraBufferCapacity = 1)
    val locationPermissionRequest: SharedFlow<Unit> = _locationPermissionRequest.asSharedFlow()

    /**
     * MEX-06 generation fencing: every catalog load cancels the previous
     * one, and only the latest generation may publish results. Obsolete
     * responses can neither replace current results nor surface stale
     * errors; cancellation itself never becomes an error message.
     */
    private var loadJob: Job? = null
    private var saveJob: Job? = null
    private var searchJob: Job? = null
    private var loadGeneration = 0

    private var municipalityAwaitingSurvey: String? = null
    private var locationAwaitingSurvey: DeviceLocation? = null

    init {
        loadStates()
        firstSurvey?.let { download ->
            viewModelScope.launch { download.state.collect(::onFirstSurveyChanged) }
        }
    }

    private fun onFirstSurveyChanged(survey: FirstSurveyState) {
        _uiState.update { it.copy(firstSurvey = survey) }
        if (survey.holdsCityChoice) return
        val municipality = municipalityAwaitingSurvey
        val location = locationAwaitingSurvey
        stopAwaitingFirstSurvey()
        val state = (_uiState.value.step as? LocationPickerStep.MunicipalityList)?.state
        when {
            location != null -> resolveDeviceLocation(location)
            state == null -> Unit
            municipality != null && survey.phase == FirstSurveyPhase.READY -> loadMunicipalities(state, municipality)
            municipality != null -> awaitSurveyWeek(municipality)
            survey.phase == FirstSurveyPhase.READY -> refreshAvailability(state, survey.selected?.surveyWeek)
        }
    }

    /** The list on screen keeps its place; only what each city has in the new survey changes. */
    private fun refreshAvailability(state: BrazilianState, ready: SurveyWeek?) {
        val ticket = loadGeneration
        val current = _uiState.value
        if (current.isLoading || (current.surveyWeek != null && current.surveyWeek == ready)) return
        viewModelScope.launch {
            val result = runCatching { selectLocationUseCase.getMunicipalities(state) }
                .onFailure { if (it is CancellationException) throw it }
                .getOrNull() ?: return@launch
            if (ticket != loadGeneration || result.state != state) return@launch
            _uiState.update { it.copy(municipalities = result.municipalities, surveyWeek = result.surveyWeek) }
        }
    }

    fun retryFirstSurvey() {
        firstSurvey?.retry()
    }

    /** Back from the waiting screen: the list and the search are still there. */
    fun stopAwaitingFirstSurvey() {
        municipalityAwaitingSurvey = null
        locationAwaitingSurvey = null
        _uiState.update { it.copy(isAwaitingFirstSurvey = false) }
    }

    /** Another week instead of the one that failed, for the city already chosen. */
    fun chooseWeekInstead() {
        val municipality = municipalityAwaitingSurvey ?: return
        stopAwaitingFirstSurvey()
        awaitSurveyWeek(municipality)
    }

    fun onStateSearchQueryChange(query: String) {
        _uiState.update { it.copy(stateSearchQuery = query) }
        searchCities(query)
    }

    private fun searchCities(query: String) {
        searchJob?.cancel()
        val search = searchMunicipality
        if (search == null || !MinimumSearchLengthRule.isSearchAllowed(query)) {
            _uiState.update { it.copy(cityMatches = emptyList(), isSearchingCities = false) }
            return
        }
        _uiState.update { it.copy(isSearchingCities = true) }
        searchJob = viewModelScope.launch {
            delay(SEARCH_DEBOUNCE_MILLIS)
            // The state list still answers when the city index cannot.
            val outcome = runCatching { search.search(query) }
                .onFailure { if (it is CancellationException) throw it }
                .getOrNull()
            val matches = (outcome as? SearchMunicipalityOutcome.Success)?.results.orEmpty()
            _uiState.update { it.copy(cityMatches = matches, isSearchingCities = false) }
        }
    }

    /** Same checks as the city list, which stays underneath filtered to this city. */
    fun onCityMatchSelected(match: MunicipalitySearchResult) {
        if (_uiState.value.step != LocationPickerStep.StateList) return
        _uiState.update { it.copy(municipalities = emptyList(), municipalitySearchQuery = match.municipality) }
        loadMunicipalities(match.state, match.municipality)
    }

    fun onMunicipalitySearchQueryChange(query: String) {
        _uiState.update { it.copy(municipalitySearchQuery = query) }
    }

    private fun beginStep(
        step: LocationPickerStep,
        loading: Boolean = true,
        retainSearch: Boolean = false,
    ): Int {
        val ticket = ++loadGeneration
        loadJob?.cancel()
        saveJob?.cancel()
        stopAwaitingFirstSurvey()
        _uiState.update {
            it.copy(
                step = step,
                isLoading = loading,
                isSaving = false,
                errorMessage = null,
                municipalityAwaitingWeek = null,
                surveyWeek = null,
                municipalities = if (retainSearch) it.municipalities else emptyList(),
                municipalitySearchQuery = if (retainSearch) it.municipalitySearchQuery else "",
            )
        }
        return ticket
    }

    fun loadStates() {
        val ticket = beginStep(LocationPickerStep.StateList)
        loadJob = viewModelScope.launch {
            runCatching {
                val preferred = selectLocationUseCase.getPreferredLocation()
                val result = selectLocationUseCase.getStatesWithData()
                if (ticket == loadGeneration) {
                    _uiState.update {
                        it.copy(
                            isLoading = false,
                            states = result.states.sortedBy { state -> state.abbreviation },
                            preferredLocation = preferred,
                        )
                    }
                }
            }.onFailure { error ->
                if (error is CancellationException) {
                    throw error
                }
                if (ticket == loadGeneration) {
                    _uiState.update {
                        it.copy(isLoading = false, errorMessage = error.message ?: error.javaClass.simpleName)
                    }
                }
            }
        }
    }

    fun onStateSelected(state: BrazilianState) {
        loadMunicipalities(state)
    }

    fun onWeekPickerDismissed() {
        _uiState.update { it.copy(municipalityAwaitingWeek = null) }
    }

    fun onWeekSelected() {
        val current = _uiState.value
        val state = (current.step as? LocationPickerStep.MunicipalityList)?.state ?: return
        val pending = current.municipalityAwaitingWeek ?: return
        // Confirm against the imported summary and the current catalog, never the sheet event alone.
        loadMunicipalities(state, pending)
    }

    private var sharedCityOpened = false

    fun openSharedCity(uf: String, slug: String) {
        if (sharedCityOpened || slug.length !in 1..128 || !slug.matches(Regex("[a-z0-9]+(-[a-z0-9]+)*"))) return
        val state = BrazilianState.fromAbbreviation(uf) ?: return
        sharedCityOpened = true
        loadMunicipalities(state, sharedSlug = slug)
    }

    private fun loadMunicipalities(state: BrazilianState, pending: String? = null, sharedSlug: String? = null) {
        val ticket = beginStep(LocationPickerStep.MunicipalityList(state), retainSearch = pending != null)
        loadJob = viewModelScope.launch {
            runCatching {
                val result = selectLocationUseCase.getMunicipalities(state)
                if (ticket == loadGeneration) {
                    if (result.state != state) {
                        _uiState.update { it.copy(isLoading = false) }
                        return@launch
                    }
                    val shared = sharedSlug?.let { slug ->
                        result.municipalities.singleOrNull { PublicWebLinks.slug(it.municipality) == slug }
                    }
                    _uiState.update {
                        it.copy(
                            isLoading = false,
                            municipalitySearchQuery = shared?.municipality ?: it.municipalitySearchQuery,
                            municipalities = result.municipalities,
                            surveyWeek = result.surveyWeek,
                        )
                    }
                    if (pending != null) chooseMunicipality(pending, confirmed = true)
                }
            }.onFailure { error ->
                if (error is CancellationException) {
                    throw error
                }
                if (ticket == loadGeneration) {
                    _uiState.update {
                        it.copy(isLoading = false, errorMessage = error.message ?: error.javaClass.simpleName)
                    }
                }
            }
        }
    }

    fun onBackToStates() {
        beginStep(LocationPickerStep.StateList, loading = false)
    }

    fun onMunicipalitySelected(municipality: String) = chooseMunicipality(municipality, confirmed = false)

    /** [confirmed] means the list was just read again for this city, so a missing survey is real. */
    private fun chooseMunicipality(municipality: String, confirmed: Boolean) {
        val current = _uiState.value
        val state = (current.step as? LocationPickerStep.MunicipalityList)?.state ?: return
        if (current.isLoading || current.isSaving || current.municipalityAwaitingWeek != null ||
            current.municipalities.none { it.municipality == municipality }
        ) return
        val survey = firstSurvey?.state?.value
        // Also when another week is already here: the driver chose the one still downloading.
        if (survey?.holdsCityChoice == true) {
            municipalityAwaitingSurvey = municipality
            _uiState.update { it.copy(isAwaitingFirstSurvey = true) }
            return
        }
        if (current.surveyWeek == null) {
            if (survey?.phase == FirstSurveyPhase.READY && !confirmed) {
                loadMunicipalities(state, municipality)
            } else {
                awaitSurveyWeek(municipality)
            }
            return
        }

        val ticket = loadGeneration
        _uiState.update { it.copy(isSaving = true, errorMessage = null) }
        saveJob = viewModelScope.launch {
            try {
                selectLocationUseCase.selectLocation(state = state, municipality = municipality)
                if (ticket != loadGeneration) return@launch
                // B-BR-LOC-03: a city picked by hand is not overwritten by city follow this session.
                cityFollowGate?.suppressForSession()
                _uiState.update { it.copy(isSaving = false) }
                navigationChannel.send(LocationPickerNavigation.ToHome)
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: LocationSurveyWeekRequiredException) {
                if (ticket == loadGeneration) awaitSurveyWeek(municipality)
            } catch (error: Exception) {
                if (ticket == loadGeneration) {
                    _uiState.update {
                        it.copy(isSaving = false, errorMessage = error.message ?: error.javaClass.simpleName)
                    }
                }
            }
        }
    }

    private fun awaitSurveyWeek(municipality: String) {
        _uiState.update {
            it.copy(isSaving = false, errorMessage = null, surveyWeek = null, municipalityAwaitingWeek = municipality)
        }
    }

    fun onUseCurrentLocationClick() {
        if (_uiState.value.isResolvingLocation) {
            return
        }

        _uiState.update { it.copy(locationResolveError = null) }

        if (locationPermissionHandler.hasLocationPermission()) {
            locateDevice()
        } else {
            viewModelScope.launch {
                _locationPermissionRequest.emit(Unit)
            }
        }
    }

    fun onLocationPermissionGranted() = locateDevice()

    /** A phone without a cached position still gets one bounded fix before the error. */
    private fun locateDevice() {
        if (_uiState.value.isResolvingLocation) return
        _uiState.update { it.copy(isResolvingLocation = true, locationResolveError = null) }
        viewModelScope.launch {
            val location = locationPermissionHandler.getLastKnownLocation()
                ?: locationPermissionHandler.getCurrentLocation()
            _uiState.update { it.copy(isResolvingLocation = false) }
            resolveDeviceLocation(location)
        }
    }

    fun onLocationPermissionDenied() {
        // Permission denied — user must choose manually
    }

    private fun resolveDeviceLocation(location: DeviceLocation?) {
        if (_uiState.value.isResolvingLocation) {
            return
        }

        if (location == null) {
            _uiState.update {
                it.copy(locationResolveError = "location_current_failed")
            }
            return
        }

        // BR-006: the position is kept in memory until there is a survey to save the city against.
        if (firstSurvey?.state?.value?.holdsCityChoice == true) {
            locationAwaitingSurvey = location
            _uiState.update { it.copy(isAwaitingFirstSurvey = true) }
            return
        }

        viewModelScope.launch {
            _uiState.update { it.copy(isResolvingLocation = true, locationResolveError = null) }

            when (resolveDeviceLocationUseCase(location)) {
                is ResolveDeviceLocationOutcome.Success -> {
                    _uiState.update { it.copy(isResolvingLocation = false) }
                    navigationChannel.send(LocationPickerNavigation.ToHome)
                }

                ResolveDeviceLocationOutcome.MunicipalityNotInCatalog,
                ResolveDeviceLocationOutcome.SelectionRejected,
                ResolveDeviceLocationOutcome.RateLimited,
                ResolveDeviceLocationOutcome.NetworkError,
                ResolveDeviceLocationOutcome.InvalidGeocodeResponse,
                -> {
                    _uiState.update {
                        it.copy(
                            isResolvingLocation = false,
                            locationResolveError = "location_current_failed",
                        )
                    }
                }
            }
        }
    }

    private companion object {
        const val SEARCH_DEBOUNCE_MILLIS = 300L
    }
}
