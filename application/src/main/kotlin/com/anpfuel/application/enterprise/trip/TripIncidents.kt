package com.anpfuel.application.enterprise.trip

import com.anpfuel.application.enterprise.queue.EnterpriseQueueAttempt
import com.anpfuel.application.enterprise.queue.EnterpriseQueueProducer
import com.anpfuel.application.enterprise.queue.EnterpriseQueueProducerDescriptor
import com.anpfuel.application.enterprise.queue.EnterpriseQueueTransaction
import com.anpfuel.domain.enterprise.maintenance.incident.IncidentOperations
import com.anpfuel.domain.enterprise.sync.EnterpriseOperation
import com.anpfuel.domain.enterprise.sync.EnterpriseQueueEntry
import com.anpfuel.domain.enterprise.sync.OperationAcknowledgement
import com.anpfuel.domain.enterprise.trip.TripLocalException
import com.anpfuel.domain.enterprise.trip.TripLocalFailure

fun interface EnterpriseIncidentStore {
    suspend fun read(attempt: EnterpriseQueueAttempt): List<EnterpriseQueueEntry>
}

/** B-BR-EMP-370/371. A whole-request denial must never delay another record. */
class EnterpriseIncidentProducer : EnterpriseQueueProducer {
    override fun descriptor() = EnterpriseQueueProducerDescriptor(IncidentOperations.TYPE, alone = true)

    override fun save(tx: EnterpriseQueueTransaction, attempt: EnterpriseQueueAttempt, operation: EnterpriseOperation) {
        val fact = IncidentOperations.read(operation)
        val trip = bookOf(tx, attempt).trip(requireNotNull(fact.tripId)) ?: throw TripLocalException(TripLocalFailure.UNKNOWN_TRIP)
        require(trip.assetId == fact.assetId && operation.dependsOn.isEmpty())
        if (!trip.open) throw TripLocalException(TripLocalFailure.TRIP_NOT_OPEN)
        if (fact.declared.occurredAt < trip.startedAt) throw TripLocalException(TripLocalFailure.BEFORE_START)
    }

    // The queue entry is both the report and its receipt. No mutable shadow record exists.
    override fun acknowledge(tx: EnterpriseQueueTransaction, attempt: EnterpriseQueueAttempt, operation: EnterpriseOperation,
        ack: OperationAcknowledgement) = Unit
}
