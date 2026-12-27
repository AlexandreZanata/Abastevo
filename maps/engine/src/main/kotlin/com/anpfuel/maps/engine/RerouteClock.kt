package com.anpfuel.maps.engine

import com.anpfuel.domain.routing.GuidancePolicy
import com.anpfuel.domain.routing.NavigationFixPolicy

/** A matcher disagreement may precede an SDK rebuild, but cannot by itself replace the road geometry. */
internal class RerouteClock {
    var rebuilding = false
        private set
    var pauseForDeviation = false
        private set
    private var replacementBound = false
    val needsGeometry: Boolean get() = rebuilding && !replacementBound
    private var previousPercent: Double? = null
    private var since: Long? = null
    private var firstConfirmation = 0L
    private var lastConfirmation = 0L
    private var confirmations = 0

    fun update(
        rebuild: Boolean,
        deviation: Boolean,
        nowNanos: Long,
        onRoute: Boolean = false,
        nativePercent: Double? = null,
        stationary: Boolean = false,
    ): Boolean {
        // The SDK retains OnRoute while counting missed fixes. Its unrounded
        // completion percentage must also advance to overrule a deviation.
        val before = previousPercent
        val advanced = nativePercent != null && nativePercent in 0.0..100.0 &&
            (before == null || nativePercent > before)
        if (onRoute && advanced) previousPercent = nativePercent
        if (!deviation || !onRoute || rebuild || !advanced) {
            confirmations = 0
        } else {
            if (confirmations == 0 || nowNanos - lastConfirmation !in 1..NavigationFixPolicy.MAX_AGE_NANOS) {
                firstConfirmation = nowNanos
                confirmations = 0
            }
            lastConfirmation = nowNanos
            confirmations++
        }
        // A stopped car makes no progress to confirm. Trust the SDK while it keeps the car on the route.
        val held = stationary && onRoute && !rebuild
        pauseForDeviation = deviation && !held &&
            (confirmations < 3 || nowNanos - firstConfirmation < CONFIRMATION_WINDOW_NANOS)
        // Rebuilds can pass through RouteNotStarted before the next OnRoute.
        rebuilding = rebuild || (rebuilding && !onRoute)
        if (onRoute) replacementBound = false
        if (!rebuilding && !pauseForDeviation) {
            since = null
            return false
        }
        val started = since ?: nowNanos.also { since = it }
        return GuidancePolicy.isRerouteExpired(started, nowNanos)
    }

    fun interrupt() { confirmations = 0 }

    fun replacementReceived() {
        replacementBound = true
        previousPercent = null
        interrupt()
    }

    fun reset() {
        replacementBound = false
        previousPercent = null
        rebuilding = false
        pauseForDeviation = false
        confirmations = 0
        since = null
    }

    private companion object {
        const val CONFIRMATION_WINDOW_NANOS = 2_000_000_000L
    }
}
