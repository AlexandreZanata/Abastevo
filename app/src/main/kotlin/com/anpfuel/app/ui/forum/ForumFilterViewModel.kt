package com.anpfuel.app.ui.forum

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.application.usecase.forum.SubmitForumTopicUseCase
import com.anpfuel.domain.discovery.ServerStation
import com.anpfuel.domain.forum.ForumFeedFilters
import com.anpfuel.domain.repository.MunicipalityCatalogRepository
import com.anpfuel.domain.repository.ServerStationGateway
import com.anpfuel.domain.rule.MunicipalitySearchTextNormalizer
import com.anpfuel.domain.valueobject.BrazilianState
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/** A city of the national catalog, as the filter offers it. */
data class ForumCity(val ibge: Int, val name: String, val state: BrazilianState) {
    /** The name as it is searched and sorted, worked out once: the whole country has 5,571. */
    val key: String by lazy { MunicipalitySearchTextNormalizer.normalize(name) }
}

/** A station of the directory; [id] is what the feed filter sends. */
data class ForumStation(val id: String, val name: String, val address: String, val legalName: String? = null)

data class ForumFilterUiState(
    /** What the sheet shows; it reaches the feed only through "apply". */
    val draft: ForumFeedFilters = ForumFeedFilters(),
    val cityName: String? = null,
    val stationName: String? = null,
    val cityQuery: String = "",
    val cities: List<ForumCity> = emptyList(),
    val citiesLoading: Boolean = false,
    val stationQuery: String = "",
    val stations: List<ForumStation> = emptyList(),
    val stationsLoading: Boolean = false,
    val stationsFailed: Boolean = false,
)

/**
 * The names behind the forum's filters: the person picks a state, a city, a fuel and a station by
 * name, and the draft keeps the codes the feed expects.
 */
@HiltViewModel
class ForumFilterViewModel @Inject constructor(
    private val catalog: MunicipalityCatalogRepository,
    private val directory: ServerStationGateway,
) : ViewModel() {

    private val _state = MutableStateFlow(ForumFilterUiState())
    val state: StateFlow<ForumFilterUiState> = _state.asStateFlow()

    private var allCities: List<ForumCity> = emptyList()
    private var cityStations: List<ForumStation> = emptyList()
    private var wholeCityRead = false
    private val stationNames = mutableMapOf<String, String>()
    private var namesJob: Job? = null
    private var citiesJob: Job? = null
    private var stationsJob: Job? = null

    /** Starts over from the filters that are really active. */
    fun open(active: ForumFeedFilters) {
        stationsJob?.cancel()
        _state.value = ForumFilterUiState(draft = active, stationName = active.stationId?.let(stationNames::get))
        namesJob?.cancel()
        namesJob = viewModelScope.launch {
            active.municipalityIbge?.let { code ->
                val name = citiesOf(stateOfCity(code)).firstOrNull { it.ibge == code }?.name
                _state.update { if (it.draft.municipalityIbge == code) it.copy(cityName = name) else it }
            }
            val station = active.stationId
            if (station != null && stationNames[station] == null) {
                val name = quietly { directory.detail(station).displayName } ?: return@launch
                stationNames[station] = name
                _state.update { if (it.draft.stationId == station) it.copy(stationName = name) else it }
            }
        }
    }

    fun selectState(uf: String?) {
        val before = _state.value.draft
        val draft = before.withState(uf)
        if (draft == before) return
        stationsJob?.cancel()
        _state.update { it.copy(draft = draft, cityName = null, stationName = null) }
    }

    fun selectCity(city: ForumCity?) {
        val before = _state.value.draft
        val draft = before.withMunicipality(city?.state?.abbreviation, city?.ibge)
        stationsJob?.cancel()
        _state.update {
            it.copy(
                draft = draft,
                cityName = city?.name,
                stationName = if (draft.stationId == null) null else it.stationName,
            )
        }
    }

    fun selectFuel(fuel: String?) = _state.update { it.copy(draft = it.draft.copy(fuelProduct = fuel)) }

    fun selectStation(station: ForumStation?) {
        station?.let { stationNames[it.id] = it.name }
        _state.update { it.copy(draft = it.draft.copy(stationId = station?.id), stationName = station?.name) }
    }

    /** The cities of the drafted state, or of the whole country when none is chosen. */
    fun openCities() {
        citiesJob?.cancel()
        _state.update { it.copy(cityQuery = "", cities = emptyList(), citiesLoading = true) }
        val state = _state.value.draft.uf?.let(BrazilianState::fromAbbreviation)
        citiesJob = viewModelScope.launch {
            allCities = if (state != null) {
                citiesOf(state)
            } else {
                BrazilianState.entries.flatMap { citiesOf(it) }.sortedBy { it.key }
            }
            _state.update { it.copy(cities = matching(allCities, it.cityQuery), citiesLoading = false) }
        }
    }

    fun searchCities(query: String) {
        _state.update {
            it.copy(cityQuery = query.take(MAX_QUERY), cities = matching(allCities, query))
        }
    }

    /** Reads the drafted city's stations; a very large city is also searched on the server. */
    fun openStations() {
        val city = _state.value.draft.municipalityIbge?.toString() ?: return
        stationsJob?.cancel()
        cityStations = emptyList()
        wholeCityRead = false
        _state.update { it.copy(stationQuery = "", stations = emptyList(), stationsLoading = true, stationsFailed = false) }
        stationsJob = viewModelScope.launch {
            try {
                var cursor: String? = null
                var pages = 0
                do {
                    val page = directory.listInMunicipality(city, PAGE_SIZE, cursor)
                    cityStations = (cityStations + page.items.map { it.toForumStation() }).distinctBy { it.id }
                    cursor = page.nextCursor
                    pages++
                    _state.update { it.copy(stations = shown(cityStations, it.stationQuery)) }
                } while (cursor != null && pages < MAX_PAGES)
                wholeCityRead = cursor == null
                _state.update { it.copy(stationsLoading = false) }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                _state.update { it.copy(stationsLoading = false, stationsFailed = true) }
            }
        }
    }

    fun searchStations(query: String) {
        _state.update { it.copy(stationQuery = query.take(MAX_QUERY), stations = shown(cityStations, query)) }
        val city = _state.value.draft.municipalityIbge?.toString() ?: return
        val typed = query.trim()
        if (wholeCityRead || typed.length < 2) return
        stationsJob?.cancel()
        stationsJob = viewModelScope.launch {
            delay(SEARCH_PAUSE_MILLIS)
            _state.update { it.copy(stationsLoading = true, stationsFailed = false) }
            val plain = MunicipalitySearchTextNormalizer.normalize(typed)
            val found = listOf(typed, plain).distinctBy { it.lowercase() }
                .map { asked -> quietly { directory.search(city, asked, SEARCH_LIMIT).items.map { it.toForumStation() } } }
            cityStations = (cityStations + found.filterNotNull().flatten()).distinctBy { it.id }
            _state.update {
                it.copy(
                    stations = shown(cityStations, it.stationQuery),
                    stationsLoading = false,
                    stationsFailed = found.all { answer -> answer == null },
                )
            }
        }
    }

    private suspend fun citiesOf(state: BrazilianState?): List<ForumCity> {
        if (state == null) return emptyList()
        return quietly { catalog.getCatalogMunicipalities(state) }.orEmpty()
            .mapNotNull { entry -> entry.ibgeCode?.toIntOrNull()?.let { ForumCity(it, entry.municipality, state) } }
            .sortedBy { it.key }
    }

    private fun stateOfCity(ibge: Int): BrazilianState? {
        val prefix = ibge / IBGE_STATE_DIVISOR
        return SubmitForumTopicUseCase.VALID_UFS.entries.firstOrNull { it.value == prefix }
            ?.let { BrazilianState.fromAbbreviation(it.key) }
    }

    private fun matching(cities: List<ForumCity>, query: String): List<ForumCity> {
        val typed = MunicipalitySearchTextNormalizer.normalize(query)
        return cities.filter { typed in it.key }
    }

    private fun shown(stations: List<ForumStation>, query: String): List<ForumStation> = stations
        .filter { station ->
            listOfNotNull(station.name, station.legalName).any { MunicipalitySearchTextNormalizer.matches(it, query) }
        }
        .sortedBy { MunicipalitySearchTextNormalizer.normalize(it.name) }

    private fun ServerStation.toForumStation() = ForumStation(stationId, displayName, addressLine, legalName)

    private suspend fun <T> quietly(read: suspend () -> T): T? = try {
        read()
    } catch (cancelled: CancellationException) {
        throw cancelled
    } catch (_: Exception) {
        null
    }

    private companion object {
        const val PAGE_SIZE = 100
        const val MAX_PAGES = 5
        const val SEARCH_LIMIT = 50
        const val SEARCH_PAUSE_MILLIS = 300L
        const val MAX_QUERY = 100
        const val IBGE_STATE_DIVISOR = 100_000
    }
}
