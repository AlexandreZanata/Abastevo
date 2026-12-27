package com.anpfuel.maps.engine

import com.anpfuel.domain.routing.NavigationFix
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

    @Test fun slowPositionUpdatesAlsoEndAFalseDeviation() {
        val millisecond = 1_000_000L
        for (interval in listOf(1_000L, 2_000L, 2_100L, 3_000L, 5_000L, 15_000L)) {
            val timer = RerouteClock()
            fun paused(i: Long): Boolean {
                timer.update(false, true, i * interval * millisecond, onRoute = true, nativePercent = i.toDouble())
                return timer.pauseForDeviation
            }
            assertTrue(paused(1), "$interval ms")
            assertTrue(paused(2), "$interval ms")
            assertFalse(paused(3), "$interval ms")
            assertFalse(paused(4), "$interval ms")
        }
        // One millisecond past the freshness limit is a lost signal.
        val timer = RerouteClock()
        for (i in 1L..10L) {
            timer.update(false, true, i * 15_001L * millisecond, onRoute = true, nativePercent = i.toDouble())
            assertTrue(timer.pauseForDeviation)
        }
    }

    @Test fun aStoppedCarOnTheRouteNeverReachesTheFailedRecalculation() {
        val timer = RerouteClock()
        val second = 1_000_000_000L
        fun failed(t: Long, stationary: Boolean, onRoute: Boolean = true, rebuild: Boolean = false) =
            timer.update(rebuild, true, t * second, onRoute, nativePercent = 25.0, stationary = stationary)
        assertFalse(failed(1, stationary = false))
        assertTrue(timer.pauseForDeviation)
        for (t in 2L..100L) {
            assertFalse(failed(t, stationary = true))
            assertFalse(timer.pauseForDeviation)
        }
        // Driving on beside the road needs the usual confirmation again, with a new deadline.
        assertFalse(failed(101, stationary = false))
        assertTrue(timer.pauseForDeviation)
        assertFalse(failed(161, stationary = false))
        assertTrue(failed(162, stationary = false))
        // The SDK's own detour or rebuild still wins over a stopped car.
        timer.reset()
        assertFalse(failed(200, stationary = true, onRoute = false, rebuild = true))
        assertTrue(timer.pauseForDeviation && timer.rebuilding)
        assertTrue(failed(261, stationary = true, onRoute = false, rebuild = true))
        timer.reset()
        assertFalse(failed(300, stationary = true, onRoute = false))
        assertTrue(timer.pauseForDeviation)
    }

    @Test fun onlyASlowCarNearTheRoadCountsAsStoppedOnIt() {
        fun stopped(speed: Float, smoothed: Double, lateral: Double, accuracy: Float = 5f): Boolean {
            val road = RoadGuidance(DoubleArray(15).also { it[3] = smoothed; it[7] = lateral; it[13] = 1.0 })
            return NavigationFix(0.0, 0.0, accuracy, 1L, 1L, speedMetersPerSecond = speed).isStoppedBeside(road)
        }
        assertTrue(stopped(0f, 8.0, 28.0))
        assertTrue(stopped(0f, 0.0, 30.0))
        assertFalse(stopped(0f, 0.0, 30.1))
        assertTrue(stopped(0f, 0.0, 45.0, accuracy = 45f))
        // One noisy speed reading does not start the car. Two sources that agree do.
        assertTrue(stopped(1.5f, 0.4, 28.0))
        assertFalse(stopped(1.5f, 1.2, 28.0))
        assertFalse(stopped(0f, 0.0, Double.NaN))
        assertFalse(NavigationFix(0.0, 0.0, 5f, 1L, 1L).isStoppedBeside(null))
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
