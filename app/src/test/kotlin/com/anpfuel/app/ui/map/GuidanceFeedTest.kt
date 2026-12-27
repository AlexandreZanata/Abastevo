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

    @Test fun watchdogDoesNotCancelTheFirstFreshFixAfterATunnel() {
        val second = 1_000_000_000L
        val now = 20 * second
        val approaching = now - 10_000_000L
        assertTrue(guidanceSignalExpired(now, second))
        assertFalse(guidanceSignalExpired(now, second, approaching))
        assertTrue(guidanceSignalExpired(now, second, 5 * second - 1))
        assertTrue(guidanceSignalExpired(now, second, now + 1))
        assertFalse(guidanceSignalExpired(now, 5 * second))
        assertTrue(guidanceSignalExpired(now + 1, 5 * second))
        assertFalse(guidanceSignalExpired(now, approaching))
    }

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

    @Test fun pausedStateCannotRetainTheOldTurnOrItsSpokenCopy() {
        val active = GuidanceUiState(active = true).advance(prompt, 1)
        for (bad in listOf(
            prompt.copy(deviation = true), prompt.copy(unreliableFix = true),
            prompt.copy(rerouteRecoverable = true),
            prompt.copy(progress = clear.copy(nativeState = "RouteNotStarted")),
        )) {
            val paused = active.advance(bad, 2)
            assertTrue(paused.instructionsPaused)
            assertNull(paused.progress)
            assertFalse(paused.matchingRoad)
            assertNull(paused.directionAfterTurn)
            assertNull(paused.streetAfterTurn)
            assertNull(paused.etaEpochMillis)
            assertTrue(paused.notifications.isEmpty())
        }
    }

    @Test fun firstFixAfterSignalLossRestoresTheEstimateWithoutReplayingSpeech() {
        val active = GuidanceUiState(active = true).advance(prompt, 1)
        assertEquals(listOf("Turn"), active.notifications)
        for (paused in listOf(active.copy(gpsLost = true), active.copy(gpsPoor = true), active.copy(recalculating = true))) {
            val resumed = paused.advance(prompt.copy(progress = clear.copy(notifications = listOf("Old"))), 3)
            assertFalse(resumed.instructionsPaused)
            assertEquals(125_003L, resumed.etaEpochMillis)
            assertTrue(resumed.notifications.isEmpty())
            assertTrue(resumed.progress!!.notifications.isEmpty())
            assertEquals("Rua B", resumed.streetAfterTurn)
            assertEquals(listOf("Turn"), resumed.advance(prompt, 4).notifications)
        }
    }

    @Test fun disabledProviderStaysLostAcrossBadSamplesAndOnlyFreshTurnsMaySpeak() {
        val active = GuidanceUiState(active = true, voiceMuted = true).advance(prompt, 1)
        val lost = active.pauseSignal(lost = true)
        assertTrue(lost.voiceMuted)
        assertTrue(lost.gpsLost)
        assertNull(lost.progress)
        assertFalse(lost.matchingRoad)
        assertNull(lost.etaEpochMillis)
        assertTrue(lost.advance(prompt.copy(unreliableFix = true), 2).gpsLost)
        val replacement = prompt.copy(routeRevision = 2)
        assertTrue(active.advance(replacement, 3).notifications.isEmpty())
        val ready = lost.advance(replacement, 3)
        assertFalse(ready.gpsLost)
        assertTrue(ready.notifications.isEmpty())
        assertTrue(ready.voiceMuted)
    }
}
