package com.anpfuel.data.local.media

import android.content.ContentResolver
import android.content.Context
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Matrix
import android.graphics.Paint
import android.graphics.Rect
import android.net.Uri
import com.anpfuel.domain.community.DriverPhoto
import com.anpfuel.domain.community.DriverPhotoCrop
import dagger.hilt.android.qualifiers.ApplicationContext
import java.io.ByteArrayOutputStream
import javax.inject.Inject
import kotlin.math.roundToInt
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext

/** An upright selection, held only in memory while the owner frames it (B-BR-DRIVER-PHOTO-05). */
class DriverPhotoSource internal constructor(val bitmap: Bitmap) {
    val width get() = bitmap.width
    val height get() = bitmap.height
}

/** Picker-only, in-memory conversion. No permission grant is persisted. */
class DriverPhotoCodec @Inject constructor(@ApplicationContext private val context: Context) {
    suspend fun load(uri: Uri): DriverPhotoSource = withContext(Dispatchers.IO) {
        require(uri.scheme == ContentResolver.SCHEME_CONTENT)
        val bytes = requireNotNull(context.contentResolver.openInputStream(uri)).use { input ->
            val output = ByteArrayOutputStream()
            val buffer = ByteArray(16 * 1024)
            while (true) {
                ensureActive()
                val n = input.read(buffer)
                if (n == -1) break
                require(n > 0 && output.size() + n <= 16 * 1024 * 1024)
                output.write(buffer, 0, n)
            }
            output.toByteArray()
        }
        source(bytes)
    }

    /** A quarter turn clockwise. The caller drops the previous source. */
    suspend fun rotate(source: DriverPhotoSource): DriverPhotoSource = withContext(Dispatchers.Default) {
        turned(source)
    }

    /** Encodes only the framed square. Nothing outside it reaches the published bytes. */
    suspend fun crop(source: DriverPhotoSource, crop: DriverPhotoCrop): DriverPhoto = withContext(Dispatchers.Default) {
        framed(source, crop)
    }

    suspend fun display(bytes: ByteArray, thumbnail: Boolean): Bitmap = withContext(Dispatchers.Default) {
        require(bytes.size in 1..DriverPhoto.MAX_BYTES)
        require(BoundedPhotoBitmap.fullLongSide(bytes) in 1..1024)
        BoundedPhotoBitmap.decode(bytes, maxSide = if (thumbnail) 128 else DriverPhoto.MAX_SIDE)
    }

    companion object {
        /** Enough pixels for a 512-pixel square at the deepest zoom of a typical photo. */
        private const val SOURCE_SIDE = 2048

        internal fun source(original: ByteArray): DriverPhotoSource =
            DriverPhotoSource(BoundedPhotoBitmap.decode(original, maxSide = SOURCE_SIDE))

        internal fun turned(source: DriverPhotoSource): DriverPhotoSource = DriverPhotoSource(
            Bitmap.createBitmap(source.bitmap, 0, 0, source.width, source.height, Matrix().apply { postRotate(90f) }, true),
        )

        internal fun framed(source: DriverPhotoSource, crop: DriverPhotoCrop): DriverPhoto {
            val square = crop.pixels(source.width, source.height)
            val region = Bitmap.createBitmap(source.bitmap, square.left, square.top, square.side, square.side)
            return try {
                render(region)
            } finally {
                if (region !== source.bitmap) region.recycle()
            }
        }

        /** Scales [upright] to at most [DriverPhoto.MAX_SIDE] and encodes it. [upright] stays owned by the caller. */
        private fun render(upright: Bitmap): DriverPhoto {
            val scale = minOf(1.0, DriverPhoto.MAX_SIDE.toDouble() / maxOf(upright.width, upright.height))
            val width = (upright.width * scale).roundToInt().coerceAtLeast(1)
            val height = (upright.height * scale).roundToInt().coerceAtLeast(1)
            // Fresh opaque sRGB pixels discard the source file, its EXIF and any hidden alpha content.
            val rendered = Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888)
            try {
                Canvas(rendered).apply {
                    drawColor(Color.WHITE)
                    drawBitmap(upright, null, Rect(0, 0, width, height), Paint(Paint.FILTER_BITMAP_FLAG))
                }
                val reference = rendered.pixels()
                for (quality in listOf(90, 94, 98, 100)) {
                    val output = ByteArrayOutputStream()
                    check(rendered.compress(Bitmap.CompressFormat.JPEG, quality, output))
                    if (output.size() > DriverPhoto.MAX_BYTES) continue
                    val bytes = output.toByteArray()
                    val check = BoundedPhotoBitmap.decode(bytes, maxSide = DriverPhoto.MAX_SIDE)
                    val score = try {
                        DriverPhoto.similarity(reference, check.pixels(), width, height)
                    } finally {
                        check.recycle()
                    }
                    if (score >= DriverPhoto.MIN_SCORE) return DriverPhoto(bytes, quality, score)
                }
                error("drivers.photo-quality")
            } finally {
                rendered.recycle()
            }
        }

        private fun Bitmap.pixels() = IntArray(width * height).apply {
            getPixels(this, 0, width, 0, 0, width, height)
        }
    }
}
