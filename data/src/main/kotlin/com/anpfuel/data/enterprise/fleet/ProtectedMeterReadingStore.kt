package com.anpfuel.data.enterprise.fleet

import com.anpfuel.application.enterprise.fleet.EnterpriseMeterReadingStore
import com.anpfuel.application.enterprise.queue.EnterpriseQueueAttempt
import com.anpfuel.data.enterprise.ProtectedEnterprisePersistence
import com.anpfuel.data.enterprise.VaultKind
import com.anpfuel.data.enterprise.VaultQueueChange
import com.anpfuel.data.enterprise.protectedqueue.ProtectedQueueCodec
import com.anpfuel.domain.enterprise.meter.MeterReadingOperations
import com.anpfuel.domain.enterprise.sync.EnterpriseQueueEntry

/** The partition's retained `meter.reading.record` entries (EDR-405); the operation is the whole record, as for expenses. */
class ProtectedMeterReadingStore(private val persistence: ProtectedEnterprisePersistence) : EnterpriseMeterReadingStore {
    override suspend fun read(attempt: EnterpriseQueueAttempt): List<EnterpriseQueueEntry> = persistence.queueAccess(attempt) { snapshot ->
        // Every entry is decoded: an unreadable one is unavailable, never skipped (it could be a reading).
        VaultQueueChange(snapshot.entries.values.filter { it.kind == VaultKind.QUEUE }
            .map { ProtectedQueueCodec.decode(it.bytes, snapshot, it.id) }
            .filter { it.operation.type == MeterReadingOperations.RECORD })
    }
    override fun toString(): String = "ProtectedMeterReadingStore(redacted)"
}
