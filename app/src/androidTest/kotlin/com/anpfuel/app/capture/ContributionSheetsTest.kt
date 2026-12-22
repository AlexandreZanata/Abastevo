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
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTextReplacement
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
                        StationSummary(station(1), 26.0, nearest = true, busy = false, onCamera = { shots++ })
                    }
                }
            }
        }
        compose.onNodeWithText(context.getString(R.string.capture_nearest_distance, "26 m")).assertIsDisplayed()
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
                            StationGroup(listOf(station(1), station(2)), mapOf(station(1).stationId to 24.0, station(2).stationId to 41.0)) { selected = it }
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
                        Column(Modifier.verticalScroll(rememberScrollState())) {
                            ContributionTopBar("Informar preço", ContributionStep.STATION, {}, "CURITIBA, PR") { picks++ }
                            StationGroup(listOf(station(1)), mapOf(station(1).stationId to 24.0)) { }
                        }
                    }
                }
            }
        }
        compose.onNodeWithText("CURITIBA, PR", substring = true).assertIsDisplayed()
        save("chooser", "chooser-dark")
        compose.onNodeWithTag("contribution-city").assertHasClickAction().performScrollTo().performClick()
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

    /** A synthetic board photo in the app's private folder, as the camera leaves it. */
    private fun boardPhoto(): android.net.Uri {
        val bitmap = Bitmap.createBitmap(900, 1200, Bitmap.Config.ARGB_8888).apply { eraseColor(android.graphics.Color.DKGRAY) }
        val bytes = java.io.ByteArrayOutputStream().use { bitmap.compress(Bitmap.CompressFormat.JPEG, 90, it); it.toByteArray() }
        bitmap.recycle()
        return PrivateCaptureFiles(context).write(bytes, System.currentTimeMillis())
    }

    @Test fun reviewNamesAPriceInOneTapAndKeepsSendingAtHand() {
        val photo = boardPhoto()
        val amounts = mutableStateOf(mapOf(FuelProduct.GASOLINE_REGULAR to "6,650", FuelProduct.ETHANOL to "4,350"))
        val unnamed = mutableStateOf(listOf("8,390"))
        val removed = mutableStateOf(emptySet<FuelProduct>())
        var sent = 0
        compose.setContent {
            AnpFuelTheme(darkTheme = false) {
                Surface(Modifier.testTag("review")) {
                    Column {
                        ContributionTopBar("Confira os preços", ContributionStep.REVIEW, {})
                        Column(Modifier.weight(1f).verticalScroll(rememberScrollState()).padding(16.dp)) {
                            PhotoReviewContent(
                                photoUri = photo, stationName = "Posto Horizonte", fuelAmounts = amounts.value,
                                removedFuels = removed.value, fuelErrors = emptySet(), unassigned = unnamed.value,
                                photoRefused = null, editable = true, processing = false, conditional = false,
                                onAmount = { fuel, value -> amounts.value += fuel to value },
                                onRemoveFuel = { removed.value += it; amounts.value -= it }, onAddFuel = {},
                                onAssignUnassigned = { index, fuel ->
                                    amounts.value += fuel to unnamed.value[index]
                                    unnamed.value = unnamed.value.filterIndexed { i, _ -> i != index }
                                },
                                onDismissUnassigned = {}, onReanalyze = {}, onRetake = {}, onCrop = {},
                            )
                        }
                        ReviewSubmitBar(
                            filled = reviewFuels(amounts.value, removed.value).size, unnamed = unnamed.value.size,
                            photoAttached = true, editable = true, conditional = false, defaultPriceConfirmed = false,
                            onConfirmDefault = {}, submit = null, onSubmit = { sent = amounts.value.size },
                        )
                    }
                }
            }
        }
        compose.onNodeWithText("6,65").assertIsDisplayed()
        compose.onNodeWithText(context.getString(R.string.capture_send_prices, 2)).assertIsDisplayed()
        save("review", "review")
        compose.onNodeWithTag("suggest-GASOLINE_PREMIUM_GRADE").performScrollTo().performClick()
        compose.onNodeWithTag("unnamed-price").assertDoesNotExist()
        // A tap anywhere in the row edits its price, and only then can the row be removed.
        val remove = context.getString(R.string.capture_remove_fuel)
        compose.onNodeWithContentDescription(remove).assertDoesNotExist()
        compose.onNodeWithTag("price-ETHANOL").performScrollTo().performClick()
        compose.onNodeWithTag("price-ETHANOL").performTextReplacement("4,39")
        compose.onNodeWithTag("price-GASOLINE_REGULAR").performScrollTo().performClick()
        compose.onNodeWithContentDescription(remove).performClick()
        compose.onNodeWithTag("price-GASOLINE_REGULAR").assertDoesNotExist()
        compose.onNodeWithTag("send-prices").assertIsDisplayed().performClick()
        compose.runOnIdle {
            assertEquals(2, sent)
            assertEquals(mapOf(FuelProduct.ETHANOL to "4,39", FuelProduct.GASOLINE_PREMIUM_GRADE to "8,390"), amounts.value)
        }
        PrivateCaptureFiles(context).delete(photo)
    }

    @Test fun conditionalPriceIsConfirmedBesideTheSendButton() {
        val confirmed = mutableStateOf(false)
        compose.setContent {
            AnpFuelTheme(darkTheme = true) {
                CompositionLocalProvider(LocalDensity provides Density(2.5f, 1.6f)) {
                    Surface(Modifier.size(320.dp, 540.dp)) {
                        ReviewSubmitBar(3, 1, true, true, true, confirmed.value, { confirmed.value = it }, null, {})
                    }
                }
            }
        }
        compose.onNodeWithTag("send-prices").assertIsNotEnabled()
        compose.onNodeWithText(context.getString(R.string.capture_default_confirmation)).performClick()
        compose.onNodeWithTag("send-prices").assertIsEnabled()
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
