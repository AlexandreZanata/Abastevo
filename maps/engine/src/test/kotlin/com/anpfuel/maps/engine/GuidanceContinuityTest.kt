package com.anpfuel.maps.engine

import com.anpfuel.domain.routing.NavigationFix
import com.anpfuel.domain.routing.NavigationProgress
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class GuidanceContinuityTest {
    private val session = GuidanceContinuity()
    private val second = 1_000_000_000L

    private fun sample(time: Long, longitude: Double = 0.0) =
        session.accept(NavigationFix(0.0, longitude, 3f, 1L, time * second), time * second)

    private fun progress(percent: Double) =
        NavigationProgress(100.0, 20, 50.0, percent, "TurnLeft", "Street", "OnRoute", listOf("Turn"))

    @Test fun measuredNorthRemainsDistinctFromNoCourseOnTheSdkBridge() {
        fun fix(course: Float, available: Boolean) = NavigationFix(
            0.0, 0.0, 5f, 1L, second,
            speedMetersPerSecond = 12f, bearingDegrees = course, hasBearing = available,
        )
        val north = fix(0f, true)
        val east = fix(90f, true)
        val absent = fix(0f, false)
        fun road(heading: Double, snapped: Boolean = true) = RoadGuidance(
            DoubleArray(15).apply { this[2] = heading; this[14] = if (snapped) 1.0 else 0.0 },
        )
        assertEquals(360f, north.sdkCourse(null, false))
        assertEquals(0f, absent.sdkCourse(null, false))
        assertEquals(0f, fix(80f, false).sdkCourse(null, false))
        assertEquals(360f, east.sdkCourse(road(0.0), false))
        assertEquals(124f, east.sdkCourse(road(124.0), false))
        assertEquals(90f, east.sdkCourse(road(0.0), true))
        assertEquals(360f, north.sdkCourse(road(90.0), true))
        assertEquals(0f, absent.sdkCourse(road(90.0, false), false))
        assertEquals(90f, east.sdkCourse(road(Double.NaN), false))
    }

    @Test fun noStaleCueAfterSignalLossRejectionOrReplacement() {
        assertTrue(sample(1))
        assertEquals(listOf("Turn"), checkNotNull(session.publish(progress(12.0), null)).notifications)
        assertTrue(session.read(16 * second)!!.notifications.isEmpty())
        assertNull(session.read(16 * second + 1))
        assertTrue(sample(17))
        val recovery = checkNotNull(session.publish(progress(15.0), null))
        assertTrue(recovery.notifications.isEmpty())
        assertEquals("TurnLeft", recovery.direction)
        assertFalse(sample(17))
        assertNull(session.read(17 * second))
        assertTrue(sample(18))
        assertTrue(checkNotNull(session.publish(progress(16.0), null)).notifications.isEmpty())
        assertTrue(sample(19))
        assertEquals(listOf("Turn"), checkNotNull(session.publish(progress(17.0), null)).notifications)
        session.replacement()
        assertNull(session.read(19 * second))
        assertFalse(sample(18))
        assertFalse(sample(20, 0.1))
        assertTrue(sample(20))
        assertTrue(checkNotNull(session.publish(progress(18.0), 0.0)).notifications.isEmpty())
        session.reset()
        assertNull(session.read(20 * second))
        assertTrue(sample(1))
        assertEquals(progress(1.0), session.publish(progress(1.0), null))
    }

    @Test fun pauseRetainsOnlyTheStatusAndNeverLeaksInstructionsOrProgress() {
        assertTrue(sample(1))
        session.publish(progress(14.0), 15.0)
        val pending = session.pause(progress(70.0), 8L, recoverable = true)
        assertTrue(pending.deviation && pending.rerouteRecoverable)
        assertFalse(pending.matchingRoad)
        assertEquals(8L, pending.routeRevision)
        assertTrue(pending.notifications.isEmpty())
        assertNull(pending.directionAfterTurn)
        assertNull(pending.streetAfterTurn)
        val paused = checkNotNull(pending.progress)
        assertEquals(15.0, paused.completionPercent)
        assertEquals("UNKNOWN", paused.direction)
        assertTrue(paused.nextStreet.isEmpty() && paused.notifications.isEmpty())
        assertNull(session.read(2 * second))
        assertTrue(sample(3))
        assertTrue(checkNotNull(session.publish(progress(18.0), null)).notifications.isEmpty())
    }

    @Test fun theNewGeometryOnlyConsumesTheRemainingShareOfTheTrip() {
        fun step(t: Long, native: Double, matched: Double?): Double {
            assertTrue(sample(t))
            return checkNotNull(session.publish(progress(native), matched)).completionPercent
        }
        assertEquals(60.0, step(1, 59.0, 60.0))
        assertEquals(60.0, step(2, 58.0, null))
        assertEquals(60.0, step(3, 59.0, 59.0))
        session.replacement()
        assertEquals(60.0, step(4, 20.0, null))
        assertEquals(60.0, step(5, 21.0, 10.0))
        assertEquals(80.0, step(6, 45.0, 55.0))
        assertEquals(80.0, step(7, 47.0, null))
        session.replacement()
        assertEquals(82.0, step(8, 82.0, 100.0))
        assertTrue(step(9, 83.0, 100.0).isFinite())
    }

    @Test fun invalidNativeReadingsCannotPoisonTheRestOfTheTrip() {
        assertTrue(sample(1))
        session.publish(progress(25.0), null)
        val invalid = listOf(
            progress(Double.NaN), progress(101.0),
            progress(30.0).copy(remainingMeters = Double.POSITIVE_INFINITY),
            progress(30.0).copy(turnMeters = -1.0),
            progress(30.0).copy(seconds = -1),
        )
        invalid.forEachIndexed { index, reading ->
            assertTrue(sample(index + 2L))
            assertNull(session.publish(reading, null))
            assertNull(session.read((index + 2L) * second))
        }
        assertTrue(sample(10))
        val recovery = checkNotNull(session.publish(progress(26.0), null))
        assertEquals(26.0, recovery.completionPercent)
        assertTrue(recovery.notifications.isEmpty())
    }
}
