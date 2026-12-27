package com.anpfuel.app.ui.driver

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Density
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.model.Vehicle
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.TankCapacity
import com.anpfuel.domain.valueobject.VehiclePriceSource
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import androidx.test.ext.junit.runners.AndroidJUnit4
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class DriverHubScreenTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val vehicle = Vehicle.create(
        displayName = "Gol", tankCapacity = TankCapacity.of(50.0),
        fuelProduct = FuelProduct.GASOLINE_REGULAR, priceSource = VehiclePriceSource.cheapest(),
    )

    private fun render(
        state: DriverHubUiState,
        onVehicles: () -> Unit = {},
        onPremium: () -> Unit = {},
        onSignIn: () -> Unit = {},
        onRetry: () -> Unit = {},
        onEntries: (String) -> Unit = {},
        onMonthly: (String) -> Unit = {},
        onRefuel: (String) -> Unit = {},
        onCharge: (String) -> Unit = {},
        onWork: (String) -> Unit = {},
        onReviewShift: (String) -> Unit = {},
        onTripCalculator: () -> Unit = {},
        fontScale: Float = 1f,
    ) {
        val current = mutableStateOf(state)
        compose.setContent {
            val density = LocalDensity.current
            CompositionLocalProvider(LocalDensity provides Density(density.density, fontScale)) {
                AnpFuelTheme(dynamicColor = false) {
                    DriverHubContent(
                        state = current.value,
                        onSelectVehicle = { current.value = current.value.copy(selectedVehicleId = it) },
                        onNavigateBack = {},
                        onOpenVehicles = onVehicles,
                        onOpenEntries = onEntries,
                        onOpenMonthly = onMonthly,
                        onOpenPremium = onPremium,
                        onSignIn = onSignIn,
                        onRetry = onRetry,
                        onOpenRefuel = onRefuel,
                        onOpenCharge = onCharge,
                        onOpenWork = onWork,
                        onReviewShift = onReviewShift,
                        onOpenTripCalculator = onTripCalculator,
                    )
                }
            }
        }
    }

    private fun text(id: Int): String = compose.activity.getString(id)

    @Test fun removedVehicleOffersOnlyShiftReviewEvenWithAnEmptyGarage() {
        val opened = mutableListOf<String>()
        render(
            DriverHubUiState(loading = false, removedShiftVehicleId = vehicle.id.value),
            onReviewShift = { opened.add(it) },
            fontScale = 1.4f,
        )
        compose.onNodeWithText(text(R.string.driver_hub_review_shift)).performScrollTo().performClick()
        assertEquals(listOf(vehicle.id.value), opened)
        compose.onNodeWithText(text(R.string.driver_hub_open_work)).assertDoesNotExist()
        compose.onNodeWithText(text(R.string.driver_hub_quick_refuel)).assertDoesNotExist()
    }

    @Test fun firstUseOpensRealVehicleForm() {
        var opened = false
        render(DriverHubUiState(loading = false, access = DriverHubAccess.LAPSED), onVehicles = { opened = true })
        compose.onNodeWithText(text(R.string.driver_hub_free_vehicle_title)).assertExists()
        compose.onNodeWithText(text(R.string.driver_hub_add_vehicle)).performScrollTo().performClick()
        assertTrue(opened)
    }

    @Test fun verifiedVehicleActionsAreConcrete() {
        var entries = ""; var monthly = ""; var vehicles = false; var refuel = ""; var charge = ""; var work = ""
        render(
            DriverHubUiState(loading = false, access = DriverHubAccess.VERIFIED, vehicles = listOf(vehicle)),
            onVehicles = { vehicles = true }, onEntries = { entries = it }, onMonthly = { monthly = it },
            onRefuel = { refuel = it }, onCharge = { charge = it }, onWork = { work = it }, fontScale = 2f,
        )
        compose.onNodeWithText(text(com.anpfuel.app.R.string.driver_hub_open_entries)).performScrollTo().performClick()
        compose.onNodeWithText(text(com.anpfuel.app.R.string.driver_hub_open_export)).performScrollTo().performClick()
        compose.onNodeWithText(text(com.anpfuel.app.R.string.driver_hub_open_vehicles)).performScrollTo().performClick()
        compose.onNodeWithText(text(com.anpfuel.app.R.string.driver_hub_quick_refuel)).performScrollTo().performClick()
        compose.onNodeWithText(text(com.anpfuel.app.R.string.driver_hub_quick_charge)).performScrollTo().performClick()
        compose.onNodeWithText(text(com.anpfuel.app.R.string.driver_hub_open_work)).performScrollTo().performClick()
        assertEquals(vehicle.id.value, work)
        assertEquals(vehicle.id.value, entries)
        assertEquals(vehicle.id.value, monthly)
        assertEquals(vehicle.id.value, refuel)
        assertEquals(vehicle.id.value, charge)
        assertTrue(vehicles)
    }

    @Test fun sameNameVehiclesExposeTheirGaragePositionAndTankSize() {
        val second = Vehicle.create(
            displayName = vehicle.displayName, tankCapacity = TankCapacity.of(45.0),
            fuelProduct = FuelProduct.GASOLINE_REGULAR, priceSource = VehiclePriceSource.cheapest(),
        )
        var target = ""
        render(
            DriverHubUiState(loading = false, access = DriverHubAccess.VERIFIED, vehicles = listOf(vehicle, second)),
            onRefuel = { target = it },
        )
        val activity = compose.activity
        compose.onNodeWithText(activity.getString(R.string.driver_hub_vehicle_position, "Gol", 1, 2)).assertExists()
        compose.onNodeWithText(activity.getString(R.string.driver_hub_vehicle_position, "Gol", 2, 2))
            .performScrollTo().performClick().assertIsSelected()
        val fuel = text(com.anpfuel.app.mapper.FuelProductI18n.toStringRes(FuelProduct.GASOLINE_REGULAR))
        compose.onNodeWithText(activity.getString(R.string.home_tank_fill_cost_liters_format, fuel, 45)).assertExists()
        compose.onNodeWithText(text(R.string.driver_hub_quick_refuel)).performScrollTo().performClick()
        assertEquals(second.id.value, target)
    }

    @Test fun allActionsFollowTheChosenVehicleAtLargeFontScale() {
        val second = Vehicle.create(
            displayName = "Polo", tankCapacity = TankCapacity.of(45.0),
            fuelProduct = FuelProduct.GASOLINE_REGULAR, priceSource = VehiclePriceSource.cheapest(),
        )
        val opened = mutableListOf<String>()
        val record: (String) -> Unit = { opened.add(it) }
        render(
            DriverHubUiState(loading = false, access = DriverHubAccess.OFFLINE, vehicles = listOf(vehicle, second)),
            onWork = record, onEntries = record, onMonthly = record, onRefuel = record, onCharge = record,
            fontScale = 2f,
        )
        compose.onNodeWithText(text(R.string.driver_hub_quick_refuel)).assertDoesNotExist()
        compose.onNodeWithText(second.displayName).performScrollTo().performClick().assertIsSelected()
        listOf(
            R.string.driver_hub_quick_refuel, R.string.driver_hub_quick_charge, R.string.driver_hub_open_work,
            R.string.driver_hub_open_entries, R.string.driver_hub_open_export,
        ).forEach { compose.onNodeWithText(text(it)).performScrollTo().performClick() }
        assertEquals(List(5) { second.id.value }, opened)
        compose.onNodeWithText(vehicle.displayName).performScrollTo().performClick().assertIsSelected()
        compose.onNodeWithText(text(R.string.driver_hub_open_work)).performScrollTo().performClick()
        assertEquals(vehicle.id.value, opened.last())
    }

    @Test fun removedVehicleRequiresConfirmationEvenWithOneVehicleLeft() {
        var opened = ""
        render(
            DriverHubUiState(loading = false, vehicles = listOf(vehicle), selectedVehicleId = null),
            onRefuel = { opened = it },
        )
        compose.onNodeWithText(text(R.string.driver_hub_quick_refuel)).assertDoesNotExist()
        compose.onNodeWithText(vehicle.displayName).performScrollTo().performClick()
        compose.onNodeWithText(text(R.string.driver_hub_quick_refuel)).performScrollTo().performClick()
        assertEquals(vehicle.id.value, opened)
    }

    @Test fun starterLeadsWithTheFreeCarAndShowsTheLockedCalculator() {
        var calculator = false
        render(
            DriverHubUiState(loading = false, access = DriverHubAccess.LAPSED),
            onTripCalculator = { calculator = true },
        )
        compose.onNodeWithContentDescription(text(R.string.premium_section_title), useUnmergedTree = true).assertExists()
        compose.onNodeWithText(text(R.string.road_open_calculator)).performScrollTo().performClick()
        assertTrue(calculator)
    }

    @Test fun verifiedWithoutVehiclesKeepsTheOriginalFirstVehicleCard() {
        render(DriverHubUiState(loading = false, access = DriverHubAccess.VERIFIED))
        compose.onNodeWithText(text(R.string.driver_hub_first_vehicle_title)).assertExists()
        compose.onNodeWithText(text(R.string.driver_hub_status_verified_title)).assertExists()
        compose.onNodeWithText(text(R.string.driver_hub_free_vehicle_title)).assertDoesNotExist()
    }

    @Test fun lapseOffersPremiumAndRetainedNote() {
        var premium = false
        render(DriverHubUiState(loading = false, access = DriverHubAccess.LAPSED), onPremium = { premium = true })
        compose.onNodeWithText(text(R.string.driver_hub_premium_vehicles)).assertExists()
        compose.onNodeWithText(text(R.string.driver_hub_open_premium)).performScrollTo().performClick()
        assertTrue(premium)
        compose.onNodeWithText(text(com.anpfuel.app.R.string.driver_hub_retained_note)).assertExists()
    }

    @Test fun offlineOffersRetry() {
        var retry = false
        render(DriverHubUiState(loading = false, access = DriverHubAccess.OFFLINE), onRetry = { retry = true })
        compose.onNodeWithText(text(R.string.driver_hub_retry)).performScrollTo().performClick()
        assertTrue(retry)
        compose.onNodeWithText(text(com.anpfuel.app.R.string.driver_hub_retained_note)).assertExists()
    }

    @Test fun signedOutOffersSignIn() {
        var signIn = false
        render(DriverHubUiState(loading = false, access = DriverHubAccess.SIGNED_OUT), onSignIn = { signIn = true })
        compose.onNodeWithText(text(R.string.driver_hub_status_signed_out_body)).assertExists()
        compose.onNodeWithText(text(R.string.driver_hub_sign_in)).performScrollTo().performClick()
        assertTrue(signIn)
    }

    @Test fun signedOutKeepsEveryToolOpen() {
        val opened = mutableListOf<String>()
        val record: (String) -> Unit = { opened.add(it) }
        render(
            DriverHubUiState(loading = false, access = DriverHubAccess.SIGNED_OUT, vehicles = listOf(vehicle)),
            onWork = record, onEntries = record, onMonthly = record, onRefuel = record, onCharge = record,
        )
        compose.onNodeWithText(text(R.string.driver_hub_status_signed_out_title)).assertExists()
        listOf(
            R.string.driver_hub_quick_refuel, R.string.driver_hub_quick_charge, R.string.driver_hub_open_work,
            R.string.driver_hub_open_entries, R.string.driver_hub_open_export,
        ).forEach { compose.onNodeWithText(text(it)).performScrollTo().performClick() }
        assertEquals(List(5) { vehicle.id.value }, opened)
    }

}
