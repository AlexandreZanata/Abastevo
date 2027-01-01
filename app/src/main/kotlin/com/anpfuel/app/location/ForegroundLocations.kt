package com.anpfuel.app.location

import android.content.Context
import com.anpfuel.app.AppLocationLeases

internal enum class LocationConsumer { GUIDANCE, TRACKING }

/** Immutable and short-lived. A provider object never crosses this boundary. */
internal class PositionSample(
    val latitude: Double,
    val longitude: Double,
    val accuracy: Float?,
    val speed: Float?,
    val bearing: Float?,
    val altitude: Double?,
    val time: Long,
    val elapsedRealtimeNanos: Long,
    val mock: Boolean,
) {
    override fun toString() = "PositionSample(redacted)"
}

internal enum class PositionMode(val intervalMillis: Long) {
    GUIDE(1_000), SHARED(1_000), RECORD(AppLocationLeases.RECORD_MILLIS), COARSE(5_000), PERSONAL(2_000),
}

internal interface PositionSource {
    fun available(mode: PositionMode): Boolean
    fun listen(mode: PositionMode, onStatus: (Boolean) -> Unit, onPoint: (PositionSample) -> Unit): AutoCloseable?
}

/**
 * One live foreground subscription for directions and an explicitly authorized recording.
 * Switching the sampling rate retires the previous callback before asking the provider again.
 * A coarse grant is never upgraded to meet another consumer's needs. No replay or storage.
 */
internal class ForegroundLocations(private val source: PositionSource) {
    private class Client(
        val mode: PositionMode,
        val status: (Boolean) -> Unit,
        val accept: (PositionSample) -> Unit,
    ) {
        var lastNanos: Long? = null
    }

    private val leases = AppLocationLeases()
    private val clients = mutableMapOf<LocationConsumer, Client>()
    private var registration: AutoCloseable? = null
    private var mode: PositionMode? = null
    private var epoch = 0L

    fun guide(status: (Boolean) -> Unit, accept: (PositionSample) -> Unit): AutoCloseable? =
        acquire(LocationConsumer.GUIDANCE, Client(PositionMode.GUIDE, status, accept))

    fun record(precise: Boolean, accept: (PositionSample) -> Unit): AutoCloseable? =
        acquire(LocationConsumer.TRACKING, Client(if (precise) PositionMode.RECORD else PositionMode.COARSE, {}, accept))

    fun canGuide(): Boolean = source.available(PositionMode.GUIDE)

    fun canRecord(precise: Boolean): Boolean =
        source.available(if (precise) PositionMode.RECORD else PositionMode.COARSE)

    @Synchronized private fun acquire(consumer: LocationConsumer, client: Client): AutoCloseable? {
        if (consumer in clients || !source.available(client.mode)) return null
        if (clients.isNotEmpty() && (mode == PositionMode.COARSE || client.mode == PositionMode.COARSE)) return null
        clients[consumer] = client
        val consumers = leases.acquire(consumer)
        val requested = if (consumers.size == 2) PositionMode.SHARED else client.mode
        if (!select(requested)) {
            release(consumer, client)
            return null
        }
        return AutoCloseable { release(consumer, client) }
    }

    @Synchronized private fun release(consumer: LocationConsumer, client: Client) {
        if (clients[consumer] !== client) return
        clients.remove(consumer)
        if (leases.release(consumer)) {
            retire()
        } else {
            val remaining = clients.values.single()
            if (!select(remaining.mode)) remaining.status(false)
        }
    }

    private fun retire() {
        ++epoch
        mode = null
        registration?.close()
        registration = null
    }

    private fun select(next: PositionMode): Boolean {
        if (next == mode && registration != null) return true
        retire()
        val generation = epoch
        val subscription = source.listen(
            next,
            { enabled -> dispatchStatus(generation, enabled) },
            { sample -> dispatch(generation, sample) },
        ) ?: return false
        registration = subscription
        mode = next
        return true
    }

    @Synchronized private fun dispatchStatus(generation: Long, enabled: Boolean) {
        for (consumer in leases.activeConsumers) {
            if (epoch != generation || registration == null) return
            clients[consumer]?.status?.invoke(enabled)
        }
    }

    @Synchronized private fun dispatch(generation: Long, sample: PositionSample) {
        for (consumer in leases.activeConsumers) {
            if (epoch != generation || registration == null) return
            val client = clients[consumer] ?: continue
            val previous = client.lastNanos
            if (consumer == LocationConsumer.TRACKING && previous != null &&
                sample.elapsedRealtimeNanos - previous < client.mode.intervalMillis * 1_000_000L) continue
            client.lastNanos = sample.elapsedRealtimeNanos
            client.accept(sample)
        }
    }

    companion object {
        private var instance: ForegroundLocations? = null

        @Synchronized fun forApp(context: Context): ForegroundLocations =
            instance ?: ForegroundLocations(AndroidPositionSource(context.applicationContext)).also { instance = it }
    }
}
