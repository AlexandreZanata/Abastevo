package com.anpfuel.app.ui.map

import com.anpfuel.domain.routing.RoutePoint
import com.anpfuel.maps.engine.MapOverlayMarker
import com.anpfuel.maps.engine.MapStationLocationQuality
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class MapRouteTargetTest {
    @Test fun `map startup retains only public points and addresses and excludes private route handoffs`() {
        val point = MapRouteTarget.Point(requireNotNull(marker.stationRoutePoint()))
        val scope = object : androidx.compose.runtime.saveable.SaverScope {
            override fun canBeSaved(value: Any) = true
        }
        with(pendingStationSaver) {
            assertEquals(point, restore(requireNotNull(scope.save(point))))
            val address = MapRouteTarget.fromStationQuery("Avenue, 100", "Station")
            assertEquals(address, restore(requireNotNull(scope.save(address))))
            assertNull(scope.save(MapRouteTarget.Address("Private stop")))
            assertNull(scope.save(MapRouteTarget.TripStop(point.point, emptySet())))
            assertNull(restore(listOf("point", "91,0", "Invalid")))
        }
    }

    private val marker = MapOverlayMarker(
        "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", -15.6, -56.1, "Public station",
        locationQuality = MapStationLocationQuality.ANP_REPORTED,
    )

    @Test fun `list only entries and invalid coordinates cannot be used by either navigator`() {
        assertEquals(RoutePoint(-15.6, -56.1, marker.title), marker.stationRoutePoint())
        assertNull(marker.copy(locationQuality = MapStationLocationQuality.CITY_CENTROID).stationRoutePoint())
        assertNull(marker.copy(hasValidCoordinates = false).stationRoutePoint())
        assertNull(marker.copy(latitude = Double.NaN).stationRoutePoint())
        assertNull(marker.copy(longitude = 181.0).stationRoutePoint())
    }

    @Test fun `the external map receives just the public destination and never the route or private target`() {
        val ui = NativeRouteUi(
            origin = RoutePoint(-15.0, -56.0, "Origin"),
            destination = marker.stationRoutePoint(),
            stops = listOf(RoutePoint(-15.1, -56.9, "Stop")),
            stationSelected = true,
        )
        assertEquals("geo:-15.6,-56.1?q=-15.6,-56.1", ui.externalStationUri())
        assertEquals("https://www.google.com/maps/dir/?api=1&destination=-15.6,-56.1&travelmode=driving", ui.externalStationUri(true))
        assertNull(ui.copy(tripPreview = true).externalStationUri())
        assertNull(ui.copy(stationSelected = false).externalStationUri(true))
        assertNull(ui.copy(checkingEntrance = true).externalStationUri())
        assertNull(ui.copy(destination = RoutePoint(91.0, 3.0, "Bad")).externalStationUri())
    }

    @Test fun `a saved plan name keeps both ends inside the limit`() {
        assertEquals("Route plan Home → Work", routePlanName("Route plan", "Home", "Work"))
        val long = "Rua das Palmeiras Imperiais, ".repeat(6)
        val work = "Avenida Central · Vila Norte"
        val name = routePlanName("Plano de rota", long, work)
        assertEquals(120, name.length)
        assertEquals(true, name.startsWith("Plano de rota Rua das Palmeiras") && name.endsWith("… → $work"))
        val swapped = routePlanName("Plano de rota", work, long)
        assertEquals(true, swapped.length <= 120 && swapped.startsWith("Plano de rota $work → Rua das") && swapped.endsWith("…"))
        val both = routePlanName("Plano de rota", long, long).removePrefix("Plano de rota ").split(" → ")
        assertEquals(true, both.all { it.length in 48..52 && it.endsWith("…") }, both.toString())
    }

    @Test fun `only native routing data failures or missing regions suggest a map download`() {
        assertEquals(true, NativeRouteUi(error = "native-9", missingMaps = listOf("Region")).offerDownloads)
        assertEquals(false, NativeRouteUi(error = "no-permission").offerDownloads)
        assertEquals(false, NativeRouteUi(error = "gps-off").offerDownloads)
        assertEquals(false, NativeRouteUi(error = "invalid").offerDownloads)
    }
}
