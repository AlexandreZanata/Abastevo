package com.anpfuel.maps.engine

import com.anpfuel.domain.routing.NavigationFix
import com.anpfuel.domain.routing.NavigationFixPolicy
import com.anpfuel.domain.routing.NavigationProgress

/** Main-thread session. Only the read-only, speech-free snapshot crosses threads. */
internal class GuidanceContinuity {
    private class Snapshot(val timestamp: Long, val progress: NavigationProgress)

    @Volatile private var snapshot: Snapshot? = null
    private var lastFix: NavigationFix? = null
    private var muteNext = false
    private var completed = 0.0
    private var roadOrigin: Double? = 0.0
    private var tripOrigin = 0.0

    fun accept(fix: NavigationFix, nowNanos: Long): Boolean {
        val previous = lastFix
        if (!NavigationFixPolicy.acceptsGuidance(fix, nowNanos, previous)) {
            interrupt()
            return false
        }
        if (previous != null && nowNanos - previous.elapsedRealtimeNanos > NavigationFixPolicy.MAX_AGE_NANOS) {
            interrupt()
        }
        lastFix = fix
        return true
    }

    fun hasFreshFix(nowNanos: Long): Boolean {
        val accepted = lastFix ?: return false
        return nowNanos - accepted.elapsedRealtimeNanos in 0..NavigationFixPolicy.MAX_AGE_NANOS
    }

    fun interrupt() {
        snapshot = null
        muteNext = true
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
        val visible = progress.copy(
            completionPercent = completed,
            notifications = if (muteNext) emptyList() else progress.notifications,
        )
        muteNext = false
        snapshot = Snapshot(timestamp, visible.copy(notifications = emptyList()))
        return visible
    }

    fun read(nowNanos: Long): NavigationProgress? {
        val current = snapshot ?: return null
        return current.progress.takeIf { nowNanos - current.timestamp in 0..NavigationFixPolicy.MAX_AGE_NANOS }
    }

    fun reset() {
        snapshot = null
        lastFix = null
        muteNext = false
        completed = 0.0
        roadOrigin = 0.0
        tripOrigin = 0.0
    }
}
