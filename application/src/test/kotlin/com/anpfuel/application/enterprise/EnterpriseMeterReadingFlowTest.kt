package com.anpfuel.application.enterprise

import com.anpfuel.application.enterprise.fleet.*
import com.anpfuel.application.enterprise.queue.*
import com.anpfuel.domain.enterprise.*
import com.anpfuel.domain.enterprise.fleet.*
import com.anpfuel.domain.enterprise.meter.*
import com.anpfuel.domain.enterprise.sync.*
import java.time.Instant
import java.time.ZoneId
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

private fun rid(n: Int) = "7f000000-0000-4000-8000-" + n.toString().padStart(12, '0')

/** B-BR-EMP-643 (JRN-07): a reading taken apart from a trip, through the real queue service and producer. */
class EnterpriseMeterReadingFlowTest {
    private class Fixture {
        val trips = TripFlowFixture()
        val delivered = mutableListOf<String>()
        var reject = false
        var failSave = false
        val queue = EnterpriseQueueService(trips.source, trips.queue, { _, operations ->
            EnterpriseOperationDelivery(operations.map { op ->
                delivered += op.operationId
                OperationAcknowledgement.parse(("""{"schema_version":1,"operation_id":"${op.operationId}","payload_digest":"${op.payloadDigest}",""" +
                    """"result":"${if (reject) "REJECTED" else "ACCEPTED"}","code":${if (reject) "\"FORBIDDEN\"" else "null"},"entity_revision":${if (reject) "null" else "1"},""" +
                    """"received_at":"2026-11-15T18:00:00Z","review_item_id":null,"warnings":[]}""").toByteArray(), op)
            })
        }, EnterpriseQueueRegistry(EnterpriseMeterReadingProducer()), trips.clock, { 0 })
        private var ids = 300
        val service = EnterpriseMeterReadingService(trips.source,
            { partition, operation -> if (failSave) throw EnterprisePersistenceUnavailable() else queue.save(partition, operation) },
            { attempt -> attempt.assertCurrent(); trips.disk.of(attempt.partition).entries.values.filter { it.operation.type == MeterReadingOperations.RECORD } },
            { ZoneId.of("America/Cuiaba") }, { trips.wall }, { rid(ids++) })
        val flow = MeterReadingFlow(trips.source, service, trips.fence) { account, partition -> queue.dispatch(account, partition) }
        val meters = listOf(ReferenceMeter(rid(80), ReferenceMeterKind.ODOMETER, 1_000_000_000L, rid(81), Instant.EPOCH),
            ReferenceMeter(rid(82), ReferenceMeterKind.HOUR_METER, null, rid(83), Instant.EPOCH))
        fun choice(org: EnterpriseContextSummary = trips.a) = EnterpriseAssetChoice(org.partition.organizationId, rid(70), 3, AssetKind.VEHICLE,
            UsageBasis.DISTANCE, meters, Instant.parse("2026-11-15T11:00:00Z"), false)
        suspend fun record(raw: String, meter: String = rid(80), choice: EnterpriseAssetChoice = choice()) =
            flow.record(choice, meter, raw, 0, flow.state.value.generation)
        val state get() = flow.state.value
    }

    @Test fun `a reading is kept offline with its own time and accepted only by its receipt`() = runTest {
        val x = Fixture()
        x.flow.open(x.trips.a, 0)
        assertTrue(x.state.loaded && x.state.readings.isEmpty())
        x.record("123456,7")
        val saved = x.state.readings.single()
        assertEquals(saved.fact.operationId, x.state.lastSaved)
        assertEquals(EnterpriseSyncStatus.SAVED_ON_DEVICE, saved.sync)
        assertEquals(123_456_700L, saved.fact.value.units)
        assertEquals(Instant.ofEpochMilli(x.trips.wall), saved.fact.declared.occurredAt)
        assertTrue(x.delivered.isEmpty())
        x.flow.sendNow(0, x.state.generation)
        assertEquals(EnterpriseSyncStatus.ACCEPTED, x.state.readings.single().sync)
        assertEquals(listOf(saved.fact.operationId), x.delivered)
        x.flow.sendNow(0, x.state.generation)
        assertEquals(1, x.delivered.size)
    }

    @Test fun `a wrong value, an unknown meter or a failed write saves nothing and says so`() = runTest {
        val x = Fixture()
        x.flow.open(x.trips.a, 0)
        for ((raw, meter) in listOf("" to rid(80), "12.345,6" to rid(80), "1000000" to rid(80), "10,123" to rid(82), "10" to rid(99))) {
            x.record(raw, meter)
            assertTrue(x.state.invalid && x.state.lastSaved == null, raw)
        }
        x.failSave = true
        x.record("10")
        assertTrue(x.state.saveFailed && !x.state.invalid && x.state.loaded)
        assertTrue(x.trips.disk.of(x.trips.a.partition).entries.isEmpty())
    }

    @Test fun `a reading never crosses organizations and follows the session lease`() = runTest {
        val x = Fixture()
        x.flow.open(x.trips.a, 0)
        x.record("10", choice = x.choice(x.trips.b))
        assertEquals(EnterpriseAccessError.STALE, x.state.error)
        assertTrue(x.trips.disk.of(x.trips.a.partition).entries.isEmpty() && x.trips.disk.of(x.trips.b.partition).entries.isEmpty())
        x.flow.open(x.trips.a, 0)
        x.record("10")
        x.flow.open(x.trips.b, 0)
        assertTrue(x.state.loaded && x.state.readings.isEmpty())
        val old = x.state.generation
        x.flow.withdraw()
        x.flow.record(x.choice(x.trips.b), rid(80), "11", 0, old)
        assertTrue(x.trips.disk.of(x.trips.b.partition).entries.isEmpty())
    }

    @Test fun `a suspended company accepts no new reading from this screen`() = runTest {
        val x = Fixture()
        val suspended = x.trips.a.copy(status = EnterpriseOrganizationStatus(EnterpriseOrganizationState.SUSPENDED, EnterpriseSuspensionReason.entries.first(), Instant.EPOCH))
        x.flow.open(suspended, 0)
        x.record("10")
        assertTrue(x.trips.disk.of(x.trips.a.partition).entries.isEmpty())
    }

    @Test fun `a value lower than the last one of the same meter is only a hint`() = runTest {
        val x = Fixture()
        x.flow.open(x.trips.a, 0)
        x.record("100")
        fun below(raw: String, meter: ReferenceMeter = x.meters[0]) =
            MeterReadingHints.belowLast(x.state.readings, meter.id, meter.segmentId, MeterKind.parse(meter.kind.name), raw)
        assertTrue(below("99,9"))
        assertFalse(below("100") || below("abc") || below("5", x.meters[1]))
        x.reject = true
        x.flow.sendNow(0, x.state.generation)
        assertEquals("FORBIDDEN", x.state.readings.single().code)
        assertFalse(below("99,9"))
    }
}
