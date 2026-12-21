package com.anpfuel.data.local.media

import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.domain.community.DriverDirectory
import com.anpfuel.domain.community.DriverOwner
import com.anpfuel.domain.community.DriverPhoto
import com.anpfuel.domain.community.DriverPhotoReason
import com.anpfuel.domain.community.DriverPhotoReport
import com.anpfuel.domain.community.DriverProfile
import com.anpfuel.domain.community.DriverRanking
import java.io.File
import java.net.URLDecoder
import java.net.URLEncoder
import java.security.MessageDigest
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/** Read-only cached snapshot of the signed-in driver's public profile and photo bytes. */
data class CachedOwnerSnapshot(
    val profile: DriverProfile,
    val photoBytes: ByteArray?,
    val storedAtMillis: Long,
)

/** Privacy cleanup seam called by [com.anpfuel.data.repository.OwnerLocalErasure] on logout/erasure. */
fun interface DriverPhotoLocalErasure {
    fun clear()
}

/**
 * Account-scoped cache for driver profiles and photos:
 * - Public ranking photos use a bounded LRU memory cache with TTL to avoid repeat downloads.
 * - The signed-in owner's snapshot (`alias`, `hasPhoto`, `publicName`, JPEG bytes) is persisted
 *   atomically under `noBackupFilesDir` (never Auto Backed Up) so reopening Perfil displays the
 *   avatar immediately with zero network traffic while fresh.
 * - All entries are cleared on logout or account erasure via [clearAll].
 */
class DriverPhotoCache(
    private val directory: File?,
    private val clock: () -> Long = { System.currentTimeMillis() },
) {
    private val lock = Any()
    private val publicPhotos = object : LinkedHashMap<String, TimedBytes>(PUBLIC_LRU_MAX, 0.75f, true) {
        override fun removeEldestEntry(eldest: MutableMap.MutableEntry<String, TimedBytes>?): Boolean =
            size > PUBLIC_LRU_MAX
    }
    private var publicPhotoTotalBytes = 0L
    private var cachedOwner: CachedOwnerEntry? = null
    private var cachedRealOwner: RealOwnerEntry? = null
    private val _version = MutableStateFlow(0L)
    val version: StateFlow<Long> = _version.asStateFlow()

    private class TimedBytes(val bytes: ByteArray, val storedAtMillis: Long)
    private class CachedOwnerEntry(val accountId: String, val snapshot: CachedOwnerSnapshot)
    private class RealOwnerEntry(val accountId: String, val familyId: String, val owner: DriverOwner, val storedAtMillis: Long)

    fun getPublicPhoto(alias: String, nowMillis: Long = clock()): ByteArray? = synchronized(lock) {
        val entry = publicPhotos[alias] ?: return@synchronized null
        if (nowMillis - entry.storedAtMillis !in 0..PUBLIC_PHOTO_TTL_MILLIS) {
            publicPhotos.remove(alias)
            publicPhotoTotalBytes -= entry.bytes.size
            return@synchronized null
        }
        entry.bytes
    }

    fun putPublicPhoto(alias: String, bytes: ByteArray, nowMillis: Long = clock()) {
        if (bytes.isEmpty() || bytes.size > DriverPhoto.MAX_BYTES) return
        synchronized(lock) {
            val previous = publicPhotos.remove(alias)
            if (previous != null) publicPhotoTotalBytes -= previous.bytes.size
            publicPhotos[alias] = TimedBytes(bytes, nowMillis)
            publicPhotoTotalBytes += bytes.size
            val iterator = publicPhotos.entries.iterator()
            while (publicPhotoTotalBytes > PUBLIC_LRU_MAX_BYTES && iterator.hasNext()) {
                val removed = iterator.next()
                publicPhotoTotalBytes -= removed.value.bytes.size
                iterator.remove()
            }
            val ownerEntry = cachedOwner
            if (ownerEntry != null && ownerEntry.snapshot.profile.alias == alias && ownerEntry.snapshot.profile.hasPhoto) {
                val updated = ownerEntry.snapshot.copy(photoBytes = bytes)
                cachedOwner = CachedOwnerEntry(ownerEntry.accountId, updated)
                writeOwnerPhotoToDisk(ownerEntry.accountId, bytes)
                bumpVersionLocked()
            }
        }
    }

    fun evictPublicPhoto(alias: String) {
        synchronized(lock) {
            val removed = publicPhotos.remove(alias)
            if (removed != null) publicPhotoTotalBytes -= removed.bytes.size
        }
    }

    fun getOwnerSnapshot(accountId: String): CachedOwnerSnapshot? = synchronized(lock) {
        val mem = cachedOwner
        if (mem != null && mem.accountId == accountId) return@synchronized mem.snapshot
        val disk = readOwnerFromDisk(accountId) ?: return@synchronized null
        cachedOwner = CachedOwnerEntry(accountId, disk)
        disk
    }

    fun isOwnerFresh(accountId: String, nowMillis: Long = clock()): Boolean = synchronized(lock) {
        val snapshot = getOwnerSnapshot(accountId) ?: return@synchronized false
        (nowMillis - snapshot.storedAtMillis) in 0..OWNER_TTL_MILLIS
    }

    fun getRealOwnerIfFresh(accountId: String, familyId: String, nowMillis: Long = clock()): DriverOwner? = synchronized(lock) {
        val entry = cachedRealOwner ?: return@synchronized null
        if (entry.accountId != accountId || entry.familyId != familyId) return@synchronized null
        if (nowMillis - entry.storedAtMillis !in 0..OWNER_TTL_MILLIS) {
            cachedRealOwner = null
            return@synchronized null
        }
        entry.owner
    }

    fun putOwner(
        accountId: String,
        familyId: String?,
        owner: DriverOwner,
        photoBytes: ByteArray?,
        keepExistingPhotoBytes: Boolean = false,
        nowMillis: Long = clock(),
    ) {
        synchronized(lock) {
            val existing = cachedOwner?.takeIf { it.accountId == accountId }?.snapshot
            val resolvedBytes = when {
                !owner.profile.hasPhoto -> null
                photoBytes != null -> photoBytes
                keepExistingPhotoBytes && existing?.profile?.alias == owner.profile.alias -> existing.photoBytes
                else -> publicPhotos[owner.profile.alias]?.takeIf {
                    nowMillis - it.storedAtMillis in 0..PUBLIC_PHOTO_TTL_MILLIS
                }?.bytes
            }
            val snapshot = CachedOwnerSnapshot(owner.profile, resolvedBytes, nowMillis)
            cachedOwner = CachedOwnerEntry(accountId, snapshot)
            if (familyId != null) {
                cachedRealOwner = RealOwnerEntry(accountId, familyId, owner, nowMillis)
            }
            if (owner.profile.hasPhoto && resolvedBytes != null) {
                val prev = publicPhotos.remove(owner.profile.alias)
                if (prev != null) publicPhotoTotalBytes -= prev.bytes.size
                publicPhotos[owner.profile.alias] = TimedBytes(resolvedBytes, nowMillis)
                publicPhotoTotalBytes += resolvedBytes.size
                writeOwnerPhotoToDisk(accountId, resolvedBytes)
            } else if (!owner.profile.hasPhoto) {
                evictPublicPhotoLocked(owner.profile.alias)
                deleteOwnerPhotoFromDisk(accountId)
            }
            writeOwnerMetaToDisk(accountId, snapshot)
            bumpVersionLocked()
        }
    }

    fun clearAll() {
        synchronized(lock) {
            publicPhotos.clear()
            publicPhotoTotalBytes = 0L
            cachedOwner = null
            cachedRealOwner = null
            directory?.listFiles()?.forEach { runCatching { it.delete() } }
            bumpVersionLocked()
        }
    }

    private fun evictPublicPhotoLocked(alias: String) {
        val removed = publicPhotos.remove(alias)
        if (removed != null) publicPhotoTotalBytes -= removed.bytes.size
    }

    private fun bumpVersionLocked() {
        _version.value = _version.value + 1L
    }

    private fun hashKey(accountId: String): String =
        MessageDigest.getInstance("SHA-256")
            .digest(accountId.toByteArray(Charsets.UTF_8))
            .joinToString("") { "%02x".format(it) }

    private fun metaFile(accountId: String): File? = directory?.let { File(it, "${hashKey(accountId)}.meta") }
    private fun photoFile(accountId: String): File? = directory?.let { File(it, "${hashKey(accountId)}.jpg") }

    private fun writeAtomic(target: File, bytes: ByteArray) {
        val parent = target.parentFile ?: return
        if (!parent.exists() && !parent.mkdirs()) return
        val tmp = File(parent, "${target.name}.tmp")
        runCatching {
            tmp.writeBytes(bytes)
            if (!tmp.renameTo(target)) {
                target.writeBytes(bytes)
                tmp.delete()
            }
        }.onFailure {
            tmp.delete()
        }
    }

    private fun writeOwnerMetaToDisk(accountId: String, snapshot: CachedOwnerSnapshot) {
        val file = metaFile(accountId) ?: return
        val encoded = buildString {
            appendLine(enc(accountId))
            appendLine(enc(snapshot.profile.alias))
            appendLine(snapshot.profile.contributions)
            appendLine(snapshot.profile.hasPhoto)
            appendLine(snapshot.profile.publicName?.let(::enc).orEmpty())
            appendLine(snapshot.storedAtMillis)
        }.toByteArray(Charsets.UTF_8)
        writeAtomic(file, encoded)
    }

    private fun writeOwnerPhotoToDisk(accountId: String, bytes: ByteArray) {
        val file = photoFile(accountId) ?: return
        writeAtomic(file, bytes)
    }

    private fun deleteOwnerPhotoFromDisk(accountId: String) {
        runCatching { photoFile(accountId)?.delete() }
    }

    private fun readOwnerFromDisk(accountId: String): CachedOwnerSnapshot? {
        val meta = metaFile(accountId)?.takeIf { it.isFile } ?: return null
        val lines = runCatching { meta.readLines(Charsets.UTF_8) }.getOrNull() ?: return null
        if (lines.size < 6) return null
        val storedAccount = runCatching { dec(lines[0]) }.getOrNull() ?: return null
        if (storedAccount != accountId) return null
        val alias = runCatching { dec(lines[1]) }.getOrNull() ?: return null
        val contributions = lines[2].toLongOrNull() ?: return null
        val hasPhoto = lines[3].toBooleanStrictOrNull() ?: return null
        val publicName = lines[4].takeIf { it.isNotEmpty() }?.let { runCatching { dec(it) }.getOrNull() }
        val storedAt = lines[5].toLongOrNull() ?: return null
        val bytes = if (hasPhoto) {
            photoFile(accountId)?.takeIf { it.isFile && it.length() in 1..DriverPhoto.MAX_BYTES.toLong() }
                ?.let { runCatching { it.readBytes() }.getOrNull() }
        } else {
            null
        }
        return CachedOwnerSnapshot(
            profile = DriverProfile(alias = alias, contributions = contributions, hasPhoto = hasPhoto, publicName = publicName),
            photoBytes = bytes,
            storedAtMillis = storedAt,
        )
    }

    private fun enc(value: String): String = URLEncoder.encode(value, Charsets.UTF_8.name())
    private fun dec(value: String): String = URLDecoder.decode(value, Charsets.UTF_8.name())

    companion object {
        const val PUBLIC_LRU_MAX = 40
        const val PUBLIC_LRU_MAX_BYTES = 2 * 1024 * 1024L
        const val PUBLIC_PHOTO_TTL_MILLIS = 10 * 60_000L
        const val OWNER_TTL_MILLIS = 30 * 60_000L
    }
}

/**
 * Wraps [DriverDirectory] with TTL caching and single-flight request deduplication
 * so Perfil and Comunidade do not issue redundant `/me` or `/photo` calls.
 */
class CachedDriverDirectory(
    private val remote: DriverDirectory,
    private val cache: DriverPhotoCache,
    private val sessions: AuthSessionStore,
    private val clock: () -> Long = { System.currentTimeMillis() },
) : DriverDirectory {
    private val photoMutex = Mutex()
    private val inFlightPhotos = mutableMapOf<String, CompletableDeferred<ByteArray>>()
    private val ownerMutex = Mutex()
    private val inFlightOwners = mutableMapOf<String, CompletableDeferred<DriverOwner>>()

    override suspend fun ranking(query: DriverRanking): List<DriverProfile> =
        remote.ranking(query).also { items ->
            items.forEach { profile ->
                if (!profile.hasPhoto) cache.evictPublicPhoto(profile.alias)
            }
        }

    override suspend fun profile(driver: DriverProfile): DriverProfile =
        remote.profile(driver).also { loaded ->
            if (!loaded.hasPhoto) cache.evictPublicPhoto(loaded.alias)
        }

    override suspend fun photo(driver: DriverProfile): ByteArray {
        val now = clock()
        cache.getPublicPhoto(driver.alias, now)?.let { return it }
        val (deferred, isLeader) = photoMutex.withLock {
            inFlightPhotos[driver.alias]?.let { return@withLock it to false }
            val created = CompletableDeferred<ByteArray>()
            inFlightPhotos[driver.alias] = created
            created to true
        }
        if (!isLeader) return deferred.await()
        return try {
            val bytes = remote.photo(driver)
            cache.putPublicPhoto(driver.alias, bytes, clock())
            deferred.complete(bytes)
            bytes
        } catch (t: Throwable) {
            deferred.completeExceptionally(t)
            throw t
        } finally {
            photoMutex.withLock {
                if (inFlightPhotos[driver.alias] === deferred) inFlightPhotos.remove(driver.alias)
            }
        }
    }

    override suspend fun mine(): DriverOwner {
        val session = sessions.load()
        val now = clock()
        if (session != null) {
            cache.getRealOwnerIfFresh(session.accountId, session.familyId, now)?.let { return it }
        }
        val key = session?.let { "${it.accountId}:${it.familyId}" } ?: return remote.mine()
        val (deferred, isLeader) = ownerMutex.withLock {
            inFlightOwners[key]?.let { return@withLock it to false }
            val created = CompletableDeferred<DriverOwner>()
            inFlightOwners[key] = created
            created to true
        }
        if (!isLeader) return deferred.await()
        return try {
            val owner = remote.mine()
            val currentSession = sessions.load()
            if (currentSession != null && currentSession.accountId == session.accountId) {
                cache.putOwner(
                    accountId = currentSession.accountId,
                    familyId = currentSession.familyId,
                    owner = owner,
                    photoBytes = null,
                    keepExistingPhotoBytes = true,
                    nowMillis = clock(),
                )
            }
            deferred.complete(owner)
            owner
        } catch (t: Throwable) {
            deferred.completeExceptionally(t)
            throw t
        } finally {
            ownerMutex.withLock {
                if (inFlightOwners[key] === deferred) inFlightOwners.remove(key)
            }
        }
    }

    override suspend fun publish(owner: DriverOwner, photo: DriverPhoto): DriverOwner {
        val updated = remote.publish(owner, photo)
        val session = sessions.load()
        if (session != null) {
            cache.putOwner(
                accountId = session.accountId,
                familyId = session.familyId,
                owner = updated,
                photoBytes = photo.jpeg(),
                keepExistingPhotoBytes = false,
                nowMillis = clock(),
            )
        }
        return updated
    }

    override suspend fun remove(owner: DriverOwner): DriverOwner {
        val updated = remote.remove(owner)
        val session = sessions.load()
        if (session != null) {
            cache.putOwner(
                accountId = session.accountId,
                familyId = session.familyId,
                owner = updated,
                photoBytes = null,
                keepExistingPhotoBytes = false,
                nowMillis = clock(),
            )
        }
        return updated
    }

    override suspend fun report(driver: DriverProfile, reason: DriverPhotoReason): DriverPhotoReport =
        remote.report(driver, reason)
}
