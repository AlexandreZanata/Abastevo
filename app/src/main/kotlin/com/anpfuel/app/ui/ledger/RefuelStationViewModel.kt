package com.anpfuel.app.ui.ledger

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.application.usecase.community.GetCityCommunityFeedUseCase
import com.anpfuel.domain.discovery.ServerStation
import com.anpfuel.domain.repository.ServerStationGateway
import com.anpfuel.domain.roadcost.RoadCity
import com.anpfuel.domain.roadcost.RoadCostRepository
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

data class RefuelStationUi(
    /** IBGE code of the city being searched; null until one is known. */
    val cityCode: String? = null,
    val cityName: String? = null,
    /** The cities of the trip calculator: a refuel often happens away from home. */
    val cities: List<RoadCity>? = null,
    val citiesFailed: Boolean = false,
    val query: String = "",
    val stations: List<ServerStation> = emptyList(),
    val searching: Boolean = false,
    val failed: Boolean = false,
    /** Names learned here, by station ID. A saved entry keeps only the ID. */
    val names: Map<String, String> = emptyMap(),
)

/** B-BR-PR13: the optional station of a refuel, chosen by city and name instead of a typed ID. */
@HiltViewModel
class RefuelStationViewModel @Inject constructor(
    private val chosenCity: GetCityCommunityFeedUseCase,
    private val directory: ServerStationGateway,
    private val roads: RoadCostRepository,
) : ViewModel() {

    private val _state = MutableStateFlow(RefuelStationUi())
    val state: StateFlow<RefuelStationUi> = _state.asStateFlow()
    private var cityJob: Job? = null
    private var searchJob: Job? = null
    private var citiesJob: Job? = null

    /** The picker opened: the driver's own city comes first, and the last chosen one stays. */
    fun open() {
        if (_state.value.cityCode != null) return search("")
        cityJob?.cancel()
        cityJob = viewModelScope.launch {
            val city = quietly { chosenCity.city() } ?: return@launch
            _state.update { it.copy(cityCode = city.code, cityName = "${city.name} - ${city.state.abbreviation}") }
            search("")
        }
    }

    fun loadCities() {
        if (_state.value.cities != null || citiesJob?.isActive == true) return
        _state.update { it.copy(citiesFailed = false) }
        citiesJob = viewModelScope.launch {
            val cities = quietly { roads.cities() }?.takeIf { it.isNotEmpty() }
            _state.update { it.copy(cities = cities, citiesFailed = cities == null) }
        }
    }

    fun selectCity(city: RoadCity) {
        cityJob?.cancel()
        _state.update { it.copy(cityCode = city.ibge, cityName = "${city.name} - ${city.uf}") }
        search("")
    }

    /** Without a text the city's first stations; the server needs two letters to search. */
    fun search(typed: String) {
        searchJob?.cancel()
        val query = typed.take(MAX_QUERY_CHARS)
        val city = _state.value.cityCode
        val wanted = query.trim()
        val asks = city != null && wanted.length != 1
        _state.update { it.copy(query = query, stations = emptyList(), searching = asks, failed = false) }
        if (city == null || !asks) return
        searchJob = viewModelScope.launch {
            if (wanted.isNotEmpty()) delay(TYPING_PAUSE_MILLIS)
            val page = quietly { directory.search(city, wanted, PAGE) }
            _state.update {
                it.copy(
                    // The search also matches neighbours by address: only this city was asked for.
                    stations = page?.items.orEmpty().filter { station -> station.municipalityCode == city },
                    searching = false, failed = page == null,
                )
            }
        }
    }

    fun chosen(station: ServerStation) = learn(station)

    /** The name of the station that a saved entry points to. Offline the entry still says that it has one. */
    fun name(stationId: String) {
        if (stationId.isBlank() || stationId in _state.value.names) return
        viewModelScope.launch { quietly { directory.detail(stationId) }?.takeIf { it.stationId == stationId }?.let(::learn) }
    }

    private fun learn(station: ServerStation) {
        _state.update { it.copy(names = it.names + (station.stationId to station.displayName)) }
    }

    private suspend fun <T> quietly(read: suspend () -> T): T? = try {
        read()
    } catch (cancelled: CancellationException) {
        throw cancelled
    } catch (_: Exception) {
        null
    }

    private companion object {
        const val MAX_QUERY_CHARS = 100
        const val TYPING_PAUSE_MILLIS = 300L
        const val PAGE = 20
    }
}
