package com.anpfuel.data.local.media

import android.content.ContentResolver
import android.content.Context
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.graphics.Rect
import android.net.Uri
import com.anpfuel.domain.community.DriverPhoto
import dagger.hilt.android.qualifiers.ApplicationContext
import java.io.ByteArrayOutputStream
import javax.inject.Inject
import kotlin.math.roundToInt
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext

/** Picker-only, in-memory conversion. No permission grant is persisted. */
class DriverPhotoCodec @Inject constructor(@ApplicationContext private val context: Context) {
    suspend fun prepare(uri: Uri): DriverPhoto = withContext(Dispatchers.IO) {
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
        optimize(bytes)
    }

    suspend fun display(bytes: ByteArray, thumbnail: Boolean): Bitmap = withContext(Dispatchers.Default) {
        require(bytes.size in 1..DriverPhoto.MAX_BYTES)
        require(BoundedPhotoBitmap.fullLongSide(bytes) in 1..1024)
        BoundedPhotoBitmap.decode(bytes, maxSide = if (thumbnail) 128 else DriverPhoto.MAX_SIDE)
    }

    companion object {
        internal fun optimize(original: ByteArray): DriverPhoto {
            val upright = BoundedPhotoBitmap.decode(original, maxSide = DriverPhoto.MAX_SIDE * 2)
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
                upright.recycle()
                rendered.recycle()
            }
        }

        private fun Bitmap.pixels() = IntArray(width * height).apply {
            getPixels(this, 0, width, 0, 0, width, height)
        }
    }
}
