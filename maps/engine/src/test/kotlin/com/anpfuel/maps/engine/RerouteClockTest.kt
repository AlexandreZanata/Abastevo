package com.anpfuel.maps.engine

import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class RerouteClockTest {
    @Test fun theIntermediateRouteNotStartedStateCannotEraseAPendingRebuild() {
        val timer = RerouteClock()
        timer.update(true, false, 1L)
        timer.update(false, false, 2L, onRoute = false)
        assertTrue(timer.rebuilding)
        timer.update(false, false, 3L, onRoute = true)
        assertFalse(timer.rebuilding)
    }

    @Test fun sustainedNativeAgreementRestoresGuidanceWithoutMaskingNativeRebuilds() {
        val timer = RerouteClock()
        val second = 1_000_000_000L
        fun paused(t: Long, onRoute: Boolean = true, deviation: Boolean = true): Boolean {
            timer.update(!onRoute, deviation, t * second, onRoute, nativePercent = t.toDouble())
            return timer.pauseForDeviation
        }
        assertTrue(paused(1))
        assertTrue(paused(2))
        assertTrue(paused(25)) // lost signal cannot count as a sustained agreement
        assertTrue(paused(26))
        assertFalse(paused(27))
        assertFalse(paused(28))
        assertTrue(paused(29, onRoute = false))
        assertTrue(timer.rebuilding)
        assertTrue(timer.update(true, true, 90 * second, false))
        timer.reset()
        assertTrue(paused(91))
        assertFalse(paused(92, deviation = false))
        assertTrue(paused(93))
    }

    @Test fun prolongedDeviationNeedsRecoveryEvenBeforeTheMapReportsARebuild() {
        val timer = RerouteClock()
        assertFalse(timer.update(false, true, 1L))
        assertFalse(timer.update(false, true, 60_000_000_001L))
        assertTrue(timer.update(false, true, 61_000_000_001L))
        assertFalse(timer.rebuilding)
        assertFalse(timer.update(false, false, 62_000_000_001L))
        assertFalse(timer.update(true, false, 63_000_000_001L))
        assertTrue(timer.rebuilding)
        assertTrue(timer.update(true, false, 124_000_000_001L))
        timer.reset()
        assertFalse(timer.rebuilding)
        assertFalse(timer.update(true, true, 126_000_000_001L))
    }

    @Test fun unchangedSdkStatusCannotOverrideAConfirmedDeviation() {
        val timer = RerouteClock()
        val second = 1_000_000_000L
        fun paused(t: Long, percent: Double): Boolean {
            timer.update(false, true, t * second, onRoute = true, nativePercent = percent)
            return timer.pauseForDeviation
        }
        for (t in 1L..8L) assertTrue(paused(t, 25.0))
        assertTrue(paused(9, 25.1))
        assertTrue(paused(10, 25.2))
        timer.interrupt()
        assertTrue(paused(11, 25.3))
        assertTrue(paused(12, 25.4))
        assertFalse(paused(13, 25.5))
        assertTrue(paused(14, 25.5))
    }

    @Test fun aCallbackAndFallbackCannotBothReplaceTheSameRoad() {
        val timer = RerouteClock()
        timer.update(true, false, 1L)
        assertTrue(timer.needsGeometry)
        timer.replacementReceived()
        assertFalse(timer.needsGeometry)
        timer.update(false, false, 2L, onRoute = false)
        assertFalse(timer.needsGeometry)
        timer.update(false, false, 3L, onRoute = true)
        assertFalse(timer.needsGeometry)
        timer.update(true, false, 4L)
        timer.update(false, false, 5L, onRoute = false)
        assertTrue(timer.needsGeometry)
        timer.update(false, false, 6L, onRoute = true)
        assertFalse(timer.needsGeometry)
    }
}
