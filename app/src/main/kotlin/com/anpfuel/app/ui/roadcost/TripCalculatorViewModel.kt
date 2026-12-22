package com.anpfuel.app.ui.roadcost

import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.app.ui.premium.PremiumTeaser
import com.anpfuel.application.port.RoadCostPreferences
import com.anpfuel.application.port.StoreQueryResult
import com.anpfuel.application.port.TripPlan
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.premium.GetPremiumStatusUseCase
import com.anpfuel.application.usecase.premium.LoadPublicStorePlansUseCase
import com.anpfuel.application.usecase.roadcost.EstimateRouteFuelUseCase
import com.anpfuel.application.usecase.roadcost.RouteFuelEstimate
import com.anpfuel.domain.premium.PremiumStatusException
import com.anpfuel.domain.premium.PremiumStatusSnapshot
import com.anpfuel.domain.premium.permits
import com.anpfuel.domain.roadcost.NoRoadRoute
import com.anpfuel.domain.roadcost.RoadCity
import com.anpfuel.domain.roadcost.RoadCostRepository
import com.anpfuel.domain.roadcost.RoadOperatorDirectory
import com.anpfuel.domain.roadcost.RouteTollSummary
import com.anpfuel.domain.roadcost.TollChargeRule
import com.anpfuel.domain.roadcost.TripConsumption
import com.anpfuel.domain.roadcost.TripCostCalculator
import com.anpfuel.domain.roadcost.TripCostInput
import com.anpfuel.domain.roadcost.TripCostResult
import com.anpfuel.domain.roadcost.TripEnergy
import dagger.hilt.android.lifecycle.HiltViewModel
import java.math.BigDecimal
import java.time.Instant
import java.time.LocalDate
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

enum class TripAccess { CHECKING, ALLOWED, LOCKED, SIGNED_OUT, OFFLINE }
enum class TripSource { ROUTE, CITIES }
enum class TripProblem { CITIES, NO_ROUTE, UNAVAILABLE }

data class TripCalculation(
    val cost: TripCostResult,
    val energy: TripEnergy,
    val roads: List<String> = emptyList(),
    val generatedOn: LocalDate? = null,
    val attribution: String? = null,
    val directory: RoadOperatorDirectory? = null,
)

data class TripCalculatorUi(
    val access: TripAccess = TripAccess.CHECKING,
    val teaser: PremiumTeaser? = null,
    val source: TripSource = TripSource.CITIES,
    val route: PlannedRoute? = null,
    val plan: TripPlan = TripPlan(),
    val weekend: Boolean = false,
    val cities: List<RoadCity>? = null,
    val citiesFailed: Boolean = false,
    /** The facts behind values the person has not typed; gone after the first change to them. */
    val prefilledFrom: RouteFuelEstimate? = null,
    val invalid: Set<TripField> = emptySet(),
    val problem: TripProblem? = null,
    val calculating: Boolean = false,
    val result: TripCalculation? = null,
)

/**
 * B-BR-ROAD-05 and B-BR-ROAD-12: the Premium calculator that joins every cost of
 * a trip. Access comes only from the server's Premium status.
 */
@HiltViewModel
class TripCalculatorViewModel @Inject constructor(
    saved: SavedStateHandle,
    planned: PlannedRouteHolder,
    private val repository: RoadCostRepository,
    private val preferences: RoadCostPreferences,
    private val estimateFuel: EstimateRouteFuelUseCase,
    private val sessions: AuthSessionStore,
    private val premium: GetPremiumStatusUseCase,
    private val publicPlans: LoadPublicStorePlansUseCase,
) : ViewModel() {
    private val state: MutableStateFlow<TripCalculatorUi>
    private var snapshot: PremiumStatusSnapshot? = null
    private var accessJob: Job? = null
    private var citiesJob: Job? = null
    private var calculation: Job? = null

    init {
        val route = planned.route.takeIf { saved.get<Boolean>("fromRoute") == true }
        val plan = preferences.tripPlan ?: TripPlan(vehicleClass = preferences.tollVehicleClass)
        state = MutableStateFlow(
            TripCalculatorUi(
                source = if (route != null) TripSource.ROUTE else TripSource.CITIES,
                route = route,
                plan = if (route != null) plan.copy(vehicleClass = preferences.tollVehicleClass) else plan,
                weekend = TollChargeRule.isWeekend(LocalDate.now()),
            ),
        )
    }

    val ui = state.asStateFlow()

    /** Called whenever the screen comes back, so a purchase or a sign-in shows at once. */
    fun refreshAccess() {
        accessJob?.cancel()
        accessJob = viewModelScope.launch {
            val access = readAccess()
            state.update { it.copy(access = access, result = it.result.takeIf { access == TripAccess.ALLOWED }) }
            when (access) {
                TripAccess.ALLOWED -> {
                    if (state.value.source == TripSource.CITIES) loadCities()
                    prefillFromVehicle()
                }
                TripAccess.LOCKED, TripAccess.SIGNED_OUT -> loadTeaser()
                TripAccess.CHECKING, TripAccess.OFFLINE -> Unit
            }
        }
    }

    private suspend fun readAccess(): TripAccess {
        val account = accountId() ?: return TripAccess.SIGNED_OUT
        return try {
            val current = premium()
            snapshot = current
            when {
                current.accountId != account -> TripAccess.SIGNED_OUT
                allowed() -> TripAccess.ALLOWED
                else -> TripAccess.LOCKED
            }
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (error: Exception) {
            when (error) {
                is PremiumStatusException.SignedOut -> TripAccess.SIGNED_OUT
                is PremiumStatusException.Denied -> TripAccess.LOCKED
                else -> TripAccess.OFFLINE
            }
        }
    }

    private fun accountId(): String? =
        runCatching { sessions.load()?.accountId }.getOrNull()?.takeIf { it.isNotBlank() }

    private fun allowed(): Boolean {
        val account = accountId() ?: return false
        return snapshot?.permits(account, Instant.now(), CAPABILITY) == true
    }

    private suspend fun loadTeaser() {
        if (state.value.teaser != null) return
        val teaser = quietly { (publicPlans() as? StoreQueryResult.Ok)?.value?.let(PremiumTeaser::from) }
        state.update { it.copy(teaser = teaser) }
    }

    fun loadCities() {
        if (state.value.cities != null || citiesJob?.isActive == true) return
        state.update { it.copy(citiesFailed = false) }
        citiesJob = viewModelScope.launch {
            val cities = quietly { repository.cities() }?.takeIf { it.isNotEmpty() }
            state.update { it.copy(cities = cities, citiesFailed = cities == null) }
        }
    }

    fun selectSource(source: TripSource) {
        if (source == TripSource.ROUTE && state.value.route == null) return
        change { it.copy(source = source) }
        if (source == TripSource.CITIES) loadCities()
    }

    fun setWeekend(weekend: Boolean) = change { it.copy(weekend = weekend) }

    fun edit(block: (TripPlan) -> TripPlan) {
        val before = state.value.plan
        val after = block(before)
        if (after.vehicleClass != before.vehicleClass) preferences.tollVehicleClass = after.vehicleClass
        change {
            it.copy(
                plan = after,
                prefilledFrom = it.prefilledFrom.takeIf {
                    after.price == before.price && after.highwayConsumption == before.highwayConsumption &&
                        after.cityConsumption == before.cityConsumption && after.energy == before.energy
                },
            )
        }
    }

    /** Another energy has another price and consumption, so the old numbers go away. */
    fun selectEnergy(energy: TripEnergy) {
        if (energy == state.value.plan.energy) return
        edit {
            it.copy(
                energy = energy,
                price = "",
                cityConsumption = "",
                highwayConsumption = "",
                tank = it.tank.takeIf { _ -> it.energy.unit == energy.unit }.orEmpty(),
            )
        }
    }

    /** Consumption known by the caller, such as the vehicle's own; it never replaces what was typed. */
    fun prefill(consumption: TripConsumption?) {
        if (consumption == null || state.value.plan.hasConsumption) return
        edit {
            it.copy(
                energy = consumption.energy,
                cityConsumption = tenthsText(consumption.cityTenths),
                highwayConsumption = tenthsText(consumption.highwayTenths),
                price = it.price.takeIf { _ -> it.energy == consumption.energy }.orEmpty(),
            )
        }
    }

    private suspend fun prefillFromVehicle() {
        if (state.value.plan.hasConsumption || state.value.plan.price.isNotBlank()) return
        val fuel = quietly { estimateFuel(REFERENCE_METERS) } ?: return
        val energy = tripEnergyOf(fuel.fuelProduct) ?: return
        state.update {
            // The person may have started typing while the vehicle was being read.
            if (it.plan.hasConsumption || it.plan.price.isNotBlank()) return@update it
            val consumption = plainText(BigDecimal(fuel.kmPerLitre))
            it.copy(
                plan = it.plan.copy(
                    energy = energy,
                    cityConsumption = consumption,
                    highwayConsumption = consumption,
                    price = fuel.unitPrice.value.toPlainString().replace('.', ','),
                ),
                prefilledFrom = fuel,
            )
        }
    }

    fun calculate() {
        val current = state.value
        if (current.calculating) return
        if (!allowed()) {
            refreshAccess()
            return
        }
        val plan = current.plan
        val values = when (val reading = plan.read()) {
            is TripPlanReading.Invalid -> {
                state.update { it.copy(invalid = reading.fields, problem = null, result = null) }
                return
            }
            is TripPlanReading.Valid -> reading.values
        }
        val from = plan.from
        val to = plan.to
        if (current.source == TripSource.CITIES && (from == null || to == null || from.ibge == to.ibge)) {
            state.update { it.copy(invalid = emptySet(), problem = TripProblem.CITIES, result = null) }
            return
        }
        preferences.tripPlan = plan
        state.update { it.copy(calculating = true, invalid = emptySet(), problem = null, result = null) }
        calculation = viewModelScope.launch {
            var problem: TripProblem? = null
            val result = try {
                val road = if (current.source == TripSource.ROUTE) routeRoad(checkNotNull(current.route), current)
                    else cityRoad(checkNotNull(from), checkNotNull(to), current)
                TripCalculation(
                    cost = TripCostCalculator.calculate(
                        TripCostInput(
                            distanceMeters = road.meters,
                            returnMeters = road.returnMeters,
                            citySharePercent = values.citySharePercent,
                            consumption = values.consumption,
                            priceMilli = values.priceMilli,
                            marginPercent = values.marginPercent,
                            tolls = road.tolls,
                            extras = values.extras,
                            people = values.people,
                            tankMilliUnits = values.tankMilliUnits,
                        ),
                    ),
                    energy = plan.energy,
                    roads = road.roads,
                    generatedOn = road.generatedOn,
                    attribution = road.attribution,
                    directory = quietly { repository.operators() },
                )
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: NoRoadRoute) {
                problem = TripProblem.NO_ROUTE
                null
            } catch (_: Exception) {
                problem = TripProblem.UNAVAILABLE
                null
            }
            state.update { it.copy(calculating = false, result = result, problem = problem) }
        }
    }

    private class Road(
        val meters: Long,
        val returnMeters: Long,
        val tolls: RouteTollSummary?,
        val roads: List<String> = emptyList(),
        val generatedOn: LocalDate? = null,
        val attribution: String? = null,
    )

    private suspend fun routeRoad(route: PlannedRoute, input: TripCalculatorUi): Road {
        val roundTrip = input.plan.roundTrip
        val tolls = route.tolls.takeIf { it.catalogAvailable }?.let {
            RouteTollSummary.of(
                outbound = it.outbound,
                vehicleClass = input.plan.vehicleClass,
                weekend = input.weekend,
                returning = if (roundTrip) it.returning else emptyList(),
            )
        }
        return Road(
            meters = route.distanceMeters,
            returnMeters = if (roundTrip) route.distanceMeters else 0,
            tolls = tolls,
            generatedOn = route.tolls.generatedOn,
            attribution = route.tolls.attribution,
        )
    }

    private suspend fun cityRoad(from: RoadCity, to: RoadCity, input: TripCalculatorUi): Road {
        val out = repository.trip(from.ibge, to.ibge)
        val back = if (input.plan.roundTrip) repository.trip(to.ibge, from.ibge) else null
        val tolls = RouteTollSummary.of(
            outbound = out.tolls,
            vehicleClass = input.plan.vehicleClass,
            weekend = input.weekend,
            returning = back?.tolls.orEmpty(),
        )
        return Road(
            meters = out.distanceMeters,
            returnMeters = back?.distanceMeters ?: 0,
            tolls = tolls,
            roads = out.roads,
            attribution = quietly { repository.tolls() }?.attribution,
        )
    }

    private fun change(block: (TripCalculatorUi) -> TripCalculatorUi) {
        calculation?.cancel()
        state.update { block(it).copy(calculating = false, invalid = emptySet(), problem = null, result = null) }
    }

    private suspend fun <T> quietly(block: suspend () -> T): T? = try {
        block()
    } catch (cancelled: CancellationException) {
        throw cancelled
    } catch (_: Exception) {
        null
    }

    private val TripPlan.hasConsumption: Boolean
        get() = cityConsumption.isNotBlank() || highwayConsumption.isNotBlank()

    private fun tenthsText(tenths: Int): String = plainText(BigDecimal.valueOf(tenths.toLong(), 1))

    private fun plainText(value: BigDecimal): String = value.stripTrailingZeros().toPlainString().replace('.', ',')

    private companion object {
        /** The same grant as the reports; there is no separate one for trips. */
        const val CAPABILITY = "professional.report"
        const val REFERENCE_METERS = 100_000.0
    }
}
