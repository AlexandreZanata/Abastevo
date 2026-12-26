package com.anpfuel.maps.engine

import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class RerouteClockTest {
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
}
