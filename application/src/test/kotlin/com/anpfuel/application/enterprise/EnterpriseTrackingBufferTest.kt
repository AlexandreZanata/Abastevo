package com.anpfuel.application.enterprise

import com.anpfuel.application.enterprise.queue.EnterpriseOperationDelivery
import com.anpfuel.application.enterprise.queue.EnterpriseQueueDeliveryFailure
import com.anpfuel.application.enterprise.queue.EnterpriseQueueService
import com.anpfuel.application.enterprise.tracking.*
import com.anpfuel.domain.enterprise.sync.EnterpriseSyncStatus
import com.anpfuel.domain.enterprise.tracking.*
import java.time.Instant
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

/** EMP-GPS-003 buffer, batches and gaps through the real producers and queue fakes (B-BR-EMP-501..505). Synthetic positions. */
@OptIn(ExperimentalCoroutinesApi::class)
class EnterpriseTrackingBufferTest {
    private class Drive(val x: TrackingFixture, val collector: TrackingCollector = x.collector()) {
        var lon = -56.1
        lateinit var session: String
        lateinit var trip: String
        suspend fun begin() {
            trip = x.startTrip(); x.refresh()
            session = x.tracking.start(x.account(), x.a, trip, x.device()).sessionId
            x.gate.arm(x.a.partition, session)
            assertEquals(TrackingBeginResult.STARTED, collector.begin(x.a.partition, session))
        }
        /** Moves [seconds] at about 14 m/s and reports one fresh fix. */
        fun move(seconds: Long, metres: Double = seconds * 14.0, accuracy: Float? = 8f, mock: Boolean = false, speed: Float? = 14f) {
            x.platform.wall += seconds * 1000; x.platform.elapsed += seconds * 1000; x.f.wall = x.platform.wall
            lon += metres / 108_000.0
            x.platform.sink!!(TrackingFixSample(-15.6, lon, accuracy, speed, 90f, x.platform.wall, x.platform.elapsed, mock))
        }
        fun idle(seconds: Long) { x.platform.wall += seconds * 1000; x.platform.elapsed += seconds * 1000; x.f.wall = x.platform.wall }
        suspend fun view() = x.session(trip)!!
    }

    @Test fun `four hours in a two hundred metre radius suspends tracking until a new visible action`() = runTest {
        val d = Drive(TrackingFixture()); d.begin()
        d.move(1, metres = 0.0, speed = 0f)
        repeat(119) { d.move(120, metres = 0.0, speed = 0f) }
        d.collector.drain()
        assertTrue(d.collector.state.value.active)
        d.move(120, metres = 0.0, speed = 0f)
        d.collector.drain()
        assertFalse(d.collector.state.value.active)
        assertNull(d.x.platform.sink)
        assertEquals(TrackingCause.LONG_STATIONARY, d.collector.state.value.stoppedBy)
        val suspended = d.view()
        assertEquals(TrackingSessionState.SUSPENDED, suspended.state)
        assertEquals(TrackingCause.LONG_STATIONARY, suspended.cause)
        assertEquals(0, suspended.pendingFixes)
        assertEquals(TrackingBeginResult.NO_GRANT, d.collector.begin(d.x.a.partition, d.session))
        d.idle(30)
        assertEquals(TrackingSessionState.RECORDING, d.x.tracking.start(d.x.account(), d.x.a, d.trip, d.x.device()).state)
        d.x.gate.arm(d.x.a.partition, d.session)
        assertEquals(TrackingBeginResult.STARTED, d.collector.begin(d.x.a.partition, d.session))
        d.move(120, metres = 0.0, speed = 0f)
        d.collector.drain()
        assertTrue(d.collector.state.value.active)
    }

    @Test fun `stationary protection uses the sealed session policy and only continuous accepted observations`() = runTest {
        for (hours in listOf(0, 1, 12)) {
            val d = Drive(TrackingFixture())
            var value = hours
            d.x.policyAnswer = { at ->
                EnterpriseAccessResult.Ok(TrackingPolicyRead(TrackingPolicy.EXPECTED, 2, "aviso-2026.1", at, at, value))
            }
            d.begin()
            value = if (hours == 1) 0 else 1
            d.x.refresh()
            d.move(1, 0.0, speed = 0f)
            repeat(29) { d.move(120, 0.0, speed = 0f) }
            // Drive.move uses an approximate scale. At the fixture latitude that would
            // put a nominal 201 m only 199.3 m away. Straddle the boundary explicitly.
            val metresPerDegree = Math.toRadians(1.0) * TrackingSamplingPolicy.EARTH_RADIUS_METRES * Math.cos(Math.toRadians(15.6))
            d.move(60, 199.0 * 108_000.0 / metresPerDegree, speed = 4f)
            d.move(60, 2.0 * 108_000.0 / metresPerDegree, speed = 2f)
            d.collector.drain()
            assertTrue(d.collector.state.value.active)
            repeat(29) { d.move(120, 0.0, speed = 0f) }
            d.move(120, 0.0, mock = true)
            d.move(120, 0.0, speed = 0f)
            d.collector.drain()
            assertTrue(d.collector.state.value.active)
            repeat(30) { d.move(120, 0.0, speed = 0f) }
            d.collector.drain()
            assertEquals(hours != 1, d.collector.state.value.active)
        }
    }

    @Test fun `foreground delivery sends the first precise fix immediately and sends each eligible moving report every three seconds`() = runTest {
        val d = Drive(TrackingFixture()); d.begin()
        backgroundScope.launch { d.collector.run() }
        d.move(1, mock = true); runCurrent()
        assertEquals(0, d.x.deliveries)
        d.move(5); runCurrent()
        assertEquals(1, d.x.server.batches.single().fixes.size)
        assertEquals(0, d.view().pendingFixes)
        repeat(20) { i ->
            d.move(3); runCurrent()
            assertEquals(i+2, d.x.deliveries)
            assertEquals(i+2L, d.x.server.batches.last().sequence)
            assertEquals(1, d.x.server.batches.last().fixes.size)
        }
        assertEquals(0, d.view().pendingFixes)
        assertTrue(d.collector.tick()); runCurrent()
        assertEquals(21, d.x.deliveries)
    }

    @Test fun `yard motion and detectable displacement without reported speed arrive every three seconds but noise does not`() = runTest {
        val d = Drive(TrackingFixture()); d.begin()
        backgroundScope.launch { d.collector.run() }
        d.move(1, metres = 0.0, accuracy = 2f, speed = 0f); runCurrent()
        d.move(3, metres = 2.0, accuracy = 2f, speed = 0.7f); runCurrent()
        assertEquals(2, d.x.deliveries)
        d.move(3, metres = 4.0, accuracy = 2f, speed = null); runCurrent()
        assertEquals(3, d.x.deliveries)
        assertNull(d.x.server.batches.last().fixes.single().speedCmPerSecond)
        d.move(3, metres = 0.4, accuracy = 2f, speed = 0f); runCurrent()
        d.move(3, metres = 0.4, accuracy = 2f, speed = null); runCurrent()
        assertEquals(3, d.x.deliveries)
        d.x.platform.batteryLow = true
        d.move(3, metres = 4.0, accuracy = 2f, speed = null); runCurrent()
        assertEquals(3, d.x.deliveries)
        assertEquals(0, d.view().pendingFixes)
    }

    @Test fun `driver sees signal quality and discard reasons without coordinates, buffer runway and actual accepted receipts`() = runTest {
        val d = Drive(TrackingFixture()); d.begin()
        backgroundScope.launch { d.collector.run() }
        d.move(1, mock = true); runCurrent()
        val rejected = d.collector.activity.value!!.health!!.value!!
        assertEquals(1L, rejected.dropped.mock)
        assertNull(rejected.recordedAt)
        assertNull(rejected.confirmedAt)
        d.move(3); runCurrent()
        val confirmed = d.view().health!!
        assertEquals(8, confirmed.accuracyMetres)
        assertEquals(0, confirmed.pending)
        assertEquals(1, confirmed.accepted)
        assertEquals(0, confirmed.waiting)
        assertEquals(confirmed.recordedAt, confirmed.confirmedAt)
        assertNotNull(confirmed.receivedAt)
        assertEquals(100, confirmed.capacityMinutes)
        assertEquals("TrackingHealth(redacted)", confirmed.toString())
        d.x.storagePressure = true
        d.move(3); runCurrent()
        val limited = d.collector.activity.value!!.health!!.value!!
        assertTrue(limited.storagePressure)
        assertEquals(1, limited.pending)
        assertEquals(99, limited.capacityMinutes)
        assertEquals(confirmed.confirmedAt, limited.confirmedAt)
        assertNotEquals(limited.recordedAt, limited.confirmedAt)
        assertEquals(3L, limited.ageSeconds(d.x.platform.wall + 3_000))
        assertNull(limited.ageSeconds(d.x.platform.wall - 3_000))
    }

    @Test fun `economy approximate hidden notification and vault pressure prevent live delivery`() = runTest {
        for (mode in listOf("economy", "coarse", "hidden", "pressure")) {
            val d = Drive(TrackingFixture()); d.begin()
            backgroundScope.launch { d.collector.run() }
            when (mode) {
                "economy" -> d.x.platform.batteryLow = true
                "coarse" -> d.x.platform.permission = LocationPermission.APPROXIMATE
                "hidden" -> d.x.platform.notification = false
                "pressure" -> d.x.storagePressure = true
            }
            d.move(1); runCurrent()
            d.move(30); runCurrent()
            assertEquals(0, d.x.deliveries, mode)
            if (mode != "hidden") {
                d.idle(31); assertTrue(d.collector.tick()); runCurrent()
                assertEquals(1, d.x.deliveries, mode)
            }
        }
    }

    @Test fun `a slow live delivery never overlaps or blocks recording and driver stop`() = runTest {
        val x = TrackingFixture()
        val waiting = CompletableDeferred<Unit>()
        val d = Drive(x, TrackingCollector(x.tracking, x.f.source, x.gate, x.platform.port) { _, _ ->
            x.deliveries++; waiting.await()
        })
        d.begin()
        backgroundScope.launch { d.collector.run() }
        d.move(1); runCurrent()
        assertEquals(1, x.deliveries)
        repeat(4) { d.move(10); runCurrent() }
        assertEquals(4, d.view().pendingFixes)
        assertTrue(d.collector.tick()); runCurrent()
        assertEquals(1, x.deliveries)
        assertTrue(d.collector.stopByDriver())
        assertNull(x.platform.sink)
        assertEquals(2, d.view().batches.size, "the stop still seals all remaining fixes")
        waiting.complete(Unit)
    }

    @Test fun `an offline live batch respects retry after and catches up once the server accepts it`() = runTest {
        val x = TrackingFixture()
        var attempts = 0
        val offline = EnterpriseQueueService(x.f.source, x.f.queue, { _, operations ->
            attempts++
            if (attempts == 1) throw EnterpriseQueueDeliveryFailure(retryAfterMillis = 120_000)
            EnterpriseOperationDelivery(operations.map(x.server::answer))
        }, x.registry, x.f.clock, { 0 })
        val d = Drive(x, TrackingCollector(x.tracking, x.f.source, x.gate, x.platform.port) { account, partition ->
            offline.dispatch(account, partition)
        })
        d.begin()
        backgroundScope.launch { d.collector.run() }
        d.move(1); runCurrent()
        assertEquals(1, attempts)
        repeat(11) { i ->
            x.f.elapsed += 10_000
            d.move(10); runCurrent()
            if (i % 3 == 2) { assertTrue(d.collector.tick()); runCurrent() }
            assertEquals(1, attempts)
        }
        assertEquals(1, d.view().batches.size)
        assertEquals(11, d.view().pendingFixes)
        assertEquals(1, d.view().health!!.waiting)
        assertEquals(0, d.view().health!!.accepted)
        assertNull(d.view().health!!.confirmedAt)
        x.f.elapsed += 10_000
        d.move(10); runCurrent()
        assertTrue(d.collector.tick()); runCurrent()
        assertEquals(3, attempts, "one failure, one retry of the same envelope and one catch-up batch")
        assertEquals(listOf(1, 12), x.server.batches.map { it.fixes.size })
        assertEquals(0, d.view().pendingFixes)
    }

    @Test fun `recorded fixes are durable before they count, sealed after 60 s into one batch and stored once`() = runTest {
        val d = Drive(TrackingFixture()); d.begin()
        d.move(1); d.move(5); d.move(5); d.move(5)
        assertEquals(4, d.collector.drain())
        assertEquals(4, d.view().pendingFixes, "each eligible report is durable")
        assertTrue(d.view().batches.isEmpty())
        repeat(12) { d.move(5) }
        assertTrue(d.collector.tick())
        val view = d.view()
        assertEquals(1, view.batches.size); assertEquals(0, view.pendingFixes)
        val batch = TrackingBatchOperations.read(d.x.operation(view.batches.single().operationId))
        assertEquals(1L, batch.sequence)
        assertEquals(listOf(view.records.first().operationId), batch.dependsOn, "depends on the start that opened the period")
        assertEquals(16L, batch.fixes.size.toLong())
        assertEquals("boot-7", batch.bootId)
        assertEquals(1, d.x.deliveries)
        assertEquals(EnterpriseSyncStatus.ACCEPTED, d.view().batches.single().sync)
        assertEquals(1, d.x.server.batches.size)
        // A second tick has nothing due and sends nothing again.
        assertTrue(d.collector.tick()); assertEquals(1, d.x.server.batches.size)
        assertFalse(d.x.server.batches.single().toString().contains("-15.6"))
    }

    @Test fun `the stop seals what was recorded and nothing after it is recorded`() = runTest {
        val d = Drive(TrackingFixture()); d.begin()
        d.move(1); d.move(10); d.collector.drain()
        assertTrue(d.collector.stopByDriver())
        val stopped = d.view()
        assertEquals(TrackingSessionState.INTERRUPTED, stopped.state)
        assertEquals(1, stopped.batches.size); assertEquals(0, stopped.pendingFixes)
        val stopAt = stopped.since
        assertTrue(TrackingBatchOperations.read(d.x.operation(stopped.batches.single().operationId)).fixes.size == 2)
        // A late report of the released listener and a direct record after the stop store nothing.
        assertNull(d.x.platform.sink)
        assertEquals(TrackingObservationOutcome.IGNORED, d.x.tracking.record(d.x.account(), d.x.a.partition, d.session,
            TrackingObservation(-15.6, -56.0, 5f, 10f, 90f, false, d.x.platform.elapsed), false, d.x.platform.elapsed,
            Instant.ofEpochMilli(d.x.platform.wall), "boot-7"))
        assertEquals(0, d.view().pendingFixes)
        assertTrue(TrackingBatchOperations.read(d.x.operation(stopped.batches.single().operationId)).let { b ->
            b.fixes.all { !b.declared.occurredAt.plusMillis(it.offsetMillis).isAfter(stopAt) } })
    }

    @Test fun `a gap opens with its reason, seals what came before and no batch spans it`() = runTest {
        val d = Drive(TrackingFixture()); d.begin()
        d.move(1); d.move(10); d.collector.drain()
        d.idle(181); assertTrue(d.collector.tick())
        val gap = d.view().openGap!!
        assertEquals(TrackingGapReason.SIGNAL_LOST, gap.reason)
        assertEquals(1, d.view().batches.size, "the fixes before the gap left in their own batch")
        d.move(5, metres = 40.0); d.move(10); d.collector.drain()
        assertNull(d.view().openGap)
        d.x.platform.providerEnabled = false
        assertTrue(d.collector.tick())
        assertEquals(TrackingGapReason.PROVIDER_DISABLED, d.view().openGap!!.reason)
        assertEquals(2, d.view().batches.size)
        val batches = d.view().batches.map { TrackingBatchOperations.read(d.x.operation(it.operationId)) }
        assertEquals(listOf(1L, 2L), batches.map { it.sequence })
        val first = batches[0]; val second = batches[1]
        assertTrue(first.declared.occurredAt.plusMillis(first.fixes.last().offsetMillis) <= gap.start)
        assertTrue(second.declared.occurredAt > gap.start, "the next batch starts after the gap")
        // Mock reports only: counted, never recorded, and the gap says so.
        val m = Drive(TrackingFixture()); m.begin()
        m.move(1); m.collector.drain()
        repeat(4) { m.move(50, mock = true) }; m.collector.drain()
        assertEquals(1, m.view().pendingFixes)
        assertTrue(m.collector.tick())
        assertEquals(TrackingGapReason.MOCK_LOCATION, m.view().openGap!!.reason)
        assertEquals(4L, TrackingBatchOperations.read(m.x.operation(m.view().batches.single().operationId)).dropped.mock, "the mocks travel as counters")
    }

    @Test fun `after a process death the buffer survives, the interruption follows the last fix and the fixes are sealed`() = runTest {
        val x = TrackingFixture(); val d = Drive(x); d.begin()
        d.move(1); d.move(10); d.collector.drain()
        val lastFix = Instant.ofEpochMilli(x.platform.wall)
        // The process dies: no release, no seal. The next opening finds the session with no running collector.
        d.idle(600)
        assertEquals(1, x.tracking.recover(x.account(), x.a.partition, { false }, "boot-7"))
        val view = d.view()
        assertEquals(TrackingSessionState.INTERRUPTED, view.state); assertEquals(TrackingCause.PROCESS_STOPPED, view.cause)
        assertEquals(lastFix.plusMillis(1), view.since, "the gap starts just after the last recorded fix")
        assertEquals(0, view.pendingFixes); assertEquals(1, view.batches.size)
        val batch = TrackingBatchOperations.read(x.operation(view.batches.single().operationId))
        assertEquals(2, batch.fixes.size)
        // A resume on another boot records on that boot; the previous boot's fixes were all sealed first. The dead process's
        // listener is gone with it.
        x.platform.port.detach()
        x.tracking.start(x.account(), x.a, d.trip, x.device())
        x.gate.arm(x.a.partition, d.session); x.platform.boot = "boot-8"
        val again = x.collector()
        assertEquals(TrackingBeginResult.STARTED, again.begin(x.a.partition, d.session))
        x.platform.wall += 1000; x.platform.elapsed = 2_000; x.f.wall = x.platform.wall
        x.platform.sink!!(TrackingFixSample(-15.6, -56.0, 5f, 14f, 90f, x.platform.wall, x.platform.elapsed, false))
        again.drain()
        assertEquals(1, d.view().pendingFixes)
        assertTrue(again.stopByDriver())
        val second = TrackingBatchOperations.read(x.operation(d.view().batches.last().operationId))
        assertEquals("boot-8", second.bootId); assertEquals(2L, second.sequence)
        assertEquals(listOf(d.view().records.first { it.type == TrackingOperations.RESUME }.operationId), second.dependsOn)
    }

    @Test fun `the batch producer accepts only the buffer's oldest run and an oversized run is split under 8 KiB`() = runTest {
        val x = TrackingFixture(); val d = Drive(x); d.begin()
        val start = Instant.ofEpochMilli(x.platform.wall)
        // 200 coarse fixes far apart (no jump check in an approximate period) make a run above the 8 KiB bound.
        val pending = (0 until 200).map { i -> BufferedFix(start.plusSeconds(i * 120L + 1), 5_000L + i * 120_000L,
            if (i % 2 == 0) 899_999_999 else -899_999_999, if (i % 2 == 0) -1_799_999_999 else 1_799_999_999, 10_000, 100_000, 359, true) }
        // No fix was recorded yet, so the buffer does not exist: write one holding these fixes.
        x.store.updateBuffer(x.f.source.attempt(x.account(), x.a.partition), d.session) { current ->
            assertNull(current)
            SessionBuffer(d.session, d.trip, "boot-7", 1, pending, TrackingDropped(accuracy = 2), null, null, null, null, null, emptyList()) }
        assertEquals(2, x.tracking.seal(x.account(), x.a.partition, d.session, force = true))
        val batches = d.view().batches.map { x.operation(it.operationId) }
        assertTrue(batches.all { it.canonicalBytes.size <= 8192 })
        val facts = batches.map(TrackingBatchOperations::read)
        assertEquals(listOf(1L, 2L), facts.map { it.sequence })
        assertEquals(200, facts.sumOf { it.fixes.size })
        assertEquals(listOf(2L, 0L), facts.map { it.dropped.accuracy }, "the counters travel once")
        assertEquals(0, d.view().pendingFixes)
        // A batch built by hand that is not the oldest run (wrong sequence) is refused inside the protected write.
        x.store.updateBuffer(x.f.source.attempt(x.account(), x.a.partition), d.session) { b ->
            b!!.let { SessionBuffer(it.sessionId, it.tripId, it.bootId, it.nextSequence, pending.take(2), TrackingDropped(), null, null, null, null, null,
                emptyList(), batchOperationIds = it.batchOperationIds) } }
        val attempt = x.f.source.attempt(x.account(), x.a.partition)
        val envelope = TrackingEnvelope(com.anpfuel.domain.enterprise.sync.SyncBinding.of(x.a.partition.ownerAccount, x.a.partition.origin,
            x.a.partition.organizationId), x.a.membershipId, attempt.enrollment.enrollmentId, "7e000000-0000-4000-8000-000000009999",
            com.anpfuel.domain.enterprise.trip.TripDeclarations.at(pending.first().at.toEpochMilli(), x.zone))
        val wrong = TrackingBatchOperations.batch(envelope, d.session, d.trip, 9, "boot-7", pending.first().elapsedMillis,
            TrackingBatching.fixes(pending.take(2)), TrackingDropped(), listOf(d.view().records.first().operationId))
        assertThrows(Exception::class.java) { kotlinx.coroutines.runBlocking { x.delivery.save(x.a.partition, wrong) } }
        assertEquals(2, d.view().pendingFixes, "nothing left the buffer")
    }

    @Test fun `accepted fixes that are not recorded rewrite the buffer at most once a minute`() = runTest {
        val x = TrackingFixture(); val d = Drive(x); d.begin()
        d.move(1); d.collector.drain()
        val writes = x.bufferWrites
        // Parked: accepted every 5 s, recorded only at the 120-second heartbeat.
        repeat(11) { d.move(5, metres = 0.0, speed = 0f) }; d.collector.drain()
        assertTrue(x.bufferWrites - writes <= 1, "at most one anchor write in 55 s")
        repeat(14) { d.move(5, metres = 0.0, speed = 0f) }; d.collector.drain()
        assertEquals(2, d.view().pendingFixes, "the heartbeat recorded the second fix")
        d.idle(100); assertTrue(d.collector.tick())
        assertNull(d.view().openGap, "a running parked collector never opens a false gap")
    }
}
