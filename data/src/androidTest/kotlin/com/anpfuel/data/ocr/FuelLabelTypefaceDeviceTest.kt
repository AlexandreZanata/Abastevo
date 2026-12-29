package com.anpfuel.data.ocr

import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.graphics.Typeface
import android.os.Bundle
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.data.local.ocr.MlKitImagePriceOcr
import com.anpfuel.domain.valueobject.FuelProduct
import java.io.ByteArrayOutputStream
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

/** Reproducible pixel challenge. No photographs, saved recognition text or external fonts. */
@RunWith(AndroidJUnit4::class)
class FuelLabelTypefaceDeviceTest {
    private val names = listOf("ETANOL", "GASOLINA", "GASOLINA ADITIVADA", "DIESEL S10", "DIESEL S500")
    private val prices = listOf("4,19", "6,39", "6,59", "6,89", "6,49")
    private val expected = mapOf(
        FuelProduct.ETHANOL to 4190L,
        FuelProduct.GASOLINE_REGULAR to 6390L,
        FuelProduct.GASOLINE_PREMIUM to 6590L,
        FuelProduct.DIESEL_S10 to 6890L,
        FuelProduct.DIESEL_S500 to 6490L,
    )
    private val fonts = listOf(
        "sans-serif-black", "sans-serif-condensed", "serif", "monospace", "sans-serif-thin", "sans-serif-medium",
    )

    private fun board(font: Typeface, spacing: Float): ByteArray {
        val image = Bitmap.createBitmap(1200, 880, Bitmap.Config.ARGB_8888)
        try {
            val canvas = Canvas(image)
            canvas.drawColor(Color.rgb(9, 34, 67))
            val price = Paint(Paint.ANTI_ALIAS_FLAG).apply {
                color = Color.WHITE
                textSize = 105f
                typeface = Typeface.DEFAULT_BOLD
            }
            names.forEachIndexed { i, name ->
                val y = i * 170 + 110f
                val label = Paint(Paint.ANTI_ALIAS_FLAG).apply {
                    color = if (i % 2 == 0) Color.WHITE else Color.YELLOW
                    textSize = 78f
                    typeface = font
                    letterSpacing = spacing
                    textScaleX = minOf(1f, 754f / measureText(name))
                }
                canvas.drawText(name, 26f, y, label)
                canvas.drawText(prices[i], 847f, y, price)
            }
            return ByteArrayOutputStream().also {
                assertTrue(image.compress(Bitmap.CompressFormat.PNG, 100, it))
            }.toByteArray()
        } finally {
            image.recycle()
        }
    }

    @Test fun scoreNamesAndAmountsAcrossTypefaces() = runBlocking {
        val instrumentation = InstrumentationRegistry.getInstrumentation()
        val engine = MlKitImagePriceOcr(instrumentation.targetContext)
        assertTrue("On-device model unavailable", engine.prepareModel())
        val failures = mutableListOf<String>()
        for (spacing in listOf(0f, 0.12f, 0.22f, 0.38f)) {
            fonts.forEachIndexed { i, family ->
                val style = if (i % 3 == 1) Typeface.BOLD_ITALIC else Typeface.NORMAL
                val bytes = board(Typeface.create(family, style), spacing)
                val result = withTimeout(180_000) { engine.recognizeFramed(bytes).result }
                val exact = result.rows.count { expected[it.product] == it.amountMilli }
                val extra = result.rows.size - exact
                val stray = result.orphans.count { it !in expected.values }
                val score = "$family spacing=$spacing exact=$exact extra=$extra stray=$stray"
                instrumentation.sendStatus(0, Bundle().apply { putString("typeface", score) })
                if (extra > 0 || stray > 0 || exact != expected.size) failures += score
            }
        }
        assertTrue("Review unexpected products, amounts or missed labels $failures", failures.isEmpty())
    }
}
