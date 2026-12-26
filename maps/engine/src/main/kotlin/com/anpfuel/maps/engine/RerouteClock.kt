package com.anpfuel.maps.engine

import com.anpfuel.domain.routing.GuidancePolicy

/** A matcher disagreement may precede an SDK rebuild, but cannot by itself replace the road geometry. */
internal class RerouteClock {
    var rebuilding = false
        private set
    var pauseForDeviation = false
        private set
    private var since: Long? = null
    private var firstConfirmation = 0L
    private var lastConfirmation = 0L
    private var confirmations = 0

    fun update(rebuild: Boolean, deviation: Boolean, nowNanos: Long, onRoute: Boolean = false): Boolean {
        // The SDK sees the raw fix. A series of positive OnRoute responses
        // outranks a stale matcher projection, never a native reroute.
        if (!deviation || !onRoute || rebuild) {
            confirmations = 0
        } else {
            if (confirmations == 0 || nowNanos - lastConfirmation !in 1..CONFIRMATION_WINDOW_NANOS) {
                firstConfirmation = nowNanos
                confirmations = 0
            }
            lastConfirmation = nowNanos
            confirmations++
        }
        pauseForDeviation = deviation &&
            (confirmations < 3 || nowNanos - firstConfirmation < CONFIRMATION_WINDOW_NANOS)
        rebuilding = rebuild
        if (!rebuild && !pauseForDeviation) {
            since = null
            return false
        }
        val started = since ?: nowNanos.also { since = it }
        return GuidancePolicy.isRerouteExpired(started, nowNanos)
    }

    fun reset() {
        rebuilding = false
        pauseForDeviation = false
        confirmations = 0
        since = null
    }

    private companion object {
        const val CONFIRMATION_WINDOW_NANOS = 2_000_000_000L
    }
}
