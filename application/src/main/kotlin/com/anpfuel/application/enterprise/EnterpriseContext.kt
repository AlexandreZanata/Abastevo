package com.anpfuel.application.enterprise

import com.anpfuel.application.enterprise.sync.EnterpriseDeliveryActivity
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

typealias EnterpriseContextSummary = com.anpfuel.domain.enterprise.EnterpriseContextSummary
typealias EnterpriseContextPage = com.anpfuel.domain.enterprise.EnterpriseContextPage

/** Every descriptor is a selector; read rechecks current server membership before selection. */
interface EnterpriseContextGateway {
    fun currentBinding(): EnterpriseAccessBinding?
    suspend fun open(): EnterpriseAccessResult<EnterpriseAccessBinding>
    suspend fun list(binding: EnterpriseAccessBinding, afterOrganizationId: String? = null): EnterpriseAccessResult<EnterpriseContextPage>
    suspend fun read(binding: EnterpriseAccessBinding, context: EnterpriseContextSummary): EnterpriseAccessResult<EnterpriseContextSummary>
    fun invalidate()
}

data class EnterpriseContextState(
    val signedIn: Boolean = false,
    val busy: Boolean = false,
    val contexts: List<EnterpriseContextSummary> = emptyList(),
    val selected: EnterpriseContextSummary? = null,
    val catalogConfirmed: Boolean = false,
    val selectionConfirmed: Boolean = false,
    val nextAfterOrganizationId: String? = null,
    val error: EnterpriseAccessError? = null,
    val unlockRequired: Boolean = false,
    val erasedWorkAcknowledgementRequired: Boolean = false,
    val confirmationTarget: EnterpriseContextSummary? = null,
    /** EMP-OFFL-011: the selection met an ACCESS_ENDED verdict; data stays locked, nothing removed yet. */
    val accessEndedLocked: Boolean = false,
    /** A bounded list replaces each page, but an empty later page cannot disprove an earlier membership. */
    val companySeenInScan: Boolean = false,
    /** B-BR-EMP-644: companies that suspended this account's access, from the first page of the latest lookup. */
    val suspended: List<String> = emptyList(),
) {
    /** A guide never opens a company on the caller's behalf. */
    fun panelGuide(connected: Boolean): com.anpfuel.domain.enterprise.EnterprisePanelGuide? {
        if (!connected || !signedIn || busy || error != null || !selectionConfirmed ||
            accessEndedLocked || unlockRequired || erasedWorkAcknowledgementRequired) return null
        return selected?.takeIf { it.offersNewWork }?.panelGuide
    }

    override fun toString(): String = "EnterpriseContextState(busy=$busy,confirmed=$selectionConfirmed,redacted)"
}

/** Memory-only selector and home shell. It never returns a store handle or an offline permission. */
class EnterpriseContextFlow(
    private val gateway: EnterpriseContextGateway,
    private val localContext: EnterpriseLocalContext,
    private val protection: EnterpriseContextProtection? = null,
    private val fence: EnterpriseSessionFence? = null,
    private val delivery: EnterpriseDeliveryActivity? = null,
) {
    private val monitor = Any()
    private var observed = current()
    private val mutable = MutableStateFlow(EnterpriseContextState(signedIn = observed != null))
    val state: StateFlow<EnterpriseContextState> = mutable.asStateFlow()
    private var generation = 0L
    private var source: EnterpriseAccessBinding? = null
    private var cacheOwner: EnterpriseAccessBinding? = null
    private var closed = false
    private val localOwner = EnterpriseLocalContext.Owner()
    private var pendingContact: EnterpriseFenceOwner? = null

    private data class Attempt(val token: Long, val binding: EnterpriseAccessBinding, val desired: EnterpriseContextSummary?,
        val lease: EnterpriseLocalContext.Lease? = null, val acknowledgeErasedWork: Boolean = false)

    private fun current(): EnterpriseAccessBinding? = try { gateway.currentBinding() } catch (_: Exception) { null }
    private fun sameIdentity(a: EnterpriseAccessBinding?, b: EnterpriseAccessBinding?): Boolean =
        a != null && b != null && a.accountId == b.accountId && a.origin == b.origin && a.familyId == b.familyId

    private fun withdrawLocked(error: EnterpriseAccessError? = null, clear: Boolean = false): EnterpriseLocalContext.Lease? {
        val now = current()
        val keep = !clear && sameIdentity(cacheOwner, now)
        generation++
        pendingContact = null
        source = null
        observed = now
        val localLease = localContext.invalidate(localOwner)
        try { gateway.invalidate() } catch (_: Exception) { /* No stale local authority survives a transport failure. */ }
        mutable.value = EnterpriseContextState(
            signedIn = now != null,
            contexts = if (keep) mutable.value.contexts else emptyList(),
            selected = if (keep) mutable.value.selected else null,
            suspended = if (keep) mutable.value.suspended else emptyList(),
            error = error,
        )
        if (!keep) cacheOwner = null
        return localLease
    }

    fun invalidateIfStale() {
        synchronized(monitor) { if (!closed && observed != current() && !pendingTransitionMatches(current())) withdrawLocked(EnterpriseAccessError.STALE) }
    }

    fun unconfirm() { synchronized(monitor) { if (!closed) withdrawLocked() } }

    fun close() {
        synchronized(monitor) { if (!closed) { withdrawLocked(clear = true); closed = true } }
    }

    private fun begin(desired: EnterpriseContextSummary?, refresh: Boolean, acknowledgeErasedWork: Boolean = false): Attempt? = synchronized(monitor) {
        if (closed || mutable.value.busy) return@synchronized null
        withdrawLocked()
        val initial = current()
        if (initial == null) {
            mutable.value = mutable.value.copy(error = EnterpriseAccessError.SIGN_IN_REQUIRED)
            return@synchronized null
        }
        val selected = if (refresh) mutable.value.selected else desired
        if (selected != null && (selected.partition.ownerAccount != initial.accountId || selected.partition.origin != initial.origin)) {
            withdrawLocked(EnterpriseAccessError.ACCESS_DENIED, clear = true)
            return@synchronized null
        }
        observed = initial
        mutable.value = mutable.value.copy(busy = true)
        Attempt(generation, initial, selected, localContext.acquire(localOwner), acknowledgeErasedWork)
    }

    private fun pendingTransitionMatches(binding: EnterpriseAccessBinding?): Boolean {
        val owner = pendingContact ?: return false
        val handoff = owner.handoff ?: return false
        return fence?.handoffIsCurrent(owner, handoff, binding) == true
    }

    private fun retainedLocked(attempt: Attempt): Boolean {
        if (closed || generation != attempt.token) return false
        if (current() != attempt.binding && !pendingTransitionMatches(current())) { withdrawLocked(EnterpriseAccessError.STALE); return false }
        return true
    }

    private suspend fun prepare(original: Attempt): Attempt? {
        var attempt = original
        try {
            if (!localContext.lock(attempt.lease ?: return null)) {
                synchronized(monitor) { if (retainedLocked(attempt)) failureLocked(EnterpriseAccessError.STALE) }
                return null
            }
        }
        catch (cancelled: CancellationException) { cancel(attempt); throw cancelled }
        catch (_: Exception) { synchronized(monitor) { if (retainedLocked(attempt)) failureLocked(EnterpriseAccessError.UNAVAILABLE) }; return null }
        if (!synchronized(monitor) { retainedLocked(attempt) }) return null
        if (protection != null && attempt.desired != null) {
            try {
                val activeFence = fence ?: throw EnterprisePersistenceUnavailable()
                val owner = localContext.reserveContact(attempt.lease!!, attempt.binding, activeFence, ::current)
                synchronized(monitor) {
                    if (!retainedLocked(attempt)) return null
                    pendingContact = owner
                }
                val selected = attempt.desired!!
                val handoff = protection.confirm(EnterpriseDeviceTarget(selected.partition, selected.membershipId), attempt.binding,
                    owner, attempt.acknowledgeErasedWork)
                attempt = synchronized(monitor) {
                    if (!retainedLocked(attempt)) return null
                    val next = attempt.binding.copy(epoch = handoff.nextEpoch)
                    if (handoff.previousEpoch != attempt.binding.epoch || !activeFence.handoffIsCurrent(owner, handoff, current())) {
                        failureLocked(EnterpriseAccessError.STALE); return null
                    }
                    val lease = localContext.consumeContact(owner, handoff, next)
                    observed = next
                    pendingContact = null
                    attempt.copy(binding = next, lease = lease)
                }
            } catch (cancelled: CancellationException) { cancel(attempt); throw cancelled }
            catch (failure: EnterpriseProtectionRefused) { protectionFailure(attempt, failure.error); return null }
            catch (_: EnterpriseUnlockRequired) { protectionFailure(attempt, EnterpriseAccessError.UNAVAILABLE, unlock = true); return null }
            catch (_: EnterpriseVaultUnrecoverable) { protectionFailure(attempt, EnterpriseAccessError.UNAVAILABLE, recovery = true); return null }
            catch (_: EnterpriseAccessEndedLocked) { protectionFailure(attempt, EnterpriseAccessError.ACCESS_DENIED, accessEnded = true); return null }
            catch (_: EnterpriseLocalDenied) { protectionFailure(attempt, EnterpriseAccessError.STALE); return null }
            catch (_: Exception) { protectionFailure(attempt, EnterpriseAccessError.UNAVAILABLE); return null }
        }
        val result = request(attempt) { gateway.open() }
        return synchronized(monitor) {
            if (!retainedLocked(attempt)) null
            else when (result) {
                is EnterpriseAccessResult.Err -> { failureLocked(result.error); null }
                is EnterpriseAccessResult.Ok -> {
                    if (result.value != attempt.binding) { withdrawLocked(EnterpriseAccessError.STALE); null }
                    else { source = result.value; attempt }
                }
            }
        }
    }

    private fun protectionFailure(attempt: Attempt, error: EnterpriseAccessError, unlock: Boolean = false, recovery: Boolean = false,
        accessEnded: Boolean = false) {
        synchronized(monitor) {
            if (!retainedLocked(attempt)) return
            failureLocked(error)
            if (unlock || recovery) mutable.value = mutable.value.copy(unlockRequired = unlock,
                erasedWorkAcknowledgementRequired = recovery, confirmationTarget = attempt.desired)
            // EMP-OFFL-011 (B-BR-EMP-539): locked and still sending; nothing is said to be removed.
            if (accessEnded) mutable.value = mutable.value.copy(accessEndedLocked = true)
        }
    }

    suspend fun refresh() {
        val attempt = prepare(begin(null, refresh = true) ?: return) ?: return
        val result = request(attempt) { gateway.list(attempt.binding) }
        val accepted = synchronized(monitor) {
            if (!retainedLocked(attempt)) false
            else when (result) {
                is EnterpriseAccessResult.Err -> { failureLocked(result.error); false }
                is EnterpriseAccessResult.Ok -> acceptPageLocked(attempt, result.value)
            }
        }
        if (!accepted) return
        if (attempt.desired != null) selectCurrent(attempt, attempt.desired)
        else synchronized(monitor) { if (retainedLocked(attempt)) mutable.value = mutable.value.copy(busy = false) }
    }

    suspend fun loadMore() {
        val paging = synchronized(monitor) {
            if (closed || mutable.value.busy || !mutable.value.catalogConfirmed) return
            val binding = source ?: return
            val cursor = mutable.value.nextAfterOrganizationId ?: return
            val attempt = Attempt(++generation, binding, mutable.value.selected)
            if (!retainedLocked(attempt)) return
            mutable.value = mutable.value.copy(busy = true, error = null)
            attempt to cursor
        }
        val (attempt, cursor) = paging
        val result = request(attempt) { gateway.list(attempt.binding, cursor) }
        synchronized(monitor) {
            if (!retainedLocked(attempt)) return
            when (result) {
                is EnterpriseAccessResult.Err -> failureLocked(result.error)
                is EnterpriseAccessResult.Ok -> {
                    val page = result.value
                    val next = page.nextAfterOrganizationId
                    if (page.contexts.any { it.partition.organizationId <= cursor } ||
                        (next != null && next <= cursor)) {
                        failureLocked(EnterpriseAccessError.UNAVAILABLE)
                    } else if (acceptPageLocked(attempt, page, later = true)) mutable.value = mutable.value.copy(busy = false)
                }
            }
        }
    }

    private fun acceptPageLocked(attempt: Attempt, page: EnterpriseContextPage, later: Boolean = false): Boolean {
        if (page.contexts.any { it.partition.ownerAccount != attempt.binding.accountId || it.partition.origin != attempt.binding.origin }) {
            failureLocked(EnterpriseAccessError.ACCESS_DENIED); return false
        }
        cacheOwner = attempt.binding
        // A list can warn of a restriction even if the following detail request loses connectivity.
        // Only an exact context read can remove it or supply the employee identity.
        val selected = mutable.value.selected
        val listed = page.contexts.singleOrNull { it.partition == selected?.partition && it.membershipId == selected.membershipId }
        if (listed != null && listed.dataMode != selected?.dataMode) {
            failureLocked(EnterpriseAccessError.ACCESS_DENIED); return false
        }
        val restricted = listed?.takeUnless { it.offersNewWork }
        mutable.value = mutable.value.copy(contexts = page.contexts.toList(), catalogConfirmed = true,
            selected = if (restricted == null) selected else selected?.copy(status = restricted.status),
            companySeenInScan = mutable.value.companySeenInScan || page.contexts.isNotEmpty(),
            nextAfterOrganizationId = page.nextAfterOrganizationId, error = null,
            suspended = if (later) mutable.value.suspended else page.suspended)
        return true
    }

    suspend fun select(context: EnterpriseContextSummary, acknowledgeErasedWork: Boolean = false) {
        val attempt = prepare(begin(context, refresh = false, acknowledgeErasedWork) ?: return) ?: return
        selectCurrent(attempt, context)
    }

    private suspend fun selectCurrent(attempt: Attempt, expected: EnterpriseContextSummary) {
        val result = request(attempt) { gateway.read(attempt.binding, expected) }
        val selected = synchronized(monitor) {
            if (!retainedLocked(attempt)) return
            when (result) {
                is EnterpriseAccessResult.Err -> { failureLocked(result.error); return }
                is EnterpriseAccessResult.Ok -> {
                    val value = result.value
                    if (value.partition != expected.partition || value.membershipId != expected.membershipId ||
                        value.dataMode != expected.dataMode) {
                        failureLocked(EnterpriseAccessError.ACCESS_DENIED); return
                    }
                    value
                }
            }
        }
        val handle = try { localContext.select(attempt.lease ?: return, selected.partition) }
        catch (cancelled: CancellationException) { cancel(attempt); throw cancelled }
        catch (_: Exception) { synchronized(monitor) { if (retainedLocked(attempt)) failureLocked(EnterpriseAccessError.UNAVAILABLE) }; return }
        synchronized(monitor) {
            if (!retainedLocked(attempt)) return
            if (!handle.isCurrent()) { failureLocked(EnterpriseAccessError.STALE); return }
            cacheOwner = attempt.binding
            val options = mutable.value.contexts.map { option ->
                if (option.partition == selected.partition && option.membershipId == selected.membershipId)
                    option.copy(status = selected.status) else option
            }
            mutable.value = mutable.value.copy(busy = false, contexts = options, selected = selected, selectionConfirmed = true, error = null)
        }
        // A signed re-entry can unlock work retained across logout. No selector enters WorkManager.
        delivery?.requestPendingDelivery()
    }

    suspend fun selectPersonal() {
        val lease = synchronized(monitor) {
            if (closed) return
            val lease = withdrawLocked()
            mutable.value = mutable.value.copy(selected = null)
            lease
        }
        // Local invalidation above precedes this first suspension. Existing writes keep their original scope.
        if (lease != null) localContext.lock(lease) // A newer owner's lease makes this a harmless no-op.
    }

    private fun failureLocked(error: EnterpriseAccessError) {
        withdrawLocked(error, clear = error in setOf(EnterpriseAccessError.ACCESS_DENIED, EnterpriseAccessError.SIGN_IN_REQUIRED,
            EnterpriseAccessError.FRESH_AUTH_REQUIRED, EnterpriseAccessError.MANAGED_RESTRICTED))
    }

    private fun cancel(attempt: Attempt) = synchronized(monitor) { if (generation == attempt.token) withdrawLocked() }

    private suspend fun <T> request(attempt: Attempt, work: suspend () -> EnterpriseAccessResult<T>): EnterpriseAccessResult<T> = try {
        work()
    } catch (cancelled: CancellationException) { cancel(attempt); throw cancelled }
    catch (_: Exception) { EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE) }
}
