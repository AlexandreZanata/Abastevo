package com.anpfuel.maps.engine

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** Toll pins share the station overlay but are never a station (B-BR-MAP-TOLL-01). */
class TollOverlayTest {
    private val toll = tollMarker("eeeeeeee-7777-4777-8777-000000000001", -25.42703, -54.36410, "Praça", MapTollKind.PLAZA)
    private val gantry =
        tollMarker("eeeeeeee-7777-4777-8777-000000000002", -25.42705, -54.36412, "Pórtico", MapTollKind.FREE_FLOW)
    private val station = MapOverlayMarker(
        uuid = "eeeeeeee-7777-4777-8777-000000000003",
        latitude = -25.42704,
        longitude = -54.36411,
        title = "Posto",
        locationQuality = MapStationLocationQuality.REVIEWED,
    )

    @Test
    fun `tolls keep their own pin next to a station`() {
        val clusters = prepareOverlay(listOf(toll, station, gantry), generation = 1).clusters

        assertEquals(3, clusters.size)
        assertTrue(clusters.none { it.isCluster })
        assertEquals(
            MapOverlaySelection.Station(toll.uuid),
            overlaySelectionFor(toll.latitude, toll.longitude, clusters),
        )
    }

    @Test
    fun `each kind draws its own symbol and none claims to be fuel`() {
        val pins = overlayPins(prepareOverlay(listOf(toll, gantry), generation = 1).clusters).associateBy { it.name }

        assertTrue(pins.getValue("Praça").kml.contains(">1,$TOLL_PLAZA_SYMBOL<"))
        assertTrue(pins.getValue("Pórtico").kml.contains(">1,$TOLL_FREE_FLOW_SYMBOL<"))
        assertFalse(pins.values.any { "Gas" in it.kml || "Fuel" in it.kml })
        assertTrue(buildHighlightKml(gantry, "x").contains(">1,$TOLL_FREE_FLOW_SELECTED_SYMBOL<"))
        assertTrue(buildHighlightKml(toll, "x").contains(">1,$TOLL_PLAZA_SELECTED_SYMBOL<"))
    }

    @Test
    fun `the accessible station list has no tolls`() {
        val clusters = prepareOverlay(listOf(toll, station), generation = 1).clusters

        assertEquals(listOf(station.uuid), overlayListItems(clusters).map { it.uuid })
    }
}
