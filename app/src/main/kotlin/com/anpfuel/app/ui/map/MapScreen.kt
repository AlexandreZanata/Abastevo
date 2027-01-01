package com.anpfuel.app.ui.map

import android.Manifest
import android.content.pm.PackageManager
import android.os.Build
import android.widget.Toast
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.core.content.ContextCompat

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.ui.draw.shadow
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.filled.LocalGasStation
import androidx.compose.ui.unit.IntOffset
import androidx.compose.material3.Icon
import androidx.compose.material.icons.filled.Layers
import androidx.compose.material.icons.filled.MyLocation
import androidx.compose.material.icons.filled.SignalCellularAlt
import androidx.compose.material.icons.Icons
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.rememberCoroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.IntRect
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.Dp
import com.anpfuel.domain.valueobject.SurveyWeek
import com.anpfuel.app.ui.designsystem.fitsDialogWindow
import com.anpfuel.maps.engine.FocusPinTracker
import com.anpfuel.maps.engine.FocusedPriceLabel
import com.anpfuel.maps.engine.MapCenter
import com.anpfuel.maps.engine.engineVisualScale
import com.anpfuel.maps.engine.stationAnchor
import com.anpfuel.maps.engine.onMapInteraction
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.locale.AppLocaleHolder
import com.anpfuel.app.ui.designsystem.AbastevoButtonDefaults
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.app.ui.roadcost.RouteTollsActions
import com.anpfuel.app.ui.roadcost.RouteTollsButton
import com.anpfuel.app.ui.roadcost.RouteTollsSection
import com.anpfuel.app.ui.roadcost.RouteTollsSheet
import com.anpfuel.app.ui.roadcost.RouteTollsUi
import com.anpfuel.app.ui.roadcost.RouteTollsViewModel
import com.anpfuel.app.ui.roadcost.TollDetailSheet
import com.anpfuel.domain.map.saved.SavedTrip
import com.anpfuel.domain.routing.NativeRouteRequest
import com.anpfuel.domain.routing.RoadAvoidance
import com.anpfuel.domain.routing.RoutePoint
import com.anpfuel.maps.engine.MapHost
import com.anpfuel.maps.engine.MapOverlayLabels
import com.anpfuel.maps.engine.MapOverlayMarker
import com.anpfuel.maps.engine.overlayListItems
import java.util.Locale

@Composable
private fun RealMapHost(
    modifier: Modifier = Modifier,
    onViewportChanged: ((latitude: Double, longitude: Double, radiusMeters: Int) -> Unit)? = null,
    onReady: ((Boolean) -> Unit)? = null,
    onStartupErrorChanged: (Boolean) -> Unit,
    recenterBottomInset: Dp = 164.dp,
    darkMode: Boolean = com.anpfuel.app.ui.theme.LocalAnpDarkTheme.current,
) {
    MapHost(
        modifier = modifier,
        recenterDescription = stringResource(R.string.map_recenter),
        initErrorMessage = stringResource(R.string.map_unavailable),
        retryLabel = stringResource(R.string.map_retry),
        locationDeniedMessage = stringResource(R.string.map_host_location_denied),
        gpsOffMessage = stringResource(R.string.map_host_gps_off),
        waitingForFixMessage = stringResource(R.string.map_host_waiting_fix),
        onViewportChanged = onViewportChanged,
        onReady = onReady,
        onStartupErrorChanged = onStartupErrorChanged,
        recenterBottomInset = recenterBottomInset,
        darkMode = darkMode,
        recenterIcon = { Icon(Icons.Default.MyLocation, contentDescription = null) },
    )
}

/**
 * MAP-17 shell + MAP-18 markers + MAP-19 sheet + MAP-20 discovery/filters:
 * fourth tab with real native host, source selector, city selector, cluster
 * expansion, explicit accessible result pickers, and compact map actions. Pins come from
 * canonical UUIDs with pin-tier coordinates (reviewed, osm-mapped,
 * anp-reported, address-point); unknown/city-centroid and
 * coordinate-less stations stay list-only and remain selectable by UUID.
 */
@Composable
fun MapScreen(
    onOpenStation: (stationKey: String, fuel: String) -> Unit,
    onOpenDownloads: () -> Unit,
    onReportStation: (stationId: String, fuel: String) -> Unit = { _, _ -> },
    modifier: Modifier = Modifier,
    initialPlan: SavedTrip? = null,
    onOpenCity: (() -> Unit)? = null,
    mapReady: Boolean = true,
    onMapReady: (Boolean) -> Unit = {},
    /** The week chip, with the week that the map asks for. */
    periodContent: @Composable (SurveyWeek?, () -> Unit) -> Unit = { _, _ -> },
    viewModel: MapScreenViewModel = hiltViewModel(),
    discovery: MapDiscoveryViewModel? = null,
    sheet: MapSheetViewModel? = null,
    planner: NativeRouteViewModel? = null,
    saved: SavedViewModel? = null,
    guidance: GuidanceViewModel = hiltViewModel(),
    onBottomOverlayInsetChanged: (Dp) -> Unit = {},
    mapContent: (@Composable (Modifier) -> Unit)? = null,
    onAddChargingSite: (() -> Unit)? = null,
    routeTarget: MapRouteTarget? = null,
    onRouteTargetConsumed: () -> Unit = {},
    routeTolls: RouteTollsViewModel? = null,
    onOpenTripCalculator: () -> Unit = {},
    onAddTollExpense: (vehicleId: String, centavos: Long) -> Unit = { _, _ -> },
    onAddVehicle: () -> Unit = {},
    mapStartupFailed: Boolean = false,
    onOpenSaved: (() -> Unit)? = null,
) {
    var embeddedStartupFailed by remember { mutableStateOf(false) }
    val startupFailed = if (mapContent == null) embeddedStartupFailed else mapStartupFailed
    val density = LocalDensity.current
    var bottomOverlayInset by remember { mutableStateOf(164.dp) }
    var sheetHeight by remember { mutableStateOf(0.dp) }
    var controlsHeight by remember { mutableStateOf(0.dp) }
    val ui by viewModel.ui.collectAsStateWithLifecycle()
    val discUi = discovery?.ui?.collectAsStateWithLifecycle()?.value
    val searchResults = discUi?.searchResults
    val context = LocalContext.current
    val routeLanguage = Locale.forLanguageTag(AppLocaleHolder.localeTag).language
    val currentPositionLabel = stringResource(R.string.map22_current)
    val guidanceUi by guidance.serviceState.collectAsStateWithLifecycle()
    val routeUi = planner?.ui?.collectAsStateWithLifecycle()?.value ?: NativeRouteUi()
    val tollUi = routeTolls?.ui?.collectAsStateWithLifecycle()?.value ?: RouteTollsUi()
    var showTolls by remember { mutableStateOf(false) }
    var showRoute by rememberSaveable { mutableStateOf(false) }
    var routeOnMap by rememberSaveable { mutableStateOf(false) }
    var requestOrigin by rememberSaveable { mutableStateOf(false) }
    // Kept with showRoute: a recreated screen would reopen the sheet without its destination.
    val savedAddress = rememberSaveable(stateSaver = pendingStationSaver) { mutableStateOf<MapRouteTarget?>(null) }
    var addressTarget by remember(planner, savedAddress) {
        if (planner == null) savedAddress else RouteTargetState(planner::privateAddress, savedAddress)
    }
    val destinationQuery = (addressTarget as? MapRouteTarget.Address)?.query.orEmpty()
    var searchText by rememberSaveable { mutableStateOf("") }
    var pendingStart by remember { mutableStateOf<NativeRouteRequest?>(null) }
    var showFilters by remember { mutableStateOf(false) }
    var showFilterLocation by remember { mutableStateOf(false) }
    var showSearchResults by remember { mutableStateOf(false) }
    var routeError by remember(discUi?.selectedUuid) { mutableStateOf(false) }

    fun updateBottomInset(inset: Dp) {
        if (bottomOverlayInset != inset) {
            bottomOverlayInset = inset
            onBottomOverlayInsetChanged(inset)
        }
    }

    fun granted(permission: String) =
        ContextCompat.checkSelfPermission(context, permission) == PackageManager.PERMISSION_GRANTED

    val directionsScope = rememberCoroutineScope()
    fun buildFromCurrentLocation() {
        val activePlanner = planner ?: return
        if (activePlanner.ui.value.privateLeg?.permit?.current() == false) {
            activePlanner.fail("no-permission")
            return
        }
        activePlanner.buildFromCurrentLocation(routeLanguage, context, currentPositionLabel)
    }

    val originPermission = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) {
        if (routeOnMap && !showRoute) {
            if (granted(Manifest.permission.ACCESS_FINE_LOCATION) || granted(Manifest.permission.ACCESS_COARSE_LOCATION)) {
                buildFromCurrentLocation()
            } else {
                planner?.fail("no-permission")
            }
        }
    }

    fun chooseCurrentOrigin() {
        val activePlanner = planner ?: return
        val leg = activePlanner.ui.value.privateLeg
        directionsScope.launch {
            val authorized = leg?.permit?.verify() != false
            if (!routeOnMap || activePlanner.ui.value.privateLeg !== leg) return@launch
            if (!authorized) activePlanner.fail("no-permission")
            else if (granted(Manifest.permission.ACCESS_FINE_LOCATION) || granted(Manifest.permission.ACCESS_COARSE_LOCATION)) {
                buildFromCurrentLocation()
            } else {
                originPermission.launch(arrayOf(Manifest.permission.ACCESS_FINE_LOCATION, Manifest.permission.ACCESS_COARSE_LOCATION))
            }
        }
    }

    var validatingStop by remember { mutableStateOf(false) }

    fun beginGuidance(request: NativeRouteRequest) {
        val activePlanner = planner ?: return
        val route = activePlanner.ui.value
        if (!route.tripPreview) {
            guidance.start(request)
            return
        }
        val leg = route.privateLeg ?: return
        if (validatingStop || !leg.matches(request)) return
        validatingStop = true
        directionsScope.launch {
            try {
                val verified = leg.permit.verify()
                if (activePlanner.ui.value.privateLeg !== leg || request != activePlanner.request(routeLanguage)) return@launch
                if (!verified || !guidance.startPrivate(request, leg)) {
                    GuidanceServiceState.update { if (it.active || it.starting) it else GuidanceUiState(error = "start-refused") }
                }
            } finally {
                validatingStop = false
            }
        }
    }

    // No positions or visited streets cross this boundary. A new estimate is recorded only once.
    LaunchedEffect(guidanceUi.active, guidanceUi.privateLegId, routeUi.privateLeg) {
        val leg = routeUi.privateLeg ?: return@LaunchedEffect
        if (!guidanceUi.active || guidanceUi.privateLegId != leg.id) return@LaunchedEffect
        launch {
            while (true) {
                delay(15_000)
                if (!leg.permit.verify()) {
                    if (GuidanceServiceState.current().privateLegId == leg.id) guidance.stop()
                    break
                }
            }
        }
        guidance.serviceState.collect { state ->
            if (!leg.observe(state, java.time.Instant.now())) {
                if (GuidanceServiceState.current().privateLegId == leg.id) guidance.stop()
            }
        }
    }

    val guidancePermission = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) {
        val request = pendingStart
        pendingStart = null
        if (request != null && routeOnMap && request == planner?.request(routeLanguage)) {
            when {
                !granted(Manifest.permission.ACCESS_FINE_LOCATION) ->
                    GuidanceServiceState.update { it.copy(error = "no-permission") }
                Build.VERSION.SDK_INT >= 33 && !granted(Manifest.permission.POST_NOTIFICATIONS) ->
                    GuidanceServiceState.update { it.copy(error = "notification-blocked") }
                else -> {
                    beginGuidance(request)
                }
            }
        }
    }

    fun startGuidance() {
        if (routeUi.tripPreview && routeUi.privateLeg == null) return
        val request = planner?.request(routeLanguage) ?: return
        val permissions = buildList {
            if (!granted(Manifest.permission.ACCESS_FINE_LOCATION)) {
                add(Manifest.permission.ACCESS_FINE_LOCATION)
                add(Manifest.permission.ACCESS_COARSE_LOCATION)
            }
            if (Build.VERSION.SDK_INT >= 33 && !granted(Manifest.permission.POST_NOTIFICATIONS)) {
                add(Manifest.permission.POST_NOTIFICATIONS)
            }
        }
        if (permissions.isEmpty()) beginGuidance(request)
        else {
            pendingStart = request
            guidancePermission.launch(permissions.toTypedArray())
        }
    }

    fun closeRoute() {
        requestOrigin = false
        pendingStart = null
        if (guidanceUi.active || guidanceUi.starting) guidance.stop()
        else guidance.clearInactiveStatus()
        planner?.cancel()
        routeOnMap = false
    }

    if (routeUi.tripPreview) {
        com.anpfuel.app.ui.auth.SecureAccountWindow()
        androidx.lifecycle.compose.LifecycleEventEffect(androidx.lifecycle.Lifecycle.Event.ON_STOP) {
            closeRoute()
        }
    }

    fun openPoint(
        point: RoutePoint,
        tripAvoid: Set<RoadAvoidance>? = null,
        stationUuid: String? = null,
        privateLeg: PrivateRouteLeg? = null,
    ) {
        val activePlanner = planner ?: return
        guidance.clearInactiveStatus()
        val privateAddress = (addressTarget as? MapRouteTarget.Address)?.publicStation == false
        addressTarget = null
        activePlanner.prepareDestination(
            point, tripAvoid, stationUuid,
            community = ui.source == MapPriceSource.COMMUNITY,
            transientAddress = privateAddress,
            privateLeg = privateLeg,
        )
        discovery?.clearSelection()
        sheet?.clear()
        routeError = false
        showSearchResults = false
        showRoute = false
        routeOnMap = true
        requestOrigin = true
    }

    // Close what would reopen empty, or on an older route, now that the private part is gone.
    LaunchedEffect(planner) {
        if (planner == null) return@LaunchedEffect
        if (planner.takeLostPrivateRoute() || routeOnMap && planner.ui.value.destination == null) {
            requestOrigin = false
            showRoute = false
            routeOnMap = false
        }
    }

    LaunchedEffect(requestOrigin, mapReady) {
        if (requestOrigin && mapReady) {
            requestOrigin = false
            chooseCurrentOrigin()
        }
    }

    LaunchedEffect(routeTarget, mapReady, planner) {
        if (routeTarget != null && mapReady && planner != null) {
            onRouteTargetConsumed()
            if (guidanceUi.active || guidanceUi.starting) {
                Toast.makeText(context, context.getString(R.string.map_route_stop_first), Toast.LENGTH_SHORT).show()
            } else when (routeTarget) {
                is MapRouteTarget.Point -> openPoint(routeTarget.point)
                is MapRouteTarget.TripStop -> openPoint(routeTarget.point, routeTarget.avoid, privateLeg = routeTarget.leg)
                is MapRouteTarget.Address -> {
                    guidance.clearInactiveStatus()
                    planner.prepareDestination(null)
                    discovery?.clearSelection()
                    sheet?.clear()
                    addressTarget = routeTarget
                    routeOnMap = false
                    showRoute = true
                }
            }
        }
    }

    DisposableEffect(planner) {
        onDispose {
            if (planner?.ui?.value?.tripPreview == true) {
                val leg = planner.ui.value.privateLeg
                if (leg != null && GuidanceServiceState.current().privateLegId == leg.id) guidance.stop()
                routeTolls?.onRoute(null, "", "")
                planner.cancel()
            } else planner?.cancelOriginLookup()
        }
    }
    BackHandler(enabled = (routeOnMap || guidanceUi.arrived) && !guidanceUi.active && !showRoute) { closeRoute() }

    LaunchedEffect(initialPlan?.id, planner) {
        val plan = initialPlan ?: return@LaunchedEffect
        val activePlanner = planner ?: return@LaunchedEffect
        if (guidanceUi.active || guidanceUi.starting) return@LaunchedEffect
        activePlanner.restorePlan(
            plan.points.map { point -> RoutePoint(point.point.latitude, point.point.longitude, plan.name) },
            plan.avoid.mapNotNull { name -> RoadAvoidance.entries.firstOrNull { it.name == name } }.toSet(),
        )
        showRoute = true
    }

    LaunchedEffect(routeTolls, routeUi.preview, routeUi.tripPreview) {
        if (routeUi.tripPreview) routeTolls?.onRoute(routeUi.preview, "", "")
        else routeTolls?.onRoute(routeUi.preview, routeUi.origin?.label.orEmpty(), routeUi.destination?.label.orEmpty())
        if (routeUi.preview == null) showTolls = false
    }
    LaunchedEffect(discovery, tollUi.tolls) { discovery?.setRouteTolls(tollUi.tolls?.outbound.orEmpty()) }
    val tollActions = RouteTollsActions(
        onSelectClass = { routeTolls?.selectClass(it) },
        onOpenCalculator = { showTolls = false; onOpenTripCalculator() },
        onAddExpense = { vehicleId, centavos -> showTolls = false; onAddTollExpense(vehicleId, centavos) },
        onAddVehicle = { showTolls = false; onAddVehicle() },
    )

    val savedUi = saved?.ui?.collectAsStateWithLifecycle()?.value
    if (showRoute && planner != null && !guidanceUi.active && !guidanceUi.starting) NativeRouteSheet(
        planner,
        onDismiss = {
            showRoute = false
            addressTarget = null
            if (planner.ui.value.preview != null) routeOnMap = true
        },
        onDownloads = { showRoute = false; addressTarget = null; onOpenDownloads() },
        onSavePlan = saved?.let { vm -> { name, points, avoid -> vm.saveRoutePlan(name, points, avoid) } },
        savedMessage = savedUi?.message,
        initialDestinationQuery = destinationQuery,
        onDestinationPicked = if (destinationQuery.isBlank()) null else { point -> openPoint(point) },
        tolls = { RouteTollsSection(tollUi, tollActions) },
    )

    val overlayLabels = MapOverlayLabels(
        fuel = stringResource(R.string.map_filter_fuel),
        charging = stringResource(R.string.map_filter_charging),
        fuelAndCharging = stringResource(R.string.map_filter_fuel_charging),
        reviewedLocation = stringResource(R.string.map_location_reviewed),
        osmMappedLocation = stringResource(R.string.map_location_osm_mapped),
        anpReportedLocation = stringResource(R.string.map_location_anp_reported),
        addressPointLocation = stringResource(R.string.map_location_address_point),
        sourceChargingLocation = stringResource(R.string.map_location_charging_source),
        unnamedCharging = stringResource(R.string.charging_place_unnamed),
        confirmedCharging = stringResource(R.string.charging_place_two_sources),
        cityCentroidLocation = stringResource(R.string.map_location_city_centroid),
        unknownLocation = stringResource(R.string.map_location_unknown),
    )
    LaunchedEffect(discovery, overlayLabels) {
        discovery?.setOverlayLabels(overlayLabels)
    }

    val lifecycleOwner = androidx.compose.ui.platform.LocalLifecycleOwner.current
    androidx.compose.runtime.DisposableEffect(lifecycleOwner, viewModel) {
        val observer = androidx.lifecycle.LifecycleEventObserver { _, event ->
            if (event == androidx.lifecycle.Lifecycle.Event.ON_RESUME) {
                viewModel.refreshAvailability()
                if (!GuidanceServiceState.current().active) discovery?.refreshPreferredMunicipality()
                saved?.refresh()
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
    }

    // The opened city's coordinate selects the offline-map region to offer.
    LaunchedEffect(discovery, discUi?.cityLatitude, discUi?.cityLongitude) {
        if (discovery != null) viewModel.onCityPoint(discUi?.cityLatitude, discUi?.cityLongitude)
    }

    // Initial viewport loads markers once when discovery has not fetched yet.
    LaunchedEffect(discovery) {
        if (discovery != null && discovery.ui.value.generation == 0L) {
            val initial = discovery.ui.value
            discovery.onViewport(
                initial.viewportLatitude,
                initial.viewportLongitude,
                initial.viewportRadiusMeters,
            )
        }
    }

    // Selection and source/product/period/connector switches reload the price sheet (MAP-19).
    LaunchedEffect(
        discUi?.selectedUuid,
        discUi?.selectedMarker,
        discUi?.connector,
        ui.source,
        ui.selectedFuelProduct,
        ui.selectedSurveyPeriod,
    ) {
        val sel = discUi?.selectedUuid
        val marker: MapOverlayMarker? = if (sel != null) {
            discUi.selectedMarker?.takeIf { it.uuid == sel }
                ?: discUi.selectableByUuid[sel]
                ?: discUi.clusters.flatMap { it.markers }.firstOrNull { it.uuid == sel }
                ?: discUi.selectedMembers.firstOrNull { it.uuid == sel }
        } else if (discovery == null) {
            sheet?.ui?.value?.marker
        } else {
            null
        }
        if (marker != null) {
            sheet?.select(
                marker = marker,
                source = ui.source,
                product = ui.selectedFuelProduct,
                surveyPeriod = ui.selectedSurveyPeriod,
                chargingConnector = discUi?.connector,
            )
        } else if (discovery != null) {
            sheet?.clear()
        }
    }

    // Keep the sheet mounted during a source change, but never display the preceding
    // quote while waiting for the selection effect, even for a single frame.
    val sheetUi = sheet?.ui?.collectAsStateWithLifecycle()?.value?.let { snapshot ->
        when {
            discovery == null -> snapshot
            snapshot.marker?.uuid != discUi?.selectedUuid -> null
            snapshot.source == ui.source && snapshot.product == ui.selectedFuelProduct &&
                snapshot.surveyPeriod == ui.selectedSurveyPeriod -> snapshot
            else -> MapSheetUi(
                marker = snapshot.marker,
                source = ui.source,
                product = ui.selectedFuelProduct,
                surveyPeriod = ui.selectedSurveyPeriod,
                generation = snapshot.generation,
                loading = true,
            )
        }
    }
    val activeMarker = sheetUi?.marker
    val routeVisible = routeOnMap || guidanceUi.active || guidanceUi.starting || guidanceUi.arrived
    // B-BR-MAP-PANEL-01: fuel, charging and combined stations share one panel.
    val station = activeMarker?.takeIf { !routeVisible && mapReady }
    var surface by remember { mutableStateOf(IntSize.Zero) }
    var panelHeight by remember(station?.uuid) { mutableIntStateOf(0) }
    val topInset = WindowInsets.statusBars.getTop(density)
    val visible = IntRect(0, topInset, surface.width, (surface.height - panelHeight).coerceAtLeast(topInset))
    // Selecting a station centres it once; a drag then leaves the camera to the user.
    val stationCentered = discUi?.stationFocused == true && visible.width >= 100 && visible.height >= 100
    val pinTracker = remember(station?.uuid) { FocusPinTracker(engineVisualScale(density.density)) }
    var distance by remember(station) { mutableStateOf<Int?>(null) }
    LaunchedEffect(station) {
        if (station != null) {
            distance = try {
                discovery?.stationDistance(context, station)
            } catch (_: SecurityException) {
                // The user can revoke permission while the panel is open.
                null
            }
        }
    }
    LaunchedEffect(station, visible, surface, stationCentered) {
        if (station != null && panelHeight > 0) {
            updateBottomInset(with(density) { panelHeight.toDp() } + MAP_CONTROL_GAP)
        }
        if (station != null && panelHeight > 0) {
            val focus = station.takeIf { stationCentered && it.canRouteByCoordinates }
            val before = discovery?.liveView()?.center
            discovery?.setStationViewport(focus, visible, surface)
            focus?.let { stationAnchor(it, visible, surface) }?.let { pinTracker.centered(it, before) }
        }
    }
    DisposableEffect(station != null, discovery) {
        onDispose {
            if (station != null) discovery?.setStationViewport(null, IntRect.Zero, surface)
        }
    }
    var showStations by rememberSaveable { mutableStateOf(false) }
    Box(modifier.fillMaxSize().onSizeChanged { surface = it }) {
        if (mapContent != null) {
            mapContent(Modifier.fillMaxSize())
        } else {
            RealMapHost(
                modifier = Modifier.fillMaxSize().onMapInteraction { discovery?.onMapInteraction() },
                onViewportChanged = if (guidanceUi.active || guidanceUi.starting) null else discovery?.let { it::onViewport },
                onReady = onMapReady,
                onStartupErrorChanged = { embeddedStartupFailed = it },
                recenterBottomInset = if (station != null) with(density) { panelHeight.toDp() + MAP_CONTROL_GAP } else bottomOverlayInset,
            )
        }

        if (station?.canRouteByCoordinates == true && panelHeight > 0 && visible.width >= 100 && visible.height >= 100) {
            // B-BR-MAP-FOCUS-01/02: the engine draws the focus pin; the exact
            // price follows it through drags and zooms instead of hiding.
            FocusedPriceLabel(
                price = sheetUi?.price?.takeIf { !it.isConditional && !it.stale && it.observedOn != null }?.amount,
                pin = MapCenter(station.latitude, station.longitude),
                tracker = pinTracker,
                visible = visible,
                surface = surface,
                camera = discovery,
            )
        }
        if (mapReady && !startupFailed && routeVisible) {
            MapRouteOverlay(
                route = routeUi,
                guidance = if (validatingStop) guidanceUi.copy(starting = true) else guidanceUi,
                onCurrentOrigin = ::chooseCurrentOrigin,
                onEdit = {
                    planner?.cancelOriginLookup()
                    addressTarget = null
                    showRoute = true
                },
                onDownloads = onOpenDownloads,
                onStart = ::startGuidance,
                onClose = ::closeRoute,
                onInsetChanged = ::updateBottomInset,
                onGuidanceViewport = { visible, surface -> planner?.setGuidanceViewport(visible, surface) },
                onCameraAction = { planner?.controlGuidanceCamera(it) },
                onVoiceMuted = guidance::setVoiceMuted,
                loadManeuvers = { planner?.guidanceManeuvers(routeLanguage).orEmpty() },
                tolls = { RouteTollsButton(tollUi) { showTolls = true } },
            )
        } else if (mapReady && !startupFailed && station == null) {
            Column(
                modifier = Modifier
                    .fillMaxSize()
                    .statusBarsPadding(),
            ) {
                MapControlsCard(
                    ui = ui,
                    municipalityName = discUi?.municipalityName,
                    cityLocationUnknown = discUi?.cityLocationUnknown == true,
                    offlineCached = discUi?.offlineCached == true || searchResults?.offlineCached == true,
                    pinDate = searchResults?.pinDate ?: discUi?.pinDate,
                    pinFailure = discUi?.pinFailure == true,
                    onOpenCity = { onOpenCity?.invoke() ?: run { showFilters = true } },
                    onSelectSource = viewModel::selectSource,
                    searchQuery = searchText,
                    assistantAction = if (discovery != null && discUi != null) {
                        {
                            MapAssistantAction(
                                discovery = discovery,
                                ui = discUi,
                                // The driver picks the station even when only one matches: a suggestion never opens a route.
                                onSearchCity = { name ->
                                    searchText = name
                                    discovery.onSuggestedName(discUi.municipalityCode, name) { searched, results ->
                                        searchText = searched
                                        showSearchResults = results.isNotEmpty()
                                    }
                                },
                            )
                        }
                    } else null,
                    onSearchQueryChanged = { value ->
                        searchText = value
                        val submitted = discovery?.ui?.value?.searchQuery.orEmpty()
                        if (submitted.isNotEmpty() && value.trim() != submitted) {
                            discovery?.clearSearch()
                            showSearchResults = false
                        }
                    },
                    onSearch = { query ->
                        discovery?.onSearch(discUi?.municipalityCode ?: "4106902", query) { results ->
                            if (searchText.trim() == query.trim()) {
                                val marker = results.singleOrNull()?.takeIf { it.canRouteByCoordinates }
                                if (marker != null && planner != null) {
                                    marker.stationRoutePoint()?.let { openPoint(it, stationUuid = marker.uuid) }
                                } else {
                                    showSearchResults = results.isNotEmpty()
                                }
                            }
                        }
                    },
                    searching = discUi?.searching == true,
                    searchStatus = when {
                        discUi?.searchFailed == true -> stringResource(R.string.map_station_search_failed)
                        searchResults?.items?.isEmpty() == true -> stringResource(R.string.map_no_results)
                        else -> null
                    },
                    onRetry = viewModel::retry,
                    onOpenDownloads = onOpenDownloads,
                    onOpenSaved = onOpenSaved,
                    onOpenRoute = if (planner != null) { { addressTarget = null; showRoute = true } } else null,
                    periodContent = {
                        periodContent(RealSheetPriceSource.parseSurveyWeek(ui.selectedSurveyPeriod)) { viewModel.refreshAvailability() }
                    },
                    modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                )
                ui.regionSuggestion?.let { suggestion ->
                    MapRegionSuggestionCard(
                        suggestion = suggestion,
                        onDownload = { if (viewModel.acceptRegionSuggestion()) onOpenDownloads() },
                        onDismiss = viewModel::dismissRegionSuggestion,
                        modifier = Modifier.padding(horizontal = 12.dp),
                    )
                }

                Spacer(Modifier.weight(1f))
                // The two round controls sit together just above the sheet, beside
                // the attribution: recenter (host) at sheet + gap, layers one gap above.
                val layersBottom = (sheetHeight + MAP_CONTROL_GAP * 2 + 56.dp - controlsHeight).coerceAtLeast(0.dp)
                Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.CenterEnd) {
                    Surface(
                        onClick = { showFilters = true },
                        shape = CircleShape,
                        color = MaterialTheme.colorScheme.surface,
                        contentColor = MaterialTheme.colorScheme.onSurface,
                        shadowElevation = 6.dp,
                        modifier = Modifier.padding(end = 16.dp, bottom = layersBottom).size(56.dp).testTag("map-layers"),
                    ) {
                        Box(contentAlignment = Alignment.Center) {
                            Icon(Icons.Default.Layers, contentDescription = stringResource(R.string.map_filters))
                        }
                    }
                }

                MapBottomControls(
                    onFilters = { showFilters = true },
                    onDownloads = onOpenDownloads,
                    modifier = Modifier.onSizeChanged { size ->
                        controlsHeight = with(density) { size.height.toDp() }
                    },
                    onSheetHeightChanged = { height ->
                        sheetHeight = height
                        updateBottomInset(height + MAP_CONTROL_GAP)
                    },
                )

            }
        } else if (!mapReady && !startupFailed) {
            // The host owns retry and terminal messages below this destination.
            MapScreenSkeleton()
        }
        if (station != null && sheet != null) {
            val reportProduct = if (station.charging && !station.fuel) "CHARGING" else ui.selectedFuelProduct.name
            StationPanel(
                ui = checkNotNull(sheetUi),
                distanceMeters = distance,
                onDismiss = {
                    discovery?.clearSelection()
                    sheet.clear()
                },
                onSelectSource = viewModel::selectSource,
                onRoute = {
                    val point = station.stationRoutePoint()
                    if (point != null && planner != null) openPoint(point, stationUuid = station.uuid)
                    else routeError = true
                },
                onOpenProfile = { onOpenStation(station.uuid, reportProduct) },
                onReport = { onReportStation(station.uuid, reportProduct) },
                routeError = routeError,
                onExpand = sheet::loadDetails,
                onOpenList = if (discUi?.listItems.isNullOrEmpty()) null else ({ showStations = true }),
                isFavorite = station.uuid in savedUi?.favoriteStationIds.orEmpty(),
                onToggleFavorite = saved?.let { { it.toggleFavorite(station) } },
                modifier = Modifier.align(Alignment.BottomCenter).onSizeChanged { panelHeight = it.height },
                onSwitchToCommunity = {
                    viewModel.selectSource(MapPriceSource.COMMUNITY)
                    if (discUi?.selectedUuid == null) {
                        sheet.select(
                            marker = station,
                            source = MapPriceSource.COMMUNITY,
                            product = ui.selectedFuelProduct,
                            surveyPeriod = ui.selectedSurveyPeriod,
                            chargingConnector = discUi?.connector,
                        )
                    }
                },
            )
        }
    }
    val guiding = guidanceUi.active || guidanceUi.starting
    LaunchedEffect(guiding, discUi?.selectedToll) {
        if (guiding) {
            showTolls = false
            if (discUi?.selectedToll != null) discovery.clearSelection()
        }
    }
    if (showTolls && !guiding) RouteTollsSheet(tollUi, tollActions, onDismiss = { showTolls = false })
    // B-BR-MAP-TOLL-01: nothing covers the map while the person drives.
    discUi?.selectedToll?.takeIf { !guiding }?.let { toll ->
        TollDetailSheet(toll, onDismiss = { discovery.clearSelection() })
    }
    if (showStations && discUi != null) {
        MapStationPicker(
            title = stringResource(R.string.vehicle_select_station),
            items = discUi.listItems,
            onSelect = { uuid -> showStations = false; discovery?.onSelection(uuid) },
            onDismiss = { showStations = false },
            tag = "map-nearby",
            selectedUuid = discUi.selectedUuid,
        )
    }

    // Explicit station choices are independent of discovery-driven panel geometry.
    if (showSearchResults && searchResults != null) {
        MapStationPicker(
            title = stringResource(R.string.vehicle_select_station),
            items = searchResults.items,
            onSelect = { uuid ->
                showSearchResults = false
                discovery?.onSearchResultSelected(uuid)
            },
            onDismiss = { showSearchResults = false },
            tag = "map-search-results",
        )
    }
    if (discUi?.expandedClusterId != null && discUi.selectedMembers.size > 1) {
        MapStationPicker(
            title = stringResource(R.string.map_cluster_title, discUi.selectedMembers.size),
            items = overlayListItems(emptyList(), overlayLabels, discUi.selectedMembers),
            onSelect = { uuid -> discovery?.onSelection(uuid) },
            onDismiss = { discovery?.dismissClusterExpansion() },
            tag = "map-cluster-chooser",
        )
    }

    val chargingCoverage = when {
        discUi == null || discUi.loading -> R.string.charging_open_sources
        !discUi.chargingSnapshotPresent || discUi.chargingError != null -> R.string.charging_catalog_unavailable
        discUi.error == null && discUi.selectableByUuid.values.none { it.charging } -> R.string.charging_map_gap
        else -> R.string.charging_open_sources
    }

    if (!guidanceUi.active && !guidanceUi.starting && !showRoute && !showFilters && !showFilterLocation) {
        ui.mobileDownloadPrompt?.let { region ->
            AlertDialog(
                onDismissRequest = viewModel::dismissMobileDownloadPrompt,
                icon = { Icon(Icons.Default.SignalCellularAlt, contentDescription = null) },
                title = { Text(stringResource(R.string.map_mobile_download_title)) },
                text = { Text(stringResource(R.string.map_mobile_download_message, region.name)) },
                confirmButton = {
                    Row(
                        modifier = Modifier.fillMaxWidth().height(IntrinsicSize.Min),
                        horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
                    ) {
                        TextButton(
                            onClick = viewModel::dismissMobileDownloadPrompt,
                            modifier = Modifier.weight(1f).fillMaxHeight(),
                            colors = ButtonDefaults.textButtonColors(contentColor = MaterialTheme.colorScheme.error),
                            border = AbastevoButtonDefaults.outlinedBorder(enabled = true),
                        ) {
                            Text(stringResource(R.string.map_mobile_download_dismiss), textAlign = TextAlign.Center)
                        }
                        Button(
                            onClick = {
                                if (viewModel.confirmMobileDownload(region.slug)) onOpenDownloads()
                            },
                            modifier = Modifier.weight(1f).fillMaxHeight(),
                            contentPadding = ButtonDefaults.TextButtonContentPadding,
                        ) {
                            Text(stringResource(R.string.map_mobile_download_confirm), textAlign = TextAlign.Center)
                        }
                    }
                },
            )
        }
    }

    if (showFilters) {
        MapFiltersDialog(
            source = ui.source,
            showFuel = discUi?.showFuel ?: true,
            showCharging = discUi?.showCharging ?: true,
            onSelectSource = viewModel::selectSource,
            onServiceFilter = { f, c -> discovery?.onServiceFilter(f, c) },
            onDismiss = { showFilters = false },
            chargingCoverageMessage = stringResource(chargingCoverage),
            onAddChargingSite = onAddChargingSite.takeIf { chargingCoverage == R.string.charging_map_gap },
            selectedFuelProduct = ui.selectedFuelProduct,
            selectedConnector = discUi?.connector,
            selectedCurrent = discUi?.current,
            selectedAccess = discUi?.access,
            selectedMinPowerKw = discUi?.minPowerKw,
            cityLabel = discUi?.municipalityName.orEmpty(),
            onOpenCity = { showFilterLocation = true },
            showTolls = discUi?.showTolls ?: true,
            onTollFilter = discovery?.let { it::onTollFilter },
            onApplyExtendedFilters = { f, c, product, conn, cur, acc, power ->
                viewModel.selectFuelProduct(product)
                discovery?.onApplyFilters(
                    showFuel = f,
                    showCharging = c,
                    fuelProduct = product,
                    connector = conn,
                    current = cur,
                    access = acc,
                    minPowerKw = power,
                    surveyPeriod = ui.selectedSurveyPeriod,
                )
            },
        )
    }

    if (showFilterLocation) {
        // Reuse the actual location page/catalog while keeping filter drafts composed.
        val locationPicker: com.anpfuel.app.ui.location.LocationPickerViewModel =
            hiltViewModel(key = "map-filter-location")
        LaunchedEffect(locationPicker) { locationPicker.loadStates() }
        androidx.compose.ui.window.Dialog(
            onDismissRequest = { showFilterLocation = false },
            properties = androidx.compose.ui.window.DialogProperties(usePlatformDefaultWidth = false),
        ) {
            com.anpfuel.app.ui.location.LocationPickerScreen(
                onNavigateBack = { showFilterLocation = false },
                onNavigateToHome = {
                    discovery?.refreshPreferredMunicipality()
                    showFilterLocation = false
                },
                viewModel = locationPicker,
                modifier = Modifier.fitsDialogWindow(),
            )
        }
    }
}

/** Gap between the bottom sheet and the round map controls, and between the controls. */
internal val MAP_CONTROL_GAP = 10.dp
