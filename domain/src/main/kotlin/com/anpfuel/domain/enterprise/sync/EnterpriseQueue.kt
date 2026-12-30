package com.anpfuel.domain.enterprise.sync

import com.anpfuel.domain.enterprise.EnterpriseDeviceClock
import com.anpfuel.domain.enterprise.EnterpriseTime

/** Protected retry metadata is separate from the immutable intent and final receipt. */
class QueueRetryState(val attempts: Long = 0, val clock: EnterpriseDeviceClock? = null, val delayMillis: Long = 0) {
    init { require(attempts >= 0 && delayMillis >= 0 && (clock != null || delayMillis == 0L)) }
    fun isDue(now: EnterpriseDeviceClock): Boolean {
        val captured = clock ?: return true
        if (now.boot != captured.boot || now.elapsedMillis < captured.elapsedMillis) return false
        return now.elapsedMillis - captured.elapsedMillis >= delayMillis
    }
    /** Structural equality for compare-and-set; it grants no authority. */
    fun sameAs(other: QueueRetryState): Boolean = attempts == other.attempts && clock == other.clock && delayMillis == other.delayMillis
    val initial: Boolean get() = attempts == 0L && clock == null && delayMillis == 0L
    override fun toString(): String = "QueueRetryState(redacted)"
}

/**
 * The original final acknowledgement stays immutable. A review resolution is a
 * separate terminal fact that only an exact unresolved REVIEW receipt can carry.
 */
class EnterpriseQueueEntry(val operation: EnterpriseOperation, val retry: QueueRetryState = QueueRetryState(),
    val acknowledgement: OperationAcknowledgement? = null, val dismissedRejected: Boolean = false,
    val resolution: ReviewResolution? = null, val reviewRetry: QueueRetryState = QueueRetryState()) {
    init {
        require(acknowledgement == null || acknowledgement.matches(operation) && acknowledgement.isFinal)
        if (resolution != null) {
            val receipt = requireNotNull(acknowledgement)
            val decided = resolution.snapshot()
            require(receipt.result == SyncResult.ACCEPTED_FOR_REVIEW && decided.operationId == operation.operationId &&
                decided.payloadDigest == operation.payloadDigest && decided.reviewItemId == receipt.reviewItemId)
            require(!EnterpriseTime.parseInstant(decided.resolvedAt).isBefore(requireNotNull(receipt.receivedAt)))
        }
        // Review retry metadata exists only while an original REVIEW is unresolved.
        require(reviewRetry.initial || acknowledgement?.result == SyncResult.ACCEPTED_FOR_REVIEW && resolution == null)
        require(!dismissedRejected || refusedOutcome)
    }
    /** Only a refused effective outcome can be hidden; an unresolved REVIEW never can. */
    val refusedOutcome: Boolean get() = acknowledgement?.result == SyncResult.REJECTED ||
        acknowledgement?.result == SyncResult.ACCEPTED_FOR_REVIEW && resolution?.snapshot()?.outcome == ReviewResolution.REFUSED
    /** Retained final REVIEW work that still needs the author's next result lookup. */
    val unresolvedReview: Boolean get() = acknowledgement?.result == SyncResult.ACCEPTED_FOR_REVIEW && resolution == null
    override fun toString(): String = "EnterpriseQueueEntry(redacted)"
}

class EnterpriseQueueStats(val queuedCount: Int, val queuedBytes: Long, val legacyCount: Int,
    val totalEntries: Int, val totalBytes: Long) {
    init { require(queuedCount >= 0 && queuedBytes >= 0 && legacyCount >= 0 && totalEntries >= 0 && totalBytes >= 0) }
    val pressure: Boolean get() = underPressure(totalEntries, totalBytes)
    override fun toString(): String = "EnterpriseQueueStats(redacted)"

    companion object {
        fun underPressure(totalEntries: Int, totalBytes: Long): Boolean =
            totalEntries >= 8000 || totalBytes >= (32L * 1024 * 1024 * 4 + 4) / 5
    }
}

class QueueRetryPolicy(val baseMillis: Long = 30_000, val capMillis: Long = 21_600_000) {
    init { require(baseMillis > 0 && capMillis >= baseMillis) }
    fun delayMillis(failureCount: Long, entropy: (Long) -> Long, retryAfterMillis: Long? = null): Long {
        require(failureCount > 0 && (retryAfterMillis == null || retryAfterMillis >= 0))
        var calculated = baseMillis
        var remaining = failureCount - 1
        while (remaining > 0 && calculated < capMillis) {
            calculated = if (calculated > capMillis / 2) capMillis else calculated * 2
            remaining--
        }
        val half = calculated / 2
        val floor = retryAfterMillis ?: 0L
        val bound = if (floor > half) baseMillis / 2 + 1 else calculated - half + 1
        val sample = entropy(bound)
        require(sample in 0 until bound)
        // A shared Retry-After is still a floor, never a common wake-up time for all drivers.
        val start = maxOf(floor, half)
        return if (start > Long.MAX_VALUE - sample) Long.MAX_VALUE else start + sample
    }
    fun nextAttempts(attempts: Long): Long {
        require(attempts >= 0)
        return if (attempts == Long.MAX_VALUE) attempts else attempts + 1
    }
}

class QueueOrder internal constructor(ordered: List<EnterpriseOperation>, blocked: Set<String>) {
    private val values = ordered.toList()
    private val blockedValues = blocked.toSet()
    val ordered: List<EnterpriseOperation> get() = values.toList()
    /** Includes operations whose local ancestor is part of an unorderable cycle. */
    val cycleBlocked: Set<String> get() = blockedValues.toSet()
}

object EnterpriseQueueOrdering {
    fun order(operations: List<EnterpriseOperation>): QueueOrder = order(operations, emptyMap())

    /**
     * [localParents] adds same-queue ordering parents (EDR-352: [localReferences]) to the declared dependencies; an
     * operation in, or below, a cycle through either kind of parent is [QueueOrder.cycleBlocked].
     */
    fun order(operations: List<EnterpriseOperation>, localParents: Map<String, Set<String>>): QueueOrder {
        require(operations.size <= 10000)
        val byId = linkedMapOf<String, EnterpriseOperation>()
        for (operation in operations) require(byId.put(operation.operationId, operation) == null)
        val degree = linkedMapOf<String, Int>()
        val children = mutableMapOf<String, MutableList<String>>()
        for (operation in operations) {
            val parents = (operation.dependsOn + localParents[operation.operationId].orEmpty())
                .filter { it in byId && it != operation.operationId }.distinct()
            degree[operation.operationId] = parents.size
            for (parent in parents) children.getOrPut(parent) { mutableListOf() }.add(operation.operationId)
        }
        val ready = java.util.ArrayDeque(degree.filterValues { it == 0 }.keys)
        val ordered = mutableListOf<EnterpriseOperation>()
        while (ready.isNotEmpty()) {
            val id = ready.removeFirst()
            ordered.add(byId.getValue(id))
            for (child in children[id].orEmpty()) {
                val remaining = degree.getValue(child) - 1
                degree[child] = remaining
                if (remaining == 0) ready.add(child)
            }
        }
        return QueueOrder(ordered, degree.filterValues { it != 0 }.keys)
    }

    /**
     * EDR-352 (B-BR-EMP-541): a soft reference names an entity, not an operation, and the server holds a reference to a
     * target it has not stored yet `ORPHAN_REFERENCE` (BR-OFFL-007). Every other unacknowledged operation of the same
     * queue whose entity (type and identifier) one of an operation's soft references names is therefore a local parent
     * that must be finally acknowledged before that operation is sent. Operations without such parents are absent.
     */
    fun localReferences(operations: List<EnterpriseOperation>): Map<String, Set<String>> {
        require(operations.size <= 10000)
        val byEntity = mutableMapOf<Pair<String, String>, MutableList<String>>()
        for (operation in operations) {
            val entity = operation.entity.reference
            byEntity.getOrPut(entity.type to entity.id) { mutableListOf() }.add(operation.operationId)
        }
        val parents = linkedMapOf<String, Set<String>>()
        for (operation in operations) {
            val named = operation.softReferences.flatMap { byEntity[it.type to it.id].orEmpty() }
                .filter { it != operation.operationId }.toCollection(linkedSetOf())
            if (named.isNotEmpty()) parents[operation.operationId] = named
        }
        return parents
    }
}
