package com.anpfuel.application.enterprise

import com.anpfuel.application.enterprise.queue.*
import com.anpfuel.application.enterprise.trip.*
import com.anpfuel.domain.enterprise.maintenance.incident.*
import com.anpfuel.domain.enterprise.sync.*
import com.anpfuel.domain.enterprise.trip.*
import java.time.ZoneId
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

/** BUC-EMP-186. The trip owns no second copy of the text or acknowledgement. */
class EnterpriseTripIncidentTest {
    private val draft = IncidentReport.draft("DAMAGE", null, "Risco superficial na porta", "Porta direita", false)
    private class Fixture {
        val x = TripFlowFixture()
        val batches = mutableListOf<List<String>>()
        private val queue = EnterpriseQueueService(x.source, x.queue, { _, ops ->
            batches += ops.map { it.type }
            EnterpriseOperationDelivery(ops.map { op ->
                if (op.type == TripOperations.START) x.server.answer(op)
                else OperationAcknowledgement.parse(("""{"schema_version":1,"operation_id":"${op.operationId}",""" +
                    """"payload_digest":"${op.payloadDigest}","result":"ACCEPTED","code":null,"entity_revision":1,""" +
                    """"received_at":"2026-11-15T16:00:00Z","review_item_id":null,"warnings":[]}""").toByteArray(), op)
            })
        }, EnterpriseQueueRegistry(*EnterpriseTripProducers.all(x.hints), EnterpriseIncidentProducer()), x.clock, { 0 })
        var unreadable = false
        private val reports = EnterpriseIncidentStore { attempt ->
            if (unreadable) throw EnterprisePersistenceUnavailable()
            x.entries(attempt.partition).values.filter { it.operation.type == IncidentOperations.TYPE }
        }
        val service = EnterpriseTripService(x.source, queue::save, x.store, x.hints, x.clock, { ZoneId.of("America/Cuiaba") },
            { x.wall }, incidentStore = reports)
        fun flow() = TripFlow(x.source, service, x.fence) { account, partition -> queue.dispatch(account, partition) }
        suspend fun start(): String {
            x.service.start(x.source.account(), x.a, x.choice(), x.label, x.km("184500"))
            return x.service.trips(x.source.account(), x.a.partition).single().trip.tripId
        }
    }

    @Test fun `offline damage reopens under one owner and delivers once after its trip`() = runTest {
        val f = Fixture()
        val x = f.x
        val id = f.start()
        x.later(1)
        val flow = f.flow()
        flow.open(x.a, x.fence.epoch)
        flow.reportIncident(id, draft, x.fence.epoch, flow.state.value.generation)
        val saved = requireNotNull(flow.state.value.lastSaved)
        flow.close()
        assertTrue(f.batches.isEmpty())
        val reopened = f.flow()
        reopened.open(x.b, x.fence.epoch)
        assertTrue(reopened.state.value.incidents!!.isEmpty())
        reopened.open(x.a, x.fence.epoch)
        val item = reopened.state.value.incidents!!.single()
        assertEquals(saved, item.fact.operationId)
        assertEquals(id, item.fact.tripId)
        assertEquals(x.choice().assetId, item.fact.assetId)
        assertEquals(EnterpriseSyncStatus.SAVED_ON_DEVICE, item.sync)
        assertTrue(reopened.state.value.trips.single().events.isEmpty())
        repeat(3) { reopened.sendNow(x.fence.epoch, reopened.state.value.generation) }
        assertEquals(listOf(listOf(TripOperations.START), listOf(IncidentOperations.TYPE)), f.batches)
        assertEquals(EnterpriseSyncStatus.ACCEPTED, reopened.state.value.incidents!!.single().sync)
        assertEquals(2, x.entries().size)
        f.unreadable = true
        reopened.reload(x.fence.epoch, reopened.state.value.generation)
        assertNull(reopened.state.value.incidents)
        assertTrue(reopened.state.value.trips.isNotEmpty())
        reopened.close()
    }

    @Test fun `foreign driver stale screen failed write and closed trip cannot create a report`() = runTest {
        val f = Fixture()
        val x = f.x
        val id = f.start()
        val flow = f.flow()
        flow.open(x.a, x.fence.epoch)
        val generation = flow.state.value.generation
        flow.open(x.b, x.fence.epoch)
        flow.reportIncident(id, draft, x.fence.epoch, generation)
        assertTrue(x.entries(x.b.partition).isEmpty())
        flow.open(x.a.copy(employeeId = x.b.employeeId), x.fence.epoch)
        flow.reportIncident(id, draft, x.fence.epoch, flow.state.value.generation)
        assertEquals(EnterpriseAccessError.STALE, flow.state.value.error)
        flow.open(x.a, x.fence.epoch)
        x.failSave = true
        flow.reportIncident(id, draft, x.fence.epoch, flow.state.value.generation)
        assertTrue(flow.state.value.saveFailed)
        assertEquals(1, x.entries().size)
        x.failSave = false
        x.later(2)
        x.service.finish(x.source.account(), x.a.partition, id, x.km("184600"))
        flow.reportIncident(id, draft, x.fence.epoch, flow.state.value.generation)
        assertEquals(TripLocalFailure.TRIP_NOT_OPEN, flow.state.value.refusal)
        assertEquals(2, x.entries().size)
        flow.close()
    }
}
