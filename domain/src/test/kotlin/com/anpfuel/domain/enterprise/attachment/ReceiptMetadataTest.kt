package com.anpfuel.domain.enterprise.attachment

import org.junit.jupiter.api.Assertions.assertArrayEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

/**
 * EMP-DOC-004 (B-BR-EMP-451, EDR-450): a receipt JPEG loses every metadata segment, location included, and keeps
 * its image segments byte for byte. The expected bytes are written out by hand, not produced by the code under test.
 */
class ReceiptMetadataTest {
    private fun bytes(vararg values: Int): ByteArray = ByteArray(values.size) { values[it].toByte() }
    private fun ascii(text: String): ByteArray = text.toByteArray(Charsets.US_ASCII)
    private fun segment(marker: Int, payload: ByteArray): ByteArray =
        bytes(0xff, marker, (payload.size + 2) shr 8, (payload.size + 2) and 0xff) + payload
    private fun contains(haystack: ByteArray, needle: ByteArray): Boolean =
        (0..haystack.size - needle.size).any { start -> needle.indices.all { haystack[start + it] == needle[it] } }

    private val soi = bytes(0xff, 0xd8)
    private val eoi = bytes(0xff, 0xd9)
    private val jfif = segment(0xe0, ascii("JFIF") + bytes(0, 1, 1, 0, 0, 1, 0, 1, 0, 0))
    private val icc = segment(0xe2, ascii("ICC_PROFILE") + bytes(0, 1, 1) + ByteArray(16) { 3 })
    private val adobe = segment(0xee, ascii("Adobe") + bytes(0, 100, 0, 0, 0, 0, 1))
    private val dqt = segment(0xdb, ByteArray(65) { if (it == 0) 0 else 1 })
    private val sof = segment(0xc0, bytes(8, 0, 16, 0, 16, 1, 1, 0x11, 0))
    private val dht = segment(0xc4, bytes(0) + ByteArray(16) { if (it == 0) 1 else 0 } + bytes(0))
    private val sos = segment(0xda, bytes(1, 1, 0, 0, 63, 0))
    /** Entropy data with a stuffed 0xFF and a restart marker, which belong to the scan. */
    private val scan = bytes(0x12, 0x34, 0xff, 0x00, 0x56, 0xff, 0xd0, 0x78)
    private val image = dqt + sof + dht + sos + scan + eoi

    /** The secret place: latitude 25° 25' 42" written as three rationals. */
    private val place = bytes(0, 0, 0, 25, 0, 0, 0, 1, 0, 0, 0, 25, 0, 0, 0, 1, 0, 0, 0, 42, 0, 0, 0, 1)

    /** A big-endian EXIF with an orientation and a GPS IFD holding [place]. */
    private fun exifWithGps(orientation: Int): ByteArray {
        val tiff = ascii("MM") + bytes(0, 42, 0, 0, 0, 8) +
            bytes(0, 2) +
            bytes(0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, orientation, 0, 0) +
            bytes(0x88, 0x25, 0, 4, 0, 0, 0, 1, 0, 0, 0, 38) +
            bytes(0, 0, 0, 0) +
            bytes(0, 1) +
            bytes(0, 2, 0, 5, 0, 0, 0, 3, 0, 0, 0, 56) +
            bytes(0, 0, 0, 0) +
            place
        return segment(0xe1, ascii("Exif") + bytes(0, 0) + tiff)
    }

    /** What the cleaned file carries: the orientation alone, big-endian. */
    private fun orientationOnly(orientation: Int): ByteArray = bytes(
        0xff, 0xe1, 0, 34, 0x45, 0x78, 0x69, 0x66, 0, 0,
        0x4d, 0x4d, 0, 42, 0, 0, 0, 8,
        0, 1, 0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, orientation, 0, 0,
        0, 0, 0, 0,
    )

    private fun strip(input: ByteArray): ByteArray? = ReceiptMetadata.strip(input)

    @Test
    fun aFileWithoutMetadataStaysByteForByte() {
        for (input in listOf(soi + jfif + image, soi + jfif + icc + adobe + image, soi + image)) {
            assertArrayEquals(input, strip(input))
        }
    }

    @Test
    fun theGpsLeavesAndOnlyTheOrientationStays() {
        val input = soi + jfif + exifWithGps(orientation = 6) + image
        val cleaned = strip(input)!!
        assertArrayEquals(soi + jfif + orientationOnly(6) + image, cleaned)
        assertFalse(contains(cleaned, place))
    }

    @Test
    fun anUprightPhotoKeepsNoExifAtAll() {
        assertArrayEquals(soi + jfif + image, strip(soi + jfif + exifWithGps(orientation = 1) + image))
    }

    @Test
    fun aLittleEndianOrientationIsReadAndWrittenBackBigEndian() {
        val tiff = ascii("II") + bytes(42, 0, 8, 0, 0, 0) + bytes(1, 0) +
            bytes(0x12, 0x01, 3, 0, 1, 0, 0, 0, 8, 0, 0, 0) + bytes(0, 0, 0, 0)
        val input = soi + segment(0xe1, ascii("Exif") + bytes(0, 0) + tiff) + image
        assertArrayEquals(soi + orientationOnly(8) + image, strip(input))
    }

    @Test
    fun xmpIptcCommentsAndOtherApplicationSegmentsLeave() {
        val xmp = segment(0xe1, ascii("http://ns.adobe.com/xap/1.0/") + bytes(0) +
            ascii("<x:xmpmeta><exif:GPSLatitude>25,25.7S</exif:GPSLatitude></x:xmpmeta>"))
        val mpf = segment(0xe2, ascii("MPF") + bytes(0) + ByteArray(12) { 5 })
        val iptc = segment(0xed, ascii("Photoshop 3.0") + bytes(0) + ascii("8BIM") + ByteArray(8) { 6 })
        val comment = segment(0xfe, ascii("Curitiba, Rua XV"))
        val ducky = segment(0xec, ascii("Ducky") + ByteArray(4) { 7 })
        val input = soi + jfif + xmp + icc + mpf + iptc + comment + ducky + adobe + image
        assertArrayEquals(soi + jfif + icc + adobe + image, strip(input))
    }

    @Test
    fun bytesAfterTheFirstEndOfImageLeave() {
        val motionVideo = ascii("....ftypmp42") + ByteArray(32) { 9 } + eoi
        assertArrayEquals(soi + jfif + image, strip(soi + jfif + image + motionVideo))
    }

    @Test
    fun aProgressiveImageKeepsEveryScanAndTheSegmentsBetweenThem() {
        val second = dht + sos + bytes(0x21, 0x43)
        val input = soi + exifWithGps(orientation = 3) + dqt + sof + dht + sos + scan + second + eoi
        assertArrayEquals(soi + orientationOnly(3) + dqt + sof + dht + sos + scan + second + eoi, strip(input))
    }

    @Test
    fun fillBytesBeforeAMarkerAreKept() {
        val input = soi + bytes(0xff, 0xff) + jfif + image
        assertArrayEquals(input, strip(input))
    }

    @Test
    fun aMalformedExifLeavesWithoutAnOrientation() {
        val broken = segment(0xe1, ascii("Exif") + bytes(0, 0) + ascii("MM") + bytes(0, 42, 0x7f, 0, 0, 0))
        val short = segment(0xe1, ascii("Exif") + bytes(0, 0) + ascii("MM"))
        val wrongType = segment(0xe1, ascii("Exif") + bytes(0, 0) + ascii("MM") + bytes(0, 42, 0, 0, 0, 8) +
            bytes(0, 1) + bytes(0x01, 0x12, 0, 4, 0, 0, 0, 1, 0, 0, 0, 6) + bytes(0, 0, 0, 0))
        val outOfRange = segment(0xe1, ascii("Exif") + bytes(0, 0) + ascii("MM") + bytes(0, 42, 0, 0, 0, 8) +
            bytes(0, 1) + bytes(0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, 9, 0, 0) + bytes(0, 0, 0, 0))
        val tooManyEntries = segment(0xe1, ascii("Exif") + bytes(0, 0) + ascii("MM") + bytes(0, 42, 0, 0, 0, 8) +
            bytes(0x7f, 0xff) + bytes(0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, 6, 0, 0))
        for (exif in listOf(broken, short, wrongType, outOfRange, tooManyEntries)) {
            assertArrayEquals(soi + jfif + image, strip(soi + jfif + exif + image))
        }
    }

    @Test
    fun aFileThatCannotBeWalkedIsRefused() {
        val truncatedSegment = soi + bytes(0xff, 0xe1, 0x40, 0) + ByteArray(8) + eoi
        val lengthBelowTwo = soi + bytes(0xff, 0xdb, 0, 1) + image
        val notAMarker = soi + bytes(0x12, 0x34) + image
        val noScan = soi + jfif + dqt + eoi
        val noEndOfImage = soi + jfif + dqt + sof + dht + sos + scan
        val endsInsideALength = soi + bytes(0xff, 0xdb, 0)
        val legacySynthetic = ByteArray(64) { 9 }.also {
            it[0] = 0xff.toByte(); it[1] = 0xd8.toByte(); it[2] = 0xff.toByte(); it[62] = 0xff.toByte(); it[63] = 0xd9.toByte()
        }
        for (input in listOf(truncatedSegment, lengthBelowTwo, notAMarker, noScan, noEndOfImage, endsInsideALength, legacySynthetic)) {
            assertNull(strip(input))
        }
        assertNull(strip(bytes(0x89, 0x50, 0x4e, 0x47)))
        assertNull(strip(ByteArray(0)))
    }

    @Test
    fun theInputIsNeverChanged() {
        val input = soi + jfif + exifWithGps(orientation = 6) + image
        val before = input.copyOf()
        strip(input)
        assertArrayEquals(before, input)
    }
}
