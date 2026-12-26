package com.anpfuel.maps.engine

/** Readiness callbacks belong to one host generation, including after dispatch. */
internal class MapReadyCallbacks {
    private var generation = 0L
    private data class Entry(val host: Long, val failure: () -> Unit, val ready: () -> Unit)
    private val pending = mutableListOf<Entry>()

    @Synchronized
    fun add(failure: () -> Unit = {}, callback: () -> Unit) {
        pending += Entry(generation, failure, callback)
    }

    @Synchronized
    fun take(success: Boolean = true): List<() -> Unit> {
        val current = pending.toList()
        pending.clear()
        return current.map { entry ->
            { deliver(entry.host, if (success) entry.ready else entry.failure) }
        }
    }

    @Synchronized
    fun invalidate() {
        generation++
        pending.clear()
    }

    @Synchronized
    private fun deliver(owner: Long, callback: () -> Unit) {
        if (owner == generation) callback()
    }
}
