package com.anpfuel.app.ui.map

import androidx.activity.ComponentActivity
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.StateRestorationTester
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.SavedStateHandle
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.R
import com.anpfuel.app.ui.home.HomeContent
import com.anpfuel.app.ui.home.HomeUiState
import com.anpfuel.app.ui.model.TankFillCostEstimateUiModel
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.model.TankFillCostUnitPriceSource
import com.anpfuel.domain.routing.RoutePoint
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.GeoCoordinates
import com.anpfuel.maps.engine.MapEngineHolder
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class HomeRouteHandoffTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    @Test fun cardWithAFix() = checkHandoff(true)
    @Test fun cardWithoutAFix() = checkHandoff(false)
    @Test fun cardWithDeniedPermission() = checkHandoff(false, denied = true)

    // Exercise the real Home button and route panel without querying a location provider.
    private fun checkHandoff(withFix: Boolean, denied: Boolean = false) {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val restore = StateRestorationTester(compose)
        val estimate = TankFillCostEstimateUiModel(
            vehicleId = DomainId.generate(),
            displayName = "Car",
            tankCapacityLiters = 40,
            tankCapacityLitersLabel = "40",
            fuelProduct = FuelProduct.GASOLINE_REGULAR,
            totalCostFormatted = "R$ 200",
            stationDisplayName = "Test station",
            stationNavigationQuery = MapRouteTarget.pointQuery(GeoCoordinates.of(-15.6, -56.1)),
            unitPriceSource = TankFillCostUnitPriceSource.CHEAPEST_STATION,
        )
        val saved = SavedStateHandle()
        var planner by mutableStateOf(NativeRouteViewModel(MapEngineHolder.engine, saved))
        var ready by mutableStateOf(false)
        restore.setContent {
            var pending by rememberSaveable(stateSaver = pendingStationSaver) { mutableStateOf<MapRouteTarget?>(null) }
            val point = (pending as? MapRouteTarget.Point)?.point
            val route by planner.ui.collectAsState()
            LaunchedEffect(point, ready) {
                if (point != null && ready) {
                    planner.prepareDestination(point)
                    pending = null
                    if (denied) planner.fail("no-permission")
                    if (withFix) planner.point(RouteInputSlot.ORIGIN, RoutePoint(-15.5, -56.0, "Origin fix"))
                }
            }
            AnpFuelTheme(darkTheme = false) {
                if (route.destination == null) {
                    HomeContent(
                        HomeUiState(isLoading = false, hasVehicle = true, tankFillCostEstimates = listOf(estimate)),
                        darkTheme = false, onNavigate = {}, onRefresh = {}, onRetry = {}, onWeekChanged = {},
                        includeSurveyWeekChip = false,
                        onRouteToStation = { query, name -> pending = MapRouteTarget.fromStationQuery(query, name) },
                    )
                } else {
                    MapRouteOverlay(
                        route = route,
                        guidance = GuidanceUiState(),
                        onCurrentOrigin = {}, onEdit = {}, onDownloads = {}, onStart = {}, onClose = {},
                        onInsetChanged = {}, onGuidanceViewport = { _, _ -> }, onCameraAction = {},
                        onVoiceMuted = {}, loadManeuvers = { emptyList() },
                    )
                }
            }
        }
        compose.onNodeWithText(context.getString(R.string.home_tank_fill_cost_go_to_station)).performScrollTo().assertIsDisplayed().performClick()
        // Recreate while the map is still starting, then consume the handoff.
        restore.emulateSavedInstanceStateRestore()
        compose.runOnIdle { ready = true }
        fun verify(afterRecreation: Boolean = false) {
            compose.onNodeWithText("Test station").assertIsDisplayed()
            val origin = when {
                withFix -> "Origin fix"
                denied && !afterRecreation -> context.getString(R.string.map_route_denied)
                else -> context.getString(R.string.map_route_choose_origin)
            }
            compose.onNodeWithText(origin).assertIsDisplayed()
        }
        verify()
        compose.activityRule.scenario.moveToState(Lifecycle.State.CREATED)
        compose.activityRule.scenario.moveToState(Lifecycle.State.RESUMED)
        verify()
        // Recreate after the point has left the navigation graph. Only
        // the actual planner's saved state can supply the destination now.
        compose.runOnIdle { planner = NativeRouteViewModel(MapEngineHolder.engine, saved) }
        restore.emulateSavedInstanceStateRestore()
        verify(afterRecreation = true)
    }
}
