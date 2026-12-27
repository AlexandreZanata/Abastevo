package com.anpfuel.app.ui.forum

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTextInput
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.discovery.ServerStationPage
import com.anpfuel.domain.forum.ForumFeedFilters
import com.anpfuel.domain.repository.MunicipalityCatalogRepository
import com.anpfuel.domain.repository.ServerStationGateway
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.MunicipalityCatalogEntry
import java.lang.reflect.Proxy
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** The forum's filters: chosen by name, sent as codes, and kept only by "apply". */
@RunWith(AndroidJUnit4::class)
class ForumFilterSheetTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    private var applied: ForumFeedFilters? = null
    private var dismissed = 0

    /** Only the catalog read the sheet makes; anything else is a failure of the test. */
    private val catalog = Proxy.newProxyInstance(
        MunicipalityCatalogRepository::class.java.classLoader,
        arrayOf(MunicipalityCatalogRepository::class.java),
    ) { _, method, args ->
        check(method.name == "getCatalogMunicipalities") { method.name }
        if (args[0] == BrazilianState.MATO_GROSSO) {
            listOf(
                MunicipalityCatalogEntry(BrazilianState.MATO_GROSSO, "Sorriso", "5107925"),
                MunicipalityCatalogEntry(BrazilianState.MATO_GROSSO, "Sinop", "5107909"),
            )
        } else {
            emptyList<MunicipalityCatalogEntry>()
        }
    } as MunicipalityCatalogRepository

    private val directory = object : ServerStationGateway {
        override suspend fun list(limit: Int, cursor: String?) = ServerStationPage(emptyList(), null)
        override suspend fun listInMunicipality(municipalityCode: String, limit: Int, cursor: String?) =
            ServerStationPage(emptyList(), null)
        override suspend fun nearby(lat: Double, lon: Double, radiusMeters: Int, limit: Int) = error("unused")
        override suspend fun detail(stationId: String) = error("unused")
    }

    private fun render(active: ForumFeedFilters = ForumFeedFilters()) {
        val viewModel = ForumFilterViewModel(catalog, directory)
        compose.setContent {
            AnpFuelTheme(dynamicColor = false) {
                ForumFilterSheet(
                    active = active,
                    availableUfs = listOf("MT", "SP"),
                    availableFuels = listOf("ETHANOL", "GNV"),
                    onDismiss = { dismissed++ },
                    onApply = { applied = it },
                    viewModel = viewModel,
                )
            }
        }
    }

    private fun text(id: Int): String = compose.activity.getString(id)
    private fun row(tag: String) = compose.onNodeWithTag(tag).performScrollTo().performClick()

    @Test fun statesCitiesAndFuelsAreChosenByNameAndSentAsCodes() {
        render()
        row("forum-filter-state")
        compose.onNodeWithText("Mato Grosso").performClick()
        row("forum-filter-city")
        compose.onNodeWithTag("forum-filter-search").performTextInput("sorr")
        compose.onNodeWithText("Sinop").assertDoesNotExist()
        compose.onNodeWithText("Sorriso").performClick()
        row("forum-filter-fuel")
        compose.onNodeWithText(text(R.string.fuel_product_cng)).performClick()
        compose.onNodeWithTag("forum-filter-apply").performClick()
        assertEquals(ForumFeedFilters(uf = "MT", municipalityIbge = 5107925, fuelProduct = "GNV"), applied)
    }

    @Test fun theActiveFiltersAreShownAndClearEmptiesThem() {
        render(ForumFeedFilters(uf = "MT", municipalityIbge = 5107925))
        compose.onNodeWithText("Mato Grosso", useUnmergedTree = true).assertExists()
        compose.onNodeWithText("Sorriso", useUnmergedTree = true).assertExists()
        compose.onNodeWithTag("forum-filter-clear").performClick()
        assertEquals(ForumFeedFilters(), applied)
    }

    @Test fun closingAppliesNothing() {
        render()
        row("forum-filter-state")
        compose.onNodeWithText("Mato Grosso").performClick()
        compose.onNodeWithContentDescription(text(R.string.feed_close)).performClick()
        compose.waitForIdle()
        assertEquals(1, dismissed)
        assertEquals(null, applied)
    }

    @Test fun stationsAskForACityFirst() {
        render()
        row("forum-filter-station")
        compose.onNodeWithText(text(R.string.forum_filter_city_first)).assertExists()
        compose.onNodeWithContentDescription(text(R.string.action_back)).performClick()
        compose.onNodeWithTag("forum-filter-apply").assertExists()
    }
}
