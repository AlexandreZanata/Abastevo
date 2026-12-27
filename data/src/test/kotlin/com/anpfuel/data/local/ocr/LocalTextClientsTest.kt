package com.anpfuel.data.local.ocr

import android.content.Context
import com.google.mlkit.vision.text.TextRecognizer
import io.mockk.every
import io.mockk.mockk
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertSame
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.assertThrows

class LocalTextClientsTest {
    private val application = mockk<Context>()
    private val context = mockk<Context> { every { applicationContext } returns application }

    @Test fun concurrentFirstRequestsWaitForOneInitializationAndOwnSeparateClients() {
        val pool = Executors.newFixedThreadPool(4)
        val started = CountDownLatch(1)
        val release = CountDownLatch(1)
        val attempts = AtomicInteger()
        val opened = AtomicInteger()
        val clients = List(4) { mockk<TextRecognizer>() }
        val factory = LocalTextClients(
            initialize = {
                assertSame(application, it)
                attempts.incrementAndGet()
                started.countDown()
                assertTrue(release.await(5, TimeUnit.SECONDS))
            },
            client = { clients[opened.getAndIncrement()] },
        )
        assertEquals(0, attempts.get())
        try {
            val jobs = List(4) { pool.submit<TextRecognizer> { factory.open(context) } }
            assertTrue(started.await(5, TimeUnit.SECONDS))
            assertEquals(0, opened.get())
            release.countDown()
            assertEquals(clients.toSet(), jobs.map { it.get(5, TimeUnit.SECONDS) }.toSet())
            assertEquals(1, attempts.get())
        } finally {
            release.countDown()
            pool.shutdownNow()
        }
    }

    @Test fun aFailedInitializationCannotCreateAClientOrMarkTheSdkReady() {
        var attempts = 0
        var clients = 0
        val factory = LocalTextClients(
            initialize = { if (++attempts == 1) error("unavailable") },
            client = { clients++; mockk() },
        )
        assertThrows<IllegalStateException> { factory.open(context) }
        assertEquals(0, clients)
        factory.open(context)
        assertEquals(2, attempts)
        assertEquals(1, clients)
    }

    @Test fun aFailedClientDoesNotInitializeTheSdkTwice() {
        var attempts = 0
        var clients = 0
        val factory = LocalTextClients(
            initialize = { attempts++ },
            client = { if (++clients == 1) error("unavailable") else mockk() },
        )
        assertThrows<IllegalStateException> { factory.open(context) }
        factory.open(context)
        assertEquals(1, attempts)
        assertEquals(2, clients)
    }
}
