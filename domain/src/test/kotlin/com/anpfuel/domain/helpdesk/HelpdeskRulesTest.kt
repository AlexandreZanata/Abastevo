package com.anpfuel.domain.helpdesk

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class HelpdeskRulesTest {

    @Test
    fun `B-BR-HELP-02 keeps line breaks and removes control and reordering characters`() {
        assertEquals("first line\nsecond line", HelpdeskRules.cleanBody("  first\u0007 line\nsecond\u202e line \u200b\r\n"))
        assertEquals("a b", HelpdeskRules.cleanBody("a\tb"))
        // The zero-width joiner stays, or emoji sequences break apart.
        assertEquals("\uD83D\uDC68\u200D\uD83D\uDCBB", HelpdeskRules.cleanBody("\uD83D\uDC68\u200D\uD83D\uDCBB"))
        assertEquals("one two three", HelpdeskRules.cleanSubject("  one\n two   three "))
    }

    @Test
    fun `B-BR-HELP-02 bounds the subject and the message by code points`() {
        assertFalse(HelpdeskRules.isSubject("abc"))
        assertFalse(HelpdeskRules.isSubject("a      b"))
        assertTrue(HelpdeskRules.isSubject("abcd"))
        assertTrue(HelpdeskRules.isSubject("\uD83D\uDE97".repeat(120)))
        assertFalse(HelpdeskRules.isSubject("a".repeat(121)))
        assertFalse(HelpdeskRules.isBody(" \n "))
        assertTrue(HelpdeskRules.isBody("a".repeat(4000)))
        assertFalse(HelpdeskRules.isBody("a".repeat(4001)))
        assertEquals("\uD83D\uDE97\uD83D\uDE97", HelpdeskRules.clip("\uD83D\uDE97".repeat(3), 2))
        assertEquals("ab", HelpdeskRules.clip("ab", 2))
    }

    @Test
    fun `B-BR-HELP-03 a picture is scaled only when it passes a side or pixel limit`() {
        assertEquals(1080 to 2400, HelpdeskRules.pictureSize(1080, 2400))
        val (width, height) = HelpdeskRules.pictureSize(8000, 6000)
        assertTrue(width.toLong() * height <= HelpdeskRules.MAX_PICTURE_PIXELS)
        assertEquals(4.0 / 3.0, width.toDouble() / height, 0.01)
        val (long, short) = HelpdeskRules.pictureSize(20_000, 400)
        assertEquals(HelpdeskRules.MAX_PICTURE_SIDE, long)
        assertTrue(short in 1..400)
    }

    @Test
    fun `B-BR-HELP-09 the recording frame is small, even to encoders and keeps the proportion`() {
        for ((screenWidth, screenHeight) in listOf(1080 to 2400, 1440 to 3200, 720 to 1600, 2560 to 1600, 320 to 480)) {
            val (width, height) = HelpdeskRules.recordingFrame(screenWidth, screenHeight)
            assertEquals(0, width % 16, "$screenWidth x $screenHeight")
            assertEquals(0, height % 16, "$screenWidth x $screenHeight")
            assertTrue(minOf(width, height) <= 720)
            assertTrue(maxOf(width, height) <= 1920)
            assertEquals(screenWidth.toDouble() / screenHeight, width.toDouble() / height, 0.06)
        }
    }

    private val video = HelpdeskVideo(
        durationMillis = 30_000,
        videoTypes = listOf("video/avc"),
        audioTypes = listOf("audio/mp4a-latm"),
        width = 1080,
        height = 2400,
    )

    @Test
    fun `B-BR-HELP-03 a recording is H264 or HEVC with optional AAC and at most 90 seconds`() {
        assertNull(HelpdeskRules.refusalOf(video))
        assertNull(HelpdeskRules.refusalOf(video.copy(videoTypes = listOf("video/hevc"), audioTypes = emptyList())))
        // Encoders round the last frame up.
        assertNull(HelpdeskRules.refusalOf(video.copy(durationMillis = 90_900)))
        assertEquals(HelpdeskRefusal.TOO_LONG, HelpdeskRules.refusalOf(video.copy(durationMillis = 92_000)))
        assertEquals(HelpdeskRefusal.UNREADABLE, HelpdeskRules.refusalOf(video.copy(durationMillis = 0)))
        listOf(
            video.copy(videoTypes = listOf("video/x-vnd.on2.vp9")),
            video.copy(videoTypes = emptyList()),
            video.copy(videoTypes = listOf("video/avc", "video/avc")),
            video.copy(audioTypes = listOf("audio/opus")),
            video.copy(audioTypes = listOf("audio/mp4a-latm", "audio/mp4a-latm")),
            video.copy(width = 8000),
            video.copy(height = 0),
        ).forEach { assertEquals(HelpdeskRefusal.NOT_SUPPORTED, HelpdeskRules.refusalOf(it), it.toString()) }
    }

    private fun part(index: Int, length: Int, received: Boolean = false, url: String? = "/u$index") =
        HelpdeskUploadPart(index, length, received, url)

    private fun upload(vararg parts: HelpdeskUploadPart) =
        HelpdeskUpload("file", HelpdeskFileState.RESERVED, parts.toList())

    @Test
    fun `B-BR-HELP-05 only the parts the server does not have are sent`() {
        val size = HelpdeskRules.PART_BYTES
        val answer = upload(part(0, size, received = true, url = null), part(1, size), part(2, 10))

        assertEquals(listOf(1, 2), HelpdeskRules.partsToSend(answer, 2L * size + 10).map { it.index })
    }

    @Test
    fun `an answer that does not cover the file is refused`() {
        val size = HelpdeskRules.PART_BYTES
        val bytes = size + 10L
        listOf(
            upload(part(0, size)),
            upload(part(0, size), part(1, 11)),
            upload(part(1, 10), part(0, size)),
            upload(part(0, size), part(1, 10, url = null)),
        ).forEach { answer ->
            val error = assertThrows(HelpdeskException::class.java) { HelpdeskRules.partsToSend(answer, bytes) }
            assertEquals(HelpdeskError.INVALID, error.error)
        }
    }

    @Test
    fun `failures carry a stable code and no address`() {
        assertEquals("helpdesk.rate-limited", HelpdeskException(HelpdeskError.RATE_LIMITED, 30).message)
        assertEquals("helpdesk.attachment-refused", HelpdeskAttachmentRefused(HelpdeskRefusal.TOO_LONG).message)
    }

    @Test
    fun `an open report is read again after 30 seconds, later after failures`() {
        assertEquals(listOf(30_000L, 60_000L, 120_000L, 120_000L), (0..3).map(HelpdeskRules::refreshWaitMillis))
    }
}
