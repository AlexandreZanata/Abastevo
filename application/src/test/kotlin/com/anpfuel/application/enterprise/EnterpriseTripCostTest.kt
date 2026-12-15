package com.anpfuel.application.enterprise

import com.anpfuel.application.enterprise.expense.*
import com.anpfuel.application.enterprise.fueling.*
import com.anpfuel.application.enterprise.queue.*
import com.anpfuel.application.enterprise.trip.*
import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.expense.ExpenseOperations
import com.anpfuel.domain.enterprise.fueling.*
import com.anpfuel.domain.enterprise.sync.*
import com.anpfuel.domain.enterprise.trip.TripCommand
import com.anpfuel.domain.enterprise.trip.TripOperationFact
import com.anpfuel.domain.enterprise.trip.TripOperations
import java.time.ZoneId
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

/** B-BR-EMP-633, B-BR-EMP-638. The local queue references a selected own trip, never an inferred overlap. */
class EnterpriseTripCostTest {
    private class Fixture {
        val x = TripFlowFixture()
        val batches = mutableListOf<List<String>>()
        val delivery = EnterpriseQueueService(x.source, x.queue, { _, operations ->
            batches += operations.map { it.type }
            EnterpriseOperationDelivery(operations.map { op ->
                if (op.type == TripOperations.START) x.server.answer(op)
                else OperationAcknowledgement.parse(("""{"schema_version":1,"operation_id":"${op.operationId}",""" +
                    """"payload_digest":"${op.payloadDigest}","result":"ACCEPTED","code":null,"entity_revision":1,""" +
                    """"received_at":"2026-11-15T16:00:00Z","review_item_id":null,"warnings":[]}""").toByteArray(), op)
            })
        }, EnterpriseQueueRegistry(*EnterpriseTripProducers.all(x.hints), EnterpriseFuelingProducer(), EnterpriseExpenseProducer()), x.clock, { 0 })
        private val zone = { ZoneId.of("America/Cuiaba") }
        val expenses = EnterpriseExpenseService(x.source, delivery::save, { emptyList() }, zone, { x.wall }, tripStore = x.store)
        val fuelings = EnterpriseFuelingService(x.source, delivery::save, { emptyList() }, zone, { x.wall }, tripStore = x.store)
        suspend fun start(): String {
            val operationId = x.service.start(x.source.account(), x.a, x.choice(), x.label, x.km("184500"))
            return (TripOperations.read(x.entries().getValue(operationId).operation) as TripOperationFact.Start).tripId
        }
        fun toll(trip: String?) = ExpenseForm("TOLL", "12,50", "12,50", ExpensePayer.EMPLOYEE, linkedTripId = trip)
        fun diesel(trip: String?) = FuelingForm(FuelProduct.DIESEL_S10, "50", "324,50", null, "6,490", FillLevel.FULL,
            Payer.COMPANY, PaymentMethod.FUEL_CARD, x.km("184532"), linkedTripId = trip)
    }

    @Test fun `two signed costs wait for the selected start then deliver once while the unlinked payload stays unchanged`() = runTest {
        val f = Fixture()
        val x = f.x
        val trip = f.start()
        val account = x.source.account()
        assertEquals(trip, f.expenses.tripOptions(account, x.a).single().tripId)
        assertEquals(trip, f.fuelings.tripOptions(account, x.a).single().tripId)
        assertTrue(f.expenses.tripOptions(account, x.b).isEmpty())
        assertTrue(f.expenses.tripOptions(account, x.a.copy(employeeId = x.b.employeeId)).isEmpty())
        x.later(2)
        val toll = f.expenses.record(account, x.a, x.choice(), f.toll(trip))
        val fuel = f.fuelings.record(account, x.a, x.choice(), f.diesel(trip))
        val ops = listOf(toll.operationId, fuel.operationId).map { x.entries().getValue(it).operation }
        for (op in ops) {
            assertTrue(op.dependsOn.isEmpty())
            assertTrue(op.payload.fields["trip_id"] === SyncJson.Null)
            assertEquals("trip", op.softReferences.single().type)
            assertEquals(trip, op.softReferences.single().id)
        }
        assertEquals(trip, ExpenseOperations.read(ops[0]).linkedTripId)
        assertEquals(trip, FuelingOperations.read(ops[1]).linkedTripId)
        repeat(3) { f.delivery.dispatch(x.a.partition) }
        assertEquals(2, f.batches.size)
        assertEquals(listOf(TripOperations.START), f.batches.first())
        assertEquals(setOf(ExpenseOperations.SUBMIT, FuelingOperations.TYPE), f.batches.last().toSet())
        val alone = f.expenses.record(account, x.a, x.choice(), f.toll(null))
        assertTrue(x.entries().getValue(alone.operationId).operation.softReferences.isEmpty())
    }

    @Test fun `a trip cancelled after selection but before the protected write cannot receive either cost`() = runTest {
        for (fueling in listOf(false, true)) {
            val f = Fixture()
            val x = f.x
            val trip = f.start()
            val account = x.source.account()
            val closeFirst: suspend (EnterprisePartition, EnterpriseOperation) -> Boolean = { partition, operation ->
                x.later(5)
                x.service.lifecycle(account, partition, trip, TripCommand.CANCEL, "Veículo trocado")
                f.delivery.save(partition, operation)
            }
            val zone = { ZoneId.of("America/Cuiaba") }
            val refused = runCatching {
                if (fueling) EnterpriseFuelingService(x.source, closeFirst, { emptyList() }, zone, { x.wall }, tripStore = x.store)
                    .record(account, x.a, x.choice(), f.diesel(trip))
                else EnterpriseExpenseService(x.source, closeFirst, { emptyList() }, zone, { x.wall }, tripStore = x.store)
                    .record(account, x.a, x.choice(), f.toll(trip))
            }
            assertTrue(refused.exceptionOrNull() is EnterprisePersistenceUnavailable)
            assertEquals(listOf(TripOperations.START, TripOperations.CANCEL), x.entries().values.map { it.operation.type })
        }
    }

    @Test fun `a toll remembered after the trip ended names that trip and the list keeps only the last finished ones`() = runTest {
        val f = Fixture()
        val x = f.x
        val account = x.source.account()
        val ended = mutableListOf<String>()
        repeat(FINISHED_COST_TRIPS + 1) {
            ended += f.start()
            x.later(5)
            x.service.finish(account, x.a.partition, ended.last(), x.km("184600"))
            x.later(5)
        }
        val open = f.start()
        val options = f.expenses.tripOptions(account, x.a)
        assertEquals(listOf(open) + ended.drop(1).reversed(), options.map { it.tripId })
        assertNull(options.first().finishedAt)
        assertTrue(options.drop(1).all { requireNotNull(it.finishedAt).isAfter(it.startedAt) })
        val toll = f.expenses.record(account, x.a, x.choice(), f.toll(ended.last()))
        val fuel = f.fuelings.record(account, x.a, x.choice(), f.diesel(ended.last()))
        for (saved in listOf(toll.operationId, fuel.operationId)) {
            val operation = x.entries().getValue(saved).operation
            assertEquals(ended.last(), operation.softReferences.single().id)
            assertTrue(operation.dependsOn.isEmpty())
        }
        // The oldest finished trip is no longer offered, so a previous choice of it is refused.
        assertTrue(runCatching { f.expenses.record(account, x.a, x.choice(), f.toll(ended.first())) }.exceptionOrNull() is TripCostUnavailable)
    }

    @Test fun `switching company clears the choice and a held start blocks a previous selection`() = runTest {
        val f = Fixture()
        val x = f.x
        val trip = f.start()
        val flow = ExpenseFlow(x.source, f.expenses, x.fence) { _, _ -> error("Offline capture cannot send") }
        flow.open(x.a, x.fence.epoch)
        val old = flow.state.value
        assertEquals(trip, old.tripOptions.single().tripId)
        flow.open(x.b, x.fence.epoch)
        assertTrue(flow.state.value.tripOptions.isEmpty())
        flow.record(x.choice(), f.toll(trip), null, requireNotNull(old.epoch), old.generation)
        assertTrue(x.entries(x.b.partition).isEmpty())
        flow.open(x.a, x.fence.epoch)
        x.server.busy(x.choice().assetId)
        f.delivery.dispatch(x.a.partition)
        flow.record(x.choice(), f.toll(trip), null, x.fence.epoch, flow.state.value.generation)
        assertTrue(flow.state.value.tripUnavailable)
        assertTrue(flow.state.value.tripOptions.isEmpty())
        assertNull(flow.state.value.lastSaved)
        assertEquals(1, x.entries().size)
        flow.close()
    }

    @Test fun `a stale trip or a different vehicle or organization never creates a linked cost`() = runTest {
        val f = Fixture()
        val x = f.x
        val trip = f.start()
        val account = x.source.account()
        suspend fun assertUnavailable(work: suspend () -> Unit) {
            val before = x.entries().size
            assertTrue(runCatching { work() }.exceptionOrNull() is TripCostUnavailable)
            assertEquals(before, x.entries().size)
        }
        assertUnavailable { f.fuelings.record(account, x.a, x.choice(71), f.diesel(trip)) }
        assertUnavailable { f.expenses.record(account, x.b, x.choice(org = x.b), f.toll(trip)) }
        assertTrue(x.entries(x.b.partition).isEmpty())
        x.later(5)
        x.service.lifecycle(account, x.a.partition, trip, TripCommand.CANCEL, "Veículo trocado")
        assertTrue(f.fuelings.tripOptions(account, x.a).isEmpty())
        assertUnavailable { f.expenses.record(account, x.a, x.choice(), f.toll(trip)) }
        assertUnavailable { f.fuelings.record(account, x.a, x.choice(), f.diesel(trip)) }
    }
}
