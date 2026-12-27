package com.anpfuel.app.ui.roadcost

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import com.anpfuel.app.R
import com.anpfuel.app.mapper.FuelProductI18n
import com.anpfuel.app.mapper.PriceFormatter
import com.anpfuel.app.mapper.SurveyWeekFormatter
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.ModalBottomSheet
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.application.usecase.roadcost.RouteFuelBasis
import com.anpfuel.application.usecase.roadcost.RouteFuelEstimate
import com.anpfuel.domain.roadcost.RoadOperatorDirectory
import com.anpfuel.domain.roadcost.RouteTollSummary
import com.anpfuel.domain.roadcost.TollCharge
import com.anpfuel.domain.roadcost.TollKind
import com.anpfuel.domain.roadcost.TollPriceStatus
import com.anpfuel.domain.roadcost.TollVehicleClass
import com.anpfuel.domain.valueobject.FuelProduct
import java.util.Locale

/** What the route section can do; opening the ledger never saves by itself. */
data class RouteTollsActions(
    val onSelectClass: (TollVehicleClass) -> Unit,
    val onOpenCalculator: () -> Unit,
    val onAddExpense: (vehicleId: String, centavos: Long) -> Unit,
    val onAddVehicle: () -> Unit,
)

/** One line on the route card with the toll total; it opens the full list. */
@Composable
internal fun RouteTollsButton(ui: RouteTollsUi, onOpen: () -> Unit) {
    val summary = ui.summary ?: return
    val locale = LocalConfiguration.current.locales[0]
    OutlinedButton(onClick = onOpen, modifier = Modifier.fillMaxWidth().testTag("map-route-tolls")) {
        Text(
            when {
                ui.tolls?.catalogAvailable != true -> stringResource(R.string.road_route_title)
                summary.charges.isEmpty() -> stringResource(R.string.road_route_button_none)
                summary.priced == 0 -> stringResource(
                    R.string.road_route_button, summary.charges.size, stringResource(R.string.road_price_missing),
                )
                else -> stringResource(
                    R.string.road_route_button, summary.charges.size, formatCentavos(summary.totalCentavos, locale),
                )
            },
            textAlign = TextAlign.Center,
        )
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun RouteTollsSheet(ui: RouteTollsUi, actions: RouteTollsActions, onDismiss: () -> Unit) {
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = MaterialTheme.colorScheme.surface,
    ) {
        Column(
            Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).navigationBarsPadding()
                .padding(horizontal = AbastevoSpacing.lg).padding(bottom = AbastevoSpacing.lg),
        ) { RouteTollsSection(ui, actions) }
    }
}

@Composable
internal fun RouteTollsSection(ui: RouteTollsUi, actions: RouteTollsActions, modifier: Modifier = Modifier) {
    val tolls = ui.tolls ?: return
    val summary = ui.summary ?: return
    val locale = LocalConfiguration.current.locales[0]
    var choosingVehicle by remember { mutableStateOf(false) }
    Column(
        modifier.fillMaxWidth().testTag("route-tolls"),
        verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
    ) {
        Text(
            stringResource(R.string.road_route_title),
            modifier = Modifier.semantics { heading() },
            style = MaterialTheme.typography.titleLarge,
            fontWeight = FontWeight.Bold,
        )
        if (!tolls.catalogAvailable) {
            Text(stringResource(R.string.road_route_no_catalog))
        } else {
            TollClassField(ui.vehicleClass, actions.onSelectClass)
            RoadCard {
                if (summary.charges.isEmpty()) {
                    Text(stringResource(R.string.road_route_none))
                } else {
                    Text(
                        stringResource(R.string.road_total, formatCentavos(summary.totalCentavos, locale)),
                        style = MaterialTheme.typography.titleLarge,
                        fontWeight = FontWeight.Bold,
                        modifier = Modifier.testTag("route-tolls-total"),
                    )
                    TollTotalNotes(summary)
                }
                ui.fuel?.let { fuel -> RouteFuel(fuel, summary.totalCentavos) }
            }
            if (summary.hasFreeFlow) {
                RoadCard { FreeFlowNotice(ui.directory?.freeFlowDueDays, summary.freeFlowOperators(ui.directory)) }
            }
            if (summary.charges.isNotEmpty()) TollChargeList(summary.charges)
        }
        val vehicles = ui.vehicles.takeIf { summary.totalCentavos > 0 }
        RouteActions(
            calculator = {
                Button(onClick = actions.onOpenCalculator, modifier = it.testTag("route-open-calculator")) {
                    Text(stringResource(R.string.road_open_calculator), textAlign = TextAlign.Center)
                }
            },
            expense = vehicles?.let { owned ->
                {
                    OutlinedButton(
                        onClick = {
                            when (owned.size) {
                                0 -> actions.onAddVehicle()
                                1 -> actions.onAddExpense(owned.first().id, summary.totalCentavos)
                                else -> choosingVehicle = true
                            }
                        },
                        modifier = it.testTag("route-add-expense"),
                    ) {
                        Text(
                            stringResource(if (owned.isEmpty()) R.string.driver_hub_add_vehicle else R.string.road_add_expense),
                            textAlign = TextAlign.Center,
                        )
                    }
                }
            },
        )
        if (!vehicles.isNullOrEmpty()) RoadNote(stringResource(R.string.road_add_expense_note))
        RoadNote(stringResource(R.string.road_private))
        tolls.generatedOn?.let { RoadNote(stringResource(R.string.road_list_date, formatDay(it, locale))) }
        tolls.attribution?.let { RoadNote(it) }
    }
    if (choosingVehicle) {
        AlertDialog(
            onDismissRequest = { choosingVehicle = false },
            title = { Text(stringResource(R.string.road_choose_vehicle)) },
            text = {
                Column(
                    Modifier.verticalScroll(rememberScrollState()),
                    verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
                ) {
                    ui.vehicles.orEmpty().forEach { vehicle ->
                        OutlinedButton(
                            onClick = {
                                choosingVehicle = false
                                actions.onAddExpense(vehicle.id, summary.totalCentavos)
                            },
                            modifier = Modifier.fillMaxWidth(),
                        ) { Text(vehicle.name) }
                    }
                }
            },
            confirmButton = {
                OutlinedButton(onClick = { choosingVehicle = false }, modifier = Modifier.fillMaxWidth()) {
                    Text(stringResource(R.string.action_cancel))
                }
            },
        )
    }
}

/** What the total leaves out or includes without confirmation (B-BR-ROAD-02). */
@Composable
internal fun TollTotalNotes(summary: RouteTollSummary) {
    if (summary.unknown > 0) RoadNote(stringResource(R.string.road_total_unknown, summary.unknown))
    if (summary.byDistance > 0) RoadNote(stringResource(R.string.road_total_by_distance, summary.byDistance))
    if (summary.unconfirmed > 0) RoadNote(stringResource(R.string.road_total_unconfirmed, summary.unconfirmed))
    if (summary.charges.any { it.weekendPrice }) RoadNote(stringResource(R.string.road_weekend_used))
}

@Composable
internal fun TollChargeList(charges: List<TollCharge>) {
    val locale = LocalConfiguration.current.locales[0]
    RoadCard {
        charges.forEach { charge ->
            val toll = charge.toll
            RoadValueRow(
                label = tollName(toll),
                value = when {
                    toll.byDistance -> "—"
                    charge.centavos == null -> stringResource(R.string.road_price_missing)
                    charge.centavos == 0L -> stringResource(R.string.road_price_exempt)
                    else -> formatCentavos(charge.centavos ?: 0L, locale)
                },
                detail = listOfNotNull(
                    toll.road,
                    stringResource(R.string.road_kind_free_flow).takeIf { toll.kind == TollKind.FREE_FLOW },
                    stringResource(R.string.road_by_distance).takeIf { toll.byDistance },
                    stringResource(tollStatusRes(toll.priceStatus)).takeIf {
                        !toll.byDistance && toll.priceStatus != TollPriceStatus.UNKNOWN
                    },
                    tollSourceLine(toll),
                ).joinToString("\n"),
            )
        }
    }
}

internal fun RouteTollSummary.freeFlowOperators(directory: RoadOperatorDirectory?) = charges
    .filter { it.toll.kind == TollKind.FREE_FLOW }
    .mapNotNull { directory?.operatorOf(it.toll) }
    .distinctBy { it.id }

/** Says which of the car's two published values was used; a measured one stands alone. */
@Composable
private fun consumptionText(fuel: RouteFuelEstimate, locale: Locale): String {
    val value = "${localNumber(fuel.kmPerLitre, locale)} km/${if (fuel.fuelProduct == FuelProduct.CNG) "m³" else "L"}"
    return when (fuel.basis) {
        RouteFuelBasis.MEASURED -> value
        RouteFuelBasis.CITY -> stringResource(R.string.road_used_city, value)
        RouteFuelBasis.HIGHWAY -> stringResource(R.string.road_used_highway, value)
    }
}

@Composable
private fun RouteFuel(fuel: RouteFuelEstimate, tollCentavos: Long) {
    val locale = LocalConfiguration.current.locales[0]
    Text(
        stringResource(R.string.road_fuel, formatCentavos(fuel.centavos, locale)),
        style = MaterialTheme.typography.titleMedium,
        modifier = Modifier.testTag("route-fuel"),
    )
    RoadNote(
        stringResource(
            R.string.road_fuel_basis,
            fuel.vehicleName,
            consumptionText(fuel, locale),
            stringResource(FuelProductI18n.toStringRes(fuel.fuelProduct)),
            PriceFormatter.formatAmount(fuel.unitPrice, locale).orEmpty(),
            fuel.municipality,
            SurveyWeekFormatter.formatRangeCompact(fuel.surveyWeek, locale),
        ),
    )
    if (tollCentavos > 0) Text(
        stringResource(R.string.road_trip_sum, formatCentavos(fuel.centavos + tollCentavos, locale)),
        style = MaterialTheme.typography.titleMedium,
        fontWeight = FontWeight.Bold,
        modifier = Modifier.testTag("route-fuel-and-tolls"),
    )
}

/** Two actions share a row; large text gives each one the full width so no word breaks. */
@Composable
private fun RouteActions(calculator: @Composable (Modifier) -> Unit, expense: (@Composable (Modifier) -> Unit)?) {
    if (LocalDensity.current.fontScale > LARGE_TEXT) {
        calculator(Modifier.fillMaxWidth())
        expense?.invoke(Modifier.fillMaxWidth())
    } else {
        Row(
            Modifier.fillMaxWidth().height(IntrinsicSize.Min),
            horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
        ) {
            calculator(Modifier.weight(1f).fillMaxHeight())
            expense?.invoke(Modifier.weight(1f).fillMaxHeight())
        }
    }
}
