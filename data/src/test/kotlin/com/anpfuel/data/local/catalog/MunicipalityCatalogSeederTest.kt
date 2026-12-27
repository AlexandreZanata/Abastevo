package com.anpfuel.data.local.catalog

import android.content.Context
import android.content.res.AssetManager
import com.anpfuel.data.local.dao.MunicipalityCatalogDao
import com.anpfuel.domain.exception.DomainException
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.every
import io.mockk.mockk
import io.mockk.verify
import java.io.ByteArrayInputStream
import java.util.concurrent.atomic.AtomicReference
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.runBlocking
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.Assertions.assertNotSame
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class MunicipalityCatalogSeederTest {
    private val assetManager = mockk<AssetManager>()
    private val context = mockk<Context> { every { assets } returns assetManager }
    private val catalog = mockk<MunicipalityCatalogDao>()
    private val seeder = MunicipalityCatalogSeeder(context, mockk(), catalog, mockk())

    @Test
    fun emptyCatalogReadsOffTheCallingThreadAndRejectsIncompleteDataBeforeWriting() {
        coEvery { catalog.count() } returns 0
        val caller = Thread.currentThread()
        val reader = AtomicReference<Thread>()
        val stream = object : ByteArrayInputStream("[]".toByteArray()) {
            override fun read(buffer: ByteArray, offset: Int, length: Int): Int {
                reader.compareAndSet(null, Thread.currentThread())
                return super.read(buffer, offset, length)
            }
        }
        every { assetManager.open(IbgeMunicipalityAsset.assetFileName()) } returns stream

        val error = assertThrows(DomainException::class.java) { runBlocking { seeder.seedIfEmpty() } }

        assertNotNull(reader.get())
        assertNotSame(caller, reader.get())
        assertTrue(error.message.orEmpty().contains("BR-016"))
        coVerify(exactly = 0) { catalog.insertAll(any()) }
    }

    @Test
    fun cancellationDuringAssetLoadPropagatesWithoutWriting() {
        coEvery { catalog.count() } returns 0
        every { assetManager.open(IbgeMunicipalityAsset.assetFileName()) } throws CancellationException("cancelled")

        assertThrows(CancellationException::class.java) { runBlocking { seeder.seedIfEmpty() } }

        coVerify(exactly = 0) { catalog.insertAll(any()) }
    }

    @Test
    fun populatedCatalogSkipsAssetAccess() {
        coEvery { catalog.count() } returns 1

        runBlocking { seeder.seedIfEmpty() }

        verify(exactly = 0) { context.assets }
    }
}
