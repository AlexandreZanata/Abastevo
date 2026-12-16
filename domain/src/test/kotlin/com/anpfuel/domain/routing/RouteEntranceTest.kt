package com.anpfuel.domain.routing

import com.anpfuel.domain.map.MapAssertion
import com.anpfuel.domain.map.MapCapabilities
import com.anpfuel.domain.map.MapClocks
import com.anpfuel.domain.map.MapDisplayPoint
import com.anpfuel.domain.map.MapIdentities
import com.anpfuel.domain.map.MapLocation
import com.anpfuel.domain.map.MapLocationQuality
import com.anpfuel.domain.map.MapRights
import com.anpfuel.domain.map.MapService
import com.anpfuel.domain.map.MapSource
import java.time.Instant
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class RouteEntranceTest {
    private val id = "00000000-0000-4000-8000-000000000001"
    private val marker = RoutePoint(-15.0, -56.0, "Synthetic station")
    private val assertion = MapAssertion(
        id, MapSource.ANP, "FUEL_STATION", "Fixture",
        MapIdentities(id, null, null, null, null, null, null),
        MapLocation("-15", "-56", MapLocationQuality.REVIEWED, MapDisplayPoint.STATION, "-15.0001", "-56.0005"),
        setOf(MapService.FUEL), emptyList(), null,
        MapClocks(Instant.EPOCH, Instant.EPOCH, Instant.EPOCH),
        MapRights(MapSource.ANP, "ADMITTED", "Synthetic source", "a".repeat(64)),
        MapCapabilities(false, true, true, false),
    )

    @Test fun `same station and unique reviewed entrance retain the selected label`() {
        val entrance = marker.reviewedEntrance(id, listOf(assertion, assertion))
        assertEquals(RoutePoint(-15.0001, -56.0005, marker.label, approximateEntrance = false), entrance)
        val displayEntrance = assertion.copy(
            location = assertion.location.copy(
                displayPoint = MapDisplayPoint.ENTRANCE, entranceLatitudeDeg = null, entranceLongitudeDeg = null,
            ),
            capabilities = assertion.capabilities.copy(entranceKnown = false),
        )
        assertEquals(marker.copy(approximateEntrance = false), marker.reviewedEntrance(id, listOf(displayEntrance)))
    }

    @Test fun `wrong site ambiguous entrances and unreviewed pins cannot replace the station`() {
        val alternative = assertion.copy(location = assertion.location.copy(entranceLongitudeDeg = "-56.0009"))
        assertNull(marker.reviewedEntrance(id, listOf(alternative, assertion)))
        assertNull(marker.reviewedEntrance("other", listOf(assertion)))
        assertNull(marker.reviewedEntrance(id, listOf(assertion.copy(services = setOf(MapService.CHARGING)))))
        assertNull(marker.reviewedEntrance(id, listOf(assertion.copy(
            location = MapLocation("-15", "-56", MapLocationQuality.OSM_MAPPED, MapDisplayPoint.OSM_NODE, null, null),
            capabilities = assertion.capabilities.copy(entranceKnown = false),
        ))))
    }
}
