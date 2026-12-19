package com.anpfuel.domain.enterprise.attachment

import java.io.ByteArrayOutputStream

/*
 * EMP-DOC-004 (B-BR-EMP-451, EDR-407): a receipt JPEG leaves the device without its metadata. The walk mirrors the
 * server's segment walk (orgmedia, evidence media): segments are consumed by their declared length, a scan runs to
 * the next marker other than a stuffed byte or a restart, and the image ends at the first end-of-image marker. Image
 * segments are copied byte for byte; no pixel is decoded or encoded.
 */
object ReceiptMetadata {
    private const val MARKER = 0xff
    private const val EOI = 0xd9
    private const val SOS = 0xda
    private const val APP0 = 0xe0
    private const val APP1 = 0xe1
    private const val APP2 = 0xe2
    private const val APP14 = 0xee
    private const val APP15 = 0xef
    private const val COM = 0xfe
    private const val ORIENTATION_TAG = 0x0112
    private const val SHORT_TYPE = 3
    private val EXIF = byteArrayOf(0x45, 0x78, 0x69, 0x66, 0, 0)
    private val ICC_PROFILE = "ICC_PROFILE".toByteArray(Charsets.US_ASCII) + byteArrayOf(0)

    /**
     * [jpeg] without application segments other than JFIF, the ICC profile and the Adobe segment, without comments
     * and without anything after the first end-of-image marker; an EXIF orientation other than 1 is written back
     * alone. Null when the segments cannot be walked. [jpeg] itself is never changed.
     */
    fun strip(jpeg: ByteArray): ByteArray? {
        val n = jpeg.size
        if (n < 4 || jpeg.u(0) != MARKER || jpeg.u(1) != 0xd8) return null
        val out = ByteArrayOutputStream(n)
        out.write(jpeg, 0, 2)
        var i = 2
        var scanned = false
        var orientationSeen = false
        while (true) {
            if (i >= n || jpeg.u(i) != MARKER) return null
            val start = i
            while (i < n && jpeg.u(i) == MARKER) i++
            if (i >= n) return null
            val marker = jpeg.u(i++)
            if (marker == EOI) {
                if (!scanned) return null
                out.write(jpeg, start, i - start)
                return out.toByteArray()
            }
            if (marker == 0xd8 || marker == 0x01 || marker in 0xd0..0xd7) {
                out.write(jpeg, start, i - start)
                continue
            }
            if (i + 1 >= n) return null
            val length = (jpeg.u(i) shl 8) or jpeg.u(i + 1)
            if (length < 2 || i + length > n) return null
            val payload = i + 2
            val end = i + length
            when {
                marker == SOS -> {
                    val next = scanEnd(jpeg, end) ?: return null
                    out.write(jpeg, start, next - start)
                    scanned = true
                    i = next
                    continue
                }
                marker == APP1 && !orientationSeen && jpeg.startsWith(EXIF, payload, end) -> {
                    orientationSeen = true
                    orientation(jpeg, payload + EXIF.size, end)?.let { out.write(orientationOnly(it)) }
                }
                keeps(marker, jpeg, payload, end) -> out.write(jpeg, start, end - start)
            }
            i = end
        }
    }

    private fun keeps(marker: Int, jpeg: ByteArray, payload: Int, end: Int): Boolean = when (marker) {
        APP0, APP14 -> true
        APP2 -> jpeg.startsWith(ICC_PROFILE, payload, end)
        COM -> false
        else -> marker !in APP0..APP15
    }

    /** Where the entropy-coded data that starts at [from] ends: the next real marker, fill bytes included. */
    private fun scanEnd(jpeg: ByteArray, from: Int): Int? {
        var k = from
        while (k < jpeg.size) {
            if (jpeg.u(k) != MARKER) { k++; continue }
            if (k + 1 >= jpeg.size) return null
            val next = jpeg.u(k + 1)
            if (next == 0 || next in 0xd0..0xd7) { k += 2; continue }
            return k
        }
        return null
    }

    /** The IFD0 orientation of the TIFF block in [from, end), when it is a valid value other than upright. */
    private fun orientation(jpeg: ByteArray, from: Int, end: Int): Int? {
        if (end - from < 8) return null
        val little = when {
            jpeg.u(from) == 0x49 && jpeg.u(from + 1) == 0x49 -> true
            jpeg.u(from) == 0x4d && jpeg.u(from + 1) == 0x4d -> false
            else -> return null
        }
        fun u16(at: Int): Int = if (little) jpeg.u(at) or (jpeg.u(at + 1) shl 8) else (jpeg.u(at) shl 8) or jpeg.u(at + 1)
        fun u32(at: Int): Long = if (little) u16(at).toLong() or (u16(at + 2).toLong() shl 16) else (u16(at).toLong() shl 16) or u16(at + 2).toLong()
        if (u16(from + 2) != 42) return null
        val ifd = from + u32(from + 4)
        if (ifd + 2 > end) return null
        val count = u16(ifd.toInt())
        val first = ifd.toInt() + 2
        if (first + count.toLong() * 12 > end) return null
        for (index in 0 until count) {
            val entry = first + index * 12
            if (u16(entry) != ORIENTATION_TAG) continue
            if (u16(entry + 2) != SHORT_TYPE || u32(entry + 4) != 1L) return null
            return u16(entry + 8).takeIf { it in 2..8 }
        }
        return null
    }

    /** A big-endian EXIF APP1 that holds the orientation and nothing else. */
    private fun orientationOnly(value: Int): ByteArray = byteArrayOf(
        0xff.toByte(), APP1.toByte(), 0, 34, *EXIF,
        0x4d, 0x4d, 0, 42, 0, 0, 0, 8,
        0, 1, 0x01, 0x12, 0, SHORT_TYPE.toByte(), 0, 0, 0, 1, 0, value.toByte(), 0, 0,
        0, 0, 0, 0,
    )

    private fun ByteArray.u(at: Int): Int = this[at].toInt() and 0xff
    private fun ByteArray.startsWith(prefix: ByteArray, from: Int, end: Int): Boolean =
        end - from >= prefix.size && prefix.indices.all { this[from + it] == prefix[it] }
}
