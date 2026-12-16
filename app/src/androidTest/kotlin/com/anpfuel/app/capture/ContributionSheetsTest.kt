package com.anpfuel.app.capture

import android.graphics.Bitmap
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Surface
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.assertHasClickAction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.discovery.ServerStation
import com.anpfuel.domain.discovery.StationLocationQuality
import com.anpfuel.domain.valueobject.FuelProduct
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class ContributionSheetsTest {
    @get:Rule val compose = createComposeRule()
    private val context = InstrumentationRegistry.getInstrumentation().targetContext
    private fun station(number: Int) = ServerStation.create(
        "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa$number", "Posto Horizonte",
        StationLocationQuality.REVIEWED, -12.54, -55.71, null, "5103403", "MT", null,
        mapOf("street" to "Av. Exemplo", "number" to "${number}00", "municipio" to "Cuiabá"),
    )

    private fun save(tag: String, name: String) {
        if (InstrumentationRegistry.getArguments().getString("captureContribution") != "true") return
        compose.waitForIdle()
        val bitmap = compose.onNodeWithTag(tag).captureToImage().asAndroidBitmap()
        context.openFileOutput("contribution-$name.png", 0).use { bitmap.compress(Bitmap.CompressFormat.PNG, 100, it) }
    }

    @Test fun nearbySummaryExposesOneCameraAction() {
        var shots = 0
        compose.setContent {
            AnpFuelTheme(darkTheme = false) {
                Surface(Modifier.testTag("nearby")) {
                    Column(Modifier.verticalScroll(rememberScrollState()).padding(16.dp)) {
                        StationSummary(station(1), 26.0, false, { shots++ }, {})
                    }
                }
            }
        }
        compose.onNodeWithText(context.getString(R.string.capture_near_you_distance, 26)).assertIsDisplayed()
        save("nearby", "nearby")
        compose.onNodeWithTag("capture-photo").assertHasClickAction().performClick()
        compose.runOnIdle { assertEquals(1, shots) }
    }

    @Test fun branchesHaveDistinctAddressesAtDoubleFontOnSmallDarkScreen() {
        var selected: String? = null
        compose.setContent {
            AnpFuelTheme(darkTheme = true) {
                CompositionLocalProvider(LocalDensity provides Density(2.5f, 2f)) {
                    Surface(Modifier.size(320.dp, 540.dp).testTag("branches")) {
                        Column(Modifier.verticalScroll(rememberScrollState()).padding(12.dp)) {
                            StationChoice(station(1), 24.0) { selected = it }
                            StationChoice(station(2), 41.0) { selected = it }
                        }
                    }
                }
            }
        }
        save("branches", "branches-dark")
        compose.onNodeWithText("Av. Exemplo, 200", substring = true)
            .assertHasClickAction().performScrollTo().performClick()
        compose.runOnIdle { assertEquals(station(2).stationId, selected) }
    }

    @Test fun largeCityLabelAndSelectionStayReachableAtNarrowWidth() {
        var picks = 0
        compose.setContent {
            AnpFuelTheme(darkTheme = true) {
                CompositionLocalProvider(LocalDensity provides Density(2.5f, 1.6f)) {
                    Surface(Modifier.size(320.dp, 540.dp).testTag("chooser")) {
                        Column(Modifier.verticalScroll(rememberScrollState()).padding(16.dp)) {
                            StationActions({}, {}, true)
                            CityAction("CURITIBA · PR") { picks++ }
                            StationChoice(station(1), 24.0) { }
                        }
                    }
                }
            }
        }
        compose.onNodeWithText("CURITIBA · PR").assertIsDisplayed()
        save("chooser", "chooser-dark")
        compose.onNodeWithText(context.getString(R.string.capture_choose_city))
            .assertHasClickAction().performScrollTo().performClick()
        compose.runOnIdle { assertEquals(1, picks) }
    }

    @Test fun choosingAFuelOnlyAssignsTheReading() {
        var chosen: FuelProduct? = null
        compose.setContent {
            AnpFuelTheme(darkTheme = false) {
                FuelSelectionSheet(
                    listOf(FuelProduct.GASOLINE_REGULAR, FuelProduct.ETHANOL, FuelProduct.DIESEL_S10),
                    "5,899", {},
                ) { chosen = it }
            }
        }
        compose.onNodeWithText("R$ 5,899").assertIsDisplayed()
        save("contribution-sheet", "fuel")
        compose.onNodeWithTag("choose-ETHANOL").assertHasClickAction().performClick()
        compose.runOnIdle { assertEquals(FuelProduct.ETHANOL, chosen) }
    }

    @Test fun cancellingStationChangeKeepsDraft() {
        val open = mutableStateOf(true)
        var discarded = false
        compose.setContent {
            AnpFuelTheme(darkTheme = true) {
                if (open.value) DiscardSheet({ open.value = false }) { discarded = true }
            }
        }
        compose.onNodeWithTag("discard-draft").assertIsDisplayed()
        save("contribution-sheet", "discard")
        compose.onNodeWithText(context.getString(R.string.action_cancel)).performClick()
        compose.runOnIdle {
            assertFalse(discarded)
            assertFalse(open.value)
        }
    }
}
