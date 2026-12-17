package com.anpfuel.data.local.media

import android.content.Context
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.os.Bundle
import androidx.exifinterface.media.ExifInterface
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.domain.community.DriverPhoto
import com.anpfuel.domain.community.DriverPhotoCrop
import java.io.ByteArrayInputStream
import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class DriverPhotoCodecTest {
    @Test
    fun optimizesSyntheticPixelsCorrectsOrientationAndDiscardsMetadata() {
        val file = File.createTempFile("synthetic", ".jpg", ApplicationProvider.getApplicationContext<Context>().cacheDir)
        try {
            val bitmap = Bitmap.createBitmap(1200, 900, Bitmap.Config.ARGB_8888)
            val pixels = IntArray(1200 * 900) { i ->
                val x = i % 1200
                val y = i / 1200
                Color.rgb(x / 5, y / 4, (x + y) / 9)
            }
            bitmap.setPixels(pixels, 0, 1200, 0, 0, 1200, 900)
            file.outputStream().use { assertTrue(bitmap.compress(Bitmap.CompressFormat.JPEG, 98, it)) }
            bitmap.recycle()
            ExifInterface(file).apply {
                setAttribute(ExifInterface.TAG_ORIENTATION, ExifInterface.ORIENTATION_ROTATE_90.toString())
                setAttribute(ExifInterface.TAG_ARTIST, "synthetic-only")
                saveAttributes()
            }
            val source = DriverPhotoCodec.source(file.readBytes())
            assertEquals(900, source.width)
            assertEquals(1200, source.height)
            val photo = DriverPhotoCodec.framed(source, DriverPhotoCrop())
            val encoded = photo.jpeg()
            assertTrue(photo.quality >= 90)
            assertTrue(photo.score >= 0.90)
            assertTrue(encoded.size < file.length() && encoded.size <= DriverPhoto.MAX_BYTES)
            val result = BoundedPhotoBitmap.decode(encoded)
            assertEquals(512, result.width)
            assertEquals(512, result.height)
            InstrumentationRegistry.getInstrumentation().sendStatus(0, Bundle().apply {
                putString("synthetic_driver_photo", "input_bytes=${file.length()} output_bytes=${encoded.size} " +
                    "width=${result.width} height=${result.height} quality=${photo.quality} ssim=${photo.score}")
            })
            result.recycle()
            val metadata = ExifInterface(ByteArrayInputStream(encoded))
            assertNull(metadata.getAttribute(ExifInterface.TAG_ARTIST))
            assertNull(metadata.getAttribute(ExifInterface.TAG_GPS_LATITUDE))
        } finally {
            file.delete()
        }
    }

    @Test
    fun publishesOnlyTheFramedSquareAfterAQuarterTurn() {
        // Left half red, right half blue, 1000 x 600.
        val bitmap = Bitmap.createBitmap(1000, 600, Bitmap.Config.ARGB_8888)
        Canvas(bitmap).apply {
            drawColor(Color.BLUE)
            drawRect(0f, 0f, 500f, 600f, Paint().apply { color = Color.RED })
        }
        val wide = DriverPhotoSource(bitmap)
        val left = BoundedPhotoBitmap.decode(DriverPhotoCodec.framed(wide, DriverPhotoCrop(zoom = 2f, panX = -1f)).jpeg())
        val right = BoundedPhotoBitmap.decode(DriverPhotoCodec.framed(wide, DriverPhotoCrop(zoom = 2f, panX = 1f)).jpeg())
        // A quarter turn clockwise puts the red half on top.
        val turned = DriverPhotoCodec.turned(wide)
        assertEquals(600, turned.width)
        assertEquals(1000, turned.height)
        val top = BoundedPhotoBitmap.decode(DriverPhotoCodec.framed(turned, DriverPhotoCrop(zoom = 2f, panY = -1f)).jpeg())
        try {
            // A 300-pixel square is published as is: never enlarged.
            assertEquals(300, left.width)
            assertEquals(300, left.height)
            assertTrue(left.isMostly(Color.RED))
            assertTrue(right.isMostly(Color.BLUE))
            assertTrue(top.isMostly(Color.RED))
        } finally {
            listOf(left, right, top, turned.bitmap, bitmap).forEach(Bitmap::recycle)
        }
    }

    @Test(expected = IllegalArgumentException::class)
    fun rejectsInvalidImageBytes() {
        DriverPhotoCodec.source(ByteArray(128))
    }

    /** At least 90 % of the pixels are close to [color]. */
    private fun Bitmap.isMostly(color: Int): Boolean {
        val pixels = IntArray(width * height).also { getPixels(it, 0, width, 0, 0, width, height) }
        val close = pixels.count {
            Math.abs(Color.red(it) - Color.red(color)) < 40 &&
                Math.abs(Color.green(it) - Color.green(color)) < 40 &&
                Math.abs(Color.blue(it) - Color.blue(color)) < 40
        }
        return close >= pixels.size * 9 / 10
    }
}
