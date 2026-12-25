package com.anpfuel.data.local.helpdesk

import android.content.Context
import io.mockk.every
import io.mockk.mockk
import java.io.File
import java.nio.file.Files
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class HelpdeskFileStoreTest {

    private val cache: File = Files.createTempDirectory("helpdesk-store-test").toFile()
    private val context = mockk<Context> { every { cacheDir } returns cache }

    @AfterEach
    fun tearDown() {
        cache.deleteRecursively()
    }

    @Test
    fun `B-BR-HELP-10 a new run removes every copy the earlier one left, however recent`() {
        val directory = File(cache, "helpdesk").apply { mkdirs() }
        val left = listOf("screen-a.mp4", "picture-b.jpg", "video-c.mp4", "view-d.mp4")
            .map { File(directory, it).apply { writeText("left behind") } }
        val other = File(cache, "other").apply { writeText("not the helpdesk") }

        HelpdeskFileStore(context).removeLeftovers()

        left.forEach { assertFalse(it.exists(), it.name) }
        assertTrue(other.exists())
    }

    @Test
    fun `a first run has nothing to remove`() {
        HelpdeskFileStore(context).removeLeftovers()

        assertFalse(File(cache, "helpdesk").exists())
    }
}
