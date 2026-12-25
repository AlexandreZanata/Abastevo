package com.anpfuel.domain.helpdesk

import kotlin.math.sqrt

/** What a video holds, read on the device before anything is sent. */
data class HelpdeskVideo(
    val durationMillis: Long,
    val videoTypes: List<String>,
    val audioTypes: List<String>,
    val width: Int,
    val height: Int,
)

enum class HelpdeskRefusal { UNREADABLE, NOT_SUPPORTED, TOO_LARGE, TOO_LONG }

/** The limits and text rules the server applies, checked first on the device (B-BR-HELP-02, -03). */
object HelpdeskRules {
    const val MIN_SUBJECT = 4
    const val MAX_SUBJECT = 120
    const val MAX_BODY = 4000
    const val MAX_FILES_PER_MESSAGE = 5
    const val MAX_FILES_PER_REPORT = 20
    const val MAX_MESSAGES = 200
    const val PART_BYTES = 1 shl 20
    const val MAX_PICTURE_BYTES = 3L * PART_BYTES
    const val MAX_PICTURE_PIXELS = 12_000_000L
    const val MAX_PICTURE_SIDE = 8192
    const val MAX_RECORDING_BYTES = 20L * PART_BYTES
    const val MAX_RECORDING_MILLIS = 90_000L

    /** Encoders round the last frame up; the server allows the same second. */
    const val RECORDING_SLACK_MILLIS = 1_000L
    const val MAX_RECORDING_SIDE = 4096

    /** The list line that the server cuts from the last message. */
    const val MAX_PREVIEW = 120

    /** The small copy of a picture: its weight and its longest side. */
    const val MAX_THUMBNAIL_BYTES = 64 * 1024
    const val MAX_THUMBNAIL_SIDE = 320

    /** The recorder stops a part short of the limit, leaving room for the index written at the end. */
    const val RECORDER_MAX_BYTES = MAX_RECORDING_BYTES - PART_BYTES

    val VIDEO_TYPES = setOf("video/avc", "video/hevc")
    const val AUDIO_TYPE = "audio/mp4a-latm"

    /**
     * How long an open report on screen waits before it is read again, after [failures] reads in a row
     * that did not arrive.
     */
    fun refreshWaitMillis(failures: Int): Long = when (failures) {
        0 -> 30_000L
        1 -> 60_000L
        else -> 120_000L
    }

    /** Code points, as the server counts them. */
    fun characters(text: String): Int = text.codePointCount(0, text.length)

    /** [text] with at most [max] code points, for what a field accepts. */
    fun clip(text: String, max: Int): String =
        if (characters(text) <= max) text else text.substring(0, text.offsetByCodePoints(0, max))

    /** Line breaks stay; control and text-reordering characters go. */
    fun cleanBody(raw: String): String = visible(raw).trim()

    /** The same on one line. */
    fun cleanSubject(raw: String): String =
        buildString { cleanBody(raw).forEach { append(if (it.isWhitespace()) ' ' else it) } }
            .split(' ').filter(String::isNotEmpty).joinToString(" ")

    fun isSubject(raw: String): Boolean = characters(cleanSubject(raw)) in MIN_SUBJECT..MAX_SUBJECT

    fun isBody(raw: String): Boolean = characters(cleanBody(raw)) in 1..MAX_BODY

    private fun visible(raw: String): String = buildString(raw.length) {
        for (char in raw) {
            when {
                char == '\n' -> append(char)
                char == '\t' -> append(' ')
                char.isISOControl() || char.reordersText() -> Unit
                else -> append(char)
            }
        }
    }

    // The zero-width joiner stays: emoji sequences need it.
    private fun Char.reordersText(): Boolean = this == '\u200b' || this == '\u200e' || this == '\u200f' || this == '\ufeff' ||
        this in '\u202a'..'\u202e' || this in '\u2060'..'\u2069'

    /** The largest size of a picture that fits the side and pixel limits, keeping its proportion. */
    fun pictureSize(width: Int, height: Int): Pair<Int, Int> {
        require(width > 0 && height > 0)
        val scale = minOf(
            1.0,
            MAX_PICTURE_SIDE.toDouble() / maxOf(width, height),
            sqrt(MAX_PICTURE_PIXELS.toDouble() / (width.toLong() * height)),
        )
        return (width * scale).toInt().coerceAtLeast(1) to (height * scale).toInt().coerceAtLeast(1)
    }

    /**
     * The frame of a screen recording: short side at most 720 pixels and both sides in multiples of 16,
     * which video encoders expect. At its bit rate 90 seconds stay under the size limit.
     */
    fun recordingFrame(screenWidth: Int, screenHeight: Int): Pair<Int, Int> {
        require(screenWidth > 0 && screenHeight > 0)
        val scale = minOf(
            1.0,
            RECORDING_SHORT_SIDE.toDouble() / minOf(screenWidth, screenHeight),
            RECORDING_LONG_SIDE.toDouble() / maxOf(screenWidth, screenHeight),
        )
        fun side(pixels: Int) = ((pixels * scale).toInt() / 16 * 16).coerceAtLeast(16)
        return side(screenWidth) to side(screenHeight)
    }

    private const val RECORDING_SHORT_SIDE = 720
    private const val RECORDING_LONG_SIDE = 1920

    /** Why a video cannot be attached, or null when it can. */
    fun refusalOf(video: HelpdeskVideo): HelpdeskRefusal? = when {
        video.videoTypes.size != 1 || video.videoTypes.single() !in VIDEO_TYPES -> HelpdeskRefusal.NOT_SUPPORTED
        video.audioTypes.size > 1 || video.audioTypes.any { it != AUDIO_TYPE } -> HelpdeskRefusal.NOT_SUPPORTED
        video.width !in 1..MAX_RECORDING_SIDE || video.height !in 1..MAX_RECORDING_SIDE -> HelpdeskRefusal.NOT_SUPPORTED
        video.durationMillis <= 0 -> HelpdeskRefusal.UNREADABLE
        video.durationMillis > MAX_RECORDING_MILLIS + RECORDING_SLACK_MILLIS -> HelpdeskRefusal.TOO_LONG
        else -> null
    }

    /**
     * The parts a reservation still needs. An answer that does not cover a file of [bytes] in parts of
     * the fixed size is not usable.
     */
    fun partsToSend(upload: HelpdeskUpload, bytes: Long): List<HelpdeskUploadPart> {
        val count = (bytes + PART_BYTES - 1) / PART_BYTES
        val covers = upload.parts.size.toLong() == count && upload.parts.withIndex().all { (index, part) ->
            part.index == index && part.length.toLong() == minOf(PART_BYTES.toLong(), bytes - index.toLong() * PART_BYTES)
        }
        if (!covers || upload.parts.any { !it.received && it.url == null }) throw HelpdeskException(HelpdeskError.INVALID)
        return upload.parts.filterNot { it.received }
    }
}
