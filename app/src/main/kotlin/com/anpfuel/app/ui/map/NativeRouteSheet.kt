package com.anpfuel.app.ui.map

import android.Manifest
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.locale.AppLocaleHolder
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.FilterChip
import com.anpfuel.app.ui.designsystem.ModalBottomSheet
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.domain.map.MapRegionCatalog
import com.anpfuel.domain.map.saved.SavedBounds
import com.anpfuel.domain.routing.*
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

@OptIn(ExperimentalMaterial3Api::class,ExperimentalLayoutApi::class)
@Composable
fun NativeRouteSheet(viewModel:NativeRouteViewModel, onDismiss:()->Unit, onDownloads:()->Unit,
    onSavePlan: ((String, List<Pair<Double, Double>>, Set<String>) -> Unit)? = null, savedMessage: String? = null,
    evTrip: EvTripViewModel = hiltViewModel(),
    initialDestinationQuery: String = "",
    onDestinationPicked: ((RoutePoint) -> Unit)? = null,
    tolls: @Composable () -> Unit = {},
    guidance: @Composable (NativeRoutePreview, NativeRouteRequest) -> Unit = { _,_ -> }) {
    val state by viewModel.ui.collectAsStateWithLifecycle()
    val context=LocalContext.current
    var target by remember(initialDestinationQuery) {
        mutableStateOf(
            if (state.destination != null && state.origin == null) RouteInputSlot.ORIGIN
            else RouteInputSlot.DESTINATION,
        )
    }
    var query by remember(initialDestinationQuery) { mutableStateOf(initialDestinationQuery) }
    LaunchedEffect(initialDestinationQuery) {
        if (initialDestinationQuery.isNotBlank()) viewModel.search(context, initialDestinationQuery)
    }
    var latitude by remember { mutableStateOf("") }
    var longitude by remember { mutableStateOf("") }
    val scope = rememberCoroutineScope()
    var fixJob by remember { mutableStateOf<Job?>(null) }
    var fixing by remember { mutableStateOf(false) }
    fun cancelPosition() {
        fixJob?.cancel()
        fixJob = null
        fixing = false
    }
    val currentLabel=stringResource(R.string.map22_current)
    val centerLabel=stringResource(R.string.map22_center)
    val upLabel=stringResource(R.string.map22_move_up)
    val downLabel=stringResource(R.string.map22_move_down)
    val manualLabel=stringResource(R.string.map22_coordinates)
    fun fix() {
        cancelPosition()
        fixing = true
        val selectedTarget = target
        fixJob = scope.launch {
            val point = viewModel.currentRoutePoint(context, currentLabel)
            fixing = false
            if (point != null) viewModel.point(selectedTarget, point) else viewModel.fail(routeLocationError(context))
        }
    }
    val permission=rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) { grants ->
        if(grants.values.any { it }) fix() else viewModel.fail("no-permission")
    }
    DisposableEffect(viewModel) { onDispose { cancelPosition();viewModel.stopSearch() } }
    // An address without a known position: the driver has to pick the destination, so the search leads.
    val searchFirst = initialDestinationQuery.isNotBlank()
    val search: @Composable () -> Unit = {
        RouteSearchSection(
            query = query,
            state = state,
            unplaced = searchFirst && state.destination == null,
            onQuery = { query = it },
            onSearch = { viewModel.search(context, query) },
            onPick = { point ->
                cancelPosition()
                if (target == RouteInputSlot.DESTINATION && onDestinationPicked != null) onDestinationPicked(point)
                else viewModel.point(target, point)
            },
        )
    }
    ModalBottomSheet(
        onDismissRequest = { if (state.building) viewModel.stopCalculation(); onDismiss() },
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = searchFirst),
    ) {
        Column(Modifier.fillMaxWidth().heightIn(max=620.dp).verticalScroll(rememberScrollState()).padding(16.dp),verticalArrangement=Arrangement.spacedBy(10.dp)) {
            Row(Modifier.fillMaxWidth(),horizontalArrangement=Arrangement.End) {
                TextButton(
                    onClick={if(state.building) viewModel.stopCalculation(); onDismiss()},
                    modifier=Modifier.heightIn(min=48.dp).testTag("native-route-close"),
                ) { Text(stringResource(R.string.action_dismiss)) }
            }
            Text(stringResource(R.string.map22_title),style=MaterialTheme.typography.titleLarge)
            if (searchFirst) search()
            Text(stringResource(R.string.map22_approximate),style=MaterialTheme.typography.bodySmall)
            Text("${stringResource(R.string.map22_origin)}: ${state.origin?.label ?: stringResource(R.string.map22_unselected)}")
            state.stops.forEachIndexed { index, stop ->
                Row(horizontalArrangement=Arrangement.spacedBy(8.dp)) {
                    Text("${index+1} · ${stop.label}",Modifier.weight(1f))
                    TextButton(onClick={viewModel.moveStop(index,-1)},enabled=index>0,modifier=Modifier.semantics {contentDescription=upLabel}) { Text("↑") }
                    TextButton(onClick={viewModel.moveStop(index,1)},enabled=index<state.stops.lastIndex,modifier=Modifier.semantics {contentDescription=downLabel}) { Text("↓") }
                    TextButton(onClick={viewModel.removeStop(index)}) { Text(stringResource(R.string.action_cancel)) }
                }
            }
            Text("${stringResource(R.string.map22_destination)}: ${state.destination?.label ?: initialDestinationQuery.ifBlank { stringResource(R.string.map22_unselected) }}")
            FlowRow(horizontalArrangement=Arrangement.spacedBy(8.dp)) {
                RouteInputSlot.entries.forEach { slot -> FilterChip(selected=target==slot,onClick={cancelPosition();target=slot},label={Text(stringResource(when(slot){
                    RouteInputSlot.ORIGIN->R.string.map22_origin;RouteInputSlot.DESTINATION->R.string.map22_destination;RouteInputSlot.STOP->R.string.map22_stop
                }))}) }
            }
            Row {
                TextButton(onClick={cancelPosition();viewModel.mapPoint(target,centerLabel)}) { Text(centerLabel) }
                TextButton(onClick={permission.launch(arrayOf(Manifest.permission.ACCESS_FINE_LOCATION,Manifest.permission.ACCESS_COARSE_LOCATION))},enabled=!fixing) { Text(currentLabel) }
            }
            if(fixing) LinearProgressIndicator(Modifier.fillMaxWidth())
            if (!searchFirst) search()
            Row(horizontalArrangement=Arrangement.spacedBy(8.dp)) {
                OutlinedTextField(latitude,{latitude=it},label={Text(stringResource(R.string.map22_latitude))},modifier=Modifier.weight(1f))
                OutlinedTextField(longitude,{longitude=it},label={Text(stringResource(R.string.map22_longitude))},modifier=Modifier.weight(1f))
            }
            TextButton(onClick={cancelPosition();viewModel.manual(target,latitude,longitude,manualLabel)}) { Text(manualLabel) }
            Text(stringResource(R.string.map22_avoid))
            FlowRow(horizontalArrangement=Arrangement.spacedBy(8.dp)) {
                RoadAvoidance.entries.forEach { option -> FilterChip(selected=option in state.avoid,onClick={viewModel.avoidance(option)},label={Text(stringResource(when(option){
                    RoadAvoidance.TOLL->R.string.map22_tolls;RoadAvoidance.MOTORWAY->R.string.map22_motorways;RoadAvoidance.FERRY->R.string.map22_ferries;RoadAvoidance.UNPAVED->R.string.map22_unpaved
                }))}) }
            }
            state.error?.let {
                Text(
                    stringResource(routeErrorMessage(it, state.missingMaps.isNotEmpty())),
                    color = MaterialTheme.colorScheme.error,
                    modifier = Modifier.testTag("native-route-error"),
                )
                if (state.missingMaps.isNotEmpty()) {
                    Text(state.missingMaps.joinToString("\n", transform = MapRegionCatalog::displayName))
                }
                if (state.offerDownloads) Button(onClick=onDownloads) { Text(stringResource(R.string.map_downloads)) }
            }
            if(state.building) LinearProgressIndicator(Modifier.fillMaxWidth())
            val language = java.util.Locale.forLanguageTag(AppLocaleHolder.localeTag).language
            Row(horizontalArrangement=Arrangement.spacedBy(8.dp)) {
                Button(onClick={viewModel.build(language)},enabled=!state.building,modifier=Modifier.testTag("native-route-build")) {Text(stringResource(R.string.map22_preview))}
                OutlinedButton(onClick={viewModel.stopOrRestore(language)},modifier=Modifier.testTag("native-route-stop")) {Text(stringResource(R.string.map_cancel))}
            }
            if (!state.building) {
                state.previousRoute?.let { previous ->
                    Text(
                        stringResource(
                            R.string.drive_previous,
                            timeLabel(previous.preview.seconds), distanceLabel(previous.preview.distanceMeters),
                        ),
                        modifier = Modifier.testTag("route-previous-estimate"),
                    )
                    val current = state.preview
                    if (current != null) {
                        val recommendation = when {
                            previous.preview.geometry == current.geometry -> R.string.drive_same
                            current.seconds == previous.preview.seconds && current.distanceMeters == previous.preview.distanceMeters -> null
                            state.suggestedRoute == 0 -> R.string.drive_prefer_previous
                            state.suggestedRoute == 1 -> R.string.drive_prefer_current
                            else -> null
                        }
                        recommendation?.let { Text(stringResource(it), color = MaterialTheme.colorScheme.primary) }
                    }
                    OutlinedButton(onClick = { viewModel.restorePrevious(language) }, modifier = Modifier.testTag("route-restore")) {
                        Text(stringResource(R.string.drive_restore))
                    }
                }
                state.extraAvoidance?.let { extra ->
                    OutlinedButton(onClick = { viewModel.compareRoute(language) }, modifier = Modifier.testTag("route-compare")) {
                        Text(stringResource(if (extra == RoadAvoidance.TOLL) R.string.drive_avoid_toll else R.string.drive_avoid_motorway))
                    }
                }
            }
            val evOrigin = state.origin
            val evDestination = state.destination
            if (evOrigin != null && evDestination != null) {
                EvTripSection(
                    origin = evOrigin,
                    waypoints = state.stops,
                    destination = evDestination,
                    avoid = state.avoid,
                    savedMessage = savedMessage,
                    onSavePlan = onSavePlan,
                    onDownloads = onDownloads,
                    viewModel = evTrip,
                )
            }
            state.preview?.let { preview ->
                Text(
                    stringResource(R.string.map_route_estimate, timeLabel(preview.seconds), distanceLabel(preview.distanceMeters)),
                    style = MaterialTheme.typography.titleLarge, modifier = Modifier.testTag("native-route-preview"),
                )
                if(preview.warnings) Text(stringResource(R.string.map22_warnings))
                tolls()
                preview.maneuvers.forEach { step -> Text(step.instruction) }
                Button(onClick=onDismiss) {Text(stringResource(R.string.map22_show))}
                if(onSavePlan!=null) {
                    val planName=stringResource(R.string.map25_route_default_name)
                    OutlinedButton(onClick={
                        val plan=listOfNotNull(state.origin)+state.stops+listOfNotNull(state.destination)
                        onSavePlan(routePlanName(planName,state.origin?.label.orEmpty(),state.destination?.label.orEmpty()),plan.map { it.latitude to it.longitude },state.avoid.map { it.name }.toSet())
                    },modifier=Modifier.testTag("native-route-save")) {Text(stringResource(R.string.map25_save_route))}
                    if(savedMessage=="trip-saved") Text(stringResource(R.string.map25_msg_trip_saved),modifier=Modifier.testTag("native-route-saved"))
                    else if(savedMessage!=null && savedMessage!="favorite-saved" && savedMessage!="favorite-removed") Text(stringResource(R.string.map25_msg_error))
                }
                viewModel.request(java.util.Locale.forLanguageTag(AppLocaleHolder.localeTag).language)?.let { guidance(preview,it) }
            }
        }
    }
}

/** Name of a saved plan, within the limit of saved names. The ends share the room, so a long one never hides the other. */
internal fun routePlanName(prefix: String, origin: String, destination: String): String {
    val room = SavedBounds.MAX_NAME - "$prefix  → ".length
    fun fit(label: String, length: Int) = if (label.length <= length) label else label.take(length - 1).trimEnd() + "…"
    val from = fit(origin, maxOf(room / 2, room - destination.length))
    return "$prefix $from → ${fit(destination, room - from.length)}"
}

/** Offline address search of the planner. [unplaced] explains why the driver has to choose. */
@Composable
internal fun RouteSearchSection(
    query: String,
    state: NativeRouteUi,
    unplaced: Boolean,
    onQuery: (String) -> Unit,
    onSearch: () -> Unit,
    onPick: (RoutePoint) -> Unit,
) {
    if (unplaced) {
        Text(
            stringResource(R.string.map_route_unplaced),
            style = MaterialTheme.typography.bodyLarge,
            modifier = Modifier.testTag("native-route-unplaced"),
        )
    }
    OutlinedTextField(
        query,
        onQuery,
        label = { Text(stringResource(R.string.map22_search_hint)) },
        modifier = Modifier.fillMaxWidth(),
    )
    Button(onClick = onSearch, enabled = !state.searching) { Text(stringResource(R.string.map_search)) }
    if (state.searching) LinearProgressIndicator(Modifier.fillMaxWidth())
    if (state.noResults) {
        Text(stringResource(R.string.map_no_results), modifier = Modifier.testTag("native-route-no-results"))
    }
    state.results.forEach { result ->
        val label = result.displayName
        TextButton(onClick = { onPick(RoutePoint(result.latitude, result.longitude, label.take(512))) }) {
            Text(label)
        }
    }
}
