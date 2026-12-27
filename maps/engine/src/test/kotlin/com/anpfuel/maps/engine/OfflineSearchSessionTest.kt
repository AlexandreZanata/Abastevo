package com.anpfuel.maps.engine

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class OfflineSearchSessionTest {
    private val distant = MapSearchResult("Rua Central", -20.0, -55.0, "Vila Sul")
    private val local = MapSearchResult("Rua Central", -15.0, -55.0, "Vila Norte")

    private class Fixture {
        var time = 0L
        var ticket = 0L
        var accepted = true
        var arm = true
        var delay = 0L
        var deadline: Runnable? = null
        val requests = mutableListOf<Long>()
        val closed = mutableListOf<Boolean>()
        val deliveries = mutableListOf<List<MapSearchResult>>()
        val session = OfflineSearchSession(
            now = { time },
            nextTicket = { ++ticket },
            launch = { requests += it; accepted },
            schedule = { ms, task -> delay = ms; if (arm) deadline = task; arm },
            unschedule = { if (it === deadline) deadline = null },
            detach = { closed += it },
            deliver = {
                assertEquals(1, closed.size)
                assertEquals(null, deadline)
                deliveries += it
            },
        )

        fun complete(ms: Long, vararg result: MapSearchResult) {
            time = ms
            session.update(ticket, result.toList())
            session.end(ticket)
        }
    }

    @Test fun slowPartialLookupRecoversLocalNamesakeInSdkOrderOnlyOnce() {
        val f = Fixture()
        assertTrue(f.session.start())
        f.complete(9_606, distant)
        assertEquals(listOf(1L, 2L), f.requests)
        assertTrue(f.deliveries.isEmpty())
        assertEquals(18_394L, f.delay)
        f.session.update(2, listOf(distant, distant, distant))
        f.session.update(2, listOf(local, distant))
        f.session.update(1, listOf(distant))
        f.session.end(1)
        assertTrue(f.deliveries.isEmpty())
        val timeout = requireNotNull(f.deadline)
        f.time = 19_000
        f.session.end(2)
        f.session.end(2)
        timeout.run()
        assertEquals(listOf(listOf(local, distant)), f.deliveries)
        assertEquals(listOf(false), f.closed)
        assertEquals(2, f.requests.size)
    }

    @Test fun fastRemoteSearchAndInsufficientBudgetNeverRetry() {
        for (elapsed in listOf(0L, 7_999L, 20_001L, 29_999L)) {
            val f = Fixture()
            assertTrue(f.session.start())
            f.complete(elapsed, distant)
            assertEquals(listOf(listOf(distant)), f.deliveries)
            assertEquals(1, f.requests.size)
        }
    }

    @Test fun fullSnapshotIsNotReplacedByAnotherSearch() {
        val f = Fixture()
        f.session.start()
        val places = List(30) { local.copy(name = "Street $it") }
        f.session.update(1, places)
        f.time = 9_000L
        f.session.end(1)
        assertEquals(listOf(places), f.deliveries)
        assertEquals(1, f.requests.size)
    }

    @Test fun deliveredSnapshotReplacesUpdatesIncludingEmptySnapshots() {
        val f = Fixture()
        f.session.start()
        f.session.update(1, listOf(distant, local))
        f.complete(8_000)
        f.complete(10_000, local)
        assertEquals(listOf(listOf(local)), f.deliveries)
    }

    @Test fun smallerRetryCannotDiscardACompletedResult() {
        val f = Fixture()
        f.session.start()
        f.complete(20_000, local, distant)
        assertEquals(8_000L, f.delay)
        f.complete(23_000, distant)
        assertEquals(listOf(listOf(local, distant)), f.deliveries)
    }

    @Test fun failedViewportHintDoesNotBlockTheExplicitSearchReference() {
        var submissions = 0
        val started = launchOfflineLookup(
            setViewport = { error("viewport not ready") },
            submit = { submissions++; true },
        )
        assertTrue(started)
        assertEquals(1, submissions)
        assertFalse(launchOfflineLookup({}, { error("SDK refused start") }))
    }

    @Test fun equallySizedRefreshKeepsTheUpdatedLocality() {
        val f = Fixture()
        f.session.start()
        f.complete(9_606, distant)
        f.complete(12_000, local)
        assertEquals(listOf(listOf(local)), f.deliveries)
    }

    @Test fun firstStartRefusalDetachesWithoutDelivering() {
        val f = Fixture()
        f.accepted = false
        assertFalse(f.session.start())
        f.session.end(1)
        assertEquals(listOf(false), f.closed)
        assertTrue(f.deliveries.isEmpty())
    }

    @Test fun unavailableRetryOrTimerReturnsFirstSnapshot() {
        for (canSchedule in listOf(false, true)) {
            val f = Fixture()
            f.session.start()
            f.accepted = false
            f.arm = canSchedule
            f.complete(8_100, distant)
            assertEquals(listOf(listOf(distant)), f.deliveries)
            assertEquals(if (canSchedule) 2 else 1, f.requests.size)
        }
    }

    @Test fun lookupInterruptedByAMapReplacementStartsAgainOnTheNewMaps() {
        val f = Fixture()
        f.session.start()
        f.session.update(1, listOf(distant))
        f.session.pause()
        // The interrupted lookup still ends, with what it found before the maps went away or with nothing.
        f.session.end(1)
        f.session.update(1, emptyList())
        f.session.end(1)
        assertTrue(f.deliveries.isEmpty() && f.closed.isEmpty())
        f.time = 9_000
        f.session.resume()
        f.session.resume()
        assertEquals(listOf(1L, 3L), f.requests)
        // The wait for the maps does not count as a slow lookup.
        f.complete(9_400, local, distant)
        assertEquals(listOf(listOf(local, distant)), f.deliveries)
        assertEquals(listOf(false), f.closed)
    }

    @Test fun mapReplacementDuringTheSecondLookupReturnsTheFirstResult() {
        val f = Fixture()
        f.session.start()
        f.complete(9_606, distant)
        f.session.pause()
        assertEquals(listOf(listOf(distant)), f.deliveries)
        assertEquals(listOf(true), f.closed)
        f.session.resume()
        assertEquals(listOf(1L, 2L), f.requests)
    }

    @Test fun pausedLookupCanBeCancelledAndAFinishedOneIsNotRepeated() {
        val cancelled = Fixture()
        cancelled.session.start()
        cancelled.session.pause()
        cancelled.session.cancel()
        cancelled.session.resume()
        assertEquals(listOf(true), cancelled.closed)
        assertEquals(listOf(1L), cancelled.requests)
        assertTrue(cancelled.deliveries.isEmpty())

        val finished = Fixture()
        finished.session.start()
        finished.complete(300, local)
        finished.session.pause()
        finished.session.resume()
        assertEquals(listOf(1L), finished.requests)
        assertEquals(1, finished.deliveries.size)
    }

    @Test fun lookupThatCannotRestartNeverClaimsThatNothingWasFound() {
        val f = Fixture()
        f.session.start()
        f.session.pause()
        f.accepted = false
        f.session.resume()
        assertTrue(f.deliveries.isEmpty() && f.closed.isEmpty())
        f.session.cancel()
        assertEquals(listOf(true), f.closed)
    }

    @Test fun retryTimeoutUsesCompletedSnapshotAndRejectsLateEvents() {
        val f = Fixture()
        f.session.start()
        f.complete(8_300, local)
        f.session.update(2, listOf(distant))
        requireNotNull(f.deadline).run()
        f.complete(29_500, distant)
        assertEquals(listOf(listOf(local)), f.deliveries)
        assertEquals(listOf(true), f.closed)
    }

    @Test fun lateEndCannotWinARaceWithADelayedTimer() {
        val f = Fixture()
        f.session.start()
        f.complete(10_000, distant)
        f.complete(28_000, local, distant)
        assertEquals(listOf(listOf(distant)), f.deliveries)
        assertEquals(listOf(false), f.closed)
    }

    @Test fun unrelatedTicketAndEndAfterDeliveryDoNothing() {
        val f = Fixture()
        f.session.start()
        f.session.update(77, listOf(local))
        f.session.end(77)
        f.session.end(1)
        f.session.end(1)
        f.session.cancel()
        assertEquals(listOf(emptyList<MapSearchResult>()), f.deliveries)
        assertEquals(1, f.closed.size)
    }

    @Test fun cancelDuringEitherAttemptDropsBothGenerationsAndDisarmsTimer() {
        for (duringRetry in listOf(false, true)) {
            val f = Fixture()
            f.session.start()
            if (duringRetry) f.complete(8_000, distant)
            val timer = f.deadline
            f.session.cancel()
            f.session.cancel()
            timer?.run()
            f.session.end(1)
            f.session.end(2)
            assertEquals(null, f.deadline)
            assertTrue(f.deliveries.isEmpty())
            assertEquals(listOf(true), f.closed)
        }
    }
}
