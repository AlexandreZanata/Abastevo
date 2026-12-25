package com.anpfuel.application.usecase.helpdesk

import com.anpfuel.application.port.HelpdeskAttachmentFiles
import com.anpfuel.domain.helpdesk.HelpdeskAttachment
import com.anpfuel.domain.helpdesk.HelpdeskError
import com.anpfuel.domain.helpdesk.HelpdeskException
import com.anpfuel.domain.helpdesk.HelpdeskFile
import com.anpfuel.domain.helpdesk.HelpdeskFileDeclaration
import com.anpfuel.domain.helpdesk.HelpdeskFileKind
import com.anpfuel.domain.helpdesk.HelpdeskFileState
import com.anpfuel.domain.helpdesk.HelpdeskGateway
import com.anpfuel.domain.helpdesk.HelpdeskRules
import com.anpfuel.domain.helpdesk.HelpdeskUpload
import com.anpfuel.domain.helpdesk.HelpdeskUploadPart
import io.mockk.coEvery
import io.mockk.mockk
import java.io.OutputStream
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.currentTime
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertArrayEquals
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

@OptIn(ExperimentalCoroutinesApi::class)
class UploadHelpdeskAttachmentTest {

    private val size = HelpdeskRules.PART_BYTES
    private val content = ByteArray(2 * size + 100) { (it % 251).toByte() }
    private val attachment = HelpdeskAttachment(
        path = "/private/video.mp4",
        kind = HelpdeskFileKind.RECORDING,
        bytes = content.size.toLong(),
        sha256 = "a".repeat(64),
        width = 720,
        height = 1600,
        durationMillis = 5_000,
    )

    private val files = object : HelpdeskAttachmentFiles {
        override suspend fun prepare(contentUri: String) = error("not used")
        override suspend fun prepareRecording(path: String) = error("not used")
        override fun newRecording() = error("not used")
        override suspend fun part(attachment: HelpdeskAttachment, offset: Long, length: Int): ByteArray =
            content.copyOfRange(offset.toInt(), offset.toInt() + length)
        override suspend fun download(file: HelpdeskFile, fetch: suspend (OutputStream) -> Unit) = error("not used")
        override suspend fun discard(path: String) = Unit
        override suspend fun clear() = Unit
    }

    /** A server that keeps the parts it received, as the contract describes. */
    private inner class Server {
        val received = sortedMapOf<Int, ByteArray>()
        val declarations = mutableListOf<HelpdeskFileDeclaration>()
        val statuses = ArrayDeque(listOf(HelpdeskFileState.READY))
        var failures = ArrayDeque<HelpdeskException>()
        var completed = 0
        var sends = 0

        val gateway: HelpdeskGateway = mockk {
            coEvery { reserve(any()) } answers {
                declarations += firstArg<HelpdeskFileDeclaration>()
                upload()
            }
            coEvery { sendPart(any(), any()) } answers {
                sends++
                failures.removeFirstOrNull()?.let { throw it }
                received[firstArg<String>().substringAfter("/parts/").substringBefore('?').toInt()] = secondArg()
            }
            coEvery { complete("file-1") } answers {
                if (received.size < 3) throw HelpdeskException(HelpdeskError.CONFLICT)
                completed++
                file(HelpdeskFileState.UPLOADED)
            }
            coEvery { status("file-1") } answers { file(statuses.removeFirstOrNull() ?: HelpdeskFileState.UPLOADED) }
        }

        fun upload() = HelpdeskUpload(
            fileId = "file-1",
            state = if (completed > 0) HelpdeskFileState.UPLOADED else HelpdeskFileState.RESERVED,
            parts = listOf(size, size, 100).mapIndexed { index, length ->
                val there = index in received
                HelpdeskUploadPart(index, length, there, if (there) null else "/v1/helpdesk/files/file-1/parts/$index?t=${declarations.size}")
            },
        )

        fun file(state: HelpdeskFileState) =
            HelpdeskFile("file-1", HelpdeskFileKind.RECORDING, state, content.size.toLong(), 720, 1600, 5_000)
    }

    private fun upload(server: Server) = UploadHelpdeskAttachment(server.gateway, files)

    @Test
    fun `sends every part, asks for processing and waits until the file is ready`() = runTest {
        val server = Server()
        server.statuses.addFirst(HelpdeskFileState.UPLOADED)
        val progress = mutableListOf<HelpdeskUploadProgress>()

        val result = upload(server)(attachment, "token-1", progress::add)

        assertEquals(HelpdeskFileState.READY, result.state)
        assertArrayEquals(content, server.received.values.reduce { all, part -> all + part })
        assertEquals(
            listOf(HelpdeskFileDeclaration("token-1", HelpdeskFileKind.RECORDING, content.size.toLong(), "a".repeat(64))),
            server.declarations,
        )
        assertEquals(listOf(0L, size.toLong(), 2L * size, content.size.toLong()), progress.takeWhile { !it.processing }.map { it.sentBytes })
        assertEquals(true, progress.last().processing)
    }

    @Test
    fun `B-BR-HELP-05 running again with the same token sends only what is missing`() = runTest {
        val server = Server()
        server.failures = ArrayDeque()
        server.received[0] = content.copyOfRange(0, size)

        upload(server)(attachment, "token-1")

        assertEquals(2, server.sends)
    }

    @Test
    fun `a broken connection stops the upload and keeps what arrived`() = runTest {
        val server = Server()
        server.failures = ArrayDeque(listOf(HelpdeskException(HelpdeskError.OFFLINE)))

        val error = runCatching { upload(server)(attachment, "token-1") }.exceptionOrNull() as HelpdeskException

        assertEquals(HelpdeskError.OFFLINE, error.error)
        assertEquals(0, server.completed)
    }

    @Test
    fun `an expired address is renewed with the same reservation`() = runTest {
        val server = Server()
        server.failures = ArrayDeque(listOf(HelpdeskException(HelpdeskError.LINK_EXPIRED)))

        val result = upload(server)(attachment, "token-1")

        assertEquals(HelpdeskFileState.READY, result.state)
        assertEquals(listOf("token-1", "token-1"), server.declarations.map { it.clientToken })
    }

    @Test
    fun `addresses that never work end the upload instead of looping`() = runTest {
        val server = Server()
        server.failures = ArrayDeque(List(20) { HelpdeskException(HelpdeskError.LINK_EXPIRED) })

        val error = runCatching { upload(server)(attachment, "token-1") }.exceptionOrNull() as HelpdeskException

        assertEquals(HelpdeskError.UNAVAILABLE, error.error)
        assertEquals(3, server.sends)
    }

    @Test
    fun `a busy server is asked again after the time it gave`() = runTest {
        val server = Server()
        server.failures = ArrayDeque(listOf(HelpdeskException(HelpdeskError.UNAVAILABLE, retryAfterSeconds = 7)))

        val result = upload(server)(attachment, "token-1")

        assertEquals(HelpdeskFileState.READY, result.state)
        assertEquals(4, server.sends)
        // Seven seconds for the busy answer, then one look at the processing.
        assertEquals(7_000L + UploadHelpdeskAttachment.PROCESSING_CHECK_MILLIS, currentTime)
    }

    @Test
    fun `an upload asked to slow down waits the time given, as for a busy server`() = runTest {
        val server = Server()
        server.failures = ArrayDeque(
            listOf(
                HelpdeskException(HelpdeskError.RATE_LIMITED, retryAfterSeconds = 9),
                HelpdeskException(HelpdeskError.RATE_LIMITED, retryAfterSeconds = 40),
            ),
        )

        val result = upload(server)(attachment, "token-1")

        assertEquals(HelpdeskFileState.READY, result.state)
        assertEquals(5, server.sends)
        // Never shorter than what was asked.
        assertEquals(9_000L + 40_000L + UploadHelpdeskAttachment.PROCESSING_CHECK_MILLIS, currentTime)
    }

    @Test
    fun `B-BR-HELP-05 a part that stays busy is tried with longer pauses for about 90 seconds`() = runTest {
        listOf(HelpdeskError.UNAVAILABLE, HelpdeskError.RATE_LIMITED).forEach { busy ->
            val server = Server()
            server.failures = ArrayDeque(List(20) { HelpdeskException(busy, retryAfterSeconds = 1) })
            val before = currentTime

            val error = runCatching { upload(server)(attachment, "token-1") }.exceptionOrNull() as HelpdeskException

            assertEquals(busy, error.error)
            // Pauses of 2, 4, 8, 16, 30 and the 30 that are left.
            assertEquals(7, server.sends)
            assertEquals(90_000L, currentTime - before)
        }
    }

    @Test
    fun `a wait longer than the patience is not waited out`() = runTest {
        val server = Server()
        server.failures = ArrayDeque(listOf(HelpdeskException(HelpdeskError.RATE_LIMITED, retryAfterSeconds = 600)))

        val error = runCatching { upload(server)(attachment, "token-1") }.exceptionOrNull() as HelpdeskException

        assertEquals(600L, error.retryAfterSeconds)
        assertEquals(1, server.sends)
        assertEquals(0L, currentTime)
    }

    @Test
    fun `a refusal without a time, or for full storage, is not waited out`() = runTest {
        listOf(
            HelpdeskException(HelpdeskError.RATE_LIMITED),
            HelpdeskException(HelpdeskError.STORAGE_FULL, retryAfterSeconds = 5),
        ).forEach { refusal ->
            val server = Server()
            server.failures = ArrayDeque(listOf(refusal))

            val error = runCatching { upload(server)(attachment, "token-1") }.exceptionOrNull() as HelpdeskException

            assertEquals(refusal.error, error.error)
            assertEquals(1, server.sends)
        }
        assertEquals(0L, currentTime)
    }

    @Test
    fun `a file that stays in processing is returned as such after a bounded wait`() = runTest {
        val server = Server()
        server.statuses.clear()

        val result = upload(server)(attachment, "token-1")

        assertEquals(HelpdeskFileState.UPLOADED, result.state)
        assertEquals(
            UploadHelpdeskAttachment.PROCESSING_CHECKS * UploadHelpdeskAttachment.PROCESSING_CHECK_MILLIS,
            currentTime,
        )
    }

    @Test
    fun `a file already past the upload is only asked for its state`() = runTest {
        val server = Server()
        server.completed = 1
        server.statuses.clear()
        server.statuses.add(HelpdeskFileState.REFUSED)

        val result = upload(server)(attachment, "token-1")

        assertEquals(HelpdeskFileState.REFUSED, result.state)
        assertEquals(0, server.sends)
    }
}
