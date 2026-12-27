package com.anpfuel.app.ui.map

import com.anpfuel.domain.map.MapService
import com.anpfuel.maps.engine.MapOverlayMarker
import com.anpfuel.maps.engine.MapStationLocationQuality
import com.anpfuel.maps.engine.MapTollKind
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class MapAssistantAdapterTest {
    @Test
    fun guidanceBlocksInteractionAlsoWhileStartingOrShowingArrival() {
        assertFalse(GuidanceUiState(active = true).canAskAssistant())
        assertFalse(GuidanceUiState(starting = true).canAskAssistant())
        assertFalse(GuidanceUiState(arrived = true).canAskAssistant())
        assertTrue(GuidanceUiState().canAskAssistant())
    }

    @Test
    fun localMatchesUseCurrentMapPinsAndSkipTollsCentroidsAndBrokenCoordinates() {
        val pin = MapOverlayMarker(
            "local", 0.0, 0.0, "Posto Aurora", locationQuality = MapStationLocationQuality.REVIEWED,
        )
        val markers = listOf(
            pin.copy(uuid = "missing", hasValidCoordinates = false),
            pin.copy(uuid = "invalid", longitude = 181.0),
            pin.copy(uuid = "toll", toll = MapTollKind.PLAZA),
            pin.copy(uuid = "guess", locationQuality = MapStationLocationQuality.CITY_CENTROID),
            pin.copy(uuid = "unknown", locationQuality = MapStationLocationQuality.UNKNOWN),
            pin,
        )
        val ui = MapDiscoveryUi(selectableByUuid = markers.associateBy { it.uuid })
        assertEquals(listOf(pin), ui.assistantMatches("ABAST: Aurora", MapService.FUEL))
        val updated = ui.copy(selectableByUuid = ui.selectableByUuid - pin.uuid)
        assertEquals(emptyList<MapOverlayMarker>(), updated.assistantMatches("ABAST: Aurora", MapService.FUEL))
    }
}
