package com.anpfuel.maps.engine

import com.anpfuel.domain.routing.NavigationFix
import com.anpfuel.domain.routing.NavigationFixPolicy
import com.anpfuel.domain.routing.NavigationProgress
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay

/** Main-thread session. Only the read-only, speech-free snapshot crosses threads. */
internal class GuidanceContinuity {
    private class Snapshot(val timestamp: Long, val progress: NavigationProgress)

    @Volatile private var snapshot: Snapshot? = null
    private var interruption = 0L
    private var lastFix: NavigationFix? = null
    private var displaced: NavigationFix? = null
    private var agreeing = 0

    /** The last accepted fix replaced a wrong or frozen position instead of continuing from it. */
    var relocated = false
        private set
    private var completed = 0.0
    private var roadOrigin: Double? = 0.0
    private var tripOrigin = 0.0

    fun accept(fix: NavigationFix, nowNanos: Long): Boolean {
        val previous = lastFix
        relocated = !NavigationFixPolicy.acceptsGuidance(fix, nowNanos, previous)
        if (relocated && !confirmsDisplacement(fix, nowNanos)) {
            relocated = false
            interrupt()
            return false
        }
        displaced = null
        if (previous != null && nowNanos - previous.elapsedRealtimeNanos > NavigationFixPolicy.MAX_AGE_NANOS) {
            interrupt()
        }
        lastFix = fix
        return true
    }

    /** A lone jump or alternating positions never agree. An unusable sample does not count. */
    private fun confirmsDisplacement(fix: NavigationFix, nowNanos: Long): Boolean {
        val reference = lastFix ?: return false
        if (fix.elapsedRealtimeNanos <= reference.elapsedRealtimeNanos ||
            !NavigationFixPolicy.acceptsGuidance(fix, nowNanos, null)) return false
        val before = displaced
        if (before != null && fix.elapsedRealtimeNanos <= before.elapsedRealtimeNanos) return false
        val agrees = before != null &&
            fix.elapsedRealtimeNanos - before.elapsedRealtimeNanos <= NavigationFixPolicy.MAX_AGE_NANOS &&
            NavigationFixPolicy.acceptsGuidance(fix, nowNanos, before)
        agreeing = if (agrees) agreeing + 1 else 1
        displaced = fix
        return agreeing >= RELOCATION_FIXES
    }

    /**
     * The pinned SDK posts routing work from a worker back to Main. Reading
     * inside the JNI submission call necessarily observes the previous fix.
     * Give that queue a turn without blocking Main or relying on a visible
     * surface. The SDK has no per-fix acknowledgement. Keep the read inside
     * the first 200 ms extrapolation period under normal scheduling.
     */
    suspend fun awaitNativeUpdate(
        fix: NavigationFix,
        ready: () -> Boolean = { true },
        clock: () -> Long,
    ): Boolean {
        val epoch = interruption
        fun current() = lastFix === fix && interruption == epoch
        try {
            // A moving fix can still be in flight after one window. Sample
            // only progress while waiting. A stopped car or quantized SDK
            // position can legitimately stay unchanged, so bound the wait.
            for (attempt in 1..4) {
                delay(40L)
                if (!current()) return false
                if (!hasFreshFix(clock())) {
                    interrupt()
                    return false
                }
                if (ready()) break
            }
        } catch (cancelled: CancellationException) {
            if (current()) interrupt()
            throw cancelled
        }
        return current()
    }

    fun hasFreshFix(nowNanos: Long): Boolean {
        val accepted = lastFix ?: return false
        return nowNanos - accepted.elapsedRealtimeNanos in 0..NavigationFixPolicy.MAX_AGE_NANOS
    }

    /**
     * Drops the pending read and the visible snapshot. The next accepted fix
     * keeps its cue: the SDK creates it on request from the current position.
     */
    fun interrupt() {
        interruption++
        snapshot = null
    }

    fun replacement() {
        interrupt()
        // The first projection on a new road can already be part-way along it.
        roadOrigin = null
    }

    fun pause(progress: NavigationProgress, revision: Long, recoverable: Boolean): GuidanceFeed {
        interrupt()
        return GuidanceFeed(
            progress = progress.copy(
                completionPercent = completed, turnMeters = 0.0, direction = "UNKNOWN",
                nextStreet = "", notifications = emptyList(),
            ),
            routeRevision = revision,
            deviation = true,
            rerouteRecoverable = recoverable,
        )
    }

    fun publish(progress: NavigationProgress, matchedPercent: Double?): NavigationProgress? {
        val timestamp = checkNotNull(lastFix).elapsedRealtimeNanos
        val native = progress.completionPercent
        // Validate before changing the monotonic floor. One NaN would otherwise
        // make every later maxOf return NaN until the service stopped.
        if (native !in 0.0..100.0 || progress.seconds < 0 ||
            progress.remainingMeters !in 0.0..Double.MAX_VALUE ||
            progress.turnMeters !in 0.0..Double.MAX_VALUE) {
            interrupt()
            return null
        }
        val matched = matchedPercent?.takeIf { it in 0.0..100.0 }
        if (matched != null && roadOrigin == null) {
            roadOrigin = matched
            tripOrigin = maxOf(completed, native)
        }
        val origin = roadOrigin
        val estimate = if (matched == null || origin == null || origin >= 100.0) {
            native
        } else {
            tripOrigin + (100.0 - tripOrigin) * (matched - origin) / (100.0 - origin)
        }
        completed = maxOf(completed, estimate.coerceIn(0.0, 100.0))
        val visible = progress.copy(completionPercent = completed)
        snapshot = Snapshot(timestamp, visible.copy(notifications = emptyList()))
        return visible
    }

    fun read(nowNanos: Long): NavigationProgress? {
        val current = snapshot ?: return null
        return current.progress.takeIf { nowNanos - current.timestamp in 0..NavigationFixPolicy.MAX_AGE_NANOS }
    }

    fun reset() {
        interruption++
        snapshot = null
        lastFix = null
        displaced = null
        relocated = false
        completed = 0.0
        roadOrigin = 0.0
        tripOrigin = 0.0
    }

    private companion object {
        const val RELOCATION_FIXES = 3
    }
}
