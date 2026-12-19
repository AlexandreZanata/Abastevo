package com.anpfuel.app.push

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/** Joins and leaves the FCM topic. Both throw when the call fails. */
interface WeekNoticeTopicClient {
    suspend fun join()
    suspend fun leave()
}

/** When this device last joined the topic; kept out of OS backup. */
interface WeekNoticeTopicState {
    fun joinedAtMillis(): Long?
    fun setJoinedAtMillis(value: Long?)
}

/**
 * B-BR-NOTIF-07: the device is on the new-week topic only while Android lets
 * the app post notifications. Called at every start and foreground return; a
 * failed call changes nothing and the next check retries it. Joining again
 * every week keeps the membership alive if FCM rotated the token unnoticed.
 */
class WeekNoticeTopic(
    val configured: Boolean,
    private val canPost: () -> Boolean,
    private val client: WeekNoticeTopicClient,
    private val state: WeekNoticeTopicState,
    private val nowMillis: () -> Long = System::currentTimeMillis,
) {
    private val mutex = Mutex()

    /** True when this process may receive topic messages. */
    fun mayReceive(): Boolean = configured && state.joinedAtMillis() != null

    /** True while the device should be on the topic. */
    fun wanted(): Boolean = configured && canPost()

    suspend fun reconcile() = mutex.withLock {
        val joinedAt = state.joinedAtMillis()
        val now = nowMillis()
        val wanted = wanted()
        try {
            when {
                wanted && (joinedAt == null || now < joinedAt || now - joinedAt >= REJOIN_AFTER_MILLIS) -> {
                    client.join()
                    state.setJoinedAtMillis(now)
                }
                !wanted && joinedAt != null -> {
                    client.leave()
                    state.setJoinedAtMillis(null)
                }
            }
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            // Offline or Play services unavailable: try again at the next check.
        }
    }

    /**
     * FCM issued a new token, whose topics start empty. Joining creates the
     * first token, so a token right after a join needs nothing more.
     */
    suspend fun tokenChanged() {
        mutex.withLock {
            val joinedAt = state.joinedAtMillis()
            if (joinedAt != null && nowMillis() - joinedAt !in 0..TOKEN_AFTER_JOIN_MILLIS) state.setJoinedAtMillis(0L)
        }
        reconcile()
    }

    companion object {
        const val REJOIN_AFTER_MILLIS = 7L * 24 * 60 * 60 * 1000
        const val TOKEN_AFTER_JOIN_MILLIS = 2L * 60 * 1000
    }
}
