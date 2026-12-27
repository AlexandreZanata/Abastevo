package com.anpfuel.maps.engine

/** One main-thread lookup. CoMaps can finish normally with partial results at its soft deadline. */
internal class OfflineSearchSession(
    private val now: () -> Long,
    private val nextTicket: () -> Long,
    private val launch: (Long) -> Boolean,
    private val schedule: (Long, Runnable) -> Boolean,
    private val unschedule: (Runnable) -> Unit,
    private val detach: (Boolean) -> Unit,
    private val deliver: (List<MapSearchResult>) -> Unit,
) {
    private val started = now()
    private var requested = started
    private var paused = false
    private var active: Long? = null
    private var snapshot = emptyList<MapSearchResult>()
    private var fallback: List<MapSearchResult>? = null
    private val timeout = Runnable {
        val previous = fallback
        if (active != null && previous != null) finish(previous, cancelNative = true)
    }

    fun start(): Boolean {
        if (request()) return true
        close(cancelNative = false)
        return false
    }

    private fun request(): Boolean {
        val ticket = nextTicket()
        active = ticket
        requested = now()
        return launch(ticket)
    }

    fun update(ticket: Long, results: List<MapSearchResult>) {
        // Every update replaces the previous snapshot, including an empty one.
        if (ticket == active) snapshot = results.toList()
    }

    fun end(ticket: Long) {
        if (ticket != active) return
        val previous = fallback
        val elapsed = now() - started
        if (previous != null) {
            val useFirst = elapsed >= RETURN_BY_MS || snapshot.size < previous.size
            finish(if (useFirst) previous else snapshot)
            return
        }

        val slow = now() - requested >= SDK_BUDGET_MS
        if (!slow || elapsed > RETURN_BY_MS - SDK_BUDGET_MS || snapshot.size >= SDK_LIMIT) {
            finish(snapshot)
            return
        }

        // Retry once with a fresh ticket. Do not concatenate speculative updates
        // or let a stalled second search consume the UI's full 30-second deadline.
        val first = snapshot
        fallback = first
        snapshot = emptyList()
        if (!schedule(RETURN_BY_MS - elapsed, timeout) || !request()) finish(first)
    }

    /** The maps are being replaced. What the running lookup still reports is not an answer. */
    fun pause() {
        if (active == null) return
        val previous = fallback
        if (previous != null) return finish(previous, cancelNative = true)
        // A ticket that was never launched: every pending callback is late now.
        active = nextTicket()
        snapshot = emptyList()
        paused = true
    }

    /** Repeats a paused lookup. When it cannot start, the caller's own deadline reports the failure. */
    fun resume() {
        if (!paused || active == null) return
        paused = false
        request()
    }

    fun cancel() {
        if (active != null) close(cancelNative = true)
    }

    private fun finish(results: List<MapSearchResult>, cancelNative: Boolean = false) {
        close(cancelNative)
        deliver(results)
    }

    private fun close(cancelNative: Boolean) {
        active = null
        if (fallback != null) unschedule(timeout)
        detach(cancelNative)
    }

    private companion object {
        // Pinned CoMaps libs/search/search_params.hpp, Everywhere mode.
        const val SDK_BUDGET_MS = 8_000L
        const val SDK_LIMIT = 30
        const val RETURN_BY_MS = 28_000L
    }
}

/** The reference point is also passed to search when the viewport is unavailable. */
internal inline fun launchOfflineLookup(setViewport: () -> Unit, submit: () -> Boolean): Boolean {
    try {
        setViewport()
    } catch (_: RuntimeException) {
        // The optional viewport hint must not veto a valid query.
    }
    return try {
        submit()
    } catch (_: RuntimeException) {
        false
    }
}
