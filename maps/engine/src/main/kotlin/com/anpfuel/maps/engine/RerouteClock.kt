package com.anpfuel.maps.engine

import com.anpfuel.domain.routing.GuidancePolicy

/** A matcher disagreement may precede an SDK rebuild, but cannot by itself replace the road geometry. */
internal class RerouteClock {
    var rebuilding = false
        private set
    private var since: Long? = null

    fun update(rebuild: Boolean, deviation: Boolean, nowNanos: Long): Boolean {
        if (!rebuild && !deviation) {
            reset()
            return false
        }
        rebuilding = rebuild
        val started = since ?: nowNanos.also { since = it }
        return GuidancePolicy.isRerouteExpired(started, nowNanos)
    }

    fun reset() {
        rebuilding = false
        since = null
    }
}
