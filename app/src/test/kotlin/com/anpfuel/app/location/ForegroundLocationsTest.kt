package com.anpfuel.app.location

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class ForegroundLocationsTest {
    private class Fake : PositionSource {
        var open = 0
        var peak = 0
        var refuse = false
        var callback: ((PositionSample) -> Unit)? = null
        val modes = mutableListOf<PositionMode>()
        override fun available(mode: PositionMode) = !refuse
        override fun listen(mode: PositionMode, onStatus: (Boolean) -> Unit, onPoint: (PositionSample) -> Unit): AutoCloseable? {
            if (refuse) return null
            modes.add(mode)
            callback = onPoint
            peak = maxOf(++open, peak)
            return AutoCloseable { open-- }
        }
    }

    private fun point(seconds: Long) =
        PositionSample(0.01, 0.02, 3f, 4f, 12f, 0.0, 1000L, seconds * 1_000_000_000L, true)

    @Test fun bothOrdersUseOneSubscriptionAndRecordAtMostEveryThreeSeconds() {
        for (navigationFirst in listOf(true, false)) {
            val source = Fake()
            val owner = ForegroundLocations(source)
            val guided = mutableListOf<Long>()
            val stored = mutableListOf<Long>()
            fun guide() = checkNotNull(owner.guide({}) { guided += it.elapsedRealtimeNanos })
            fun record() = checkNotNull(owner.record(precise = true) { stored += it.elapsedRealtimeNanos })
            val first = if (navigationFirst) guide() else record()
            val second = if (navigationFirst) record() else guide()
            val retired = source.callback!!
            for (secondOfTrip in 1L..4L) retired(point(secondOfTrip))
            assertEquals(4, guided.size)
            assertEquals(2, stored.size)
            val guidance = if (navigationFirst) first else second
            val recording = if (navigationFirst) second else first
            guidance.close()
            assertEquals(1, source.open)
            retired(point(7))
            assertEquals(2, stored.size)
            source.callback!!(point(7))
            assertEquals(3, stored.size)
            assertEquals(4, guided.size)
            recording.close()
            recording.close()
            assertEquals(0, source.open)
            assertEquals(1, source.peak)
            source.callback!!(point(10))
            assertEquals(3, stored.size)
        }
    }

    @Test fun aStoppedRecordingGetsNoMoreFixesAndCannotStopANewLease() {
        val source = Fake()
        val owner = ForegroundLocations(source)
        var guided = 0
        val first = checkNotNull(owner.record(true) { error("old account") })
        val guide = checkNotNull(owner.guide({}) { guided++ })
        first.close()
        source.callback!!(point(1))
        assertEquals(1, guided)
        var records = 0
        val next = checkNotNull(owner.record(true) { records++ })
        first.close()
        source.callback!!(point(4))
        assertEquals(2, guided)
        assertEquals(1, records)
        next.close()
        assertEquals(1, source.open)
        guide.close()
        assertEquals(0, source.open)
    }

    @Test fun coarseRecordingNeverReceivesAPreciseNavigationSample() {
        val source = Fake()
        val owner = ForegroundLocations(source)
        val lease = checkNotNull(owner.record(false) {})
        assertNull(owner.guide({}) {})
        assertNull(owner.record(true) {})
        assertEquals(listOf(PositionMode.COARSE), source.modes)
        lease.close()
        val guide = checkNotNull(owner.guide({}) {})
        assertNull(owner.record(false) {})
        guide.close()
        assertFalse(point(1).toString().contains("0.01"))
    }

    @Test fun refusalNeverLeavesAPhantomConsumer() {
        val source = Fake()
        val owner = ForegroundLocations(source)
        source.refuse = true
        assertNull(owner.record(true) {})
        assertEquals(0, source.open)
        source.refuse = false
        val lease = owner.guide({}) {}
        assertNotNull(lease)
        assertTrue(source.open == 1)
        lease!!.close()
        assertEquals(0, source.open)
    }
}
