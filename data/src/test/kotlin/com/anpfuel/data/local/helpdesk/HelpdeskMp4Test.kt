package com.anpfuel.data.local.helpdesk

import java.io.ByteArrayOutputStream
import java.io.DataOutputStream
import java.io.File
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.io.TempDir

class HelpdeskMp4Test {

    @TempDir
    lateinit var folder: File

    private fun box(kind: String, size: Int = 8): ByteArray = ByteArrayOutputStream().also { bytes ->
        DataOutputStream(bytes).apply {
            writeInt(size)
            write(kind.toByteArray(Charsets.ISO_8859_1))
            write(ByteArray(size - 8))
        }
    }.toByteArray()

    private fun accepts(vararg boxes: ByteArray): Boolean {
        val file = File(folder, "video.mp4")
        file.writeBytes(boxes.fold(ByteArray(0)) { all, box -> all + box })
        return HelpdeskMp4.accepts(file)
    }

    @Test
    fun `B-BR-HELP-03 accepts the box layout of phone recordings`() {
        assertTrue(accepts(box("ftyp", 24), box("moov", 64), box("mdat", 128)))
        assertTrue(accepts(box("ftyp", 24), box("free"), box("mdat", 128), box("udta", 16), box("moov", 64)))
    }

    @Test
    fun `refuses what the server would refuse`() {
        assertFalse(accepts(box("moov"), box("mdat")))
        assertFalse(accepts(box("free"), box("ftyp"), box("moov"), box("mdat")))
        assertFalse(accepts(box("ftyp"), box("moov"), box("moov"), box("mdat")))
        assertFalse(accepts(box("ftyp"), box("moov")))
        // Fragmented recordings.
        assertFalse(accepts(box("ftyp"), box("moov"), box("moof"), box("mdat")))
        assertFalse(accepts(box("ftyp"), box("moov"), box("mdat"), ByteArray(3)))
        assertFalse(accepts(box("ftyp"), box("moov"), byteArrayOf(0, 0, 1, 0) + "mdat".toByteArray()))
        assertFalse(accepts())
    }
}
