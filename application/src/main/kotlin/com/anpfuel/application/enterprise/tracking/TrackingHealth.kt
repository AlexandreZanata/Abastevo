package com.anpfuel.application.enterprise.tracking

import com.anpfuel.domain.enterprise.sync.EnterpriseQueueEntry
import com.anpfuel.domain.enterprise.sync.SyncResult
import com.anpfuel.domain.enterprise.tracking.SessionBuffer
import com.anpfuel.domain.enterprise.tracking.TrackingBatchOperations
import com.anpfuel.domain.enterprise.tracking.TrackingDropped
import com.anpfuel.domain.enterprise.tracking.TrackingSamplingPolicy
import java.time.Instant

/** Driver-visible metadata only. An accepted receipt confirms a batch, never a map position. */
class TrackingHealth private constructor(
    val recordedAt: Instant?,
    val accuracyMetres: Int?,
    val dropped: TrackingDropped,
    val pending: Int,
    val overflow: Long,
    val storagePressure: Boolean,
    val economy: Boolean,
    val accepted: Int,
    val waiting: Int,
    val refused: Int,
    val confirmedAt: Instant?,
    val receivedAt: Instant?,
) {
    val capacity: Int get() = TrackingSamplingPolicy.MAX_PENDING
    // Conservative estimate at the fastest supported cadence, independent of compression.
    val capacityMinutes: Int get() = ((capacity - pending) * TrackingSamplingPolicy.ROUTINE_MILLIS / 60_000).toInt()

    fun ageSeconds(nowMillis: Long): Long? = recordedAt?.let {
        (nowMillis - it.toEpochMilli()).takeIf { age -> age >= 0 }?.div(1_000)
    }

    override fun toString(): String = "TrackingHealth(redacted)"

    companion object {
        internal fun of(buffer: SessionBuffer, entries: Map<String, EnterpriseQueueEntry>, storagePressure: Boolean,
            economy: Boolean = false): TrackingHealth {
            var accepted = 0
            var waiting = 0
            var refused = 0
            var latest: EnterpriseQueueEntry? = null
            // The buffer lists immutable operations in sequence order, including offline resends.
            for (id in buffer.batchOperationIds) {
                val entry = entries[id] ?: continue
                when (entry.acknowledgement?.result) {
                    SyncResult.ACCEPTED -> { accepted++; latest = entry }
                    SyncResult.REJECTED, SyncResult.ACCEPTED_FOR_REVIEW -> refused++
                    SyncResult.RETRY, null -> waiting++
                }
            }
            val confirmed = latest?.let { TrackingBatchOperations.read(it.operation) }
            return TrackingHealth(buffer.lastRecorded?.at, buffer.lastRecorded?.accuracyMetres, buffer.dropped,
                buffer.pending.size, buffer.overflow, storagePressure, economy, accepted, waiting, refused,
                confirmed?.declared?.occurredAt?.plusMillis(confirmed.fixes.last().offsetMillis), latest?.acknowledgement?.receivedAt)
        }
    }
}
