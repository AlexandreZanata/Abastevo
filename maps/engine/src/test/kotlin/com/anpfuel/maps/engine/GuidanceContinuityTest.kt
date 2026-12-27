package com.anpfuel.maps.engine

import com.anpfuel.domain.routing.NavigationFix
import com.anpfuel.domain.routing.NavigationProgress
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class GuidanceContinuityTest {
    private val session = GuidanceContinuity()
    private val second = 1_000_000_000L

    private fun sample(time: Long, longitude: Double = 0.0) =
        session.accept(NavigationFix(0.0, longitude, 3f, 1L, time * second), time * second)

    private fun progress(percent: Double) =
        NavigationProgress(100.0, 20, 50.0, percent, "TurnLeft", "Street", "OnRoute", listOf("Turn"))

    @Test fun queuedNativeTurnIsReadOnceBeforeAnotherLocationIsNeeded() = runTest {
        val fix = NavigationFix(0.0, 0.0, 3f, 1L, second)
        assertTrue(session.accept(fix, second))
        var turn = 3.0
        var reads = 0
        launch {
            delay(5)
            turn = 0.0
            delay(195)
            turn = 780.0 // subsequent extrapolation beyond the intersection
        }
        val pending = async(start = CoroutineStart.UNDISPATCHED) {
            if (!session.awaitNativeUpdate(fix) { second }) return@async null
            reads++
            session.publish(progress(10.0).copy(turnMeters = turn), null)
        }
        assertFalse(pending.isCompleted)
        val update = checkNotNull(pending.await())
        assertEquals(0.0, update.turnMeters)
        assertEquals(1, reads)
        assertEquals(listOf("Turn"), update.notifications)
        assertTrue(checkNotNull(session.read(second)).notifications.isEmpty())
    }

    @Test fun slowNativeWorkerStillPublishesTheTurnBeforeTheNextExtrapolation() = runTest {
        val fix = NavigationFix(0.0, 0.0, 3f, 1L, second)
        assertTrue(session.accept(fix, second))
        var turn = 3.0
        launch {
            delay(60)
            turn = 0.0
            delay(140)
            turn = 780.0
        }
        assertTrue(session.awaitNativeUpdate(fix, { turn != 3.0 }) { second })
        assertEquals(0.0, turn)
    }

    @Test fun interruptedFixCannotReadOrDrainTheNextNativeCue() = runTest {
        val fix = NavigationFix(0.0, 0.0, 3f, 1L, second)
        val next = NavigationFix(0.0, 0.0, 3f, 1L, 2 * second)
        for (change in listOf("newer", "duplicate", "gap", "reroute", "reset", "expired", "cancel")) {
            session.reset()
            assertTrue(session.accept(fix, second))
            var now = second
            var read = false
            val pending = async(start = CoroutineStart.UNDISPATCHED) {
                if (session.awaitNativeUpdate(fix) { now }) read = true
            }
            when (change) {
                "newer" -> assertTrue(session.accept(next, 2 * second))
                "duplicate" -> assertFalse(session.accept(fix, second))
                "gap" -> session.interrupt()
                "reroute" -> session.replacement()
                "reset" -> { session.reset(); assertTrue(session.accept(fix, second)) }
                "expired" -> now = 16 * second + 1
                "cancel" -> pending.cancel(CancellationException("GPS lost"))
            }
            pending.join()
            assertFalse(read, change)
            assertNull(session.read(now), change)
        }
    }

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

    /** The SDK creates each cue from the current position, once. The next reliable fix has to speak it. */
    @Test fun theFirstReliableFixSpeaksItsOwnCueAfterLossRejectionOrReplacement() {
        fun cue(percent: Double, matched: Double? = null) =
            checkNotNull(session.publish(progress(percent), matched)).notifications
        val turn = listOf("Turn")
        assertTrue(sample(1))
        assertEquals(turn, cue(12.0))
        assertTrue(session.read(16 * second)!!.notifications.isEmpty())
        assertNull(session.read(16 * second + 1))
        assertTrue(sample(17))
        val recovery = checkNotNull(session.publish(progress(15.0), null))
        assertEquals(turn, recovery.notifications)
        assertEquals("TurnLeft", recovery.direction)
        assertFalse(sample(17))
        assertNull(session.read(17 * second))
        assertTrue(sample(18))
        assertEquals(turn, cue(16.0))
        assertFalse(session.accept(NavigationFix(0.0, 0.0, 55f, 1L, 19 * second), 19 * second))
        assertFalse(sample(19, 0.1))
        assertNull(session.read(19 * second))
        assertTrue(sample(20))
        assertEquals(turn, cue(17.0))
        session.replacement()
        assertNull(session.read(20 * second))
        assertFalse(sample(18))
        assertFalse(sample(21, 0.1))
        assertTrue(sample(21))
        assertEquals(turn, cue(18.0, 0.0))
        session.reset()
        assertNull(session.read(21 * second))
        assertTrue(sample(1))
        assertEquals(progress(1.0), session.publish(progress(1.0), null))
    }

    /** Metres along the equator. */
    private fun at(time: Long, meters: Double, accuracy: Float = 5f) =
        session.accept(NavigationFix(0.0, meters / 111_195.0, accuracy, 1L, time * second), time * second)

    @Test fun theThirdAgreeingFixReplacesAWrongFirstPosition() {
        assertTrue(at(1, 3000.0, accuracy = 30f))
        assertFalse(session.relocated)
        assertFalse(at(2, 20.0))
        assertFalse(at(3, 40.0))
        assertFalse(session.relocated)
        assertTrue(at(4, 60.0))
        assertTrue(session.relocated)
        assertEquals(listOf("Turn"), checkNotNull(session.publish(progress(2.0), null)).notifications)
        // Only the relocation itself is marked. The new position is the reference from here on.
        assertTrue(at(5, 80.0))
        assertFalse(session.relocated)
        assertFalse(at(6, 3000.0))
    }

    @Test fun theThirdAgreeingFixReplacesAFrozenPosition() {
        for (time in 1L..60L) assertTrue(at(time, 0.0))
        assertFalse(at(61, 1300.0))
        assertFalse(at(62, 1322.0))
        assertTrue(at(63, 1344.0))
        assertTrue(session.relocated)
    }

    @Test fun jumpsAlternatingPositionsAndOldAgreementNeverMoveTheCar() {
        assertTrue(at(1, 0.0))
        // One jump between good fixes starts the count again every time.
        for (time in 2L..40L) assertEquals(time % 3 == 0L, at(time, if (time % 3 == 0L) 10.0 * time else 5000.0))
        assertTrue(at(41, 410.0))
        // Two places 6 km apart do not agree with each other.
        for (time in 42L..61L) assertFalse(at(time, if (time % 2 == 0L) 9000.0 else -9000.0))
        session.reset()
        assertTrue(at(1, 0.0))
        // A repeated timestamp, an imprecise sample and a gap beyond the freshness limit do not add up.
        assertFalse(at(2, 5000.0))
        assertFalse(at(2, 5000.0))
        assertFalse(at(3, 5000.0, accuracy = 60f))
        assertFalse(at(4, 5000.0))
        assertFalse(at(20, 5010.0))
        assertFalse(at(21, 5020.0))
        session.reset()
        assertTrue(at(22, 5030.0))
        assertFalse(session.relocated)
    }

    @Test fun aSupersededFixDoesNotSilenceTheCueOfTheFixThatReplacesIt() = runTest {
        val first = NavigationFix(0.0, 0.0, 3f, 1L, second)
        val next = NavigationFix(0.0, 0.0, 3f, 1L, second + 20_000_000L)
        assertTrue(session.accept(first, second))
        val waiting = async(start = CoroutineStart.UNDISPATCHED) { session.awaitNativeUpdate(first) { second } }
        waiting.cancel(CancellationException("newer fix"))
        waiting.join()
        assertTrue(waiting.isCancelled)
        assertNull(session.read(second))
        assertTrue(session.accept(next, next.elapsedRealtimeNanos))
        assertTrue(session.awaitNativeUpdate(next) { next.elapsedRealtimeNanos })
        assertEquals(listOf("Turn"), checkNotNull(session.publish(progress(10.0), null)).notifications)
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
        assertEquals(listOf("Turn"), checkNotNull(session.publish(progress(18.0), null)).notifications)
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
        assertEquals(listOf("Turn"), recovery.notifications)
    }
}
