package com.anpfuel.data.local.helpdesk

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Matrix
import android.graphics.Paint
import android.graphics.RectF
import androidx.exifinterface.media.ExifInterface
import com.anpfuel.domain.helpdesk.HelpdeskAttachmentRefused
import com.anpfuel.domain.helpdesk.HelpdeskRefusal
import com.anpfuel.domain.helpdesk.HelpdeskRules
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import kotlin.math.sqrt

internal class HelpdeskJpeg(val bytes: ByteArray, val width: Int, val height: Int)

/**
 * A picked picture as an upright JPEG within the server limits (B-BR-HELP-03). Re-encoding leaves
 * location and every other EXIF field behind.
 */
internal object HelpdeskPictures {
    private const val MAX_SOURCE_PIXELS = 220_000_000L

    /** Below the server limit, so that one picture never needs hundreds of megabytes of heap. */
    private const val TARGET_PIXELS = 8_000_000L
    private const val TARGET_SIDE = 4096
    private val QUALITIES = intArrayOf(90, 80, 70)
    private const val SHRINKS = 6

    fun convert(source: ByteArray): HelpdeskJpeg = try {
        encode(source)
    } catch (_: OutOfMemoryError) {
        throw HelpdeskAttachmentRefused(HelpdeskRefusal.TOO_LARGE)
    }

    private fun encode(source: ByteArray): HelpdeskJpeg {
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeByteArray(source, 0, source.size, bounds)
        if (bounds.outWidth <= 0 || bounds.outHeight <= 0) refuse(HelpdeskRefusal.NOT_SUPPORTED)
        val pixels = bounds.outWidth.toLong() * bounds.outHeight
        if (pixels > MAX_SOURCE_PIXELS) refuse(HelpdeskRefusal.TOO_LARGE)
        var sample = 1
        while (pixels / (sample.toLong() * sample) > 2 * TARGET_PIXELS) sample *= 2
        val raw = BitmapFactory.decodeByteArray(source, 0, source.size, BitmapFactory.Options().apply { inSampleSize = sample })
            ?: refuse(HelpdeskRefusal.NOT_SUPPORTED)
        try {
            val upright = orientation(source)
            val area = RectF(0f, 0f, raw.width.toFloat(), raw.height.toFloat()).also { upright.mapRect(it) }
            var (width, height) = targetSize(area.width().toInt(), area.height().toInt())
            repeat(SHRINKS) {
                val drawn = draw(raw, upright, area, width, height)
                try {
                    for (quality in QUALITIES) {
                        val output = ByteArrayOutputStream()
                        check(drawn.compress(Bitmap.CompressFormat.JPEG, quality, output))
                        if (output.size() <= HelpdeskRules.MAX_PICTURE_BYTES) return HelpdeskJpeg(output.toByteArray(), width, height)
                    }
                } finally {
                    drawn.recycle()
                }
                width = (width * 3 / 4).coerceAtLeast(1)
                height = (height * 3 / 4).coerceAtLeast(1)
            }
            refuse(HelpdeskRefusal.TOO_LARGE)
        } finally {
            raw.recycle()
        }
    }

    private fun targetSize(width: Int, height: Int): Pair<Int, Int> {
        val (allowedWidth, allowedHeight) = HelpdeskRules.pictureSize(width, height)
        val scale = minOf(
            1.0,
            TARGET_SIDE.toDouble() / maxOf(allowedWidth, allowedHeight),
            sqrt(TARGET_PIXELS.toDouble() / (allowedWidth.toLong() * allowedHeight)),
        )
        return (allowedWidth * scale).toInt().coerceAtLeast(1) to (allowedHeight * scale).toInt().coerceAtLeast(1)
    }

    // Transparent areas become white: JPEG has no alpha.
    private fun draw(raw: Bitmap, upright: Matrix, area: RectF, width: Int, height: Int): Bitmap {
        val matrix = Matrix(upright).apply {
            postTranslate(-area.left, -area.top)
            postScale(width / area.width(), height / area.height())
        }
        val target = Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888)
        Canvas(target).apply {
            drawColor(Color.WHITE)
            drawBitmap(raw, matrix, Paint(Paint.FILTER_BITMAP_FLAG))
        }
        return target
    }

    private fun orientation(source: ByteArray): Matrix {
        val value = runCatching {
            ExifInterface(ByteArrayInputStream(source))
                .getAttributeInt(ExifInterface.TAG_ORIENTATION, ExifInterface.ORIENTATION_NORMAL)
        }.getOrDefault(ExifInterface.ORIENTATION_NORMAL)
        return Matrix().apply {
            when (value) {
                ExifInterface.ORIENTATION_FLIP_HORIZONTAL -> setScale(-1f, 1f)
                ExifInterface.ORIENTATION_ROTATE_180 -> setRotate(180f)
                ExifInterface.ORIENTATION_FLIP_VERTICAL -> setScale(1f, -1f)
                ExifInterface.ORIENTATION_TRANSPOSE -> { setRotate(90f); postScale(-1f, 1f) }
                ExifInterface.ORIENTATION_ROTATE_90 -> setRotate(90f)
                ExifInterface.ORIENTATION_TRANSVERSE -> { setRotate(270f); postScale(-1f, 1f) }
                ExifInterface.ORIENTATION_ROTATE_270 -> setRotate(270f)
            }
        }
    }

    private fun refuse(reason: HelpdeskRefusal): Nothing = throw HelpdeskAttachmentRefused(reason)
}
