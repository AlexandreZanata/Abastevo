package com.anpfuel.app.ui.roadcost

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.application.port.RoadCostPreferences
import com.anpfuel.application.usecase.roadcost.EstimateRouteFuelUseCase
import com.anpfuel.application.usecase.roadcost.FindRouteTollsUseCase
import com.anpfuel.application.usecase.roadcost.RouteFuelEstimate
import com.anpfuel.application.usecase.roadcost.RouteTolls
import com.anpfuel.application.usecase.vehicle.ListVehiclesUseCase
import com.anpfuel.domain.roadcost.RoadCostRepository
import com.anpfuel.domain.roadcost.RoadOperatorDirectory
import com.anpfuel.domain.roadcost.RouteTollSummary
import com.anpfuel.domain.roadcost.TollChargeRule
import com.anpfuel.domain.roadcost.TollVehicleClass
import com.anpfuel.domain.routing.NativeRoutePreview
import dagger.hilt.android.lifecycle.HiltViewModel
import java.time.LocalDate
import javax.inject.Inject
import kotlin.math.roundToLong
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

data class ExpenseVehicle(val id: String, val name: String)

data class RouteTollsUi(
    val vehicleClass: TollVehicleClass = TollVehicleClass.CAR,
    val tolls: RouteTolls? = null,
    val summary: RouteTollSummary? = null,
    val directory: RoadOperatorDirectory? = null,
    val fuel: RouteFuelEstimate? = null,
    /** Null until the garage is read, so the expense action never guesses. */
    val vehicles: List<ExpenseVehicle>? = null,
)

/** Tolls and known fuel of the route on the map; everything is worked out on the device (B-BR-ROAD-03). */
@HiltViewModel
class RouteTollsViewModel @Inject constructor(
    private val findTolls: FindRouteTollsUseCase,
    private val estimateFuel: EstimateRouteFuelUseCase,
    private val listVehicles: ListVehiclesUseCase,
    private val repository: RoadCostRepository,
    private val preferences: RoadCostPreferences,
    private val planned: PlannedRouteHolder,
) : ViewModel() {
    internal var today: () -> LocalDate = LocalDate::now

    private val state = MutableStateFlow(RouteTollsUi(vehicleClass = preferences.tollVehicleClass))
    val ui = state.asStateFlow()
    private var shown: NativeRoutePreview? = null
    private var job: Job? = null

    /** A null [preview] means there is no route on the map any more. */
    fun onRoute(preview: NativeRoutePreview?, from: String, to: String) {
        if (preview === shown) return
        shown = preview
        job?.cancel()
        planned.route = null
        state.value = RouteTollsUi(vehicleClass = state.value.vehicleClass)
        if (preview == null) return
        job = viewModelScope.launch {
            val tolls = quietly { findTolls(preview.geometry) } ?: return@launch
            planned.route = PlannedRoute(from, to, preview.distanceMeters.roundToLong(), tolls)
            state.update { it.copy(tolls = tolls, summary = summary(tolls, it.vehicleClass)) }
            quietly { repository.operators() }?.let { directory -> state.update { it.copy(directory = directory) } }
            quietly { estimateFuel(preview.distanceMeters) }?.let { fuel -> state.update { it.copy(fuel = fuel) } }
            quietly { listVehicles() }?.let { vehicles ->
                state.update { it.copy(vehicles = vehicles.map { row -> ExpenseVehicle(row.id.value, row.displayName) }) }
            }
        }
    }

    fun selectClass(value: TollVehicleClass) {
        preferences.tollVehicleClass = value
        state.update { it.copy(vehicleClass = value, summary = it.tolls?.let { tolls -> summary(tolls, value) }) }
    }

    private fun summary(tolls: RouteTolls, vehicleClass: TollVehicleClass) =
        RouteTollSummary.of(tolls.outbound, vehicleClass, weekend = TollChargeRule.isWeekend(today()))

    /** Road costs are an extra on the route; a failure leaves the route itself untouched. */
    private suspend fun <T> quietly(block: suspend () -> T): T? = try {
        block()
    } catch (cancelled: CancellationException) {
        throw cancelled
    } catch (_: Exception) {
        null
    }

    override fun onCleared() {
        planned.route = null
    }
}
