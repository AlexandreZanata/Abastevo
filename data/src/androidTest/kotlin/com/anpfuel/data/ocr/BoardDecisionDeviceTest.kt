package com.anpfuel.data.ocr

import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.graphics.RadialGradient
import android.graphics.Shader
import android.os.Bundle
import android.os.SystemClock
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

/** Fixed, synthetic boards only. Counts include misses and false rows, timings exclude JPEG generation and model setup. */
@RunWith(AndroidJUnit4::class)
class BoardDecisionDeviceTest {
    private enum class Scene { PLAIN, TILTED, DIM, GLARE, NON_PRICE }

    private val expected = mapOf(
        FuelProduct.GASOLINE_REGULAR to 5990L,
        FuelProduct.GASOLINE_PREMIUM to 6190L,
        FuelProduct.ETHANOL to 4321L,
        FuelProduct.DIESEL_S10 to 6590L,
        FuelProduct.DIESEL_S500 to 6390L,
    )

    private fun board(scene: Scene): ByteArray {
        val bitmap = Bitmap.createBitmap(1600, 1100, Bitmap.Config.ARGB_8888)
        return try {
            val canvas = Canvas(bitmap)
            val dim = scene == Scene.DIM
            canvas.drawColor(if (dim) Color.rgb(45, 45, 47) else Color.WHITE)
            if (scene == Scene.TILTED) canvas.rotate(-9f, 800f, 550f)
            val paint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
                textSize = 64f
                color = if (dim) Color.rgb(12, 12, 14) else Color.BLACK
            }
            val labels = if (scene == Scene.NON_PRICE) {
                listOf("DESCONTO", "VOLUME", "DATA", "TOTAL", "ECONOMIZE")
            } else {
                listOf("GASOLINA COMUM", "GASOLINA ADITIVADA", "ETANOL", "DIESEL S10", "DIESEL S500")
            }
            val values = if (scene == Scene.NON_PRICE) {
                listOf("R$ 2,30", "5,10 LITROS", "09.12.2026", "R$ 7,80", "4,50%")
            } else {
                listOf("5,99", "6.19", "4,321", "6,59", "6.39")
            }
            labels.forEachIndexed { index, name ->
                val baseline = 250f + index * 155f
                canvas.drawText(name, 145f, baseline, paint)
                canvas.drawText(values[index], 1110f, baseline, paint)
            }
            if (scene == Scene.GLARE) {
                paint.shader = RadialGradient(
                    1150f, 530f, 410f, Color.argb(175, 255, 255, 255), Color.TRANSPARENT, Shader.TileMode.CLAMP,
                )
                canvas.drawCircle(1150f, 530f, 410f, paint)
            }
            ByteArrayOutputStream().also {
                assertTrue(bitmap.compress(Bitmap.CompressFormat.JPEG, 92, it))
            }.toByteArray()
        } finally {
            bitmap.recycle()
        }
    }

    @Test fun exactFuelAssociationsAndFalsePositives() = runBlocking {
        val instrumentation = InstrumentationRegistry.getInstrumentation()
        val engine = MlKitImagePriceOcr(instrumentation.targetContext)
        assertTrue("On-device model unavailable", engine.prepareModel())
        val failures = mutableListOf<String>()
        val scores = expected.keys.associateWith { 0 }.toMutableMap()
        for (scene in Scene.entries) {
            val target = if (scene == Scene.NON_PRICE) emptyMap() else expected
            val bytes = board(scene)
            val start = SystemClock.elapsedRealtime()
            val result = withTimeout(15_000) { engine.recognizeFramed(bytes).result }
            val elapsed = SystemClock.elapsedRealtime() - start
            val actual = result.rows.associate { it.product to it.amountMilli }
            val correct = actual.filter { (fuel, amount) -> target[fuel] == amount }.keys
            correct.forEach { scores[it] = scores.getValue(it) + 1 }
            val falseRows = actual.size - correct.size
            val falseOrphans = result.orphans.count { it !in target.values }
            instrumentation.sendStatus(0, Bundle().apply {
                putString("board", "$scene ms=$elapsed correct=$correct falseRows=$falseRows falseOrphans=$falseOrphans")
            })
            if (falseRows + falseOrphans > 0 || (scene == Scene.PLAIN && actual != target)) failures += scene.name
        }
        instrumentation.sendStatus(0, Bundle().apply { putString("board_scores_of_4", scores.toString()) })
        assertTrue("Incorrect suggestions or missed plain prices: $failures", failures.isEmpty())
    }
}
