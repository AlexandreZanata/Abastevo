package com.anpfuel.app.ui.notifications

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.application.usecase.community.GetCityCommunityFeedUseCase
import com.anpfuel.application.usecase.notification.PriceRadars
import com.anpfuel.application.usecase.notification.RadarCoverage
import com.anpfuel.application.usecase.notification.RadarSave
import com.anpfuel.application.usecase.notification.ReadRadarCoverageUseCase
import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.map.saved.SavedOwner
import com.anpfuel.domain.radar.PriceRadar
import com.anpfuel.domain.radar.PriceRadarRule
import com.anpfuel.domain.radar.RadarAccount
import com.anpfuel.domain.repository.MunicipalityCatalogRepository
import com.anpfuel.domain.roadcost.RoadCity
import com.anpfuel.domain.roadcost.RoadCostRepository
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.FuelProduct
import dagger.hilt.android.lifecycle.HiltViewModel
import java.math.BigDecimal
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

enum class RadarProblem { NOT_SAVED, FULL, NOT_REMOVED }

/** What the person has chosen and typed in the editor. */
data class RadarDraft(
    /** The saved radar that is being changed, or null for a new one. */
    val edited: PriceRadar? = null,
    val city: FeedCity? = null,
    val fuel: FuelProduct = FuelProduct.GASOLINE_REGULAR,
    val price: String = "",
    /** What the ANP survey has for [city] and [fuel]; null while it is read. */
    val coverage: RadarCoverage? = null,
    /** A save or a removal is running. */
    val busy: Boolean = false,
    val problem: RadarProblem? = null,
) {
    /** A price that one more digit completes, such as "5,", is still being typed. */
    val priceInvalid: Boolean
        get() = price.isNotEmpty() && PriceRadarRule.parseLimit(price) == null && PriceRadarRule.parseLimit(price + "0") == null

    /** Null while something is missing. */
    val radar: PriceRadar? get() = city?.let { city -> PriceRadarRule.parseLimit(price)?.let { PriceRadar(city, fuel, it) } }
}

data class PriceRadarUiState(
    val loaded: Boolean = false,
    val radars: List<PriceRadar> = emptyList(),
    /** Whether the account can save. Null while the server has not said. */
    val premium: Boolean? = null,
    val draft: RadarDraft? = null,
    /** The cities of the trip calculator. */
    val cities: List<RoadCity>? = null,
    val citiesFailed: Boolean = false,
    /** A radar was just saved: the moment to ask for the notification permission. */
    val askPermission: Boolean = false,
) {
    val paused: Boolean get() = radars.isNotEmpty() && premium == false
    val full: Boolean get() = radars.size >= PriceRadarRule.MOST_SAVED
}

/** B-BR-NOTIF-11 — the radars of the account and the editor, which anybody can open. */
@HiltViewModel
class PriceRadarViewModel @Inject constructor(
    private val radars: PriceRadars,
    private val account: RadarAccount,
    private val coverage: ReadRadarCoverageUseCase,
    private val chosenCity: GetCityCommunityFeedUseCase,
    private val catalog: MunicipalityCatalogRepository,
    private val roads: RoadCostRepository,
) : ViewModel() {

    private val _state = MutableStateFlow(PriceRadarUiState())
    val state: StateFlow<PriceRadarUiState> = _state.asStateFlow()
    private var owner: SavedOwner? = null
    private var refreshJob: Job? = null
    private var cityJob: Job? = null
    private var citiesJob: Job? = null
    private var coverageJob: Job? = null

    /** Called whenever the screen comes back, so a sign-in or a purchase shows at once. */
    fun refresh() {
        refreshJob?.cancel()
        refreshJob = viewModelScope.launch {
            val before = owner
            val now = account.current()
            val saved = radars.list()
            owner = now
            _state.update {
                it.copy(
                    loaded = true,
                    radars = saved,
                    premium = if (now == null) false else it.premium.takeIf { now == before },
                    // What one account typed is never shown to another. A guest who signs in keeps the draft.
                    draft = it.draft.takeIf { before == null || now == before },
                )
            }
            verifyPremium()
        }
    }

    /** Tells whether the radars are paused and whether the editor can save. Otherwise the server is not asked. */
    private suspend fun verifyPremium() {
        val current = owner ?: return
        if (_state.value.radars.isEmpty() && _state.value.draft == null) return
        // Without an answer the last one of this account still counts.
        val permitted = quietly { account.permitted(current) } ?: return
        _state.update { it.copy(premium = permitted) }
    }

    fun create() {
        if (_state.value.full) return
        open(RadarDraft())
        cityJob = viewModelScope.launch {
            val city = quietly { chosenCity.city() } ?: return@launch
            change { it.copy(city = city) }
            readCoverage()
        }
    }

    fun edit(radar: PriceRadar) {
        open(RadarDraft(edited = radar, city = radar.city, fuel = radar.fuel, price = typed(radar.limitMilliBrl)))
        readCoverage()
    }

    private fun open(draft: RadarDraft) {
        cityJob?.cancel()
        coverageJob?.cancel()
        _state.update { it.copy(draft = draft) }
        // The person may have bought Premium somewhere else since the last answer.
        if (_state.value.premium != true) viewModelScope.launch { verifyPremium() }
    }

    fun close() {
        if (_state.value.draft?.busy == true) return
        cityJob?.cancel()
        coverageJob?.cancel()
        _state.update { it.copy(draft = null) }
    }

    fun loadCities() {
        if (_state.value.cities != null || citiesJob?.isActive == true) return
        _state.update { it.copy(citiesFailed = false) }
        citiesJob = viewModelScope.launch {
            val cities = quietly { roads.cities() }?.takeIf { it.isNotEmpty() }
            _state.update { it.copy(cities = cities, citiesFailed = cities == null) }
        }
    }

    fun selectCity(chosen: RoadCity) {
        val state = BrazilianState.fromAbbreviation(chosen.uf) ?: return
        cityJob?.cancel()
        cityJob = viewModelScope.launch {
            // The app's own name of the city, so a radar reads the same however the city was chosen.
            val name = quietly { catalog.getCatalogMunicipalities(state).firstOrNull { it.ibgeCode == chosen.ibge }?.municipality }
            change { it.copy(city = FeedCity(chosen.ibge, state, name ?: chosen.name)) }
            readCoverage()
        }
    }

    fun selectFuel(fuel: FuelProduct) {
        change { it.copy(fuel = fuel) }
        readCoverage()
    }

    fun changePrice(price: String) = change { it.copy(price = price.take(MAX_PRICE_CHARS)) }

    /** Free for anybody, also without an account. */
    fun readCoverage() {
        coverageJob?.cancel()
        val asked = _state.value.draft ?: return
        val city = asked.city ?: return
        updateDraft { it.copy(coverage = null) }
        coverageJob = viewModelScope.launch {
            val answer = coverage(city, asked.fuel)
            updateDraft { if (it.city == city && it.fuel == asked.fuel) it.copy(coverage = answer) else it }
        }
    }

    fun save() {
        val draft = _state.value.draft ?: return
        val radar = draft.radar ?: return
        if (draft.busy || _state.value.premium == false) return
        updateDraft { it.copy(busy = true, problem = null) }
        viewModelScope.launch {
            val result = quietly { radars.save(radar, draft.edited) } ?: RadarSave.FAILED
            val saved = radars.list()
            _state.update {
                val answered = it.copy(radars = saved)
                fun kept(problem: RadarProblem?) = it.draft?.copy(busy = false, problem = problem)
                when (result) {
                    RadarSave.SAVED -> answered.copy(draft = null, premium = true, askPermission = true)
                    RadarSave.FULL -> answered.copy(draft = kept(RadarProblem.FULL))
                    // The editor then says that the radar needs Premium.
                    RadarSave.NOT_PERMITTED -> answered.copy(draft = kept(null), premium = false)
                    RadarSave.FAILED -> answered.copy(draft = kept(RadarProblem.NOT_SAVED))
                }
            }
        }
    }

    /** Never needs Premium, a connection or a permission. */
    fun remove() {
        val draft = _state.value.draft ?: return
        val radar = draft.edited ?: return
        if (draft.busy) return
        updateDraft { it.copy(busy = true, problem = null) }
        viewModelScope.launch {
            val removed = quietly { radars.remove(radar) } == true
            val saved = radars.list()
            _state.update {
                it.copy(
                    radars = saved,
                    draft = if (removed) null else it.draft?.copy(busy = false, problem = RadarProblem.NOT_REMOVED),
                )
            }
        }
    }

    fun permissionAsked() = _state.update { it.copy(askPermission = false) }

    /** The answer about notifications is known, so what the first check finds can ring. */
    fun checkSoon() {
        viewModelScope.launch { quietly { radars.checkSoon() } }
    }

    /** A change by the person. A radar that is being saved does not change. */
    private fun change(block: (RadarDraft) -> RadarDraft) = updateDraft { if (it.busy) it else block(it).copy(problem = null) }

    private fun updateDraft(block: (RadarDraft) -> RadarDraft) = _state.update { it.copy(draft = it.draft?.let(block)) }

    private fun typed(limitMilliBrl: Long): String =
        BigDecimal.valueOf(limitMilliBrl, 3).toPlainString().replace('.', ',').removeSuffix("0")

    private suspend fun <T> quietly(block: suspend () -> T): T? = try {
        block()
    } catch (cancelled: CancellationException) {
        throw cancelled
    } catch (_: Exception) {
        null
    }

    private companion object {
        const val MAX_PRICE_CHARS = 16
    }
}
