package com.anpfuel.maps.engine

/**
 * B-BR-MAP-NATIVE-SYNC-01. The package repository serializes publications. Only Main changes
 * this state. Never wait on a publisher from Main: the publisher also returns to Main to finish.
 */
internal class MapPublicationGate {
    private val waiting = MapReadyCallbacks()
    @Volatile var publishing = false
        private set

    fun begin(busy: Boolean, detach: () -> Boolean): Boolean {
        if (publishing || busy) return false
        publishing = true
        // A throwing detach may have changed native storage. The publisher's finally must recover it.
        val accepted = detach()
        if (!accepted) publishing = false
        return accepted
    }

    fun defer(onFailure: () -> Unit, start: () -> Unit): Boolean {
        if (!publishing) return false
        waiting.add(onFailure, start)
        return true
    }

    fun detachHost() = waiting.invalidate()

    fun finish(restore: () -> Boolean): Boolean {
        // afterActivation also runs if the publisher was rejected during native construction.
        if (!publishing) return true
        var restored = false
        try {
            restored = restore()
            return restored
        } finally {
            publishing = false
            waiting.take(success = restored).forEach { it() }
        }
    }
}
