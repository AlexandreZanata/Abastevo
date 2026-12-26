package com.anpfuel.domain.map

import com.anpfuel.domain.discovery.ServerStation
import com.anpfuel.domain.discovery.StationLocationQuality
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.GeoCoordinates
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Test

class StationPinQueryTest {
    private val city = StationPinQuery("4106902")
    private val center = GeoCoordinates.of(-25.4, -49.2)

    private fun pin(
        id: Int,
        city: String = "4106902",
        state: String = "PR",
        tier: StationLocationQuality = StationLocationQuality.ANP_REPORTED,
    ) = ServerStation.create(
        "11111111-1111-4111-8111-${id.toString().padStart(12, '0')}", "Água $id", tier,
        -25.4 - id / 10000.0, -49.2, null, city, state, null,
    )

    @Test fun allStatesUseFixedIBGEPrefixes() {
        val states = (10..99).mapNotNull { runCatching { StationPinQuery("${it}00000").state }.getOrNull() }
        assertEquals(BrazilianState.entries.map { it.abbreviation }.sorted(), states.sorted())
        assertThrows(IllegalArgumentException::class.java) { StationPinQuery("41.....") }
        assertThrows(IllegalArgumentException::class.java) { city.copy(limit = 101) }
        assertThrows(IllegalArgumentException::class.java) { city.copy(radiusMeters = 15001) }
    }

    @Test fun searchIsMunicipalWhilePanningMayCrossCityBoundaries() {
        val neighbor = pin(1, city = "4113700")
        val reviewed = pin(3, tier = StationLocationQuality.REVIEWED)
        val cheaperTier = pin(2)
        val pins = listOf(
            neighbor, cheaperTier, reviewed, pin(0, state = "SP"),
            pin(1, tier = StationLocationQuality.CITY_CENTROID), pin(0, tier = StationLocationQuality.UNKNOWN),
        )
        assertEquals(listOf(reviewed, cheaperTier), city.copy(search = "agua").select(pins))
        assertEquals(listOf(neighbor, cheaperTier, reviewed), city.copy(center = center).select(pins))
    }

    @Test fun nearestHundredWinIndependentlyOfFileOrder() {
        val pins = (120 downTo 1).map { pin(it) }
        assertEquals(pins.reversed().take(100), city.copy(center = center).select(pins))
        assertEquals(pins.reversed().take(8), city.copy(center = center, radiusMeters = 100).select(pins))
    }
}
