package com.anpfuel.data.local.helpdesk

import java.io.File
import java.io.RandomAccessFile

/**
 * The top level of an MP4 the server accepts: `ftyp` first, one `moov`, media data, and otherwise only
 * padding or metadata boxes (which the server blanks). Fragmented files are refused there too.
 */
internal object HelpdeskMp4 {
    private val IGNORED = setOf("free", "skip", "wide", "uuid", "meta", "udta")
    private const val MAX_BOXES = 1_000

    fun accepts(file: File): Boolean = RandomAccessFile(file, "r").use { input ->
        val length = input.length()
        var position = 0L
        var boxes = 0
        var movies = 0
        var media = 0
        while (position < length) {
            if (++boxes > MAX_BOXES || length - position < 8) return false
            input.seek(position)
            var size = input.readInt().toLong() and 0xffffffffL
            val kind = String(ByteArray(4).also(input::readFully), Charsets.ISO_8859_1)
            var header = 8L
            if (size == 1L) {
                if (length - position < 16) return false
                size = input.readLong()
                header = 16L
            }
            if (size < header || size > length - position) return false
            if (boxes == 1) {
                if (kind != "ftyp") return false
            } else {
                when (kind) {
                    "moov" -> movies++
                    "mdat" -> media++
                    !in IGNORED -> return false
                }
            }
            position += size
        }
        movies == 1 && media >= 1
    }
}
