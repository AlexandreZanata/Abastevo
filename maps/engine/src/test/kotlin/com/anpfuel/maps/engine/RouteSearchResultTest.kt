package com.anpfuel.maps.engine

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

class RouteSearchResultTest {
    @Test fun localitiesDistinguishMatchingStreets() {
        val street = MapSearchResult("Rua Central", -15.0, -55.0, " Nova Vila ")
        assertEquals("Rua Central · Nova Vila", street.displayName)
        assertEquals("Rua Central · Vila Sul", street.copy(region = "Vila Sul").displayName)
        assertEquals("Rua Central", street.name)
    }

    @Test fun missingAndRepeatedNamesKeepOneLabel() {
        val place = MapSearchResult("Centro", -15.0, -55.0)
        for (region in listOf(null, "", " ", "centro", " Centro ")) {
            assertEquals("Centro", place.copy(region = region).displayName)
        }
    }
}
