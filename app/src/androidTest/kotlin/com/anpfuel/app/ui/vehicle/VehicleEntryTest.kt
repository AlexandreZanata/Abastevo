package com.anpfuel.app.ui.vehicle

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isDialog
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.unit.Density
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.AnpFuelTheme
import java.util.Locale
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test

class VehicleEntryTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private var added = 0
    private var hub = 0
    private fun text(id: Int) = compose.activity.getString(id)

    private fun render(state: VehicleUiState) {
        compose.setContent {
            CompositionLocalProvider(LocalDensity provides Density(LocalDensity.current.density, 1.5f)) {
                AnpFuelTheme(dynamicColor = false) {
                    VehicleContent(
                        uiState = state,
                        locale = Locale.getDefault(),
                        onNavigateBack = {},
                        onAddVehicle = { added++ },
                        onEditVehicle = {},
                        onRequestDeleteVehicle = {},
                        onOpenEntries = {},
                        onOpenCharging = {},
                        onOpenDriverHub = { hub++ },
                        onConfirmDeleteVehicle = { error("Unexpected deletion") },
                        onDismissDeleteConfirm = {},
                        onDismissPremiumRequired = {},
                        onOpenPremium = {},
                        onDismissForm = {},
                        onDisplayNameChanged = {},
                        onTankCapacityChanged = {},
                        onFuelProductSelected = {},
                        onPropulsionSelected = {},
                        onBatteryCapacityChanged = {},
                        onChargeConnectorSelected = {},
                        onPriceSourceModeSelected = {},
                        onStationSelected = {},
                        onPriceDropAlertChanged = {},
                        onSaveVehicle = {},
                        onRetry = {},
                        onPhotoPicked = {},
                        onPhotoPickFailed = {},
                        onRemovePhoto = {},
                    )
                }
            }
        }
    }

    @Test fun firstVehicleHasOneNamedActionAtLargeFontScale() {
        render(VehicleUiState(isLoading = false))
        compose.onNodeWithText(text(R.string.vehicle_empty_hint)).assertExists()
        compose.onNodeWithText(text(R.string.vehicle_add)).performScrollTo().performClick()
        compose.onNodeWithContentDescription(text(R.string.vehicle_add)).assertDoesNotExist()
        assertEquals(1, added)
    }

    @Test fun disabledAdmissionNeverShowsAnAddButton() {
        render(VehicleUiState(isLoading = false, canAddVehicle = false))
        compose.onNodeWithText(text(R.string.vehicle_add)).assertDoesNotExist()
        compose.onNodeWithContentDescription(text(R.string.vehicle_add)).assertDoesNotExist()
    }

    @Test fun blockedDeleteOffersTheDriverHubInsteadOfAnotherDelete() {
        render(VehicleUiState(isLoading = false, deleteBlockedByShift = true))
        compose.onNodeWithText(text(R.string.vehicle_delete_shift_title)).assertExists()
        compose.onNode(hasText(text(R.string.driver_hub_title)) and hasAnyAncestor(isDialog())).performClick()
        assertEquals(1, hub)
    }
}
