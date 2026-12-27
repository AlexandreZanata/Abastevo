package com.anpfuel.app.ui.map

import java.io.ByteArrayOutputStream
import java.io.IOException
import java.io.InputStream
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.runBlocking
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class SavedDocumentTest {
    private val payload = "abc".encodeToByteArray()

    @Test fun acceptsExactLimitAndKeepsIoOffCallerThread() = runBlocking {
        val caller = Thread.currentThread()
        val result = SavedDocument.read(3) {
            assertNotSame(caller, Thread.currentThread())
            payload.inputStream()
        }
        assertArrayEquals(payload, result)
    }

    @Test fun rejectsMissingEmptyAndOverLimit() = runBlocking {
        assertNull(SavedDocument.read(3) { null })
        assertNull(SavedDocument.read(3) { byteArrayOf().inputStream() })
        assertNull(SavedDocument.read(2) { payload.inputStream() })
    }

    @Test fun rejectsFailedPartialReadAndCloses() = runBlocking {
        var closed = false
        val source = object : InputStream() {
            var first = true
            override fun read(): Int = if (first) { first = false; 1 } else throw IOException()
            override fun close() { closed = true }
        }
        assertNull(SavedDocument.read(20) { source })
        assertTrue(closed)
    }

    @Test fun writesAndClosesBeforeSuccess() = runBlocking {
        var closed = false
        val output = object : ByteArrayOutputStream() {
            override fun close() { closed = true }
        }
        assertTrue(SavedDocument.write(payload) { output })
        assertTrue(closed)
        assertArrayEquals(payload, output.toByteArray())
    }

    @Test fun rejectsMissingDestinationAndWriteOrCloseFailure() = runBlocking {
        assertFalse(SavedDocument.write(payload) { null })
        assertFalse(SavedDocument.write(payload) {
            object : ByteArrayOutputStream() {
                override fun write(bytes: ByteArray) = throw IOException()
            }
        })
        assertFalse(SavedDocument.write(payload) {
            object : ByteArrayOutputStream() {
                override fun close() = throw IOException()
            }
        })
    }

    @Test fun neverConsumesCancellation() {
        assertThrows(CancellationException::class.java) {
            runBlocking { SavedDocument.write(payload) { throw CancellationException() } }
        }
    }
}
