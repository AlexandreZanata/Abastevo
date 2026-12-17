package com.anpfuel.maps.engine

import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntRect
import androidx.compose.ui.unit.IntSize
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class StationSelectionTest {
    private val first = MapOverlayMarker(
        "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", -25.42, -49.27,
        "Station", locationQuality = MapStationLocationQuality.REVIEWED,
    )
    private val second = first.copy(uuid = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb")

    @Test
    fun `a highlighted member must not swallow the chooser at a shared cluster anchor`() {
        val markers = listOf(first, second)
        val clusters = prepareOverlay(markers).clusters
        assertEquals(
            MapOverlaySelection.Cluster(markers),
            overlaySelectionFor(first.latitude, first.longitude, clusters, first),
        )
    }

    @Test
    fun `only an exact hit on a separate highlight selects that member`() {
        val close = second.copy(latitude = first.latitude + 0.0001)
        val markers = listOf(first, close)
        val clusters = prepareOverlay(markers).clusters
        assertEquals(
            MapOverlaySelection.Cluster(markers),
            overlaySelectionFor(first.latitude, first.longitude, clusters, close),
        )
        assertEquals(
            MapOverlaySelection.Station(close.uuid),
            overlaySelectionFor(close.latitude, close.longitude, clusters, close),
        )
        assertNull(overlaySelectionFor(first.latitude + 0.00005, first.longitude, clusters, close))
        assertNull(overlaySelectionFor(close.latitude, close.longitude, clusters))
    }

    @Test
    fun `out of range or missing coordinates never become a route or a native pin`() {
        val invalid = listOf(
            first.copy(latitude = 91.0),
            second.copy(longitude = -181.0),
            first.copy(latitude = Double.NaN),
            second.copy(longitude = Double.POSITIVE_INFINITY),
            first.copy(hasValidCoordinates = false),
        )
        invalid.forEach { marker ->
            assertFalse(marker.canRouteByCoordinates)
            assertEquals(emptyList<MapOverlayCluster>(), prepareOverlay(listOf(marker)).clusters)
        }
    }

    @Test
    fun `the native focus preserves zoom and excludes the sheet in both orientations`() {
        val portrait = IntSize(1080, 1920)
        val landscape = IntSize(1920, 1080)
        val visible = IntRect(0, 160, 1080, 1100)
        val target = stationViewport(first, visible, portrait)
        assertEquals(visible, target?.bounds)
        assertEquals(MapCenter(first.latitude, first.longitude), target?.center)
        assertEquals(-1, target?.zoom)
        val rotated = stationViewport(second, IntRect(-8, 120, 2000, 540), landscape)
        assertEquals(IntRect(0, 120, 1920, 540), rotated?.bounds)
        assertEquals(-1, rotated?.zoom)
    }

    @Test
    fun `dismissal and list-only rows restore the full surface without moving the camera`() {
        val surface = IntSize(720, 1280)
        val area = IntRect(0, 160, 720, 660)
        listOf(null, first.copy(locationQuality = MapStationLocationQuality.CITY_CENTROID)).forEach {
            val viewport = stationViewport(it, area, surface)
            assertEquals(IntRect(0, 0, 720, 1280), viewport?.bounds)
            assertNull(viewport?.center)
        }
        assertNull(stationViewport(first, area, IntSize.Zero))
        assertNull(stationViewport(first, area.copy(bottom = 200), surface))
    }

    @Test
    fun `price fits above a bottom-anchored pin or below it without clipping`() {
        val price = IntSize(100, 34)
        val area = IntRect(0, 100, 360, 500)
        assertEquals(IntOffset(130, 218), priceOffset(area.center, area, price, 48, 6))
        assertEquals(IntOffset(130, 166), priceOffset(IntOffset(180, 160), IntRect(0, 100, 360, 220), price, 48, 6))
        assertNull(priceOffset(IntOffset(180, 160), IntRect(0, 100, 360, 220), IntSize(180, 60), 48, 6))
        assertNull(priceOffset(IntOffset(45, 250), IntRect(0, 100, 90, 400), price, 48, 6))
    }

    @Test
    fun `price follows its pin and leaves with it`() {
        // B-BR-MAP-FOCUS-02
        val price = IntSize(100, 34)
        val area = IntRect(0, 100, 360, 500)
        assertEquals(IntOffset(-30, 318), priceOffset(IntOffset(20, 400), area, price, 48, 6))
        assertNull(priceOffset(IntOffset(180, 520), area, price, 48, 6))
        assertNull(priceOffset(IntOffset(-5, 300), area, price, 48, 6))
        assertNull(priceOffset(IntOffset(180, 90), area, price, 48, 6))
    }

    @Test
    fun `a search highlight sharing a visible point adds a choice instead of stealing the tap`() {
        val marker = listOf(first)
        assertEquals(
            MapOverlaySelection.Cluster(listOf(first, second)),
            overlaySelectionFor(first.latitude, first.longitude, prepareOverlay(marker).clusters, second),
        )
    }
}
