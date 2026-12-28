package com.anpfuel.app.ui.notifications

import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.test.assertHeightIsAtLeast
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.assertTextContains
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.notification.WeeklyAlertAccess
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.app.ui.typeWithoutKeyboard
import com.anpfuel.application.usecase.notification.RadarCoverage
import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.radar.PriceRadar
import com.anpfuel.domain.roadcost.RoadCity
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.SurveyWeek
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test

/** B-BR-NOTIF-11 card and editor, with enlarged text. */
class PriceRadarUiTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val city = FeedCity("5103403", BrazilianState.MATO_GROSSO, "CUIABÁ")
    private val radar = PriceRadar(city, FuelProduct.ETHANOL, 3_990)
    private val found = RadarCoverage.Found(15, 3_590, SurveyWeek.fromIsoDates("2026-12-13", "2026-12-19"))
    private val state = mutableStateOf(PriceRadarUiState(loaded = true))
    private val calls = mutableListOf<String>()
    private fun text(id: Int, vararg args: Any) = compose.activity.getString(id, *args)

    private fun card(access: WeeklyAlertAccess = WeeklyAlertAccess.READY) = show {
        PriceRadarCard(state.value, access, settingsMissing = false, { calls += "allow" }, { calls += "create" }, { calls += "edit ${it.fuel}" })
    }

    private fun editor(draft: RadarDraft, premium: Boolean?) {
        state.value = PriceRadarUiState(loaded = true, premium = premium, draft = draft, cities = listOf(RoadCity("5107925", "Sorriso", "MT")))
        show(scroll = false) {
            PriceRadarEditor(
                state.value,
                checkNotNull(state.value.draft),
                PriceRadarActions(
                    onClose = { calls += "close" }, onLoadCities = { calls += "cities" }, onCity = { calls += "city ${it.ibge}" },
                    onFuel = { calls += "fuel $it" }, onPrice = { typed -> state.value = state.value.copy(draft = state.value.draft?.copy(price = typed)) },
                    onReadCoverage = { calls += "read" }, onSave = { calls += "save" }, onRemove = { calls += "remove" },
                    onOpenPremium = { calls += "premium" },
                ),
            )
        }
    }

    private fun show(scroll: Boolean = true, content: @androidx.compose.runtime.Composable () -> Unit) = compose.setContent {
        CompositionLocalProvider(LocalDensity provides Density(LocalDensity.current.density, 1.5f)) {
            AnpFuelTheme(darkTheme = false, dynamicColor = false) {
                Column(if (scroll) Modifier.verticalScroll(rememberScrollState()) else Modifier) { content() }
            }
        }
    }

    @Test fun theCardExplainsTheRadarBeforeTheFirstOne() {
        card(WeeklyAlertAccess.REQUEST_PERMISSION)
        compose.onNodeWithText(text(R.string.radar_intro)).assertIsDisplayed()
        // The permission is asked for only when there is something to tell.
        compose.onNodeWithText(text(R.string.radar_needs_permission)).assertDoesNotExist()
        compose.onNodeWithTag("radar-create").performScrollTo().assertHeightIsAtLeast(48.dp).performClick()
        assertEquals(listOf("create"), calls)
    }

    @Test fun savedRadarsOpenAndTellWhenTheyArePausedOrSilent() {
        state.value = PriceRadarUiState(loaded = true, radars = listOf(radar), premium = false)
        card(WeeklyAlertAccess.REQUEST_PERMISSION)
        compose.onNodeWithText(text(R.string.radar_intro)).assertDoesNotExist()
        compose.onNodeWithText(text(R.string.radar_paused)).assertIsDisplayed()
        compose.onNodeWithText("CUIABÁ, MT", substring = true).performScrollTo().performClick()
        compose.onNodeWithText(text(R.string.radar_needs_permission)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText(text(R.string.weekly_alert_allow)).performScrollTo().performClick()
        assertEquals(listOf("edit ETHANOL", "allow"), calls)

        val five = FuelProduct.entries.take(5).map { radar.copy(fuel = it) }
        compose.runOnIdle { state.value = PriceRadarUiState(loaded = true, radars = five, premium = true) }
        compose.onNodeWithText(text(R.string.radar_paused)).assertDoesNotExist()
        compose.onNodeWithText(text(R.string.radar_full, 5)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithTag("radar-create").assertDoesNotExist()
    }

    @Test fun withoutPremiumTheSurveyIsShownAndTheButtonLeadsToPremium() {
        editor(RadarDraft(city = city, fuel = FuelProduct.ETHANOL, coverage = found), premium = false)
        compose.onNodeWithTag("radar-coverage").performScrollTo().assertTextContains("15", substring = true)
        compose.onNodeWithText(text(R.string.radar_free_note)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithTag("radar-save").assertDoesNotExist()
        compose.onNodeWithTag("radar-remove").assertDoesNotExist()
        compose.onNodeWithTag("radar-open-premium").performScrollTo().performClick()
        assertEquals(listOf("premium"), calls)
    }

    @Test fun premiumSavesOnlyAValidPrice() {
        editor(RadarDraft(city = city, coverage = found), premium = true)
        compose.onNodeWithTag("radar-save").performScrollTo().assertIsNotEnabled()
        compose.onNodeWithTag("radar-price").performScrollTo().typeWithoutKeyboard("5,9999")
        compose.onNodeWithText(text(R.string.radar_price_invalid)).assertExists()
        compose.runOnIdle { state.value = state.value.copy(draft = state.value.draft?.copy(price = "5,99")) }
        compose.onNodeWithText(text(R.string.radar_price_invalid)).assertDoesNotExist()
        compose.onNodeWithTag("radar-save").performScrollTo().assertIsEnabled().performClick()
        compose.runOnIdle { state.value = state.value.copy(draft = state.value.draft?.copy(busy = true)) }
        compose.onNodeWithTag("radar-save").assertIsNotEnabled()
        assertEquals(listOf("save"), calls)
    }

    @Test fun aCityIsChosenFromTheListAndAFailedSurveyIsReadAgain() {
        editor(RadarDraft(city = city, coverage = RadarCoverage.Failed), premium = null)
        compose.onNodeWithText(text(R.string.action_retry)).performScrollTo().performClick()
        compose.onNodeWithTag("radar-city").performScrollTo().performClick()
        compose.onNodeWithTag("trip-city-search").typeWithoutKeyboard("sorr")
        compose.onNodeWithText("Sorriso - MT").performClick()
        assertEquals(listOf("read", "city 5107925"), calls)
    }

    @Test fun anEndedSubscriptionCanStillRemove() {
        editor(RadarDraft(edited = radar, city = city, fuel = radar.fuel, price = "3,99", coverage = RadarCoverage.None), premium = false)
        compose.onNodeWithText(text(R.string.radar_edit)).assertExists()
        compose.onNodeWithTag("radar-remove").performScrollTo().assertIsEnabled().performClick()
        assertEquals(listOf("remove"), calls)
    }
}
