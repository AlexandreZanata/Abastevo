package com.anpfuel.app.ui.roadcost

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.relocation.BringIntoViewRequester
import androidx.compose.foundation.relocation.bringIntoViewRequester
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.mapper.FuelProductI18n
import com.anpfuel.app.mapper.LedgerValueFormatter
import com.anpfuel.app.mapper.SurveyWeekFormatter
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.components.AnpTopAppBar
import com.anpfuel.app.ui.components.LoadingState
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.FilterChip
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.premium.premiumTeaserActionRes
import com.anpfuel.app.ui.premium.premiumTeaserLine
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.application.port.TripPlan
import com.anpfuel.domain.roadcost.RoadCity
import com.anpfuel.domain.roadcost.TripConsumption
import com.anpfuel.domain.roadcost.TripEnergy
import java.math.BigDecimal
import java.text.NumberFormat
import java.util.Locale

/**
 * B-BR-ROAD-05: "Calculadora de viagem". [consumption] is an optional prefill for
 * callers that know the vehicle's consumption; what the person typed always wins.
 */
@Composable
fun TripCalculatorScreen(
    onNavigateBack: () -> Unit,
    onOpenPremium: () -> Unit,
    onSignIn: () -> Unit,
    modifier: Modifier = Modifier,
    consumption: TripConsumption? = null,
    viewModel: TripCalculatorViewModel = hiltViewModel(),
) {
    val ui by viewModel.ui.collectAsStateWithLifecycle()
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { viewModel.refreshAccess() }
    LaunchedEffect(consumption) { viewModel.prefill(consumption) }
    TripCalculatorContent(
        ui = ui,
        actions = TripCalculatorActions(
            onBack = onNavigateBack,
            onOpenPremium = onOpenPremium,
            onSignIn = onSignIn,
            onRetryAccess = viewModel::refreshAccess,
            onRetryCities = viewModel::loadCities,
            onSource = viewModel::selectSource,
            onWeekend = viewModel::setWeekend,
            onEnergy = viewModel::selectEnergy,
            onEdit = viewModel::edit,
            onCalculate = viewModel::calculate,
        ),
        modifier = modifier,
    )
}

internal data class TripCalculatorActions(
    val onBack: () -> Unit = {},
    val onOpenPremium: () -> Unit = {},
    val onSignIn: () -> Unit = {},
    val onRetryAccess: () -> Unit = {},
    val onRetryCities: () -> Unit = {},
    val onSource: (TripSource) -> Unit = {},
    val onWeekend: (Boolean) -> Unit = {},
    val onEnergy: (TripEnergy) -> Unit = {},
    val onEdit: ((TripPlan) -> TripPlan) -> Unit = {},
    val onCalculate: () -> Unit = {},
)

@OptIn(ExperimentalFoundationApi::class, ExperimentalMaterial3Api::class)
@Composable
internal fun TripCalculatorContent(ui: TripCalculatorUi, actions: TripCalculatorActions, modifier: Modifier = Modifier) {
    val result = remember { BringIntoViewRequester() }
    LaunchedEffect(ui.result) { if (ui.result != null) result.bringIntoView() }
    AnpScaffold(
        modifier = modifier.fillMaxSize(),
        containerColor = MaterialTheme.colorScheme.background,
        topBar = {
            AnpTopAppBar(
                title = {
                    Text(stringResource(R.string.road_open_calculator), maxLines = 1, overflow = TextOverflow.Ellipsis)
                },
                onNavigateUp = actions.onBack,
            )
        },
    ) { padding ->
        if (ui.access == TripAccess.CHECKING) {
            LoadingState(modifier = Modifier.padding(padding))
            return@AnpScaffold
        }
        Column(
            Modifier.fillMaxSize().padding(padding).imePadding().verticalScroll(rememberScrollState())
                .padding(horizontal = AbastevoSpacing.screenGutter, vertical = AbastevoSpacing.md),
            verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.lg),
        ) {
            if (ui.access != TripAccess.ALLOWED) {
                TripAccessCard(ui, actions)
                return@Column
            }
            TripRoadCard(ui, actions)
            TripEnergyCard(ui, actions)
            TripExtrasCard(ui, actions)
            ui.problem?.let { problem ->
                Text(
                    stringResource(
                        when (problem) {
                            TripProblem.CITIES -> R.string.road_need_cities
                            TripProblem.NO_ROUTE -> R.string.road_no_route
                            TripProblem.UNAVAILABLE -> R.string.road_unavailable
                        },
                    ),
                    color = MaterialTheme.colorScheme.error,
                    modifier = Modifier.testTag("trip-problem").semantics { liveRegion = LiveRegionMode.Polite },
                )
            }
            if (ui.invalid.isNotEmpty()) {
                Text(
                    stringResource(R.string.road_field_invalid),
                    color = MaterialTheme.colorScheme.error,
                    modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
                )
            }
            Button(
                onClick = actions.onCalculate,
                enabled = !ui.calculating,
                modifier = Modifier.fillMaxWidth().testTag("trip-calculate"),
            ) { Text(stringResource(R.string.road_calculate)) }
            if (ui.calculating) LinearProgressIndicator(Modifier.fillMaxWidth())
            ui.result?.let { TripResult(it, Modifier.bringIntoViewRequester(result)) }
            RoadNote(stringResource(R.string.road_plan_kept))
        }
    }
}

/** Why the calculator is closed and the one way in; the free parts of the route are never touched. */
@Composable
private fun TripAccessCard(ui: TripCalculatorUi, actions: TripCalculatorActions) {
    RoadCard(Modifier.testTag("trip-access")) {
        Text(
            stringResource(R.string.road_locked_title),
            modifier = Modifier.semantics { heading() },
            style = MaterialTheme.typography.titleLarge,
            fontWeight = FontWeight.Bold,
        )
        Text(stringResource(R.string.road_locked_body), style = MaterialTheme.typography.bodyMedium)
        when (ui.access) {
            TripAccess.OFFLINE -> {
                Text(stringResource(R.string.road_access_offline), style = MaterialTheme.typography.bodyMedium)
                Button(onClick = actions.onRetryAccess, modifier = Modifier.fillMaxWidth()) {
                    Text(stringResource(R.string.driver_hub_retry))
                }
            }
            else -> {
                ui.teaser?.let {
                    Text(premiumTeaserLine(it), style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.SemiBold)
                }
                Button(onClick = actions.onOpenPremium, modifier = Modifier.fillMaxWidth().testTag("trip-open-premium")) {
                    Text(stringResource(premiumTeaserActionRes(ui.teaser)))
                }
                if (ui.access == TripAccess.SIGNED_OUT) {
                    RoadNote(stringResource(R.string.road_signed_out))
                    OutlinedButton(onClick = actions.onSignIn, modifier = Modifier.fillMaxWidth().testTag("trip-sign-in")) {
                        Text(stringResource(R.string.driver_hub_sign_in))
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun TripRoadCard(ui: TripCalculatorUi, actions: TripCalculatorActions) {
    val locale = LocalConfiguration.current.locales[0]
    TripSection(R.string.road_section_trip) {
        if (ui.route != null) {
            FlowRow(horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm)) {
                TripChip(ui.source == TripSource.ROUTE, R.string.road_source_route, "trip-source-route") {
                    actions.onSource(TripSource.ROUTE)
                }
                TripChip(ui.source == TripSource.CITIES, R.string.road_source_cities, "trip-source-cities") {
                    actions.onSource(TripSource.CITIES)
                }
            }
        }
        if (ui.source == TripSource.ROUTE && ui.route != null) {
            Text(
                listOf(ui.route.from, ui.route.to).filter { it.isNotBlank() }.joinToString(" → "),
                style = MaterialTheme.typography.titleMedium,
            )
            Text(stringResource(R.string.road_result_distance, LedgerValueFormatter.kilometres(ui.route.distanceMeters, locale)))
            RoadNote(stringResource(R.string.road_private))
        } else {
            CityField(R.string.road_from, ui.plan.from, ui, actions.onRetryCities) { city -> actions.onEdit { it.copy(from = city) } }
            CityField(R.string.road_to, ui.plan.to, ui, actions.onRetryCities) { city -> actions.onEdit { it.copy(to = city) } }
            RoadNote(stringResource(R.string.road_cities_note))
        }
        FlowRow(horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm)) {
            TripChip(ui.plan.roundTrip, R.string.road_round_trip, "trip-round") {
                actions.onEdit { it.copy(roundTrip = !it.roundTrip) }
            }
            TripChip(ui.weekend, R.string.road_weekend, "trip-weekend") { actions.onWeekend(!ui.weekend) }
        }
        TollClassField(ui.plan.vehicleClass) { value -> actions.onEdit { it.copy(vehicleClass = value) } }
    }
}

@Composable
private fun TripEnergyCard(ui: TripCalculatorUi, actions: TripCalculatorActions) {
    val plan = ui.plan
    val locale = LocalConfiguration.current.locales[0]
    TripSection(R.string.road_section_energy) {
        RoadChoiceField(
            label = stringResource(R.string.road_section_energy),
            options = TripEnergy.entries,
            selected = plan.energy,
            optionLabel = { stringResource(tripEnergyRes(it)) },
            onSelect = actions.onEnergy,
            modifier = Modifier.testTag("trip-energy"),
        )
        val perUnit = "km/${plan.energy.unit}"
        FieldPair(
            { TripNumber(plan.cityConsumption, stringResource(R.string.road_consumption_city, perUnit), TripField.CITY_CONSUMPTION, ui, it) { v -> actions.onEdit { p -> p.copy(cityConsumption = v) } } },
            { TripNumber(plan.highwayConsumption, stringResource(R.string.road_consumption_highway, perUnit), TripField.HIGHWAY_CONSUMPTION, ui, it) { v -> actions.onEdit { p -> p.copy(highwayConsumption = v) } } },
        )
        TripNumber(plan.price, stringResource(R.string.road_price, "R$/${plan.energy.unit}"), TripField.PRICE, ui, Modifier.fillMaxWidth()) { v ->
            actions.onEdit { it.copy(price = v) }
        }
        ui.prefilledFrom?.let { fuel ->
            RoadNote(
                stringResource(
                    R.string.road_prefilled,
                    fuel.vehicleName,
                    stringResource(FuelProductI18n.toStringRes(fuel.fuelProduct)),
                    fuel.municipality,
                    SurveyWeekFormatter.formatRangeCompact(fuel.surveyWeek, locale),
                ),
                Modifier.testTag("trip-prefilled"),
            )
        }
        TripNumber(plan.cityShare, stringResource(R.string.road_city_share), TripField.CITY_SHARE, ui, Modifier.fillMaxWidth()) { v ->
            actions.onEdit { it.copy(cityShare = v) }
        }
        TripNumber(plan.margin, stringResource(R.string.road_margin), TripField.MARGIN, ui, Modifier.fillMaxWidth()) { v ->
            actions.onEdit { it.copy(margin = v) }
        }
        TripNumber(plan.tank, stringResource(R.string.road_tank, plan.energy.unit), TripField.TANK, ui, Modifier.fillMaxWidth()) { v ->
            actions.onEdit { it.copy(tank = v) }
        }
    }
}

@Composable
private fun TripExtrasCard(ui: TripCalculatorUi, actions: TripCalculatorActions) {
    val plan = ui.plan
    TripSection(R.string.road_section_extras) {
        FieldPair(
            { TripNumber(plan.parking, stringResource(R.string.road_parking), TripField.PARKING, ui, it) { v -> actions.onEdit { p -> p.copy(parking = v) } } },
            { TripNumber(plan.food, stringResource(R.string.road_food), TripField.FOOD, ui, it) { v -> actions.onEdit { p -> p.copy(food = v) } } },
        )
        FieldPair(
            { TripNumber(plan.lodging, stringResource(R.string.road_lodging), TripField.LODGING, ui, it) { v -> actions.onEdit { p -> p.copy(lodging = v) } } },
            { TripNumber(plan.other, stringResource(R.string.road_other), TripField.OTHER, ui, it) { v -> actions.onEdit { p -> p.copy(other = v) } } },
        )
        TripNumber(plan.people, stringResource(R.string.road_people), TripField.PEOPLE, ui, Modifier.fillMaxWidth()) { v ->
            actions.onEdit { it.copy(people = v) }
        }
    }
}

@Composable
private fun TripResult(result: TripCalculation, modifier: Modifier = Modifier) {
    val cost = result.cost
    val locale = LocalConfiguration.current.locales[0]
    fun money(centavos: Long) = formatCentavos(centavos, locale)
    fun share(basisPoints: Int) = NumberFormat.getPercentInstance(locale).format(BigDecimal.valueOf(basisPoints.toLong(), 4))
    Column(modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.lg)) {
        RoadCard(Modifier.testTag("trip-result").semantics { liveRegion = LiveRegionMode.Polite }) {
            Text(stringResource(R.string.road_result_total), style = MaterialTheme.typography.titleMedium)
            Text(
                money(cost.totalCentavos),
                style = MaterialTheme.typography.headlineLarge,
                fontWeight = FontWeight.Bold,
                modifier = Modifier.testTag("trip-total"),
            )
            Text(stringResource(R.string.road_result_per_km, money(cost.centavosPerKm)))
            if (cost.people > 1) Text(stringResource(R.string.road_result_per_person, money(cost.centavosPerPerson)))
            Text(stringResource(R.string.road_result_distance, LedgerValueFormatter.kilometres(cost.distanceMeters, locale)))
            cost.refuelStops?.let { Text(stringResource(R.string.road_result_stops, it)) }
            if (result.roads.isNotEmpty()) RoadNote(stringResource(R.string.road_result_roads, result.roads.joinToString(", ")))
            HorizontalDivider()
            val amount = NumberFormat.getNumberInstance(locale).apply { maximumFractionDigits = 1 }
                .format(BigDecimal.valueOf(cost.energyMilliUnits, 3))
            RoadValueRow(
                stringResource(tripEnergyRes(result.energy)),
                money(cost.energyCentavos),
                detail = "$amount ${result.energy.unit} · ${share(cost.energyShareBp)}",
            )
            HorizontalDivider()
            val tolls = cost.tolls
            RoadValueRow(
                stringResource(R.string.road_tolls),
                if (tolls == null) stringResource(R.string.road_price_missing) else money(cost.tollCentavos),
                detail = share(cost.tollShareBp).takeIf { tolls != null },
            )
            tolls?.let { TollTotalNotes(it) }
            HorizontalDivider()
            RoadValueRow(stringResource(R.string.road_extras), money(cost.extrasCentavos), detail = share(cost.extrasShareBp))
            RoadNote(stringResource(R.string.road_estimate_note))
        }
        cost.tolls?.let { tolls ->
            if (tolls.hasFreeFlow) {
                RoadCard { FreeFlowNotice(result.directory?.freeFlowDueDays, tolls.freeFlowOperators(result.directory)) }
            }
            if (tolls.charges.isNotEmpty()) TollChargeList(tolls.charges)
        }
        result.generatedOn?.let { RoadNote(stringResource(R.string.road_list_date, formatDay(it, locale))) }
        result.attribution?.let { RoadNote(it) }
    }
}

@Composable
private fun TripSection(title: Int, content: @Composable () -> Unit) {
    Column(verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm)) {
        Text(
            stringResource(title),
            modifier = Modifier.semantics { heading() },
            style = MaterialTheme.typography.titleMedium,
        )
        RoadCard { content() }
    }
}

@Composable
private fun TripChip(selected: Boolean, label: Int, tag: String, onClick: () -> Unit) {
    FilterChip(
        selected = selected,
        onClick = onClick,
        label = { Text(stringResource(label)) },
        modifier = Modifier.heightIn(min = 48.dp).testTag(tag),
    )
}

@Composable
private fun FieldPair(first: @Composable (Modifier) -> Unit, second: @Composable (Modifier) -> Unit) {
    // Two short numbers share a row unless large text needs the full width.
    if (LocalConfiguration.current.fontScale > LARGE_TEXT) {
        first(Modifier.fillMaxWidth())
        second(Modifier.fillMaxWidth())
    } else {
        Row(horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm)) {
            first(Modifier.weight(1f))
            second(Modifier.weight(1f))
        }
    }
}

@Composable
private fun TripNumber(
    value: String,
    label: String,
    field: TripField,
    ui: TripCalculatorUi,
    modifier: Modifier,
    onChange: (String) -> Unit,
) {
    val invalid = field in ui.invalid
    OutlinedTextField(
        value = value,
        onValueChange = { onChange(it.take(MAX_NUMBER_CHARS)) },
        label = { Text(label) },
        isError = invalid,
        supportingText = if (invalid) { { Text(stringResource(R.string.road_field_invalid)) } } else null,
        singleLine = true,
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
        modifier = modifier.testTag("trip-${field.name.lowercase(Locale.ROOT)}"),
    )
}

@Composable
private fun CityField(label: Int, city: RoadCity?, ui: TripCalculatorUi, onRetry: () -> Unit, onSelect: (RoadCity) -> Unit) {
    var open by rememberSaveable { mutableStateOf(false) }
    Text(stringResource(label), style = MaterialTheme.typography.labelLarge)
    OutlinedButton(
        onClick = {
            if (ui.cities == null) onRetry()
            open = true
        },
        modifier = Modifier.fillMaxWidth().testTag(if (label == R.string.road_from) "trip-from" else "trip-to"),
    ) { Text(city?.let { "${it.name} - ${it.uf}" } ?: stringResource(R.string.road_choose_city)) }
    if (open) CityDialog(ui, onRetry, onDismiss = { open = false }) { open = false; onSelect(it) }
}

@Composable
private fun CityDialog(ui: TripCalculatorUi, onRetry: () -> Unit, onDismiss: () -> Unit, onSelect: (RoadCity) -> Unit) {
    var query by rememberSaveable { mutableStateOf("") }
    val cities = ui.cities
    val search = remember(cities) { cities?.let(::CitySearch) }
    val found = remember(search, query) { search?.find(query).orEmpty() }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.road_choose_city)) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm)) {
                OutlinedTextField(
                    value = query,
                    onValueChange = { query = it.take(MAX_QUERY_CHARS) },
                    label = { Text(stringResource(R.string.road_search_city)) },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth().testTag("trip-city-search"),
                )
                when {
                    ui.citiesFailed -> {
                        Text(stringResource(R.string.road_unavailable), color = MaterialTheme.colorScheme.error)
                        Button(onClick = onRetry, modifier = Modifier.fillMaxWidth()) {
                            Text(stringResource(R.string.driver_hub_retry))
                        }
                    }
                    cities == null -> LinearProgressIndicator(Modifier.fillMaxWidth())
                    found.isEmpty() -> Text(stringResource(R.string.road_city_not_found))
                    else -> LazyColumn(
                        Modifier.heightIn(max = 320.dp),
                        verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.xs),
                    ) {
                        items(found, key = { it.ibge }) { city ->
                            OutlinedButton(onClick = { onSelect(city) }, modifier = Modifier.fillMaxWidth()) {
                                Text("${city.name} - ${city.uf}")
                            }
                        }
                    }
                }
            }
        },
        confirmButton = {
            OutlinedButton(onClick = onDismiss, modifier = Modifier.fillMaxWidth()) {
                Text(stringResource(R.string.action_cancel))
            }
        },
    )
}

private const val LARGE_TEXT = 1.3f
private const val MAX_NUMBER_CHARS = 16
private const val MAX_QUERY_CHARS = 80
