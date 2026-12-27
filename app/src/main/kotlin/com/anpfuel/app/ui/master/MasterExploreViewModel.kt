package com.anpfuel.app.ui.master

import androidx.annotation.StringRes
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.app.R
import com.anpfuel.app.mapper.FuelProductI18n
import com.anpfuel.app.ui.master.QuestionText.Label
import com.anpfuel.app.ui.master.QuestionText.Name
import com.anpfuel.application.usecase.network.ObserveNetworkConnectivityUseCase
import com.anpfuel.application.usecase.vehicle.ListVehiclesUseCase
import com.anpfuel.application.usecase.ranking.GetPriceRankingUseCase
import com.anpfuel.data.mapper.WireFuelMapper
import com.anpfuel.domain.exploration.ChargingPlaceQuery
import com.anpfuel.domain.exploration.Condition
import com.anpfuel.domain.exploration.EnergyPriceQuery
import com.anpfuel.domain.exploration.Geography
import com.anpfuel.domain.exploration.InterpretationState
import com.anpfuel.domain.exploration.MasterQuestions
import com.anpfuel.domain.exploration.OfficialQuery
import com.anpfuel.domain.exploration.PriceQuery
import com.anpfuel.domain.exploration.ScenarioCostQuery
import com.anpfuel.domain.premium.PremiumValidationException
import com.anpfuel.domain.repository.MunicipalityCatalogRepository
import com.anpfuel.domain.repository.RankingArea
import com.anpfuel.domain.repository.RankingPage
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.Propulsion
import com.anpfuel.domain.valueobject.SurveyWeek
import dagger.hilt.android.lifecycle.HiltViewModel
import java.math.RoundingMode
import java.time.Instant
import java.time.LocalDate
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/** A text of the app, or a name that reads the same in every language. */
sealed interface QuestionText {
    data class Label(@StringRes val id: Int) : QuestionText
    data class Name(val value: String) : QuestionText
}

/** How the question was understood, in the words of the driver. The texts of one line are shown side by side. */
data class InterpretationView(
    val title: QuestionText,
    val lines: List<List<QuestionText>>,
    @StringRes val note: Int? = null,
    /** The survey behind the prices, once the answer names it. */
    val survey: SurveyWeek? = null,
)

/** One tappable alternative that adopts a concrete typed query. */
data class AlternativeView(
    val label: List<QuestionText>,
    val index: Int,
)

/** A station and its price, or an area and the mean of its prices. */
data class RankingRowView(
    val amountMilliBrl: Long,
    /** The unit of the question on the wire: L, M3 or KG_13. */
    val unit: String,
    val place: String,
    val collectedOn: LocalDate? = null,
    val lowestMilliBrl: Long? = null,
    val highestMilliBrl: Long? = null,
)

data class ChargingVehicleChoice(
    val id: String,
    val name: String,
)

data class MasterExploreUiState(
    val isLoading: Boolean = false,
    val question: String = "",
    val lastQuestion: String = "",
    val interpretation: InterpretationView? = null,
    val alternatives: List<AlternativeView> = emptyList(),
    val rows: List<RankingRowView> = emptyList(),
    val hasMore: Boolean = false,
    val isLoadingMore: Boolean = false,
    val coverageNote: String? = null,
    /** A search ran and brought nothing. */
    val empty: Boolean = false,
    val route: String? = null,
    val chargingVehicleId: String? = null,
    val chargingVehicleChoices: List<ChargingVehicleChoice> = emptyList(),
    val needsElectricVehicle: Boolean = false,
    val energyExecutionPending: Boolean = false,
    val scenarioExecutionPending: Boolean = false,
    val isOffline: Boolean = false,
    /** Why the question cannot be answered: asking it again would not help. */
    @StringRes val refusal: Int? = null,
    @StringRes val error: Int? = null,
)

/**
 * MEX-31 master questions: interpret locally, show the typed result,
 * execute only price rankings (bounded, server-filtered) and route
 * official/EV intents to their existing surfaces. No guessing, no
 * phone-only subsets: ranking always hits the wire with the full
 * interpreted filter set.
 */
@HiltViewModel
class MasterExploreViewModel @Inject constructor(
    private val ranking: GetPriceRankingUseCase,
    private val connectivity: ObserveNetworkConnectivityUseCase,
    private val vehicles: ListVehiclesUseCase,
    private val catalog: MunicipalityCatalogRepository,
) : ViewModel() {

    private val _uiState = MutableStateFlow(MasterExploreUiState())
    val uiState: StateFlow<MasterExploreUiState> = _uiState.asStateFlow()

    private var adopted: Any? = null
    private var lastPriceQuery: PriceQuery? = null
    private var lastCursor: String? = null

    /** The step in progress: a question, a choice or the next page. */
    private var step: Job? = null

    /** Runs the last step again, for an answer that did not come. */
    private var again: () -> Unit = {}

    init {
        viewModelScope.launch {
            runCatching {
                connectivity().collect { connected ->
                    _uiState.update { it.copy(isOffline = !connected) }
                }
            }
        }
    }

    fun onQuestionChanged(value: String) {
        _uiState.update { it.copy(question = value, refusal = null, error = null) }
    }

    fun askSuggestion(question: String) {
        _uiState.update { it.copy(question = question, refusal = null, error = null) }
        ask()
    }

    fun ask() = ask(_uiState.value.question)

    private fun ask(question: String) {
        if (question.isBlank()) return
        // Failed asks keep the previous interpretation on screen:
        // only a successful ask replaces context.
        _uiState.update {
            it.copy(
                isLoading = true, isLoadingMore = false, refusal = null, error = null, lastQuestion = question,
                coverageNote = null,
            )
        }
        adopted = null
        start({ ask(question) }) {
            val now = Instant.now()
            val result = MasterQuestions.interpret(question, now)
            applyInterpretation(result.query, result.state.name, result.alternatives, null)
        }
    }

    /** One step at a time: the answer of an older one would land under another question. */
    private fun start(repeat: () -> Unit, work: suspend () -> Unit) {
        again = repeat
        step?.cancel()
        step = viewModelScope.launch {
            try {
                work()
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                _uiState.update { it.copy(isLoading = false, isLoadingMore = false, error = R.string.map_sheet_price_load_failed) }
            }
        }
    }

    fun retry() = again()

    fun chooseAlternative(index: Int) {
        val pending = pendingAlternatives ?: return
        choose(pending.getOrNull(index) ?: return)
    }

    private fun choose(chosen: Any) {
        adopted = chosen
        _uiState.update { it.copy(isLoading = true, isLoadingMore = false, refusal = null, error = null) }
        start({ choose(chosen) }) { applyInterpretation(chosen, InterpretationState.RESOLVED.name, emptyList(), null) }
    }

    private var pendingAlternatives: List<Any>? = null

    private suspend fun applyInterpretation(query: Any?, state: String, alternatives: List<Any>, cursor: String?) {
        if (state != InterpretationState.UNSUPPORTED.name) {
            pendingAlternatives = if (state == InterpretationState.NEEDS_CHOICE.name) alternatives else null
        }
        when (state) {
            InterpretationState.UNSUPPORTED.name -> {
                // Refusals keep every held choice, row and route: only the reason surfaces.
                _uiState.update { it.copy(isLoading = false, refusal = R.string.master_explore_unsupported) }
                return
            }
            InterpretationState.NEEDS_CHOICE.name -> {
                // Another question: the rows of the last one do not name their fuel, so they cannot stay under it.
                _uiState.update { it.copy(
                    isLoading = false,
                    empty = false,
                    interpretation = query?.let { describe(it) },
                    alternatives = labels(alternatives).mapIndexed { index, label -> AlternativeView(label, index) },
                    rows = emptyList(),
                    hasMore = false,
                    route = null,
                    chargingVehicleId = null,
                    chargingVehicleChoices = emptyList(),
                    needsElectricVehicle = false,
                    energyExecutionPending = false,
                    scenarioExecutionPending = false,
                    error = null,
                ) }
                return
            }
            else -> Unit
        }
        val view = query?.let { describe(it) }
        _uiState.update {
            it.copy(
                interpretation = view,
                alternatives = emptyList(),
                rows = emptyList(),
                empty = false,
                route = null,
                chargingVehicleId = null,
                chargingVehicleChoices = emptyList(),
                needsElectricVehicle = false,
                energyExecutionPending = false,
                scenarioExecutionPending = false,
                error = null,
            )
        }
        when {
            query is PriceQuery -> executeRanking(query, cursor)
            query is OfficialQuery -> _uiState.update { it.copy(isLoading = false, route = "OFFICIAL") }
            query is ChargingPlaceQuery -> openCharging(query)
            query is EnergyPriceQuery -> _uiState.update {
                it.copy(isLoading = false, energyExecutionPending = true)
            }
            query is com.anpfuel.domain.exploration.ScenarioCostQuery -> _uiState.update {
                it.copy(isLoading = false, scenarioExecutionPending = true)
            }
            else -> _uiState.update { it.copy(isLoading = false) }
        }
    }

    private suspend fun openCharging(query: ChargingPlaceQuery) {
        val electric = vehicles().filter {
            (it.propulsion == Propulsion.BEV || it.propulsion == Propulsion.PHEV) && it.batteryCapacity != null
        }
        when {
            electric.isEmpty() -> _uiState.update {
                it.copy(isLoading = false, needsElectricVehicle = true, route = null, chargingVehicleId = null)
            }
            electric.size == 1 -> _uiState.update {
                it.copy(
                    isLoading = false,
                    route = "CHARGING",
                    chargingVehicleId = electric.single().id.value,
                    chargingVehicleChoices = emptyList(),
                )
            }
            else -> _uiState.update {
                it.copy(
                    isLoading = false,
                    route = "CHARGING_CHOICE",
                    chargingVehicleId = null,
                    chargingVehicleChoices = electric.map { vehicle ->
                        ChargingVehicleChoice(vehicle.id.value, vehicle.displayName)
                    },
                )
            }
        }
    }

    fun clearExecutionNotice() {
        _uiState.update {
            it.copy(energyExecutionPending = false, scenarioExecutionPending = false, needsElectricVehicle = false)
        }
    }

    private suspend fun executeRanking(query: PriceQuery, cursor: String?) {
        if (query.condition.kind != "STANDARD") {
            // The survey has one price per station: no ranking by payment exists.
            _uiState.update { it.copy(isLoading = false, refusal = R.string.master_explore_unsupported) }
            return
        }
        lastPriceQuery = query
        try {
            val page = ranking(query, cursor)
            lastCursor = page.nextCursor
            val rows = rows(query, page)
            _uiState.update {
                it.copy(
                    isLoading = false, rows = rows, coverageNote = page.generatedAt, empty = rows.isEmpty(),
                    interpretation = it.interpretation?.copy(survey = survey(page)), hasMore = page.nextCursor != null,
                )
            }
        } catch (_: PremiumValidationException) {
            // The only refusal before the wire: a city that the catalog does not have.
            _uiState.update { it.copy(isLoading = false, refusal = R.string.road_city_not_found) }
        }
    }

    fun loadMore() {
        if (_uiState.value.isLoading || _uiState.value.isLoadingMore) return
        loadPage(lastCursor ?: return)
    }

    /**
     * Another page under the held rows, or without a cursor the first one in their place. Trying again takes the
     * first page: the server refuses the next page of a list that changed or is 15 minutes old.
     */
    private fun loadPage(cursor: String?) {
        val query = lastPriceQuery ?: return
        _uiState.update { it.copy(isLoadingMore = true, error = null) }
        start({ loadPage(null) }) {
            val page = ranking(query, cursor)
            val rows = rows(query, page)
            lastCursor = page.nextCursor
            _uiState.update {
                it.copy(
                    isLoadingMore = false, rows = if (cursor == null) rows else it.rows + rows, empty = cursor == null && rows.isEmpty(),
                    interpretation = it.interpretation?.copy(survey = survey(page)), hasMore = page.nextCursor != null,
                )
            }
        }
    }

    private suspend fun rows(query: PriceQuery, page: RankingPage): List<RankingRowView> {
        val stations = page.stations.map {
            RankingRowView(
                it.amountMilliBrl, query.product.unit, listOfNotNull(it.name, it.state).joinToString(" · "), LocalDate.parse(it.collectedOn),
            )
        }
        val areas = page.areas.mapNotNull { area ->
            val mean = mean(area) ?: return@mapNotNull null
            RankingRowView(
                mean, query.product.unit, place(area), lowestMilliBrl = area.minMilliBrl, highestMilliBrl = area.maxMilliBrl,
            )
        }
        return stations + areas
    }

    private fun mean(area: RankingArea): Long? {
        val divisor = area.meanDenominator.toBigDecimalOrNull()?.takeIf { it.signum() > 0 } ?: return null
        return area.meanNumerator.toBigDecimalOrNull()?.divide(divisor, 0, RoundingMode.HALF_UP)?.toLong()
    }

    private suspend fun place(area: RankingArea): String {
        val state = BrazilianState.fromAbbreviation(area.state) ?: return area.state
        if (area.ibgeCode.isEmpty()) return state.displayName
        val city = catalog.getCatalogMunicipalities(state).firstOrNull { it.ibgeCode == area.ibgeCode }?.municipality
        return "${city ?: area.ibgeCode} · ${area.state}"
    }

    private fun survey(page: RankingPage): SurveyWeek? = runCatching {
        SurveyWeek.fromIsoDates(requireNotNull(page.surveyWeekStart), requireNotNull(page.surveyWeekEnd))
    }.getOrNull()

    private suspend fun describe(query: Any): InterpretationView? = when (query) {
        is PriceQuery -> InterpretationView(
            title = fuel(query),
            lines = lines(listOf(place(query.geography)), listOf(measure(query), order(query.metric.sort)), payment(query.condition)),
        )
        is OfficialQuery -> InterpretationView(
            title = records(query),
            lines = lines(listOf(place(query.geography))),
            note = R.string.occurrence_no_guilt,
        )
        is ChargingPlaceQuery -> InterpretationView(
            title = Label(R.string.map_filter_charging),
            lines = lines(plug(query), listOf(place(query.geography))),
        )
        is EnergyPriceQuery -> InterpretationView(
            title = Label(R.string.master_explore_charging_price),
            lines = lines(listOf(place(query.geography)), listOf(order(query.sort)), payment(query.condition)),
        )
        is ScenarioCostQuery -> InterpretationView(
            title = Label(R.string.master_explore_charging_cost),
            lines = lines(parts(query), listOf(place(query.geography)), payment(query.condition)),
        )
        else -> null
    }

    /** One text per choice, with what makes it different from the others. */
    private fun labels(alternatives: List<Any>): List<List<QuestionText>> {
        val fuels = alternatives.filterIsInstance<PriceQuery>().distinctBy { it.product }
        return alternatives.map {
            when (it) {
                is PriceQuery -> listOf(if (fuels.size > 1) fuel(it) else measure(it))
                is OfficialQuery -> listOf(records(it))
                is ChargingPlaceQuery -> plug(it)
                is EnergyPriceQuery -> listOf(Label(R.string.master_explore_charging_price))
                is ScenarioCostQuery -> parts(it)
                else -> emptyList()
            }
        }
    }

    private fun lines(vararg lines: List<QuestionText>): List<List<QuestionText>> = lines.filter { it.isNotEmpty() }

    private fun fuel(query: PriceQuery): QuestionText =
        Label(FuelProductI18n.toStringRes(WireFuelMapper.fromWire(query.product.fuel).getOrThrow()))

    private fun measure(query: PriceQuery): QuestionText = Label(
        when (query.metric.groupBy) {
            "STATE" -> R.string.master_explore_mean_state
            "MUNICIPALITY" -> R.string.master_explore_mean_city
            else -> R.string.master_explore_price_station
        },
    )

    private fun order(sort: String): QuestionText =
        Label(if (sort == "ASC") R.string.home_filter_lowest else R.string.home_filter_highest)

    /** Nothing for the standard price, which is what everybody expects. */
    private fun payment(condition: Condition): List<QuestionText> = listOfNotNull(
        when (condition.kind) {
            "CASH" -> Label(R.string.map_sheet_condition_cash)
            "APP" -> Label(R.string.map_sheet_condition_app)
            "DEBIT" -> Label(R.string.enterprise_fuelings_payment_debit)
            "CREDIT" -> Label(R.string.enterprise_fuelings_payment_credit)
            else -> null
        },
    )

    private fun records(query: OfficialQuery): QuestionText = Label(
        when (query.sources.single()) {
            "pmqc" -> R.string.master_explore_quality
            "sanctions" -> R.string.master_explore_infractions
            else -> R.string.master_explore_inspections
        },
    )

    private fun plug(query: ChargingPlaceQuery): List<QuestionText> = listOfNotNull(
        when (query.connector) {
            "CCS2" -> Name("CCS 2")
            "TYPE2" -> Name("Type 2")
            "CHADEMO" -> Name("CHAdeMO")
            else -> query.connector.ifEmpty { null }?.let(::Name)
        },
        when (query.current) {
            "AC" -> Label(R.string.master_explore_current_ac)
            "DC" -> Label(R.string.master_explore_current_dc)
            else -> null
        },
    )

    private fun parts(query: ScenarioCostQuery): List<QuestionText> = listOf(
        "ENERGY_WH" to R.string.master_explore_energy,
        "CHARGING_SECOND" to R.string.master_explore_charging_time,
        "PARKING_SECOND" to R.string.enterprise_expenses_category_parking,
        "SESSION" to R.string.master_explore_session_fee,
    ).filter { (part, _) -> part in query.dimensions }.map { (_, text) -> Label(text) }

    private suspend fun place(area: Geography): QuestionText = when (area.level) {
        "MUNICIPALITY" -> Name(city(area.municipality))
        else -> BrazilianState.fromAbbreviation(area.uf)?.let { Name(it.displayName) } ?: Label(R.string.drivers_brazil)
    }

    /** The name in the catalog. One that it lacks, or that several states share, stays as typed; the ranking refuses both. */
    private suspend fun city(typed: String): String =
        BrazilianState.entries.mapNotNull { catalog.findCatalogEntry(it, typed) }.singleOrNull()
            ?.let { "${it.municipality} · ${it.state.abbreviation}" } ?: typed.uppercase()
}
