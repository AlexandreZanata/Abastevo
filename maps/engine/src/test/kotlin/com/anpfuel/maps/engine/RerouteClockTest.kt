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

    @Test fun afterARelocationTheInstructionOfTheOldPlaceIsNotShown() {
        val second = 1_000_000_000L
        val timer = RerouteClock()
        fun paused(
            t: Long, percent: Double, misplaced: Boolean, relocated: Boolean = false,
            onRoute: Boolean = true, rebuild: Boolean = false, stationary: Boolean = false,
        ): Boolean {
            timer.update(rebuild, !onRoute, t * second, onRoute, percent, stationary, relocated, misplaced)
            return timer.pauseForDeviation
        }
        // Distances alone never pause a normal trip.
        assertFalse(paused(1, 50.0, misplaced = true))
        // The SDK stays at the wrong place 3 km ahead until it rebuilds, whether the car moves or not.
        assertTrue(paused(4, 50.0, misplaced = true, relocated = true))
        assertTrue(paused(5, 50.0, misplaced = true))
        assertTrue(paused(6, 50.0, misplaced = true, stationary = true))
        assertTrue(paused(7, 50.0, misplaced = false, onRoute = false, rebuild = true))
        timer.replacementReceived()
        assertFalse(paused(8, 50.1, misplaced = false))
        assertFalse(paused(9, 50.1, misplaced = true))

        // Agreement or progress of the SDK ends it at once.
        timer.reset()
        assertFalse(paused(1, 50.0, misplaced = false))
        assertTrue(paused(4, 50.0, misplaced = true, relocated = true))
        assertFalse(paused(5, 50.0, misplaced = false))
        assertFalse(paused(6, 50.0, misplaced = true))
        assertTrue(paused(9, 50.0, misplaced = true, relocated = true))
        assertFalse(paused(10, 50.2, misplaced = true))
        // The progress of the wrong place can arrive together with the relocation.
        timer.reset()
        assertFalse(paused(1, 0.0, misplaced = false))
        assertTrue(paused(4, 50.0, misplaced = true, relocated = true))
        assertTrue(paused(5, 50.0, misplaced = true))
        // A wrong place beside the road does not delay the instruction.
        timer.reset()
        assertFalse(paused(1, 0.0, misplaced = false))
        assertFalse(paused(4, 1.0, misplaced = false, relocated = true))
        // It cannot stay on screen forever either.
        timer.reset()
        assertFalse(paused(1, 50.0, misplaced = false))
        assertFalse(timer.update(false, false, 4 * second, true, 50.0, false, true, true))
        assertTrue(timer.update(false, false, 65 * second, true, 50.0, false, false, true))
    }

    @Test fun progressAfterARelocationConfirmsTheRoadFromItsNewPlace() {
        val second = 1_000_000_000L
        // The SDK answer can arrive one update later than the relocation.
        for (late in listOf(false, true)) {
            val timer = RerouteClock()
            fun paused(t: Long, percent: Double, relocated: Boolean = false, misplaced: Boolean = false, off: Boolean = true): Boolean {
                timer.update(false, off, t * second, true, percent, false, relocated, misplaced)
                return timer.pauseForDeviation
            }
            assertFalse(paused(1, 50.0, off = false))
            assertEquals(late, paused(4, if (late) 50.0 else 1.0, relocated = true, misplaced = late, off = false))
            assertFalse(paused(5, 1.1, off = false))
            assertTrue(paused(6, 1.2))
            assertTrue(paused(7, 1.3))
            assertFalse(paused(8, 1.4))
        }
    }

    @Test fun distancesOfTheSamePlaceMayDifferByTheirRounding() {
        fun apart(matched: Double, sdk: Double, snapped: Boolean = true, relocated: Boolean = false) =
            RoadGuidance(DoubleArray(15).also { it[4] = matched; if (snapped) it[14] = 1.0 }).isElsewhere(sdk, relocated)
        assertFalse(apart(60.0, 0.0))
        assertFalse(apart(5_940.0, 5_900.0))
        assertFalse(apart(10_490.0, 10_000.0))
        assertFalse(apart(104_900.0, 100_000.0))
        assertTrue(apart(5_970.0, 3_000.0))
        assertTrue(apart(3_000.0, 5_970.0))
        assertTrue(apart(700.0, 300.0))
        assertFalse(apart(700.0, Double.NaN))
        // Relocated beside the road, the matcher has no new place yet. The SDK, with its wider limit, may be right.
        assertTrue(apart(5_970.0, 3_000.0, relocated = true))
        assertFalse(apart(5_970.0, 3_000.0, snapped = false, relocated = true))
        assertTrue(apart(5_970.0, 3_000.0, snapped = false))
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
