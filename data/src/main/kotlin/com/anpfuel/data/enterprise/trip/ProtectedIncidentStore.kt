package com.anpfuel.data.enterprise.trip

import com.anpfuel.application.enterprise.queue.EnterpriseQueueAttempt
import com.anpfuel.application.enterprise.trip.EnterpriseIncidentStore
import com.anpfuel.data.enterprise.ProtectedEnterprisePersistence
import com.anpfuel.data.enterprise.VaultKind
import com.anpfuel.data.enterprise.VaultQueueChange
import com.anpfuel.data.enterprise.protectedqueue.ProtectedQueueCodec
import com.anpfuel.domain.enterprise.maintenance.incident.IncidentOperations
import com.anpfuel.domain.enterprise.sync.EnterpriseQueueEntry

/** One protected queue snapshot. Descriptions and locations stay out of trip indexes and plaintext files. */
class ProtectedIncidentStore(private val persistence: ProtectedEnterprisePersistence) : EnterpriseIncidentStore {
    override suspend fun read(attempt: EnterpriseQueueAttempt): List<EnterpriseQueueEntry> = persistence.queueAccess(attempt) { snapshot ->
        VaultQueueChange(snapshot.entries.values.filter { it.kind == VaultKind.QUEUE }
            .map { ProtectedQueueCodec.decode(it.bytes, snapshot, it.id) }
            .filter { it.operation.type == IncidentOperations.TYPE })
    }
    override fun toString(): String = "ProtectedIncidentStore(redacted)"
}
