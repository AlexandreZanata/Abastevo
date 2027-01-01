package com.anpfuel.application.enterprise.tracking

import com.anpfuel.application.enterprise.EnterpriseLocalDenied
import com.anpfuel.application.enterprise.queue.EnterpriseQueueAccountLease
import com.anpfuel.application.enterprise.queue.EnterpriseQueueSource
import com.anpfuel.application.enterprise.tracking.EnterpriseTrackingService.Dispatch
import com.anpfuel.domain.enterprise.EnterpriseDeviceClock
import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.tracking.StationaryGuard
import com.anpfuel.domain.enterprise.tracking.LocationPermission
import com.anpfuel.domain.enterprise.tracking.TrackingBatching
import com.anpfuel.domain.enterprise.tracking.TrackingCause
import com.anpfuel.domain.enterprise.tracking.TrackingDevice
import com.anpfuel.domain.enterprise.tracking.TrackingGapReason
import com.anpfuel.domain.enterprise.tracking.TrackingInterruptions
import com.anpfuel.domain.enterprise.tracking.TrackingObservation
import com.anpfuel.domain.enterprise.tracking.TrackingObservationOutcome
import java.time.Instant
import kotlinx.coroutines.channels.Channel
import java.util.concurrent.atomic.AtomicLong
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/*
 * EMP-GPS-002 collection runtime (B-BR-EMP-496/498/499, EDR-323): the one location listener of the organization
 * tracking foreground service, bound to the partition and session that the visible trip screen granted. The platform is
 * a port so the Android service, the host tests and the device acceptance drive the same rules.
 */

/** One platform location report; it never leaves the collector in this task and prints redacted. */
class TrackingFixSample(val latitude: Double, val longitude: Double, val accuracyMetres: Float?, val speedMetresPerSecond: Float?,
    val bearingDegrees: Float?, val wallMillis: Long, val elapsedMillis: Long, val mock: Boolean) {
    override fun toString(): String = "EnterpriseTrackingFixSample(redacted)"
}

/** What the collector needs from the platform; the Android adapter owns the one LocationManager subscription. */
interface TrackingPlatform {
    /** The location permission granted now (fine → PRECISE, coarse only → APPROXIMATE). */
    fun permission(): LocationPermission
    /** The ongoing notification can be seen (permission granted and channel not blocked). */
    fun notificationVisible(): Boolean
    fun bootId(): String
    /** Registers the single listener for [precision]; false when the platform refused. Called only while detached. */
    fun attach(precision: LocationPermission, sink: (TrackingFixSample) -> Unit): Boolean
    /** Removes this collector's listener only. */
    fun detach()
    /** EMP-GPS-003: the device wall clock and monotonic clock, read together at a report (EDR-325). */
    fun wallMillis(): Long
    fun elapsedMillis(): Long
    /** Below 15 % battery and not charging (BR-GPS-019). */
    fun batteryLow(): Boolean
    /** The provider of [precision] is enabled (a disabled one opens PROVIDER_DISABLED at once). */
    fun providerEnabled(precision: LocationPermission): Boolean
}

/**
 * The one-time start grant (B-BR-EMP-496): armed by the visible trip screen for one partition and session, valid for
 * [TTL_MILLIS] of elapsed time, consumed by the first start; anything else is not a grant.
 */
class TrackingStartGate(private val elapsedMillis: () -> Long) {
    private class Grant(val partition: EnterprisePartition, val sessionId: String, val armedAt: Long)
    private var grant: Grant? = null
    @Synchronized fun arm(partition: EnterprisePartition, sessionId: String) {
        EnterprisePartition.requireId(sessionId)
        grant = Grant(partition, sessionId, elapsedMillis())
    }
    @Synchronized fun consume(partition: EnterprisePartition, sessionId: String): Boolean {
        val current = grant ?: return false
        grant = null
        val age = elapsedMillis() - current.armedAt
        return current.partition == partition && current.sessionId == sessionId && age in 0..TTL_MILLIS
    }
    override fun toString(): String = "EnterpriseTrackingStartGate(redacted)"
    companion object { const val TTL_MILLIS = 30_000L }
}

enum class TrackingBeginResult { STARTED, ALREADY_RUNNING, NO_GRANT, BUSY, NOT_RECORDING, PERMISSION_MISSING, NOTIFICATION_HIDDEN, PLATFORM_REFUSED, UNAVAILABLE }

/** Counts and state only, never coordinates (B-BR-EMP-500). */
data class TrackingRuntimeState(val active: Boolean = false, val sessionId: String? = null, val precision: LocationPermission? = null,
    val accepted: Long = 0, val stoppedBy: TrackingCause? = null, val recorded: Long = 0, val economy: Boolean = false,
    /** EMP-GPS-010 (B-BR-EMP-544): the open fix-level gap the ongoing notification states; null while fixes arrive. */
    val gap: TrackingGapReason? = null) {
    override fun toString(): String = "TrackingRuntimeState(redacted)"
}

class TrackingCollector(
    private val service: EnterpriseTrackingService,
    private val source: EnterpriseQueueSource,
    private val gate: TrackingStartGate,
    private val platform: TrackingPlatform,
    /** EMP-GPS-003: one delivery attempt of the partition after batches were sealed (the ordinary queue). */
    private val deliver: suspend (EnterpriseQueueAccountLease, EnterprisePartition) -> Unit = { _, _ -> },
) {
    /** A report with the permission and clocks observed when it arrived (B-BR-EMP-546, EDR-325). */
    private class Received(val owner: Binding, val sample: TrackingFixSample, val permission: LocationPermission,
        val wall: Long, val elapsed: Long)
    private val inbox = Channel<Received>(capacity = INBOX)
    private class Delivery(val owner: Binding, val account: EnterpriseQueueAccountLease, val action: Dispatch)
    @Volatile private var deliveries: Channel<Delivery>? = null
    private class Binding(val partition: EnterprisePartition, val sessionId: String, val tripId: String, val identity: com.anpfuel.application.enterprise.EnterpriseLocalIdentity,
        val membershipId: String, val enrollmentId: String, val precision: LocationPermission, val stationary: StationaryGuard,
        /** EMP-GPS-015: the organization's name from the visible start and the instant listening began. */
        val organizationName: String? = null, val since: Instant = Instant.EPOCH) {
        // The subscription changes on a watchdog tick. Its grant can fall sooner and rises only on a new start.
        private var allowed = precision
        var lastLiveCheck: Long? = null
        val health = MutableStateFlow<TrackingHealth?>(null)
        val visibleHealth = health.asStateFlow()
        @Synchronized fun observe(granted: LocationPermission): LocationPermission {
            allowed = TrackingInterruptions.fixPrecision(allowed, granted) ?: LocationPermission.NONE
            return allowed
        }
    }
    private val lock = Mutex()
    @Volatile private var binding: Binding? = null
    private val accepted = AtomicLong()
    private val mutable = MutableStateFlow(TrackingRuntimeState())
    val state: StateFlow<TrackingRuntimeState> = mutable.asStateFlow()
    private val activityState = MutableStateFlow<TrackingActivity?>(null)
    /** EMP-GPS-015 (B-BR-EMP-548): what this collector does now for the indicator; null whenever it does not listen. */
    val activity: StateFlow<TrackingActivity?> = activityState.asStateFlow()

    /** Derives the indicator from the binding and the counts; never a coordinate. */
    private fun publishActivity() {
        val current = binding
        activityState.value = if (current == null || !mutable.value.active) null else TrackingActivity(current.partition, current.sessionId,
            current.tripId, current.organizationName, current.since, mutable.value.precision ?: current.precision, mutable.value.gap, current.visibleHealth)
    }
    /** The session this process is collecting for, if any (the recovery check of B-BR-EMP-499). */
    val runningSessionId: String? get() = binding?.sessionId

    private suspend fun lease(): EnterpriseQueueAccountLease = source.account()

    /** Consumes the screen's grant, then attaches the one listener for a recording session of an open trip. */
    suspend fun begin(partition: EnterprisePartition, sessionId: String, organizationName: String? = null): TrackingBeginResult = lock.withLock {
        val granted = gate.consume(partition, sessionId)
        binding?.let { current ->
            if (current.partition == partition && current.sessionId == sessionId) return TrackingBeginResult.ALREADY_RUNNING
            // EMP-GPS-010 (B-BR-EMP-544): one listener per phone; a granted session that cannot be collected is interrupted.
            if (granted) uncollected(null, partition, sessionId)
            return TrackingBeginResult.BUSY
        }
        if (!granted) return TrackingBeginResult.NO_GRANT
        val account = try { lease() } catch (cancelled: CancellationException) { throw cancelled } catch (_: Exception) { return TrackingBeginResult.UNAVAILABLE }
        val attempt = try { source.attempt(account, partition) } catch (cancelled: CancellationException) { throw cancelled } catch (_: Exception) { return TrackingBeginResult.UNAVAILABLE }
        val collecting = try { service.collecting(account, partition, sessionId) } catch (cancelled: CancellationException) { throw cancelled }
            catch (_: Exception) { return TrackingBeginResult.UNAVAILABLE } ?: return TrackingBeginResult.NOT_RECORDING
        val permission = platform.permission()
        if (permission == LocationPermission.NONE) { uncollected(account, partition, sessionId); return TrackingBeginResult.PERMISSION_MISSING }
        if (!platform.notificationVisible()) { uncollected(account, partition, sessionId); return TrackingBeginResult.NOTIFICATION_HIDDEN }
        if (collecting.precision == LocationPermission.PRECISE && permission == LocationPermission.APPROXIMATE) {
            // EMP-GPS-010 (B-BR-EMP-546): a precise period that can only be collected approximately is reduced before listening.
            try { service.reduce(account, partition, sessionId) } catch (cancelled: CancellationException) { throw cancelled }
            catch (_: Exception) { return TrackingBeginResult.UNAVAILABLE }
        }
        // Precision may only fall between a start and the next one (EDR-275): never collect finer than the session's.
        val precision = if (collecting.precision == LocationPermission.APPROXIMATE) LocationPermission.APPROXIMATE else permission
        val next = Binding(partition, sessionId, collecting.tripId, account.identity, attempt.enrollment.target.membershipId,
            attempt.enrollment.enrollmentId, precision, StationaryGuard(collecting.stationaryHours), organizationName?.take(120), Instant.ofEpochMilli(platform.wallMillis()))
        binding = next
        if (!platform.attach(precision) { onFix(next, it) }) {
            binding = null
            uncollected(account, partition, sessionId)
            return TrackingBeginResult.PLATFORM_REFUSED
        }
        mutable.value = TrackingRuntimeState(active = true, sessionId = sessionId, precision = precision, accepted = accepted.get())
        publishActivity()
        try { service.checkpoint(account, partition, sessionId, platform.bootId()) } catch (cancelled: CancellationException) { throw cancelled } catch (_: Exception) { }
        TrackingBeginResult.STARTED
    }

    /**
     * EMP-GPS-010 (B-BR-EMP-544): the session this collector was granted but cannot listen for is interrupted now with the
     * cause the device observes; a storage outage leaves it to the next opening. Returns the recorded cause.
     */
    private suspend fun uncollected(account: EnterpriseQueueAccountLease?, partition: EnterprisePartition, sessionId: String): TrackingCause? = try {
        service.interruptUncollected(account ?: lease(), partition, sessionId, platform.bootId(),
            TrackingDevice(platform.permission(), platform.notificationVisible()))?.cause
    } catch (cancelled: CancellationException) { throw cancelled } catch (_: Exception) { null }

    private fun onFix(owner: Binding, sample: TrackingFixSample) {
        // A report that arrives after a stop or for a replaced binding is dropped, never counted (BR-GPS-013).
        if (binding !== owner) return
        val permission = owner.observe(platform.permission())
        if (permission == LocationPermission.NONE) return
        if (!sample.latitude.isFinite() || !sample.longitude.isFinite()) return
        mutable.value = mutable.value.copy(accepted = accepted.incrementAndGet())
        // Durable recording happens off the callback, in arrival order; a full inbox is counted, never blocking the platform.
        inbox.trySend(Received(owner, sample, permission, platform.wallMillis(), platform.elapsedMillis()))
    }

    /** EMP-GPS-003: records every report queued so far through the sampler and the sealed buffer (B-BR-EMP-501..503). */
    suspend fun drain(): Int {
        var processed = 0
        while (true) {
            val next = inbox.tryReceive().getOrNull() ?: return processed
            process(next); processed++
        }
    }

    /** One network worker per foreground collector. Signals coalesce, the durable queue owns the actual data. */
    suspend fun run() = coroutineScope {
        val work = Channel<Delivery>(Channel.CONFLATED)
        deliveries = work
        launch { for (next in work) dispatch(next) }
        try { for (next in inbox) process(next) }
        finally { deliveries = null; work.close() }
    }

    private fun clock() = EnterpriseDeviceClock(platform.bootId(), platform.elapsedMillis(), platform.wallMillis())

    private suspend fun sameOwner(account: EnterpriseQueueAccountLease, current: Binding): Boolean {
        if (account.identity != current.identity || !account.identity.owns(current.partition)) return false
        val attempt = source.attempt(account, current.partition)
        return attempt.enrollment.target.membershipId == current.membershipId && attempt.enrollment.enrollmentId == current.enrollmentId
    }

    /** The driver can still stop and new fixes can still be recorded while the queue waits for the network. */
    private suspend fun dispatch(request: Delivery) {
        val current = request.owner
        val account = request.account
        suspend fun valid() = binding === current && stopCause(current) == null && sameOwner(account, current)
        try {
            if (!lock.withLock { valid() }) return
            suspend fun send() {
                deliver(account, current.partition)
                // Only an open status card needs the receipt before the next observation.
                if (current.health.subscriptionCount.value > 0) {
                    val status = service.health(account, current.partition, current.sessionId, platform.batteryLow())
                    lock.withLock { if (valid()) current.health.value = status }
                }
            }
            send()
            if (request.action != Dispatch.RETRY) return
            // After a successful retry, flush an overdue backlog now. A failed retry can never spin.
            val ready = lock.withLock {
                valid() && service.prepareDispatch(account, current.partition, current.sessionId, clock(), live = false) == Dispatch.SEALED
            }
            if (ready) send()
        } catch (cancelled: CancellationException) { throw cancelled } catch (_: Exception) {
            // The sealed queue and buffer survive an unavailable network or store.
        }
    }

    private suspend fun process(received: Received) = lock.withLock {
        val current = binding ?: return@withLock
        if (current !== received.owner) return@withLock
        val s = received.sample
        val economy = platform.batteryLow()
        val observation = TrackingObservation(s.latitude, s.longitude, s.accuracyMetres, s.speedMetresPerSecond, s.bearingDegrees, s.mock, s.elapsedMillis)
        var precision = mutable.value.precision
        var motion = false
        val account = try { lease() } catch (cancelled: CancellationException) { throw cancelled } catch (_: Exception) { return@withLock }
        val outcome = try {
            val granted = platform.permission()
            if (current.observe(granted) == LocationPermission.NONE) return@withLock
            // Apply each report's grant in arrival order, bounded again when recording (B-BR-EMP-546).
            val report = TrackingInterruptions.fixPrecision(received.permission, granted) ?: return@withLock
            precision = TrackingInterruptions.fixPrecision(precision, report) ?: return@withLock
            service.record(account, current.partition, current.sessionId, observation, economy, received.elapsed, Instant.ofEpochMilli(received.wall),
                platform.bootId(), precision) { status, moving ->
                    current.health.value = status
                    motion = moving
                }
        } catch (cancelled: CancellationException) { throw cancelled } catch (_: Exception) { TrackingObservationOutcome.IGNORED }
        val recorded = mutable.value.recorded + if (outcome == TrackingObservationOutcome.RECORDED) 1 else 0
        // An accepted fix closes an open gap; the ongoing notification stops saying so (B-BR-EMP-544).
        val closesGap = outcome == TrackingObservationOutcome.RECORDED || outcome == TrackingObservationOutcome.ACCEPTED_NOT_RECORDED ||
            outcome == TrackingObservationOutcome.OVERFLOW
        mutable.value = mutable.value.copy(recorded = recorded, economy = economy, precision = precision,
            gap = if (closesGap) null else mutable.value.gap)
        publishActivity()
        if (closesGap && current.stationary.due(observation)) {
            // Stop even when the queue cannot save. The checkpoint remains available for recovery.
            try {
                if (stopIfRequired(account, current)) return@withLock
                service.suspendStationary(account, current.partition, current.sessionId)
            } catch (cancelled: CancellationException) { throw cancelled }
            catch (_: Exception) { /* Never continue collection after the limit. */ }
            finally { detachLocked(TrackingCause.LONG_STATIONARY) }
            return@withLock
        }
        val work = deliveries ?: return@withLock
        if (outcome != TrackingObservationOutcome.RECORDED) return@withLock
        val now = clock()
        if (!TrackingBatching.liveDue(observation, precision, economy, now.elapsedMillis, current.lastLiveCheck, motion)) return@withLock
        current.lastLiveCheck = observation.elapsedMillis
        try {
            if (current.observe(platform.permission()) != LocationPermission.PRECISE || !platform.notificationVisible() ||
                !sameOwner(account, current)) return@withLock
            val action = service.prepareDispatch(account, current.partition, current.sessionId, now, live = true)
            if (action == Dispatch.SEALED) work.trySend(Delivery(current, account, action))
        } catch (cancelled: CancellationException) { throw cancelled } catch (_: Exception) {
            // A failed early seal leaves the recorded fix for the ordinary watchdog.
        }
        Unit
    }

    private fun detachLocked(stoppedBy: TrackingCause?) {
        if (binding == null) return
        binding?.health?.value = null
        binding = null
        platform.detach()
        mutable.value = TrackingRuntimeState(active = false, accepted = accepted.get(), stoppedBy = stoppedBy)
        publishActivity()
    }

    /** Stops listening without writing anything (the trip screen already wrote the transition, or the owner changed). */
    suspend fun authorizationEnded() = lock.withLock {
        val current = binding ?: return@withLock
        try {
            val account = lease()
            if (sameOwner(account, current))
                service.interrupt(account, current.partition, current.sessionId, TrackingCause.OWNER_CHANGED)
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            // The retained checkpoint is reconciled when the owner next opens the trip.
        } finally {
            detachLocked(TrackingCause.OWNER_CHANGED)
        }
    }

    suspend fun release(stoppedBy: TrackingCause? = null): Unit = lock.withLock { detachLocked(stoppedBy) }

    /** "Parar rastreamento" from the notification: interrupts the session (STOPPED_BY_DRIVER) and releases the listener. */
    suspend fun stopByDriver(): Boolean { drain(); return stopLocked() }

    private suspend fun stopLocked(): Boolean = lock.withLock {
        val current = binding ?: return false
        try {
            val account = lease()
            service.collecting(account, current.partition, current.sessionId)?.let { service.stop(account, current.partition, it.tripId) }
        } catch (cancelled: CancellationException) { throw cancelled } catch (_: Exception) {
            // The checkpoint stays; the next opening of the trip screen records the interruption (B-BR-EMP-499).
        }
        detachLocked(TrackingCause.STOPPED_BY_DRIVER)
        true
    }

    /**
     * The 30-second watchdog (BR-GPS-015): owner, trip and session first, then permission, precision and notification;
     * a failed check records the cause it requires and releases the listener. True while still collecting.
     */
    suspend fun tick(): Boolean {
        drain()
        var request: Delivery? = null
        val active = tickLocked { request = it }
        request?.let {
            val work = deliveries
            if (work == null) dispatch(it) else work.trySend(it)
        }
        return active
    }

    private fun stopCause(current: Binding): TrackingCause? = when {
        current.observe(platform.permission()) == LocationPermission.NONE -> TrackingCause.PERMISSION_REVOKED
        !platform.notificationVisible() -> TrackingCause.NOTIFICATION_BLOCKED
        else -> null
    }

    private suspend fun stopIfRequired(account: EnterpriseQueueAccountLease, current: Binding): Boolean {
        val cause = stopCause(current) ?: return false
        try { service.interrupt(account, current.partition, current.sessionId, cause) }
        finally { detachLocked(cause) }
        return true
    }

    private suspend fun tickLocked(ready: (Delivery) -> Unit): Boolean = lock.withLock {
        val current = binding ?: return false
        val account = try { lease() } catch (cancelled: CancellationException) { throw cancelled } catch (_: Exception) { null }
        val same = account != null && try { sameOwner(account, current) }
            catch (cancelled: CancellationException) { throw cancelled } catch (_: Exception) { false }
        if (!same) {
            // Another account, context or membership: stop at once; the session is never rebound (BR-GPS-014).
            if (account != null) runCatching { service.interrupt(account, current.partition, current.sessionId, TrackingCause.OWNER_CHANGED) }
            detachLocked(TrackingCause.OWNER_CHANGED)
            return false
        }
        account!!
        try {
            val collecting = service.collecting(account, current.partition, current.sessionId)
            if (collecting == null) {
                // The trip finished or was refused, or the session left RECORDING elsewhere: follow, then stop listening.
                service.follow(account, current.partition, current.tripId)
                detachLocked(null)
                return false
            }
            if (stopIfRequired(account, current)) return false
            // The consumer may already have recorded this run's first approximate report.
            val permission = current.observe(collecting.precision)
            if (permission == LocationPermission.APPROXIMATE && collecting.precision == LocationPermission.PRECISE) {
                service.reduce(account, current.partition, current.sessionId)
                if (stopIfRequired(account, current)) return false
            }
            if (permission == LocationPermission.APPROXIMATE && current.precision == LocationPermission.PRECISE) {
                // One listener at a time: the precise subscription is replaced by the approximate one.
                platform.detach()
                val reduced = Binding(current.partition, current.sessionId, current.tripId, current.identity, current.membershipId,
                    current.enrollmentId, LocationPermission.APPROXIMATE, StationaryGuard(collecting.stationaryHours), current.organizationName, current.since)
                binding = reduced
                if (!platform.attach(LocationPermission.APPROXIMATE) { onFix(reduced, it) }) {
                    // EMP-GPS-010 (B-BR-EMP-544): the approximate listener was refused: interrupted, never left recording unseen.
                    binding = null
                    val cause = uncollected(account, current.partition, current.sessionId)
                    mutable.value = TrackingRuntimeState(active = false, accepted = accepted.get(), stoppedBy = cause)
                    publishActivity()
                    return false
                }
                mutable.value = mutable.value.copy(precision = LocationPermission.APPROXIMATE)
                publishActivity()
            }
            service.checkpoint(account, current.partition, current.sessionId, platform.bootId())
            // EMP-GPS-003: gaps are data (B-BR-EMP-505); due fixes leave in a batch and the queue is asked to deliver.
            val precision = binding?.precision ?: current.precision
            val opened = service.checkGap(account, current.partition, current.sessionId, platform.providerEnabled(precision),
                Instant.ofEpochMilli(platform.wallMillis()), platform.bootId())
            if (opened != null) { binding?.stationary?.reset(); mutable.value = mutable.value.copy(gap = opened.reason); publishActivity() }
            val action = service.prepareDispatch(account, current.partition, current.sessionId, clock(), live = false)
            if (action != Dispatch.IDLE) ready(Delivery(binding ?: return false, account, action))
            true
        } catch (cancelled: CancellationException) { throw cancelled } catch (_: EnterpriseLocalDenied) {
            detachLocked(TrackingCause.OWNER_CHANGED)
            false
        } catch (_: Exception) {
            // Retry I/O on the next tick only while still authorized. Otherwise recovery uses the checkpoint.
            val active = binding ?: return false
            val cause = stopCause(active) ?: return true
            detachLocked(cause)
            false
        }
    }

    override fun toString(): String = "EnterpriseTrackingCollector(redacted)"

    private companion object { const val INBOX = 256 }
}

/**
 * The process's tracking runtime (EDR-323): the visible-screen start gate and the one running collector, so the trip
 * screen can tell a live collector from a dead process (B-BR-EMP-499). Process memory only; never persisted.
 */
class TrackingRuntime(val gate: TrackingStartGate) {
    private val current = MutableStateFlow<TrackingCollector?>(null)
    var collector: TrackingCollector?
        get() = current.value
        set(value) { current.value = value }
    fun running(sessionId: String): Boolean = collector?.runningSessionId == sessionId
    /**
     * EMP-GPS-015 (B-BR-EMP-548): what every enterprise screen states: the running collector's activity, null when nothing
     * of this process listens. Never derived from a stored session or from the personal recorder.
     */
    @OptIn(ExperimentalCoroutinesApi::class)
    val activity: Flow<TrackingActivity?> = current.flatMapLatest { it?.activity ?: flowOf(null) }
    override fun toString(): String = "EnterpriseTrackingRuntime(redacted)"
}
