package com.anpfuel.app.navigation

import com.anpfuel.maps.engine.onMapInteraction

import androidx.compose.material.icons.filled.MyLocation
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.compose.ui.Modifier
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.navigation.NavGraph.Companion.findStartDestination
import androidx.navigation.NavHostController
import androidx.navigation.NavType
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.currentBackStackEntryAsState
import androidx.navigation.navArgument
import androidx.navigation.navDeepLink
import com.anpfuel.app.R
import com.anpfuel.app.capture.CaptureScreen
import com.anpfuel.app.ui.auth.AuthRoute
import com.anpfuel.app.ui.account.AccountScreen
import com.anpfuel.app.ui.community.CommunityScreen
import com.anpfuel.app.ui.components.LoadingState
import com.anpfuel.app.ui.history.HistoryScreen
import com.anpfuel.app.ui.help.HelpScreen
import com.anpfuel.app.ui.home.HomeScreen
import com.anpfuel.app.ui.location.LocationPickerScreen
import com.anpfuel.app.ui.onboarding.OnboardingScreen
import com.anpfuel.app.ui.premium.PremiumManagementScreen
import com.anpfuel.app.ui.premium.PremiumScreen
import com.anpfuel.app.ui.privacy.PrivacyScreen
import com.anpfuel.app.ui.profile.ProfileScreen
import com.anpfuel.app.ui.driver.DriverHubScreen
import com.anpfuel.app.ui.settings.SettingsScreen
import com.anpfuel.app.ui.stations.StationsScreen
import com.anpfuel.app.ui.vehicle.VehicleScreen
import com.anpfuel.app.ui.weekpicker.WeekPickerRoute
import com.anpfuel.app.viewmodel.AppStartViewModel
import com.anpfuel.domain.discovery.StationPageIdentity
import com.anpfuel.domain.share.PublicWebLinks

/** Keep Home under the picker so saving, Back and Explore cannot reveal onboarding. */
internal fun NavHostController.openFirstCityPicker() {
    navigate(Routes.HOME) {
        popUpTo(Routes.ONBOARDING) { inclusive = true }
        launchSingleTop = true
    }
    navigate(Routes.LOCATION) { launchSingleTop = true }
}

internal fun NavHostController.returnHomeAfterCitySelection() {
    navigate(Routes.HOME) {
        popUpTo(Routes.HOME) { inclusive = true }
        launchSingleTop = true
    }
}

internal fun NavHostController.returnToCommunity() {
    navigate(Routes.COMMUNITY) {
        popUpTo(graph.findStartDestination().id)
        launchSingleTop = true
    }
}

/** The capture leaves the stack: Back from the map goes to Comunidade, never to a price that was already sent. */
internal fun NavHostController.openNextMission(sentStationId: String) {
    returnToCommunity()
    navigate(Routes.missionsMap(sentStationId))
}

@Composable
fun AnpAppNavHost(
    navController: NavHostController,
    darkTheme: Boolean,
    onToggleTheme: () -> Unit,
    modifier: Modifier = Modifier,
    appStartViewModel: AppStartViewModel = hiltViewModel(),
) {
    val startDestination by appStartViewModel.startDestination.collectAsStateWithLifecycle()

    if (startDestination == null) {
        LoadingState(modifier = modifier)
        return
    }

    AnpNavGraph(
        navController = navController,
        startDestination = startDestination!!,
        darkTheme = darkTheme,
        onToggleTheme = onToggleTheme,
        modifier = modifier,
    )
    // B-BR-NOTIF-01: a tap on an Abastevo Android notification opens Notifications.
    val openNotifications by com.anpfuel.app.notification.NotificationOpenRequest.requested.collectAsStateWithLifecycle()
    androidx.compose.runtime.LaunchedEffect(openNotifications, startDestination) {
        if (openNotifications && startDestination != Routes.ONBOARDING) {
            com.anpfuel.app.notification.NotificationOpenRequest.consume()
            navController.navigate(Routes.NOTIFICATIONS) { launchSingleTop = true }
        }
    }
    // B-BR-HELP-07: a tap on a support reply, or on a finished recording, opens its screen.
    val openHelpdesk by com.anpfuel.app.notification.HelpdeskOpenRequest.requested.collectAsStateWithLifecycle()
    androidx.compose.runtime.LaunchedEffect(openHelpdesk, startDestination) {
        val route = openHelpdesk ?: return@LaunchedEffect
        if (startDestination == Routes.ONBOARDING) return@LaunchedEffect
        com.anpfuel.app.notification.HelpdeskOpenRequest.consume()
        val shown = navController.currentBackStackEntry
        val shownRoute = shown?.arguments?.getString(Routes.HELPDESK_REPORT_ARG)
            ?.let(Routes::helpdeskReportOrNull) ?: shown?.destination?.route
        if (shownRoute != route) navController.navigate(route)
    }
}

@Composable
fun AnpNavGraph(
    navController: NavHostController,
    startDestination: String,
    darkTheme: Boolean,
    onToggleTheme: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val navBackStackEntry by navController.currentBackStackEntryAsState()
    val currentRoute = navBackStackEntry?.destination?.route
    val returnToCommunity: () -> Unit = navController::returnToCommunity
    val toNextMission: (String) -> Unit = navController::openNextMission
    val mapDiscovery: com.anpfuel.app.ui.map.MapDiscoveryViewModel = hiltViewModel()
    var pendingRouteTarget by com.anpfuel.app.ui.map.rememberPendingRouteTarget()
    val guidance by com.anpfuel.app.ui.map.GuidanceServiceState.flow.collectAsStateWithLifecycle()
    val followingRoute = guidance.active || guidance.starting
    val onRouteToStation: (String, String) -> Unit = { query, label ->
        com.anpfuel.app.ui.map.MapRouteTarget.fromStationQuery(query, label)?.let { target ->
            pendingRouteTarget = target
            navController.navigateToTabBase(Routes.MAP)
        }
    }
    val isMapRoute = currentRoute == Routes.MAP || currentRoute == Routes.MAP_PLAN || currentRoute == Routes.MISSIONS_MAP
    var mapHostStarted by rememberSaveable { mutableStateOf(isMapRoute) }
    var mapReady by remember { mutableStateOf(false) }
    var mapStartupFailed by remember { mutableStateOf(false) }
    var mapBottomOverlayInset by remember { mutableStateOf(164.dp) }
    LaunchedEffect(isMapRoute) {
        if (isMapRoute) mapHostStarted = true
    }
    val mapRecenter = stringResource(R.string.map_recenter)
    val mapInitError = stringResource(R.string.map_unavailable)
    val mapRetry = stringResource(R.string.map_retry)
    val mapLocationDenied = stringResource(R.string.map_host_location_denied)
    val mapGpsOff = stringResource(R.string.map_host_gps_off)
    val mapWaitingFix = stringResource(R.string.map_host_waiting_fix)
    // The review of a price photo keeps its own send button at the bottom.
    var reviewingPrices by remember { mutableStateOf(false) }
    // So does the missions map after a price. Apart from the review, which ends while this one is already open.
    var showingSentPrice by remember { mutableStateOf(false) }
    // And an open game its own buttons.
    var playingGame by remember { mutableStateOf(false) }
    val tabRoutes = setOf(Routes.HOME, Routes.COMMUNITY, Routes.MAP, Routes.PROFILE)

    Scaffold(
        modifier = modifier,
        contentWindowInsets = WindowInsets(0, 0, 0, 0),
        bottomBar = {
            if (currentRoute != Routes.ENTERPRISE_CONTEXT && currentRoute != Routes.COINS_JOIN && !reviewingPrices && !showingSentPrice && !playingGame && (!isMapRoute || !guidance.active)) {
                AbastevoBottomBar(
                    currentRoute = currentRoute,
                    onNavigateToTab = navController::navigateToTabBase,
                )
            }
        },
    ) { innerPadding ->
        Box(
            modifier = Modifier
                .fillMaxSize()
                .padding(innerPadding)
                .consumeWindowInsets(innerPadding),
        ) {
            if (mapHostStarted) {
                val showMissionError = mapStartupFailed && currentRoute == Routes.MISSIONS_MAP
                com.anpfuel.maps.engine.MapHost(
                    modifier = Modifier.matchParentSize()
                        .padding(
                            top = if (showMissionError) 72.dp else 0.dp,
                            bottom = if (showMissionError) mapBottomOverlayInset else 0.dp,
                        )
                        .onMapInteraction(mapDiscovery::onMapInteraction),
                    darkMode = darkTheme,
                    recenterDescription = mapRecenter,
                    initErrorMessage = mapInitError,
                    retryLabel = mapRetry,
                    locationDeniedMessage = mapLocationDenied,
                    gpsOffMessage = mapGpsOff,
                    waitingForFixMessage = mapWaitingFix,
                    onViewportChanged = if (followingRoute) null else mapDiscovery::onViewport,
                    onReady = { mapReady = it },
                    onStartupErrorChanged = { mapStartupFailed = it },
                    active = isMapRoute,
                    showRecenterControls = !followingRoute,
                    recenterBottomInset = mapBottomOverlayInset,
                    // The map tab draws its 56 dp layers control above recenter (10 dp gap).
                    statusClearance = 66.dp,
                    recenterIcon = {
                        androidx.compose.material3.Icon(
                            androidx.compose.material.icons.Icons.Default.MyLocation,
                            contentDescription = null,
                        )
                    },
                )
            }
            if (!isMapRoute) {
                Box(
                    Modifier
                        .matchParentSize()
                        .background(MaterialTheme.colorScheme.background),
                )
            }
            NavHost(
                navController = navController,
                startDestination = startDestination,
                modifier = Modifier.fillMaxSize(),
                enterTransition = {
                    if (initialState.destination.route in tabRoutes && targetState.destination.route in tabRoutes) {
                        EnterTransition.None
                    } else {
                        fadeIn()
                    }
                },
                exitTransition = {
                    if (initialState.destination.route in tabRoutes && targetState.destination.route in tabRoutes) {
                        ExitTransition.None
                    } else {
                        fadeOut()
                    }
                },
            ) {
        composable(Routes.ONBOARDING) {
            OnboardingScreen(
                onNavigateToHome = {
                    navController.navigate(Routes.HOME) {
                        popUpTo(Routes.ONBOARDING) { inclusive = true }
                    }
                },
                onNavigateToLocation = navController::openFirstCityPicker,
            )
        }
        composable(Routes.HOME) {
            HomeScreen(
                darkTheme = darkTheme,
                onNavigate = navController::navigate,
                onRouteToStation = onRouteToStation,
            )
        }
        composable(Routes.COMMUNITY) {
            com.anpfuel.app.ui.coins.WithLatePriceSent(
                onNextMission = { navController.navigate(Routes.missionsMap(it)) },
                onJoin = { navController.navigate(Routes.COINS_JOIN) },
                onHideTabs = { showingSentPrice = it },
            ) {
                CommunityScreen(
                    darkTheme = darkTheme,
                    onNavigate = navController::navigate,
                    onTab = navController::navigateToTabBase,
                )
            }
        }
        composable(Routes.COINS_WALLET) {
            com.anpfuel.app.ui.coins.CoinsWalletScreen(
                onNavigateBack = { navController.popBackStack() },
                onContribute = { navController.navigate(Routes.CAPTURE) },
                onSignIn = { navController.navigate(Routes.AUTH) },
                onJoin = {
                    navController.navigate(Routes.COINS_JOIN) {
                        popUpTo(Routes.COINS_WALLET) { inclusive = true }
                        launchSingleTop = true
                    }
                },
            )
        }
        composable(Routes.COINS_JOIN) {
            com.anpfuel.app.ui.coins.CoinsJoinScreen(
                onNavigateBack = { navController.popBackStack() },
                onSignIn = { navController.navigate(Routes.AUTH) },
                onJoined = {
                    navController.navigate(Routes.COINS_WALLET) {
                        popUpTo(Routes.COINS_JOIN) { inclusive = true }
                        launchSingleTop = true
                    }
                },
            )
        }
        composable(
            route = Routes.MISSIONS_MAP,
            arguments = listOf(navArgument("stationId") { type = NavType.StringType; nullable = true; defaultValue = null }),
        ) {
            com.anpfuel.app.ui.coins.MissionsMapScreen(
                discovery = mapDiscovery,
                mapReady = mapReady,
                mapStartupFailed = mapStartupFailed,
                onNavigate = navController::navigate,
                onBack = { navController.popBackStack() },
                onInformPrice = { navController.navigate(it?.let { id -> Routes.capture(id) } ?: Routes.CAPTURE) },
                // The missions stay below the route, so Back returns to them with the same choice.
                onRoute = { mission ->
                    val latitude = mission.latitude
                    val longitude = mission.longitude
                    if (latitude != null && longitude != null) {
                        com.anpfuel.app.ui.map.MapRouteTarget.fromStationQuery("$latitude,$longitude", mission.stationName)?.let { target ->
                            pendingRouteTarget = target
                            navController.navigate(Routes.MAP) { launchSingleTop = true }
                        }
                    }
                },
                // Without the program the map is the usual one.
                onClosed = {
                    navController.popBackStack()
                    navController.navigateToTabBase(Routes.MAP)
                },
                onDone = returnToCommunity,
                onHideTabs = { showingSentPrice = it },
                onBottomInset = { mapBottomOverlayInset = it },
            )
        }
        composable(Routes.FORUM_FEED) {
            com.anpfuel.app.ui.forum.ForumScreen(
                onBack = { navController.popBackStack() },
                onOpenPost = { postId -> Routes.forumPostOrNull(postId)?.let(navController::navigate) },
                onNewTopic = { navController.navigate(Routes.FORUM_NEW_TOPIC) },
            )
        }
        composable(
            route = Routes.FORUM_POST,
            arguments = listOf(
                navArgument("postId") { type = NavType.StringType },
            ),
        ) {
            com.anpfuel.app.ui.forum.ForumDetailScreen(
                onBack = { navController.popBackStack() },
                onSignIn = { navController.navigate(Routes.AUTH) },
                onEditTopic = { topicId -> Routes.forumEditTopicOrNull(topicId)?.let(navController::navigate) },
            )
        }
        composable(Routes.FORUM_NEW_TOPIC) {
            com.anpfuel.app.ui.forum.ForumTopicFormScreen(
                onBack = { navController.popBackStack() },
                onSignIn = { navController.navigate(Routes.AUTH) },
                onTopicCreated = { navController.popBackStack() },
            )
        }
        composable(
            route = Routes.FORUM_EDIT_TOPIC,
            arguments = listOf(
                navArgument("topicId") { type = NavType.StringType },
            ),
        ) {
            com.anpfuel.app.ui.forum.ForumTopicFormScreen(
                onBack = { navController.popBackStack() },
                onSignIn = { navController.navigate(Routes.AUTH) },
                onTopicEdited = { navController.popBackStack() },
                onTopicRemoved = { navController.popBackStack() },
            )
        }
        composable(
            route = Routes.MAP,
            deepLinks = listOf(
                navDeepLink { uriPattern = "anpfuel://map" },
            ),
        ) {
            MapDestination(
                navController, mapDiscovery, mapReady, mapStartupFailed,
                routeTarget = pendingRouteTarget,
                onRouteTargetConsumed = { pendingRouteTarget = null },
                onBottomOverlayInsetChanged = { mapBottomOverlayInset = it },
            )
        }
        composable(
            route = Routes.MAP_PLAN,
            arguments = listOf(navArgument("tripId") { type = NavType.StringType }),
        ) { entry ->
            val planViewModel: com.anpfuel.app.ui.map.MapPlanViewModel = hiltViewModel()
            val trip by planViewModel.trip.collectAsStateWithLifecycle()
            val tripId = entry.arguments?.getString("tripId").orEmpty()
            androidx.compose.runtime.LaunchedEffect(tripId) { planViewModel.load(tripId) }
            MapDestination(navController, mapDiscovery, mapReady, mapStartupFailed, trip, onBottomOverlayInsetChanged = { mapBottomOverlayInset = it })
        }
        composable(Routes.MAP_SAVED) {
            com.anpfuel.app.ui.map.SavedScreen(
                onOpenPremium = { navController.navigate(Routes.PREMIUM) },
                onBack = { navController.popBackStack() },
                onOpenTrip = { navController.navigate(Routes.mapPlan(it)) },
            )
        }
        composable(Routes.MAP_CITY) {
            LocationPickerScreen(
                onNavigateBack = { navController.popBackStack() },
                onNavigateToHome = { navController.popBackStack() },
            )
        }
        composable("map/downloads") {
            com.anpfuel.app.ui.map.MapDownloadsScreen(
                onBack = { navController.popBackStack() },
            )
        }
        composable(
            route = Routes.MAP_CHARGING_COMMUNITY,
            arguments = listOf(
                navArgument("placeId") { type = NavType.StringType },
            ),
        ) {
            com.anpfuel.app.ui.charging.ChargingCommunityScreen(
                onNavigateBack = { navController.popBackStack() },
            )
        }
        composable(
            route = Routes.MAP_STATION_PAGE,
            arguments = listOf(
                navArgument("stationKey") { type = NavType.StringType },
                navArgument("fuelProduct") { type = NavType.StringType; defaultValue = "GASOLINE_REGULAR" },
            ),
            deepLinks = listOf(
                navDeepLink { uriPattern = "anpfuel://map/station/{stationKey}?fuelProduct={fuelProduct}" },
                // B-BR-SHARE-03: the public station page link, with or without its trailing slash.
                navDeepLink { uriPattern = "${PublicWebLinks.ORIGIN}/postos/{stationKey}/" },
                navDeepLink { uriPattern = "${PublicWebLinks.ORIGIN}/postos/{stationKey}" },
            ),
        ) {
            com.anpfuel.app.ui.stations.StationPageScreen(
                onBack = { navController.popBackStack() },
                onReportCharging = { navController.navigate(Routes.mapChargingCommunity(it)) },
                onSignIn = { navController.navigate(Routes.AUTH) },
                onUpdatePrice = { stationId, fuel -> navController.navigate(Routes.capture(stationId, fuel)) },
                onQuality = { stationId, fuel -> navController.navigate(Routes.stationQuality(stationId, fuel)) },
                onRouteToStation = onRouteToStation,
            )
        }
        composable(Routes.PROFILE) {
            ProfileScreen(
                darkTheme = darkTheme,
                onToggleTheme = onToggleTheme,
                onNavigate = navController::navigate,
                onOpenPremium = {
                    navController.navigate(Routes.PREMIUM) { launchSingleTop = true }
                },
                onOpenContributors = {
                    navController.navigate(Routes.CONTRIBUTORS) { launchSingleTop = true }
                },
            )
        }
        composable(Routes.CONTRIBUTORS) {
            com.anpfuel.app.ui.contributors.ContributorsScreen(
                onNavigateBack = { navController.popBackStack() },
                onClaimClick = {
                    navController.navigate(Routes.CONTRIBUTOR_CLAIM) { launchSingleTop = true }
                },
            )
        }
        composable(Routes.CONTRIBUTOR_CLAIM) {
            com.anpfuel.app.ui.contributors.ClaimScreen(
                onNavigateBack = { navController.popBackStack() },
                onEditProfile = {
                    navController.navigate(Routes.CONTRIBUTOR_PROFILE) { launchSingleTop = true }
                },
            )
        }
        composable(Routes.CONTRIBUTOR_PROFILE) {
            com.anpfuel.app.ui.contributors.ProfileEditScreen(
                onNavigateBack = { navController.popBackStack() },
            )
        }
        composable(Routes.GAMES) {
            com.anpfuel.app.games.GamesScreen(onNavigateBack = { navController.popBackStack() }, onPlaying = { playingGame = it })
        }
        composable(
            route = "city/{uf}/{slug}",
            deepLinks = cityLinkPatterns.map { pattern -> navDeepLink { uriPattern = pattern } },
        ) { entry ->
            val picker = androidx.hilt.navigation.compose.hiltViewModel<com.anpfuel.app.ui.location.LocationPickerViewModel>()
            LaunchedEffect(entry) {
                picker.openSharedCity(entry.arguments?.getString("uf").orEmpty(), entry.arguments?.getString("slug").orEmpty())
            }
            LocationPickerScreen(
                onNavigateBack = { navController.returnHomeAfterCitySelection() },
                onNavigateToHome = navController::returnHomeAfterCitySelection,
                viewModel = picker,
            )
        }
        composable(Routes.LOCATION) {
            LocationPickerScreen(
                onNavigateBack = { navController.popBackStack() },
                onNavigateToHome = navController::returnHomeAfterCitySelection,
            )
        }
        composable(Routes.HISTORY) {
            HistoryScreen(onNavigateBack = { navController.popBackStack() })
        }
        composable(Routes.STATION_MANAGEMENT, arguments = listOf(navArgument("stationId") { type = NavType.StringType })) {
            com.anpfuel.app.ui.stationprofile.StationManagementScreen(
                onBack = { navController.popBackStack() }, onSignIn = { navController.navigate(Routes.AUTH) },
            )
        }
        composable(Routes.STATION_CLAIM, arguments = listOf(navArgument("stationId") { type = NavType.StringType })) {
            com.anpfuel.app.ui.stationprofile.StationClaimScreen(
                onBack = { navController.popBackStack() },
                onSignIn = { navController.navigate(Routes.AUTH) },
                onManage = { navController.navigate(Routes.stationManagement(it)) },
            )
        }
        composable(Routes.STATION_PAGE, arguments = listOf(
            navArgument("stationKey") { type = NavType.StringType },
            navArgument("fuelProduct") { type = NavType.StringType; defaultValue = "GASOLINE_REGULAR" },
        )) {
            com.anpfuel.app.ui.stations.StationPageScreen(
                onBack = { navController.popBackStack() },
                onReportCharging = { navController.navigate(Routes.chargingCommunity(it)) },
                onSignIn = { navController.navigate(Routes.AUTH) },
                onUpdatePrice = { stationId, fuel -> navController.navigate(Routes.capture(stationId, fuel)) },
                onQuality = {stationId,fuel -> navController.navigate(Routes.stationQuality(stationId,fuel))},
                onRouteToStation = onRouteToStation,
            )
        }
        composable(Routes.STATION_QUALITY,arguments=listOf(
            navArgument("stationId"){type=NavType.StringType},
            navArgument("fuelProduct"){type=NavType.StringType;defaultValue="GASOLINE_REGULAR"},
        )) {
            com.anpfuel.app.ui.quality.QualityScreen(onBack={navController.popBackStack()},onReports={station,fuel,revision,sample ->
                navController.navigate(Routes.qualityReports(station,fuel,revision,sample))
            })
        }
        composable(Routes.QUALITY_REPORTS,arguments=listOf(
            navArgument("stationId"){type=NavType.StringType},
            navArgument("fuelProduct"){type=NavType.StringType;defaultValue="GASOLINE_REGULAR"},
            navArgument("revisionId"){type=NavType.StringType;defaultValue=""},
            navArgument("sampleRef"){type=NavType.StringType;defaultValue=""},
        )) {
            com.anpfuel.app.ui.quality.QualityReportsScreen(
                onBack={navController.popBackStack()},
                onSignIn={navController.navigate(Routes.AUTH)},
                // BUC-FQ-05: a report belongs to a station; the empty history leads to the station list.
                onChooseStation={navController.navigate(Routes.STATIONS)},
            )
        }
        composable(Routes.OCCURRENCE_EXPLORER) {
            com.anpfuel.app.ui.occurrence.OccurrenceExplorerScreen(
                onBack = { navController.popBackStack() },
                onDetail = { recordId -> navController.navigate(Routes.occurrenceDetail(recordId)) },
            )
        }
        composable(Routes.OCCURRENCE_DETAIL, arguments = listOf(navArgument("recordId") { type = NavType.StringType })) {
            val recordId = it.arguments?.getString("recordId").orEmpty()
            com.anpfuel.app.ui.occurrence.OccurrenceDetailScreen(recordId = recordId, onBack = { navController.popBackStack() })
        }
        composable(Routes.STATION_PROFILE, arguments = listOf(navArgument("stationId") { type = NavType.StringType })) {
            com.anpfuel.app.ui.stationprofile.StationProfileScreen(
                onBack = { navController.popBackStack() },
                onClaim = { navController.navigate(Routes.stationClaim(it)) },
            )
        }
        composable(Routes.STATIONS) {
            StationsScreen(
                onNavigateBack = { navController.popBackStack() },
                onSuggestStation = { navController.navigate(Routes.SUGGEST) },
                onOpenMasterExplore = { navController.navigate(Routes.MASTER_EXPLORE) },
                onOpenStation = { stationKey, fuel -> navController.navigate(Routes.stationPage(stationKey, fuel)) },
                onRouteToStation = onRouteToStation,
            )
        }
        composable(
            route = Routes.STATIONS_WITH_FUEL,
            arguments = listOf(
                navArgument("fuelProduct") { type = NavType.StringType },
            ),
        ) {
            StationsScreen(
                onNavigateBack = { navController.popBackStack() },
                onSuggestStation = { navController.navigate(Routes.SUGGEST) },
                onOpenMasterExplore = { navController.navigate(Routes.MASTER_EXPLORE) },
                onOpenStation = { stationKey, fuel -> navController.navigate(Routes.stationPage(stationKey, fuel)) },
                onRouteToStation = onRouteToStation,
            )
        }
        composable(Routes.MASTER_EXPLORE) {
            com.anpfuel.app.ui.master.MasterExploreScreen(
                onNavigateBack = { navController.popBackStack() },
                onOpenOccurrences = { navController.navigate(Routes.OCCURRENCE_EXPLORER) },
                onOpenCharging = { vehicleId -> navController.navigate(Routes.chargingExplore(vehicleId)) },
                onOpenVehicles = { navController.navigate(Routes.VEHICLES) },
            )
        }
        composable(Routes.VEHICLES) {
            VehicleScreen(
                onNavigateBack = { navController.popBackStack() },
                onOpenPremium = { navController.navigate(Routes.PREMIUM) { launchSingleTop = true } },
                onOpenEntries = { vehicleId ->
                    navController.navigate(Routes.vehicleEntries(vehicleId.value))
                },
                onOpenCharging = { vehicleId ->
                    navController.navigate(Routes.chargingExplore(vehicleId.value))
                },
                onOpenDriverHub = { navController.navigate(Routes.DRIVER_HUB) },
            )
        }
        composable(
            route = Routes.DRIVER_WORK,
            arguments = listOf(navArgument("vehicleId") { type = NavType.StringType }),
        ) { entry ->
            com.anpfuel.app.ui.driver.work.DriverWorkScreen(
                vehicleId = entry.arguments?.getString("vehicleId").orEmpty(),
                onNavigateBack = { navController.popBackStack() },
            )
        }
        composable(Routes.DRIVER_HUB) {
            DriverHubScreen(
                onNavigateBack = { navController.popBackStack() },
                onOpenVehicles = { navController.navigate(Routes.VEHICLES) },
                onOpenEntries = { vehicleId -> navController.navigate(Routes.vehicleEntries(vehicleId)) },
                onOpenMonthly = { vehicleId -> navController.navigate(Routes.monthlyIndicators(vehicleId)) },
                onOpenRefuel = { vehicleId -> navController.navigate(Routes.vehicleEntriesAction(vehicleId, "refuel")) },
                onOpenCharge = { vehicleId -> navController.navigate(Routes.vehicleEntriesAction(vehicleId, "charge")) },
                onOpenWork = { vehicleId -> navController.navigate(Routes.driverWork(vehicleId)) },
                onOpenPremium = { navController.navigate(Routes.PREMIUM) { launchSingleTop = true } },
                onSignIn = { navController.navigate(Routes.AUTH) },
                onOpenTripCalculator = { navController.navigate(Routes.tripCalculator(fromRoute = false)) },
            )
        }
        composable(
            route = Routes.TRIP_CALCULATOR,
            arguments = listOf(navArgument("fromRoute") { type = NavType.BoolType; defaultValue = false }),
        ) {
            com.anpfuel.app.ui.roadcost.TripCalculatorScreen(
                onNavigateBack = { navController.popBackStack() },
                onOpenPremium = { navController.navigate(Routes.PREMIUM) { launchSingleTop = true } },
                onSignIn = { navController.navigate(Routes.AUTH) },
            )
        }
        composable(
            route = Routes.CHARGING_EXPLORE,
            arguments = listOf(
                navArgument("vehicleId") { type = NavType.StringType },
            ),
        ) { backStackEntry ->
            val vehicleId = backStackEntry.arguments?.getString("vehicleId").orEmpty()
            com.anpfuel.app.ui.charging.ChargingExploreScreen(
                vehicleId = vehicleId,
                onAddChargingSite = { navController.navigate(Routes.SUGGEST_CHARGING) },
                onNavigateBack = { navController.popBackStack() },
                onOpenCommunity = { placeId -> navController.navigate(Routes.chargingCommunity(placeId)) },
            )
        }
        composable(
            route = Routes.CHARGING_COMMUNITY,
            arguments = listOf(
                navArgument("placeId") { type = NavType.StringType },
            ),
        ) {
            com.anpfuel.app.ui.charging.ChargingCommunityScreen(
                onNavigateBack = { navController.popBackStack() },
            )
        }
        composable(
            route = Routes.VEHICLE_ENTRIES_ACTION,
            arguments = listOf(
                navArgument("vehicleId") { type = NavType.StringType },
                navArgument("action") { type = NavType.StringType; defaultValue = "" },
                navArgument("centavos") { type = NavType.StringType; defaultValue = "" },
            ),
        ) { backStackEntry ->
            val vehicleId = backStackEntry.arguments?.getString("vehicleId").orEmpty()
            val action = backStackEntry.arguments?.getString("action").orEmpty()
            com.anpfuel.app.ui.ledger.LedgerEntriesScreen(
                vehicleId = vehicleId,
                onNavigateBack = { navController.popBackStack() },
                onOpenMonthly = { id -> navController.navigate(Routes.monthlyIndicators(id)) },
                initialDataset = when (action) {
                    "refuel" -> com.anpfuel.domain.premium.LedgerDataset.REFUEL
                    "charge" -> com.anpfuel.domain.premium.LedgerDataset.CHARGE
                    else -> null
                },
                initialTollCentavos = Routes.tollExpenseCentavos(
                    action, backStackEntry.arguments?.getString("centavos").orEmpty(),
                ),
            )
        }
        composable(
            route = Routes.VEHICLE_ENTRIES,
            arguments = listOf(
                navArgument("vehicleId") { type = NavType.StringType },
            ),
        ) { backStackEntry ->
            val vehicleId = backStackEntry.arguments?.getString("vehicleId").orEmpty()
            com.anpfuel.app.ui.ledger.LedgerEntriesScreen(
                vehicleId = vehicleId,
                onNavigateBack = { navController.popBackStack() },
                onOpenMonthly = { id -> navController.navigate(Routes.monthlyIndicators(id)) },
            )
        }
        composable(
            route = Routes.MONTHLY_INDICATORS,
            arguments = listOf(
                navArgument("vehicleId") { type = NavType.StringType },
            ),
        ) { backStackEntry ->
            val vehicleId = backStackEntry.arguments?.getString("vehicleId").orEmpty()
            com.anpfuel.app.ui.monthly.MonthlyIndicatorsScreen(
                vehicleId = vehicleId,
                onNavigateBack = { navController.popBackStack() },
            )
        }
        composable(Routes.AUTH) {
            AuthRoute(onNavigateBack = { navController.popBackStack() })
        }
        composable(Routes.LEDGER_SYNC) {
            com.anpfuel.app.ui.sync.LedgerSyncScreen(onNavigateBack = { navController.popBackStack() })
        }
        composable(Routes.ACCOUNT) {
            AccountScreen(
                onNavigateToLedgerSync = { navController.navigate(Routes.LEDGER_SYNC) },
                onNavigateBack = { navController.popBackStack() },
                onNavigateToAuth = { navController.navigate(Routes.AUTH) },
                onOpenPremium = {
                    navController.navigate(Routes.PREMIUM) { launchSingleTop = true }
                },
                onOpenBlockedUsers = {
                    navController.navigate(Routes.BLOCKED_USERS) { launchSingleTop = true }
                },
            )
        }
        composable(Routes.BLOCKED_USERS) {
            com.anpfuel.app.ui.safety.BlockedUsersScreen(
                onNavigateBack = { navController.popBackStack() },
                onSignIn = { navController.navigate(Routes.AUTH) },
            )
        }
        composable(Routes.ENTERPRISE_INVITATION) {
            com.anpfuel.app.ui.enterprise.EnterpriseInvitationScreen(
                onNavigateBack = { navController.popBackStack() },
                onSignIn = { navController.navigate(Routes.ENTERPRISE_REAUTH) },
                onContexts = {
                    navController.navigate(Routes.ENTERPRISE_CONTEXT) {
                        popUpTo(Routes.ENTERPRISE_INVITATION) { inclusive = true }
                        launchSingleTop = true
                    }
                },
            )
        }
        composable(Routes.ENTERPRISE_CONTEXT) {
            com.anpfuel.app.ui.enterprise.EnterpriseContextScreen(
                onPersonal = {
                    navController.navigate(Routes.PROFILE) {
                        popUpTo(Routes.ENTERPRISE_CONTEXT) { inclusive = true }
                        launchSingleTop = true
                    }
                },
                onSignIn = { navController.navigate(Routes.ENTERPRISE_REAUTH) },
                onInvitation = { navController.navigate(Routes.ENTERPRISE_INVITATION) },
                // EMP-ROUTE-004 (EDR-345): the in-app address hand-off of the station action; the driver confirms the search result.
                onNavigate = { query -> pendingRouteTarget = com.anpfuel.app.ui.map.MapRouteTarget.Address(query)
                    navController.navigateToTabBase(Routes.MAP) },
                guiding = guidance.active,
                guidanceSpeedCmPerSecond = guidance.speedCmPerSecond.takeIf { guidance.active },
                mayReviewNow = {
                    val now = com.anpfuel.app.ui.map.GuidanceServiceState.current()
                    com.anpfuel.domain.enterprise.route.DrivingModePolicy.canReview(now.active, now.speedCmPerSecond)
                },
                onNavigateTripStop = { target ->
                    pendingRouteTarget = target
                    navController.navigateToTabBase(Routes.MAP)
                },
            )
        }
        composable(Routes.ENTERPRISE_REAUTH) {
            AuthRoute(
                onNavigateBack = { navController.popBackStack() },
                requireFreshProof = true,
            )
        }
        composable(Routes.PREMIUM) {
            PremiumScreen(
                onBack = { navController.popBackStack() },
                onSignIn = { navController.navigate(Routes.AUTH) },
                onManageSubscription = {
                    navController.navigate(Routes.PREMIUM_MANAGEMENT) { launchSingleTop = true }
                },
            )
        }
        composable(Routes.PREMIUM_MANAGEMENT) {
            PremiumManagementScreen(
                onBack = { navController.popBackStack() },
                onSignIn = { navController.navigate(Routes.AUTH) },
            )
        }
        composable(Routes.NOTIFICATIONS) {
            com.anpfuel.app.ui.notifications.NotificationsScreen(
                onNavigateBack = { navController.popBackStack() },
                onOpenTarget = { target ->
                    when (target) {
                        is com.anpfuel.app.ui.notifications.NotificationTarget.ForumTopic ->
                            Routes.forumPostOrNull(target.topicId)?.let { navController.navigate(it) }
                        is com.anpfuel.app.ui.notifications.NotificationTarget.HelpdeskReport ->
                            Routes.helpdeskReportOrNull(target.reportId)?.let { navController.navigate(it) }
                        com.anpfuel.app.ui.notifications.NotificationTarget.Contributions -> navController.navigate(Routes.CONTRIBUTIONS)
                        com.anpfuel.app.ui.notifications.NotificationTarget.Explore -> navController.navigate(Routes.HOME) {
                            popUpTo(navController.graph.findStartDestination().id)
                            launchSingleTop = true
                        }
                        is com.anpfuel.app.ui.notifications.NotificationTarget.Station ->
                            if (StationPageIdentity.parse(target.stationId) != null) {
                                navController.navigate(Routes.stationPage(target.stationId, target.fuel))
                            }
                    }
                },
                onOpenSettings = { navController.navigate(Routes.SETTINGS) },
                onSignIn = { navController.navigate(Routes.AUTH) },
                onOpenPremium = { navController.navigate(Routes.PREMIUM) { launchSingleTop = true } },
            )
        }
        composable(Routes.SETTINGS) {
            SettingsScreen(
                onNavigateBack = { navController.popBackStack() },
                onNavigateToAuth = { navController.navigate(Routes.AUTH) },
                onNavigateToPrivacy = { navController.navigate(Routes.PRIVACY) },
                onNavigateToOnboarding = {
                    navController.navigate(Routes.ONBOARDING) {
                        popUpTo(Routes.HOME) { inclusive = true }
                    }
                },
                onNavigateToWeekPicker = {
                    navController.navigate(Routes.WEEK_PICKER)
                },
            )
        }
        composable(Routes.CONTRIBUTIONS) {
            com.anpfuel.app.ui.profile.MyContributionsScreen(
                onNavigateBack = { navController.popBackStack() },
                onContribute = { navController.navigate(Routes.CAPTURE) },
            )
        }
        composable(Routes.CAPTURE) {
            CaptureScreen(
                onNavigateBack = { navController.popBackStack() },
                onReturnCommunity = returnToCommunity,
                onChooseCity = { navController.navigate(Routes.LOCATION) },
                onReviewing = { reviewingPrices = it },
                priceSent = hiltViewModel(),
                onNextMission = toNextMission,
                onJoinCoins = { navController.navigate(Routes.COINS_JOIN) },
            )
        }
        composable(Routes.SUGGEST) {
            com.anpfuel.app.ui.suggest.SuggestStationScreen(
                onNavigateBack = { navController.popBackStack() },
            )
        }
        composable(
            route = Routes.SUGGEST_CHARGING,
            arguments = listOf(navArgument("chargingSite") { type = NavType.BoolType; defaultValue = true }),
        ) {
            com.anpfuel.app.ui.suggest.SuggestStationScreen(
                onNavigateBack = { navController.popBackStack() },
            )
        }
        composable(
            route = Routes.CAPTURE_WITH_TARGET,
            arguments = listOf(
                navArgument("stationId") { defaultValue = "" },
                navArgument("fuel") { defaultValue = "" },
            ),
        ) { entry ->
            CaptureScreen(
                onChooseCity = { navController.navigate(Routes.LOCATION) },
                onReviewing = { reviewingPrices = it },
                priceSent = hiltViewModel(),
                onNextMission = toNextMission,
                onJoinCoins = { navController.navigate(Routes.COINS_JOIN) },
                onReturnCommunity = returnToCommunity,
                onNavigateBack = { navController.popBackStack() },
                stationId = entry.arguments?.getString("stationId")?.takeIf { it.isNotEmpty() },
                fuelProductWire = entry.arguments?.getString("fuel")?.takeIf { it.isNotEmpty() },
            )
        }
        composable(Routes.HELP) {
            HelpScreen(onNavigateBack = { navController.popBackStack() })
        }
        composable(Routes.HELPDESK) {
            com.anpfuel.app.ui.helpdesk.HelpdeskScreen(
                onNavigateBack = { navController.popBackStack() },
                onNewReport = { navController.navigate(Routes.HELPDESK_NEW) { launchSingleTop = true } },
                onOpenReport = { id -> Routes.helpdeskReportOrNull(id)?.let { navController.navigate(it) } },
                onSignIn = { navController.navigate(Routes.AUTH) },
            )
        }
        composable(Routes.HELPDESK_NEW) {
            com.anpfuel.app.ui.helpdesk.HelpdeskNewReportScreen(
                onNavigateBack = { navController.popBackStack() },
                onOpened = { id ->
                    Routes.helpdeskReportOrNull(id)?.let { route ->
                        navController.navigate(route) { popUpTo(Routes.HELPDESK_NEW) { inclusive = true } }
                    }
                },
                onSignIn = { navController.navigate(Routes.AUTH) },
            )
        }
        composable(
            route = Routes.HELPDESK_REPORT,
            arguments = listOf(navArgument(Routes.HELPDESK_REPORT_ARG) { type = NavType.StringType }),
        ) {
            com.anpfuel.app.ui.helpdesk.HelpdeskThreadScreen(
                onNavigateBack = { navController.popBackStack() },
                onSignIn = { navController.navigate(Routes.AUTH) },
            )
        }
        composable(Routes.PRIVACY) {
            PrivacyScreen(
                onNavigateBack = { navController.popBackStack() },
                onNavigateToAuth = { navController.navigate(Routes.AUTH) },
            )
        }
        composable(Routes.WEEK_PICKER) {
            val canNavigateBack = navController.previousBackStackEntry != null
            WeekPickerRoute(
                onNavigateBack = if (canNavigateBack) {
                    { navController.popBackStack() }
                } else {
                    null
                },
                onWeekSelected = {
                    if (canNavigateBack) {
                        navController.popBackStack()
                    } else {
                        navController.navigate(Routes.HOME) {
                            popUpTo(Routes.WEEK_PICKER) { inclusive = true }
                            launchSingleTop = true
                        }
                    }
                },
            )
        }
    }
}
            }

}

@Composable
private fun MapDestination(
    navController: NavHostController,
    discovery: com.anpfuel.app.ui.map.MapDiscoveryViewModel,
    mapReady: Boolean,
    mapStartupFailed: Boolean,
    initialPlan: com.anpfuel.domain.map.saved.SavedTrip? = null,
    routeTarget: com.anpfuel.app.ui.map.MapRouteTarget? = null,
    onRouteTargetConsumed: () -> Unit = {},
    onBottomOverlayInsetChanged: (androidx.compose.ui.unit.Dp) -> Unit,
) {
        val sheet: com.anpfuel.app.ui.map.MapSheetViewModel = hiltViewModel()
        com.anpfuel.app.ui.map.MapScreen(
        initialPlan = initialPlan,
        routeTarget = routeTarget,
        onRouteTargetConsumed = onRouteTargetConsumed,
        mapReady = mapReady,
        mapStartupFailed = mapStartupFailed,
        discovery = discovery,
        mapContent = {},
        onBottomOverlayInsetChanged = onBottomOverlayInsetChanged,
            onOpenCity = { navController.navigate(Routes.MAP_CITY) },
            periodContent = { week, changed ->
                com.anpfuel.app.ui.weekpicker.SurveyWeekChipAction(onWeekChanged = changed, shownWeek = week)
            },
            onOpenStation = { stationKey, fuel ->
                // Map origin keeps the MAP tab selected on return.
                try {
                    if (fuel == "CHARGING") {
                        navController.navigate(Routes.mapChargingCommunity(stationKey))
                    } else {
                        val product = com.anpfuel.domain.valueobject.FuelProduct.valueOf(fuel)
                        navController.navigate(Routes.mapStationPage(stationKey, product))
                    }
                } catch (_: Exception) {
                    navController.navigate(Routes.STATIONS)
                }
            },
            onAddChargingSite = { navController.navigate(Routes.SUGGEST_CHARGING) },
            onOpenDownloads = { navController.navigate("map/downloads") },
            onOpenSaved = { navController.navigate(Routes.MAP_SAVED) { launchSingleTop = true } },
            onReportStation = { stationId, fuel ->
                try {
                    if (fuel == "CHARGING") {
                        navController.navigate(Routes.mapChargingCommunity(stationId))
                    } else {
                        require(com.anpfuel.domain.discovery.StationPageIdentity.parse(stationId) != null)
                        val wireFuel = runCatching {
                            com.anpfuel.data.mapper.WireFuelMapper.toWire(
                                com.anpfuel.domain.valueobject.FuelProduct.valueOf(fuel),
                            )
                        }.getOrDefault(fuel)
                        navController.navigate(Routes.capture(stationId, wireFuel))
                    }
                } catch (_: Exception) {
                    navController.navigate(Routes.CAPTURE)
                }
            },
            sheet = sheet,
            planner = hiltViewModel(),
            saved = hiltViewModel(),
            routeTolls = hiltViewModel(),
            onOpenTripCalculator = { navController.navigate(Routes.tripCalculator(fromRoute = true)) },
            onAddTollExpense = { vehicleId, centavos ->
                navController.navigate(Routes.vehicleTollExpense(vehicleId, centavos))
            },
            onAddVehicle = { navController.navigate(Routes.VEHICLES) },
        )
}
