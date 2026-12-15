package com.anpfuel.application.enterprise.fleet

import com.anpfuel.application.enterprise.*
import com.anpfuel.application.enterprise.queue.EnterpriseQueueAccountLease
import com.anpfuel.application.enterprise.queue.EnterpriseQueueAttempt
import com.anpfuel.application.enterprise.queue.EnterpriseQueueProducer
import com.anpfuel.application.enterprise.queue.EnterpriseQueueProducerDescriptor
import com.anpfuel.application.enterprise.queue.EnterpriseQueueSource
import com.anpfuel.application.enterprise.queue.EnterpriseQueueTransaction
import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.fleet.EnterpriseAssetChoice
import com.anpfuel.domain.enterprise.meter.MeterDomainException
import com.anpfuel.domain.enterprise.meter.MeterKind
import com.anpfuel.domain.enterprise.meter.MeterReadingEnvelope
import com.anpfuel.domain.enterprise.meter.MeterReadingOperations
import com.anpfuel.domain.enterprise.meter.MeterReadingPresentation
import com.anpfuel.domain.enterprise.meter.MeterReadingView
import com.anpfuel.domain.enterprise.meter.MeterValues
import com.anpfuel.domain.enterprise.sync.EnterpriseOperation
import com.anpfuel.domain.enterprise.sync.EnterpriseQueueEntry
import com.anpfuel.domain.enterprise.sync.OperationAcknowledgement
import com.anpfuel.domain.enterprise.sync.SyncBinding
import com.anpfuel.domain.enterprise.trip.TripDeclarations
import java.time.ZoneId
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/*
 * A reading taken apart from a trip or a fueling (JRN-07, BUC-EMP-352, B-BR-EMP-643, EDR-405). It is a record of its
 * own, with the time and the author of the moment it was read; it never edits a finished trip.
 */

/** The partition's retained `meter.reading.record` entries, read in one protected snapshot. */
fun interface EnterpriseMeterReadingStore {
    suspend fun read(attempt: EnterpriseQueueAttempt): List<EnterpriseQueueEntry>
}

/** The registered `meter.reading.record` producer: it admits only an operation the device decoder reads back. */
class EnterpriseMeterReadingProducer : EnterpriseQueueProducer {
    override fun descriptor(): EnterpriseQueueProducerDescriptor = EnterpriseQueueProducerDescriptor(MeterReadingOperations.RECORD)
    override fun save(tx: EnterpriseQueueTransaction, attempt: EnterpriseQueueAttempt, operation: EnterpriseOperation) {
        require(operation.type == MeterReadingOperations.RECORD)
        MeterReadingOperations.read(operation)
    }
    override fun acknowledge(tx: EnterpriseQueueTransaction, attempt: EnterpriseQueueAttempt, operation: EnterpriseOperation,
        ack: OperationAcknowledgement) = Unit
    override fun toString(): String = "EnterpriseMeterReadingProducer(redacted)"
}

/** The typed value does not fit the meter; nothing was saved. */
class MeterReadingInvalid : IllegalArgumentException("Meter reading invalid")

class EnterpriseMeterReadingService(
    private val source: EnterpriseQueueSource,
    private val save: suspend (EnterprisePartition, EnterpriseOperation) -> Boolean,
    private val store: EnterpriseMeterReadingStore,
    private val zone: () -> ZoneId,
    private val wallMillis: () -> Long = System::currentTimeMillis,
    private val newId: () -> String = { java.util.UUID.randomUUID().toString() },
) {
    private suspend fun attempt(account: EnterpriseQueueAccountLease, partition: EnterprisePartition): EnterpriseQueueAttempt {
        account.assertCurrent()
        if (!account.identity.owns(partition)) throw EnterpriseLocalDenied()
        val attempt = source.attempt(account, partition)
        if (attempt.account !== account || attempt.partition != partition) throw EnterpriseLocalDenied()
        attempt.assertCurrent()
        return attempt
    }

    suspend fun readings(account: EnterpriseQueueAccountLease, partition: EnterprisePartition): List<MeterReadingView> {
        val attempt = attempt(account, partition)
        val entries = store.read(attempt)
        attempt.assertCurrent()
        return MeterReadingPresentation.views(entries)
    }

    /** Builds and durably queues one reading of a meter the choice carries; [raw] is kilometres or hours as typed. */
    suspend fun record(account: EnterpriseQueueAccountLease, context: EnterpriseContextSummary, choice: EnterpriseAssetChoice,
        meterId: String, raw: String): String {
        val partition = context.partition
        if (choice.organizationId != partition.organizationId || !context.offersNewWork) throw EnterpriseLocalDenied()
        val attempt = attempt(account, partition)
        if (attempt.enrollment.target.membershipId != context.membershipId) throw EnterpriseLocalDenied()
        val meter = choice.meters.firstOrNull { it.id == meterId } ?: throw MeterReadingInvalid()
        val operationId = newId()
        val envelope = MeterReadingEnvelope(SyncBinding.of(partition.ownerAccount, partition.origin, partition.organizationId),
            attempt.enrollment.target.membershipId, attempt.enrollment.enrollmentId, operationId, TripDeclarations.at(wallMillis(), zone()))
        val operation = try {
            MeterReadingOperations.record(envelope, newId(), choice.assetId, meter.id, meter.segmentId,
                MeterValues.typed(MeterKind.parse(meter.kind.name), raw, meter.modulus))
        } catch (_: MeterDomainException) { throw MeterReadingInvalid() }
        save(partition, operation)
        return operationId
    }
    override fun toString(): String = "EnterpriseMeterReadingService(redacted)"
}

data class MeterReadingViewState(
    val generation: Long = 0,
    val epoch: Long? = null,
    val context: EnterpriseContextSummary? = null,
    val busy: Boolean = false,
    /** The protected queue was read; an empty list then means no reading of this kind on this device. */
    val loaded: Boolean = false,
    val readings: List<MeterReadingView> = emptyList(),
    val invalid: Boolean = false,
    /** The latest write failed; nothing was saved (BR-OFFL-002). */
    val saveFailed: Boolean = false,
    /** The operation identifier of the latest durably saved reading, for one polite announcement. */
    val lastSaved: String? = null,
    val sendFailed: Boolean = false,
    val error: EnterpriseAccessError? = null,
) {
    override fun toString(): String = "MeterReadingViewState(redacted)"
}

/** One visible reading owner per screen, bound to account, epoch and background lease like the expense owner. */
class MeterReadingFlow(
    private val source: EnterpriseQueueSource,
    private val service: EnterpriseMeterReadingService,
    private val fence: EnterpriseSessionFence,
    private val deliver: suspend (EnterpriseQueueAccountLease, EnterprisePartition) -> Unit,
) {
    private val mutable = MutableStateFlow(MeterReadingViewState())
    val state: StateFlow<MeterReadingViewState> = mutable.asStateFlow()
    private val monitor = Any()
    private var serial = 0L
    private var closed = false
    private class Owner(val token: Long, val context: EnterpriseContextSummary, val epoch: Long, val background: Long,
        var account: EnterpriseQueueAccountLease? = null)
    private var owner: Owner? = null

    private fun next(): Long = Math.addExact(serial, 1).also { serial = it }
    private fun viewCurrent(request: Owner): Boolean = synchronized(monitor) {
        !closed && owner === request && mutable.value.generation == request.token &&
            fence.epoch == request.epoch && fence.backgroundEpoch == request.background
    }
    private fun retained(request: Owner): Boolean =
        viewCurrent(request) && runCatching { request.account?.assertCurrent() }.isSuccess && viewCurrent(request)
    private fun clearLocked(error: EnterpriseAccessError? = null) {
        owner = null
        mutable.value = MeterReadingViewState(generation = next(), error = error)
    }
    fun withdraw() = synchronized(monitor) { clearLocked() }
    fun close() = synchronized(monitor) { if (!closed) { clearLocked(); closed = true } }
    fun invalidateIfStale() {
        val captured = synchronized(monitor) { owner } ?: return
        if (!retained(captured)) synchronized(monitor) { if (owner === captured) clearLocked(EnterpriseAccessError.STALE) }
    }

    private fun begin(renderedEpoch: Long, generation: Long): Owner? {
        invalidateIfStale()
        return synchronized(monitor) {
            val before = owner ?: return@synchronized null
            if (closed || mutable.value.busy || before.epoch != renderedEpoch || before.token != generation ||
                fence.epoch != renderedEpoch || fence.backgroundEpoch != before.background) return@synchronized null
            val request = Owner(next(), before.context, before.epoch, before.background, before.account)
            owner = request
            mutable.value = mutable.value.copy(generation = request.token, busy = true, invalid = false, saveFailed = false, lastSaved = null, sendFailed = false)
            request
        }
    }

    private suspend fun account(request: Owner, delivery: Boolean = false): EnterpriseQueueAccountLease {
        val account = if (delivery) source.deliveryAccount() else source.account()
        if (!account.identity.owns(request.context.partition) || account.epoch != request.epoch || account.background != request.background)
            throw EnterpriseLocalDenied()
        synchronized(monitor) { if (owner === request) request.account = account }
        return account
    }

    private suspend fun publish(request: Owner, saved: String? = null, sendFailed: Boolean = false) {
        val readings = service.readings(account(request), request.context.partition)
        if (!retained(request)) { invalidateIfStale(); return }
        synchronized(monitor) {
            if (viewCurrent(request)) mutable.value = mutable.value.copy(busy = false, loaded = true, readings = readings, lastSaved = saved,
                sendFailed = sendFailed, error = null)
        }
    }

    private suspend fun perform(request: Owner, write: Boolean, block: suspend () -> Unit) {
        try { currentCoroutineContext().ensureActive(); block() }
        catch (cancelled: CancellationException) { synchronized(monitor) { if (owner === request) clearLocked() }; throw cancelled }
        catch (failure: Exception) {
            val current = retained(request)
            synchronized(monitor) {
                if (owner !== request || closed) return
                if (failure is EnterpriseLocalDenied || !current) { clearLocked(EnterpriseAccessError.STALE); return }
                val locked = failure is EnterpriseUnlockRequired || failure is EnterpriseVaultUnrecoverable
                mutable.value = when {
                    failure is MeterReadingInvalid -> mutable.value.copy(busy = false, invalid = true)
                    write && !locked -> mutable.value.copy(busy = false, saveFailed = true)
                    else -> mutable.value.copy(busy = false, loaded = false, readings = emptyList(), error = EnterpriseAccessError.UNAVAILABLE)
                }
            }
        }
    }

    /** Reads the protected readings of the exact partition; no network. */
    suspend fun open(context: EnterpriseContextSummary, renderedEpoch: Long) {
        invalidateIfStale()
        val request = synchronized(monitor) {
            if (closed || fence.epoch != renderedEpoch) return
            val created = Owner(next(), context, renderedEpoch, fence.backgroundEpoch)
            owner = created
            mutable.value = MeterReadingViewState(generation = created.token, epoch = created.epoch, context = context, busy = true)
            created
        }
        perform(request, write = false) { publish(request) }
    }

    suspend fun reload(renderedEpoch: Long, generation: Long) {
        val saved = mutable.value.lastSaved
        val request = begin(renderedEpoch, generation) ?: return
        perform(request, write = false) { publish(request, saved = saved) }
    }

    suspend fun record(choice: EnterpriseAssetChoice, meterId: String, raw: String, renderedEpoch: Long, generation: Long) {
        val request = begin(renderedEpoch, generation) ?: return
        perform(request, write = true) {
            val saved = service.record(account(request), request.context, choice, meterId, raw)
            publish(request, saved = saved)
        }
    }

    /** Online only: one delivery attempt of this partition's queue, then a local re-read. */
    suspend fun sendNow(renderedEpoch: Long, generation: Long) {
        val request = begin(renderedEpoch, generation) ?: return
        perform(request, write = false) {
            val failed = try { deliver(account(request, delivery = true), request.context.partition); false }
            catch (cancelled: CancellationException) { throw cancelled }
            catch (denied: EnterpriseLocalDenied) { throw denied }
            catch (_: Exception) { true }
            publish(request, sendFailed = failed)
        }
    }
}
