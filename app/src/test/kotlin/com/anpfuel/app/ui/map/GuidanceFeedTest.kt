package com.anpfuel.app.ui.map

import com.anpfuel.domain.routing.NavigationProgress
import com.anpfuel.maps.engine.GuidanceFeed
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class GuidanceFeedTest {
    private val clear = NavigationProgress(720.0, 125, 160.0, 60.0, "TURN_LEFT", "Rua", "OnRoute", emptyList())
    private val prompt = GuidanceFeed(
        clear, listOf("Turn"), directionAfterTurn = "TURN_RIGHT",
        streetAfterTurn = "Rua B", routeRevision = 1, matchingRoad = true,
    )

    @Test fun freshSampleOnlyRevivesInstructionsWithANewEstimate() {
        val active = GuidanceUiState(active = true, gpsLost = true).advance(prompt, 10_000)
        assertEquals(135_000L, active.etaEpochMillis)
        assertEquals("Rua B", active.streetAfterTurn)
        assertFalse(active.instructionsPaused)
        for (bad in listOf(
            prompt.copy(progress = null), prompt.copy(deviation = true),
            prompt.copy(rerouteRecoverable = true), prompt.copy(unreliableFix = true),
            prompt.copy(progress = clear.copy(nativeState = "RouteRebuilding")),
        )) {
            val paused = active.advance(bad, 20_000)
            assertTrue(paused.instructionsPaused)
            assertTrue(paused.notifications.isEmpty())
            assertNull(paused.etaEpochMillis)
            assertNull(paused.streetAfterTurn)
            assertFalse(paused.matchingRoad)
            val resumed = paused.advance(prompt.copy(routeRevision = 2), 30_000)
            assertEquals(155_000L, resumed.etaEpochMillis)
            assertEquals(2L, resumed.routeRevision)
        }
    }
}
