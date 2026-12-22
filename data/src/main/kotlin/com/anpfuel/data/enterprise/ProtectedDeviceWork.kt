package com.anpfuel.data.enterprise

import com.anpfuel.application.enterprise.EnterpriseAccessEndedLocked
import com.anpfuel.application.enterprise.EnterpriseLocalDenied
import com.anpfuel.application.enterprise.queue.EnterpriseDeviceWork
import com.anpfuel.application.enterprise.queue.EnterpriseDeviceWorkGateway
import com.anpfuel.application.enterprise.queue.EnterprisePartitionWork
import com.anpfuel.application.enterprise.queue.EnterpriseQueueAccountLease
import com.anpfuel.application.enterprise.queue.EnterpriseQueueAttempt
import com.anpfuel.application.enterprise.queue.EnterpriseQueueSource
import com.anpfuel.application.enterprise.trip.EnterpriseTripProducers
import com.anpfuel.data.enterprise.ProtectedEnterprisePersistence.QueueUse
import com.anpfuel.data.enterprise.protectedqueue.ProtectedQueueCodec
import com.anpfuel.domain.enterprise.attachment.AttachmentBook
import com.anpfuel.domain.enterprise.trip.TripBook
import com.anpfuel.domain.enterprise.trip.TripLocalState
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay

/**
 * B-BR-EMP-783..785 (EDR-439): counts the unsent work of the signed-in account through the same discovery and the same
 * custody, enrollment and lease checks as the delivery worker. It changes nothing in a partition that stays valid.
 */
class ProtectedDeviceWork(
    private val source: EnterpriseQueueSource,
    private val store: ProtectedEnterprisePersistence,
    /** One delivery run; false when another run already holds the queue. */
    private val deliver: suspend () -> Boolean,
) : EnterpriseDeviceWorkGateway {
    override suspend fun read(): EnterpriseDeviceWork {
        // A token refresh or a return from the background can withdraw one lease; a second one belongs to the same session.
        repeat(2) {
            if (!source.hasSession()) return EnterpriseDeviceWork.NONE
            try { return sweep(source.account()) }
            catch (cancelled: CancellationException) { throw cancelled }
            catch (_: EnterpriseLocalDenied) { }
            catch (_: Exception) { return EnterpriseDeviceWork.UNKNOWN }
        }
        return if (source.hasSession()) EnterpriseDeviceWork.UNKNOWN else EnterpriseDeviceWork.NONE
    }

    /** A background run that is already sending finishes first, so the next count is not taken in the middle of it. */
    override suspend fun send() {
        repeat(TURNS) { if (deliver()) return else delay(TURN_MILLIS) }
    }

    private suspend fun sweep(account: EnterpriseQueueAccountLease): EnterpriseDeviceWork {
        val companies = mutableListOf<EnterprisePartitionWork>()
        var unchecked = false
        var after: String? = null
        do {
            val page = store.discover(account, after)
            unchecked = unchecked || page.unavailable > 0 || page.contactRequired > 0 || page.earlierSession > 0
            for (enrollment in page.enrollments) {
                try { companies += partition(account.forEnrollment(enrollment)) }
                catch (cancelled: CancellationException) { throw cancelled }
                catch (denied: EnterpriseLocalDenied) { account.assertCurrent(); unchecked = true }
                catch (_: Exception) { unchecked = true }
            }
            val next = page.nextAfterOpaque
            check(next == null || after.let { it == null || next > it })
            after = next
        } while (after != null)
        account.assertCurrent()
        return EnterpriseDeviceWork(companies, unchecked)
    }

    /** Delivery access also reads the last work of an ended membership, which the worker still sends (EDR-349). */
    private suspend fun partition(attempt: EnterpriseQueueAttempt): EnterprisePartitionWork {
        val target = attempt.enrollment
        val work = store.queueAccess(attempt, QueueUse.DELIVERY) { snapshot ->
            val pending = snapshot.entries.values.filter { it.kind == VaultKind.QUEUE }
                .filter { ProtectedQueueCodec.decode(it.bytes, snapshot, it.id).acknowledgement == null }
            val photos = snapshot.entries["RECORD:" + AttachmentBook.RECORD_ID]?.let {
                AttachmentBook.decode(it.bytes).requireBinding(target.target.membershipId, target.enrollmentId)
            }?.items.orEmpty().filter { !it.settled }
            val running = snapshot.entries["RECORD:" + EnterpriseTripProducers.BOOK_RECORD_ID]?.let {
                TripBook.decode(it.bytes).requireBinding(target.target.membershipId, target.enrollmentId)
            }?.trips.orEmpty().any { it.state == TripLocalState.IN_PROGRESS }
            VaultQueueChange(EnterprisePartitionWork(attempt.partition, pending.size, photos.size,
                pending.sumOf { it.bytes.size.toLong() } + photos.sumOf { it.bytes }, running))
        }
        if (!work.tripInProgress) return work
        // An ended membership opens no trip again, so its driver is not asked to pause one.
        val usable = try { store.queueAccess(attempt) { VaultQueueChange(true) } } catch (_: EnterpriseAccessEndedLocked) { false }
        return if (usable) work else EnterprisePartitionWork(work.partition, work.records, work.photos, work.bytes)
    }
    override fun toString(): String = "ProtectedDeviceWork(redacted)"

    private companion object {
        const val TURNS = 30
        const val TURN_MILLIS = 1_000L
    }
}
