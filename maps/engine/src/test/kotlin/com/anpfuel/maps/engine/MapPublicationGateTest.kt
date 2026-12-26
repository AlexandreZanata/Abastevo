package com.anpfuel.maps.engine

import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class MapPublicationGateTest {
    @Test fun busyEngineRefusesWithoutDetachingOrReloading() {
        val gate = MapPublicationGate()
        assertFalse(gate.begin(busy = true) { error("detached readers") })
        assertTrue(gate.finish { error("unnecessary reload after refusal") })
        assertFalse(gate.defer({}, { error("must not queue after refusal") }))
        assertFalse(gate.publishing)
    }

    @Test fun openingDuringPublicationWaitsUntilRestoredEvenForAColdEngine() {
        val gate = MapPublicationGate()
        val events = mutableListOf<String>()
        assertTrue(gate.begin(false) { events += "detach"; true })
        assertFalse(gate.begin(false) { error("already publishing") })
        assertTrue(gate.defer({ error("failure") }, { events += "start" }))
        assertTrue(gate.defer({ error("failure") }, { events += "reopen" }))
        assertEquals(listOf("detach"), events)
        assertTrue(gate.finish { assertTrue(gate.publishing); events += "restore"; true })
        assertFalse(gate.publishing)
        assertEquals(listOf("detach", "restore", "start", "reopen"), events)
    }

    @Test fun detachingInvalidatesOnlyPriorRequestsWithoutAllowingAnEarlyConstructor() {
        val gate = MapPublicationGate()
        assertTrue(gate.begin(false) { true })
        gate.defer({ error("stale") }, { error("stale") })
        gate.detachHost()
        var ready = false
        assertTrue(gate.defer({ error("failed") }, { ready = true }))
        assertFalse(ready)
        assertTrue(gate.finish { true })
        assertTrue(ready)
    }

    @Test fun failedOrThrowingRestorationReleasesTheGateAndRejectsThePendingOpening() {
        val gate = MapPublicationGate()
        var failures = 0
        repeat(2) { round ->
            assertTrue(gate.begin(false) { true })
            assertTrue(gate.defer({ failures++ }, { error("started with no storage") }))
            if (round == 0) assertFalse(gate.finish { false })
            else assertThrows(IllegalStateException::class.java) { gate.finish { error("failure") } }
            assertFalse(gate.publishing)
        }
        assertEquals(2, failures)
    }
}
