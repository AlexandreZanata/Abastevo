package com.anpfuel.data.local.media

import android.content.Context
import android.graphics.Bitmap
import android.graphics.Color
import android.os.Bundle
import androidx.exifinterface.media.ExifInterface
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.domain.community.DriverPhoto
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
            val photo = DriverPhotoCodec.optimize(file.readBytes())
            val encoded = photo.jpeg()
            assertTrue(photo.quality >= 90)
            assertTrue(photo.score >= 0.90)
            assertTrue(encoded.size < file.length() && encoded.size <= DriverPhoto.MAX_BYTES)
            val result = BoundedPhotoBitmap.decode(encoded)
            assertEquals(384, result.width)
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

    @Test(expected = IllegalArgumentException::class)
    fun rejectsInvalidImageBytes() {
        DriverPhotoCodec.optimize(ByteArray(128))
    }
}
