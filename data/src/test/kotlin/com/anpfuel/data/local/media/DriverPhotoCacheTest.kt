package com.anpfuel.data.local.media

import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.domain.community.DriverDirectory
import com.anpfuel.domain.community.DriverOwner
import com.anpfuel.domain.community.DriverPhoto
import com.anpfuel.domain.community.DriverPhotoReason
import com.anpfuel.domain.community.DriverPhotoReport
import com.anpfuel.domain.community.DriverProfile
import com.anpfuel.domain.community.DriverRanking
import com.anpfuel.domain.portable.PortableAuth
import java.nio.file.Files
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertArrayEquals
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class DriverPhotoCacheTest {
    private class FakeOwner(override val profile: DriverProfile) : DriverOwner

    private class FakeSessionStore(var current: PortableAuth.Session?) : AuthSessionStore {
        override fun save(session: PortableAuth.Session) { current = session }
        override fun load(): PortableAuth.Session? = current
        override fun clear() { current = null }
    }

    @Test
    fun `photo requests are cached and concurrent calls coalesce into one remote fetch`() = runTest {
        val fetches = AtomicInteger(0)
        val payload = byteArrayOf(1, 2, 3, 4)
        val driver = DriverProfile("abcd-1234-ef56", 12, hasPhoto = true, publicName = "Alex")
        val remote = object : DriverDirectory {
            override suspend fun ranking(query: DriverRanking) = listOf(driver)
            override suspend fun profile(driver: DriverProfile) = driver
            override suspend fun photo(driver: DriverProfile): ByteArray {
                fetches.incrementAndGet()
                delay(20)
                return payload
            }
            override suspend fun mine(): DriverOwner = FakeOwner(driver)
            override suspend fun publish(owner: DriverOwner, photo: DriverPhoto): DriverOwner = owner
            override suspend fun remove(owner: DriverOwner): DriverOwner = owner
            override suspend fun report(driver: DriverProfile, reason: DriverPhotoReason) = DriverPhotoReport.RECEIVED
        }
        var now = 1_000L
        val dir = Files.createTempDirectory("driver-cache-test").toFile()
        try {
            val cache = DriverPhotoCache(dir) { now }
            val cached = CachedDriverDirectory(remote, cache, FakeSessionStore(null)) { now }

            val first = async { cached.photo(driver) }
            val second = async { cached.photo(driver) }
            assertArrayEquals(payload, first.await())
            assertArrayEquals(payload, second.await())
            assertEquals(1, fetches.get())

            // Repeat read within TTL serves from memory without hitting remote.
            assertArrayEquals(payload, cached.photo(driver))
            assertEquals(1, fetches.get())

            // Advancing past TTL triggers one fresh fetch.
            now += DriverPhotoCache.PUBLIC_PHOTO_TTL_MILLIS + 1
            assertArrayEquals(payload, cached.photo(driver))
            assertEquals(2, fetches.get())
        } finally {
            dir.deleteRecursively()
        }
    }

    @Test
    fun `owner snapshot persists on disk, updates on publish and remove, and clears on logout`() = runTest {
        val mineCalls = AtomicInteger(0)
        val photoCalls = AtomicInteger(0)
        val initialProfile = DriverProfile("alex-1234-5678", 5, hasPhoto = false, publicName = "Alexandre")
        val withPhoto = initialProfile.copy(hasPhoto = true)
        val remote = object : DriverDirectory {
            override suspend fun ranking(query: DriverRanking) = emptyList<DriverProfile>()
            override suspend fun profile(driver: DriverProfile) = driver
            override suspend fun photo(driver: DriverProfile): ByteArray {
                photoCalls.incrementAndGet()
                return byteArrayOf(9, 8, 7)
            }
            override suspend fun mine(): DriverOwner {
                mineCalls.incrementAndGet()
                return FakeOwner(initialProfile)
            }
            override suspend fun publish(owner: DriverOwner, photo: DriverPhoto): DriverOwner = FakeOwner(withPhoto)
            override suspend fun remove(owner: DriverOwner): DriverOwner = FakeOwner(initialProfile)
            override suspend fun report(driver: DriverProfile, reason: DriverPhotoReason) = DriverPhotoReport.RECEIVED
        }
        val session = PortableAuth.Session("fam-1", "acct-1", "access", "refresh", 3_600, 86_400)
        val store = FakeSessionStore(session)
        val now = 5_000L
        val dir = Files.createTempDirectory("driver-owner-cache").toFile()
        try {
            val cache = DriverPhotoCache(dir) { now }
            val cached = CachedDriverDirectory(remote, cache, store) { now }

            val owner = cached.mine()
            assertEquals(1, mineCalls.get())
            // Cached repeat read hits memory and skips remote.
            cached.mine()
            assertEquals(1, mineCalls.get())
            assertFalse(cache.getOwnerSnapshot("acct-1")!!.profile.hasPhoto)

            // Cold instance restores owner metadata from disk with zero API calls.
            val coldCache = DriverPhotoCache(dir) { now }
            assertEquals("alex-1234-5678", coldCache.getOwnerSnapshot("acct-1")?.profile?.alias)
            assertTrue(coldCache.isOwnerFresh("acct-1", now))

            // Publish writes the uploaded JPEG straight into cache with zero extra GET /photo.
            val uploaded = byteArrayOf(0xFF.toByte(), 0xD8.toByte(), 0xFF.toByte(), 0xD9.toByte())
            cached.publish(owner, DriverPhoto(uploaded, 90, 0.99))
            assertEquals(0, photoCalls.get())
            assertArrayEquals(uploaded, cache.getOwnerSnapshot("acct-1")?.photoBytes)
            assertArrayEquals(uploaded, cached.photo(withPhoto))
            assertEquals(0, photoCalls.get())

            // Remove clears both disk bytes and public cache.
            cached.remove(FakeOwner(withPhoto))
            val afterRemove = cache.getOwnerSnapshot("acct-1")
            assertNotNull(afterRemove)
            assertFalse(afterRemove!!.profile.hasPhoto)
            assertNull(afterRemove.photoBytes)
            assertNull(cache.getPublicPhoto("alex-1234-5678", now))

            // Account erasure wipes all cached state and files.
            cache.clearAll()
            assertNull(cache.getOwnerSnapshot("acct-1"))
            assertEquals(0, dir.listFiles().orEmpty().size)
        } finally {
            dir.deleteRecursively()
        }
    }
}
