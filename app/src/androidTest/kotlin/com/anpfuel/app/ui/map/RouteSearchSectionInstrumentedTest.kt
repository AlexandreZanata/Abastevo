package com.anpfuel.app.ui.map

import androidx.compose.foundation.layout.Column
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.routing.RoutePoint
import com.anpfuel.maps.engine.MapSearchResult
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** B-BR-MAP-ROUTE-04. */
@RunWith(AndroidJUnit4::class)
class RouteSearchSectionInstrumentedTest {
    @get:Rule val compose = createComposeRule()
    private val picked = mutableListOf<RoutePoint>()

    private fun render(state: NativeRouteUi, unplaced: Boolean) = compose.setContent {
        AnpFuelTheme(darkTheme = false) {
            Column {
                RouteSearchSection("Synthetic street, 10", state, unplaced, onQuery = {}, onSearch = {}, onPick = { picked += it })
            }
        }
    }

    @Test fun matchingStreetNamesShowTheirLocalitiesAndKeepTheSelectedPoint() {
        val places = listOf(
            MapSearchResult("Rua Central", -15.6, -56.1, "Vila Norte"),
            MapSearchResult("Rua Central", -15.7, -56.2, "Vila Sul"),
        )
        render(NativeRouteUi(results = places), unplaced = false)
        compose.onNodeWithText("Rua Central · Vila Norte").assertIsDisplayed()
        compose.runOnIdle { assertEquals(emptyList<RoutePoint>(), picked) }
        compose.onNodeWithText("Rua Central · Vila Sul").assertIsDisplayed().performClick()
        compose.runOnIdle { assertEquals(listOf(RoutePoint(-15.7, -56.2, "Rua Central · Vila Sul")), picked) }
    }

    @Test fun anAddressWithoutAPositionAsksTheDriverToChoose() {
        render(NativeRouteUi(results = listOf(MapSearchResult("Synthetic street", -15.6, -56.1))), unplaced = true)
        compose.onNodeWithTag("native-route-unplaced").assertIsDisplayed()
        compose.onNodeWithTag("native-route-no-results").assertDoesNotExist()
        compose.runOnIdle { assertEquals(emptyList<RoutePoint>(), picked) }
        compose.onNodeWithText("Synthetic street").performClick()
        compose.runOnIdle { assertEquals(listOf(RoutePoint(-15.6, -56.1, "Synthetic street")), picked) }
    }

    @Test fun aSearchThatFindsNothingSaysSo() {
        render(NativeRouteUi(noResults = true), unplaced = false)
        compose.onNodeWithTag("native-route-no-results").assertIsDisplayed()
        compose.onNodeWithTag("native-route-unplaced").assertDoesNotExist()
    }
}
