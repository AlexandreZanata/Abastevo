package com.anpfuel.app.ui.helpdesk

import com.anpfuel.domain.helpdesk.HelpdeskError
import com.anpfuel.domain.helpdesk.HelpdeskException
import com.anpfuel.domain.helpdesk.HelpdeskFile
import com.anpfuel.domain.helpdesk.HelpdeskGateway
import javax.inject.Inject
import javax.inject.Singleton
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.Semaphore
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.sync.withPermit
import kotlinx.coroutines.withContext

/**
 * The small copies of the pictures of reports, in memory only and by file identifier, because the
 * address changes on every read. They leave with the other helpdesk data of the account
 * ([HelpdeskDrafts.forget]). Two are fetched at a time; a tile that waits and leaves the screen gives
 * up its turn, and a copy already on its way arrives and is kept. A failure only leaves the neutral
 * tile; a file the server failed to give twice is not asked for again until everything is dropped.
 */
@Singleton
class HelpdeskThumbnails @Inject constructor(private val gateway: HelpdeskGateway) {

    /** [bytes] is null for a file that a later address cannot give either. */
    private class Kept(val bytes: ByteArray?)

    private val turns = Semaphore(AT_ONCE)
    private val running = HashMap<String, Mutex>()
    private val failures = HashMap<String, Int>()
    private val kept = object : LinkedHashMap<String, Kept>(16, 0.75f, true) {
        override fun removeEldestEntry(eldest: MutableMap.MutableEntry<String, Kept>): Boolean = size > KEEP
    }

    /** Changes when everything is dropped, so that a copy still on its way is not kept. */
    private var round = 0

    /** The copy of [file], fetched now if needed. Call it only for a tile on the screen or about to be. */
    suspend fun of(file: HelpdeskFile): ByteArray? {
        // Taken before any waiting: a fetch still in line when everything is dropped must not run.
        val since = current()
        find(file.id)?.let { return it.bytes }
        val address = file.thumbnailUrl ?: return null
        return lockOf(file.id).withLock {
            // A second tile of the same file takes what the first one brought, without waiting for a turn.
            val found = find(file.id)
            if (found != null) found.bytes
            else turns.withPermit {
                if (since != current()) null else withContext(NonCancellable) { fetch(file.id, address, since) }
            }
        }
    }

    @Synchronized
    fun clear() {
        round++
        kept.clear()
        running.clear()
        failures.clear()
    }

    private suspend fun fetch(id: String, address: String, since: Int): ByteArray? {
        val bytes = try {
            gateway.thumbnail(address)
        } catch (error: HelpdeskException) {
            // A link that ran out or a connection that dropped says nothing about the file: not counted.
            if (error.error == HelpdeskError.LINK_EXPIRED || error.error == HelpdeskError.OFFLINE) return null
            val missing = error.error == HelpdeskError.NOT_FOUND || error.error == HelpdeskError.INVALID
            if (!missing && !failedForGood(id, since)) return null
            null
        }
        return keep(id, bytes, since)
    }

    @Synchronized
    private fun find(id: String): Kept? = kept[id]

    @Synchronized
    private fun current(): Int = round

    @Synchronized
    private fun lockOf(id: String): Mutex = running.getOrPut(id) { Mutex() }

    @Synchronized
    private fun failedForGood(id: String, since: Int): Boolean {
        if (since != round) return false
        val count = (failures[id] ?: 0) + 1
        failures[id] = count
        return count >= TRIES
    }

    @Synchronized
    private fun keep(id: String, bytes: ByteArray?, since: Int): ByteArray? {
        if (since != round) return null
        kept[id] = Kept(bytes)
        return bytes
    }

    private companion object {
        const val AT_ONCE = 2
        const val TRIES = 2

        /** At most this many copies of 64 KiB stay in memory. */
        const val KEEP = 60
    }
}
